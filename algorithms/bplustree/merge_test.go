// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestLeafTryMergeWithRight(t *testing.T) {
	for _, test := range []struct {
		name      string
		blockSize uint32
		valueSize int
		merged    bool
		wantErr   error
	}{
		{name: "fits", blockSize: 128, valueSize: 1, merged: true},
		{name: "exact fit", blockSize: 57, valueSize: 1, merged: true},
		{name: "one byte too large", blockSize: 56, valueSize: 1},
		{name: "large values do not fit", blockSize: 128, valueSize: 64},
		{name: "invalid block size", blockSize: 28, valueSize: 1, wantErr: ErrInvalidBlockSize},
	} {
		t.Run(test.name, func(t *testing.T) {
			left := &leafNode{
				parent: 9, prev: 1, next: 3,
				cells: []leafCell{{key: []byte("a"), value: bytes.Repeat([]byte("v"), test.valueSize)}},
			}
			right := &leafNode{
				parent: 9, prev: 2, next: 4,
				cells: []leafCell{{key: []byte("b"), value: bytes.Repeat([]byte("w"), test.valueSize)}},
			}
			originalLeft := slices.Clone(left.cells)
			originalRight := slices.Clone(right.cells)
			merged, err := left.tryMergeWithRight(right, test.blockSize)
			if merged != test.merged || !errors.Is(err, test.wantErr) {
				t.Fatalf("merge = (%t, %v), want (%t, %v)", merged, err, test.merged, test.wantErr)
			}
			want := &leafNode{parent: 9, prev: 1, next: 3, cells: originalLeft}
			if test.merged {
				want.cells = slices.Concat(originalLeft, originalRight)
			}
			assertLeafNodeEqual(t, left, want)
			assertLeafNodeEqual(t, right, &leafNode{parent: 9, prev: 2, next: 4, cells: originalRight})
		})
	}
}

