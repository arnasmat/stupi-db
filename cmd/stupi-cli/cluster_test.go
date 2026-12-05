// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/wal"
)

func TestPeerIDs(t *testing.T) {
	tests := []struct {
		id, size int
		want     []int
	}{
		{id: 1, size: 3, want: []int{2, 3}},
		{id: 2, size: 3, want: []int{1, 3}},
		{id: 3, size: 3, want: []int{1, 2}},
		{id: 4, size: 5, want: []int{1, 2, 3, 5}},
		{id: 1, size: 1, want: []int{}},
	}
	for _, tt := range tests {
		if got := peerIDs(tt.id, tt.size); !slices.Equal(got, tt.want) {
			t.Errorf("peerIDs(%d, %d) = %v, want %v", tt.id, tt.size, got, tt.want)
		}
	}
}

func storedKeys(t *testing.T, directory string, id int) map[string]bool {
	t.Helper()
	store, err := bplustreestore.Open(filepath.Join(directory, fmt.Sprintf("node%d", id)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	entries, err := store.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	keys := make(map[string]bool)
	for _, entry := range entries {
		keys[string(entry.Key)] = true
	}
	return keys
}

func runSession(t *testing.T, directory, input string) {
	t.Helper()
	var output bytes.Buffer
	if err := runCLI(strings.NewReader(input), &output, directory); err != nil {
		t.Fatalf("runCLI: %v\noutput: %s", err, output.String())
	}
}

func wantKeysOnEveryNode(t *testing.T, directory string, size int, keys ...string) {
	t.Helper()
	for id := 1; id <= size; id++ {
		stored := storedKeys(t, directory, id)
		for _, key := range keys {
			if !stored[key] {
				t.Errorf("node %d = %v, missing %q", id, stored, key)
			}
		}
	}
}

func TestEveryNodeHasTheLastWriteAfterQuit(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "stupi.db")

	runSession(t, directory, "yes\nCREATE\nPUT a 1\nPUT b 2\nquit\n")

	wantKeysOnEveryNode(t, directory, clusterSize, "a", "b")
}

func TestEveryNodeStaysInSyncAcrossRestarts(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "stupi.db")

	runSession(t, directory, "yes\nCREATE\nPUT a 1\nquit\n")
	runSession(t, directory, "PUT b 2\nDEL a\nquit\n")

	wantKeysOnEveryNode(t, directory, clusterSize, "b")
	for id := 1; id <= clusterSize; id++ {
		if storedKeys(t, directory, id)["a"] {
			t.Errorf("node %d still has a after DEL a", id)
		}
	}
}

func TestRaftLogIsTheOnlyLogOnDisk(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "stupi.db")
	runSession(t, directory, "yes\nCREATE\nPUT a 1\nquit\n")

	nodeDirectory := filepath.Join(directory, "node1")
	log, entries, err := wal.Open(filepath.Join(nodeDirectory, logFileName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	if len(entries) != 1 || string(entries[0].Key) != "a" {
		t.Fatalf("raft log entries = %+v, want exactly the one PUT a", entries)
	}
	files, err := os.ReadDir(nodeDirectory)
	if err != nil {
		t.Fatal(err)
	}
	logFiles := 0
	for _, file := range files {
		if strings.Contains(file.Name(), "wal") {
			logFiles++
		}
	}
	if logFiles != 1 {
		t.Fatalf("node directory has %d log files, want 1", logFiles)
	}
}

func TestOpenClusterWorksForAnyClusterSize(t *testing.T) {
	const size = 5
	directory := t.TempDir()
	cluster, err := openCluster(directory, size, true, 8192)
	if err != nil {
		t.Fatal(err)
	}
	if len(cluster.nodes) != size {
		t.Fatalf("started %d nodes, want %d", len(cluster.nodes), size)
	}

	if err := cluster.leader.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := cluster.leader.Put([]byte("b"), []byte("2")); err != nil {
		t.Fatal(err)
	}
	if err := cluster.close(); err != nil {
		t.Fatal(err)
	}

	wantKeysOnEveryNode(t, directory, size, "a", "b")
}

func TestOpenClusterClosesOpenedReplicasWhenOneFails(t *testing.T) {
	directory := t.TempDir()
	store, err := bplustreestore.Create(filepath.Join(directory, "node1"), 8192)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := openCluster(directory, 3, false, 0); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("openCluster err = %v, want os.ErrNotExist for the missing node2", err)
	}
	if err := os.RemoveAll(directory); err != nil {
		t.Fatalf("files still open after the failed openCluster: %v", err)
	}
}
