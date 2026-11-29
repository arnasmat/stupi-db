package replicated

import (
	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/db"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/wal"
)

type readOnlyDatabase interface {
	Get(key []byte) ([]byte, bool, error)
	GetRange(startKey, endKey []byte) ([]bplustree.Entry, error)
	Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error)
	Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error)
	ValidatePut(key, value []byte) error
}

type Replica struct {
	node     *raft.Node
	database readOnlyDatabase
}

func NewReplica(id int, peerIDs []int, transport raft.Transport, database *db.DB) *Replica {
	return &Replica{
		node:     raft.NewNode(id, peerIDs, transport, database),
		database: database,
	}
}

func (replica *Replica) Node() *raft.Node {
	return replica.node
}

func (replica *Replica) Get(key []byte) ([]byte, bool, error) {
	return replica.database.Get(key)
}

func (replica *Replica) GetRange(startKey, endKey []byte) ([]bplustree.Entry, error) {
	return replica.database.GetRange(startKey, endKey)
}

func (replica *Replica) Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	return replica.database.Traverse(startKey, pageSize)
}

func (replica *Replica) Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	return replica.database.Continue(cursor)
}

func (replica *Replica) Put(key, value []byte) error {
	if err := replica.database.ValidatePut(key, value); err != nil {
		return err
	}
	_, err := replica.node.Propose(wal.EntryPut, key, value)
	return err
}

func (replica *Replica) Delete(key []byte) (bool, error) {
	return replica.node.Propose(wal.EntryDelete, key, nil)
}
