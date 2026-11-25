package raft

import (
	"errors"
	"fmt"
)

var ErrUnreachable = errors.New("raft: peer unreachable")

type Transport interface {
	AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error)
}

type MemoryTransport struct {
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
	t.nodes[node.id] = node
}

func (t *MemoryTransport) Disconnect(id int) {
	t.disconnected[id] = true
}

func (t *MemoryTransport) Reconnect(id int) {
	delete(t.disconnected, id)
}

func (t *MemoryTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	if t.disconnected[peerID] || t.disconnected[req.LeaderID] {
		return AppendEntriesResponse{}, fmt.Errorf("%w: %d -> %d", ErrUnreachable, req.LeaderID, peerID)
	}
	peer, ok := t.nodes[peerID]
	if !ok {
		return AppendEntriesResponse{}, fmt.Errorf("%w: unknown node %d", ErrUnreachable, peerID)
	}
	return peer.HandleAppendEntries(req), nil
}
