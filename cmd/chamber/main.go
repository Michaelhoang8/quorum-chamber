package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/Michaelhoang8/quorum-chamber/internal/cluster"
)

func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: chamber serve|node --workspace PATH [--port 8905]")
	}
	mode := os.Args[1]
	flags := flag.NewFlagSet(mode, flag.ContinueOnError)
	workspace := flags.String("workspace", ".runtime/demo", "owned durable workspace")
	port := flags.Int("port", 8905, "loopback controller port")
	id := flags.String("id", "", "fixed node id")
	web := flags.String("web", "web", "web asset directory")
	if err := flags.Parse(os.Args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	dir, err := filepath.Abs(*workspace)
	if err != nil {
		return err
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	if mode == "node" {
		n, err := cluster.StartNode(dir, *id)
		if err != nil {
			return err
		}
		defer n.Close()
		parentGone := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(parentGone) }()
		select {
		case <-stop:
		case <-parentGone:
		}
		return nil
	}
	if mode != "serve" {
		return fmt.Errorf("unknown mode %q", mode)
	}
	c, err := cluster.StartController(dir)
	if err != nil {
		return err
	}
	defer c.Close()
	server, listener, err := cluster.ServeController(c, fmt.Sprintf("127.0.0.1:%d", *port), *web)
	if err != nil {
		return err
	}
	fmt.Printf("http://%s\n%s\n", listener.Addr(), c)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	return server.Close()
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
