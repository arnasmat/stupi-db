package raft

import "errors"

var ErrUnreachable = errors.New("raft: peer unreachable")

type Transport interface {
	AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error)
	RequestVote(peerID int, req RequestVoteRequest) (RequestVoteResponse, error)
	TimeoutNow(peerID int, req TimeoutNowRequest) error
}
