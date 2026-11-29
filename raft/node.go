package raft

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/arnasmat/stupi-db/wal"
)

var (
	ErrNotLeader              = errors.New("raft: not the leader")
	ErrNotConfirmedByMajority = errors.New("raft: write not confirmed by a majority, nodes unreachable or too slow; it could be applied if they catch up, or dropped if leadership changes first (safe to retry)")
)

type StateMachine interface {
	Apply(entry wal.Entry) (existed bool, err error)
}

type Node struct {
	id          int
	role        role
	currentTerm uint64
	log         []wal.Entry
	commitIndex uint64
	lastApplied uint64

	lastApplyExisted bool

	peerIDs      []int
	transport    Transport
	stateMachine StateMachine

	nextIndex  map[int]uint64
	matchIndex map[int]uint64
}

type role int

const (
	follower  role = 0
	candidate role = 1
	leader    role = 2
)

func NewNode(id int, peerIDs []int, transport Transport, stateMachine StateMachine) *Node {
	return &Node{
		id:           id,
		role:         follower,
		peerIDs:      slices.Clone(peerIDs),
		transport:    transport,
		stateMachine: stateMachine,
		nextIndex:    make(map[int]uint64),
		matchIndex:   make(map[int]uint64),
	}
}

func (node *Node) BecomeLeader() {
	node.role = leader
	for _, peerID := range node.peerIDs {
		node.nextIndex[peerID] = node.lastIndex() + 1
		node.matchIndex[peerID] = 0
	}
}

func (node *Node) HandleAppendEntries(req AppendEntriesRequest) AppendEntriesResponse {
	if node.isFromOutdatedLeader(req.Term) {
		return node.reply(false)
	}
	node.adoptNewerTerm(req.Term)

	if !node.hasEntry(req.PrevLogIndex, req.PrevLogTerm) {
		return node.reply(false)
	}

	node.mergeEntries(req.Entries)
	node.followLeaderCommit(req.LeaderCommit, req.PrevLogIndex+uint64(len(req.Entries)))

	if err := node.applyCommitted(); err != nil {
		log.Printf("raft: node %d: %v (will retry on next message)", node.id, err)
	}
	return node.reply(true)
}

func (node *Node) isFromOutdatedLeader(term uint64) bool {
	return term < node.currentTerm
}

func (node *Node) adoptNewerTerm(term uint64) bool {
	if term <= node.currentTerm {
		return false
	}
	node.currentTerm = term
	node.role = follower
	return true
}

func (node *Node) hasEntry(index, term uint64) bool {
	existingTerm, ok := node.termAt(index)
	return ok && existingTerm == term
}

func (node *Node) mergeEntries(entries []wal.Entry) {
	for i, entry := range entries {
		if node.hasEntry(entry.Index, entry.Term) {
			continue
		}
		if entry.Index <= node.lastIndex() {
			node.log = node.log[:entry.Index-1]
		}
		node.log = append(node.log, entries[i:]...)
		return
	}
}

func (node *Node) followLeaderCommit(leaderCommit, lastNewIndex uint64) {
	node.commitIndex = max(node.commitIndex, min(leaderCommit, lastNewIndex))
}

func (node *Node) reply(success bool) AppendEntriesResponse {
	return AppendEntriesResponse{Term: node.currentTerm, Success: success, LastIndex: node.lastIndex()}
}

func (node *Node) Propose(entryType wal.EntryType, key, value []byte) (existed bool, err error) {
	if node.role != leader {
		return false, ErrNotLeader
	}

	entry := wal.Entry{
		Index: node.lastIndex() + 1,
		Term:  node.currentTerm,
		Type:  entryType,
		Key:   bytes.Clone(key),
		Value: bytes.Clone(value),
	}
	node.log = append(node.log, entry)

	if err := node.replicateAndCommit(); err != nil {
		return false, err
	}

	if node.role != leader {
		return false, ErrNotLeader
	}
	if node.commitIndex < entry.Index {
		return false, ErrNotConfirmedByMajority
	}
	return node.lastApplyExisted, nil
}

func (node *Node) replicateAndCommit() error {
	for _, peerID := range node.peerIDs {
		if node.role != leader {
			break
		}
		node.replicateTo(peerID)
	}
	node.commitFromMajority()
	return node.applyCommitted()
}

func (node *Node) replicateTo(peerID int) {
	for {
		req := node.requestFor(peerID)

		resp, err := node.transport.AppendEntries(peerID, req)
		if err != nil {
			return
		}
		if node.adoptNewerTerm(resp.Term) {
			return
		}
		if resp.Success {
			node.recordMatch(peerID, req.PrevLogIndex+uint64(len(req.Entries)))
			return
		}
		if !node.moveNextIndexBack(peerID, resp.LastIndex) {
			return
		}
	}
}

func (node *Node) requestFor(peerID int) AppendEntriesRequest {
	prevIndex := node.nextIndex[peerID] - 1
	prevTerm, _ := node.termAt(prevIndex)
	return AppendEntriesRequest{
		Term:         node.currentTerm,
		LeaderID:     node.id,
		PrevLogIndex: prevIndex,
		PrevLogTerm:  prevTerm,
		Entries:      slices.Clone(node.log[prevIndex:]),
		LeaderCommit: node.commitIndex,
	}
}

func (node *Node) recordMatch(peerID int, index uint64) {
	node.matchIndex[peerID] = index
	node.nextIndex[peerID] = index + 1
}

func (node *Node) moveNextIndexBack(peerID int, peerLastIndex uint64) bool {
	next := node.nextIndex[peerID]
	if next == 1 {
		return false
	}
	node.nextIndex[peerID] = max(1, min(next-1, peerLastIndex+1))
	return true
}

func (node *Node) commitFromMajority() {
	for index := node.lastIndex(); index > node.commitIndex; index-- {
		if term, _ := node.termAt(index); term != node.currentTerm {
			return
		}
		if node.isOnMajority(index) {
			node.commitIndex = index
			return
		}
	}
}

func (node *Node) isOnMajority(index uint64) bool {
	count := 1
	for _, peerID := range node.peerIDs {
		if node.matchIndex[peerID] >= index {
			count++
		}
	}
	clusterSize := len(node.peerIDs) + 1
	return count > clusterSize/2
}

func (node *Node) applyCommitted() error {
	for node.lastApplied < node.commitIndex {
		entry := node.log[node.lastApplied]
		existed, err := node.stateMachine.Apply(entry)
		if err != nil {
			return fmt.Errorf("raft: apply entry %d: %w", entry.Index, err)
		}
		node.lastApplyExisted = existed
		node.lastApplied++
	}
	return nil
}

func (node *Node) lastIndex() uint64 {
	if len(node.log) == 0 {
		return 0
	}
	return node.log[len(node.log)-1].Index
}

func (node *Node) termAt(index uint64) (uint64, bool) {
	if index == 0 {
		return 0, true
	}
	if index > node.lastIndex() {
		return 0, false
	}
	return node.log[index-1].Term, true
}
