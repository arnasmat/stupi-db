// VIBECODED TESTS BY AI

package wal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// openWAL opens a WAL and registers Close as cleanup. Close is idempotent, so
// tests may also close it explicitly. Closing matters on Windows: t.TempDir
// cannot delete a file that is still open.
func openWAL(t *testing.T, path string) (*WAL, []Entry) {
	t.Helper()
	w, entries, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w, entries
}

// readFile returns the contents of a test-created file.
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: path is always a t.TempDir() file created by the test
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return data
}

// readRecords parses every record in the file at path using the entry helpers
// directly, independent of Open.
func readRecords(t *testing.T, path string) []Entry {
	t.Helper()
	data := readFile(t, path)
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

func mustAppend(t *testing.T, w *WAL, e Entry) {
	t.Helper()
	if err := w.Append(e); err != nil {
		t.Fatalf("Append(index %d): %v", e.Index, err)
	}
}

func mustClose(t *testing.T, w *WAL) {
	t.Helper()
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// encodeRecords builds raw log bytes from entries exactly as given, bypassing
// WAL.Append. It also returns the start offset of each record.
func encodeRecords(t *testing.T, entries ...Entry) (data []byte, starts []int) {
	t.Helper()
	for _, e := range entries {
		starts = append(starts, len(data))
		var err error
		data, err = appendEntry(data, e)
		if err != nil {
			t.Fatalf("appendEntry: %v", err)
		}
	}
	return data, starts
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	return info.Size()
}

// put returns a Put entry with the given index and key.
func put(index uint64, key string) Entry {
	return Entry{Index: index, Term: 1, Type: EntryPut, Key: []byte(key), Value: []byte("v-" + key)}
}

// threeEntries returns entries with consecutive indexes 1..3.
func threeEntries() []Entry {
	return []Entry{
		{Index: 1, Term: 1, Type: EntryPut, Key: []byte("a"), Value: []byte("1")},
		{Index: 2, Term: 1, Type: EntryDelete, Key: []byte("bb")},
		{Index: 3, Term: 2, Type: EntryPut, Key: []byte("ccc"), Value: []byte("333")},
	}
}

// ---------------------------------------------------------------------------
// Open / Append / Close basics
// ---------------------------------------------------------------------------

func TestOpenCreatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	_, entries := openWAL(t, path)

	if len(entries) != 0 {
		t.Fatalf("new WAL returned %d entries, want 0", len(entries))
	}
	if size := fileSize(t, path); size != 0 {
		t.Fatalf("new WAL size = %d, want 0", size)
	}
}

func TestOpenEmptyFileExpectsIndexOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	writeFile(t, path, nil)

	w, entries := openWAL(t, path)
	if len(entries) != 0 {
		t.Fatalf("got %d entries, want 0", len(entries))
	}
	if err := w.Append(put(2, "k")); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("Append(index 2) on empty log: err = %v, want ErrOutOfOrder", err)
	}
	mustAppend(t, w, put(1, "k"))
}

func TestOpenInvalidPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "wal.log")
	w, _, err := Open(path)
	if err == nil {
		_ = w.Close()
		t.Fatal("Open in a nonexistent directory succeeded, want error")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want it to wrap os.ErrNotExist", err)
	}
}

func TestAppendWritesRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	want := threeEntries()
	for _, e := range want {
		mustAppend(t, w, e)
	}
	mustClose(t, w)

	got := readRecords(t, path)
	if len(got) != len(want) {
		t.Fatalf("file has %d records, want %d", len(got), len(want))
	}
	for i := range want {
		assertEntryEqual(t, got[i], want[i])
	}
}

func TestAppendRejectsOutOfOrderIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	mustAppend(t, w, put(1, "a"))
	mustAppend(t, w, put(2, "b"))

	tests := []struct {
		name  string
		index uint64
	}{
		{"zero", 0},
		{"duplicate of last", 2},
		{"older index", 1},
		{"gap", 4},
		{"far ahead", 99},
		{"max uint64", math.MaxUint64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := w.Append(put(tt.index, "bad"))
			if !errors.Is(err, ErrOutOfOrder) {
				t.Fatalf("Append(index %d): err = %v, want ErrOutOfOrder", tt.index, err)
			}
		})
	}

	// Rejections must not poison the WAL or move lastIndex.
	mustAppend(t, w, put(3, "c"))
	mustClose(t, w)

	recs := readRecords(t, path)
	if len(recs) != 3 {
		t.Fatalf("file has %d records, want 3 (rejected entries must not be written)", len(recs))
	}
	for i, r := range recs {
		if want := uint64(i + 1); r.Index != want {
			t.Errorf("record %d has index %d, want %d", i, r.Index, want)
		}
	}
}

func TestAppendInvalidEntryKeepsWALUsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	mustAppend(t, w, put(1, "first"))

	tests := []struct {
		name    string
		e       Entry
		wantErr error
	}{
		{"key too large", Entry{Index: 2, Type: EntryPut, Key: make([]byte, MaxKeySize+1)}, ErrKeyTooLarge},
		{"value too large", Entry{Index: 2, Type: EntryPut, Key: []byte("k"), Value: make([]byte, MaxValueSize+1)}, ErrValueTooLarge},
		{"invalid type", Entry{Index: 2, Type: 0, Key: []byte("k")}, ErrInvalidType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := w.Append(tt.e); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}

	// Index 2 must still be the next valid index: rejected entries do not
	// advance lastIndex.
	mustAppend(t, w, put(2, "second"))
	mustClose(t, w)
	if n := len(readRecords(t, path)); n != 2 {
		t.Fatalf("file has %d records, want 2 (rejected entries must not be written)", n)
	}
}

func TestAppendAfterClose(t *testing.T) {
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))
	mustClose(t, w)
	if err := w.Append(put(1, "k")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Append after Close: err = %v, want ErrClosed", err)
	}
}

func TestCloseTwice(t *testing.T) {
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))
	mustClose(t, w)
	if err := w.Close(); err != nil {
		t.Fatalf("second Close: %v, want nil", err)
	}
}

// ---------------------------------------------------------------------------
// Recovery
// ---------------------------------------------------------------------------

func TestReopenRecoversEntriesAndContinuesIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")

	w, _ := openWAL(t, path)
	want := threeEntries()
	for _, e := range want {
		mustAppend(t, w, e)
	}
	mustClose(t, w)
	before := readFile(t, path)

	w, got := openWAL(t, path)
	if len(got) != len(want) {
		t.Fatalf("recovered %d entries, want %d", len(got), len(want))
	}
	for i := range want {
		assertEntryEqual(t, got[i], want[i])
	}

	// lastIndex must be recovered: 1 is now stale, 4 is next.
	if err := w.Append(put(1, "stale")); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("Append(index 1) after reopen: err = %v, want ErrOutOfOrder", err)
	}
	mustAppend(t, w, put(4, "d"))
	mustClose(t, w)

	after := readFile(t, path)
	if !bytes.HasPrefix(after, before) {
		t.Fatal("reopening and appending overwrote existing records")
	}
	if n := len(readRecords(t, path)); n != 4 {
		t.Fatalf("file has %d records, want 4", n)
	}
}

// TestOpenTruncatesTornTailAtEveryOffset simulates a crash at every possible
// point while the last record was being written.
func TestOpenTruncatesTornTailAtEveryOffset(t *testing.T) {
	full, starts := encodeRecords(t, threeEntries()...)
	lastStart := starts[len(starts)-1]

	for cut := lastStart + 1; cut < len(full); cut++ {
		t.Run(fmt.Sprintf("cut=%d", cut), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wal.log")
			writeFile(t, path, full[:cut])

			w, got := openWAL(t, path)
			if len(got) != 2 {
				t.Fatalf("recovered %d entries, want 2", len(got))
			}
			if size := fileSize(t, path); size != int64(lastStart) {
				t.Fatalf("file size after recovery = %d, want %d (torn tail truncated)", size, lastStart)
			}

			// The torn record never existed, so index 3 is free again and the
			// new record must land right after the last good one.
			mustAppend(t, w, put(3, "new"))
			mustClose(t, w)

			recs := readRecords(t, path)
			if len(recs) != 3 || string(recs[2].Key) != "new" {
				t.Fatalf("after append: %d records, last key %q; want 3 records ending in \"new\"", len(recs), recs[len(recs)-1].Key)
			}
		})
	}
}

func TestOpenTruncatesLastRecordWithBadChecksum(t *testing.T) {
	full, starts := encodeRecords(t, threeEntries()...)
	full[len(full)-1] ^= 0xFF // damage the last byte of the last record

	path := filepath.Join(t.TempDir(), "wal.log")
	writeFile(t, path, full)

	_, got := openWAL(t, path)
	if len(got) != 2 {
		t.Fatalf("recovered %d entries, want 2", len(got))
	}
	if size := fileSize(t, path); size != int64(starts[2]) {
		t.Fatalf("file size = %d, want %d", size, starts[2])
	}
}

func TestOpenRejectsCorruptMiddleRecord(t *testing.T) {
	full, starts := encodeRecords(t, threeEntries()...)
	full[starts[2]-1] ^= 0xFF // last byte of the middle record

	path := filepath.Join(t.TempDir(), "wal.log")
	writeFile(t, path, full)

	w, _, err := Open(path)
	if err == nil {
		_ = w.Close()
		t.Fatal("Open succeeded on a log with a corrupt middle record, want error")
	}
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("err = %v, want it to wrap ErrChecksum", err)
	}
	if size := fileSize(t, path); size != int64(len(full)) {
		t.Fatalf("file size changed to %d (was %d); a corrupt log must not be truncated", size, len(full))
	}
}

