// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"errors"
	"slices"
	"testing"

	"github.com/arnasmat/stupi-db/wal"
)

var errDiskFull = errors.New("disk full")

func TestLeaderStoresEntryBeforeReplicating(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)

	mustPropose(t, leader, "a")

	if got, want := summarize(cluster.stores[1].entries), logOf(leader); !slices.Equal(got, want) {
		t.Fatalf("leader store = %v, want %v", got, want)
	}
}

func TestLeaderThatCannotStoreDoesNotReplicate(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.stores[1].failWith = errDiskFull

	if _, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("1")); !errors.Is(err, errDiskFull) {
		t.Fatalf("Propose err = %v, want errDiskFull", err)
	}
	for id := 1; id <= 3; id++ {
		if got := logOf(cluster.nodes[id]); len(got) != 0 {
			t.Fatalf("node %d log = %v, want empty", id, got)
		}
	}
}

func TestFollowersStoreEntriesBeforeReplyingSuccess(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)

	mustPropose(t, leader, "a")
	mustPropose(t, leader, "b")

	for _, id := range []int{2, 3} {
		if got, want := summarize(cluster.stores[id].entries), logOf(leader); !slices.Equal(got, want) {
			t.Fatalf("node %d store = %v, want %v", id, got, want)
		}
	}
}

func TestFollowerThatCannotStoreIsNotCounted(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.stores[2].failWith = errDiskFull
	cluster.stores[3].failWith = errDiskFull

	if _, err := leader.Propose(wal.EntryPut, []byte("a"), []byte("1")); !errors.Is(err, ErrNotConfirmedByMajority) {
		t.Fatalf("Propose err = %v, want ErrNotConfirmedByMajority", err)
	}
	if leader.commitIndex != 0 {
		t.Fatalf("leader commitIndex = %d, want 0", leader.commitIndex)
	}
	for _, id := range []int{2, 3} {
		if got := logOf(cluster.nodes[id]); len(got) != 0 {
			t.Fatalf("node %d log = %v, want empty (nothing stored)", id, got)
		}
	}
}

func TestOneFollowerThatCannotStoreDoesNotBlockMajority(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	cluster.stores[2].failWith = errDiskFull

	mustPropose(t, leader, "a")

	if leader.commitIndex != 1 {
		t.Fatalf("leader commitIndex = %d, want 1", leader.commitIndex)
	}
}

func TestConflictingEntriesAreTruncatedInStore(t *testing.T) {
	cluster := newTestCluster(3)
	cluster.stores[1].entries = logWithTerms(1, 3)
	cluster.stores[2].entries = logWithTerms(1, 2, 2)
	cluster.stores[3].entries = logWithTerms(1, 3)
	for id := 1; id <= 3; id++ {
		cluster.startNode(id, 3)
	}
	leader := cluster.electLeader(1, 3)

	mustPropose(t, leader, "a")

	want := []string{"1/1", "2/3", "3/3"}
	if got := summarize(cluster.stores[2].entries); !slices.Equal(got, want) {
		t.Fatalf("node 2 store = %v, want %v", got, want)
	}
	if got := logOf(cluster.nodes[2]); !slices.Equal(got, want) {
		t.Fatalf("node 2 log = %v, want %v", got, want)
	}
}

func TestNodeStartsWithTermOfLastStoredEntry(t *testing.T) {
	store := newFakeLogStore()
	store.entries = logWithTerms(1, 1, 4)

	node := mustNode(NewNode(1, nil, nil, newFakeStateMachine(), store, newFakeTermStore()))

	if node.currentTerm != 4 {
		t.Fatalf("currentTerm = %d, want 4", node.currentTerm)
	}
	if got := logOf(node); !slices.Equal(got, []string{"1/1", "2/1", "3/4"}) {
		t.Fatalf("log = %v, want the stored entries", got)
	}
}

func TestNewNodeFailsWhenLogCannotBeLoaded(t *testing.T) {
	store := newFakeLogStore()
	store.failWith = errDiskFull

	if _, err := NewNode(1, nil, nil, newFakeStateMachine(), store, newFakeTermStore()); !errors.Is(err, errDiskFull) {
		t.Fatalf("NewNode err = %v, want errDiskFull", err)
	}
}

func TestRestartedClusterDeliversWritesFollowersMissed(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.electLeader(1, 1)
	mustPropose(t, leader, "a")
	mustPropose(t, leader, "b")
	for _, id := range []int{2, 3} {
		if cluster.machines[id].keys["b"] {
			t.Fatalf("node %d applied b before restart, test setup is wrong", id)
		}
	}

	for id := 1; id <= 3; id++ {
		cluster.startNode(id, 3)
	}
	leader = cluster.nodes[1]
	leader.becomeLeader()
	mustPropose(t, leader, "c")
	if err := leader.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	for id := 1; id <= 3; id++ {
		for _, key := range []string{"a", "b", "c"} {
			if !cluster.machines[id].keys[key] {
				t.Errorf("node %d is missing %q after restart", id, key)
			}
		}
	}
}
