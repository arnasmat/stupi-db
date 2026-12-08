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
	node := mustNode(NewNode(id, address(id), transport, machine, logStore, newFakeStateStore(), 0))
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
	if err := campaign(node); err != nil {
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

func TestFirstWriteOfASingleNodeRecordsItsMembership(t *testing.T) {
	node, _ := newSoloNode(t, NewMemoryTransport(), 1, newFakeLogStore())
	mustLead(t, node)

	mustPut(t, node, "a")

	if node.log[0].Type != wal.EntryMembership || node.log[1].Type != wal.EntryPut {
		t.Fatalf("log types = [%d %d], want membership then put", node.log[0].Type, node.log[1].Type)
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

	restarted := mustNode(NewNode(2, address(2), NewMemoryTransport(), newFakeStateMachine(), joinerLog, newFakeStateStore(), 0))

	wantMembers(t, restarted, 1, 2)
}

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

	restarted := mustNode(NewNode(2, address(2), NewMemoryTransport(), newFakeStateMachine(), joinerLog, newFakeStateStore(), 0))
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

func TestCommittedMembershipIsSavedInTheStateFile(t *testing.T) {
	transport := NewMemoryTransport()
	leaderState, joinerState := newFakeStateStore(), newFakeStateStore()
	leader := mustNode(NewNode(1, address(1), transport, newFakeStateMachine(), newFakeLogStore(), leaderState, 0))
	joiner := mustNode(NewNode(2, address(2), transport, newFakeStateMachine(), newFakeLogStore(), joinerState, 0))
	transport.Register(leader)
	transport.Register(joiner)
	mustLead(t, leader)
	mustPut(t, leader, "a")

	if _, err := leader.AddMember(address(2)); err != nil {
		t.Fatal(err)
	}
	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	want := map[int]string{1: address(1), 2: address(2)}
	for _, store := range []*fakeStateStore{leaderState, joinerState} {
		if !maps.Equal(store.state.Members, want) || store.state.MembersIndex != leader.lastIndex() {
			t.Fatalf("saved members = %v at index %d, want %v at index %d", store.state.Members, store.state.MembersIndex, want, leader.lastIndex())
		}
	}
}

func TestUncommittedMembershipIsNotSaved(t *testing.T) {
	state := clusterStateStore(1, 2)
	node := mustNode(NewNode(2, address(2), NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), state, 0))
	value, err := encodeMembers(map[int]string{1: address(1), 2: address(2), 3: address(3)})
	if err != nil {
		t.Fatal(err)
	}
	entry := wal.Entry{Index: 1, Term: 1, Type: wal.EntryMembership, Value: value}

	node.HandleAppendEntries(AppendEntriesRequest{Term: 1, LeaderID: 1, Entries: []wal.Entry{entry}, LeaderCommit: 0})

	wantMembers(t, node, 1, 2, 3)
	if state.state.MembersIndex != 0 {
		t.Fatalf("saved membership from index %d before it committed; a new leader could still overwrite it", state.state.MembersIndex)
	}

	node.HandleAppendEntries(AppendEntriesRequest{Term: 1, LeaderID: 1, PrevLogIndex: 1, PrevLogTerm: 1, LeaderCommit: 1})

	if state.state.MembersIndex != 1 || len(state.state.Members) != 3 {
		t.Fatalf("saved members = %v at index %d after commit, want all 3 at index 1", state.state.Members, state.state.MembersIndex)
	}
}

func TestSavedMembershipIsUsedWhenTheLogNoLongerHasIt(t *testing.T) {
	saved := &fakeStateStore{state: State{Term: 3, Members: map[int]string{1: address(1), 2: address(2), 3: address(3)}, MembersIndex: 7}}

	node := mustNode(NewNode(1, address(1), NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), saved, 0))
	for range 2 * maxElectionTicks {
		if err := node.tick(); err != nil {
			t.Fatal(err)
		}
	}

	wantMembers(t, node, 1, 2, 3)
	if node.Status().IsLeader {
		t.Fatal("node elected itself alone; it forgot the other two members")
	}
}

func TestNewerMembershipInTheLogWinsOverTheSavedOne(t *testing.T) {
	saved := &fakeStateStore{state: State{Term: 1, Members: map[int]string{1: address(1)}, MembersIndex: 1}}
	value, err := encodeMembers(map[int]string{1: address(1), 2: address(2)})
	if err != nil {
		t.Fatal(err)
	}
	logStore := newFakeLogStore()
	logStore.entries = []wal.Entry{
		{Index: 1, Term: 1, Type: wal.EntryMembership, Value: []byte(`[{"ID":1,"Address":"node-1:5001"}]`)},
		{Index: 2, Term: 1, Type: wal.EntryMembership, Value: value},
	}

	node := mustNode(NewNode(1, address(1), NewMemoryTransport(), newFakeStateMachine(), logStore, saved, 1))

	wantMembers(t, node, 1, 2)
}

