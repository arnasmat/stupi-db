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
	clusterSize  = 3
	logFileName  = "wal.db"
	termFileName = "term.db"
	tickInterval = 10 * time.Millisecond
)

type nodeFiles struct {
	store *bplustreestore.Store
	log   *wal.WAL
	terms *raft.FileTermStore
}

type runningCluster struct {
	leader *replicated.Replica
	nodes  []*raft.Node
	files  []nodeFiles

	stopTicking context.CancelFunc
	tickLoops   sync.WaitGroup
}

func openCluster(directory string, size int, create bool) (*runningCluster, error) {
	transport := raft.NewMemoryTransport()
	cluster := &runningCluster{}

	for id := 1; id <= size; id++ {
		files, err := openNodeFiles(filepath.Join(directory, fmt.Sprintf("node%d", id)), create)
		if err != nil {
			return nil, errors.Join(err, closeAll(cluster.files))
		}
		cluster.files = append(cluster.files, files)

		replica, err := replicated.NewReplica(id, peerIDs(id, size), transport, files.store, files.log, files.terms)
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
	cluster.startTicking(tickInterval)
	return cluster, nil
}

func (cluster *runningCluster) startTicking(interval time.Duration) {
	ctx, stop := context.WithCancel(context.Background())
	cluster.stopTicking = stop
	for _, node := range cluster.nodes {
		cluster.tickLoops.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			node.Run(ctx, ticker.C)
		})
	}
}

func (cluster *runningCluster) close() error {
	cluster.stopTicking()
	cluster.tickLoops.Wait()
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
	terms := raft.NewFileTermStore(filepath.Join(nodeDirectory, termFileName))
	return nodeFiles{store: store, log: log, terms: terms}, nil
}

func openStore(nodeDirectory string, create bool) (*bplustreestore.Store, error) {
	if create {
		return bplustreestore.Create(nodeDirectory, 8192)
	}
	return bplustreestore.Open(nodeDirectory)
}

func peerIDs(id, size int) []int {
	peers := make([]int, 0, size-1)
	for peerID := 1; peerID <= size; peerID++ {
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
