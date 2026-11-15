// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func newInternalDeleteTestTree(t *testing.T, groups [][][]string) (*BpTree, map[string][]byte) {
	t.Helper()
	leafCount := 0
	for _, group := range groups {
		leafCount += len(group)
	}
	rootId := pageId(leafCount + len(groups))
	root := &internalNode{parent: invalidPageId, firstChild: pageId(leafCount)}
	pages := map[pageId]node{rootId: root}
	records := make(map[string][]byte)
	leafIndex := 0
	for groupIndex, group := range groups {
		internalId := pageId(leafCount + groupIndex)
		internal := &internalNode{parent: rootId, firstChild: pageId(leafIndex)}
		pages[internalId] = internal
		if groupIndex > 0 {
			root.cells = append(root.cells, internalCell{key: []byte(group[0][0]), rightChild: internalId})
		}
		for childIndex, keys := range group {
			id := pageId(leafIndex)
			leaf := &leafNode{parent: internalId, prev: invalidPageId, next: invalidPageId}
			if leafIndex > 0 {
				leaf.prev = id - 1
			}
			if leafIndex+1 < leafCount {
				leaf.next = id + 1
			}
			for _, key := range keys {
				leaf.cells = append(leaf.cells, leafCell{key: []byte(key), value: []byte("v")})
				records[key] = []byte("v")
			}
			pages[id] = leaf
			if childIndex > 0 {
				internal.cells = append(internal.cells, internalCell{key: []byte(keys[0]), rightChild: id})
			}
			leafIndex++
		}
	}
	return newGetTestTree(t, rootId, 3, pages), records
}

func assertBalancedDeleteTree(t *testing.T, tree *BpTree) {
	t.Helper()
	seen := make(map[pageId]bool)
	var visit func(pageId, pageId, uint32, []byte, []byte)
	visit = func(id, parentId pageId, depth uint32, lower, upper []byte) {
		t.Helper()
		if seen[id] {
			t.Fatalf("page %d referenced twice", id)
		}
		seen[id] = true
		n, err := tree.readAndDecodeNode(id)
		if err != nil {
			t.Fatal(err)
		}
		switch n := n.(type) {
		case *leafNode:
			if n.parent != parentId || depth != tree.level {
				t.Fatalf("leaf %d parent/depth = %d/%d, want %d/%d", id, n.parent, depth, parentId, tree.level)
			}
			if id != tree.root && len(n.cells) < 2 {
				t.Fatalf("non-root leaf %d has %d records", id, len(n.cells))
			}
			for i, cell := range n.cells {
				if i > 0 && bytes.Compare(n.cells[i-1].key, cell.key) >= 0 {
					t.Fatalf("leaf %d keys out of order", id)
				}
				if lower != nil && bytes.Compare(cell.key, lower) < 0 {
					t.Fatalf("leaf %d key %q below %q", id, cell.key, lower)
				}
				if upper != nil && bytes.Compare(cell.key, upper) >= 0 {
					t.Fatalf("leaf %d key %q at/above %q", id, cell.key, upper)
				}
			}
		case *internalNode:
			if n.parent != parentId || len(n.cells) < 1 || depth >= tree.level {
				t.Fatalf("internal %d parent/separators/depth = %d/%d/%d", id, n.parent, len(n.cells), depth)
			}
			for i := 1; i < len(n.cells); i++ {
				if bytes.Compare(n.cells[i-1].key, n.cells[i].key) >= 0 {
					t.Fatalf("internal %d separators out of order", id)
				}
			}
			for childIndex := 0; childIndex <= len(n.cells); childIndex++ {
				childLower, childUpper := lower, upper
				if childIndex > 0 {
					childLower = n.cells[childIndex-1].key
				}
				if childIndex < len(n.cells) {
					childUpper = n.cells[childIndex].key
				}
				visit(n.childAt(childIndex), id, depth+1, childLower, childUpper)
			}
		default:
			t.Fatalf("page %d has unexpected kind %T", id, n)
		}
	}
	visit(tree.root, invalidPageId, 1, nil, nil)
	free := make(map[pageId]bool)
	for _, id := range tree.freeBlocks {
		if seen[id] || free[id] {
			t.Fatalf("freed page %d is reachable or duplicated", id)
		}
		free[id] = true
	}
	if uint64(len(seen)+len(free)) != tree.pageCount {
		t.Fatalf("reachable/free/count = %d/%d/%d", len(seen), len(free), tree.pageCount)
	}
}

