package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/wal"
)

const (
	nodeCount         = 3
	logFileName       = "wal.db"
	heartbeatInterval = 50 * time.Millisecond
)

type nodeFiles struct {
	store *bplustreestore.Store
	log   *wal.WAL
}

type runningCluster struct {
	leader *replicated.Replica
	nodes  []*raft.Node
	files  []nodeFiles

	stopHeartbeats context.CancelFunc
	heartbeats     sync.WaitGroup
}

func openCluster(directory string, count int, create bool) (*runningCluster, error) {
	transport := raft.NewMemoryTransport()
	cluster := &runningCluster{}

	for id := 1; id <= count; id++ {
		files, err := openNodeFiles(filepath.Join(directory, fmt.Sprintf("node%d", id)), create)
		if err != nil {
			return nil, errors.Join(err, closeAll(cluster.files))
		}
		cluster.files = append(cluster.files, files)

		replica, err := replicated.NewReplica(id, peerIDs(id, count), transport, files.store, files.log)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("start node %d: %w", id, err), closeAll(cluster.files))
		}
		transport.Register(replica.Node())
		cluster.nodes = append(cluster.nodes, replica.Node())
		if cluster.leader == nil {
			cluster.leader = replica
		}
	}

	cluster.leader.Node().BecomeLeader()
	cluster.startHeartbeats(heartbeatInterval)
	return cluster, nil
}

func (cluster *runningCluster) startHeartbeats(interval time.Duration) {
	ctx, stop := context.WithCancel(context.Background())
	cluster.stopHeartbeats = stop
	for _, node := range cluster.nodes {
		cluster.heartbeats.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			node.Run(ctx, ticker.C)
		})
	}
}

func (cluster *runningCluster) close() error {
	cluster.stopHeartbeats()
	cluster.heartbeats.Wait()
	finalHeartbeatErr := cluster.leader.Node().Heartbeat()
	return errors.Join(finalHeartbeatErr, closeAll(cluster.files))
}

func openNodeFiles(nodeDirectory string, create bool) (nodeFiles, error) {
	store, err := openStore(nodeDirectory, create)
	if err != nil {
		return nodeFiles{}, err
	}
	log, _, err := wal.Open(filepath.Join(nodeDirectory, logFileName))
	if err != nil {
		return nodeFiles{}, errors.Join(err, store.Close())
	}
	return nodeFiles{store: store, log: log}, nil
}

func openStore(nodeDirectory string, create bool) (*bplustreestore.Store, error) {
	if create {
		return bplustreestore.Create(nodeDirectory, 8192)
	}
	return bplustreestore.Open(nodeDirectory)
}

func peerIDs(id, count int) []int {
	peers := make([]int, 0, count-1)
	for peerID := 1; peerID <= count; peerID++ {
		if peerID != id {
			peers = append(peers, peerID)
		}
	}
	return peers
}

func closeAll(files []nodeFiles) error {
	var err error
	for _, node := range files {
		err = errors.Join(err, node.store.Close(), node.log.Close())
	}
	return err
}
