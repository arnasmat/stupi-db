// VIBECODED TESTS BY AI

package raft

import (
	"errors"
	"fmt"
	"maps"
	"sync"
	"testing"
)

type MemoryTransport struct {
	mu            sync.RWMutex
	nodes         map[int]*Node
	disconnected  map[int]bool
	peerAddresses map[int]string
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

func (t *MemoryTransport) SetPeerAddresses(addresses map[int]string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.peerAddresses = maps.Clone(addresses)
}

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

func TestMemoryTransport(t *testing.T) {
	transport := NewMemoryTransport()
	transport.Register(mustNode(NewNode(1, "", transport, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2), 0)))
	transport.Register(mustNode(NewNode(2, "", transport, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2), 0)))
	fromNode1 := AppendEntriesRequest{Term: 1, LeaderID: 1}

	if _, err := transport.AppendEntries(2, fromNode1); err != nil {
		t.Fatalf("connected nodes: %v", err)
	}
	if _, err := transport.AppendEntries(99, fromNode1); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("unknown node: err = %v, want ErrUnreachable", err)
	}

	transport.Disconnect(2)
	if _, err := transport.AppendEntries(2, fromNode1); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("disconnected receiver: err = %v, want ErrUnreachable", err)
	}
	transport.Reconnect(2)

	transport.Disconnect(1)
	if _, err := transport.AppendEntries(2, fromNode1); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("disconnected sender: err = %v, want ErrUnreachable", err)
	}
	transport.Reconnect(1)

	if _, err := transport.AppendEntries(2, fromNode1); err != nil {
		t.Fatalf("after reconnect: %v", err)
	}
}
