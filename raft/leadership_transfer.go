package raft

import (
	"errors"
	"fmt"
	"slices"
)

var ErrTransferFailed = errors.New("raft: leadership transfer failed, the current leader stays")

func (node *Node) TransferLeadership(targetID int) error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role != leader {
		return ErrNotLeader
	}
	if targetID == node.id {
		return nil
	}
	if !slices.Contains(node.peerIDs, targetID) {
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

	if err != nil {
		return fmt.Errorf("%w: %w", ErrTransferFailed, err)
	}
	if node.role == leader && node.currentTerm == term {
		return fmt.Errorf("%w: node %d did not start an election", ErrTransferFailed, targetID)
	}
	return nil
}

func (node *Node) HandleTimeoutNow(req TimeoutNowRequest) error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if req.Term != node.currentTerm || node.role != follower {
		return nil
	}
	return node.startElection()
}