func assertMergedLeafLayout(t *testing.T, tree *BpTree, initialLeafCount int, leaves map[pageId][]string, separators []string, freed []pageId) {
	t.Helper()
	ids := make([]pageId, 0, len(leaves))
	for id := range leaves {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	rootId := pageId(initialLeafCount)
	level := uint32(2)
	if len(ids) == 1 {
		rootId = ids[0]
		level = 1
	}
	if tree.root != rootId || tree.level != level || tree.pageCount != uint64(initialLeafCount+1) {
		t.Fatalf("root/level/count = %d/%d/%d, want %d/%d/%d", tree.root, tree.level, tree.pageCount, rootId, level, initialLeafCount+1)
	}
	if !slices.Equal([]pageId(tree.freeBlocks), freed) {
		t.Fatalf("freelist = %v, want %v", tree.freeBlocks, freed)
	}
	for _, id := range freed {
		if _, cached := tree.pager.blocks[id]; cached {
			t.Fatalf("freed page %d remains cached", id)
		}
	}
	if level == 2 {
		decoded, err := tree.readAndDecodeNode(rootId)
		if err != nil {
			t.Fatal(err)
		}
		want := &internalNode{parent: invalidPageId, firstChild: ids[0]}
		for i, key := range separators {
			want.cells = append(want.cells, internalCell{key: []byte(key), rightChild: ids[i+1]})
		}
		assertInternalNodeEqual(t, decoded.(*internalNode), want)
	}
	for i, id := range ids {
		decoded, err := tree.readAndDecodeNode(id)
		if err != nil {
			t.Fatal(err)
		}
		want := &leafNode{parent: rootId, prev: invalidPageId, next: invalidPageId}
		if level == 1 {
			want.parent = invalidPageId
		}
		if i > 0 {
			want.prev = ids[i-1]
		}
		if i+1 < len(ids) {
			want.next = ids[i+1]
		}
		for _, key := range leaves[id] {
			want.cells = append(want.cells, leafCell{key: []byte(key), value: []byte("v")})
			assertGetResult(t, tree, []byte(key), []byte("v"), true)
		}
		assertLeafNodeEqual(t, decoded.(*leafNode), want)
	}
}

func TestDeleteLeafMerge(t *testing.T) {
	longA := "a" + strings.Repeat("x", 99)
	longB := "a" + strings.Repeat("y", 99)
	for _, test := range []struct {
		name       string
		leaves     [][]string
		key        string
		wantLeaves map[pageId][]string
		separators []string
		freed      []pageId
	}{
		{
			name: "merge right and collapse root", leaves: [][]string{{"a", "b"}, {"c", "d"}}, key: "b",
			wantLeaves: map[pageId][]string{0: {"a", "c", "d"}}, freed: []pageId{1, 2},
		},
		{
			name: "merge left and collapse root", leaves: [][]string{{"a", "b"}, {"c", "d"}}, key: "d",
			wantLeaves: map[pageId][]string{0: {"a", "b", "c"}}, freed: []pageId{1, 2},
		},
		{
			name: "merge middle into left and repair next prev", leaves: [][]string{{"a", "b"}, {"c", "d"}, {"e", "f"}}, key: "d",
			wantLeaves: map[pageId][]string{0: {"a", "b", "c"}, 2: {"e", "f"}}, separators: []string{"e"}, freed: []pageId{1},
		},
		{
			name: "merge first with right and repair next prev", leaves: [][]string{{"a", "b"}, {"c", "d"}, {"e", "f"}}, key: "b",
			wantLeaves: map[pageId][]string{0: {"a", "c", "d"}, 2: {"e", "f"}}, separators: []string{"e"}, freed: []pageId{1},
		},
		{
			name: "merge last into middle", leaves: [][]string{{"a", "b"}, {"c", "d"}, {"e", "f"}}, key: "f",
			wantLeaves: map[pageId][]string{0: {"a", "b"}, 1: {"c", "d", "e"}}, separators: []string{"c"}, freed: []pageId{2},
		},
		{
			name: "empty recipient merges without underfilling donor", leaves: [][]string{{"a"}, {"b", "c", "d"}}, key: "a",
			wantLeaves: map[pageId][]string{0: {"b", "c", "d"}}, freed: []pageId{1, 2},
		},
		{
			name: "left does not fit so merge right", leaves: [][]string{{longA, longB}, {"b", "b1"}, {"c", "c1"}}, key: "b1",
			wantLeaves: map[pageId][]string{0: {longA, longB}, 1: {"b", "c", "c1"}}, separators: []string{"b"}, freed: []pageId{2},
		},
		{
			name: "neither merge fits",
			leaves: [][]string{
				{longA, longB},
				{"b" + strings.Repeat("x", 99), "b" + strings.Repeat("y", 99)},
				{"c" + strings.Repeat("x", 99), "c" + strings.Repeat("y", 99)},
			},
			key: "b" + strings.Repeat("y", 99),
			wantLeaves: map[pageId][]string{
				0: {longA, longB},
				1: {"b" + strings.Repeat("x", 99)},
				2: {"c" + strings.Repeat("x", 99), "c" + strings.Repeat("y", 99)},
			},
			separators: []string{"b" + strings.Repeat("x", 99), "c" + strings.Repeat("x", 99)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := newDeleteBorrowTestTree(t, test.leaves)
			if err := tree.Delete([]byte(test.key)); err != nil {
				t.Fatal(err)
			}
			assertMergedLeafLayout(t, tree, len(test.leaves), test.wantLeaves, test.separators, test.freed)
			assertGetResult(t, tree, []byte(test.key), nil, false)
			tree = reopenGetTestTree(t, tree)
			assertMergedLeafLayout(t, tree, len(test.leaves), test.wantLeaves, test.separators, test.freed)
			assertGetResult(t, tree, []byte(test.key), nil, false)
		})
	}
}

func TestDeleteMergePreservesExistingFreelist(t *testing.T) {
	tree := newDeleteBorrowTestTree(t, [][]string{{"a", "b"}, {"c", "d"}})
	tree.pageCount = 4
	tree.freeBlocks = freeList{3}
	unused := &leafNode{parent: invalidPageId, prev: invalidPageId, next: invalidPageId}
	if err := tree.storeNode(3, unused); err != nil {
		t.Fatal(err)
	}
	if err := tree.Delete([]byte("d")); err != nil {
		t.Fatal(err)
	}
	if tree.pageCount != 4 || !slices.Equal([]pageId(tree.freeBlocks), []pageId{3, 1, 2}) {
		t.Fatalf("count/free = %d/%v, want 4/[3 1 2]", tree.pageCount, tree.freeBlocks)
	}
	tree = reopenGetTestTree(t, tree)
	if !slices.Equal([]pageId(tree.freeBlocks), []pageId{3, 1, 2}) {
		t.Fatalf("reopened freelist = %v, want [3 1 2]", tree.freeBlocks)
	}
}

func TestDeleteMergeFreedPagesAreReused(t *testing.T) {
	tree := newDeleteBorrowTestTree(t, [][]string{{"a", "b"}, {"c", "d"}})
	if err := tree.Delete([]byte("d")); err != nil {
		t.Fatal(err)
	}
	tree = reopenGetTestTree(t, tree)
	value := bytes.Repeat([]byte("v"), 43)
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatal(err)
		}
	}
	if tree.pageCount != 3 || tree.level != 2 || len(tree.freeBlocks) != 0 {
		t.Fatalf("count/level/free = %d/%d/%v, want 3/2/[]", tree.pageCount, tree.level, tree.freeBlocks)
	}
	tree = reopenGetTestTree(t, tree)
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		assertGetResult(t, tree, []byte(key), value, true)
	}
}

