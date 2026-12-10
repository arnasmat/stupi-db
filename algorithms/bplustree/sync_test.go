package bplustree

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncPersistsPagesAndMetadataWithoutClosing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.db")
	tree, err := Create(path, 128)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Abort()
	if err := tree.Put([]byte("key"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	tree.SetAppliedIndex(42)
	if err := tree.Sync(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Abort()
	got, found, err := reopened.Get([]byte("key"))
	if err != nil || !found || string(got) != "value" || reopened.AppliedIndex() != 42 {
		t.Fatalf("synced state = (%q, %v, %v), index %d", got, found, err, reopened.AppliedIndex())
	}
	if err := tree.Put([]byte("after"), []byte("sync")); err != nil {
		t.Fatalf("Put after Sync: %v", err)
	}
}

func TestSyncDoesNotWriteBootWhenPageSyncFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.db")
	tree, err := Create(path, 128)
	if err != nil {
		t.Fatal(err)
	}
	tree.SetAppliedIndex(42)
	if err := tree.Abort(); err != nil {
		t.Fatal(err)
	}
	if err := tree.Sync(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Sync error = %v, want closed-file error", err)
	}
	header, _, err := readBoot(path)
	if err != nil {
		t.Fatal(err)
	}
	if header.appliedIndex != 0 {
		t.Fatalf("failed sync persisted index %d, want 0", header.appliedIndex)
	}
}
