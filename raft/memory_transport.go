// Temporary memory transport implementation for testing concepts; will be implemented by https transport later
package raft

import (
	"fmt"
	"sync"
)

type MemoryTransport struct {
	mu           sync.RWMutex
	nodes        map[int]*Node
	disconnected map[int]bool
}

func NewMemoryTransport() *MemoryTransport {
	return &MemoryTransport{
		nodes:        make(map[int]*Node),
		disconnected: make(map[int]bool),
	}
}

func (t *MemoryTransport) Register(node *Node) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.nodes[node.id] = node
}

func (t *MemoryTransport) Disconnect(id int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.disconnected[id] = true
}

func (t *MemoryTransport) Reconnect(id int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.disconnected, id)
}

func (t *MemoryTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	peer, err := t.reachablePeer(peerID, req.LeaderID)
	if err != nil {
		return AppendEntriesResponse{}, err
	}
	return peer.HandleAppendEntries(req), nil
}

func (t *MemoryTransport) RequestVote(peerID int, req RequestVoteRequest) (RequestVoteResponse, error) {
	peer, err := t.reachablePeer(peerID, req.CandidateID)
	if err != nil {
		return RequestVoteResponse{}, err
	}
	return peer.HandleRequestVote(req), nil
}

func (t *MemoryTransport) TimeoutNow(peerID int, req TimeoutNowRequest) error {
	peer, err := t.reachablePeer(peerID, req.LeaderID)
	if err != nil {
		return err
	}
	return peer.HandleTimeoutNow(req)
}

func (t *MemoryTransport) Join(address string, req JoinRequest) (JoinResponse, error) {
	t.mu.RLock()
	var target *Node
	for _, node := range t.nodes {
		if node.address == address {
			target = node
		}
	}
	t.mu.RUnlock()
	if target == nil {
		return JoinResponse{}, fmt.Errorf("%w: no node at %q", ErrUnreachable, address)
	}
	peer, err := t.reachablePeer(target.id, req.LeaderID)
	if err != nil {
		return JoinResponse{}, err
	}
	return peer.HandleJoin(req)
}

// SetPeerAddresses does nothing: registered nodes are found by id.
func (t *MemoryTransport) SetPeerAddresses(map[int]string) {}

func (t *MemoryTransport) reachablePeer(peerID, senderID int) (*Node, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.disconnected[peerID] || t.disconnected[senderID] {
		return nil, fmt.Errorf("%w: %d -> %d", ErrUnreachable, senderID, peerID)
	}
	peer, ok := t.nodes[peerID]
	if !ok {
		return nil, fmt.Errorf("%w: unknown node %d", ErrUnreachable, peerID)
	}
	return peer, nil
}
