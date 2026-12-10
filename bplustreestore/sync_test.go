package bplustreestore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/wal"
)

func createPeriodicStore(t *testing.T, interval time.Duration) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), treeFileName)
	tree, err := bplustree.Create(path, testBlockSize)
	if err != nil {
		t.Fatal(err)
	}
	store := newStore(tree, interval)
	t.Cleanup(func() {
		if err := store.Close(); err != nil && !errors.Is(err, ErrClosed) {
			t.Errorf("Close: %v", err)
		}
	})
	return store, path
}

func waitForSync(t *testing.T, store *Store, index uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		store.mu.RLock()
		syncedIndex, syncErr := store.syncedIndex, store.syncErr
		store.mu.RUnlock()
		if syncErr != nil {
			t.Fatalf("periodic sync: %v", syncErr)
		}
		if syncedIndex == index {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("periodic sync did not persist index %d", index)
}

func TestPeriodicSyncPersistsWithoutClosing(t *testing.T) {
	store, path := createPeriodicStore(t, time.Millisecond)
	for i := range 300 {
		mustApply(t, store, putEntry(key(i), value(i)))
	}
	for i := range 100 {
		mustApply(t, store, deleteEntry(key(i)))
	}
	mustApply(t, store, wal.Entry{Type: wal.EntryNoop})
	waitForSync(t, store, 401)

	reopened, err := bplustree.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Abort()
	if got := reopened.AppliedIndex(); got != 401 {
		t.Fatalf("persisted applied index = %d, want 401", got)
	}
	for i := range 300 {
		got, found, err := reopened.Get([]byte(key(i)))
		if err != nil {
			t.Fatal(err)
		}
		if i < 100 {
			if found {
				t.Fatalf("deleted key %q persisted", key(i))
			}
		} else if !found || string(got) != value(i) {
			t.Fatalf("Get(%q) = (%q, %v), want %q", key(i), got, found, value(i))
		}
	}

	// A second batch verifies the worker keeps running after its first sync.
	mustApply(t, store, putEntry("later", "still-open"))
	waitForSync(t, store, 402)
	wantValue(t, store, "later", "still-open")
}

func TestPeriodicSyncStartsOnOpen(t *testing.T) {
	store, path := createPeriodicStore(t, time.Hour)
	mustApply(t, store, putEntry("before", "close"))
	mustClose(t, store)

	store, err := Open(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer mustClose(t, store)
	if store.syncedIndex != 1 || store.stopSync == nil || store.syncDone == nil {
		t.Fatal("Open did not initialize periodic sync")
	}
	if defaultSyncInterval != 30*time.Second {
		t.Fatalf("default sync interval = %v, want 30s", defaultSyncInterval)
	}
}

func TestCloseStopsPeriodicSyncAndFlushesPendingChanges(t *testing.T) {
	store, path := createPeriodicStore(t, time.Hour)
	mustApply(t, store, putEntry("pending", "value"))
	mustClose(t, store)
	select {
	case <-store.syncDone:
	default:
		t.Fatal("Close returned before sync worker stopped")
	}

	reopened, err := bplustree.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Abort()
	got, found, err := reopened.Get([]byte("pending"))
	if err != nil || !found || string(got) != "value" || reopened.AppliedIndex() != 1 {
		t.Fatalf("pending write not persisted: value=%q, found=%v, error=%v", got, found, err)
	}
}

func TestPeriodicSyncFailureAbortsAndReportsError(t *testing.T) {
	store, path := createPeriodicStore(t, time.Millisecond)
	if err := os.Mkdir(path+".stupiboot.tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	mustApply(t, store, putEntry("key", "value"))
	select {
	case <-store.syncDone:
	case <-time.After(5 * time.Second):
		t.Fatal("sync worker did not stop after failure")
	}

	operations := []struct {
		name string
		run  func() error
	}{
		{"Apply", func() error { _, err := store.Apply(wal.Entry{Index: 2, Type: wal.EntryNoop}); return err }},
		{"Get", func() error { _, _, err := store.Get([]byte("key")); return err }},
		{"Close", store.Close},
	}
	for _, operation := range operations {
		err := operation.run()
		var pathErr *os.PathError
		if !errors.Is(err, ErrClosed) || !errors.Is(err, ErrAborted) || !errors.As(err, &pathErr) {
			t.Errorf("%s error = %v, want closed, aborted, and underlying I/O error", operation.name, err)
		}
	}
}

func TestIdlePeriodicSyncSkipsDiskWrites(t *testing.T) {
	store, path := createPeriodicStore(t, time.Millisecond)
	mustApply(t, store, putEntry("key", "value"))
	waitForSync(t, store, 1)
	if err := os.Mkdir(path+".stupiboot.tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	wantValue(t, store, "key", "value")
	if err := os.Remove(path + ".stupiboot.tmp"); err != nil {
		t.Fatal(err)
	}
}

func TestPeriodicSyncConcurrentWithApplyAndReads(t *testing.T) {
	store, _ := createPeriodicStore(t, time.Millisecond)
	readDone := make(chan error, 1)
	go func() {
		for range 500 {
			if _, _, err := store.Get([]byte("key")); err != nil {
				readDone <- err
				return
			}
		}
		readDone <- nil
	}()
	for i := range 500 {
		mustApply(t, store, putEntry("key", fmt.Sprint(i)))
	}
	if err := <-readDone; err != nil {
		t.Fatal(err)
	}
	waitForSync(t, store, 500)
	wantValue(t, store, "key", "499")
}
