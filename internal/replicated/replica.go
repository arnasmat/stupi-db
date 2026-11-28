package replicated

import (
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/wal"
)

type localStorage interface {
	raft.StateMachine
	Get(key []byte) ([]byte, bool, error)
}

type Replica struct {
	node  *raft.Node
	local localStorage
}

func NewReplica(id int, peerIDs []int, transport raft.Transport, local localStorage) *Replica {
	return &Replica{
		node:  raft.NewNode(id, peerIDs, transport, local),
		local: local,
	}
}

func (replica *Replica) Node() *raft.Node {
	return replica.node
}

func (replica *Replica) Get(key []byte) ([]byte, bool, error) {
	return replica.local.Get(key)
}

func (replica *Replica) Put(key, value []byte) error {
	return replica.node.Propose(wal.EntryPut, key, value)
}

func (replica *Replica) Delete(key []byte) (bool, error) {
	_, found, err := replica.local.Get(key)
	if err != nil || !found {
		return false, err
	}
	if err := replica.node.Propose(wal.EntryDelete, key, nil); err != nil {
		return false, err
	}
	return true, nil
}
