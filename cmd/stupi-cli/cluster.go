package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/wal"
)

const (
	nodeCount   = 3
	logFileName = "wal.db"
)

type nodeFiles struct {
	store *bplustreestore.Store
	log   *wal.WAL
}

func openCluster(directory string, count int, create bool) (*replicated.Replica, []nodeFiles, error) {
	transport := raft.NewMemoryTransport()
	files := make([]nodeFiles, 0, count)
	var leader *replicated.Replica

	for id := 1; id <= count; id++ {
		node, err := openNodeFiles(filepath.Join(directory, fmt.Sprintf("node%d", id)), create)
		if err != nil {
			return nil, nil, errors.Join(err, closeAll(files))
		}
		files = append(files, node)

		replica, err := replicated.NewReplica(id, peerIDs(id, count), transport, node.store, node.log)
		if err != nil {
			return nil, nil, errors.Join(fmt.Errorf("start node %d: %w", id, err), closeAll(files))
		}
		transport.Register(replica.Node())
		if leader == nil {
			leader = replica
		}
	}

	leader.Node().BecomeLeader()
	return leader, files, nil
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
