package replicated

import (
	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/wal"
)

type readOnlyStore interface {
	PageSize() (uint32, error)
	Get(key []byte) ([]byte, bool, error)
	GetRange(startKey, endKey []byte) ([]bplustree.Entry, error)
	Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error)
	Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error)
	ValidatePut(key, value []byte) error
}

type Replica struct {
	node  *raft.Node
	store readOnlyStore
}

func NewReplica(id int, address string, peerIDs []int, transport raft.Transport, store *bplustreestore.Store, logStore raft.LogStore, termStore raft.TermStore) (*Replica, error) {
	applied, err := store.AppliedIndex()
	if err != nil {
		return nil, err
	}
	node, err := raft.NewNode(id, address, peerIDs, transport, store, logStore, termStore, applied)
	if err != nil {
		return nil, err
	}
	return &Replica{node: node, store: store}, nil
}

func (replica *Replica) Node() *raft.Node {
	return replica.node
}

func (replica *Replica) PageSize() (uint32, error) {
	return replica.store.PageSize()
}

func (replica *Replica) Get(key []byte) ([]byte, bool, error) {
	return replica.store.Get(key)
}

func (replica *Replica) GetRange(startKey, endKey []byte) ([]bplustree.Entry, error) {
	return replica.store.GetRange(startKey, endKey)
}

func (replica *Replica) Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	return replica.store.Traverse(startKey, pageSize)
}

func (replica *Replica) Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	return replica.store.Continue(cursor)
}

func (replica *Replica) Put(key, value []byte) error {
	if err := replica.store.ValidatePut(key, value); err != nil {
		return err
	}
	_, err := replica.node.Propose(wal.EntryPut, key, value)
	return err
}

func (replica *Replica) Delete(key []byte) (bool, error) {
	return replica.node.Propose(wal.EntryDelete, key, nil)
}
