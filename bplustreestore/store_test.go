// VIBECODED TESTS BY AI

package bplustreestore

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/wal"
)

const testBlockSize = 4096

func createDB(t *testing.T, dir string) *Store {
	t.Helper()
	d, err := Create(dir, testBlockSize)
	if err != nil {
		t.Fatalf("Create(%q): %v", dir, err)
	}
	return d
}

func openDB(t *testing.T, dir string) *Store {
	t.Helper()
	d, err := Open(dir)
	if err != nil {
		t.Fatalf("Open(%q): %v", dir, err)
	}
	return d
}

func mustClose(t *testing.T, d *Store) {
	t.Helper()
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func putEntry(key, value string) wal.Entry {
	return wal.Entry{Type: wal.EntryPut, Key: []byte(key), Value: []byte(value)}
}

func deleteEntry(key string) wal.Entry {
	return wal.Entry{Type: wal.EntryDelete, Key: []byte(key)}
}

// applyNext applies entry as the next log entry. Entries built by putEntry and
// deleteEntry have Index 0, which Apply treats as already applied, so it is
// given the index right after the store's applied index, as Raft would.
// Not safe to call concurrently on one store: two callers could pick the same
// index, and the later one would be skipped.
func applyNext(t *testing.T, d *Store, entry wal.Entry) (bool, error) {
	t.Helper()
	if entry.Index == 0 {
		applied, err := d.AppliedIndex()
		if err != nil {
			return d.Apply(entry) // closed store: let Apply report ErrClosed
		}
		entry.Index = applied + 1
	}
	return d.Apply(entry)
}

func mustAppliedIndex(t *testing.T, d *Store) uint64 {
	t.Helper()
	applied, err := d.AppliedIndex()
	if err != nil {
		t.Fatalf("AppliedIndex: %v", err)
	}
	return applied
}

func mustApply(t *testing.T, d *Store, entry wal.Entry) bool {
	t.Helper()
	existed, err := applyNext(t, d, entry)
	if err != nil {
		t.Fatalf("Apply(%s %q): %v", typeName(entry.Type), entry.Key, err)
	}
	return existed
}

func typeName(entryType wal.EntryType) string {
	if entryType == wal.EntryDelete {
		return "DEL"
	}
	return "PUT"
}

func wantValue(t *testing.T, d *Store, key, want string) {
	t.Helper()
	got, found, err := d.Get([]byte(key))
	if err != nil {
		t.Fatalf("Get(%q): %v", key, err)
	}
	if !found {
		t.Fatalf("Get(%q): not found, want %q", key, want)
	}
	if string(got) != want {
		t.Fatalf("Get(%q) = %q, want %q", key, got, want)
	}
}

func wantMissing(t *testing.T, d *Store, key string) {
	t.Helper()
	got, found, err := d.Get([]byte(key))
	if err != nil {
		t.Fatalf("Get(%q): %v", key, err)
	}
	if found {
		t.Fatalf("Get(%q) = %q, want not found", key, got)
	}
}

func wantNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat %q: err = %v, want file to not exist", path, err)
	}
}

func key(i int) string   { return fmt.Sprintf("key-%05d", i) }
func value(i int) string { return fmt.Sprintf("value-%05d-%s", i, bytes.Repeat([]byte("x"), 40)) }

// --- Create / Open ---

func TestCreateMakesMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "db")
	d := createDB(t, dir)
	mustApply(t, d, putEntry("a", "1"))
	wantValue(t, d, "a", "1")
	mustClose(t, d)
}

func TestCreateFailsWhenDatabaseExists(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustApply(t, d, putEntry("a", "1"))
	mustClose(t, d)

	if d, err := Create(dir, testBlockSize); !errors.Is(err, fs.ErrExist) {
		if err == nil {
			_ = d.Close()
		}
		t.Fatalf("Create on existing DB: err = %v, want fs.ErrExist", err)
	}

	d = openDB(t, dir)
	defer mustClose(t, d)
	wantValue(t, d, "a", "1")
}

