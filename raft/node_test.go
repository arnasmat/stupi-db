// VIBECODED TESTS BY AI

package raft

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/arnasmat/stupi-db/wal"
)

type fakeStateMachine struct {
	applied  []uint64
	keys     map[string]bool
	failWith error
}

func newFakeStateMachine() *fakeStateMachine {
	return &fakeStateMachine{keys: make(map[string]bool)}
}

func (sm *fakeStateMachine) Apply(entry wal.Entry) (bool, error) {
	if sm.failWith != nil {
		return false, sm.failWith
	}
	key := string(entry.Key)
	existed := sm.keys[key]
	switch entry.Type {
	case wal.EntryPut:
		sm.keys[key] = true
	case wal.EntryDelete:
		delete(sm.keys, key)
	}
	sm.applied = append(sm.applied, entry.Index)
	return existed, nil
}

type fakeLogStore struct {
	entries  []wal.Entry
	failWith error
}

func newFakeLogStore() *fakeLogStore {
	return &fakeLogStore{}
}

func (store *fakeLogStore) Entries() ([]wal.Entry, error) {
	if store.failWith != nil {
		return nil, store.failWith
	}
	return slices.Clone(store.entries), nil
}

func (store *fakeLogStore) Append(entries ...wal.Entry) error {
	if store.failWith != nil {
		return store.failWith
	}
	store.entries = append(store.entries, entries...)
	return nil
}

func (store *fakeLogStore) TruncateAfter(index uint64) error {
	if store.failWith != nil {
		return store.failWith
	}
	store.entries = slices.DeleteFunc(store.entries, func(entry wal.Entry) bool { return entry.Index > index })
	return nil
}

type fakeStateStore struct {
	state    State
	saves    int
	failWith error
}

func newFakeStateStore() *fakeStateStore {
	return &fakeStateStore{}
}

func members(ids ...int) map[int]string {
	members := make(map[int]string, len(ids))
	for _, id := range ids {
		members[id] = ""
	}
	return members
}

func clusterStateStore(ids ...int) *fakeStateStore {
	return &fakeStateStore{state: State{Members: members(ids...)}}
}

func (store *fakeStateStore) Load() (State, error) {
	return store.state, nil
}

func (store *fakeStateStore) Save(state State) error {
	if store.failWith != nil {
		return store.failWith
	}
	store.state = state
	store.saves++
	return nil
}

func mustNode(node *Node, err error) *Node {
	if err != nil {
		panic(err)
	}
	return node
}

func summarize(entries []wal.Entry) []string {
	summary := []string{}
	for _, entry := range entries {
		summary = append(summary, fmt.Sprintf("%d/%d", entry.Index, entry.Term))
	}
	return summary
}

type testCluster struct {
	transport *MemoryTransport
	nodes     map[int]*Node
	machines  map[int]*fakeStateMachine
	stores    map[int]*fakeLogStore
	terms     map[int]*fakeStateStore
}

func newTestCluster(size int) *testCluster {
	cluster := &testCluster{
		transport: NewMemoryTransport(),
		nodes:     make(map[int]*Node),
		machines:  make(map[int]*fakeStateMachine),
		stores:    make(map[int]*fakeLogStore),
		terms:     make(map[int]*fakeStateStore),
	}
	ids := make([]int, 0, size)
	for id := 1; id <= size; id++ {
		ids = append(ids, id)
	}
	for _, id := range ids {
		cluster.machines[id] = newFakeStateMachine()
		cluster.stores[id] = newFakeLogStore()
		cluster.terms[id] = clusterStateStore(ids...)
		cluster.startNode(id)
	}
	return cluster
}

func (cluster *testCluster) startNode(id int) *Node {
	store := cluster.stores[id]
	node := mustNode(NewNode(id, "", cluster.transport, cluster.machines[id], store, cluster.terms[id], 0))
	cluster.transport.Register(node)
	cluster.nodes[id] = node
	return node
}

func (cluster *testCluster) electLeader(id int, term uint64) *Node {
	node := cluster.nodes[id]
	node.currentTerm = term
	node.becomeLeader()
	return node
}

func testEntry(index, term uint64) wal.Entry {
	return wal.Entry{
		Index: index,
		Term:  term,
		Type:  wal.EntryPut,
		Key:   fmt.Appendf(nil, "k%d-t%d", index, term),
	}
}

