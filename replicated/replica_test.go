// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package replicated

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/wal"
)

type localTransport map[int]*raft.Node

func (nodes localTransport) AppendEntries(peerID int, req raft.AppendEntriesRequest) (raft.AppendEntriesResponse, error) {
	return nodes[peerID].HandleAppendEntries(req), nil
}

func (nodes localTransport) RequestVote(peerID int, req raft.RequestVoteRequest) (raft.RequestVoteResponse, error) {
	return nodes[peerID].HandleRequestVote(req), nil
}

func (nodes localTransport) TimeoutNow(peerID int, req raft.TimeoutNowRequest) error {
	return nodes[peerID].HandleTimeoutNow(req)
}

func newTestReplicas(t *testing.T) []*Replica {
	t.Helper()
	transport := localTransport{}
	replicas := make([]*Replica, 0, 3)
	for id := 1; id <= 3; id++ {
		dir := t.TempDir()
		store, err := bplustreestore.Create(dir, 8192)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		log, _, err := wal.Open(filepath.Join(dir, "wal.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = log.Close() })
		state := raft.NewFileStateStore(filepath.Join(dir, "raft-state.json"))
		if err := state.Save(raft.State{Members: map[int]string{1: "", 2: "", 3: ""}}); err != nil {
			t.Fatal(err)
		}
		replica, err := NewReplica(id, "", transport, store, log, state)
		if err != nil {
			t.Fatal(err)
		}
		transport[id] = replica.Node()
		replicas = append(replicas, replica)
	}
	if _, err := tickUntilLeader(replicas[0].Node()); err != nil {
		t.Fatal(err)
	}
	return replicas
}

func tickUntilLeader(nodes ...*raft.Node) (*raft.Node, error) {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	defer func() {
		cancel()
		running.Wait()
	}()
	ticks := make([]chan time.Time, len(nodes))
	for i, node := range nodes {
		ticks[i] = make(chan time.Time)
		running.Go(func() { node.Run(ctx, ticks[i]) })
	}
	for range 1000 {
		for i, node := range nodes {
			if node.Status().IsLeader {
				return node, nil
			}
			ticks[i] <- time.Time{}
		}
	}
	return nil, errors.New("no node became leader")
}

func wantValue(t *testing.T, replica *Replica, key, want string) {
	t.Helper()
	got, found, err := replica.Get([]byte(key))
	if err != nil || !found || !bytes.Equal(got, []byte(want)) {
		t.Fatalf("Get(%q) = (%q, %v, %v), want %q", key, got, found, err, want)
	}
}

func wantMissing(t *testing.T, replica *Replica, key string) {
	t.Helper()
	if _, found, err := replica.Get([]byte(key)); err != nil || found {
		t.Fatalf("Get(%q) found = %v, err = %v, want missing", key, found, err)
	}
}

func TestWritesReachEveryReplica(t *testing.T) {
	replicas := newTestReplicas(t)
	leader := replicas[0]

	if err := leader.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := leader.Put([]byte("b"), []byte("2")); err != nil {
		t.Fatal(err)
	}

	wantValue(t, leader, "a", "1")
	wantValue(t, leader, "b", "2")
	for _, follower := range replicas[1:] {
		wantValue(t, follower, "a", "1")
		wantMissing(t, follower, "b")
	}
}

func TestDeleteReportsWhetherKeyExisted(t *testing.T) {
	leader := newTestReplicas(t)[0]
	if err := leader.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}

	existed, err := leader.Delete([]byte("a"))
	if err != nil || !existed {
		t.Fatalf("Delete existing = (%v, %v), want (true, nil)", existed, err)
	}
	wantMissing(t, leader, "a")

	existed, err = leader.Delete([]byte("a"))
	if err != nil || existed {
		t.Fatalf("Delete missing = (%v, %v), want (false, nil)", existed, err)
	}
}

func TestInvalidPutIsRejectedBeforeReplication(t *testing.T) {
	leader := newTestReplicas(t)[0]

	tooLong := bytes.Repeat([]byte("k"), 101)
	if err := leader.Put(tooLong, []byte("v")); !errors.Is(err, bplustree.ErrKeyTooLong) {
		t.Fatalf("Put long key err = %v, want ErrKeyTooLong", err)
	}

	if err := leader.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatalf("Put after rejected write = %v, want nil (log must not be stuck)", err)
	}
	wantValue(t, leader, "a", "1")
}

