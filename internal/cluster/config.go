package cluster

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

type Member struct {
	ID   string `json:"id"`
	HTTP string `json:"http"`
	Raft string `json:"raft"`
}
type LinkConfig struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Address string `json:"address"`
}
type Config struct {
	Format  string       `json:"format"`
	Cluster string       `json:"cluster"`
	Members []Member     `json:"members"`
	Links   []LinkConfig `json:"links"`
}

func nonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func loopback(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && host == "127.0.0.1"
}
func (c Config) Member(id string) (Member, bool) {
	for _, m := range c.Members {
		if m.ID == id {
			return m, true
		}
	}
	return Member{}, false
}
func (c Config) Validate() error {
	if c.Format != "quorum-config-v1" || len(c.Cluster) != 32 || len(c.Members) != 3 || len(c.Links) != 6 {
		return errors.New("invalid fixed-membership configuration")
	}
	seen := map[string]bool{}
	pairs := map[string]bool{}
	for i, m := range c.Members {
		if m.ID != fmt.Sprintf("n%d", i+1) || !loopback(m.HTTP) || !loopback(m.Raft) || seen[m.HTTP] || seen[m.Raft] || m.HTTP == m.Raft {
			return errors.New("invalid or repeated member address")
		}
		seen[m.HTTP] = true
		seen[m.Raft] = true
	}
	for _, l := range c.Links {
		_, a := c.Member(l.From)
		_, b := c.Member(l.To)
		key := l.From + ">" + l.To
		if !a || !b || l.From == l.To || !loopback(l.Address) || seen[l.Address] || pairs[key] {
			return errors.New("invalid link route")
		}
		seen[l.Address] = true
		pairs[key] = true
	}
	return nil
}

func OpenConfig(dir string) (Config, error) {
	var c Config
	path := filepath.Join(dir, "cluster.json")
	data, err := os.ReadFile(path)
	if err == nil {
		if err = Decode(data, &c); err != nil {
			return c, err
		}
		return c, c.Validate()
	}
	if !os.IsNotExist(err) {
		return c, err
	}
	c = Config{Format: "quorum-config-v1", Cluster: nonce()}
	// Keep reservations open until all addresses have been chosen. Children bind
	// after release; a bind race fails startup rather than commandeering a port.
	var reservations []net.Listener
	defer func() {
		for _, l := range reservations {
			_ = l.Close()
		}
	}()
	reserve := func() (string, error) {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			return "", e
		}
		reservations = append(reservations, l)
		return l.Addr().String(), nil
	}
	for i := 1; i <= 3; i++ {
		h, e := reserve()
		if e != nil {
			return c, e
		}
		r, e := reserve()
		if e != nil {
			return c, e
		}
		c.Members = append(c.Members, Member{fmt.Sprintf("n%d", i), h, r})
	}
	for _, a := range c.Members {
		for _, b := range c.Members {
			if a.ID == b.ID {
				continue
			}
			addr, e := reserve()
			if e != nil {
				return c, e
			}
			c.Links = append(c.Links, LinkConfig{a.ID, b.ID, addr})
		}
	}
	data, err = json.MarshalIndent(c, "", "  ")
	if err != nil {
		return c, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return c, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return c, err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	return c, err
}
