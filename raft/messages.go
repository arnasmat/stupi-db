package raft

import "github.com/arnasmat/stupi-db/wal"

type AppendEntriesRequest struct {
	Term         uint64
	LeaderID     int
	PrevLogIndex uint64
	PrevLogTerm  uint64
	Entries      []wal.Entry
	LeaderCommit uint64
}

type AppendEntriesResponse struct {
	Term      uint64
	Success   bool
	LastIndex uint64
}

type RequestVoteRequest struct {
	Term         uint64
	CandidateID  int
	LastLogIndex uint64
	LastLogTerm  uint64
	PreVote      bool
}

type RequestVoteResponse struct {
	Term        uint64
	VoteGranted bool
}

type TimeoutNowRequest struct {
	Term     uint64
	LeaderID int
}

type JoinRequest struct {
	Term     uint64
	LeaderID int
}

type JoinResponse struct {
	NodeID int
}
