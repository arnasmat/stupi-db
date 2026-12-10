package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/arnasmat/stupi-db/config"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/server"
)

const statusPollInterval = 100 * time.Millisecond

func main() {
	var cfg server.Config
	useDefaults := flag.Bool("default", false, "skip setup and use flags, stupi.conf, or defaults")
	flag.StringVar(&cfg.Dir, "dir", "stupi.db", "data directory, created on first start")
	flag.StringVar(&cfg.Listen, "listen", "localhost:6969", "address to accept connections on; use 0.0.0.0:<port> or a VPN address to accept other machines")
	flag.StringVar(&cfg.Advertise, "advertise", "", "address other nodes and clients use to reach this node (default: the listen address)")
	flag.Func("page-size", "page size in bytes when creating a new database; a power of 2, at least 2048 (default: PAGESIZE from stupi.conf, or 8192)", func(value string) error {
		pageSize, err := config.ParsePageSize(value)
		cfg.PageSize = pageSize
		return err
	})
	flag.Parse()

	if err := run(cfg, *useDefaults); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cfg server.Config, useDefaults bool) error {
	interactive := !useDefaults && term.IsTerminal(int(os.Stdin.Fd()))
	shouldStart, err := prepareDatabaseCreation(os.Stdin, os.Stdout, &cfg, interactive)
	if err != nil || !shouldStart {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	node, err := server.Start(cfg)
	if err != nil {
		return err
	}
	fmt.Printf("node %d listening on %s, data in %s\n", node.Node().Status().ID, node.Address(), cfg.Dir)

	reportLeaderChanges(ctx, node.Node())

	fmt.Println("shutting down")
	return node.Close()
}

func reportLeaderChanges(ctx context.Context, node *raft.Node) {
	ticker := time.NewTicker(statusPollInterval)
	defer ticker.Stop()
	var last raft.Status
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			status := node.Status()
			if status.LeaderID == last.LeaderID && status.Term == last.Term {
				continue
			}
			last = status
			switch {
			case status.IsLeader:
				fmt.Printf("this node is the leader (term %d)\n", status.Term)
			case status.LeaderID != 0:
				fmt.Printf("node %d is the leader (term %d)\n", status.LeaderID, status.Term)
			}
		}
	}
}
