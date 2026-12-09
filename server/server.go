package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"google.golang.org/grpc"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/config"
	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/raft/grpctransport"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/server/kvpb"
	"github.com/arnasmat/stupi-db/wal"
)

const (
	tickInterval  = 10 * time.Millisecond
	logFileName   = "wal.db"
	stateFileName = "raft-state.json"
)

type Config struct {
	Dir       string
	Listen    string
	Advertise string
	PageSize  uint32
}

type Server struct {
	replica    *replicated.Replica
	address    string
	grpcServer *grpc.Server

	stopTicking context.CancelFunc
	ticking     sync.WaitGroup

	closers []func() error
}

func Start(cfg Config) (_ *Server, err error) {
	server := &Server{}
	defer func() {
		if err != nil {
			err = errors.Join(err, server.closeResources())
		}
	}()

	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("server: create %s: %w", cfg.Dir, err)
	}
	id, err := loadOrCreateID(cfg.Dir)
	if err != nil {
		return nil, err
	}

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return nil, fmt.Errorf("server: listen on %s: %w", cfg.Listen, err)
	}
	server.closers = append(server.closers, ignoreClosed(listener.Close))
	server.address, err = advertisedAddress(cfg, listener.Addr())
	if err != nil {
		return nil, err
	}

	store, err := openOrCreateStore(cfg.Dir, cfg.PageSize)
	if err != nil {
		return nil, err
	}
	server.closers = append(server.closers, store.Close)
	log, _, err := wal.Open(filepath.Join(cfg.Dir, logFileName))
	if err != nil {
		return nil, err
	}
	server.closers = append(server.closers, log.Close)
	transport := grpctransport.NewClient()
	server.closers = append(server.closers, server.waitForBackgroundSends, transport.Close)

	state := raft.NewFileStateStore(filepath.Join(cfg.Dir, stateFileName))
	server.replica, err = replicated.NewReplica(id, server.address, transport, store, log, state)
	if err != nil {
		return nil, err
	}

	forwarder := newForwarder()
	server.closers = append(server.closers, forwarder.Close)

	server.grpcServer = grpc.NewServer()
	grpctransport.Register(server.grpcServer, server.replica.Node())
	kvpb.RegisterKVServer(server.grpcServer, &kvServer{
		engine:    query.NewEngine(nodeStorage{Replica: server.replica, forwarder: forwarder}),
		replica:   server.replica,
		forwarder: forwarder,
	})
	go func() { _ = server.grpcServer.Serve(listener) }()

	ctx, stop := context.WithCancel(context.Background())
	server.stopTicking = stop
	server.ticking.Go(func() {
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()
		server.replica.Node().Run(ctx, ticker.C)
	})
	return server, nil
}

func (server *Server) Address() string {
	return server.address
}

func (server *Server) Node() *raft.Node {
	return server.replica.Node()
}

func (server *Server) Close() error {
	server.grpcServer.GracefulStop()
	server.stopTicking()
	server.ticking.Wait()
	return server.closeResources()
}

func (server *Server) waitForBackgroundSends() error {
	if server.replica != nil {
		server.replica.Node().WaitForBackgroundSends()
	}
	return nil
}

func (server *Server) closeResources() error {
	var err error
	for _, closeResource := range slices.Backward(server.closers) {
		err = errors.Join(err, closeResource())
	}
	server.closers = nil
	return err
}

func openOrCreateStore(dir string, pageSize uint32) (*bplustreestore.Store, error) {
	store, err := bplustreestore.Open(dir)
	if !errors.Is(err, os.ErrNotExist) {
		return store, err
	}
	if pageSize == 0 {
		pageSize, err = config.PageSize()
		if err != nil {
			return nil, fmt.Errorf("server: read page size: %w", err)
		}
	}
	return bplustreestore.Create(dir, pageSize)
}

func advertisedAddress(cfg Config, listening net.Addr) (string, error) {
	if cfg.Advertise != "" {
		return cfg.Advertise, nil
	}
	host, _, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return "", fmt.Errorf("server: listen address %q: %w", cfg.Listen, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		return "", fmt.Errorf("server: listening on all interfaces (%s), set the address other nodes should use to reach this node", cfg.Listen)
	}
	_, port, err := net.SplitHostPort(listening.String())
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(host, port), nil
}

func ignoreClosed(closeListener func() error) func() error {
	return func() error {
		if err := closeListener(); err != nil && !errors.Is(err, net.ErrClosed) {
			return err
		}
		return nil
	}
}
