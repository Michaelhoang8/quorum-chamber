package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/hashicorp/raft"
	raftbolt "github.com/hashicorp/raft-boltdb/v2"
)

type routedStream struct {
	net.Listener
	routes map[raft.ServerAddress]string
}

func (s *routedStream) Dial(address raft.ServerAddress, timeout time.Duration) (net.Conn, error) {
	proxy, ok := s.routes[address]
	if !ok {
		return nil, errors.New("address is outside fixed membership")
	}
	return net.DialTimeout("tcp", proxy, timeout)
}

type Node struct {
	config    Config
	member    Member
	raft      *raft.Raft
	store     *raftbolt.BoltStore
	transport *raft.NetworkTransport
	snapshots *raft.FileSnapshotStore
	machine   *Machine
	server    *http.Server
	listener  net.Listener
	slots     chan struct{}
}

type LogView struct {
	Index    uint64   `json:"index"`
	Term     uint64   `json:"term"`
	Type     string   `json:"type"`
	DataHash string   `json:"data_hash"`
	Command  *Command `json:"command,omitempty"`
}
type NodeView struct {
	ID        string            `json:"id"`
	Cluster   string            `json:"cluster"`
	PID       int               `json:"pid"`
	Role      string            `json:"role"`
	Leader    string            `json:"leader"`
	Stats     map[string]string `json:"stats"`
	State     State             `json:"state"`
	Logs      []LogView         `json:"logs"`
	FirstLog  uint64            `json:"first_log"`
	LastLog   uint64            `json:"last_log"`
	Snapshots []map[string]any  `json:"snapshots"`
}

func StartNode(dir, id string) (node *Node, err error) {
	config, err := OpenConfig(dir)
	if err != nil {
		return nil, err
	}
	member, ok := config.Member(id)
	if !ok {
		return nil, errors.New("unknown node")
	}
	path := filepath.Join(dir, id)
	if err = os.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	n := &Node{config: config, member: member, machine: NewMachine(), slots: make(chan struct{}, 8)}
	defer func() {
		if err != nil {
			n.Close()
		}
	}()
	n.store, err = raftbolt.NewBoltStore(filepath.Join(path, "raft.db"))
	if err != nil {
		return nil, err
	}
	n.snapshots, err = raft.NewFileSnapshotStore(path, 3, os.Stderr)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", member.Raft)
	if err != nil {
		return nil, err
	}
	stream := &routedStream{Listener: listener, routes: map[raft.ServerAddress]string{}}
	for _, link := range config.Links {
		if link.From == id {
			target, _ := config.Member(link.To)
			stream.routes[raft.ServerAddress(target.Raft)] = link.Address
		}
	}
	n.transport = raft.NewNetworkTransport(stream, 2, 500*time.Millisecond, os.Stderr)
	rc := raft.DefaultConfig()
	rc.LocalID = raft.ServerID(id)
	rc.HeartbeatTimeout = 400 * time.Millisecond
	rc.ElectionTimeout = 700 * time.Millisecond
	rc.LeaderLeaseTimeout = 200 * time.Millisecond
	rc.CommitTimeout = 30 * time.Millisecond
	rc.SnapshotInterval = 30 * time.Second
	rc.SnapshotThreshold = 64
	rc.TrailingLogs = 8
	rc.LogLevel = "WARN"
	hasState, err := raft.HasExistingState(n.store, n.store, n.snapshots)
	if err != nil {
		return nil, err
	}
	n.raft, err = raft.NewRaft(rc, n.machine, n.store, n.store, n.snapshots, n.transport)
	if err != nil {
		return nil, err
	}
	if id == "n1" && !hasState {
		cfg := raft.Configuration{}
		for _, m := range config.Members {
			cfg.Servers = append(cfg.Servers, raft.Server{ID: raft.ServerID(m.ID), Address: raft.ServerAddress(m.Raft), Suffrage: raft.Voter})
		}
		if err = n.raft.BootstrapCluster(cfg).Error(); err != nil {
			return nil, err
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", n.status)
	mux.HandleFunc("POST /command", n.command)
	mux.HandleFunc("POST /snapshot", func(w http.ResponseWriter, r *http.Request) {
		err := n.raft.Snapshot().Error()
		if err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"created": true})
	})
	n.server = &http.Server{Handler: localGuard(member.HTTP, config.Cluster, mux), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	n.listener, err = net.Listen("tcp", member.HTTP)
	if err != nil {
		return nil, err
	}
	go func() { _ = n.server.Serve(n.listener) }()
	return n, nil
}

func (n *Node) Close() {
	if n.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = n.server.Shutdown(ctx)
		cancel()
		_ = n.server.Close()
	}
	if n.raft != nil {
		_ = n.raft.Shutdown().Error()
	}
	if n.transport != nil {
		_ = n.transport.Close()
	}
	if n.store != nil {
		_ = n.store.Close()
	}
}

