package raft

import (
	"errors"
	"fmt"
)

var ErrTransferFailed = errors.New("raft: leadership transfer failed")

func (node *Node) TransferLeadership(targetID int) error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role != leader {
		return ErrNotLeader
	}
	if targetID == node.id {
		return nil
	}
	if _, isMember := node.members[targetID]; !isMember {
		return fmt.Errorf("%w: unknown node %d", ErrTransferFailed, targetID)
	}
	if node.transferringTo != nobody {
		return fmt.Errorf("%w: already transferring to node %d", ErrTransferFailed, node.transferringTo)
	}

	node.transferringTo = targetID
	defer func() { node.transferringTo = nobody }()

	term := node.currentTerm
	node.replicateTo(targetID)
	if node.role != leader || node.currentTerm != term {
		return ErrNotLeader
	}
	if node.matchIndex[targetID] != node.lastIndex() {
		return fmt.Errorf("%w: node %d could not be caught up", ErrTransferFailed, targetID)
	}

	req := TimeoutNowRequest{Term: term, LeaderID: node.id}
	node.mu.Unlock()
	err := node.transport.TimeoutNow(targetID, req)
	node.mu.Lock()

	if node.leaderID == targetID {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w, check NODES to see who leads now", ErrTransferFailed, err)
	}
	return fmt.Errorf("%w: node %d did not take over, check NODES to see who leads now", ErrTransferFailed, targetID)
}

func (node *Node) HandleTimeoutNow(req TimeoutNowRequest) error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if req.Term != node.currentTerm || node.role != follower {
		return nil
	}
	return node.startElection()
}