func assertDeletedRecordSet(t *testing.T, tree *BpTree, records map[string][]byte) {
	t.Helper()
	assertBalancedDeleteTree(t, tree)
	for i := 0; i < 256; i++ {
		key := fmt.Sprintf("%03d", i)
		value, found := records[key]
		assertGetResult(t, tree, []byte(key), value, found)
	}
	for key, value := range records {
		assertGetResult(t, tree, []byte(key), value, true)
	}

	leftmostId := tree.root
	for {
		n, err := tree.readAndDecodeNode(leftmostId)
		if err != nil {
			t.Fatal(err)
		}
		internal, isInternal := n.(*internalNode)
		if !isInternal {
			break
		}
		leftmostId = internal.firstChild
	}

	var keys []string
	seen := make(map[pageId]bool)
	previousId := invalidPageId
	for id := leftmostId; id != invalidPageId; {
		if seen[id] {
			t.Fatalf("cycle in leaf chain at %d", id)
		}
		seen[id] = true
		n, err := tree.readAndDecodeNode(id)
		if err != nil {
			t.Fatal(err)
		}
		leaf := n.(*leafNode)
		if leaf.prev != previousId {
			t.Fatalf("leaf %d prev = %d, want %d", id, leaf.prev, previousId)
		}
		for _, cell := range leaf.cells {
			keys = append(keys, string(cell.key))
			if !bytes.Equal(cell.value, records[string(cell.key)]) {
				t.Fatalf("leaf %d contains unexpected value for %q", id, cell.key)
			}
		}
		previousId, id = id, leaf.next
	}
	wantKeys := make([]string, 0, len(records))
	for key := range records {
		wantKeys = append(wantKeys, key)
	}
	slices.Sort(wantKeys)
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("leaf-chain keys = %v, want %v", keys, wantKeys)
	}
	for _, id := range tree.freeBlocks {
		if seen[id] {
			t.Fatalf("freed page %d remains in leaf chain", id)
		}
	}
}

