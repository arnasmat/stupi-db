package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/arnasmat/stupi-db/db"
	"github.com/arnasmat/stupi-db/internal/replicated"
	"github.com/arnasmat/stupi-db/raft"
)

const nodeCount = 3

func openNodeDatabases(directory string, open func(nodeDirectory string) (*db.DB, error)) ([]*db.DB, error) {
	databases := make([]*db.DB, 0, nodeCount)
	for id := 1; id <= nodeCount; id++ {
		database, err := open(filepath.Join(directory, fmt.Sprintf("node%d", id)))
		if err != nil {
			return nil, errors.Join(err, closeAll(databases))
		}
		databases = append(databases, database)
	}
	return databases, nil
}

func startReplicas(databases []*db.DB) *replicated.Replica {
	transport := raft.NewMemoryTransport()

	var leader *replicated.Replica
	for index, database := range databases {
		id := index + 1
		replica := replicated.NewReplica(id, peerIDs(id, len(databases)), transport, database)
		transport.Register(replica.Node())
		if leader == nil {
			leader = replica
		}
	}

	leader.Node().BecomeLeader()
	return leader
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

func closeAll(databases []*db.DB) error {
	var err error
	for _, database := range databases {
		err = errors.Join(err, database.Close())
	}
	return err
}
