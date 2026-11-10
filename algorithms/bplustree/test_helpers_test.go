// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newTestFile(t *testing.T) *os.File {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "tree.db"))
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, file)
	return file
}

func closeFileOnCleanup(t *testing.T, file *os.File) {
	t.Helper()
	t.Cleanup(func() {
		if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Errorf("close test file: %v", err)
		}
	})
}

func mustEncodeNode(t *testing.T, n node, blockSize uint32) []byte {
	t.Helper()
	page, err := n.encode(blockSize)
	if err != nil {
		t.Fatalf("encode %T: %v", n, err)
	}
	if int64(len(page)) != int64(blockSize) {
		t.Fatalf("encoded page length = %d, want %d", len(page), blockSize)
	}
	return page
}

func assertLeafNodeEqual(t *testing.T, got, want *leafNode) {
	t.Helper()
	if got.parent != want.parent || got.prev != want.prev || got.next != want.next {
		t.Errorf("links = (parent %d, prev %d, next %d), want (%d, %d, %d)",
			got.parent, got.prev, got.next, want.parent, want.prev, want.next)
	}
	if len(got.cells) != len(want.cells) {
		t.Fatalf("cell count = %d, want %d", len(got.cells), len(want.cells))
	}
	for i := uint64(0); i < uint64(len(got.cells)); i++ {
		cell := got.cells[i]
		if !bytes.Equal(cell.key, want.cells[i].key) {
			t.Errorf("cell %d key = %x, want %x", i, cell.key, want.cells[i].key)
		}
		if !bytes.Equal(cell.value, want.cells[i].value) {
			t.Errorf("cell %d value = %x, want %x", i, cell.value, want.cells[i].value)
		}
	}
}

func assertInternalNodeEqual(t *testing.T, got, want *internalNode) {
	t.Helper()
	if got.parent != want.parent || got.firstChild != want.firstChild {
		t.Errorf("links = (parent %d, first child %d), want (%d, %d)",
			got.parent, got.firstChild, want.parent, want.firstChild)
	}
	if len(got.cells) != len(want.cells) {
		t.Fatalf("cell count = %d, want %d", len(got.cells), len(want.cells))
	}
	for i := uint64(0); i < uint64(len(got.cells)); i++ {
		cell := got.cells[i]
		if !bytes.Equal(cell.key, want.cells[i].key) || cell.rightChild != want.cells[i].rightChild {
			t.Errorf("cell %d = (%x, child %d), want (%x, child %d)",
				i, cell.key, cell.rightChild, want.cells[i].key, want.cells[i].rightChild)
		}
	}
}
