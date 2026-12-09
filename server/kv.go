package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/server/kvpb"
)

var errNoLeader = errors.New("this node has not heard from a leader recently: an election may be running (try again in a few seconds), or this node may have been removed from the cluster (check NODES on another node)")

const pageSizeTimeout = 2 * time.Second

type kvServer struct {
	kvpb.UnimplementedKVServer
	engine    *query.Engine
	replica   *replicated.Replica
	forwarder *forwarder
}

func (server *kvServer) Execute(ctx context.Context, req *kvpb.ExecuteRequest) (*kvpb.ExecuteResponse, error) {
	output, err := server.engine.Execute(req.GetLine())
	if errors.Is(err, raft.ErrNotLeader) && !req.GetForwarded() {
		return server.forwardToLeader(ctx, req.GetLine())
	}
	if err != nil {
		return &kvpb.ExecuteResponse{Error: err.Error()}, nil
	}
	return &kvpb.ExecuteResponse{Output: output}, nil
}

func (server *kvServer) PageSize(context.Context, *kvpb.PageSizeRequest) (*kvpb.PageSizeResponse, error) {
	pageSize, err := server.replica.PageSize()
	if err != nil {
		return nil, err
	}
	return &kvpb.PageSizeResponse{PageSize: pageSize}, nil
}

func (server *kvServer) forwardToLeader(ctx context.Context, line string) (*kvpb.ExecuteResponse, error) {
	node := server.replica.Node()
	leaderAddress := node.Members()[node.Status().LeaderID]
	if leaderAddress == "" {
		return &kvpb.ExecuteResponse{Error: errNoLeader.Error()}, nil
	}
	resp, err := server.forwarder.execute(ctx, leaderAddress, line)
	if err != nil {
		return &kvpb.ExecuteResponse{Error: err.Error()}, nil
	}
	return resp, nil
}

type nodeStorage struct {
	*replicated.Replica
	forwarder *forwarder
}

func (storage nodeStorage) TransferLeadership(nodeID int) error {
	return storage.Node().TransferLeadership(nodeID)
}

func (storage nodeStorage) AddNode(address string) (int, error) {
	if !storage.Node().Status().IsLeader {
		return 0, raft.ErrNotLeader
	}
	if err := storage.checkPageSize(address); err != nil {
		return 0, err
	}
	return storage.Node().AddMember(address)
}

func (storage nodeStorage) checkPageSize(address string) error {
	own, err := storage.PageSize()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), pageSizeTimeout)
	defer cancel()
	theirs, err := storage.forwarder.pageSize(ctx, address)
	if err != nil {
		return err
	}
	if theirs != own {
		return fmt.Errorf("%s uses page size %d but the cluster uses %d, delete its data and restart it with -page-size %d", address, theirs, own, own)
	}
	return nil
}

func (storage nodeStorage) RemoveNode(nodeID int) error {
	return storage.Node().RemoveMember(nodeID)
}

func (storage nodeStorage) Nodes() []query.NodeInfo {
	status := storage.Node().Status()
	all := storage.Node().Members()
	learners := storage.Node().Learners()
	maps.Copy(all, learners)
	nodes := make([]query.NodeInfo, 0, len(all))
	for _, id := range slices.Sorted(maps.Keys(all)) {
		_, isLearner := learners[id]
		nodes = append(nodes, query.NodeInfo{
			ID:        id,
			Address:   all[id],
			IsLeader:  id == status.LeaderID,
			IsLearner: isLearner,
			IsSelf:    id == status.ID,
		})
	}
	return nodes
}