func TestOpenFailsWhenDatabaseMissing(t *testing.T) {
	tests := []struct {
		name string
		dir  func(t *testing.T) string
	}{
		{"empty directory", func(t *testing.T) string { return t.TempDir() }},
		{"directory does not exist", func(t *testing.T) string { return filepath.Join(t.TempDir(), "nope") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.dir(t)
			if d, err := Open(dir); !errors.Is(err, fs.ErrNotExist) {
				if err == nil {
					_ = d.Close()
				}
				t.Fatalf("Open: err = %v, want fs.ErrNotExist", err)
			}
			wantNoFile(t, filepath.Join(dir, treeFileName))
		})
	}
}

func TestOpenFailsWhenTreeMissing(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustApply(t, d, putEntry("a", "1"))
	mustClose(t, d)

	if err := os.Remove(filepath.Join(dir, treeFileName)); err != nil {
		t.Fatalf("remove tree: %v", err)
	}

	if d, err := Open(dir); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			_ = d.Close()
		}
		t.Fatalf("Open without tree file: err = %v, want fs.ErrNotExist", err)
	}
}

func TestDatabaseCreatesNoLogFile(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustApply(t, d, putEntry("a", "1"))
	mustClose(t, d)

	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if bytes.Contains([]byte(file.Name()), []byte("wal")) {
			t.Fatalf("store created %q, but the log belongs to Raft", file.Name())
		}
	}
}

// --- Apply ---

func TestApplyPutGetDelete(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)

	wantMissing(t, d, "a")

	if mustApply(t, d, putEntry("a", "1")) {
		t.Fatal("first PUT existed = true, want false")
	}
	wantValue(t, d, "a", "1")

	if !mustApply(t, d, putEntry("a", "2")) {
		t.Fatal("overwrite existed = false, want true")
	}
	wantValue(t, d, "a", "2")

	if !mustApply(t, d, deleteEntry("a")) {
		t.Fatal("DEL existing existed = false, want true")
	}
	wantMissing(t, d, "a")

	if mustApply(t, d, deleteEntry("a")) {
		t.Fatal("DEL missing existed = true, want false")
	}
}

// Replaying entries with the same indexes (as after a restart) must not change
// the tree a second time.
func TestApplyIsSafeToRepeat(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	entries := []wal.Entry{putEntry("a", "1"), putEntry("b", "2"), deleteEntry("a")}
	for i := range entries {
		entries[i].Index = uint64(i + 1)
	}

	for range 2 {
		for _, entry := range entries {
			mustApply(t, d, entry)
		}
	}

	wantMissing(t, d, "a")
	wantValue(t, d, "b", "2")
	if got := mustAppliedIndex(t, d); got != 3 {
		t.Fatalf("AppliedIndex = %d, want 3", got)
	}
}

func TestApplySkipsAlreadyAppliedEntry(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	first := putEntry("a", "old")
	first.Index = 1
	second := putEntry("a", "new")
	second.Index = 2
	mustApply(t, d, first)
	mustApply(t, d, second)

	existed, err := d.Apply(first)
	if err != nil || existed {
		t.Fatalf("replayed Apply = (%v, %v), want (false, nil)", existed, err)
	}
	wantValue(t, d, "a", "new")
	if got := mustAppliedIndex(t, d); got != 2 {
		t.Fatalf("AppliedIndex = %d, want 2", got)
	}
}

// --- Applied index ---

func TestAppliedIndexStartsAtZero(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	if got := mustAppliedIndex(t, d); got != 0 {
		t.Fatalf("AppliedIndex of new store = %d, want 0", got)
	}
}

func TestAppliedIndexSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustApply(t, d, putEntry("a", "1"))
	mustApply(t, d, putEntry("b", "2"))
	mustApply(t, d, deleteEntry("a"))
	mustClose(t, d)

	d = openDB(t, dir)
	defer mustClose(t, d)
	if got := mustAppliedIndex(t, d); got != 3 {
		t.Fatalf("AppliedIndex after reopen = %d, want 3", got)
	}
	mustApply(t, d, putEntry("c", "3"))
	if got := mustAppliedIndex(t, d); got != 4 {
		t.Fatalf("AppliedIndex after next apply = %d, want 4", got)
	}
}