func logWithTerms(terms ...uint64) []wal.Entry {
	log := make([]wal.Entry, 0, len(terms))
	for i, term := range terms {
		log = append(log, testEntry(uint64(i+1), term))
	}
	return log
}

func logOf(node *Node) []string {
	return summarize(node.log)
}

func mustPropose(t *testing.T, node *Node, key string) {
	t.Helper()
	if _, err := node.Propose(wal.EntryPut, []byte(key), []byte("value")); err != nil {
		t.Fatalf("Propose(%q): %v", key, err)
	}
}

func TestProposeCommitsAndFollowersApplyOnNextMessage(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)

	mustPropose(t, leader, "a")

	if leader.commitIndex != 1 {
		t.Fatalf("leader commitIndex = %d, want 1", leader.commitIndex)
	}
	if got := cluster.machines[1].applied; !slices.Equal(got, []uint64{1}) {
		t.Fatalf("leader applied %v, want [1]", got)
	}
	for _, id := range []int{2, 3} {
		if got, want := logOf(cluster.nodes[id]), logOf(leader); !slices.Equal(got, want) {
			t.Fatalf("node %d log = %v, want %v", id, got, want)
		}
		if got := cluster.machines[id].applied; len(got) != 0 {
			t.Fatalf("node %d applied %v before learning about the commit", id, got)
		}
	}

	if err := leader.Heartbeat(); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	for _, id := range []int{2, 3} {
		if got := cluster.machines[id].applied; !slices.Equal(got, []uint64{1}) {
			t.Fatalf("node %d applied %v after heartbeat, want [1]", id, got)
		}
	}
}

func TestProposeOnFollowerReturnsErrNotLeader(t *testing.T) {
	cluster := newTestCluster(3)
	cluster.electLeader(1, 1)
	follower := cluster.nodes[2]

	_, err := follower.Propose(wal.EntryPut, []byte("a"), []byte("1"))

	if !errors.Is(err, ErrNotLeader) {
		t.Fatalf("err = %v, want ErrNotLeader", err)
	}
	if len(follower.log) != 0 {
		t.Fatalf("follower log = %v, want empty", logOf(follower))
	}
}

func TestProposeCommitsWithOneFollowerDown(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.transport.Disconnect(3)

	mustPropose(t, leader, "a")

	if leader.commitIndex != 1 {
		t.Fatalf("leader commitIndex = %d, want 1", leader.commitIndex)
	}
	if len(cluster.nodes[3].log) != 0 {
		t.Fatalf("disconnected node 3 log = %v, want empty", logOf(cluster.nodes[3]))
	}
}

func TestProposeWithoutMajorityCommitsLater(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.transport.Disconnect(2)
	cluster.transport.Disconnect(3)

	_, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("1"))

	if !errors.Is(err, ErrNotConfirmedByMajority) {
		t.Fatalf("err = %v, want ErrNotConfirmedByMajority", err)
	}
	if leader.commitIndex != 0 {
		t.Fatalf("commitIndex = %d, want 0", leader.commitIndex)
	}
	if len(cluster.machines[1].applied) != 0 {
		t.Fatalf("leader applied %v an uncommitted entry", cluster.machines[1].applied)
	}
	if len(leader.log) != 1 {
		t.Fatalf("leader log = %v, the entry must stay in the log", logOf(leader))
	}

	cluster.transport.Reconnect(2)
	mustPropose(t, leader, "b")

	if leader.commitIndex != 2 {
		t.Fatalf("commitIndex = %d, want 2", leader.commitIndex)
	}
	if got := cluster.machines[1].applied; !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("leader applied %v, want [1 2]", got)
	}
}

func TestDisconnectedFollowerCatchesUp(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.transport.Disconnect(3)
	mustPropose(t, leader, "a")
	mustPropose(t, leader, "b")
	mustPropose(t, leader, "c")

	cluster.transport.Reconnect(3)
	mustPropose(t, leader, "d")

	if got, want := logOf(cluster.nodes[3]), logOf(leader); !slices.Equal(got, want) {
		t.Fatalf("node 3 log = %v, want %v", got, want)
	}
	if err := leader.Heartbeat(); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if got := cluster.machines[3].applied; !slices.Equal(got, []uint64{1, 2, 3, 4}) {
		t.Fatalf("node 3 applied %v, want [1 2 3 4]", got)
	}
}