func TestDeleteInternalRebalancing(t *testing.T) {
	for _, test := range []struct {
		name       string
		groups     [][][]string
		key        string
		root       pageId
		level      uint32
		separators []string
		freed      []pageId
	}{
		{
			name: "borrow from left",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}, {"c0", "c1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			},
			key: "m1", root: 7, level: 3, separators: []string{"c0"}, freed: []pageId{4},
		},
		{
			name: "prefer left when both can lend",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}, {"c0", "c1"}},
				{{"m0", "m1"}, {"n0", "n1"}},
				{{"t0", "t1"}, {"x0", "x1"}, {"z0", "z1"}},
			},
			key: "m1", root: 11, level: 3, separators: []string{"c0", "t0"}, freed: []pageId{4},
		},
		{
			name: "borrow from right",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"t0", "t1"}, {"z0", "z1"}},
			},
			key: "a1", root: 7, level: 3, separators: []string{"t0"}, freed: []pageId{1},
		},
		{
			name: "left cannot lend so borrow right",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"n0", "n1"}},
				{{"t0", "t1"}, {"x0", "x1"}, {"z0", "z1"}},
			},
			key: "m1", root: 10, level: 3, separators: []string{"m0", "x0"}, freed: []pageId{3},
		},
		{
			name: "merge left and collapse root",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			},
			key: "m1", root: 4, level: 2, separators: []string{"b0", "m0"}, freed: []pageId{3, 5, 6},
		},
		{
			name: "merge right and collapse root",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			},
			key: "a1", root: 4, level: 2, separators: []string{"m0", "z0"}, freed: []pageId{1, 5, 6},
		},
		{
			name: "prefer left merge and retain root",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"n0", "n1"}},
				{{"t0", "t1"}, {"z0", "z1"}},
			},
			key: "m1", root: 9, level: 3, separators: []string{"t0"}, freed: []pageId{3, 7},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, records := newInternalDeleteTestTree(t, test.groups)
			if err := tree.Delete([]byte(test.key)); err != nil {
				t.Fatal(err)
			}
			delete(records, test.key)
			if tree.root != test.root || tree.level != test.level {
				t.Fatalf("root/level = %d/%d, want %d/%d", tree.root, tree.level, test.root, test.level)
			}
			root, err := tree.readAndDecodeNode(tree.root)
			if err != nil {
				t.Fatal(err)
			}
			var separators []string
			for _, cell := range root.(*internalNode).cells {
				separators = append(separators, string(cell.key))
			}
			if !slices.Equal(separators, test.separators) || !slices.Equal([]pageId(tree.freeBlocks), test.freed) {
				t.Fatalf("separators/free = %v/%v, want %v/%v", separators, tree.freeBlocks, test.separators, test.freed)
			}
			assertDeletedRecordSet(t, tree, records)
			tree = reopenGetTestTree(t, tree)
			assertDeletedRecordSet(t, tree, records)
		})
	}
}

func TestDeleteRepairsExistingOneChildParent(t *testing.T) {
	tree, records := newInternalDeleteTestTree(t, [][][]string{
		{{"a0", "a1"}, {"b0", "b1"}},
		{{"m0", "m1"}},
	})
	if err := tree.Delete([]byte("m1")); err != nil {
		t.Fatal(err)
	}
	delete(records, "m1")
	assertDeletedRecordSet(t, tree, records)
	tree = reopenGetTestTree(t, tree)
	assertDeletedRecordSet(t, tree, records)
}

