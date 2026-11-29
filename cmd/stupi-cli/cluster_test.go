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
		id, count int
		want      []int
	}{
		{id: 1, count: 3, want: []int{2, 3}},
		{id: 2, count: 3, want: []int{1, 3}},
		{id: 3, count: 3, want: []int{1, 2}},
		{id: 4, count: 5, want: []int{1, 2, 3, 5}},
		{id: 1, count: 1, want: []int{}},
	}
	for _, tt := range tests {
		if got := peerIDs(tt.id, tt.count); !slices.Equal(got, tt.want) {
			t.Errorf("peerIDs(%d, %d) = %v, want %v", tt.id, tt.count, got, tt.want)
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

func TestRestartDeliversWriteFollowersMissed(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "stupi.db")

	runSession(t, directory, "yes\nPUT a 1\nPUT b 2\nquit\n")
	for _, id := range []int{2, 3} {
		if keys := storedKeys(t, directory, id); !keys["a"] || keys["b"] {
			t.Fatalf("node %d after first session = %v, want a only (b not applied yet)", id, keys)
		}
	}

	runSession(t, directory, "PUT c 3\nPUT d 4\nquit\n")
	for id := 1; id <= nodeCount; id++ {
		keys := storedKeys(t, directory, id)
		for _, key := range []string{"a", "b", "c"} {
			if !keys[key] {
				t.Errorf("node %d after restart = %v, missing %q", id, keys, key)
			}
		}
	}
}

func TestRaftLogIsTheOnlyLogOnDisk(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "stupi.db")
	runSession(t, directory, "yes\nPUT a 1\nquit\n")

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
	leader, files, err := openCluster(t.TempDir(), size, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeAll(files) })
	if len(files) != size {
		t.Fatalf("opened files for %d nodes, want %d", len(files), size)
	}

	if err := leader.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := leader.Put([]byte("b"), []byte("2")); err != nil {
		t.Fatal(err)
	}

	for index, node := range files {
		value, found, err := node.store.Get([]byte("a"))
		if err != nil || !found || !bytes.Equal(value, []byte("1")) {
			t.Errorf("node %d Get(a) = (%q, %v, %v), want \"1\"", index+1, value, found, err)
		}
	}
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

	if _, _, err := openCluster(directory, 3, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("openCluster err = %v, want os.ErrNotExist for the missing node2", err)
	}
	if err := os.RemoveAll(directory); err != nil {
		t.Fatalf("files still open after the failed openCluster: %v", err)
	}
}
