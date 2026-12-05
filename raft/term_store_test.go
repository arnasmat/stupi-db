// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileTermStoreRoundTrip(t *testing.T) {
	directory := t.TempDir()
	store := NewFileTermStore(filepath.Join(directory, "term.db"))

	if term, votedFor, err := store.Load(); err != nil || term != 0 || votedFor != nobody {
		t.Fatalf("Load on missing file = (%d, %d, %v), want (0, 0, nil)", term, votedFor, err)
	}
	for _, want := range []struct {
		term     uint64
		votedFor int
	}{{5, 2}, {6, nobody}, {7, 3}} {
		if err := store.Save(want.term, want.votedFor); err != nil {
			t.Fatal(err)
		}
		term, votedFor, err := NewFileTermStore(filepath.Join(directory, "term.db")).Load()
		if err != nil || term != want.term || votedFor != want.votedFor {
			t.Fatalf("Load = (%d, %d, %v), want (%d, %d, nil)", term, votedFor, err, want.term, want.votedFor)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, "term.db.tmp")); !os.IsNotExist(err) {
		t.Fatalf("temporary file left behind: %v", err)
	}
}

func TestFileTermStoreRejectsWrongSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "term.db")
	if err := os.WriteFile(path, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewFileTermStore(path).Load(); err == nil {
		t.Fatal("Load accepted a 3-byte term file")
	}
}
