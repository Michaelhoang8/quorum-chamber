package cluster

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/raft"
)

func command(id string, expected uint64, value string) Command {
	return Command{Session: "tests", ID: id, Op: "cas", Key: "release", Expected: expected, Value: value}
}
func apply(t *testing.T, m *Machine, c Command, index uint64) Result {
	t.Helper()
	b, e := json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	return m.Apply(&raft.Log{Index: index, Term: 1, Data: b}).(Result)
}
func TestCASAndDurableReplay(t *testing.T) {
	m := NewMachine()
	c := command("one", 0, "v1")
	first := apply(t, m, c, 2)
	if first.Code != "written" || first.Version != 1 {
		t.Fatal(first)
	}
	retry := apply(t, m, c, 3)
	if !retry.Duplicate || retry.Index != first.Index || retry.Version != 1 {
		t.Fatal(retry)
	}
	c.Value = "different"
	if got := apply(t, m, c, 4); got.Code != "id_conflict" {
		t.Fatal(got)
	}
	if got := apply(t, m, command("conflict", 0, "lost"), 5); got.Code != "conflict" || got.Value != "v1" || got.Version != 1 {
		t.Fatal(got)
	}
	if len(m.View().Receipts) != 2 {
		t.Fatal("retries must not add logical receipts")
	}
}
func TestReadIsRecordedAtItsLogPosition(t *testing.T) {
	m := NewMachine()
	apply(t, m, command("write", 0, "v1"), 2)
	r := Command{Session: "tests", ID: "read", Op: "read", Key: "release"}
	seen := apply(t, m, r, 3)
	apply(t, m, command("new", 1, "v2"), 4)
	again := apply(t, m, r, 5)
	if seen.Value != "v1" || again.Value != "v1" || !again.Duplicate {
		t.Fatal(seen, again)
	}
}
func TestIndependentSnapshotsAndRestoreReplay(t *testing.T) {
	m := NewMachine()
	apply(t, m, command("one", 0, "v1"), 2)
	snapshot, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	apply(t, m, command("two", 1, "v2"), 3)
	data := snapshot.(*machineSnapshot).data
	restored := NewMachine()
	if err = restored.Restore(io.NopCloser(bytes.NewReader(data))); err != nil {
		t.Fatal(err)
	}
	if restored.View().Registers["release"].Value != "v1" {
		t.Fatal("snapshot aliased mutable state")
	}
	if r := apply(t, restored, command("one", 0, "v1"), 4); !r.Duplicate {
		t.Fatal("restored deduplication failed")
	}
	view := m.View()
	view.Registers["release"] = Register{Value: "mutated"}
	view.Receipts[0].Command.Value = "mutated"
	if m.View().Registers["release"].Value != "v2" || m.View().Receipts[0].Command.Value != "v1" {
		t.Fatal("View leaked ownership")
	}
}
func TestCorruptedSnapshotsFailWithoutPublishing(t *testing.T) {
	m := NewMachine()
	apply(t, m, command("one", 0, "v1"), 2)
	baseline := m.View()
	mutations := []func(*State){func(s *State) { s.Registers["release"] = Register{Value: "forged", Version: 1} }, func(s *State) { s.Receipts[0].Hash = "0" }, func(s *State) { s.Receipts[0].Result.Index = 3 }, func(s *State) { s.Receipts[0].Command.Value = "x" }, func(s *State) { s.Receipts[0].Term = 0 }, func(s *State) { s.Format = "other" }, func(s *State) { s.Receipts = append(s.Receipts, s.Receipts[0]) }}
	for i, mutate := range mutations {
		s := m.View()
		mutate(&s)
		b, _ := json.Marshal(s)
		if e := m.Restore(io.NopCloser(bytes.NewReader(b))); e == nil {
			t.Fatalf("accepted mutation %d", i)
		}
		if digest(m.View()) != digest(baseline) {
			t.Fatal("failed restore changed live state")
		}
	}
}
func TestStrictWireContract(t *testing.T) {
	valid := `{"session":"s","id":"i","op":"cas","key":"x","expected":0,"value":"v"}`
	bad := []string{strings.Replace(valid, `"expected":0,`, "", 1), strings.Replace(valid, `"expected":0`, `"expected":null`, 1), strings.Replace(valid, `"expected":0`, `"expected":1.2`, 1), strings.Replace(valid, `"expected":0`, `"expected":-1`, 1), strings.Replace(valid, `"expected":0`, `"expected":18446744073709551616`, 1), strings.Replace(valid, `"id":"i"`, `"id":"i","id":"j"`, 1), strings.Replace(valid, `"value":"v"`, `"value":"v\n"`, 1), valid + "{}", `null`, `[]`, strings.Replace(valid, `"id":"i"`, `"id":"i\n"`, 1)}
	for _, b := range bad {
		var c Command
		if Decode([]byte(b), &c) == nil {
			t.Fatalf("accepted %s", b)
		}
	}
	var c Command
	if err := Decode([]byte(valid), &c); err != nil {
		t.Fatal(err)
	}
}
func TestCapacityDoesNotEvictIdempotency(t *testing.T) {
	m := NewMachine()
	first := command("first", 0, "v1")
	apply(t, m, first, 1)
	for i := 1; i < MaxReceipts; i++ {
		c := Command{Session: "tests", ID: strings.Repeat("x", 1) + stringID(i), Op: "read", Key: "release"}
		apply(t, m, c, uint64(i+1))
	}
	if r := apply(t, m, command("overflow", 1, "v2"), MaxReceipts+1); r.Code != "capacity" {
		t.Fatal(r)
	}
	if r := apply(t, m, first, MaxReceipts+2); !r.Duplicate || r.Value != "v1" {
		t.Fatal(r)
	}
}
func stringID(i int) string { return time.Unix(int64(i), 0).UTC().Format("150405") }
func TestParallelViewsAndApply(t *testing.T) {
	m := NewMachine()
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = m.View()
				_, _ = m.Snapshot()
			}
		}()
	}
	for i := 0; i < 100; i++ {
		apply(t, m, command(stringID(i), uint64(i), "v"), uint64(i+1))
	}
	wg.Wait()
	if m.View().Registers["release"].Version != 100 {
		t.Fatal("lost update")
	}
}
func TestRealTCPProxyCutsExistingAndNewConnections(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		for {
			c, e := target.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	p, err := NewProxy(LinkConfig{"n1", "n2", "127.0.0.1:0"}, target.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c, err := net.Dial("tcp", p.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	_, _ = c.Write([]byte("one"))
	b := make([]byte, 3)
	if _, err = io.ReadFull(c, b); err != nil || string(b) != "one" {
		t.Fatal(err)
	}
	p.SetBlocked(true)
	if _, err = c.Read(b); err == nil {
		t.Fatal("existing connection survived block")
	}
	d, err := net.Dial("tcp", p.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_ = d.SetDeadline(time.Now().Add(time.Second))
	_, _ = d.Write([]byte("two"))
	if _, err = d.Read(b); err == nil {
		t.Fatal("new connection survived block")
	}
	p.SetBlocked(false)
	e, err := net.Dial("tcp", p.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	_ = e.SetDeadline(time.Now().Add(time.Second))
	_, _ = e.Write([]byte("yes"))
	if _, err = io.ReadFull(e, b); err != nil || string(b) != "yes" {
		t.Fatal(err)
	}
}