func TestDeleteRetainsParentRepairsWhenLeafMergeDoesNotFit(t *testing.T) {
	low, high := strings.Repeat("x", 99), strings.Repeat("y", 99)
	// Oversized entries exercise the existing no-fit fallback outside Put's admission policy.
	tree, records := newInternalDeleteTestTree(t, [][][]string{
		{{"a" + low, "a" + high}, {"c" + low, "c" + high}},
		{{"e" + low, "e" + high}},
	})
	key := "e" + high
	if err := tree.Delete([]byte(key)); err != nil {
		t.Fatal(err)
	}
	delete(records, key)
	for pass := 0; pass < 2; pass++ {
		if tree.root != 3 || tree.level != 2 || !slices.Equal([]pageId(tree.freeBlocks), []pageId{4, 5}) {
			t.Fatalf("root/level/free = %d/%d/%v, want 3/2/[4 5]", tree.root, tree.level, tree.freeBlocks)
		}
		n, err := tree.readAndDecodeNode(2)
		if err != nil {
			t.Fatal(err)
		}
		if n.(*leafNode).parent != 3 {
			t.Fatalf("leaf parent = %d, want 3", n.(*leafNode).parent)
		}
		for key, value := range records {
			assertGetResult(t, tree, []byte(key), value, true)
		}
		assertGetResult(t, tree, []byte(key), nil, false)
		if pass == 0 {
			tree = reopenGetTestTree(t, tree)
		}
	}
}

func TestDeleteCollapsesExistingOneChildAncestorChain(t *testing.T) {
	tree := newGetTestTree(t, 2, 3, map[pageId]node{
		0: &leafNode{parent: 1, prev: invalidPageId, next: invalidPageId, cells: []leafCell{
			{key: []byte("a"), value: []byte("v")}, {key: []byte("b"), value: []byte("v")},
		}},
		1: &internalNode{parent: 2, firstChild: 0},
		2: &internalNode{parent: invalidPageId, firstChild: 1},
	})
	if err := tree.Delete([]byte("b")); err != nil {
		t.Fatal(err)
	}
	if tree.root != 0 || tree.level != 1 {
		t.Fatalf("root/level = %d/%d, want 0/1", tree.root, tree.level)
	}
	records := map[string][]byte{"a": []byte("v")}
	assertDeletedRecordSet(t, tree, records)
	tree = reopenGetTestTree(t, tree)
	assertDeletedRecordSet(t, tree, records)
}

func TestInternalMergeIncludesParentSeparatorAndChecksCapacity(t *testing.T) {
	for _, test := range []struct {
		name      string
		blockSize uint32
		merged    bool
		wantErr   error
	}{
		{name: "exact fit", blockSize: 72, merged: true},
		{name: "one byte too large", blockSize: 71},
		{name: "invalid block size", blockSize: 20, wantErr: ErrInvalidBlockSize},
	} {
		t.Run(test.name, func(t *testing.T) {
			left := &internalNode{parent: 9, firstChild: 0, cells: []internalCell{{key: []byte("b"), rightChild: 1}}}
			right := &internalNode{parent: 9, firstChild: 2, cells: []internalCell{{key: []byte("f"), rightChild: 3}}}
			want := &internalNode{parent: 9, firstChild: 0, cells: slices.Clone(left.cells)}
			merged, err := left.tryMergeWithRight(right, []byte("d"), test.blockSize)
			if merged != test.merged || !errors.Is(err, test.wantErr) {
				t.Fatalf("merge = (%t, %v), want (%t, %v)", merged, err, test.merged, test.wantErr)
			}
			if merged {
				want.cells = append(want.cells, internalCell{key: []byte("d"), rightChild: 2}, internalCell{key: []byte("f"), rightChild: 3})
			}
			assertInternalNodeEqual(t, left, want)
			assertInternalNodeEqual(t, right, &internalNode{parent: 9, firstChild: 2, cells: []internalCell{{key: []byte("f"), rightChild: 3}}})
		})
	}
}