func TestConflictingFollowerEntriesAreReplaced(t *testing.T) {
	cluster := newTestCluster(3)
	cluster.nodes[1].log = logWithTerms(1, 2)
	cluster.nodes[2].log = logWithTerms(1, 2)
	cluster.nodes[2].currentTerm = 2
	cluster.nodes[3].log = logWithTerms(1, 1, 1)
	cluster.nodes[3].currentTerm = 1
	leader := cluster.electLeader(1, 2)

	mustPropose(t, leader, "a")

	want := []string{"1/1", "2/2", "3/2"}
	if got := logOf(cluster.nodes[3]); !slices.Equal(got, want) {
		t.Fatalf("node 3 log = %v, want %v", got, want)
	}
}

func TestLeaderStepsDownOnHigherTerm(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.nodes[2].currentTerm = 5

	_, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("1"))

	if !errors.Is(err, ErrNotLeader) {
		t.Fatalf("err = %v, want ErrNotLeader", err)
	}
	if leader.role != follower {
		t.Fatalf("role = %v, want follower", leader.role)
	}
	if leader.currentTerm != 5 {
		t.Fatalf("currentTerm = %d, want 5", leader.currentTerm)
	}
	if got := cluster.nodes[3].lastIndex(); got != 0 {
		t.Fatalf("node 3 lastIndex = %d, want 0 (a stepped-down leader must not keep replicating)", got)
	}
}

func TestOldTermEntryIsNotCommittedByCounting(t *testing.T) {
	cluster := newTestCluster(3)
	for id := 1; id <= 3; id++ {
		cluster.nodes[id].log = logWithTerms(1)
		cluster.nodes[id].currentTerm = 1
	}
	leader := cluster.electLeader(1, 2)

	if err := leader.Heartbeat(); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if leader.matchIndex[2] != 1 || leader.matchIndex[3] != 1 {
		t.Fatalf("matchIndex = %v, want every follower at 1", leader.matchIndex)
	}
	if leader.commitIndex != 0 {
		t.Fatalf("commitIndex = %d, old-term entry must not commit by counting", leader.commitIndex)
	}

	mustPropose(t, leader, "a")

	if leader.commitIndex != 2 {
		t.Fatalf("commitIndex = %d, want 2", leader.commitIndex)
	}
	if got := cluster.machines[1].applied; !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("leader applied %v, want [1 2]", got)
	}
}

type countingTransport struct {
	inner Transport
	calls int
}

func (transport *countingTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	transport.calls++
	return transport.inner.AppendEntries(peerID, req)
}

func (transport *countingTransport) RequestVote(peerID int, req RequestVoteRequest) (RequestVoteResponse, error) {
	transport.calls++
	return transport.inner.RequestVote(peerID, req)
}

func (transport *countingTransport) TimeoutNow(peerID int, req TimeoutNowRequest) error {
	transport.calls++
	return transport.inner.TimeoutNow(peerID, req)
}

func TestFarBehindFollowerCatchesUpInTwoMessages(t *testing.T) {
	memory := NewMemoryTransport()
	counter := &countingTransport{inner: memory}
	leader := mustNode(NewNode(1, "", counter, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2), 0))
	follower := mustNode(NewNode(2, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2), 0))
	memory.Register(leader)
	memory.Register(follower)

	terms := make([]uint64, 50)
	for i := range terms {
		terms[i] = 1
	}
	leader.log = logWithTerms(terms...)
	leader.currentTerm = 1
	leader.becomeLeader()

	leader.mu.Lock()
	leader.replicateTo(2)
	leader.mu.Unlock()

	if counter.calls != 2 {
		t.Fatalf("sent %d messages, want 2 (LastIndex hint should skip stepping back one by one)", counter.calls)
	}
	if follower.lastIndex() != 50 || leader.matchIndex[2] != 50 {
		t.Fatalf("follower lastIndex = %d, matchIndex = %d, want 50 and 50", follower.lastIndex(), leader.matchIndex[2])
	}
}

