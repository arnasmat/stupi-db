// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/arnasmat/stupi-db/wal"
)

func TestHeartbeatLetsFollowersApplyLastWrite(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	mustPropose(t, leader, "a")
	mustPropose(t, leader, "b")

	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	for _, id := range []int{2, 3} {
		if got := cluster.machines[id].applied; !slices.Equal(got, []uint64{1, 2}) {
			t.Fatalf("node %d applied %v after heartbeat, want [1 2]", id, got)
		}
	}
}

func TestHeartbeatCatchesUpReconnectedFollower(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.transport.Disconnect(3)
	mustPropose(t, leader, "a")
	mustPropose(t, leader, "b")
	cluster.transport.Reconnect(3)

	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	if got, want := logOf(cluster.nodes[3]), logOf(leader); !slices.Equal(got, want) {
		t.Fatalf("node 3 log = %v, want %v", got, want)
	}
	if got := cluster.machines[3].applied; !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("node 3 applied %v, want [1 2]", got)
	}
}

func TestHeartbeatOnFollowerSendsNothing(t *testing.T) {
	memory := NewMemoryTransport()
	counter := &countingTransport{inner: memory}
	follower := mustNode(NewNode(1, "", []int{2}, counter, newFakeStateMachine(), newFakeLogStore(), newFakeTermStore(), 0))

	if err := follower.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	if counter.calls != 0 {
		t.Fatalf("follower sent %d messages, want 0", counter.calls)
	}
}

func TestRunHeartbeatsOnTickAndStopsOnCancel(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	mustPropose(t, leader, "a")

	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan time.Time)
	stopped := make(chan struct{})
	go func() {
		leader.Run(ctx, ticks)
		close(stopped)
	}()

	for range heartbeatTicks {
		ticks <- time.Now()
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}

	for _, id := range []int{2, 3} {
		if got := cluster.machines[id].applied; !slices.Equal(got, []uint64{1}) {
			t.Fatalf("node %d applied %v after one heartbeat interval, want [1]", id, got)
		}
	}
}

func TestProposeReturnsItsOwnResultWhileHeartbeatsRun(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)

	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan time.Time)
	var loops sync.WaitGroup
	loops.Go(func() { leader.Run(ctx, ticks) })
	loops.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ticks <- time.Now():
			}
		}
	})

	for i := range 50 {
		key := []byte(fmt.Sprintf("k%d", i))
		steps := []struct {
			entryType   wal.EntryType
			wantExisted bool
		}{
			{wal.EntryPut, false},
			{wal.EntryPut, true},
			{wal.EntryDelete, true},
			{wal.EntryDelete, false},
		}
		for _, step := range steps {
			existed, err := leader.Propose(step.entryType, key, []byte("v"))
			if err != nil {
				cancel()
				loops.Wait()
				t.Fatalf("Propose(%s): %v", key, err)
			}
			if existed != step.wantExisted {
				cancel()
				loops.Wait()
				t.Fatalf("Propose(%s type %d) existed = %v, want %v", key, step.entryType, existed, step.wantExisted)
			}
		}
	}

	cancel()
	loops.Wait()
}

func TestOutdatedSuccessDoesNotLowerProgress(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)

	leader.recordMatch(2, 5)
	leader.recordMatch(2, 3)

	if leader.matchIndex[2] != 5 || leader.nextIndex[2] != 6 {
		t.Fatalf("matchIndex = %d, nextIndex = %d, want 5 and 6", leader.matchIndex[2], leader.nextIndex[2])
	}
}

func TestNextIndexNeverMovesBelowMatch(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	leader.recordMatch(2, 4)

	if leader.moveNextIndexBack(2, 0) {
		t.Fatal("moveNextIndexBack moved below the confirmed match")
	}
	if leader.nextIndex[2] != 5 {
		t.Fatalf("nextIndex = %d, want 5", leader.nextIndex[2])
	}
}

type newerLeaderDuringSendTransport struct {
	node        *Node
	accepting   map[int]bool
	stepDownOn  int
	newerLeader AppendEntriesRequest
}

func (transport *newerLeaderDuringSendTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	if peerID == transport.stepDownOn {
		transport.node.HandleAppendEntries(transport.newerLeader)
		return AppendEntriesResponse{}, ErrUnreachable
	}
	if transport.accepting[peerID] {
		return AppendEntriesResponse{Term: req.Term, Success: true, LastIndex: req.PrevLogIndex + uint64(len(req.Entries))}, nil
	}
	return AppendEntriesResponse{}, ErrUnreachable
}

func (transport *newerLeaderDuringSendTransport) RequestVote(int, RequestVoteRequest) (RequestVoteResponse, error) {
	return RequestVoteResponse{}, ErrUnreachable
}

