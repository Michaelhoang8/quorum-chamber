package cluster

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

const MaxHistory = 4096

type Attempt struct {
	Sequence   uint64          `json:"sequence"`
	Started    string          `json:"started"`
	Finished   string          `json:"finished"`
	DurationMS float64         `json:"duration_ms"`
	Boot       string          `json:"controller_boot"`
	Kind       string          `json:"kind"`
	Node       string          `json:"node"`
	Command    *Command        `json:"command,omitempty"`
	Action     string          `json:"action,omitempty"`
	HTTPStatus int             `json:"http_status"`
	Outcome    string          `json:"outcome"`
	Reply      json.RawMessage `json:"reply,omitempty"`
}
type child struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{}
}
type Controller struct {
	Dir      string
	Config   Config
	boot     string
	db       *bolt.DB
	mu       sync.Mutex
	children map[string]*child
	proxies  map[string]*Proxy
	client   *http.Client
	closing  bool
}

func StartController(dir string) (c *Controller, err error) {
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := bolt.Open(filepath.Join(dir, "controller.db"), 0600, &bolt.Options{Timeout: 100 * time.Millisecond})
	if err != nil {
		return nil, err
	}
	c = &Controller{Dir: dir, db: db, boot: nonce(), children: map[string]*child{}, proxies: map[string]*Proxy{}, client: &http.Client{Timeout: 3500 * time.Millisecond, Transport: &http.Transport{MaxIdleConnsPerHost: 4, ResponseHeaderTimeout: 3 * time.Second, Proxy: nil}}}
	defer func() {
		if err != nil {
			c.Close()
		}
	}()
	c.Config, err = OpenConfig(dir)
	if err != nil {
		return nil, err
	}
	err = db.Update(func(tx *bolt.Tx) error {
		meta, e := tx.CreateBucketIfNotExists([]byte("meta"))
		if e != nil {
			return e
		}
		fingerprint := digest(c.Config)
		if old := meta.Get([]byte("config")); old != nil && string(old) != fingerprint {
			return errors.New("configuration changed for an existing workspace")
		}
		if e = meta.Put([]byte("config"), []byte(fingerprint)); e != nil {
			return e
		}
		b, e := tx.CreateBucketIfNotExists([]byte("history"))
		if e != nil {
			return e
		}
		var interrupted []Attempt
		if e = b.ForEach(func(_, v []byte) error {
			var a Attempt
			if e := json.Unmarshal(v, &a); e != nil {
				return e
			}
			if a.Outcome == "pending" {
				a.Outcome = "unknown"
				a.Finished = time.Now().UTC().Format(time.RFC3339Nano)
				a.Reply = json.RawMessage(`{"error":"controller restarted before observing a final reply"}`)
				interrupted = append(interrupted, a)
			}
			return nil
		}); e != nil {
			return e
		}
		for _, a := range interrupted {
			v, _ := json.Marshal(a)
			if e = b.Put(sequenceKey(a.Sequence), v); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, link := range c.Config.Links {
		m, _ := c.Config.Member(link.To)
		var p *Proxy
		p, err = NewProxy(link, m.Raft)
		if err != nil {
			return nil, err
		}
		c.proxies[link.From+">"+link.To] = p
	}
	for _, m := range c.Config.Members {
		if err = c.Start(m.ID); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func sequenceKey(seq uint64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, seq)
	return b
}
func (c *Controller) Begin(a Attempt) (Attempt, error) {
	a.Started = time.Now().UTC().Format(time.RFC3339Nano)
	a.Boot = c.boot
	a.Outcome = "pending"
	err := c.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("history"))
		if b.Sequence() >= MaxHistory {
			return errors.New("4096-attempt workspace limit reached; export and use a new workspace")
		}
		n, e := b.NextSequence()
		if e != nil {
			return e
		}
		a.Sequence = n
		v, e := json.Marshal(a)
		if e != nil {
			return e
		}
		return b.Put(sequenceKey(n), v)
	})
	return a, err
}
func (c *Controller) Finish(a Attempt, start time.Time, status int, outcome string, reply []byte) error {
	a.Finished = time.Now().UTC().Format(time.RFC3339Nano)
	a.DurationMS = float64(time.Since(start).Microseconds()) / 1000
	a.HTTPStatus = status
	a.Outcome = outcome
	a.Reply = reply
	return c.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("history"))
		old := b.Get(sequenceKey(a.Sequence))
		if old == nil {
			return errors.New("attempt is missing")
		}
		var previous Attempt
		if err := json.Unmarshal(old, &previous); err != nil {
			return err
		}
		if previous.Outcome != "pending" {
			return errors.New("attempt is already final")
		}
		v, err := json.Marshal(a)
		if err != nil {
			return err
		}
		return b.Put(sequenceKey(a.Sequence), v)
	})
}
func (c *Controller) History() ([]Attempt, error) {
	rows := []Attempt{}
	err := c.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("history")).ForEach(func(_, v []byte) error {
			var a Attempt
			if err := json.Unmarshal(v, &a); err != nil {
				return err
			}
			rows = append(rows, a)
			return nil
		})
	})
	return rows, err
}