func TestHandleAppendEntries(t *testing.T) {
	tests := []struct {
		name       string
		nodeTerm   uint64
		nodeLog    []wal.Entry
		nodeCommit uint64
		req        AppendEntriesRequest

		wantSuccess   bool
		wantTerm      uint64
		wantLastIndex uint64
		wantLog       []string
		wantCommit    uint64
	}{
		{
			name:     "rejects a leader from an older term",
			nodeTerm: 3, nodeLog: logWithTerms(1),
			req:         AppendEntriesRequest{Term: 2, PrevLogIndex: 1, PrevLogTerm: 1, Entries: []wal.Entry{testEntry(2, 2)}},
			wantSuccess: false, wantTerm: 3, wantLastIndex: 1,
			wantLog: []string{"1/1"},
		},
		{
			name:     "rejects a missing previous entry and hints where its log ends",
			nodeTerm: 1, nodeLog: logWithTerms(1, 1),
			req:         AppendEntriesRequest{Term: 1, PrevLogIndex: 5, PrevLogTerm: 1, Entries: []wal.Entry{testEntry(6, 1)}},
			wantSuccess: false, wantTerm: 1, wantLastIndex: 2,
			wantLog: []string{"1/1", "2/1"},
		},
		{
			name:     "rejects a previous entry with a different term but adopts the newer term",
			nodeTerm: 1, nodeLog: logWithTerms(1, 1),
			req:         AppendEntriesRequest{Term: 2, PrevLogIndex: 2, PrevLogTerm: 2},
			wantSuccess: false, wantTerm: 2, wantLastIndex: 2,
			wantLog: []string{"1/1", "2/1"},
		},
		{
			name:     "appends new entries",
			nodeTerm: 1, nodeLog: logWithTerms(1),
			req:         AppendEntriesRequest{Term: 1, PrevLogIndex: 1, PrevLogTerm: 1, Entries: []wal.Entry{testEntry(2, 1), testEntry(3, 1)}},
			wantSuccess: true, wantTerm: 1, wantLastIndex: 3,
			wantLog: []string{"1/1", "2/1", "3/1"},
		},
		{
			name:     "duplicate message changes nothing",
			nodeTerm: 1, nodeLog: logWithTerms(1, 1, 1),
			req:         AppendEntriesRequest{Term: 1, PrevLogIndex: 1, PrevLogTerm: 1, Entries: []wal.Entry{testEntry(2, 1), testEntry(3, 1)}},
			wantSuccess: true, wantTerm: 1, wantLastIndex: 3,
			wantLog: []string{"1/1", "2/1", "3/1"},
		},
		{
			name:     "late shorter message does not remove newer entries",
			nodeTerm: 1, nodeLog: logWithTerms(1, 1, 1),
			req:         AppendEntriesRequest{Term: 1, PrevLogIndex: 0, PrevLogTerm: 0, Entries: []wal.Entry{testEntry(1, 1)}},
			wantSuccess: true, wantTerm: 1, wantLastIndex: 3,
			wantLog: []string{"1/1", "2/1", "3/1"},
		},
		{
			name:     "conflicting entry replaces it and everything after it",
			nodeTerm: 1, nodeLog: logWithTerms(1, 1, 1),
			req:         AppendEntriesRequest{Term: 2, PrevLogIndex: 1, PrevLogTerm: 1, Entries: []wal.Entry{testEntry(2, 2)}},
			wantSuccess: true, wantTerm: 2, wantLastIndex: 2,
			wantLog: []string{"1/1", "2/2"},
		},
		{
			name:     "commit index follows the leader but not past the new entries",
			nodeTerm: 1, nodeLog: logWithTerms(1),
			req:         AppendEntriesRequest{Term: 1, PrevLogIndex: 1, PrevLogTerm: 1, Entries: []wal.Entry{testEntry(2, 1)}, LeaderCommit: 10},
			wantSuccess: true, wantTerm: 1, wantLastIndex: 2,
			wantLog: []string{"1/1", "2/1"}, wantCommit: 2,
		},
		{
			name:     "commit index never goes backwards",
			nodeTerm: 1, nodeLog: logWithTerms(1, 1, 1), nodeCommit: 3,
			req:         AppendEntriesRequest{Term: 1, PrevLogIndex: 1, PrevLogTerm: 1, LeaderCommit: 1},
			wantSuccess: true, wantTerm: 1, wantLastIndex: 3,
			wantLog: []string{"1/1", "2/1", "3/1"}, wantCommit: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node := mustNode(NewNode(1, "", nil, newFakeStateMachine(), newFakeLogStore(), newFakeStateStore(), 0))
			node.currentTerm = tt.nodeTerm
			node.log = tt.nodeLog
			node.commitIndex = tt.nodeCommit

			resp := node.HandleAppendEntries(tt.req)

			if resp.Success != tt.wantSuccess {
				t.Errorf("Success = %v, want %v", resp.Success, tt.wantSuccess)
			}
			if resp.Term != tt.wantTerm || node.currentTerm != tt.wantTerm {
				t.Errorf("reply Term = %d, node term = %d, want %d", resp.Term, node.currentTerm, tt.wantTerm)
			}
			if resp.LastIndex != tt.wantLastIndex {
				t.Errorf("LastIndex = %d, want %d", resp.LastIndex, tt.wantLastIndex)
			}
			if got := logOf(node); !slices.Equal(got, tt.wantLog) {
				t.Errorf("log = %v, want %v", got, tt.wantLog)
			}
			if node.commitIndex != tt.wantCommit {
				t.Errorf("commitIndex = %d, want %d", node.commitIndex, tt.wantCommit)
			}
		})
	}
}