type cutsOffAfterJoin struct {
	*MemoryTransport
}

func (transport cutsOffAfterJoin) Join(address string, req JoinRequest) (JoinResponse, error) {
	resp, err := transport.MemoryTransport.Join(address, req)
	transport.Disconnect(resp.NodeID)
	return resp, err
}

func TestFailedAddMemberForgetsTheLearnersAddress(t *testing.T) {
	memory := NewMemoryTransport()
	transport := cutsOffAfterJoin{memory}
	leader := mustNode(NewNode(1, address(1), transport, newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))
	joiner := mustNode(NewNode(2, address(2), transport, newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))
	memory.Register(leader)
	memory.Register(joiner)
	mustLead(t, leader)
	mustPut(t, leader, "a")

	if _, err := leader.AddMember(address(2)); err == nil {
		t.Fatal("AddMember succeeded although the new node stopped answering after Join")
	}

	wantMembers(t, leader, 1)
	if _, kept := memory.peerAddresses[2]; kept {
		t.Fatalf("transport still knows the failed learner: %v", memory.peerAddresses)
	}
}

func growCluster(t *testing.T, transport *MemoryTransport, size int) []*Node {
	t.Helper()
	nodes := make([]*Node, 0, size)
	for id := 1; id <= size; id++ {
		node, _ := newSoloNode(t, transport, id, newFakeLogStore())
		nodes = append(nodes, node)
	}
	mustLead(t, nodes[0])
	for id := 2; id <= size; id++ {
		if _, err := nodes[0].AddMember(address(id)); err != nil {
			t.Fatal(err)
		}
	}
	return nodes
}

func TestRemoveMemberShrinksTheCluster(t *testing.T) {
	nodes := growCluster(t, NewMemoryTransport(), 3)
	leader, removed := nodes[0], nodes[2]

	if err := leader.RemoveMember(3); err != nil {
		t.Fatal(err)
	}
	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	wantMembers(t, leader, 1, 2)
	wantMembers(t, nodes[1], 1, 2)
	wantMembers(t, removed, 1, 2)
	mustPut(t, leader, "after")
}

func TestRemovedNodeStopsStartingElections(t *testing.T) {
	nodes := growCluster(t, NewMemoryTransport(), 3)
	removed := nodes[2]
	if err := nodes[0].RemoveMember(3); err != nil {
		t.Fatal(err)
	}
	term := removed.Status().Term

	for range 2 * maxElectionTicks {
		if err := removed.tick(); err != nil {
			t.Fatal(err)
		}
	}

	if got := removed.Status().Term; got != term {
		t.Fatalf("removed node moved from term %d to %d; it must stop campaigning and disrupting the cluster", term, got)
	}
}

func TestRemovingADeadMemberLetsTheClusterWriteAgain(t *testing.T) {
	transport := NewMemoryTransport()
	nodes := growCluster(t, transport, 2)
	leader := nodes[0]
	transport.Disconnect(2)
	if _, err := leader.Propose(wal.EntryPut, []byte("stuck"), []byte("v")); !errors.Is(err, ErrNotConfirmedByMajority) {
		t.Fatalf("Propose with the other node dead = %v, want ErrNotConfirmedByMajority", err)
	}

	if err := leader.RemoveMember(2); err != nil {
		t.Fatalf("RemoveMember of a dead node: %v", err)
	}

	wantMembers(t, leader, 1)
	mustPut(t, leader, "after")
}

func TestRemoveMemberRefusesTheLeader(t *testing.T) {
	nodes := growCluster(t, NewMemoryTransport(), 2)

	if err := nodes[0].RemoveMember(1); !errors.Is(err, ErrRemovingLeader) {
		t.Fatalf("RemoveMember(leader) = %v, want ErrRemovingLeader", err)
	}
	wantMembers(t, nodes[0], 1, 2)
}

func TestRemoveMemberRefusesAnUnknownNode(t *testing.T) {
	nodes := growCluster(t, NewMemoryTransport(), 2)

	if err := nodes[0].RemoveMember(99); err == nil {
		t.Fatal("RemoveMember(99) succeeded for a node that is not a member")
	}
}

func TestRemoveMemberOnAFollowerFails(t *testing.T) {
	nodes := growCluster(t, NewMemoryTransport(), 2)

	if err := nodes[1].RemoveMember(1); !errors.Is(err, ErrNotLeader) {
		t.Fatalf("RemoveMember on a follower = %v, want ErrNotLeader", err)
	}
}

func TestRemovedNodeCannotBeAddedBackWithItsData(t *testing.T) {
	nodes := growCluster(t, NewMemoryTransport(), 3)
	if err := nodes[0].RemoveMember(3); err != nil {
		t.Fatal(err)
	}

	if _, err := nodes[0].AddMember(address(3)); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("AddMember of the removed node = %v, want ErrNotEmpty", err)
	}
}

