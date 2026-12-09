package grpctransport

import (
	"fmt"
	"math"

	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/raft/raftpb"
	"github.com/arnasmat/stupi-db/wal"
)

func appendEntriesRequestToProto(req raft.AppendEntriesRequest) *raftpb.AppendEntriesRequest {
	return &raftpb.AppendEntriesRequest{
		Term:         req.Term,
		LeaderId:     int64(req.LeaderID),
		PrevLogIndex: req.PrevLogIndex,
		PrevLogTerm:  req.PrevLogTerm,
		Entries:      entriesToProto(req.Entries),
		LeaderCommit: req.LeaderCommit,
	}
}

func appendEntriesRequestFromProto(req *raftpb.AppendEntriesRequest) (raft.AppendEntriesRequest, error) {
	entries, err := entriesFromProto(req.GetEntries())
	if err != nil {
		return raft.AppendEntriesRequest{}, err
	}
	return raft.AppendEntriesRequest{
		Term:         req.GetTerm(),
		LeaderID:     int(req.GetLeaderId()),
		PrevLogIndex: req.GetPrevLogIndex(),
		PrevLogTerm:  req.GetPrevLogTerm(),
		Entries:      entries,
		LeaderCommit: req.GetLeaderCommit(),
	}, nil
}

func appendEntriesResponseToProto(resp raft.AppendEntriesResponse) *raftpb.AppendEntriesResponse {
	return &raftpb.AppendEntriesResponse{Term: resp.Term, Success: resp.Success, LastIndex: resp.LastIndex}
}

func appendEntriesResponseFromProto(resp *raftpb.AppendEntriesResponse) raft.AppendEntriesResponse {
	return raft.AppendEntriesResponse{Term: resp.GetTerm(), Success: resp.GetSuccess(), LastIndex: resp.GetLastIndex()}
}

func requestVoteRequestToProto(req raft.RequestVoteRequest) *raftpb.RequestVoteRequest {
	return &raftpb.RequestVoteRequest{
		Term:         req.Term,
		CandidateId:  int64(req.CandidateID),
		LastLogIndex: req.LastLogIndex,
		LastLogTerm:  req.LastLogTerm,
		PreVote:      req.PreVote,
	}
}

func requestVoteRequestFromProto(req *raftpb.RequestVoteRequest) raft.RequestVoteRequest {
	return raft.RequestVoteRequest{
		Term:         req.GetTerm(),
		CandidateID:  int(req.GetCandidateId()),
		LastLogIndex: req.GetLastLogIndex(),
		LastLogTerm:  req.GetLastLogTerm(),
		PreVote:      req.GetPreVote(),
	}
}

func requestVoteResponseToProto(resp raft.RequestVoteResponse) *raftpb.RequestVoteResponse {
	return &raftpb.RequestVoteResponse{Term: resp.Term, VoteGranted: resp.VoteGranted}
}

func requestVoteResponseFromProto(resp *raftpb.RequestVoteResponse) raft.RequestVoteResponse {
	return raft.RequestVoteResponse{Term: resp.GetTerm(), VoteGranted: resp.GetVoteGranted()}
}

func timeoutNowRequestToProto(req raft.TimeoutNowRequest) *raftpb.TimeoutNowRequest {
	return &raftpb.TimeoutNowRequest{Term: req.Term, LeaderId: int64(req.LeaderID)}
}

func timeoutNowRequestFromProto(req *raftpb.TimeoutNowRequest) raft.TimeoutNowRequest {
	return raft.TimeoutNowRequest{Term: req.GetTerm(), LeaderID: int(req.GetLeaderId())}
}

func joinRequestToProto(req raft.JoinRequest) *raftpb.JoinRequest {
	return &raftpb.JoinRequest{Term: req.Term, LeaderId: int64(req.LeaderID)}
}

func joinRequestFromProto(req *raftpb.JoinRequest) raft.JoinRequest {
	return raft.JoinRequest{Term: req.GetTerm(), LeaderID: int(req.GetLeaderId())}
}

func joinResponseToProto(resp raft.JoinResponse) *raftpb.JoinResponse {
	return &raftpb.JoinResponse{NodeId: int64(resp.NodeID)}
}

func joinResponseFromProto(resp *raftpb.JoinResponse) raft.JoinResponse {
	return raft.JoinResponse{NodeID: int(resp.GetNodeId())}
}

func entriesToProto(entries []wal.Entry) []*raftpb.Entry {
	converted := make([]*raftpb.Entry, len(entries))
	for i, entry := range entries {
		converted[i] = &raftpb.Entry{Index: entry.Index, Term: entry.Term, Type: uint32(entry.Type), Key: entry.Key, Value: entry.Value}
	}
	return converted
}

func entriesFromProto(entries []*raftpb.Entry) ([]wal.Entry, error) {
	converted := make([]wal.Entry, len(entries))
	for i, entry := range entries {
		if entry.GetType() > math.MaxUint8 {
			return nil, fmt.Errorf("grpctransport: entry %d has invalid type %d", entry.GetIndex(), entry.GetType())
		}
		converted[i] = wal.Entry{
			Index: entry.GetIndex(),
			Term:  entry.GetTerm(),
			Type:  wal.EntryType(entry.GetType()),
			Key:   entry.GetKey(),
			Value: entry.GetValue(),
		}
	}
	return converted, nil
}