func TestLeaderApplyErrorIsReturnedAndRetried(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	errDisk := errors.New("disk is broken")
	cluster.machines[1].failWith = errDisk

	_, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("1"))

	if !errors.Is(err, errDisk) {
		t.Fatalf("err = %v, want the Apply error", err)
	}
	if leader.commitIndex != 1 || leader.lastApplied != 0 {
		t.Fatalf("commitIndex = %d, lastApplied = %d, want 1 and 0", leader.commitIndex, leader.lastApplied)
	}

	cluster.machines[1].failWith = nil
	mustPropose(t, leader, "b")

	if got := cluster.machines[1].applied; !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("leader applied %v, want [1 2] (the failed entry retried first)", got)
	}
}

func TestFollowerApplyErrorDoesNotRejectEntries(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.machines[2].failWith = errors.New("disk is broken")

	mustPropose(t, leader, "a")
	mustPropose(t, leader, "b")

	if leader.matchIndex[2] != 2 {
		t.Fatalf("matchIndex[2] = %d, want 2: a failed Apply must not reject entries", leader.matchIndex[2])
	}
	if cluster.nodes[2].lastApplied != 0 {
		t.Fatalf("node 2 lastApplied = %d, want 0", cluster.nodes[2].lastApplied)
	}

	cluster.machines[2].failWith = nil
	if err := leader.Heartbeat(); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if got := cluster.machines[2].applied; !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("node 2 applied %v, want [1 2]", got)
	}
}

func TestProposeReturnsWhetherKeyExisted(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)

	steps := []struct {
		entryType   wal.EntryType
		key         string
		wantExisted bool
	}{
		{wal.EntryPut, "a", false},
		{wal.EntryPut, "a", true},
		{wal.EntryDelete, "a", true},
		{wal.EntryDelete, "a", false},
		{wal.EntryDelete, "never-written", false},
	}
	for i, step := range steps {
		existed, err := leader.Propose(step.entryType, []byte(step.key), nil)
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if existed != step.wantExisted {
			t.Fatalf("step %d (type %d, key %q): existed = %v, want %v", i, step.entryType, step.key, existed, step.wantExisted)
		}
	}
}

func TestProposeReturnsExistedOfItsOwnEntry(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	mustPropose(t, leader, "a")

	cluster.transport.Disconnect(2)
	cluster.transport.Disconnect(3)
	if _, err := leader.Propose(wal.EntryDelete, []byte("a"), nil); !errors.Is(err, ErrNotConfirmedByMajority) {
		t.Fatalf("err = %v, want ErrNotConfirmedByMajority", err)
	}
	cluster.transport.Reconnect(2)

	existed, err := leader.Propose(wal.EntryDelete, []byte("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if existed {
		t.Fatal("existed = true, but the stuck delete was applied first, so the key was already gone")
	}
	if got := cluster.machines[1].applied; !slices.Equal(got, []uint64{1, 2, 3}) {
		t.Fatalf("leader applied %v, want [1 2 3]", got)
	}
}