func (c *Controller) Start(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing {
		return errors.New("controller is closing")
	}
	if _, ok := c.Config.Member(id); !ok {
		return errors.New("unknown node")
	}
	if old := c.children[id]; old != nil {
		select {
		case <-old.done:
		default:
			return errors.New("node is already running")
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(c.Dir, id+".log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	cmd := exec.Command(executable, "node", "--workspace", c.Dir, "--id", id)
	cmd.Stdout = f
	cmd.Stderr = f
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = f.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		_ = f.Close()
		_ = stdin.Close()
		return err
	}
	p := &child{cmd: cmd, stdin: stdin, done: make(chan struct{})}
	c.children[id] = p
	go func() { _ = cmd.Wait(); _ = f.Close(); _ = stdin.Close(); close(p.done) }()
	return nil
}
func (c *Controller) Kill(id string) error {
	c.mu.Lock()
	p := c.children[id]
	c.mu.Unlock()
	if p == nil {
		return errors.New("node was not started by this controller")
	}
	select {
	case <-p.done:
		return errors.New("node is already stopped")
	default:
	}
	if err := p.cmd.Process.Kill(); err != nil {
		return err
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("owned child has not exited")
	}
}
func (c *Controller) Close() {
	c.mu.Lock()
	c.closing = true
	children := make([]*child, 0, len(c.children))
	for _, p := range c.children {
		children = append(children, p)
	}
	c.mu.Unlock()
	for _, p := range children {
		_ = p.stdin.Close()
	}
	for _, p := range children {
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
	}
	for _, p := range c.proxies {
		p.Close()
	}
	if c.client != nil {
		c.client.CloseIdleConnections()
	}
	if c.db != nil {
		_ = c.db.Close()
	}
}

func (c *Controller) call(id, method, path string, body []byte, drop bool) (int, []byte, error) {
	m, ok := c.Config.Member(id)
	if !ok {
		return 0, nil, errors.New("unknown node")
	}
	r, err := http.NewRequest(method, "http://"+m.HTTP+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("X-Quorum-Cluster", c.Config.Cluster)
	if method == "POST" {
		r.Header.Set("Content-Type", "application/json")
	}
	if drop {
		r.Header.Set("X-Lab-Drop-Reply", "1")
	}
	response, err := c.client.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	b, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
	if err != nil {
		return 0, nil, err
	}
	if len(b) > 4*1024*1024 {
		return 0, nil, errors.New("node response exceeds profile")
	}
	return response.StatusCode, b, nil
}

func (c *Controller) Status() map[string]any {
	type observation struct {
		ID      string    `json:"id"`
		Running bool      `json:"running"`
		Error   string    `json:"error,omitempty"`
		View    *NodeView `json:"view,omitempty"`
	}
	nodes := make([]observation, len(c.Config.Members))
	var wg sync.WaitGroup
	for i, m := range c.Config.Members {
		wg.Add(1)
		go func(i int, m Member) {
			defer wg.Done()
			row := observation{ID: m.ID}
			status, b, err := c.call(m.ID, "GET", "/status", nil, false)
			if err != nil {
				row.Error = err.Error()
			} else if status != 200 {
				row.Error = string(b)
			} else {
				var v NodeView
				if err = json.Unmarshal(b, &v); err != nil || v.Cluster != c.Config.Cluster || v.ID != m.ID {
					row.Error = "invalid node identity/response"
				} else {
					row.View = &v
					row.Running = true
				}
			}
			nodes[i] = row
		}(i, m)
	}
	wg.Wait()
	links := []LinkView{}
	for _, l := range c.Config.Links {
		links = append(links, c.proxies[l.From+">"+l.To].View())
	}
	history, err := c.History()
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{"format": "quorum-observation-v1", "observed_at": time.Now().UTC().Format(time.RFC3339Nano), "cluster": c.Config.Cluster, "nodes": nodes, "links": links, "history": history, "config": c.Config, "limits": map[string]int{"receipts": MaxReceipts, "registers": MaxRegisters, "attempts": MaxHistory}, "observation": "Nodes are sampled independently; this status response is not a linearizable cluster read."}
}

type Submit struct {
	Node      string  `json:"node"`
	Command   Command `json:"command"`
	DropReply bool    `json:"drop_reply"`
}
type Control struct {
	Action  string `json:"action"`
	Node    string `json:"node"`
	Peer    string `json:"peer"`
	Blocked bool   `json:"blocked"`
}

func (c *Controller) Submit(w http.ResponseWriter, r *http.Request) {
	var request Submit
	if err := readJSON(w, r, &request); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if _, ok := c.Config.Member(request.Node); !ok || request.Command.Validate() != nil {
		writeJSON(w, 400, map[string]string{"error": "valid node and command required"})
		return
	}
	start := time.Now()
	attempt, err := c.Begin(Attempt{Kind: "command", Node: request.Node, Command: &request.Command})
	if err != nil {
		writeJSON(w, 503, map[string]string{"error": err.Error()})
		return
	}
	b, _ := json.Marshal(request.Command)
	status, reply, err := c.call(request.Node, "POST", "/command", b, request.DropReply)
	outcome := "unknown"
	if err != nil {
		status = 502
		reply, _ = json.Marshal(map[string]string{"outcome": "unknown", "error": err.Error()})
	} else {
		var x struct {
			Outcome string `json:"outcome"`
		}
		if json.Unmarshal(reply, &x) == nil && (x.Outcome == "committed" || x.Outcome == "rejected") {
			outcome = x.Outcome
		}
	}
	if err = c.Finish(attempt, start, status, outcome, reply); err != nil {
		writeJSON(w, 500, map[string]string{"outcome": "unknown", "error": "reply observed but audit persistence failed: " + err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"attempt": attempt.Sequence, "http_status": status, "outcome": outcome, "reply": json.RawMessage(reply)})
}
func (c *Controller) Control(w http.ResponseWriter, r *http.Request) {
	var request Control
	if err := readJSON(w, r, &request); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if _, ok := c.Config.Member(request.Node); !ok {
		writeJSON(w, 400, map[string]string{"error": "valid node required"})
		return
	}
	if request.Action != "kill" && request.Action != "start" && request.Action != "isolate" && request.Action != "heal" && request.Action != "link" && request.Action != "snapshot" {
		writeJSON(w, 400, map[string]string{"error": "unknown control action"})
		return
	}
	if request.Action == "link" && c.proxies[request.Node+">"+request.Peer] == nil {
		writeJSON(w, 400, map[string]string{"error": "unknown directed link"})
		return
	}
	start := time.Now()
	attempt, err := c.Begin(Attempt{Kind: "control", Node: request.Node, Action: request.Action})
	if err != nil {
		writeJSON(w, 503, map[string]string{"error": err.Error()})
		return
	}
	var detail any = request
	switch request.Action {
	case "kill":
		err = c.Kill(request.Node)
	case "start":
		err = c.Start(request.Node)
	case "isolate":
		for _, p := range c.proxies {
			if p.Config.From == request.Node || p.Config.To == request.Node {
				p.SetBlocked(true)
			}
		}
	case "heal":
		for _, p := range c.proxies {
			p.SetBlocked(false)
		}
	case "link":
		c.proxies[request.Node+">"+request.Peer].SetBlocked(request.Blocked)
	case "snapshot":
		var status int
		var b []byte
		status, b, err = c.call(request.Node, "POST", "/snapshot", []byte("{}"), false)
		if err == nil && status != 200 {
			err = errors.New(string(b))
		}
		if err == nil {
			detail = json.RawMessage(b)
		}
	}
	outcome := "completed"
	status := 200
	if err != nil {
		outcome = "failed"
		status = 409
		detail = map[string]string{"error": err.Error()}
	}
	reply, _ := json.Marshal(detail)
	if err = c.Finish(attempt, start, status, outcome, reply); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, status, map[string]any{"attempt": attempt.Sequence, "outcome": outcome, "detail": detail})
}

func ServeController(c *Controller, address, web string) (*http.Server, net.Listener, error) {
	if !loopback(address) {
		return nil, nil, errors.New("controller must bind 127.0.0.1")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, c.Status()) })
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="quorum-study.json"`)
		writeJSON(w, 200, c.Status())
	})
	mux.HandleFunc("POST /api/command", c.Submit)
	mux.HandleFunc("POST /api/control", c.Control)
	files := map[string]string{"/": "index.html", "/app.js": "app.js", "/style.css": "style.css", "/fonts/SplineSans.ttf": "fonts/SplineSans.ttf", "/fonts/FragmentMono.ttf": "fonts/FragmentMono.ttf"}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path, ok := files[r.URL.Path]
		if !ok || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		http.ServeFile(w, r, filepath.Join(web, path))
	})
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, nil, err
	}
	server := &http.Server{Handler: localGuard(listener.Addr().String(), "", mux), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	go func() { _ = server.Serve(listener) }()
	return server, listener, nil
}

func (c *Controller) String() string {
	return fmt.Sprintf("cluster %s / three local processes", c.Config.Cluster)
}