func TestDeleteMergeShuffledAndReopen(t *testing.T) {
	tree := newGetTestTree(t, 0, 1, nil)
	records := make(map[string][]byte)
	for i := 0; i < 256; i++ {
		key := fmt.Sprintf("%03d", i)
		value := []byte("value:" + key)
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatal(err)
		}
		records[key] = value
	}
	order := rand.New(rand.NewSource(42)).Perm(256)
	for i, index := range order {
		key := fmt.Sprintf("%03d", index)
		if err := tree.Delete([]byte(key)); err != nil {
			t.Fatalf("Delete(%q): %v", key, err)
		}
		delete(records, key)
		if i%16 == 0 {
			assertDeletedRecordSet(t, tree, records)
		}
		if i == 127 {
			tree = reopenGetTestTree(t, tree)
		}
	}
	tree = reopenGetTestTree(t, tree)
	assertDeletedRecordSet(t, tree, records)
	for i := 0; i < 64; i++ {
		key := fmt.Sprintf("new:%03d", i)
		value := []byte("value:" + key)
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatal(err)
		}
		records[key] = value
	}
	tree = reopenGetTestTree(t, tree)
	assertDeletedRecordSet(t, tree, records)
}

func TestDeleteMergeReadErrorPreservesTree(t *testing.T) {
	tree := newThreeLevelGetTree(t)
	if err := tree.Delete([]byte("s")); err != nil {
		t.Fatal(err)
	}
	if err := tree.pager.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	delete(tree.pager.blocks, 2)
	before := make(map[pageId][]byte, len(tree.pager.blocks))
	for id, block := range tree.pager.blocks {
		before[id] = bytes.Clone(block.data)
	}
	if err := tree.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tree.Delete([]byte("mole")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("merge read error = %v, want os.ErrClosed", err)
	}
	for id, data := range before {
		if !bytes.Equal(data, tree.pager.blocks[id].data) {
			t.Fatalf("failed merge changed cached page %d", id)
		}
	}
	if tree.root != 6 || tree.level != 3 || len(tree.freeBlocks) != 0 {
		t.Fatal("failed merge changed tree metadata")
	}
	assertGetResult(t, tree, []byte("mole"), []byte("mole-value"), true)
}

func TestMergeEncodingErrorDoesNotPublishFreedPages(t *testing.T) {
	tree := newDeleteBorrowTestTree(t, [][]string{{"a", "b"}, {"c", "d"}})
	leafId, childIndex, parent, leaf, err := tree.findLeafWithParent([]byte("d"))
	if err != nil {
		t.Fatal(err)
	}
	if err := leaf.removeKey([]byte("d")); err != nil {
		t.Fatal(err)
	}
	operation := &treeOperation{
		tree: tree, root: tree.root, level: tree.level, pageCount: tree.pageCount,
		pendingNodes: map[pageId]node{leafId: leaf, leaf.parent: parent},
	}
	merged, err := operation.mergeLeaf(leaf, parent, childIndex)
	if err != nil || !merged {
		t.Fatalf("merge = (%t, %v), want true", merged, err)
	}
	if err := operation.shrinkRoot(); err != nil {
		t.Fatal(err)
	}
	operation.pendingNodes[99] = &leafNode{cells: []leafCell{{value: make([]byte, tree.blockSize)}}}
	before := make(map[pageId][]byte, len(tree.pager.blocks))
	for id, block := range tree.pager.blocks {
		before[id] = bytes.Clone(block.data)
	}
	if err := operation.applyOperationToTree(); !errors.Is(err, ErrNodeTooLarge) {
		t.Fatalf("encoding error = %v, want ErrNodeTooLarge", err)
	}
	for id, data := range before {
		if !bytes.Equal(data, tree.pager.blocks[id].data) {
			t.Fatalf("failed encoding changed page %d", id)
		}
	}
	if tree.root != 2 || tree.level != 2 || tree.pageCount != 3 || len(tree.freeBlocks) != 0 {
		t.Fatal("failed encoding published root/level/freelist changes")
	}
	assertGetResult(t, tree, []byte("d"), []byte("v"), true)
}