type removesDuringHeartbeat struct {
	*MemoryTransport
	leader    *Node
	remove    int
	removeErr error
	done      bool
}

func (transport *removesDuringHeartbeat) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	if transport.leader != nil && !transport.done {
		transport.done = true
		transport.removeErr = transport.leader.RemoveMember(transport.remove)
	}
	return transport.MemoryTransport.AppendEntries(peerID, req)
}

func TestHeartbeatSkipsANodeRemovedWhileItWasSending(t *testing.T) {
	memory := NewMemoryTransport()
	transport := &removesDuringHeartbeat{MemoryTransport: memory}
	leader := mustNode(NewNode(1, address(1), transport, newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))
	memory.Register(leader)
	newSoloNode(t, memory, 2, newFakeLogStore())
	newSoloNode(t, memory, 3, newFakeLogStore())
	mustLead(t, leader)
	for _, id := range []int{2, 3} {
		if _, err := leader.AddMember(address(id)); err != nil {
			t.Fatal(err)
		}
	}
	transport.leader, transport.remove = leader, 3

	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	if transport.removeErr != nil {
		t.Fatalf("RemoveMember during the heartbeat: %v", transport.removeErr)
	}
	wantMembers(t, leader, 1, 2)
}

func TestNodeRemovedWhileDownCannotDisruptTheCluster(t *testing.T) {
	transport := NewMemoryTransport()
	nodes := growCluster(t, transport, 3)
	leader, removed := nodes[0], nodes[2]
	transport.Disconnect(3)
	if err := leader.RemoveMember(3); err != nil {
		t.Fatal(err)
	}
	transport.Reconnect(3)
	term := leader.Status().Term

	for range 5 * maxElectionTicks {
		mustTick(t, leader)
		mustTick(t, removed)
	}

	if !leader.Status().IsLeader || leader.Status().Term != term {
		t.Fatalf("leader = %v in term %d, want still leader in term %d", leader.Status().IsLeader, leader.Status().Term, term)
	}
}

type writesDuringCatchUp struct {
	*MemoryTransport
	leader    *Node
	joiner    int
	values    [][]byte
	remaining int
	written   int
	writing   bool
	writeErr  error
}

func (transport *writesDuringCatchUp) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	if peerID == transport.joiner && transport.writing {
		return AppendEntriesResponse{}, ErrUnreachable
	}
	if _, joined := transport.leader.Members()[transport.joiner]; peerID == transport.joiner && transport.remaining != 0 && !joined {
		transport.writing = true
		transport.remaining--
		for _, value := range transport.values {
			if _, err := transport.leader.Propose(wal.EntryPut, fmt.Appendf(nil, "during-%d", transport.written), value); err != nil && transport.writeErr == nil {
				transport.writeErr = err
			}
			transport.written++
		}
		transport.writing = false
	}
	return transport.MemoryTransport.AppendEntries(peerID, req)
}

func newBusyLeader(t *testing.T, values [][]byte, remaining int) (*Node, *fakeStateMachine, *writesDuringCatchUp) {
	t.Helper()
	memory := NewMemoryTransport()
	transport := &writesDuringCatchUp{MemoryTransport: memory, joiner: 2, values: values, remaining: remaining}
	leader := mustNode(NewNode(1, address(1), transport, newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))
	memory.Register(leader)
	_, joinerMachine := newSoloNode(t, memory, 2, newFakeLogStore())
	mustLead(t, leader)
	mustPut(t, leader, "before")
	transport.leader = leader
	return leader, joinerMachine, transport
}

func TestAddMemberCatchesUpWritesMadeDuringCatchUp(t *testing.T) {
	values := [][]byte{[]byte("v"), []byte("v"), []byte("v")}
	leader, joinerMachine, transport := newBusyLeader(t, values, 5)

	if _, err := leader.AddMember(address(2)); err != nil {
		t.Fatal(err)
	}
	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	if transport.writeErr != nil || transport.written == 0 {
		t.Fatalf("wrote %d values during catch-up (error %v), want some", transport.written, transport.writeErr)
	}
	wantMembers(t, leader, 1, 2)
	for i := range transport.written {
		if key := fmt.Sprintf("during-%d", i); !joinerMachine.keys[key] {
			t.Fatalf("joined node is missing %q, written while it was catching up", key)
		}
	}
}

func TestAddMemberGivesUpOnANodeThatCannotKeepUp(t *testing.T) {
	value := make([]byte, maxBatchBytes/64)
	values := slices.Repeat([][]byte{value}, 64)
	leader, _, transport := newBusyLeader(t, values, -1)

	_, err := leader.AddMember(address(2))

	if !errors.Is(err, ErrCannotKeepUp) {
		t.Fatalf("AddMember = %v, want ErrCannotKeepUp instead of chasing the writes forever", err)
	}
	if transport.writeErr != nil {
		t.Fatalf("write during catch-up: %v", transport.writeErr)
	}
	wantMembers(t, leader, 1)
}
