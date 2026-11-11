// VIBECODED TESTS BY AI

package wal

import (
	"bytes"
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

// readRecords parses every record in the file at path using the entry helpers
// directly, independent of Open.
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

func mustClose(t *testing.T, w *WAL) {
	t.Helper()
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// encodeRecords builds raw log bytes from entries exactly as given (including
// Index), bypassing WAL.Append. It also returns the start offset of each record.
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

// threeEntries returns entries with indexes 1..3, as Append would assign them.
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

func TestOpenEmptyFileStartsAtIndexOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	writeFile(t, path, nil)

	w, entries := openWAL(t, path)
	if len(entries) != 0 {
		t.Fatalf("got %d entries, want 0", len(entries))
	}
	if got := mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("k")}); got != 1 {
		t.Fatalf("first index = %d, want 1", got)
	}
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

func TestAppendAssignsIndexesAndWritesRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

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
	mustClose(t, w)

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
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))

	e := Entry{Index: 42, Type: EntryPut, Key: []byte("k")}
	mustAppend(t, w, e)
	if e.Index != 42 {
		t.Fatalf("caller's Entry.Index changed to %d; Entry is passed by value", e.Index)
	}
}

func TestAppendInvalidEntryKeepsWALUsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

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
	mustClose(t, w)
	if n := len(readRecords(t, path)); n != 2 {
		t.Fatalf("file has %d records, want 2 (rejected entries must not be written)", n)
	}
}

func TestAppendAfterClose(t *testing.T) {
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.log"))
	mustClose(t, w)
	if _, err := w.Append(Entry{Type: EntryPut, Key: []byte("k")}); !errors.Is(err, ErrClosed) {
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
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	w, got := openWAL(t, path)
	if len(got) != len(want) {
		t.Fatalf("recovered %d entries, want %d", len(got), len(want))
	}
	for i := range want {
		assertEntryEqual(t, got[i], want[i])
	}

	if idx := mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("d")}); idx != 4 {
		t.Fatalf("index after reopen = %d, want 4", idx)
	}
	mustClose(t, w)

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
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

			// The next append must land right after the last good record and
			// reuse the torn record's index.
			if idx := mustAppend(t, w, Entry{Type: EntryPut, Key: []byte("new")}); idx != 3 {
				t.Fatalf("index after recovery = %d, want 3", idx)
			}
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
			full[4], full[5], full[6], full[7] = byte(tt.length), byte(tt.length>>8), byte(tt.length>>16), byte(tt.length>>24)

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

func TestAppendConcurrent(t *testing.T) {
	// Each Append fsyncs, so keep the total modest; fsync on Windows is slow.
	const (
		goroutines = 20
		perG       = 50
		total      = goroutines * perG
	)

	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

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
	mustClose(t, w)

	// Recover through Open as well, so the read path sees a concurrently
	// written log.
	_, got := openWAL(t, path)
	if len(got) != total {
		t.Fatalf("recovered %d records, want %d", len(got), total)
	}
	for i, e := range got {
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