func TestAppliedIndexAdvancesOnDeleteOfMissingKey(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	if mustApply(t, d, deleteEntry("missing")) {
		t.Fatal("delete of missing key reported existed")
	}
	if got := mustAppliedIndex(t, d); got != 1 {
		t.Fatalf("AppliedIndex = %d, want 1 (no-op delete is still applied)", got)
	}
}

func TestRejectedEntryDoesNotAdvanceAppliedIndex(t *testing.T) {
	tests := []struct {
		name  string
		entry wal.Entry
	}{
		{"key too long", wal.Entry{Index: 1, Type: wal.EntryPut, Key: bytes.Repeat([]byte("k"), 101), Value: []byte("v")}},
		{"unknown type", wal.Entry{Index: 1, Type: 99, Key: []byte("a")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := createDB(t, t.TempDir())
			defer mustClose(t, d)
			if _, err := d.Apply(tc.entry); err == nil {
				t.Fatal("Apply succeeded, want rejection")
			}
			if got := mustAppliedIndex(t, d); got != 0 {
				t.Fatalf("AppliedIndex = %d, want 0", got)
			}
		})
	}
}

func TestAppliedIndexAfterClose(t *testing.T) {
	d := createDB(t, t.TempDir())
	mustClose(t, d)
	if _, err := d.AppliedIndex(); !errors.Is(err, ErrClosed) {
		t.Fatalf("AppliedIndex after Close = %v, want ErrClosed", err)
	}
}

// --- Index gaps ---

func indexed(entry wal.Entry, index uint64) wal.Entry {
	entry.Index = index
	return entry
}

// An entry that skips ahead of the applied index must be rejected without
// touching the tree, so the missing entries can still be applied later.
func TestApplyRejectsIndexGap(t *testing.T) {
	tests := []struct {
		name    string
		before  []wal.Entry // applied first, with indexes 1..n
		gap     wal.Entry
		applied uint64
	}{
		{"first entry is not 1", nil, indexed(putEntry("a", "1"), 2), 0},
		{"put skips ahead", []wal.Entry{putEntry("x", "1")}, indexed(putEntry("a", "1"), 3), 1},
		{"delete skips ahead", []wal.Entry{putEntry("a", "1")}, indexed(deleteEntry("a"), 3), 1},
		{"delete of missing key skips ahead", []wal.Entry{putEntry("x", "1")}, indexed(deleteEntry("missing"), 3), 1},
		{"far ahead", []wal.Entry{putEntry("x", "1")}, indexed(putEntry("a", "1"), 1<<40), 1},
		// The gap is reported even when the entry is also invalid: a broken
		// sequence is the more fundamental problem.
		{"invalid put skips ahead", nil, indexed(wal.Entry{Type: wal.EntryPut, Key: bytes.Repeat([]byte("k"), 101), Value: []byte("v")}, 2), 0},
		{"unknown type skips ahead", nil, indexed(wal.Entry{Type: 99, Key: []byte("a")}, 2), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := createDB(t, t.TempDir())
			defer mustClose(t, d)
			for _, entry := range tc.before {
				mustApply(t, d, entry)
			}
			var valueBefore []byte
			if tc.gap.Type == wal.EntryDelete {
				valueBefore, _, _ = d.Get(tc.gap.Key)
			}

			_, err := d.Apply(tc.gap)
			if !errors.Is(err, ErrIndexGap) {
				t.Fatalf("Apply(index %d) = %v, want ErrIndexGap", tc.gap.Index, err)
			}
			if errors.Is(err, ErrAborted) || d.tree == nil {
				t.Fatal("index gap aborted the store")
			}
			if got := mustAppliedIndex(t, d); got != tc.applied {
				t.Fatalf("AppliedIndex = %d, want %d (unchanged)", got, tc.applied)
			}
			switch tc.gap.Type {
			case wal.EntryPut:
				wantMissing(t, d, string(tc.gap.Key))
			case wal.EntryDelete:
				if valueBefore != nil {
					wantValue(t, d, string(tc.gap.Key), string(valueBefore))
				}
			}

			// The store stays usable: the expected next index still applies.
			mustApply(t, d, indexed(putEntry("next", "1"), tc.applied+1))
			wantValue(t, d, "next", "1")
		})
	}
}

