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

	replica1 := replicated.NewReplica(1, []int{2, 3}, transport, databases[0])
	replica2 := replicated.NewReplica(2, []int{1, 3}, transport, databases[1])
	replica3 := replicated.NewReplica(3, []int{1, 2}, transport, databases[2])

	transport.Register(replica1.Node())
	transport.Register(replica2.Node())
	transport.Register(replica3.Node())

	replica1.Node().BecomeLeader()
	return replica1
}

func closeAll(databases []*db.DB) error {
	var err error
	for _, database := range databases {
		err = errors.Join(err, database.Close())
	}
	return err
}
