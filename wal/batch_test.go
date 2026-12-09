// VIBECODED TESTS BY AI

package wal

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAppendBatchWritesAllEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	if err := w.Append(threeEntries()...); err != nil {
		t.Fatal(err)
	}
	if err := w.Append(put(4, "d")); err != nil {
		t.Fatalf("single append after a batch: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	_, entries := openWAL(t, path)
	want := append(threeEntries(), put(4, "d"))
	if len(entries) != len(want) {
		t.Fatalf("reopened WAL has %d entries, want %d", len(entries), len(want))
	}
	for i := range want {
		if entries[i].Index != want[i].Index || string(entries[i].Key) != string(want[i].Key) {
			t.Fatalf("entry %d = %+v, want %+v", i, entries[i], want[i])
		}
	}
}

func TestAppendBatchWithABadEntryWritesNothing(t *testing.T) {
	for _, tt := range []struct {
		name    string
		batch   []Entry
		wantErr error
	}{
		{"index gap", []Entry{put(1, "a"), put(3, "c")}, ErrOutOfOrder},
		{"value too large", []Entry{put(1, "a"), {Index: 2, Type: EntryPut, Key: []byte("k"), Value: make([]byte, MaxValueSize+1)}}, ErrValueTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wal.log")
			w, _ := openWAL(t, path)

			if err := w.Append(tt.batch...); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Append = %v, want %v", err, tt.wantErr)
			}
			if size := fileSize(t, path); size != 0 {
				t.Fatalf("file has %d bytes after a rejected batch, want 0", size)
			}
			if err := w.Append(put(1, "a")); err != nil {
				t.Fatalf("WAL unusable after a rejected batch: %v", err)
			}
		})
	}
}

func TestAppendEmptyBatchDoesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)

	if err := w.Append(); err != nil {
		t.Fatal(err)
	}
	if size := fileSize(t, path); size != 0 {
		t.Fatalf("file has %d bytes after an empty batch, want 0", size)
	}
}

func TestCrashInsideABatchKeepsTheWrittenPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)
	if err := w.Append(threeEntries()...); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	full := readFile(t, path)
	secondEnds := recordSize(threeEntries()[0]) + recordSize(threeEntries()[1])
	if err := os.WriteFile(path, full[:secondEnds+5], 0o644); err != nil {
		t.Fatal(err)
	}

	w, entries := openWAL(t, path)

	got := make([]uint64, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Index)
	}
	if !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("recovered indexes = %v, want [1 2] (the torn third record dropped)", got)
	}
	if err := w.Append(put(3, "again")); err != nil {
		t.Fatalf("append after recovering a torn batch: %v", err)
	}
}

func TestTruncateAfterWorksInsideABatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, _ := openWAL(t, path)
	if err := w.Append(threeEntries()...); err != nil {
		t.Fatal(err)
	}

	if err := w.TruncateAfter(1); err != nil {
		t.Fatal(err)
	}
	if err := w.Append(put(2, "replaced")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	_, entries := openWAL(t, path)
	if len(entries) != 2 || string(entries[1].Key) != "replaced" {
		t.Fatalf("entries after truncating inside a batch = %+v, want index 1 and the replaced index 2", entries)
	}
}
