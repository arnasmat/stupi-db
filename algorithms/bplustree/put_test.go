// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func assertPutTree(t *testing.T, tree *BpTree, entries map[string][]byte) {
	t.Helper()
	visited := make(map[pageId]bool)
	var leaves []pageId
	var entryCount uint64
	var visit func(pageId, pageId, uint32) ([]byte, []byte)
	visit = func(id, parentId pageId, depth uint32) ([]byte, []byte) {
		t.Helper()
		if visited[id] {
			t.Fatalf("page %d referenced more than once", id)
		}
		visited[id] = true
		page, err := tree.pager.readBlock(id)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := decodeNode(page)
		if err != nil {
			t.Fatal(err)
		}

		switch n := decoded.(type) {
		case *leafNode:
			if n.parent != parentId || depth != tree.level {
				t.Fatalf("leaf %d: parent/depth = %d/%d, want %d/%d", id, n.parent, depth, parentId, tree.level)
			}
			leaves = append(leaves, id)
			for i, cell := range n.cells {
				if i > 0 && bytes.Compare(n.cells[i-1].key, cell.key) >= 0 {
					t.Fatalf("leaf %d is not strictly sorted", id)
				}
				value, found := entries[string(cell.key)]
				if !found || !bytes.Equal(value, cell.value) {
					t.Fatalf("unexpected leaf entry %x", cell.key)
				}
				entryCount++
			}
			if len(n.cells) == 0 {
				if id != tree.root {
					t.Fatalf("non-root leaf %d is empty", id)
				}
				return nil, nil
			}
			return n.cells[0].key, n.cells[len(n.cells)-1].key

		case *internalNode:
			if n.parent != parentId || len(n.cells) == 0 {
				t.Fatalf("internal page %d has invalid parent or no separators", id)
			}
			minimum, previousMax := visit(n.firstChild, id, depth+1)
			for i, cell := range n.cells {
				if i > 0 && bytes.Compare(n.cells[i-1].key, cell.key) >= 0 {
					t.Fatalf("internal page %d is not strictly sorted", id)
				}
				rightMin, rightMax := visit(cell.rightChild, id, depth+1)
				if bytes.Compare(previousMax, cell.key) >= 0 || bytes.Compare(rightMin, cell.key) < 0 {
					t.Fatalf("separator %x on page %d does not divide child ranges", cell.key, id)
				}
				previousMax = rightMax
			}
			return minimum, previousMax

		default:
			t.Fatalf("unexpected node %T", decoded)
			return nil, nil
		}
	}
	visit(tree.root, invalidPageId, 1)
	if entryCount != uint64(len(entries)) {
		t.Fatalf("entry count = %d, want %d", entryCount, len(entries))
	}

	for i, id := range leaves {
		page, err := tree.pager.readBlock(id)
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := decodeLeafNode(page)
		if err != nil {
			t.Fatal(err)
		}
		prev, next := invalidPageId, invalidPageId
		if i > 0 {
			prev = leaves[i-1]
		}
		if i+1 < len(leaves) {
			next = leaves[i+1]
		}
		if leaf.prev != prev || leaf.next != next {
			t.Fatalf("leaf %d links = (%d,%d), want (%d,%d)", id, leaf.prev, leaf.next, prev, next)
		}
	}
	for key, value := range entries {
		assertGetResult(t, tree, []byte(key), value, true)
	}
}

func TestPutInsertionOrdersAndRootGrowth(t *testing.T) {
	for _, order := range []string{"ascending", "descending", "shuffled"} {
		t.Run(order, func(t *testing.T) {
			tree := newGetTestTree(t, 0, 1, nil)
			keys := make([]int, 1000)
			for i := range keys {
				keys[i] = i
			}
			switch order {
			case "descending":
				for i := range keys {
					keys[i] = len(keys) - 1 - i
				}
			case "shuffled":
				random := rand.New(rand.NewSource(42))
				random.Shuffle(len(keys), func(i, j int) {
					keys[i], keys[j] = keys[j], keys[i]
				})
			}

			entries := make(map[string][]byte)
			for i, number := range keys {
				key := fmt.Sprintf("%04d", number)
				value := bytes.Repeat([]byte{byte(number % 256)}, 20)
				if err := tree.Put([]byte(key), value); err != nil {
					t.Fatalf("Put(%q): %v", key, err)
				}
				entries[key] = value
				if i%100 == 0 {
					assertPutTree(t, tree, entries)
				}
			}
			if tree.level < 4 {
				t.Fatalf("level = %d, expected repeated root growth", tree.level)
			}

			for number := 0; number < len(keys); number += 7 {
				key := fmt.Sprintf("%04d", number)
				value := bytes.Repeat([]byte{byte(number % 256)}, 40)
				if err := tree.Put([]byte(key), value); err != nil {
					t.Fatal(err)
				}
				entries[key] = value
			}
			assertPutTree(t, tree, entries)
			tree = reopenGetTestTree(t, tree)
			assertPutTree(t, tree, entries)
		})
	}
}

