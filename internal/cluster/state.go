package cluster

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sync"

	"github.com/hashicorp/raft"
)

const MaxReceipts = 2048
const MaxRegisters = 128

var identifier = regexp.MustCompile(`\A[a-zA-Z0-9_-]{1,64}\z`)
var registerKey = regexp.MustCompile(`\A[a-zA-Z][a-zA-Z0-9_.-]{0,31}\z`)

type Command struct {
	Session  string `json:"session"`
	ID       string `json:"id"`
	Op       string `json:"op"`
	Key      string `json:"key"`
	Expected uint64 `json:"expected"`
	Value    string `json:"value"`
}

func (c *Command) UnmarshalJSON(data []byte) error {
	type plain Command
	var parsed plain
	if err := Decode(data, &parsed); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, key := range []string{"session", "id", "op", "key", "expected", "value"} {
		if _, ok := fields[key]; !ok {
			return fmt.Errorf("missing command field %s", key)
		}
	}
	*c = Command(parsed)
	return c.Validate()
}

func (c Command) Validate() error {
	if !identifier.MatchString(c.Session) || !identifier.MatchString(c.ID) || !registerKey.MatchString(c.Key) {
		return errors.New("session/id must be 1–64 ASCII identifier characters; key 1–32 characters")
	}
	if c.Op != "cas" && c.Op != "read" {
		return errors.New("op must be cas or read")
	}
	if c.Expected > MaxReceipts || len(c.Value) > 128 {
		return errors.New("expected or value exceeds the bounded profile")
	}
	for _, r := range c.Value {
		if r < 32 || r > 126 {
			return errors.New("value must be printable ASCII")
		}
	}
	if c.Op == "read" && (c.Expected != 0 || c.Value != "") {
		return errors.New("read requires expected 0 and empty value")
	}
	return nil
}

type Register struct {
	Value   string `json:"value"`
	Version uint64 `json:"version"`
}

type Result struct {
	Code      string `json:"code"`
	Value     string `json:"value"`
	Version   uint64 `json:"version"`
	Index     uint64 `json:"index"`
	Duplicate bool   `json:"duplicate"`
}

type Receipt struct {
	Command  Command `json:"command"`
	Result   Result  `json:"result"`
	Term     uint64  `json:"term"`
	Previous string  `json:"previous"`
	Hash     string  `json:"hash"`
}

type State struct {
	Format    string              `json:"format"`
	Applied   uint64              `json:"applied"`
	Registers map[string]Register `json:"registers"`
	Receipts  []Receipt           `json:"receipts"`
}

type Machine struct {
	mu    sync.RWMutex
	state State
	seen  map[string]int
}

func NewMachine() *Machine {
	return &Machine{state: State{Format: "quorum-state-v1", Registers: map[string]Register{}, Receipts: []Receipt{}}, seen: map[string]int{}}
}

func requestKey(c Command) string { return c.Session + "/" + c.ID }
func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func receiptHash(r Receipt) string { r.Hash = ""; return digest(r) }

func (m *Machine) apply(c Command, index, term uint64) Result {
	m.state.Applied = index
	if err := c.Validate(); err != nil {
		return Result{Code: "invalid", Index: index}
	}
	if pos, ok := m.seen[requestKey(c)]; ok {
		old := m.state.Receipts[pos]
		if old.Command != c {
			return Result{Code: "id_conflict", Index: index}
		}
		result := old.Result
		result.Duplicate = true
		return result
	}
	if len(m.state.Receipts) >= MaxReceipts {
		return Result{Code: "capacity", Index: index}
	}
	r, exists := m.state.Registers[c.Key]
	result := Result{Code: "read", Value: r.Value, Version: r.Version, Index: index}
	if c.Op == "cas" {
		switch {
		case c.Expected != r.Version:
			result.Code = "conflict"
		case !exists && len(m.state.Registers) >= MaxRegisters:
			result.Code = "register_capacity"
		default:
			r = Register{Value: c.Value, Version: r.Version + 1}
			m.state.Registers[c.Key] = r
			result.Code = "written"
			result.Value = r.Value
			result.Version = r.Version
		}
	}
	previous := ""
	if n := len(m.state.Receipts); n > 0 {
		previous = m.state.Receipts[n-1].Hash
	}
	receipt := Receipt{Command: c, Result: result, Term: term, Previous: previous}
	receipt.Hash = receiptHash(receipt)
	m.seen[requestKey(c)] = len(m.state.Receipts)
	m.state.Receipts = append(m.state.Receipts, receipt)
	return result
}

func (m *Machine) Apply(log *raft.Log) interface{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	var c Command
	if err := Decode(log.Data, &c); err != nil {
		m.state.Applied = log.Index
		return Result{Code: "invalid", Index: log.Index}
	}
	return m.apply(c, log.Index, log.Term)
}

func (m *Machine) View() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.state
	s.Registers = make(map[string]Register, len(m.state.Registers))
	for k, v := range m.state.Registers {
		s.Registers[k] = v
	}
	s.Receipts = append([]Receipt{}, m.state.Receipts...)
	return s
}

type machineSnapshot struct{ data []byte }

func (m *Machine) Snapshot() (raft.FSMSnapshot, error) {
	b, err := json.Marshal(m.View())
	return &machineSnapshot{b}, err
}
func (s *machineSnapshot) Persist(sink raft.SnapshotSink) error {
	if _, err := sink.Write(s.data); err != nil {
		_ = sink.Cancel()
		return err
	}
	if err := sink.Close(); err != nil {
		_ = sink.Cancel()
		return err
	}
	return nil
}
func (*machineSnapshot) Release() {}

func (m *Machine) Restore(reader io.ReadCloser) error {
	defer reader.Close()
	b, err := io.ReadAll(io.LimitReader(reader, 4*1024*1024+1))
	if err != nil {
		return err
	}
	if len(b) > 4*1024*1024 {
		return errors.New("snapshot exceeds profile")
	}
	var s State
	if err = Decode(b, &s); err != nil {
		return err
	}
	if s.Format != "quorum-state-v1" || s.Registers == nil || s.Receipts == nil || len(s.Receipts) > MaxReceipts {
		return errors.New("invalid snapshot inventory")
	}
	check := NewMachine()
	var last uint64
	for _, r := range s.Receipts {
		if r.Result.Index <= last || r.Result.Index > s.Applied || r.Term == 0 || r.Command.Validate() != nil {
			return errors.New("invalid snapshot receipt order")
		}
		result := check.apply(r.Command, r.Result.Index, r.Term)
		if result != r.Result || check.state.Receipts[len(check.state.Receipts)-1] != r {
			return errors.New("snapshot receipt does not replay exactly")
		}
		last = r.Result.Index
	}
	if digest(check.state.Registers) != digest(s.Registers) {
		return errors.New("snapshot registers differ from command replay")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = s
	m.seen = check.seen
	return nil
}

// Reject duplicate keys and unknown fields before decoding the exact wire type.
// This also rejects trailing documents and null for the required top-level object.
func Decode(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := walkJSON(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("trailing JSON content")
	}
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 || trim[0] != '{' {
		return errors.New("JSON object required")
	}
	decoder = json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	return nil
}
func walkJSON(d *json.Decoder) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		if t == nil {
			return errors.New("null is not allowed")
		}
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			t, err = d.Token()
			if err != nil {
				return err
			}
			k, ok := t.(string)
			if !ok || seen[k] {
				return errors.New("duplicate or invalid object key")
			}
			seen[k] = true
			if err = walkJSON(d); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err = walkJSON(d); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unexpected delimiter %q", delim)
	}
	_, err = d.Token()
	return err
}
