// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestCreatePersistsEmptyRoot(t *testing.T) {
	t.Parallel()
	for _, blockSize := range []int{29, 128, 8192} {
		t.Run(fmt.Sprintf("%d_byte_pages", blockSize), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tree.db")
			tree, err := Create(path, blockSize)
			if err != nil {
				t.Fatal(err)
			}
			closeFileOnCleanup(t, tree.file)
			if tree.root != 0 || tree.pageCount != 1 || tree.level != 1 || tree.blockSize != blockSize || len(tree.freeBlocks) != 0 {
				t.Fatalf("unexpected initial tree metadata: %+v", tree)
			}
			page, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(page) != blockSize {
				t.Fatalf("data file length = %d, want %d", len(page), blockSize)
			}
			root, err := decodeLeafNode(page)
			if err != nil {
				t.Fatal(err)
			}
			assertLeafNodeEqual(t, root, &leafNode{parent: invalidPageId, prev: invalidPageId, next: invalidPageId})
			header, free, err := readBoot(path)
			if err != nil {
				t.Fatal(err)
			}
			want := bootHeader{blockSize: uint32(blockSize), root: 0, pageCount: 1, level: 1}
			if header != want || len(free) != 0 {
				t.Errorf("persisted metadata = %+v, free %v; want %+v, no free pages", header, free, want)
			}
			if err := tree.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			closeFileOnCleanup(t, reopened.file)
			reopenedPage, err := reopened.pager.readBlock(reopened.root)
			if err != nil || !bytes.Equal(reopenedPage, page) {
				t.Fatalf("reopened root = %x, error %v; want %x", reopenedPage, err, page)
			}
			if err := reopened.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCreateRejectsInvalidBlockSizesBeforeCreatingFiles(t *testing.T) {
	t.Parallel()
	sizes := []int{-1, 0, 28}
	if strconv.IntSize == 64 {
		oversized := uint64(math.MaxUint32) + 1
		sizes = append(sizes, int(oversized))
	}
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%d_bytes", size), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tree.db")
			if tree, err := Create(path, size); !errors.Is(err, ErrInvalidBlockSize) || tree != nil {
				t.Fatalf("Create = (%v, %v), want (nil, %v)", tree, err, ErrInvalidBlockSize)
			}
			for _, name := range []string{path, path + bootFileSuffix} {
				if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("invalid Create touched %s: %v", name, err)
				}
			}
		})
	}
}

func TestCreateDoesNotOverwriteExistingFiles(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tree.db")
	originalData := []byte("existing tree")
	if err := os.WriteFile(path, originalData, 0o600); err != nil {
		t.Fatal(err)
	}
	writeBootFixture(t, path, "existing metadata")
	if tree, err := Create(path, 128); !errors.Is(err, os.ErrExist) || tree != nil {
		t.Fatalf("Create = (%v, %v), want (nil, file-exists error)", tree, err)
	}
	for name, want := range map[string][]byte{
		path: originalData, path + bootFileSuffix: []byte("existing metadata"),
	} {
		got, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("existing file %s = %q, error %v; want %q", name, got, err, want)
		}
	}
}

func TestCreateReportsFilesystemErrors(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing", "tree.db")
	if tree, err := Create(path, 128); !errors.Is(err, os.ErrNotExist) || tree != nil {
		t.Fatalf("Create = (%v, %v), want missing-parent error", tree, err)
	}
}

func TestCreateReportsBootWriteError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tree.db")
	if err := os.Mkdir(path+bootFileSuffix+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if tree, err := Create(path, 128); tree != nil || err == nil {
		if tree != nil {
			closeFileOnCleanup(t, tree.file)
		}
		t.Fatalf("Create = (%v, %v), want boot-file write error", tree, err)
	}
}

