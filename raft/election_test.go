// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/arnasmat/stupi-db/wal"
)

func campaign(node *Node) error {
	node.mu.Lock()
	defer node.mu.Unlock()
	if node.role == leader {
		return nil
	}
	return node.startElection()
}

func timeOut(t *testing.T, node *Node) {
	t.Helper()
	startTerm := node.currentTerm
	for range maxElectionTicks {
		if err := node.tick(); err != nil {
			t.Fatal(err)
		}
		if node.currentTerm > startTerm {
			return
		}
	}
	t.Fatalf("node %d did not start an election within %d ticks", node.id, maxElectionTicks)
}

func mustTick(t *testing.T, node *Node) {
	t.Helper()
	if err := node.tick(); err != nil {
		t.Fatal(err)
	}
}

func mustHeartbeat(t *testing.T, node *Node) {
	t.Helper()
	if err := node.Heartbeat(); err != nil {
		t.Fatal(err)
	}
}

func TestVoteRules(t *testing.T) {
	tests := []struct {
		name     string
		logTerms []uint64
		term     uint64
		votedFor int
		req      RequestVoteRequest
		want     bool
	}{
		{
			name:     "grants an up-to-date candidate in a newer term",
			logTerms: []uint64{1, 1},
			term:     1,
			req:      RequestVoteRequest{Term: 2, CandidateID: 2, LastLogIndex: 2, LastLogTerm: 1},
			want:     true,
		},
		{
			name: "rejects an older term",
			term: 3,
			req:  RequestVoteRequest{Term: 2, CandidateID: 2},
		},
		{
			name:     "rejects a second candidate in the same term",
			term:     2,
			votedFor: 3,
			req:      RequestVoteRequest{Term: 2, CandidateID: 2},
		},
		{
			name:     "grants the same candidate again",
			term:     2,
			votedFor: 2,
			req:      RequestVoteRequest{Term: 2, CandidateID: 2},
			want:     true,
		},
		{
			name:     "rejects an older last log term even with a longer log",
			logTerms: []uint64{1, 2},
			term:     2,
			req:      RequestVoteRequest{Term: 3, CandidateID: 2, LastLogIndex: 5, LastLogTerm: 1},
		},
		{
			name:     "rejects a shorter log with the same last term",
			logTerms: []uint64{1, 1, 1},
			term:     1,
			req:      RequestVoteRequest{Term: 2, CandidateID: 2, LastLogIndex: 2, LastLogTerm: 1},
		},
		{
			name:     "grants a shorter log with a newer last term",
			logTerms: []uint64{1, 1, 1},
			term:     1,
			req:      RequestVoteRequest{Term: 3, CandidateID: 2, LastLogIndex: 1, LastLogTerm: 2},
			want:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeLogStore()
			store.entries = logWithTerms(tt.logTerms...)
			terms := &fakeStateStore{state: State{Term: tt.term, VotedFor: tt.votedFor, Members: members(1, 2, 3)}}
			node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), store, terms, 0))

			resp := node.HandleRequestVote(tt.req)

			if resp.VoteGranted != tt.want {
				t.Fatalf("VoteGranted = %v, want %v", resp.VoteGranted, tt.want)
			}
			if tt.want && (terms.state.Term != tt.req.Term || terms.state.VotedFor != tt.req.CandidateID) {
				t.Fatalf("saved (term %d, vote %d), want (%d, %d)", terms.state.Term, terms.state.VotedFor, tt.req.Term, tt.req.CandidateID)
			}
		})
	}
}

func TestNewerTermVoteRequestMakesLeaderStepDown(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	mustPropose(t, leader, "a")

	resp := leader.HandleRequestVote(RequestVoteRequest{Term: 2, CandidateID: 3})

	if resp.VoteGranted {
		t.Fatal("granted a vote to a candidate with an outdated log")
	}
	if leader.role != follower || leader.currentTerm != 2 {
		t.Fatalf("role = %d, term = %d; want follower in term 2", leader.role, leader.currentTerm)
	}
}

func TestLeaderDoesNotVoteInItsOwnTerm(t *testing.T) {
	cluster := newTestCluster(3)
	node := cluster.electLeader(1, 2)

	resp := node.HandleRequestVote(RequestVoteRequest{Term: 2, CandidateID: 3})

	if resp.VoteGranted || node.role != leader {
		t.Fatalf("granted = %v, role = %d; a leader must not help elect a second leader in its term", resp.VoteGranted, node.role)
	}
}