// A rejected entry can be applied once the missing ones arrive.
func TestEntryAfterGapAppliesOnceGapIsFilled(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	one := indexed(putEntry("a", "1"), 1)
	two := indexed(putEntry("b", "2"), 2)
	three := indexed(putEntry("c", "3"), 3)

	mustApply(t, d, one)
	if _, err := d.Apply(three); !errors.Is(err, ErrIndexGap) {
		t.Fatalf("Apply(3) before 2 = %v, want ErrIndexGap", err)
	}
	mustApply(t, d, two)
	mustApply(t, d, three)

	for key, want := range map[string]string{"a": "1", "b": "2", "c": "3"} {
		wantValue(t, d, key, want)
	}
	if got := mustAppliedIndex(t, d); got != 3 {
		t.Fatalf("AppliedIndex = %d, want 3", got)
	}
}

// A rejected entry leaves nothing behind on disk: after reopen the index is
// the one from before it.
func TestIndexGapIsNotPersisted(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustApply(t, d, indexed(putEntry("a", "1"), 1))
	if _, err := d.Apply(indexed(putEntry("b", "2"), 4)); !errors.Is(err, ErrIndexGap) {
		t.Fatalf("Apply(4) = %v, want ErrIndexGap", err)
	}
	mustClose(t, d)

	d = openDB(t, dir)
	defer mustClose(t, d)
	if got := mustAppliedIndex(t, d); got != 1 {
		t.Fatalf("AppliedIndex after reopen = %d, want 1", got)
	}
	wantMissing(t, d, "b")
}

// Replays are skipped before validation, so an already-applied index never
// errors, even if the replayed entry would not be valid now.
func TestReplayIsSkippedBeforeValidation(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	mustApply(t, d, indexed(putEntry("a", "1"), 1))

	invalid := indexed(wal.Entry{Type: wal.EntryPut, Key: bytes.Repeat([]byte("k"), 101), Value: []byte("v")}, 1)
	if existed, err := d.Apply(invalid); err != nil || existed {
		t.Fatalf("replayed invalid entry = (%v, %v), want (false, nil)", existed, err)
	}
	unknown := indexed(wal.Entry{Type: 99, Key: []byte("a")}, 1)
	if _, err := d.Apply(unknown); err != nil {
		t.Fatalf("replayed unknown-type entry = %v, want nil", err)
	}
	wantValue(t, d, "a", "1")
}

func TestApplyCopiesCallerBuffers(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)

	k := []byte("k")
	v := []byte("original")
	mustApply(t, d, wal.Entry{Type: wal.EntryPut, Key: k, Value: v})
	copy(v, "XXXXXXXX")
	k[0] = 'z'

	wantValue(t, d, "k", "original")
	wantMissing(t, d, "z")
}

func TestOversizedEntryRejectedWithoutAborting(t *testing.T) {
	tests := []struct {
		name  string
		key   []byte
		value []byte
	}{
		{"key too long", bytes.Repeat([]byte("k"), 101), []byte("v")},
		{"entry too large for block", []byte("k"), bytes.Repeat([]byte("v"), testBlockSize)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := createDB(t, t.TempDir())
			defer mustClose(t, d)

			if err := d.ValidatePut(tc.key, tc.value); err == nil {
				t.Fatal("ValidatePut: got nil error, want rejection")
			}
			_, err := applyNext(t, d, wal.Entry{Type: wal.EntryPut, Key: tc.key, Value: tc.value})
			if err == nil {
				t.Fatal("Apply: got nil error, want rejection")
			}
			if tc.name == "key too long" && !errors.Is(err, bplustree.ErrKeyTooLong) {
				t.Fatalf("Apply error = %v, want ErrKeyTooLong", err)
			}
			if errors.Is(err, ErrAborted) {
				t.Fatal("rejected entry aborted the DB")
			}
			mustApply(t, d, putEntry("ok", "1"))
		})
	}
}

