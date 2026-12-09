package raft

import (
	"fmt"
	"log"
	"math/rand/v2"

	"github.com/arnasmat/stupi-db/wal"
)

const (
	nobody = 0

	heartbeatTicks   = 10
	minElectionTicks = 100
	maxElectionTicks = 200
)

func (node *Node) HandleRequestVote(req RequestVoteRequest) RequestVoteResponse {
	node.mu.Lock()
	defer node.mu.Unlock()

	if req.PreVote {
		return node.voteReply(node.wouldVoteFor(req))
	}
	node.adoptNewerTerm(req.Term)
	if req.Term != node.currentTerm || !node.canVoteFor(req) {
		return node.voteReply(false)
	}
	if err := node.saveTermAndVote(node.currentTerm, req.CandidateID); err != nil {
		log.Printf("raft: node %d: %v", node.id, err)
		return node.voteReply(false)
	}
	node.resetElectionTimer()
	return node.voteReply(true)
}

func (node *Node) canVoteFor(req RequestVoteRequest) bool {
	if node.role != follower {
		return false
	}
	if node.votedFor != nobody && node.votedFor != req.CandidateID {
		return false
	}
	return node.isLogUpToDate(req.LastLogIndex, req.LastLogTerm)
}

func (node *Node) wouldVoteFor(req RequestVoteRequest) bool {
	if req.Term <= node.currentTerm || node.role == leader || node.hasRecentLeader() {
		return false
	}
	return node.isLogUpToDate(req.LastLogIndex, req.LastLogTerm)
}

func (node *Node) hasRecentLeader() bool {
	return node.leaderID != nobody && node.ticksSinceHeard < minElectionTicks
}

func (node *Node) isLogUpToDate(lastIndex, lastTerm uint64) bool {
	ownLastTerm, _ := node.termAt(node.lastIndex())
	if lastTerm != ownLastTerm {
		return lastTerm > ownLastTerm
	}
	return lastIndex >= node.lastIndex()
}

func (node *Node) voteReply(granted bool) RequestVoteResponse {
	return RequestVoteResponse{Term: node.currentTerm, VoteGranted: granted}
}

func (node *Node) startPreVote() error {
	node.resetElectionTimer()
	if !node.isMember() {
		return nil
	}
	node.leaderID = nobody

	term := node.currentTerm
	lastLogTerm, _ := node.termAt(node.lastIndex())
	req := RequestVoteRequest{Term: term + 1, CandidateID: node.id, LastLogIndex: node.lastIndex(), LastLogTerm: lastLogTerm, PreVote: true}

	votes := 1
	for _, peerID := range node.peers() {
		if node.isMajority(votes) {
			break
		}

		node.mu.Unlock()
		resp, err := node.transport.RequestVote(peerID, req)
		node.mu.Lock()

		if err == nil {
			node.adoptNewerTerm(resp.Term)
		}
		if node.currentTerm != term || node.leaderID != nobody {
			return nil
		}
		if err == nil && resp.VoteGranted {
			votes++
		}
	}
	if !node.isMajority(votes) {
		return nil
	}
	return node.startElection()
}

func (node *Node) startElection() error {
	node.resetElectionTimer()
	if !node.isMember() {
		return nil
	}
	if err := node.saveTermAndVote(node.currentTerm+1, node.id); err != nil {
		return err
	}
	node.role = candidate
	node.leaderID = nobody

	term := node.currentTerm
	lastIndex := node.lastIndex()
	lastLogTerm, _ := node.termAt(node.lastIndex())
	req := RequestVoteRequest{Term: term, CandidateID: node.id, LastLogIndex: lastIndex, LastLogTerm: lastLogTerm}

	votes := 1
	for _, peerID := range node.peers() {
		if node.isMajority(votes) {
			break
		}

		node.mu.Unlock()
		resp, err := node.transport.RequestVote(peerID, req)
		node.mu.Lock()

		if err == nil {
			node.adoptNewerTerm(resp.Term)
		}
		if node.role != candidate || node.currentTerm != term {
			return nil
		}
		if err == nil && resp.VoteGranted {
			votes++
		}
	}
	if !node.isMajority(votes) {
		return nil
	}
	return node.winElection()
}

func (node *Node) winElection() error {
	node.becomeLeader()
	if node.lastIndex() == 0 && len(node.members) == 1 {
		return nil
	}
	noop := wal.Entry{Index: node.lastIndex() + 1, Term: node.currentTerm, Type: wal.EntryNoop}
	if err := node.logStore.Append(noop); err != nil {
		return fmt.Errorf("raft: store no-op entry: %w", err)
	}
	node.log = append(node.log, noop)
	return node.replicateAndCommit()
}

func (node *Node) resetElectionTimer() {
	node.ticksSinceHeard = 0
	node.electionTimeout = minElectionTicks + rand.IntN(maxElectionTicks-minElectionTicks+1)
}
