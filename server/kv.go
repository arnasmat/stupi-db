package server

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/server/kvpb"
)

var errNoLeader = errors.New("no leader right now (an election is probably running), try again")

// kvServer runs query lines on this node. Reads use this node's tree; commands only the
// leader can run (writes, cluster changes) are forwarded to the leader.
type kvServer struct {
	kvpb.UnimplementedKVServer
	engine    *query.Engine
	node      *raft.Node
	forwarder *forwarder
}

func (server *kvServer) Execute(ctx context.Context, req *kvpb.ExecuteRequest) (*kvpb.ExecuteResponse, error) {
	output, err := server.engine.Execute(req.GetLine())
	// A forwarded command is not forwarded again: if leadership moved meanwhile, the error goes back.
	if errors.Is(err, raft.ErrNotLeader) && !req.GetForwarded() {
		return server.forwardToLeader(ctx, req.GetLine())
	}
	if err != nil {
		return &kvpb.ExecuteResponse{Error: err.Error()}, nil
	}
	return &kvpb.ExecuteResponse{Output: output}, nil
}

func (server *kvServer) forwardToLeader(ctx context.Context, line string) (*kvpb.ExecuteResponse, error) {
	leaderAddress := server.node.Members()[server.node.Status().LeaderID]
	if leaderAddress == "" {
		return &kvpb.ExecuteResponse{Error: errNoLeader.Error()}, nil
	}
	resp, err := server.forwarder.execute(ctx, leaderAddress, line)
	if err != nil {
		return &kvpb.ExecuteResponse{Error: err.Error()}, nil
	}
	return resp, nil
}

// nodeStorage is what queries run against: reads from this node's tree,
// writes and cluster commands through its Raft node.
type nodeStorage struct {
	*replicated.Replica
}

func (storage nodeStorage) TransferLeadership(nodeID int) error {
	return storage.Node().TransferLeadership(nodeID)
}

func (storage nodeStorage) AddNode(address string) (int, error) {
	return storage.Node().AddMember(address)
}

func (storage nodeStorage) Nodes() []query.NodeInfo {
	status := storage.Node().Status()
	members := storage.Node().Members()
	nodes := make([]query.NodeInfo, 0, len(members))
	for _, id := range slices.Sorted(maps.Keys(members)) {
		nodes = append(nodes, query.NodeInfo{
			ID:       id,
			Address:  members[id],
			IsLeader: id == status.LeaderID,
			IsSelf:   id == status.ID,
		})
	}
	return nodes
}
