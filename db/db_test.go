// VIBECODED TESTS BY AI

package db

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
)

const testBlockSize = 4096

func createDB(t *testing.T, dir string) *DB {
	t.Helper()
	d, err := Create(dir, testBlockSize)
	if err != nil {
		t.Fatalf("Create(%q): %v", dir, err)
	}
	return d
}

func openDB(t *testing.T, dir string) *DB {
	t.Helper()
	d, err := Open(dir)
	if err != nil {
		t.Fatalf("Open(%q): %v", dir, err)
	}
	return d
}

func mustClose(t *testing.T, d *DB) {
	t.Helper()
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func mustPut(t *testing.T, d *DB, key, value string) {
	t.Helper()
	if err := d.Put([]byte(key), []byte(value)); err != nil {
		t.Fatalf("Put(%q): %v", key, err)
	}
}

func mustDelete(t *testing.T, d *DB, key string) bool {
	t.Helper()
	existed, err := d.Delete([]byte(key))
	if err != nil {
		t.Fatalf("Delete(%q): %v", key, err)
	}
	return existed
}

func wantValue(t *testing.T, d *DB, key, want string) {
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

func wantMissing(t *testing.T, d *DB, key string) {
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

// crash simulates a process crash: file handles are released (so the test can
// reopen the directory, and t.TempDir cleanup works on Windows), but the tree's
// cached pages and boot file are never written. Only what the WAL fsynced survives.
func crash(t *testing.T, d *DB) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.tree.Abort(); err != nil {
		t.Fatalf("crash: abort tree: %v", err)
	}
	if err := d.wal.Close(); err != nil {
		t.Fatalf("crash: close wal: %v", err)
	}
	d.tree, d.wal = nil, nil
}

func walSize(t *testing.T, dir string) int64 {
	t.Helper()
	info, err := os.Stat(filepath.Join(dir, walFileName))
	if err != nil {
		t.Fatalf("stat wal: %v", err)
	}
	return info.Size()
}

func key(i int) string   { return fmt.Sprintf("key-%05d", i) }
func value(i int) string { return fmt.Sprintf("value-%05d-%s", i, bytes.Repeat([]byte("x"), 40)) }

// --- Create / Open file handling ---

func TestCreateMakesMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "db")
	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	wantValue(t, d, "a", "1")
	mustClose(t, d)
}

func TestCreateFailsWhenDatabaseExists(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	mustClose(t, d)

	if d, err := Create(dir, testBlockSize); !errors.Is(err, fs.ErrExist) {
		if err == nil {
			_ = d.Close()
		}
		t.Fatalf("Create on existing DB: err = %v, want fs.ErrExist", err)
	}

	// The refused Create must not have damaged the existing database.
	d = openDB(t, dir)
	defer mustClose(t, d)
	wantValue(t, d, "a", "1")
}

func TestCreateFailsWithLeftoverWAL(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, walFileName), nil, 0o644); err != nil {
		t.Fatalf("write wal: %v", err)
	}

	if d, err := Create(dir, testBlockSize); !errors.Is(err, fs.ErrExist) {
		if err == nil {
			_ = d.Close()
		}
		t.Fatalf("Create with leftover WAL: err = %v, want fs.ErrExist", err)
	}
	wantNoFile(t, filepath.Join(dir, treeFileName))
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
			wantNoFile(t, filepath.Join(dir, walFileName))
			wantNoFile(t, filepath.Join(dir, treeFileName))
		})
	}
}

func TestOpenFailsWhenWALMissing(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	mustClose(t, d)

	walPath := filepath.Join(dir, walFileName)
	if err := os.Remove(walPath); err != nil {
		t.Fatalf("remove wal: %v", err)
	}

	if d, err := Open(dir); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			_ = d.Close()
		}
		t.Fatalf("Open without WAL: err = %v, want fs.ErrNotExist", err)
	}
	// Open must not silently recreate an empty WAL.
	wantNoFile(t, walPath)
}

