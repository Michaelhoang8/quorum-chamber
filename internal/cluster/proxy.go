package cluster

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

type Proxy struct {
	Config      LinkConfig
	target      string
	listener    net.Listener
	mu          sync.Mutex
	blocked     bool
	closed      bool
	connections map[net.Conn]bool
	wg          sync.WaitGroup
	bytes       atomic.Int64
	accepted    atomic.Int64
	dropped     atomic.Int64
}

type LinkView struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Address     string `json:"address"`
	Blocked     bool   `json:"blocked"`
	Connections int    `json:"connections"`
	Accepted    int64  `json:"accepted"`
	Dropped     int64  `json:"dropped"`
	Bytes       int64  `json:"bytes"`
}

type countedWriter struct {
	io.Writer
	bytes *atomic.Int64
}

func (w countedWriter) Write(data []byte) (int, error) {
	n, err := w.Writer.Write(data)
	w.bytes.Add(int64(n))
	return n, err
}

func NewProxy(c LinkConfig, target string) (*Proxy, error) {
	l, err := net.Listen("tcp", c.Address)
	if err != nil {
		return nil, err
	}
	p := &Proxy{Config: c, target: target, listener: l, connections: map[net.Conn]bool{}}
	p.wg.Add(1)
	go p.serve()
	return p, nil
}
func (p *Proxy) serve() {
	defer p.wg.Done()
	for {
		c, err := p.listener.Accept()
		if err != nil {
			return
		}
		p.wg.Add(1)
		go p.forward(c)
	}
}
func (p *Proxy) forward(a net.Conn) {
	defer p.wg.Done()
	defer a.Close()
	p.mu.Lock()
	if p.closed || p.blocked || len(p.connections) >= 32 {
		p.dropped.Add(1)
		p.mu.Unlock()
		return
	}
	p.connections[a] = true
	p.mu.Unlock()
	defer func() { p.mu.Lock(); delete(p.connections, a); p.mu.Unlock() }()
	b, err := net.DialTimeout("tcp", p.target, 300*time.Millisecond)
	if err != nil {
		return
	}
	defer b.Close()
	p.mu.Lock()
	if p.closed || p.blocked {
		p.dropped.Add(1)
		p.mu.Unlock()
		return
	}
	p.connections[b] = true
	p.accepted.Add(1)
	p.mu.Unlock()
	defer func() { p.mu.Lock(); delete(p.connections, b); p.mu.Unlock() }()
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(countedWriter{a, &p.bytes}, b)
		_ = a.Close()
		_ = b.Close()
		close(done)
	}()
	_, _ = io.Copy(countedWriter{b, &p.bytes}, a)
	_ = a.Close()
	_ = b.Close()
	<-done
}
func (p *Proxy) SetBlocked(block bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.blocked = block
	if block {
		for c := range p.connections {
			_ = c.Close()
		}
	}
}
func (p *Proxy) View() LinkView {
	p.mu.Lock()
	defer p.mu.Unlock()
	return LinkView{p.Config.From, p.Config.To, p.Config.Address, p.blocked, len(p.connections) / 2, p.accepted.Load(), p.dropped.Load(), p.bytes.Load()}
}
func (p *Proxy) Close() {
	p.mu.Lock()
	p.closed = true
	for c := range p.connections {
		_ = c.Close()
	}
	_ = p.listener.Close()
	p.mu.Unlock()
	p.wg.Wait()
}