func TestDeleteInternalReadErrorsPreserveTree(t *testing.T) {
	for _, test := range []struct {
		name    string
		groups  [][][]string
		key     string
		missing pageId
	}{
		{
			name: "borrow donor read",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}, {"c0", "c1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			},
			key: "m1", missing: 5,
		},
		{
			name: "borrow moved child read",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}, {"c0", "c1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			},
			key: "m1", missing: 2,
		},
		{
			name: "merge moved child read",
			groups: [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			},
			key: "a1", missing: 3,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, _ := newInternalDeleteTestTree(t, test.groups)
			if err := tree.pager.writeModifiedBlocks(); err != nil {
				t.Fatal(err)
			}
			delete(tree.pager.blocks, test.missing)
			before := make(map[pageId]cachedBlock)
			for id, block := range tree.pager.blocks {
				before[id] = cachedBlock{data: bytes.Clone(block.data), modified: block.modified}
			}
			root, level, count := tree.root, tree.level, tree.pageCount
			if err := tree.file.Close(); err != nil {
				t.Fatal(err)
			}
			if err := tree.Delete([]byte(test.key)); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("Delete error = %v, want os.ErrClosed", err)
			}
			for id, old := range before {
				current, exists := tree.pager.blocks[id]
				if !exists || !bytes.Equal(current.data, old.data) || current.modified != old.modified {
					t.Fatalf("failed delete changed cached page %d", id)
				}
			}
			if tree.root != root || tree.level != level || tree.pageCount != count || len(tree.freeBlocks) != 0 {
				t.Fatal("failed delete changed tree metadata")
			}
			assertGetResult(t, tree, []byte(test.key), []byte("v"), true)
		})
	}
}

func TestDeleteInternalBorrowEncodingErrorPreservesTree(t *testing.T) {
	longLeaves := make([][]string, 7)
	for i := range longLeaves {
		prefix := string(rune('b'+i)) + strings.Repeat("x", 41)
		longLeaves[i] = []string{prefix + "0", prefix + "1"}
	}
	tree, records := newInternalDeleteTestTree(t, [][][]string{
		{{"a0", "a1"}, {"a2", "a3"}},
		longLeaves[:2],
		longLeaves[2:4],
		longLeaves[4:],
		{{"m0", "m1"}, {"n0", "n1"}},
		{{"z0", "z1"}, {"zz0", "zz1"}},
	})
	before := make(map[pageId]cachedBlock)
	for id, block := range tree.pager.blocks {
		before[id] = cachedBlock{data: bytes.Clone(block.data), modified: block.modified}
	}
	root, level, count := tree.root, tree.level, tree.pageCount
	if err := tree.Delete([]byte("m1")); !errors.Is(err, ErrNodeTooLarge) {
		t.Fatalf("Delete error = %v, want ErrNodeTooLarge", err)
	}
	for id, old := range before {
		current, exists := tree.pager.blocks[id]
		if !exists || !bytes.Equal(current.data, old.data) || current.modified != old.modified {
			t.Fatalf("failed encoding changed cached page %d", id)
		}
	}
	if tree.root != root || tree.level != level || tree.pageCount != count || len(tree.freeBlocks) != 0 {
		t.Fatal("failed encoding changed tree metadata")
	}
	assertDeletedRecordSet(t, tree, records)
}