func TestOpenFailsWhenTreeMissing(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	mustClose(t, d)

	if err := os.Remove(filepath.Join(dir, treeFileName)); err != nil {
		t.Fatalf("remove tree: %v", err)
	}

	if d, err := Open(dir); err == nil {
		_ = d.Close()
		t.Fatal("Open without tree file: got nil error")
	}
}

func TestOpenFailsOnCorruptWAL(t *testing.T) {
	dir := t.TempDir()
	mustClose(t, createDB(t, dir))

	// A full header whose length field is below the minimum body size.
	var rec [16]byte
	binary.LittleEndian.PutUint32(rec[4:8], 5)
	if err := os.WriteFile(filepath.Join(dir, walFileName), rec[:], 0o644); err != nil {
		t.Fatalf("write wal: %v", err)
	}

	if d, err := Open(dir); err == nil {
		_ = d.Close()
		t.Fatal("Open: got nil error for corrupt WAL")
	}
	// t.TempDir cleanup fails on Windows if Open leaked the tree file handle.
}

func TestOpenFailsWhenWALCannotBeOpened(t *testing.T) {
	dir := t.TempDir()
	mustClose(t, createDB(t, dir))

	// A directory where the WAL file should be: the existence check passes,
	// but wal.Open fails and w stays nil.
	walPath := filepath.Join(dir, walFileName)
	if err := os.Remove(walPath); err != nil {
		t.Fatalf("remove wal: %v", err)
	}
	if err := os.Mkdir(walPath, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if d, err := Open(dir); err == nil { // must return an error, not panic
		_ = d.Close()
		t.Fatal("Open: got nil error when WAL path is a directory")
	}
}

// --- Basic operations ---

func TestPutGetDelete(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)

	wantMissing(t, d, "a")

	mustPut(t, d, "a", "1")
	wantValue(t, d, "a", "1")

	mustPut(t, d, "a", "2")
	wantValue(t, d, "a", "2")

	if !mustDelete(t, d, "a") {
		t.Fatal("Delete(a) existed = false, want true")
	}
	wantMissing(t, d, "a")
}

func TestPutCopiesCallerBuffers(t *testing.T) {
	d := createDB(t, t.TempDir())
	defer mustClose(t, d)

	k := []byte("k")
	v := []byte("original")
	if err := d.Put(k, v); err != nil {
		t.Fatalf("Put: %v", err)
	}
	copy(v, "XXXXXXXX")
	k[0] = 'z'

	wantValue(t, d, "k", "original")
	wantMissing(t, d, "z")
}

func TestDeleteMissingKeyIsNotLogged(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	defer mustClose(t, d)

	mustPut(t, d, "a", "1")
	before := walSize(t, dir)
	nextBefore := d.nextIndex

	if mustDelete(t, d, "missing") {
		t.Fatal("Delete(missing) existed = true, want false")
	}
	if got := walSize(t, dir); got != before {
		t.Fatalf("wal size changed from %d to %d after deleting a missing key", before, got)
	}
	if d.nextIndex != nextBefore {
		t.Fatalf("nextIndex changed from %d to %d after deleting a missing key", nextBefore, d.nextIndex)
	}
}

func TestOversizedEntryRejectedBeforeLogging(t *testing.T) {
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
			dir := t.TempDir()
			d := createDB(t, dir)

			err := d.Put(tc.key, tc.value)
			if err == nil {
				t.Fatal("Put: got nil error, want rejection")
			}
			if tc.name == "key too long" && !errors.Is(err, bplustree.ErrKeyTooLong) {
				t.Fatalf("Put error = %v, want ErrKeyTooLong", err)
			}
			if got := walSize(t, dir); got != 0 {
				t.Fatalf("wal size = %d after rejected Put, want 0", got)
			}
			if d.tree == nil {
				t.Fatal("rejected Put aborted the DB")
			}

			// The DB must still accept valid writes and reopen cleanly.
			mustPut(t, d, "ok", "1")
			mustClose(t, d)
			d = openDB(t, dir)
			wantValue(t, d, "ok", "1")
			mustClose(t, d)
		})
	}
}

// --- Recovery ---