func TestVoteIsNotGrantedWhenSavingFails(t *testing.T) {
	terms := &fakeStateStore{state: State{Term: 1, Members: members(1, 2, 3)}, failWith: errors.New("disk full")}
	node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), terms, 0))

	resp := node.HandleRequestVote(RequestVoteRequest{Term: 2, CandidateID: 2})

	if resp.VoteGranted || node.currentTerm != 1 || node.votedFor != nobody {
		t.Fatalf("granted = %v, term = %d, vote = %d; want no vote and term 1 kept", resp.VoteGranted, node.currentTerm, node.votedFor)
	}
}

func TestRestartedNodeDoesNotVoteTwiceInOneTerm(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raft-state.json")
	if err := NewFileStateStore(path).Save(State{Members: members(1, 2, 3)}); err != nil {
		t.Fatal(err)
	}
	logStore := newFakeLogStore()
	node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), logStore, NewFileStateStore(path), 0))
	if !node.HandleRequestVote(RequestVoteRequest{Term: 5, CandidateID: 2}).VoteGranted {
		t.Fatal("first vote not granted")
	}

	restarted := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), logStore, NewFileStateStore(path), 0))

	if restarted.currentTerm != 5 {
		t.Fatalf("term after restart = %d, want 5", restarted.currentTerm)
	}
	if restarted.HandleRequestVote(RequestVoteRequest{Term: 5, CandidateID: 3}).VoteGranted {
		t.Fatal("voted for a second candidate in term 5 after restarting")
	}
}

func TestElectionPicksLeaderAndCommitsNoop(t *testing.T) {
	cluster := newTestCluster(3)
	candidate := cluster.nodes[2]

	timeOut(t, candidate)

	if candidate.role != leader || candidate.currentTerm != 1 {
		t.Fatalf("node 2 role = %d, term = %d; want leader in term 1", candidate.role, candidate.currentTerm)
	}
	if got := logOf(candidate); !slices.Equal(got, []string{"1/1"}) || candidate.log[0].Type != wal.EntryNoop {
		t.Fatalf("leader log = %v, want one no-op entry 1/1", got)
	}
	if candidate.commitIndex != 1 {
		t.Fatalf("commitIndex = %d, want the no-op committed", candidate.commitIndex)
	}

	mustHeartbeat(t, candidate)
	for _, id := range []int{1, 3} {
		node := cluster.nodes[id]
		if node.role != follower || node.currentTerm != 1 || node.leaderID != 2 {
			t.Fatalf("node %d role = %d, term = %d, leader = %d; want follower of 2 in term 1", id, node.role, node.currentTerm, node.leaderID)
		}
		if got := cluster.machines[id].applied; !slices.Equal(got, []uint64{1}) {
			t.Fatalf("node %d applied %v, want [1]", id, got)
		}
	}
}

func TestSingleNodeElectsItself(t *testing.T) {
	node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))

	timeOut(t, node)

	if node.role != leader || node.lastIndex() != 0 {
		t.Fatalf("role = %d, lastIndex = %d; want an empty leader", node.role, node.lastIndex())
	}
}

func TestCandidateWithOutdatedLogLoses(t *testing.T) {
	cluster := newTestCluster(3)
	timeOut(t, cluster.nodes[1])
	cluster.transport.Disconnect(3)
	mustPropose(t, cluster.nodes[1], "a")
	mustPropose(t, cluster.nodes[1], "b")
	cluster.transport.Reconnect(3)

	if err := campaign(cluster.nodes[3]); err != nil {
		t.Fatal(err)
	}

	if cluster.nodes[3].role == leader {
		t.Fatal("node 3 won an election with an outdated log")
	}

	timeOut(t, cluster.nodes[2])
	if cluster.nodes[2].role != leader {
		t.Fatalf("node 2 role = %d, want leader", cluster.nodes[2].role)
	}
	mustHeartbeat(t, cluster.nodes[2])
	if got, want := logOf(cluster.nodes[3]), logOf(cluster.nodes[2]); !slices.Equal(got, want) {
		t.Fatalf("node 3 log = %v, want %v", got, want)
	}
}