func TestCloseAndOpenPreserveTreePagesAndMetadata(t *testing.T) {
	t.Parallel()
	const blockSize = 128
	path := filepath.Join(t.TempDir(), "tree.db")
	tree, err := Create(path, blockSize)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, tree.file)
	left := &leafNode{
		parent: 2, prev: invalidPageId, next: 1,
		cells: []leafCell{{key: []byte("a"), value: []byte{0, 1, 255}}},
	}
	right := &leafNode{
		parent: 2, prev: 0, next: invalidPageId,
		cells: []leafCell{{key: []byte("m"), value: []byte("right")}},
	}
	root := &internalNode{
		parent: invalidPageId, firstChild: 0,
		cells: []internalCell{{key: []byte("m"), rightChild: 1}},
	}
	for id, n := range map[pageId]node{0: left, 1: right, 2: root} {
		if err := tree.pager.storeBlock(id, mustEncodeNode(t, n, blockSize)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tree.pager.storeBlock(4, make([]byte, blockSize)); err != nil {
		t.Fatal(err)
	}
	tree.root = 2
	tree.level = 2
	tree.pageCount = 5
	tree.freeBlocks.push(3)
	tree.freeBlocks.push(4)
	if err := tree.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := tree.file.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("tree data file is not closed: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, reopened.file)
	if reopened.blockSize != blockSize || reopened.root != 2 || reopened.level != 2 || reopened.pageCount != 5 {
		t.Fatalf("reopened metadata = %+v", reopened)
	}
	if !slices.Equal(reopened.freeBlocks, freeList{3, 4}) {
		t.Errorf("reopened free list = %v, want [3 4]", reopened.freeBlocks)
	}
	rootPage, err := reopened.pager.readBlock(reopened.root)
	if err != nil {
		t.Fatal(err)
	}
	decodedRoot, err := decodeInternalNode(rootPage)
	if err != nil {
		t.Fatal(err)
	}
	assertInternalNodeEqual(t, decodedRoot, root)
	for id, want := range map[pageId]*leafNode{0: left, 1: right} {
		page, err := reopened.pager.readBlock(id)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeLeafNode(page)
		if err != nil {
			t.Fatal(err)
		}
		assertLeafNodeEqual(t, got, want)
	}
	if id, ok := reopened.freeBlocks.pop(); !ok || id != 4 {
		t.Fatalf("reopened free list pop = (%d, %t), want (4, true)", id, ok)
	}

	// Reopened files must support replacing an existing page, not append-only writes.
	right.cells[0].value = []byte("updated")
	if err := reopened.pager.storeBlock(1, mustEncodeNode(t, right, blockSize)); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, again.file)
	page, err := again.pager.readBlock(1)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := decodeLeafNode(page)
	if err != nil {
		t.Fatal(err)
	}
	assertLeafNodeEqual(t, updated, right)
	if !slices.Equal(again.freeBlocks, freeList{3}) {
		t.Errorf("updated free list = %v, want [3]", again.freeBlocks)
	}
	info, err := again.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 5*blockSize {
		t.Errorf("data file size = %d, want %d", info.Size(), 5*blockSize)
	}
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenReportsMissingAndMalformedFiles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		boot string
		want error
	}{
		{name: "missing boot file", want: os.ErrNotExist},
		{name: "malformed boot file", boot: "not a boot header"},
		{name: "missing data file", boot: validBootFixture, want: os.ErrNotExist},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tree.db")
			if test.boot != "" {
				writeBootFixture(t, path, test.boot)
			}
			got, err := Open(path)
			if got != nil || err == nil {
				t.Fatalf("Open = (%v, %v), want an error", got, err)
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("Open error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestOpenRejectsPageTooSmallForLeafHeader(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	writeBootFixture(t, file.Name(), "STUPI\n1\n28\n0\n1\n1\n0\n")
	tree, err := Open(file.Name())
	if tree != nil {
		closeFileOnCleanup(t, tree.file)
	}
	if !errors.Is(err, ErrInvalidBlockSize) || tree != nil {
		t.Fatalf("Open = (%v, %v), want (nil, %v)", tree, err, ErrInvalidBlockSize)
	}
}

func TestCloseDoesNotWriteBootWhenPagerFlushFails(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tree.db")
	tree, err := Create(path, 128)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, tree.file)
	tree.level = 99
	if err := tree.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tree.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Close error = %v, want closed-file error", err)
	}
	header, _, err := readBoot(path)
	if err != nil {
		t.Fatal(err)
	}
	if header.level != 1 {
		t.Errorf("failed close wrote new boot metadata: level = %d, want 1", header.level)
	}
}

func TestCloseReportsBootWriteError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tree.db")
	tree, err := Create(path, 128)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, tree.file)
	if err := os.Mkdir(path+bootFileSuffix+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := tree.Close(); err == nil {
		t.Fatal("Close succeeded despite boot-file write failure")
	}
}