func TestReopenAfterClose(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	for i := range 300 {
		mustPut(t, d, key(i), value(i))
	}
	for i := 0; i < 300; i += 3 {
		mustDelete(t, d, key(i))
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

func TestCrashRecoveryFromWALOnly(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	for i := range 300 {
		mustPut(t, d, key(i), value(i))
	}
	for i := 0; i < 300; i += 3 {
		mustDelete(t, d, key(i))
	}
	mustPut(t, d, key(1), "overwritten")
	crash(t, d)

	d = openDB(t, dir)
	defer mustClose(t, d)
	for i := range 300 {
		switch {
		case i == 1:
			wantValue(t, d, key(i), "overwritten")
		case i%3 == 0:
			wantMissing(t, d, key(i))
		default:
			wantValue(t, d, key(i), value(i))
		}
	}
}

func TestCrashAfterCleanCloseReplaysOnFlushedTree(t *testing.T) {
	dir := t.TempDir()

	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	mustPut(t, d, "b", "1")
	mustPut(t, d, "gone-before-close", "1")
	mustDelete(t, d, "gone-before-close")
	mustClose(t, d) // tree file now holds a=1, b=1

	d = openDB(t, dir)
	mustDelete(t, d, "a")
	mustPut(t, d, "b", "2")
	mustPut(t, d, "c", "1")
	crash(t, d) // tree file still holds a=1, b=1; WAL holds everything

	d = openDB(t, dir)
	defer mustClose(t, d)
	wantMissing(t, d, "a")
	wantValue(t, d, "b", "2")
	wantValue(t, d, "c", "1")
	wantMissing(t, d, "gone-before-close")
}

func TestRepeatedReopenIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	mustPut(t, d, "b", "1")
	mustDelete(t, d, "a")
	mustClose(t, d)

	// Each Open replays the whole WAL onto an already-flushed tree.
	for range 3 {
		d = openDB(t, dir)
		wantMissing(t, d, "a")
		wantValue(t, d, "b", "1")
		mustClose(t, d)
	}
}

func TestIndexContinuesAfterReopen(t *testing.T) {
	dir := t.TempDir()

	d := createDB(t, dir)
	if d.nextIndex != 1 {
		t.Fatalf("fresh DB nextIndex = %d, want 1", d.nextIndex)
	}
	mustPut(t, d, "a", "1")
	mustPut(t, d, "b", "1")
	crash(t, d)

	d = openDB(t, dir)
	if d.nextIndex != 3 {
		t.Fatalf("nextIndex after reopen = %d, want 3", d.nextIndex)
	}
	// If the index did not continue, the WAL would reject this with ErrOutOfOrder.
	mustPut(t, d, "c", "1")
	crash(t, d)

	d = openDB(t, dir)
	defer mustClose(t, d)
	wantValue(t, d, "a", "1")
	wantValue(t, d, "b", "1")
	wantValue(t, d, "c", "1")
}

func TestTornWALTailIsDropped(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)
	mustPut(t, d, "a", "1")
	mustPut(t, d, "b", "1")
	crash(t, d)

	// A crash mid-append leaves a partial record at the end of the log.
	f, err := os.OpenFile(filepath.Join(dir, walFileName), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}
	if _, err := f.Write([]byte{0xde, 0xad, 0xbe}); err != nil {
		t.Fatalf("write torn tail: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close wal: %v", err)
	}

	d = openDB(t, dir)
	defer mustClose(t, d)
	wantValue(t, d, "a", "1")
	wantValue(t, d, "b", "1")
	mustPut(t, d, "c", "1") // index sequence must still be valid after truncation
	wantValue(t, d, "c", "1")
}

// --- Abort and lifecycle ---