func TestElectionWithoutMajorityRetriesInNewTerm(t *testing.T) {
	cluster := newTestCluster(3)
	node := cluster.nodes[1]
	cluster.transport.Disconnect(2)
	cluster.transport.Disconnect(3)

	for range 2 {
		if err := campaign(node); err != nil {
			t.Fatal(err)
		}
	}

	if node.role != candidate || node.currentTerm != 2 {
		t.Fatalf("role = %d, term = %d; want candidate in term 2", node.role, node.currentTerm)
	}

	cluster.transport.Reconnect(2)
	cluster.transport.Reconnect(3)
	if err := campaign(node); err != nil {
		t.Fatal(err)
	}

	if node.role != leader || node.currentTerm != 3 {
		t.Fatalf("role = %d, term = %d; want leader in term 3", node.role, node.currentTerm)
	}
}

func TestLeaderHeartbeatsPreventElections(t *testing.T) {
	cluster := newTestCluster(3)
	timeOut(t, cluster.nodes[1])

	for range 5 * maxElectionTicks {
		for id := 1; id <= 3; id++ {
			mustTick(t, cluster.nodes[id])
		}
	}

	for id := 1; id <= 3; id++ {
		if cluster.nodes[id].currentTerm != 1 {
			t.Fatalf("node %d term = %d, want 1: an election started while the leader was alive", id, cluster.nodes[id].currentTerm)
		}
	}
	if cluster.nodes[1].role != leader {
		t.Fatal("node 1 lost leadership while alive")
	}
}

func TestOldLeaderStepsDownAndDropsItsUncommittedEntry(t *testing.T) {
	cluster := newTestCluster(3)
	oldLeader := cluster.nodes[1]
	timeOut(t, oldLeader)
	cluster.transport.Disconnect(1)
	if _, err := oldLeader.Propose(wal.EntryPut, []byte("lost"), []byte("1")); !errors.Is(err, ErrNotConfirmedByMajority) {
		t.Fatalf("Propose while cut off err = %v, want ErrNotConfirmedByMajority", err)
	}

	newLeader := cluster.nodes[2]
	if err := campaign(newLeader); err != nil {
		t.Fatal(err)
	}
	if newLeader.role != leader {
		t.Fatalf("node 2 role = %d, want leader", newLeader.role)
	}
	cluster.transport.Reconnect(1)
	mustHeartbeat(t, newLeader)

	if oldLeader.role != follower || oldLeader.leaderID != 2 {
		t.Fatalf("old leader role = %d, leader = %d; want follower of 2", oldLeader.role, oldLeader.leaderID)
	}
	if got, want := logOf(oldLeader), logOf(newLeader); !slices.Equal(got, want) {
		t.Fatalf("old leader log = %v, want %v", got, want)
	}
	if cluster.machines[1].keys["lost"] {
		t.Fatal("the uncommitted write was applied")
	}
}

func TestCandidateStepsDownForLeaderOfSameTerm(t *testing.T) {
	cluster := newTestCluster(3)
	node := cluster.nodes[1]
	cluster.transport.Disconnect(2)
	cluster.transport.Disconnect(3)
	if err := campaign(node); err != nil {
		t.Fatal(err)
	}

	resp := node.HandleAppendEntries(AppendEntriesRequest{Term: node.currentTerm, LeaderID: 2})

	if !resp.Success || node.role != follower || node.leaderID != 2 {
		t.Fatalf("success = %v, role = %d, leader = %d; want follower of 2", resp.Success, node.role, node.leaderID)
	}
}

func TestLeaderSendsHeartbeatEveryHeartbeatTicks(t *testing.T) {
	memory := NewMemoryTransport()
	counter := &countingTransport{inner: memory}
	leader := mustNode(NewNode(1, "", counter, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2), 0))
	follower := mustNode(NewNode(2, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2), 0))
	memory.Register(leader)
	memory.Register(follower)
	leader.becomeLeader()

	for range heartbeatTicks - 1 {
		mustTick(t, leader)
	}
	if counter.calls != 0 {
		t.Fatalf("sent %d messages before %d ticks, want 0", counter.calls, heartbeatTicks)
	}
	mustTick(t, leader)
	if counter.calls != 1 {
		t.Fatalf("sent %d messages on tick %d, want 1 heartbeat", counter.calls, heartbeatTicks)
	}
}

