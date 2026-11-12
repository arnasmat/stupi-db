// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestLeafSplitResult(t *testing.T) {
	t.Parallel()
	leaf := &leafNode{parent: 10, prev: 11, next: 12}
	for _, key := range []string{"d", "a", "c", "b"} {
		split, err := leaf.addNewValueOrSplit([]byte(key), bytes.Repeat([]byte("v"), 43), 256)
		if err != nil || split != nil {
			t.Fatalf("insertion before overflow = (%v, %v), want no split", split, err)
		}
	}

	split, err := leaf.addNewValueOrSplit([]byte("e"), bytes.Repeat([]byte("v"), 43), 256)
	if err != nil || split == nil {
		t.Fatalf("overflow insertion = (%v, %v), want a split", split, err)
	}
	if string(split.separator) != "d" || len(leaf.cells) != 3 || len(split.rightCells) != 2 {
		t.Fatalf("separator/left/right = %q/%d/%d, want d/3/2", split.separator, len(leaf.cells), len(split.rightCells))
	}
	if leaf.parent != 10 || leaf.prev != 11 || leaf.next != 12 {
		t.Fatal("cell splitting changed tree-owned page links")
	}
	for i, key := range []string{"a", "b", "c"} {
		if string(leaf.cells[i].key) != key {
			t.Fatalf("left cell %d = %q, want %q", i, leaf.cells[i].key, key)
		}
	}
	for i, key := range []string{"d", "e"} {
		if string(split.rightCells[i].key) != key {
			t.Fatalf("right cell %d = %q, want %q", i, split.rightCells[i].key, key)
		}
	}
	mustEncodeNode(t, leaf, 256)
	mustEncodeNode(t, &leafNode{parent: 10, prev: 0, next: 12, cells: split.rightCells}, 256)
	leaf.cells = append(leaf.cells, leafCell{key: []byte("new")})
	if string(split.rightCells[0].key) != "d" {
		t.Fatal("append to left cells overwrote right partition")
	}
}

func TestInternalSplitResult(t *testing.T) {
	t.Parallel()
	internal := &internalNode{parent: 9, firstChild: 0}
	for i, key := range []string{"a", "b", "c", "d", "e", "f"} {
		split, err := internal.insertAndSplit([]byte(key), pageId(i+1)*10, 128)
		if err != nil || split != nil {
			t.Fatalf("insertion before overflow = (%v, %v), want no split", split, err)
		}
	}

	split, err := internal.insertAndSplit([]byte("g"), 70, 128)
	if err != nil || split == nil {
		t.Fatalf("overflow insertion = (%v, %v), want a split", split, err)
	}
	if string(split.separator) != "d" || split.rightFirstChild != 40 {
		t.Fatalf("promoted key/child = %q/%d, want d/40", split.separator, split.rightFirstChild)
	}
	if internal.parent != 9 || internal.firstChild != 0 || len(internal.cells) != 3 || len(split.rightCells) != 3 {
		t.Fatal("invalid internal partition or changed left metadata")
	}
	children := []pageId{internal.firstChild}
	for _, cell := range internal.cells {
		if bytes.Equal(cell.key, split.separator) {
			t.Fatal("promoted key remains in left partition")
		}
		children = append(children, cell.rightChild)
	}
	children = append(children, split.rightFirstChild)
	for _, cell := range split.rightCells {
		if bytes.Equal(cell.key, split.separator) {
			t.Fatal("promoted key remains in right partition")
		}
		children = append(children, cell.rightChild)
	}
	if !slices.Equal(children, []pageId{0, 10, 20, 30, 40, 50, 60, 70}) {
		t.Fatalf("child pointers lost or reordered: %v", children)
	}
	mustEncodeNode(t, internal, 128)
	mustEncodeNode(t, &internalNode{parent: 9, firstChild: split.rightFirstChild, cells: split.rightCells}, 128)
}

func TestNodeMutationPropagatesCapacityErrors(t *testing.T) {
	t.Parallel()
	leaf := &leafNode{}
	leafResult, err := leaf.addNewValueOrSplit([]byte("a"), nil, 0)
	if leafResult != nil || !errors.Is(err, ErrInvalidBlockSize) {
		t.Fatalf("leaf capacity error = (%v, %v), want nil/ErrInvalidBlockSize", leafResult, err)
	}
	internal := &internalNode{firstChild: 0}
	internalResult, err := internal.insertAndSplit([]byte("a"), 1, 0)
	if internalResult != nil || !errors.Is(err, ErrInvalidBlockSize) {
		t.Fatalf("internal capacity error = (%v, %v), want nil/ErrInvalidBlockSize", internalResult, err)
	}
}
