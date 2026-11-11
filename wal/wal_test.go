// VIBECODED TESTS BY AI

package wal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// openWAL opens a WAL and registers Close as cleanup. Close is idempotent, so
// tests may also close it explicitly. Closing matters on Windows: t.TempDir
// cannot delete a file that is still open.
func openWAL(t *testing.T, path string) *WAL {
	t.Helper()
	w, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// readRecords parses every record in the file at path. It uses the entry
// helpers directly, so it does not depend on Open's (not yet written)
// recovery logic.
func readRecords(t *testing.T, path string) []Entry {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var entries []Entry
	for len(data) > 0 {
		body, crc, total := splitRecord(t, data)
		e, err := decodeEntry(body, crc)
		if err != nil {
			t.Fatalf("record %d: decodeEntry: %v", len(entries), err)
		}
		entries = append(entries, e)
		data = data[total:]
	}
	return entries
}

func mustAppend(t *testing.T, w *WAL, e Entry) uint64 {
	t.Helper()
	idx, err := w.Append(e)
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	return idx
}

func TestOpenCreatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	openWAL(t, path)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("new WAL size = %d, want 0", info.Size())
	}
}

func TestOpenInvalidPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "wal.log")
	w, err := Open(path)
	if err == nil {
		_ = w.Close()
		t.Fatal("Open in a nonexistent directory succeeded, want error")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want it to wrap os.ErrNotExist", err)
	}
}

func TestAppendAssignsIndexesAndWritesRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w := openWAL(t, path)

	in := []Entry{
		{Index: 99, Term: 1, Type: EntryPut, Key: []byte("a"), Value: []byte("1")}, // Index must be ignored
		{Term: 1, Type: EntryDelete, Key: []byte("b")},
		{Term: 2, Type: EntryPut, Key: []byte("c"), Value: []byte("333")},
	}
	for i, e := range in {
		got := mustAppend(t, w, e)
		if want := uint64(i + 1); got != want {
			t.Fatalf("Append #%d returned index %d, want %d", i, got, want)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got := readRecords(t, path)
	if len(got) != len(in) {
		t.Fatalf("file has %d records, want %d", len(got), len(in))
	}
	for i := range in {
		want := in[i]
		want.Index = uint64(i + 1)
		assertEntryEqual(t, got[i], want)
	}
}

func TestAppendDoesNotModifyCallerEntry(t *testing.T) {
	w := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))

	e := Entry{Index: 42, Type: EntryPut, Key: []byte("k")}
	mustAppend(t, w, e)
	if e.Index != 42 {
		t.Fatalf("caller's Entry.Index changed to %d; Entry is passed by value", e.Index)
	}
}

func TestAppendInvalidEntryKeepsWALUsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w := openWAL(t, path)

	mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("first")})

	tests := []struct {
		name    string
		e       Entry
		wantErr error
	}{
		{"key too large", Entry{Type: EntryPut, Key: make([]byte, MaxKeySize+1)}, ErrKeyTooLarge},
		{"value too large", Entry{Type: EntryPut, Key: []byte("k"), Value: make([]byte, MaxValueSize+1)}, ErrValueTooLarge},
		{"invalid type", Entry{Type: 0, Key: []byte("k")}, ErrInvalidType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := w.Append(tt.e); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}

	// Rejected entries must not consume an index or poison the WAL.
	if got := mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("second")}); got != 2 {
		t.Fatalf("index after rejected appends = %d, want 2 (no gaps)", got)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if n := len(readRecords(t, path)); n != 2 {
		t.Fatalf("file has %d records, want 2 (rejected entries must not be written)", n)
	}
}

func TestAppendAfterClose(t *testing.T) {
	w := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := w.Append(Entry{Type: EntryPut, Key: []byte("k")}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Append after Close: err = %v, want ErrClosed", err)
	}
}

func TestCloseTwice(t *testing.T) {
	w := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))
	if err := w.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("second Close: %v, want nil", err)
	}
}

func TestOpenExistingAppendsAtEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")

	w := openWAL(t, path)
	mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("a"), Value: []byte("1")})
	mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("b"), Value: []byte("2")})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	w = openWAL(t, path)
	mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("c"), Value: []byte("3")})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	if !bytes.HasPrefix(after, before) {
		t.Fatal("reopening and appending overwrote existing records")
	}
	got := readRecords(t, path)
	if len(got) != 3 {
		t.Fatalf("file has %d records, want 3", len(got))
	}
	for i, wantKey := range []string{"a", "b", "c"} {
		if string(got[i].Key) != wantKey {
			t.Errorf("record %d key = %q, want %q", i, got[i].Key, wantKey)
		}
	}
	// Index continuity across reopen (expecting 3 here) is not checked yet:
	// Open does not recover lastIndex until the read loop exists.
}

func TestAppendConcurrent(t *testing.T) {
	// Each Append fsyncs, so keep the total modest; fsync on Windows is slow.
	const (
		goroutines = 20
		perG       = 50
		total      = goroutines * perG
	)

	path := filepath.Join(t.TempDir(), "wal.log")
	w := openWAL(t, path)

	var (
		mu       sync.Mutex
		returned = make(map[uint64]string, total) // index -> key
		wg       sync.WaitGroup
	)
	for g := range goroutines {
		wg.Go(func() {
			for i := range perG {
				key := fmt.Sprintf("g%02d-%03d", g, i)
				idx, err := w.Append(Entry{Type: EntryPut, Key: []byte(key), Value: []byte(key)})
				if err != nil {
					t.Errorf("goroutine %d: Append: %v", g, err) // t.Fatal must not be called off the test goroutine
					return
				}
				mu.Lock()
				if prev, dup := returned[idx]; dup {
					t.Errorf("index %d returned twice (keys %q and %q)", idx, prev, key)
				}
				returned[idx] = key
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got := readRecords(t, path)
	if len(got) != total {
		t.Fatalf("file has %d records, want %d", len(got), total)
	}
	for i, e := range got {
		// File order must match index order, and each record must be the one
		// whose Append call was handed that index.
		if want := uint64(i + 1); e.Index != want {
			t.Fatalf("record %d has index %d, want %d (file order != index order)", i, e.Index, want)
		}
		if string(e.Key) != returned[e.Index] {
			t.Fatalf("record with index %d has key %q, but Append returned that index for %q", e.Index, e.Key, returned[e.Index])
		}
		if !bytes.Equal(e.Key, e.Value) {
			t.Fatalf("record %d: key %q and value %q differ (records mixed together)", i, e.Key, e.Value)
		}
	}
}