func TestPutLimitsAndBufferOwnership(t *testing.T) {
	tree, err := Create(filepath.Join(t.TempDir(), "tree.db"), 8192)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, tree.file)

	key := bytes.Repeat([]byte("k"), 100)
	value := bytes.Repeat([]byte("v"), 1928)
	if err := tree.Put(key, value); err != nil {
		t.Fatal(err)
	}
	key[0], value[0] = 'x', 'x'
	originalKey := bytes.Repeat([]byte("k"), 100)
	originalValue := bytes.Repeat([]byte("v"), 1928)
	assertGetResult(t, tree, originalKey, originalValue, true)

	if err := tree.Put(originalKey, make([]byte, 1929)); err == nil {
		t.Fatal("oversized replacement accepted")
	}
	if err := tree.Put(make([]byte, 101), nil); !errors.Is(err, ErrKeyTooLong) {
		t.Fatalf("long key error = %v, want ErrKeyTooLong", err)
	}
	assertGetResult(t, tree, originalKey, originalValue, true)
	if tree.pageCount != 1 || tree.root != 0 {
		t.Fatal("non-splitting operations allocated pages or changed root")
	}

	for _, key := range [][]byte{nil, {0, 255}, {128}, {255}} {
		if err := tree.Put(key, nil); err != nil {
			t.Fatal(err)
		}
		assertGetResult(t, tree, key, nil, true)
	}
	tree = reopenGetTestTree(t, tree)
	assertGetResult(t, tree, originalKey, originalValue, true)
	assertGetResult(t, tree, nil, nil, true)
}

func TestPutKeepsWritesInCacheUntilClose(t *testing.T) {
	tree := newGetTestTree(t, 0, 1, nil)
	before := make(map[string][]byte)
	for _, path := range []string{tree.file.Name(), tree.file.Name() + bootFileSuffix} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = data
	}
	entries := make(map[string][]byte)
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		value := bytes.Repeat([]byte("v"), 43)
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatal(err)
		}
		entries[key] = value
	}
	for path, original := range before {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, original) {
			t.Fatalf("Put wrote %s before Close", path)
		}
	}
	tree = reopenGetTestTree(t, tree)
	assertPutTree(t, tree, entries)
}

func TestPutReplacementCanSplitLeaf(t *testing.T) {
	tree := newGetTestTree(t, 0, 1, nil)
	entries := make(map[string][]byte)
	for key := byte('a'); key <= 'q'; key++ {
		if err := tree.Put([]byte{key}, nil); err != nil {
			t.Fatal(err)
		}
		entries[string([]byte{key})] = nil
	}
	if tree.level != 1 {
		t.Fatal("initial entries should fit in root leaf")
	}
	entries["i"] = bytes.Repeat([]byte("v"), 43)
	if err := tree.Put([]byte("i"), entries["i"]); err != nil {
		t.Fatal(err)
	}
	if tree.level != 2 {
		t.Fatal("replacement should split root leaf")
	}
	assertPutTree(t, tree, entries)
}

func TestPutReusesFreePages(t *testing.T) {
	for _, freeCount := range []uint64{0, 1, 2} {
		t.Run(fmt.Sprint(freeCount), func(t *testing.T) {
			tree := newGetTestTree(t, 0, 1, nil)
			tree.pageCount = 1 + freeCount
			for id := freeCount; id > 0; id-- {
				tree.freeBlocks = append(tree.freeBlocks, pageId(id))
			}
			entries := make(map[string][]byte)
			for _, key := range []string{"a", "b", "c", "d", "e"} {
				value := bytes.Repeat([]byte("v"), 43)
				if err := tree.Put([]byte(key), value); err != nil {
					t.Fatal(err)
				}
				entries[key] = value
			}
			if tree.root != 2 || tree.pageCount != 3 || len(tree.freeBlocks) != 0 {
				t.Fatalf("root/count/free = %d/%d/%v, want 2/3/[]", tree.root, tree.pageCount, tree.freeBlocks)
			}
			assertPutTree(t, tree, entries)
			tree = reopenGetTestTree(t, tree)
			assertPutTree(t, tree, entries)
		})
	}
}