func (transport *newerLeaderDuringSendTransport) TimeoutNow(int, TimeoutNowRequest) error {
	return ErrUnreachable
}

func TestProposeDoesNotReportSuccessWhenANewerLeaderReplacedTheEntry(t *testing.T) {
	transport := &newerLeaderDuringSendTransport{
		stepDownOn: 2,
		newerLeader: AppendEntriesRequest{
			Term:         2,
			LeaderID:     3,
			Entries:      []wal.Entry{testEntry(1, 2)},
			LeaderCommit: 1,
		},
	}
	machine := newFakeStateMachine()
	node := mustNode(NewNode(1, "", []int{2, 3}, transport, machine, newFakeLogStore(), newFakeTermStore(), 0))
	transport.node = node
	node.currentTerm = 1
	node.becomeLeader()

	_, err := node.Propose(wal.EntryPut, []byte("a"), []byte("1"))

	if !errors.Is(err, ErrNotLeader) {
		t.Fatalf("Propose err = %v, want ErrNotLeader because the newer leader replaced entry 1", err)
	}
	if machine.keys["a"] {
		t.Fatal("the replaced write was applied")
	}
}

func TestDeposedLeaderDoesNotCommitFromOldProgress(t *testing.T) {
	transport := &newerLeaderDuringSendTransport{
		accepting:  map[int]bool{2: true, 3: true},
		stepDownOn: 4,
		newerLeader: AppendEntriesRequest{
			Term:     3,
			LeaderID: 5,
			Entries:  []wal.Entry{testEntry(1, 2), testEntry(2, 3)},
		},
	}
	machine := newFakeStateMachine()
	store := newFakeLogStore()
	store.entries = logWithTerms(1, 1)
	node := mustNode(NewNode(1, "", []int{2, 3, 4, 5}, transport, machine, store, newFakeTermStore(), 0))
	transport.node = node
	node.becomeLeader()

	if err := node.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	if node.commitIndex != 0 || len(machine.applied) != 0 {
		t.Fatalf("commitIndex = %d, applied %v; want nothing committed, the newer leader has not committed its entries", node.commitIndex, machine.applied)
	}
}

type callsBackTransport struct {
	inner  Transport
	leader *Node
}

func (transport *callsBackTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	transport.leader.HandleAppendEntries(AppendEntriesRequest{Term: 0, LeaderID: peerID})
	return transport.inner.AppendEntries(peerID, req)
}

func (transport *callsBackTransport) RequestVote(peerID int, req RequestVoteRequest) (RequestVoteResponse, error) {
	return transport.inner.RequestVote(peerID, req)
}

func (transport *callsBackTransport) TimeoutNow(peerID int, req TimeoutNowRequest) error {
	return transport.inner.TimeoutNow(peerID, req)
}

func TestLeaderDoesNotHoldItsLockWhileSending(t *testing.T) {
	memory := NewMemoryTransport()
	callsBack := &callsBackTransport{inner: memory}
	leader := mustNode(NewNode(1, "", []int{2}, callsBack, newFakeStateMachine(), newFakeLogStore(), newFakeTermStore(), 0))
	follower := mustNode(NewNode(2, "", []int{1}, memory, newFakeStateMachine(), newFakeLogStore(), newFakeTermStore(), 0))
	callsBack.leader = leader
	memory.Register(leader)
	memory.Register(follower)
	leader.currentTerm = 1
	leader.becomeLeader()

	done := make(chan error, 1)
	go func() {
		_, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("1"))
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock: the leader held its lock while sending, so a message to the leader could not be handled")
	}
}

func TestFollowerKeepsNewerEntriesWhenAnOlderRequestArrivesLate(t *testing.T) {
	follower := mustNode(NewNode(2, "", []int{1}, NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), newFakeTermStore(), 0))
	longer := AppendEntriesRequest{Term: 1, LeaderID: 1, Entries: logWithTerms(1, 1)}
	shorter := AppendEntriesRequest{Term: 1, LeaderID: 1, Entries: logWithTerms(1)}

	if resp := follower.HandleAppendEntries(longer); !resp.Success {
		t.Fatal("longer request rejected")
	}
	if resp := follower.HandleAppendEntries(shorter); !resp.Success || resp.LastIndex != 2 {
		t.Fatalf("late shorter request: success = %v, last index = %d, want true and 2", resp.Success, resp.LastIndex)
	}
	if got := logOf(follower); !slices.Equal(got, []string{"1/1", "2/1"}) {
		t.Fatalf("follower log = %v, want [1/1 2/1]", got)
	}
}
