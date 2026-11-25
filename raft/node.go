package raft

import (
	"bytes"
	"errors"

	"github.com/arnasmat/stupi-db/wal"
)

var (
	ErrNotLeader  = errors.New("raft: not the leader")
	ErrNoMajority = errors.New("raft: entry not replicated to a majority")
)

type Node struct {
	id          int
	role        role
	currentTerm uint64
	log         []wal.Entry
	commitIndex uint64
	peers       []*Node
}

type role int

const (
	follower  role = 0
	candidate role = 1
	leader    role = 2
)

func NewNode(id int) *Node {
	return &Node{id: id, role: follower}
}

func (node *Node) HandleAppendEntries(req AppendEntriesRequest) AppendEntriesResponse {
	if req.Term < node.currentTerm {
		return AppendEntriesResponse{Term: node.currentTerm, Success: false}
	}

	if req.Term > node.currentTerm {
		node.currentTerm = req.Term
		node.role = follower
	}

	term, ok := node.termAt(req.PrevLogIndex)
	if !ok || term != req.PrevLogTerm {
		return AppendEntriesResponse{Term: node.currentTerm, Success: false}
	}

	for i, entry := range req.Entries {
		existingTerm, exists := node.termAt(entry.Index)
		if exists && existingTerm == entry.Term {
			continue
		}
		if exists {
			node.log = node.log[:entry.Index-1]
		}
		node.log = append(node.log, req.Entries[i:]...)
		break
	}

	if req.LeaderCommit > node.commitIndex {
		lastNewIndex := req.PrevLogIndex + uint64(len(req.Entries))
		node.commitIndex = min(req.LeaderCommit, lastNewIndex)
	}

	return AppendEntriesResponse{Term: node.currentTerm, Success: true}
}

func (n *Node) Propose(t wal.EntryType, key, value []byte) error {
	if n.role != leader {
		return ErrNotLeader
	}

	prevIndex, prevTerm := n.lastIndex(), n.lastTerm()
	entry := wal.Entry{
		Index: prevIndex + 1,
		Term:  n.currentTerm,
		Type:  t,
		Key:   bytes.Clone(key),
		Value: bytes.Clone(value),
	}
	n.log = append(n.log, entry)

	req := AppendEntriesRequest{
		Term:         n.currentTerm,
		LeaderID:     n.id,
		PrevLogIndex: prevIndex,
		PrevLogTerm:  prevTerm,
		Entries:      []wal.Entry{entry},
		LeaderCommit: n.commitIndex,
	}

	acks := 1
	for _, peer := range n.peers {
		if peer.HandleAppendEntries(req).Success {
			acks++
		}
	}

	clusterSize := len(n.peers) + 1
	if acks <= clusterSize/2 {
		return ErrNoMajority
	}
	n.commitIndex = entry.Index
	return nil
}

func (n *Node) lastIndex() uint64 {
	if len(n.log) == 0 {
		return 0
	}
	return n.log[len(n.log)-1].Index
}

func (n *Node) lastTerm() uint64 {
	if len(n.log) == 0 {
		return 0
	}
	return n.log[len(n.log)-1].Term
}

func (n *Node) termAt(index uint64) (uint64, bool) {
	if index == 0 {
		return 0, true
	}
	if index > n.lastIndex() {
		return 0, false
	}
	return n.log[index-1].Term, true
}
