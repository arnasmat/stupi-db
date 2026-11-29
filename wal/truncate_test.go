// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package wal

import (
	"errors"
	"path/filepath"
	"testing"
)

func sameIndexesAndKeys(got, want []Entry) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].Index != want[i].Index || string(got[i].Key) != string(want[i].Key) {
			return false
		}
	}
	return true
}

func appendAll(t *testing.T, w *WAL, entries []Entry) {
	t.Helper()
	for _, e := range entries {
		mustAppend(t, w, e)
	}
}

func TestTruncateAfterRemovesLaterEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.db")
	w, _ := openWAL(t, path)
	entries := threeEntries()
	appendAll(t, w, entries)

	if err := w.TruncateAfter(1); err != nil {
		t.Fatal(err)
	}

	if got := readRecords(t, path); !sameIndexesAndKeys(got, entries[:1]) {
		t.Fatalf("records after truncate = %+v, want only index 1", got)
	}
	mustAppend(t, w, put(2, "new"))
	if got := readRecords(t, path); len(got) != 2 || string(got[1].Key) != "new" {
		t.Fatalf("records after append = %+v, want index 1 and the new index 2", got)
	}
}

func TestTruncateAfterZeroEmptiesTheLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.db")
	w, _ := openWAL(t, path)
	appendAll(t, w, threeEntries())

	if err := w.TruncateAfter(0); err != nil {
		t.Fatal(err)
	}

	if size := fileSize(t, path); size != 0 {
		t.Fatalf("file size = %d, want 0", size)
	}
	mustAppend(t, w, put(1, "again"))
}

func TestTruncateAfterLastIndexChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.db")
	w, _ := openWAL(t, path)
	appendAll(t, w, threeEntries())
	before := fileSize(t, path)

	for _, index := range []uint64{3, 4, 100} {
		if err := w.TruncateAfter(index); err != nil {
			t.Fatalf("TruncateAfter(%d): %v", index, err)
		}
	}

	if after := fileSize(t, path); after != before {
		t.Fatalf("file size = %d, want unchanged %d", after, before)
	}
	mustAppend(t, w, put(4, "next"))
}

func TestTruncateAfterSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.db")
	w, _ := openWAL(t, path)
	entries := threeEntries()
	appendAll(t, w, entries)
	if err := w.TruncateAfter(2); err != nil {
		t.Fatal(err)
	}
	mustClose(t, w)

	w, got := openWAL(t, path)
	if !sameIndexesAndKeys(got, entries[:2]) {
		t.Fatalf("entries after reopen = %+v, want indexes 1 and 2", got)
	}
	mustAppend(t, w, put(3, "after-reopen"))
}

func TestTruncateAfterWorksOnEntriesLoadedByOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.db")
	w, _ := openWAL(t, path)
	entries := threeEntries()
	appendAll(t, w, entries)
	mustClose(t, w)

	w, _ = openWAL(t, path)
	if err := w.TruncateAfter(1); err != nil {
		t.Fatal(err)
	}

	if got := readRecords(t, path); !sameIndexesAndKeys(got, entries[:1]) {
		t.Fatalf("records = %+v, want only index 1", got)
	}
	mustAppend(t, w, put(2, "replaced"))
}

func TestTruncateAfterBeforeStartOfLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.db")
	data, _ := encodeRecords(t, put(5, "e"), put(6, "f"))
	writeFile(t, path, data)
	w, _ := openWAL(t, path)

	if err := w.TruncateAfter(3); !errors.Is(err, ErrBeforeStart) {
		t.Fatalf("TruncateAfter(3) err = %v, want ErrBeforeStart", err)
	}
	if err := w.TruncateAfter(4); err != nil {
		t.Fatalf("TruncateAfter(4): %v", err)
	}
	if size := fileSize(t, path); size != 0 {
		t.Fatalf("file size = %d, want 0", size)
	}
}

func TestTruncateAfterClose(t *testing.T) {
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.db"))
	appendAll(t, w, threeEntries())
	mustClose(t, w)

	if err := w.TruncateAfter(1); !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

func TestEntriesReturnsCurrentLogAndKeepsWritePosition(t *testing.T) {
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.db"))
	entries := threeEntries()
	appendAll(t, w, entries)
	if err := w.TruncateAfter(2); err != nil {
		t.Fatal(err)
	}

	got, err := w.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if !sameIndexesAndKeys(got, entries[:2]) {
		t.Fatalf("Entries = %+v, want indexes 1 and 2", got)
	}

	mustAppend(t, w, put(3, "after-read"))
	got, err = w.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || string(got[2].Key) != "after-read" {
		t.Fatalf("Entries after append = %+v, want the new index 3 at the end", got)
	}
}

func TestEntriesAfterClose(t *testing.T) {
	w, _ := openWAL(t, filepath.Join(t.TempDir(), "wal.db"))
	mustClose(t, w)
	if _, err := w.Entries(); !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}
