// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/arnasmat/stupi-db/wal"
)

func address(id int) string {
	return fmt.Sprintf("node-%d:500%d", id, id)
}

func newSoloNode(t *testing.T, transport *MemoryTransport, id int, logStore *fakeLogStore) (*Node, *fakeStateMachine) {
	t.Helper()
	machine := newFakeStateMachine()
	node := mustNode(NewNode(id, address(id), nil, transport, machine, logStore, newFakeTermStore(), 0))
	transport.Register(node)
	return node, machine
}

func mustPut(t *testing.T, node *Node, key string) {
	t.Helper()
	if _, err := node.Propose(wal.EntryPut, []byte(key), []byte("v")); err != nil {
		t.Fatalf("Propose(%q): %v", key, err)
	}
}

func mustLead(t *testing.T, node *Node) {
	t.Helper()
	if err := node.Campaign(); err != nil {
		t.Fatal(err)
	}
	if !node.Status().IsLeader {
		t.Fatalf("node %d did not become leader", node.id)
	}
}

func wantMembers(t *testing.T, node *Node, ids ...int) {
	t.Helper()
	got := slices.Sorted(maps.Keys(node.Members()))
	if !slices.Equal(got, ids) {
		t.Fatalf("node %d members = %v, want %v", node.id, got, ids)
	}
}

func TestFreshNodeIsAClusterOfItself(t *testing.T) {
	node, _ := newSoloNode(t, NewMemoryTransport(), 1, newFakeLogStore())

	timeOut(t, node)

	if !node.Status().IsLeader {
		t.Fatal("a fresh node should elect itself")
	}
	if got := node.Members(); !maps.Equal(got, map[int]string{1: address(1)}) {
		t.Fatalf("members = %v, want only itself", got)
	}
	if node.lastIndex() != 0 {
		t.Fatalf("log has %d entries, want an empty log so the node can still join a cluster", node.lastIndex())
	}
}

func TestFirstWriteOfASingleNodeRecordsItsConfig(t *testing.T) {
	node, _ := newSoloNode(t, NewMemoryTransport(), 1, newFakeLogStore())
	mustLead(t, node)

	mustPut(t, node, "a")

	if node.log[0].Type != wal.EntryConfig || node.log[1].Type != wal.EntryPut {
		t.Fatalf("log types = [%d %d], want config then put", node.log[0].Type, node.log[1].Type)
	}
}

func TestAddMemberCatchesUpAnEmptyNode(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	joiner, joinerMachine := newSoloNode(t, transport, 2, newFakeLogStore())
	mustLead(t, leader)
	for _, key := range []string{"a", "b", "c"} {
		mustPut(t, leader, key)
	}

	id, err := leader.AddMember(address(2))

	if err != nil || id != 2 {
		t.Fatalf("AddMember = (%d, %v), want (2, nil)", id, err)
	}
	wantMembers(t, leader, 1, 2)
	wantMembers(t, joiner, 1, 2)
	for _, key := range []string{"a", "b", "c"} {
		if !joinerMachine.keys[key] {
			t.Fatalf("joined node is missing key %q", key)
		}
	}
}

func TestWritesNeedTheNewMemberAfterItJoins(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	newSoloNode(t, transport, 2, newFakeLogStore())
	mustLead(t, leader)
	if _, err := leader.AddMember(address(2)); err != nil {
		t.Fatal(err)
	}

	transport.Disconnect(2)
	_, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("v"))

	if !errors.Is(err, ErrNotConfirmedByMajority) {
		t.Fatalf("Propose without the new member = %v, want ErrNotConfirmedByMajority (majority of 2 is 2)", err)
	}
}

func TestAddMemberRejectsANodeWithData(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	other, _ := newSoloNode(t, transport, 2, newFakeLogStore())
	mustLead(t, leader)
	mustLead(t, other)
	mustPut(t, other, "own-data")

	_, err := leader.AddMember(address(2))

	if !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("AddMember = %v, want ErrNotEmpty", err)
	}
	wantMembers(t, leader, 1)
	wantMembers(t, other, 2)
}

func TestAddMemberRejectsUnreachableAddress(t *testing.T) {
	leader, _ := newSoloNode(t, NewMemoryTransport(), 1, newFakeLogStore())
	mustLead(t, leader)

	_, err := leader.AddMember("nowhere:1")

	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("AddMember = %v, want ErrUnreachable", err)
	}
	wantMembers(t, leader, 1)
}

func TestAddMemberRejectsAnExistingMember(t *testing.T) {
	leader, _ := newSoloNode(t, NewMemoryTransport(), 1, newFakeLogStore())
	mustLead(t, leader)

	if _, err := leader.AddMember(address(1)); err == nil {
		t.Fatal("AddMember of the leader's own address succeeded")
	}
}

