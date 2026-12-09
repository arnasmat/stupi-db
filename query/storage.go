package query

import "github.com/arnasmat/stupi-db/algorithms/bplustree"

type Storage interface {
	PageSize() (uint32, error)
	Get(key []byte) (value []byte, isFound bool, err error)
	Put(key, value []byte) error
	Delete(key []byte) (existed bool, err error)
	GetRange(startKey, endKey []byte) ([]bplustree.Entry, error)
	Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error)
	Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error)
}

type leadershipTransferer interface {
	TransferLeadership(nodeID int) error
}

type NodeInfo struct {
	ID        int
	Address   string
	IsLeader  bool
	IsLearner bool
	IsSelf    bool
}

type clusterManager interface {
	AddNode(address string) (nodeID int, err error)
	RemoveNode(nodeID int) error
	Nodes() []NodeInfo
}
