package grpctransport

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/raft/raftpb"
)

type server struct {
	raftpb.UnimplementedRaftServer
	node *raft.Node
}

func Register(grpcServer *grpc.Server, node *raft.Node) {
	raftpb.RegisterRaftServer(grpcServer, &server{node: node})
}

func (server *server) AppendEntries(_ context.Context, req *raftpb.AppendEntriesRequest) (*raftpb.AppendEntriesResponse, error) {
	appendEntries, err := appendEntriesRequestFromProto(req)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return appendEntriesResponseToProto(server.node.HandleAppendEntries(appendEntries)), nil
}

func (server *server) RequestVote(_ context.Context, req *raftpb.RequestVoteRequest) (*raftpb.RequestVoteResponse, error) {
	return requestVoteResponseToProto(server.node.HandleRequestVote(requestVoteRequestFromProto(req))), nil
}

func (server *server) TimeoutNow(_ context.Context, req *raftpb.TimeoutNowRequest) (*raftpb.TimeoutNowResponse, error) {
	if err := server.node.HandleTimeoutNow(timeoutNowRequestFromProto(req)); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &raftpb.TimeoutNowResponse{}, nil
}

func (server *server) Join(_ context.Context, req *raftpb.JoinRequest) (*raftpb.JoinResponse, error) {
	resp, err := server.node.HandleJoin(joinRequestFromProto(req))
	if errors.Is(err, raft.ErrNotEmpty) {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return joinResponseToProto(resp), nil
}
