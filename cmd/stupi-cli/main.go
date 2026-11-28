package main

import (
	"fmt"
	"os"

	"github.com/arnasmat/stupi-db/internal/memstore"
	"github.com/arnasmat/stupi-db/internal/replicated"
	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/raft"
)

func main() {
	transport := raft.NewMemoryTransport()

	replica1 := replicated.NewReplica(1, []int{2, 3}, transport, memstore.New())
	replica2 := replicated.NewReplica(2, []int{1, 3}, transport, memstore.New())
	replica3 := replicated.NewReplica(3, []int{1, 2}, transport, memstore.New())

	transport.Register(replica1.Node())
	transport.Register(replica2.Node())
	transport.Register(replica3.Node())

	replica1.Node().BecomeLeader()

	engine := query.NewEngine(replica1)

	if err := runREPL(os.Stdin, os.Stdout, engine, "db> "); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