func TestPutEncodingErrorPreservesTree(t *testing.T) {
	tree := newGetTestTree(t, 0, 1, nil)
	if err := tree.Put([]byte("a"), []byte("saved")); err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(tree.pager.blocks[0].data)
	operation := &treeOperation{
		tree:      tree,
		root:      2,
		pageCount: 3,
		pendingNodes: map[pageId]node{
			0: &leafNode{
				parent: 2, prev: invalidPageId, next: 1,
				cells: []leafCell{{key: []byte("a"), value: []byte("saved")}},
			},
			1: &leafNode{
				parent: 2, prev: 0, next: invalidPageId,
				cells: []leafCell{{key: []byte("b"), value: make([]byte, tree.blockSize)}},
			},
			2: &internalNode{
				parent: invalidPageId, firstChild: 0,
				cells: []internalCell{{key: []byte("b"), rightChild: 1}},
			},
		},
	}

	if err := operation.applyOperationToTree(); !errors.Is(err, ErrNodeTooLarge) {
		t.Fatalf("encoding error = %v, want ErrNodeTooLarge", err)
	}
	if tree.root != 0 || tree.level != 1 || tree.pageCount != 1 || len(tree.pager.blocks) != 1 ||
		!bytes.Equal(before, tree.pager.blocks[0].data) {
		t.Fatal("failed encoding published pages or metadata")
	}
	assertPutTree(t, tree, map[string][]byte{"a": []byte("saved")})
	assertGetResult(t, tree, []byte("b"), nil, false)
}

func TestPutAllocationErrorPreservesTree(t *testing.T) {
	tree := newGetTestTree(t, 0, 1, nil)
	for _, key := range []string{"a", "b", "c", "d"} {
		if err := tree.Put([]byte(key), bytes.Repeat([]byte("v"), 43)); err != nil {
			t.Fatal(err)
		}
	}
	before := bytes.Clone(tree.pager.blocks[0].data)
	tree.pageCount = math.MaxUint64
	tree.freeBlocks = freeList{1}
	if err := tree.Put([]byte("e"), bytes.Repeat([]byte("v"), 43)); !errors.Is(err, ErrInvalidPageId) {
		t.Fatalf("allocation error = %v, want ErrInvalidPageId", err)
	}
	if tree.pageCount != math.MaxUint64 || len(tree.freeBlocks) != 1 || !bytes.Equal(before, tree.pager.blocks[0].data) {
		t.Fatal("failed allocation changed tree or consumed a free page")
	}
}

func TestPutChildReadErrorPreservesTree(t *testing.T) {
	pages := make(map[pageId]node)
	root := &internalNode{parent: invalidPageId, firstChild: 0}
	for id := pageId(0); id < 14; id++ {
		leaf := &leafNode{parent: 14, prev: invalidPageId, next: invalidPageId}
		if id > 0 {
			leaf.prev = id - 1
		}
		if id < 13 {
			leaf.next = id + 1
		}
		for offset := byte(0); offset < 4; offset++ {
			leaf.cells = append(leaf.cells, leafCell{
				key:   []byte{byte(id)*4 + offset},
				value: bytes.Repeat([]byte("v"), 43),
			})
		}
		pages[id] = leaf
		if id > 0 {
			root.cells = append(root.cells, internalCell{key: []byte{byte(id) * 4}, rightChild: id})
		}
	}
	pages[14] = root
	tree := reopenGetTestTree(t, newGetTestTree(t, 14, 2, pages))
	assertGetResult(t, tree, []byte{55}, bytes.Repeat([]byte("v"), 43), true)
	beforeRoot := bytes.Clone(tree.pager.blocks[14].data)
	beforeLeaf := bytes.Clone(tree.pager.blocks[13].data)
	if err := tree.file.Close(); err != nil {
		t.Fatal(err)
	}

	if err := tree.Put([]byte{56}, bytes.Repeat([]byte("v"), 43)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("child read error = %v, want os.ErrClosed", err)
	}
	if tree.root != 14 || tree.level != 2 || tree.pageCount != 15 ||
		!bytes.Equal(beforeRoot, tree.pager.blocks[14].data) || !bytes.Equal(beforeLeaf, tree.pager.blocks[13].data) {
		t.Fatal("failed child read published pending changes")
	}
	assertGetResult(t, tree, []byte{55}, bytes.Repeat([]byte("v"), 43), true)
	assertGetResult(t, tree, []byte{56}, nil, false)
}