func TestRunStartsElectionFromTicks(t *testing.T) {
	node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))
	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan time.Time)
	stopped := make(chan struct{})
	go func() {
		node.Run(ctx, ticks)
		close(stopped)
	}()

	for range maxElectionTicks {
		ticks <- time.Now()
	}
	cancel()
	<-stopped

	if node.role != leader {
		t.Fatalf("role = %d after %d ticks, want leader", node.role, maxElectionTicks)
	}
}

func TestElectionWinnerIsKnownToEveryNode(t *testing.T) {
	cluster := newTestCluster(3)

	if err := campaign(cluster.nodes[2]); err != nil {
		t.Fatal(err)
	}

	want := map[int]Status{
		1: {ID: 1, IsLeader: false, Term: 1, LeaderID: 2},
		2: {ID: 2, IsLeader: true, Term: 1, LeaderID: 2},
		3: {ID: 3, IsLeader: false, Term: 1, LeaderID: 2},
	}
	for id, wantStatus := range want {
		if got := cluster.nodes[id].Status(); got != wantStatus {
			t.Errorf("node %d status = %+v, want %+v", id, got, wantStatus)
		}
	}
}

func tickPastTimeout(t *testing.T, node *Node) {
	t.Helper()
	for range 2 * maxElectionTicks {
		mustTick(t, node)
	}
}

func TestIsolatedNodeDoesNotRaiseItsTerm(t *testing.T) {
	cluster := newTestCluster(3)
	node := cluster.nodes[1]
	cluster.transport.Disconnect(2)
	cluster.transport.Disconnect(3)

	tickPastTimeout(t, node)

	if node.role != follower || node.currentTerm != 0 {
		t.Fatalf("role = %d, term = %d; an isolated node must not raise its term", node.role, node.currentTerm)
	}

	cluster.transport.Reconnect(2)
	cluster.transport.Reconnect(3)
	timeOut(t, node)

	if node.role != leader || node.currentTerm != 1 {
		t.Fatalf("role = %d, term = %d; want leader in term 1 once it can reach a majority", node.role, node.currentTerm)
	}
}

func TestPreVoteIsRefusedWhileTheLeaderIsAlive(t *testing.T) {
	cluster := newTestCluster(3)
	timeOut(t, cluster.nodes[1])
	mustHeartbeat(t, cluster.nodes[1])

	tickPastTimeout(t, cluster.nodes[3])

	for id := 1; id <= 3; id++ {
		if term := cluster.nodes[id].currentTerm; term != 1 {
			t.Fatalf("node %d term = %d, want 1: a node that stopped hearing the leader disrupted the cluster", id, term)
		}
	}
	if cluster.nodes[1].role != leader {
		t.Fatal("node 1 lost leadership")
	}
}

func TestPreVoteDoesNotChangeTheVoter(t *testing.T) {
	node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0))

	resp := node.HandleRequestVote(RequestVoteRequest{Term: 5, CandidateID: 2, PreVote: true})

	if !resp.VoteGranted {
		t.Fatal("pre-vote refused by a node with no leader and an equally empty log")
	}
	if node.currentTerm != 0 || node.votedFor != nobody {
		t.Fatalf("term = %d, vote = %d after a pre-vote; want both unchanged", node.currentTerm, node.votedFor)
	}
}

func TestPreVoteIsRefusedForAnOutdatedLog(t *testing.T) {
	store := newFakeLogStore()
	store.entries = logWithTerms(1, 1)
	node := mustNode(NewNode(1, "", NewMemoryTransport(), newFakeStateMachine(), store, clusterStateStore(1, 2, 3), 0))

	resp := node.HandleRequestVote(RequestVoteRequest{Term: 2, CandidateID: 2, LastLogIndex: 1, LastLogTerm: 1, PreVote: true})

	if resp.VoteGranted {
		t.Fatal("pre-vote granted to a candidate missing entries")
	}
}

func TestCandidateRetriesAfterASplitVote(t *testing.T) {
	cluster := newTestCluster(3)
	node := cluster.nodes[1]
	cluster.transport.Disconnect(2)
	cluster.transport.Disconnect(3)
	if err := campaign(node); err != nil {
		t.Fatal(err)
	}
	if node.role != candidate {
		t.Fatalf("role = %d, want candidate after an election nobody answered", node.role)
	}
	cluster.transport.Reconnect(2)
	cluster.transport.Reconnect(3)

	timeOut(t, node)

	if node.role != leader {
		t.Fatalf("role = %d, term = %d; a candidate must keep trying after its election failed", node.role, node.currentTerm)
	}
}