// TestTreeFailureAbortsAndRecoversFromWAL forces tree.Put to fail after the WAL
// append succeeded: the DB's tree is swapped for one with a cold pager cache
// whose file is then closed, so reading an uncached leaf fails.
func TestTreeFailureAbortsAndRecoversFromWAL(t *testing.T) {
	dir := t.TempDir()
	treePath := filepath.Join(dir, treeFileName)

	// A multi-leaf tree on disk, so different keys live on different pages.
	d := createDB(t, dir)
	for i := range 300 {
		mustPut(t, d, key(i), value(i))
	}
	mustClose(t, d)

	// Open replays the WAL, which loads every page into the cache. Replace the
	// tree with a freshly opened one so most pages have to be read from disk.
	d = openDB(t, dir)
	if err := d.tree.Abort(); err != nil {
		t.Fatalf("abort replayed tree: %v", err)
	}
	cold, err := bplustree.Open(treePath)
	if err != nil {
		t.Fatalf("open cold tree: %v", err)
	}
	d.tree = cold

	// Dirty a page in the cache without logging it: it must never reach disk.
	if err := cold.Put([]byte(key(0)), []byte("dirty-in-cache")); err != nil {
		t.Fatalf("cold Put: %v", err)
	}
	onDisk, err := os.ReadFile(treePath)
	if err != nil {
		t.Fatalf("read tree file: %v", err)
	}

	if err := cold.Abort(); err != nil { // simulate the tree's file failing
		t.Fatalf("close cold tree file: %v", err)
	}
	err = d.Put([]byte(key(299)), []byte("logged-then-failed")) // last leaf is not cached
	if !errors.Is(err, ErrAborted) {
		t.Fatalf("Put with failing tree = %v, want ErrAborted", err)
	}

	// Abort must discard the cached tree, not flush it over the good file.
	afterAbort, err := os.ReadFile(treePath)
	if err != nil {
		t.Fatalf("read tree file: %v", err)
	}
	if !bytes.Equal(onDisk, afterAbort) {
		t.Fatal("tree file changed during abort: dirty pages were flushed")
	}

	// Every operation on the aborted DB reports it as closed.
	if _, _, err := d.Get([]byte(key(1))); !errors.Is(err, ErrClosed) {
		t.Fatalf("Get after abort = %v, want ErrClosed", err)
	}
	if err := d.Put([]byte("x"), []byte("1")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Put after abort = %v, want ErrClosed", err)
	}
	if _, err := d.Delete([]byte(key(1))); !errors.Is(err, ErrClosed) {
		t.Fatalf("Delete after abort = %v, want ErrClosed", err)
	}
	if err := d.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Close after abort = %v, want ErrClosed", err)
	}

	// Both files were released, and reopening rebuilds everything from the WAL,
	// including the write whose Put returned an error (its entry was logged).
	// The unlogged cached change was discarded.
	d = openDB(t, dir)
	defer mustClose(t, d)
	wantValue(t, d, key(0), value(0))
	wantValue(t, d, key(299), "logged-then-failed")
	for i := 1; i < 299; i++ {
		wantValue(t, d, key(i), value(i))
	}
}

func TestOperationsAfterClose(t *testing.T) {
	d := createDB(t, t.TempDir())
	mustClose(t, d)

	if err := d.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("second Close = %v, want ErrClosed", err)
	}
	if err := d.Put([]byte("a"), []byte("1")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Put after Close = %v, want ErrClosed", err)
	}
	if _, _, err := d.Get([]byte("a")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Get after Close = %v, want ErrClosed", err)
	}
	if _, err := d.Delete([]byte("a")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Delete after Close = %v, want ErrClosed", err)
	}
}

// --- Concurrency (run with -race) ---

func TestConcurrentPuts(t *testing.T) {
	dir := t.TempDir()
	d := createDB(t, dir)

	const workers, perWorker = 8, 25
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := range workers {
		wg.Go(func() {
			for i := range perWorker {
				n := w*perWorker + i
				if err := d.Put([]byte(key(n)), []byte(value(n))); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Put: %v", err)
	}
	crash(t, d)

	// Log order must match apply order, so replay reproduces every write.
	d = openDB(t, dir)
	defer mustClose(t, d)
	for n := range workers * perWorker {
		wantValue(t, d, key(n), value(n))
	}
}

func TestConcurrentPutAndClose(t *testing.T) {
	d := createDB(t, t.TempDir())

	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := range 4 {
		wg.Go(func() {
			<-start
			for i := range 50 {
				err := d.Put([]byte(key(w*50+i)), []byte("v"))
				if err != nil && !errors.Is(err, ErrClosed) {
					t.Errorf("Put during Close: %v", err)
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