func TestOpenRejectsBadLength(t *testing.T) {
	tests := []struct {
		name   string
		length uint32
	}{
		{"zero", 0},
		{"below minimum", minBodySize - 1},
		{"above maximum", maxBodySize + 1},
		{"max uint32", math.MaxUint32}, // must not attempt a 4 GiB allocation
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			full, _ := encodeRecords(t, threeEntries()...)
			// Corrupt the length field of the first record.
			binary.LittleEndian.PutUint32(full[4:8], tt.length)

			path := filepath.Join(t.TempDir(), "wal.log")
			writeFile(t, path, full)

			w, _, err := Open(path)
			if err == nil {
				_ = w.Close()
				t.Fatal("Open succeeded, want error")
			}
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("err = %v, want it to wrap ErrCorrupt", err)
			}
		})
	}
}

func TestOpenRejectsIndexGap(t *testing.T) {
	entries := threeEntries()
	entries[2].Index = 5 // 1, 2, 5

	full, _ := encodeRecords(t, entries...)
	path := filepath.Join(t.TempDir(), "wal.log")
	writeFile(t, path, full)

	w, _, err := Open(path)
	if err == nil {
		_ = w.Close()
		t.Fatal("Open succeeded on non-consecutive indexes, want error")
	}
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("err = %v, want it to wrap ErrCorrupt", err)
	}
}

func TestReadAll(t *testing.T) {
	full, starts := encodeRecords(t, threeEntries()...)

	tests := []struct {
		name        string
		data        []byte
		wantEntries int
		wantOffset  int64
	}{
		{"empty", nil, 0, 0},
		{"partial header only", full[:3], 0, 0},
		{"full header, no body", full[:headerSize], 0, 0},
		{"one record", full[:starts[1]], 1, int64(starts[1])},
		{"one record plus partial header", full[:starts[1]+5], 1, int64(starts[1])},
		{"all records", full, 3, int64(len(full))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries, offset, err := readAll(bytes.NewReader(tt.data), int64(len(tt.data)))
			if err != nil {
				t.Fatalf("readAll: %v", err)
			}
			if len(entries) != tt.wantEntries {
				t.Errorf("entries = %d, want %d", len(entries), tt.wantEntries)
			}
			if offset != tt.wantOffset {
				t.Errorf("offset = %d, want %d", offset, tt.wantOffset)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Concurrency
// ---------------------------------------------------------------------------

// TestAppendConcurrentSameIndex races many goroutines appending the same
// index. The index check runs under the WAL's lock, so exactly one may win.
func TestAppendConcurrentSameIndex(t *testing.T) {
	const goroutines = 20

	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
	)
	start := make(chan struct{})
	for g := range goroutines {
		wg.Go(func() {
			<-start // release all goroutines at once to maximise contention
			err := w.Append(put(1, fmt.Sprintf("g%02d", g)))
			switch {
			case err == nil:
				mu.Lock()
				succeeded++
				mu.Unlock()
			case !errors.Is(err, ErrOutOfOrder):
				t.Errorf("goroutine %d: err = %v, want nil or ErrOutOfOrder", g, err)
			}
		})
	}
	close(start)
	wg.Wait()

	if succeeded != 1 {
		t.Fatalf("%d appends of index 1 succeeded, want exactly 1", succeeded)
	}
	mustClose(t, w)
	if n := len(readRecords(t, path)); n != 1 {
		t.Fatalf("file has %d records, want 1", n)
	}
}

// TestAppendConcurrentCoordinated models the intended usage: callers pick the
// next index and call Append under their own lock (as the Raft layer will).
func TestAppendConcurrentCoordinated(t *testing.T) {
	// Each Append fsyncs, so keep the total modest; fsync on Windows is slow.
	const (
		goroutines = 20
		perG       = 50
		total      = goroutines * perG
	)

	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	var (
		raftMu   sync.Mutex                       // stands in for the Raft layer's lock
		next     = uint64(1)                      // guarded by raftMu
		appended = make(map[uint64]string, total) // index -> key, guarded by raftMu
		wg       sync.WaitGroup
	)
	for g := range goroutines {
		wg.Go(func() {
			for i := range perG {
				key := fmt.Sprintf("g%02d-%03d", g, i)

				raftMu.Lock()
				e := put(next, key)
				err := w.Append(e)
				if err == nil {
					appended[next] = key
					next++
				}
				raftMu.Unlock()

				if err != nil {
					t.Errorf("goroutine %d: Append(index %d): %v", g, e.Index, err) // t.Fatal must not be called off the test goroutine
					return
				}
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	mustClose(t, w)

	// Recover through Open so the read path sees a concurrently written log.
	_, got := openWAL(t, path)
	if len(got) != total {
		t.Fatalf("recovered %d records, want %d", len(got), total)
	}
	for i, e := range got {
		if want := uint64(i + 1); e.Index != want {
			t.Fatalf("record %d has index %d, want %d", i, e.Index, want)
		}
		if string(e.Key) != appended[e.Index] {
			t.Fatalf("record with index %d has key %q, want %q", e.Index, e.Key, appended[e.Index])
		}
		if !bytes.Equal(e.Value, []byte("v-"+string(e.Key))) {
			t.Fatalf("record %d: value %q does not match key %q (records mixed together)", i, e.Value, e.Key)
		}
	}
}
