// VIBECODED TESTS BY AI

package raft

import (
	"errors"
	"testing"
)

func TestMemoryTransport(t *testing.T) {
	transport := NewMemoryTransport()
	transport.Register(mustNode(NewNode(1, "", []int{2}, transport, newFakeStateMachine(), newFakeLogStore(), newFakeTermStore(), 0)))
	transport.Register(mustNode(NewNode(2, "", []int{1}, transport, newFakeStateMachine(), newFakeLogStore(), newFakeTermStore(), 0)))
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
