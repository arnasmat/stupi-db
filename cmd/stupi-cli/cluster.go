package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/wal"
)

const (
	clusterSize       = 3
	logFileName       = "wal.db"
	termFileName      = "term.db"
	tickInterval      = 10 * time.Millisecond
	leaderWaitTimeout = 2 * time.Second
)

var errNoLeader = errors.New("no leader elected, a majority of nodes may be disconnected")

type nodeFiles struct {
	store *bplustreestore.Store
	log   *wal.WAL
	terms *raft.FileTermStore
}

type runningCluster struct {
	transport *raft.MemoryTransport
	replicas  []*replicated.Replica
	files     []nodeFiles
	nextRead  int

	stopTicking context.CancelFunc
	tickLoops   sync.WaitGroup
}

func openCluster(directory string, size int, create bool, pageSize uint32) (*runningCluster, error) {
	cluster := &runningCluster{transport: raft.NewMemoryTransport()}

	for id := 1; id <= size; id++ {
		files, err := openNodeFiles(filepath.Join(directory, fmt.Sprintf("node%d", id)), create, pageSize)
		if err != nil {
			return nil, errors.Join(err, closeAll(cluster.files))
		}
		cluster.files = append(cluster.files, files)

		replica, err := replicated.NewReplica(id, peerIDs(id, size), cluster.transport, files.store, files.log, files.terms)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("start node %d: %w", id, err), closeAll(cluster.files))
		}
		cluster.transport.Register(replica.Node())
		cluster.replicas = append(cluster.replicas, replica)
	}

	cluster.startTicking(tickInterval)
	return cluster, nil
}

func (cluster *runningCluster) startTicking(interval time.Duration) {
	ctx, stop := context.WithCancel(context.Background())
	cluster.stopTicking = stop
	for _, replica := range cluster.replicas {
		cluster.tickLoops.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			replica.Node().Run(ctx, ticker.C)
		})
	}
}

func (cluster *runningCluster) close() error {
	cluster.stopTicking()
	cluster.tickLoops.Wait()
	var finalHeartbeatErr error
	if leader := cluster.newestLeader(); leader != nil {
		finalHeartbeatErr = leader.Node().Heartbeat()
	}
	return errors.Join(finalHeartbeatErr, closeAll(cluster.files))
}

func (cluster *runningCluster) leader() (*replicated.Replica, error) {
	deadline := time.Now().Add(leaderWaitTimeout)
	for {
		if leader := cluster.newestLeader(); leader != nil {
			return leader, nil
		}
		if time.Now().After(deadline) {
			return nil, errNoLeader
		}
		time.Sleep(tickInterval)
	}
}

func (cluster *runningCluster) newestLeader() *replicated.Replica {
	var newest *replicated.Replica
	var newestTerm uint64
	for _, replica := range cluster.replicas {
		status := replica.Node().Status()
		if status.IsLeader && (newest == nil || status.Term > newestTerm) {
			newest, newestTerm = replica, status.Term
		}
	}
	return newest
}

func (cluster *runningCluster) TransferLeadership(nodeID int) error {
	leader, err := cluster.leader()
	if err != nil {
		return err
	}
	return leader.Node().TransferLeadership(nodeID)
}

func (cluster *runningCluster) anyReplica() *replicated.Replica {
	replica := cluster.replicas[cluster.nextRead]
	cluster.nextRead = (cluster.nextRead + 1) % len(cluster.replicas)
	return replica
}

func (cluster *runningCluster) PageSize() (uint32, error) {
	return cluster.replicas[0].PageSize()
}

func (cluster *runningCluster) Get(key []byte) ([]byte, bool, error) {
	return cluster.anyReplica().Get(key)
}

func (cluster *runningCluster) GetRange(startKey, endKey []byte) ([]bplustree.Entry, error) {
	return cluster.anyReplica().GetRange(startKey, endKey)
}

func (cluster *runningCluster) Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	return cluster.anyReplica().Traverse(startKey, pageSize)
}

func (cluster *runningCluster) Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	return cluster.anyReplica().Continue(cursor)
}

func (cluster *runningCluster) Put(key, value []byte) error {
	leader, err := cluster.leader()
	if err != nil {
		return err
	}
	return leader.Put(key, value)
}

func (cluster *runningCluster) Delete(key []byte) (bool, error) {
	leader, err := cluster.leader()
	if err != nil {
		return false, err
	}
	return leader.Delete(key)
}

func openNodeFiles(nodeDirectory string, create bool, pageSize uint32) (nodeFiles, error) {
	store, err := openStore(nodeDirectory, create, pageSize)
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

func openStore(nodeDirectory string, create bool, pageSize uint32) (*bplustreestore.Store, error) {
	if create {
		return bplustreestore.Create(nodeDirectory, pageSize)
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