func TestFollowerRejectsWrites(t *testing.T) {
	follower := newTestReplicas(t)[1]
	if err := follower.Put([]byte("a"), []byte("1")); !errors.Is(err, raft.ErrNotLeader) {
		t.Fatalf("Put on follower err = %v, want ErrNotLeader", err)
	}
	wantMissing(t, follower, "a")
}

func TestRangeReadsComeFromLocalDatabase(t *testing.T) {
	leader := newTestReplicas(t)[0]
	for _, key := range []string{"a", "b", "c"} {
		if err := leader.Put([]byte(key), []byte(key+"-value")); err != nil {
			t.Fatal(err)
		}
	}

	entries, err := leader.GetRange([]byte("a"), []byte("b"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("GetRange = (%v, %v), want 2 entries", entries, err)
	}

	result, cursor, err := leader.Traverse(nil, 2)
	if err != nil || len(result.Entries) != 2 || cursor == nil {
		t.Fatalf("Traverse = (%+v, %v, %v), want 2 entries and a cursor", result, cursor, err)
	}
	next, _, err := leader.Continue(cursor)
	if err != nil || len(next.Entries) != 1 || string(next.Entries[0].Key) != "c" {
		t.Fatalf("Continue = (%+v, %v), want only c", next, err)
	}
}

// singleNode opens a one-node cluster in dir, so writes commit without peers.
func singleNode(t *testing.T, dir string, create bool) (*Replica, *bplustreestore.Store, *wal.WAL) {
	t.Helper()
	var store *bplustreestore.Store
	var err error
	if create {
		store, err = bplustreestore.Create(dir, 8192)
	} else {
		store, err = bplustreestore.Open(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	log, _, err := wal.Open(filepath.Join(dir, "wal.db"))
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	replica, err := NewReplica(1, "", nil, store, log, raft.NewFileStateStore(filepath.Join(dir, "raft-state.json")))
	if err != nil {
		_ = store.Close()
		_ = log.Close()
		t.Fatal(err)
	}
	if _, err := tickUntilLeader(replica.Node()); err != nil {
		_ = store.Close()
		_ = log.Close()
		t.Fatal(err)
	}
	return replica, store, log
}

func TestRestartResumesFromAppliedIndex(t *testing.T) {
	dir := t.TempDir()
	replica, store, log := singleNode(t, dir, true)
	for _, key := range []string{"a", "b", "c"} {
		if err := replica.Put([]byte(key), []byte(key+"-value")); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(store.Close(), log.Close()); err != nil {
		t.Fatal(err)
	}

	// Log: 1 no-op (term 1), 2-4 puts, 5 no-op from winning term 2 after the restart.
	replica, store, log = singleNode(t, dir, false)
	t.Cleanup(func() { _ = store.Close(); _ = log.Close() })
	if applied, err := store.AppliedIndex(); err != nil || applied != 5 {
		t.Fatalf("AppliedIndex after restart = (%d, %v), want 5", applied, err)
	}
	// Data is readable before any heartbeat: nothing needs replaying.
	for _, key := range []string{"a", "b", "c"} {
		wantValue(t, replica, key, key+"-value")
	}

	if err := replica.Put([]byte("d"), []byte("d-value")); err != nil {
		t.Fatal(err)
	}
	wantValue(t, replica, "d", "d-value")
	if applied, err := store.AppliedIndex(); err != nil || applied != 6 {
		t.Fatalf("AppliedIndex after new write = (%d, %v), want 6", applied, err)
	}
}

// If the WAL is lost while the tree is kept, new writes would get indexes the
// tree already counts as applied and be silently dropped. The replica must
// refuse to start instead.
func TestNewReplicaRefusesTreeAheadOfLog(t *testing.T) {
	dir := t.TempDir()
	replica, store, log := singleNode(t, dir, true)
	for _, key := range []string{"a", "b"} {
		if err := replica.Put([]byte(key), []byte("v")); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(store.Close(), log.Close()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "wal.db")); err != nil {
		t.Fatal(err)
	}

	store, err := bplustreestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	log, _, err = wal.Open(filepath.Join(dir, "wal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })

	if _, err := NewReplica(1, "", nil, store, log, raft.NewFileStateStore(filepath.Join(dir, "raft-state.json"))); err == nil {
		t.Fatal("NewReplica started with a tree ahead of an empty WAL")
	}
}
