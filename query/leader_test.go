// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package query

import (
	"errors"
	"testing"
)

type transferringStorage struct {
	Storage
	transferredTo int
	failWith      error
}

func (storage *transferringStorage) TransferLeadership(nodeID int) error {
	storage.transferredTo = nodeID
	return storage.failWith
}

func TestLeaderCommandTransfersLeadership(t *testing.T) {
	storage := &transferringStorage{}
	engine := NewEngine(storage)

	output, err := engine.Execute("leader 2")

	if err != nil || output != "node 2 is the leader" {
		t.Fatalf("Execute = (%q, %v), want node 2 is the leader", output, err)
	}
	if storage.transferredTo != 2 {
		t.Fatalf("transferred to %d, want 2", storage.transferredTo)
	}
}

func TestLeaderCommandReportsFailedTransfer(t *testing.T) {
	failure := errors.New("target unreachable")
	engine := NewEngine(&transferringStorage{failWith: failure})

	if _, err := engine.Execute("LEADER 2"); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the transfer error", err)
	}
}

func TestLeaderCommandRejectsBadInput(t *testing.T) {
	engine, _ := newCommandTestEngine(t)

	if _, err := engine.Execute("LEADER x"); err == nil {
		t.Error("LEADER x succeeded, want an error for a non-numeric node")
	}
	if _, err := engine.Execute("LEADER 1"); err == nil {
		t.Error("LEADER on a storage without leadership succeeded, want an error")
	}
	if _, err := engine.Execute("LEADER"); !errors.Is(err, ErrWrongArgsCount) {
		t.Errorf("LEADER without a node: err = %v, want ErrWrongArgsCount", err)
	}
}