func TestAddMemberOnAFollowerFails(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	follower, _ := newSoloNode(t, transport, 2, newFakeLogStore())
	newSoloNode(t, transport, 3, newFakeLogStore())
	mustLead(t, leader)
	if _, err := leader.AddMember(address(2)); err != nil {
		t.Fatal(err)
	}

	if _, err := follower.AddMember(address(3)); !errors.Is(err, ErrNotLeader) {
		t.Fatalf("AddMember on a follower = %v, want ErrNotLeader", err)
	}
}

func TestJoiningNodeDoesNotStartElections(t *testing.T) {
	node, _ := newSoloNode(t, NewMemoryTransport(), 2, newFakeLogStore())
	if _, err := node.HandleJoin(JoinRequest{Term: 1, LeaderID: 1}); err != nil {
		t.Fatal(err)
	}

	for range 2 * maxElectionTicks {
		if err := node.tick(); err != nil {
			t.Fatal(err)
		}
	}

	if node.role != follower || node.currentTerm != 0 {
		t.Fatalf("role = %d, term = %d; a joining node must wait for its leader", node.role, node.currentTerm)
	}
}

func TestMembershipSurvivesRestart(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	joinerLog := newFakeLogStore()
	newSoloNode(t, transport, 2, joinerLog)
	mustLead(t, leader)
	if _, err := leader.AddMember(address(2)); err != nil {
		t.Fatal(err)
	}

	restarted := mustNode(NewNode(2, address(2), nil, NewMemoryTransport(), newFakeStateMachine(), joinerLog, newFakeTermStore(), 0))

	wantMembers(t, restarted, 1, 2)
}

// A node that restarts halfway through catching up has the leader's log but not yet
// the config that includes it. It must not think it is a single-node cluster again.
func TestRestartDuringCatchUpDoesNotMakeTheNodeASoloCluster(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	joinerLog := newFakeLogStore()
	joiner, _ := newSoloNode(t, transport, 2, joinerLog)
	mustLead(t, leader)
	mustPut(t, leader, "a")
	if _, err := joiner.HandleJoin(JoinRequest{Term: leader.currentTerm, LeaderID: 1}); err != nil {
		t.Fatal(err)
	}
	joiner.HandleAppendEntries(AppendEntriesRequest{Term: leader.currentTerm, LeaderID: 1, Entries: slices.Clone(leader.log)})

	restarted := mustNode(NewNode(2, address(2), nil, NewMemoryTransport(), newFakeStateMachine(), joinerLog, newFakeTermStore(), 0))
	for range 2 * maxElectionTicks {
		if err := restarted.tick(); err != nil {
			t.Fatal(err)
		}
	}

	wantMembers(t, restarted, 1)
	if restarted.Status().IsLeader {
		t.Fatal("a half-joined node elected itself leader of the copied log")
	}
}

func TestClusterGrownWithAddMemberSurvivesLosingItsLeader(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	second, _ := newSoloNode(t, transport, 2, newFakeLogStore())
	third, _ := newSoloNode(t, transport, 3, newFakeLogStore())
	mustLead(t, leader)
	mustPut(t, leader, "before")
	for _, id := range []int{2, 3} {
		if _, err := leader.AddMember(address(id)); err != nil {
			t.Fatal(err)
		}
	}
	wantMembers(t, third, 1, 2, 3)

	transport.Disconnect(1)
	mustLead(t, second)
	mustPut(t, second, "after")

	if err := second.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	if third.commitIndex != second.commitIndex {
		t.Fatalf("node 3 commitIndex = %d, want %d", third.commitIndex, second.commitIndex)
	}
}

func TestBatchStopsNearTheSizeLimit(t *testing.T) {
	big := make([]byte, maxBatchBytes/2+1)
	entries := []wal.Entry{{Index: 1, Value: big}, {Index: 2, Value: big}, {Index: 3, Value: big}}

	if got := batch(entries); len(got) != 1 {
		t.Fatalf("batch sent %d entries, want 1 to stay under %d bytes", len(got), maxBatchBytes)
	}
	tooBig := []wal.Entry{{Index: 1, Value: make([]byte, 2*maxBatchBytes)}}
	if got := batch(tooBig); len(got) != 1 {
		t.Fatal("batch must always send at least one entry, even an oversized one")
	}
}

func TestFarBehindNodeCatchesUpAcrossSeveralBatches(t *testing.T) {
	transport := NewMemoryTransport()
	leader, _ := newSoloNode(t, transport, 1, newFakeLogStore())
	joiner, joinerMachine := newSoloNode(t, transport, 2, newFakeLogStore())
	mustLead(t, leader)
	value := make([]byte, maxBatchBytes/3)
	for i := range 10 {
		if _, err := leader.Propose(wal.EntryPut, fmt.Appendf(nil, "k%d", i), value); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := leader.AddMember(address(2)); err != nil {
		t.Fatal(err)
	}

	if joiner.lastIndex() != leader.lastIndex() || len(joinerMachine.keys) != 10 {
		t.Fatalf("joiner lastIndex = %d (leader %d), keys = %d; want a full copy", joiner.lastIndex(), leader.lastIndex(), len(joinerMachine.keys))
	}
}
