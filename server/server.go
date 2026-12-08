// Package server runs one database node: its storage, its Raft node, and the gRPC
// services other nodes (Raft) and clients (KV) talk to.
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
	tickInterval = 10 * time.Millisecond
	logFileName  = "wal.db"
	termFileName = "term.db"
)

type Config struct {
	// Dir holds the node's data; it is created on first start.
	Dir string
	// Listen is the address to accept connections on, e.g. localhost:5001 or 0.0.0.0:5001.
	Listen string
	// Advertise is the address other nodes and clients use to reach this node.
	// Empty means the address the node listens on.
	Advertise string
}

type Server struct {
	replica    *replicated.Replica
	address    string
	grpcServer *grpc.Server

	stopTicking context.CancelFunc
	ticking     sync.WaitGroup

	// closers release resources in reverse order of opening.
	closers []func() error
}

// Start opens (or creates) the node's data in cfg.Dir and starts serving.
// A node with no history is a single-node cluster until another cluster adds it.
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

	store, err := openOrCreateStore(cfg.Dir)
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
	server.closers = append(server.closers, transport.Close)

	terms := raft.NewFileTermStore(filepath.Join(cfg.Dir, termFileName))
	server.replica, err = replicated.NewReplica(id, server.address, nil, transport, store, log, terms)
	if err != nil {
		return nil, err
	}

	forwarder := newForwarder()
	server.closers = append(server.closers, forwarder.Close)

	server.grpcServer = grpc.NewServer()
	grpctransport.Register(server.grpcServer, server.replica.Node())
	kvpb.RegisterKVServer(server.grpcServer, &kvServer{
		engine:    query.NewEngine(nodeStorage{server.replica}),
		node:      server.replica.Node(),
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

// Address is where other nodes and clients reach this node.
func (server *Server) Address() string {
	return server.address
}

func (server *Server) Node() *raft.Node {
	return server.replica.Node()
}

// Close stops serving, waits for in-flight requests, and closes the node's files.
func (server *Server) Close() error {
	server.grpcServer.GracefulStop()
	server.stopTicking()
	server.ticking.Wait()
	return server.closeResources()
}

func (server *Server) closeResources() error {
	var err error
	for _, closeResource := range slices.Backward(server.closers) {
		err = errors.Join(err, closeResource())
	}
	server.closers = nil
	return err
}

func openOrCreateStore(dir string) (*bplustreestore.Store, error) {
	store, err := bplustreestore.Open(dir)
	if !errors.Is(err, os.ErrNotExist) {
		return store, err
	}
	pageSize, err := config.PageSize()
	if err != nil {
		return nil, fmt.Errorf("server: read page size: %w", err)
	}
	return bplustreestore.Create(dir, pageSize)
}

// advertisedAddress is cfg.Advertise, or the host from cfg.Listen as written (so "localhost"
// stays "localhost") with the port actually bound (which differs when listening on port 0).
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

// ignoreClosed lets the listener be closed both by the gRPC server and on cleanup.
func ignoreClosed(closeListener func() error) func() error {
	return func() error {
		if err := closeListener(); err != nil && !errors.Is(err, net.ErrClosed) {
			return err
		}
		return nil
	}
}