func TestApplyUnknownTypeKeepsDatabaseUsable(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)

	if _, err := d.Apply(wal.Entry{Index: 1, Type: 99, Key: []byte("a")}); err == nil {
		t.Fatal("Apply with unknown type succeeded")
	}
	mustApply(t, d, putEntry("a", "1"))
}

func TestApplyNoopChangesNothing(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)
	mustApply(t, d, putEntry("a", "1"))

	if existed := mustApply(t, d, wal.Entry{Index: 2, Type: wal.EntryNoop}); existed {
		t.Fatal("no-op reported an existing key")
	}
	entries, err := d.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || string(entries[0].Key) != "a" {
		t.Fatalf("entries after no-op = %v, want only a", entries)
	}
}

// --- Persistence ---

func TestReopenAfterClose(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	for i := range 300 {
		mustApply(t, d, putEntry(key(i), value(i)))
	}
	for i := 0; i < 300; i += 3 {
		mustApply(t, d, deleteEntry(key(i)))
	}
	mustClose(t, d)

	d = openDB(t, dir)
	defer mustClose(t, d)
	for i := range 300 {
		if i%3 == 0 {
			wantMissing(t, d, key(i))
		} else {
			wantValue(t, d, key(i), value(i))
		}
	}
}

func TestRepeatedReopenKeepsData(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustApply(t, d, putEntry("a", "1"))
	mustApply(t, d, putEntry("b", "1"))
	mustApply(t, d, deleteEntry("a"))
	mustClose(t, d)

	for range 3 {
		d = openDB(t, dir)
		wantMissing(t, d, "a")
		wantValue(t, d, "b", "1")
		mustClose(t, d)
	}
}

// --- Abort and lifecycle ---

// The DB's tree is swapped for one with a cold pager cache whose file is then
// closed, so any read of an uncached page fails.
func openWithColdTree(t *testing.T, dir string) (*Store, *bplustree.BpTree) {
	t.Helper()
	d := openDB(t, dir)
	if err := d.tree.Abort(); err != nil {
		t.Fatalf("abort opened tree: %v", err)
	}
	cold, err := bplustree.Open(filepath.Join(dir, treeFileName))
	if err != nil {
		t.Fatalf("open cold tree: %v", err)
	}
	d.tree = cold
	return d, cold
}

func createWith300Keys(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	d := createDB(t, dir)
	for i := range 300 {
		mustApply(t, d, putEntry(key(i), value(i)))
	}
	mustClose(t, d)
	return dir
}

func TestReadFailureInApplyDoesNotAbort(t *testing.T) {
	dir := createWith300Keys(t)
	d, cold := openWithColdTree(t, dir)
	if err := cold.Abort(); err != nil {
		t.Fatalf("close cold tree file: %v", err)
	}

	_, err := applyNext(t, d, putEntry(key(299), "new"))
	if err == nil || errors.Is(err, ErrAborted) {
		t.Fatalf("Apply with unreadable tree = %v, want a read error without abort", err)
	}
	if d.tree == nil {
		t.Fatal("a failed read aborted the DB")
	}
}