func (n *Node) status(w http.ResponseWriter, r *http.Request) {
	_, leader := n.raft.LeaderWithID()
	first, _ := n.store.FirstIndex()
	last, _ := n.store.LastIndex()
	view := NodeView{ID: n.member.ID, Cluster: n.config.Cluster, PID: os.Getpid(), Role: n.raft.State().String(), Leader: string(leader), Stats: n.raft.Stats(), State: n.machine.View(), Logs: []LogView{}, FirstLog: first, LastLog: last, Snapshots: []map[string]any{}}
	start := first
	if last > 160 && start < last-160 {
		start = last - 160
	}
	for index := start; index > 0 && index <= last; index++ {
		var l raft.Log
		if n.store.GetLog(index, &l) != nil {
			continue
		}
		row := LogView{Index: l.Index, Term: l.Term, Type: l.Type.String(), DataHash: digest(l.Data)}
		if l.Type == raft.LogCommand {
			var c Command
			if Decode(l.Data, &c) == nil {
				row.Command = &c
			}
		}
		view.Logs = append(view.Logs, row)
	}
	items, err := n.snapshots.List()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	for _, s := range items {
		view.Snapshots = append(view.Snapshots, map[string]any{"id": s.ID, "index": s.Index, "term": s.Term, "size": s.Size})
	}
	writeJSON(w, 200, view)
}

func (n *Node) command(w http.ResponseWriter, r *http.Request) {
	var c Command
	if err := readJSON(w, r, &c); err != nil {
		writeJSON(w, 400, map[string]string{"outcome": "rejected", "error": err.Error()})
		return
	}
	select {
	case n.slots <- struct{}{}:
	default:
		writeJSON(w, 429, map[string]string{"outcome": "rejected", "error": "eight in-flight command limit"})
		return
	}
	if n.raft.State() != raft.Leader {
		<-n.slots
		writeJSON(w, 409, map[string]string{"outcome": "rejected", "error": "target is not leader; retry exact command on the observed leader"})
		return
	}
	b, _ := json.Marshal(c)
	future := n.raft.Apply(b, 300*time.Millisecond)
	type completion struct {
		result Result
		err    error
	}
	done := make(chan completion, 1)
	go func() {
		defer func() { <-n.slots }()
		err := future.Error()
		var result Result
		if err == nil {
			result = future.Response().(Result)
		}
		done <- completion{result, err}
	}()
	// Timeout is an unknown result: Apply may already be queued or committed.
	// Holding the slot until the future resolves bounds detached waits.
	select {
	case answer := <-done:
		if answer.err != nil {
			writeJSON(w, 503, map[string]string{"outcome": "unknown", "error": answer.err.Error()})
			return
		}
		if r.Header.Get("X-Lab-Drop-Reply") == "1" {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		writeJSON(w, 200, map[string]any{"outcome": "committed", "result": answer.result})
	case <-time.After(2 * time.Second):
		writeJSON(w, 504, map[string]string{"outcome": "unknown", "error": "commit was not observed before the request deadline; retain the same session/id"})
	case <-r.Context().Done():
		return
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func readJSON(w http.ResponseWriter, r *http.Request, value any) error {
	if r.Header.Get("Content-Type") != "application/json" {
		return errors.New("Content-Type must be application/json")
	}
	if r.ContentLength < 0 || r.ContentLength > 8192 {
		return errors.New("bounded Content-Length required")
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil {
		return err
	}
	return Decode(b, value)
}
func localGuard(address, cluster string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != address {
			writeJSON(w, 403, map[string]string{"error": "exact loopback Host required"})
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+address {
			writeJSON(w, 403, map[string]string{"error": "same-origin request required"})
			return
		}
		if cluster != "" && r.Header.Get("X-Quorum-Cluster") != cluster {
			writeJSON(w, 403, map[string]string{"error": "cluster identity mismatch"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func parseIndex(stats map[string]string, key string) uint64 {
	v, _ := strconv.ParseUint(stats[key], 10, 64)
	return v
}
func nodeError(id string, err error) error { return fmt.Errorf("%s: %w", id, err) }