func TestDeleteInternalPublicationErrorsPreserveTree(t *testing.T) {
	for _, invalidDestination := range []bool{false, true} {
		t.Run(fmt.Sprintf("invalidDestination=%t", invalidDestination), func(t *testing.T) {
			tree, records := newInternalDeleteTestTree(t, [][][]string{
				{{"a0", "a1"}, {"b0", "b1"}},
				{{"m0", "m1"}, {"z0", "z1"}},
			})
			leafId, childIndex, parent, leaf, err := tree.findLeafWithParent([]byte("a1"))
			if err != nil {
				t.Fatal(err)
			}
			if err := leaf.removeKey([]byte("a1")); err != nil {
				t.Fatal(err)
			}
			operation := &treeOperation{
				tree: tree, root: tree.root, level: tree.level, pageCount: tree.pageCount,
				pendingNodes: map[pageId]node{leafId: leaf, leaf.parent: parent},
			}
			merged, err := operation.mergeLeaf(leaf, parent, childIndex)
			if err != nil || !merged {
				t.Fatalf("leaf merge = (%t, %v), want true", merged, err)
			}
			if err := operation.rebalanceInternal(leaf.parent); err != nil {
				t.Fatal(err)
			}
			if operation.level != 2 || len(operation.freedPageIds) != 3 {
				t.Fatal("test did not stage internal merge and root collapse")
			}
			wantErr := ErrNodeTooLarge
			if invalidDestination {
				operation.pendingNodes[invalidPageId] = &leafNode{parent: invalidPageId, prev: invalidPageId, next: invalidPageId}
				wantErr = ErrInvalidPageId
			} else {
				operation.pendingNodes[99] = &leafNode{cells: []leafCell{{value: make([]byte, tree.blockSize)}}}
			}
			before := make(map[pageId]cachedBlock)
			for id, block := range tree.pager.blocks {
				before[id] = cachedBlock{data: bytes.Clone(block.data), modified: block.modified}
			}
			if err := operation.applyOperationToTree(); !errors.Is(err, wantErr) {
				t.Fatalf("publication error = %v, want %v", err, wantErr)
			}
			for id, old := range before {
				current, exists := tree.pager.blocks[id]
				if !exists || !bytes.Equal(current.data, old.data) || current.modified != old.modified {
					t.Fatalf("failed publication changed cached page %d", id)
				}
			}
			if tree.root != 6 || tree.level != 3 || tree.pageCount != 7 || len(tree.freeBlocks) != 0 {
				t.Fatal("failed publication changed tree metadata")
			}
			assertDeletedRecordSet(t, tree, records)
		})
	}
}

func TestDeleteInternalCascadesToEmptyRoot(t *testing.T) {
	for _, descending := range []bool{false, true} {
		t.Run(fmt.Sprintf("descending=%t", descending), func(t *testing.T) {
			tree, err := Create(filepath.Join(t.TempDir(), "tree.db"), 128)
			if err != nil {
				t.Fatal(err)
			}
			closeFileOnCleanup(t, tree.file)
			records := make(map[string][]byte)
			for i := 0; i < 512; i++ {
				key := fmt.Sprintf("%04d", i)
				if err := tree.Put([]byte(key), []byte("v")); err != nil {
					t.Fatal(err)
				}
				records[key] = []byte("v")
			}
			if tree.level < 4 {
				t.Fatalf("initial levels = %d, want at least 4", tree.level)
			}
			for i := 0; i < 512; i++ {
				index := i
				if descending {
					index = 511 - i
				}
				key := fmt.Sprintf("%04d", index)
				if err := tree.Delete([]byte(key)); err != nil {
					t.Fatalf("Delete(%q): %v", key, err)
				}
				delete(records, key)
				if i%64 == 0 {
					assertDeletedRecordSet(t, tree, records)
				}
				if i == 255 {
					tree = reopenGetTestTree(t, tree)
				}
			}
			tree = reopenGetTestTree(t, tree)
			assertDeletedRecordSet(t, tree, records)
			if tree.level != 1 || uint64(len(tree.freeBlocks))+1 != tree.pageCount {
				t.Fatalf("empty-tree level/free/count = %d/%d/%d", tree.level, len(tree.freeBlocks), tree.pageCount)
			}
			if err := tree.Put([]byte("again"), []byte("v")); err != nil {
				t.Fatal(err)
			}
			records["again"] = []byte("v")
			tree = reopenGetTestTree(t, tree)
			assertDeletedRecordSet(t, tree, records)
		})
	}
}