func TestTreeFailureAbortsWithoutFlushingDirtyPages(t *testing.T) {
	dir := createWith300Keys(t)
	treePath := filepath.Join(dir, treeFileName)
	d, cold := openWithColdTree(t, dir)

	if err := cold.Put([]byte(key(0)), []byte("dirty-in-cache")); err != nil {
		t.Fatalf("cold Put: %v", err)
	}
	if _, _, err := d.Get([]byte(key(150))); err != nil {
		t.Fatalf("warm up leaf: %v", err)
	}
	onDisk, err := os.ReadFile(treePath)
	if err != nil {
		t.Fatalf("read tree file: %v", err)
	}
	if err := cold.Abort(); err != nil {
		t.Fatalf("close cold tree file: %v", err)
	}

	var applyErr error
	for i := 0; i < 200 && applyErr == nil; i++ {
		_, applyErr = applyNext(t, d, putEntry(fmt.Sprintf("%s-%03d", key(150), i), "v"))
	}
	if !errors.Is(applyErr, ErrAborted) {
		t.Fatalf("Apply with failing tree = %v, want ErrAborted once a leaf split needs an uncached page", applyErr)
	}

	afterAbort, err := os.ReadFile(treePath)
	if err != nil {
		t.Fatalf("read tree file: %v", err)
	}
	if !bytes.Equal(onDisk, afterAbort) {
		t.Fatal("tree file changed during abort: dirty pages were flushed")
	}

	if _, _, err := d.Get([]byte(key(1))); !errors.Is(err, ErrClosed) {
		t.Fatalf("Get after abort = %v, want ErrClosed", err)
	}
	if _, err := d.Apply(putEntry("x", "1")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Apply after abort = %v, want ErrClosed", err)
	}
	if err := d.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Close after abort = %v, want ErrClosed", err)
	}

	d = openDB(t, dir)
	defer mustClose(t, d)
	wantValue(t, d, key(0), value(0))
	wantValue(t, d, key(299), value(299))
}

func TestOperationsAfterClose(t *testing.T) {
	d := createDB(t, t.TempDir())
	mustClose(t, d)

	if err := d.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("second Close = %v, want ErrClosed", err)
	}
	if _, err := d.Apply(putEntry("a", "1")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Apply after Close = %v, want ErrClosed", err)
	}
	if _, _, err := d.Get([]byte("a")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Get after Close = %v, want ErrClosed", err)
	}
	if err := d.ValidatePut([]byte("a"), []byte("1")); !errors.Is(err, ErrClosed) {
		t.Fatalf("ValidatePut after Close = %v, want ErrClosed", err)
	}
}

// --- Concurrency (run with -race) ---

// Raft applies entries from one goroutine at a time, in index order, while
// clients read concurrently. This mirrors that: one applier, many readers.
func TestConcurrentApplyAndReads(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)

	const total, readers = 200, 8
	var wg sync.WaitGroup
	errs := make(chan error, total+readers)
	done := make(chan struct{})

	wg.Go(func() {
		defer close(done)
		for n := range total {
			entry := putEntry(key(n), value(n))
			entry.Index = uint64(n + 1)
			if _, err := d.Apply(entry); err != nil {
				errs <- err
				return
			}
		}
	})
	for range readers {
		wg.Go(func() {
			var last uint64
			for {
				select {
				case <-done:
					return
				default:
				}
				applied, err := d.AppliedIndex()
				if err != nil {
					errs <- err
					return
				}
				if applied < last {
					errs <- fmt.Errorf("AppliedIndex went backwards: %d after %d", applied, last)
					return
				}
				last = applied
				if applied > 0 {
					n := int(applied - 1)
					if got, found, err := d.Get([]byte(key(n))); err != nil || !found || !bytes.Equal(got, []byte(value(n))) {
						errs <- fmt.Errorf("Get(%q) after AppliedIndex %d = (%q, %v, %v)", key(n), applied, got, found, err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent apply/read: %v", err)
	}
	mustClose(t, d)

	d = openDB(t, dir)
	defer mustClose(t, d)
	if got := mustAppliedIndex(t, d); got != total {
		t.Fatalf("AppliedIndex after reopen = %d, want %d", got, total)
	}
	for n := range total {
		wantValue(t, d, key(n), value(n))
	}
}

func TestConcurrentApplyAndClose(t *testing.T) {
	d := createDB(t, t.TempDir())

	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := range 4 {
		wg.Go(func() {
			<-start
			for i := range 50 {
				_, err := d.Apply(putEntry(key(w*50+i), "v"))
				if err != nil && !errors.Is(err, ErrClosed) {
					t.Errorf("Apply during Close: %v", err)
					return
				}
			}
		})
	}
	close(start)
	if err := d.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	wg.Wait()
}
