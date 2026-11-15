// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func newDeleteBorrowTestTree(t *testing.T, keys [][]string) *BpTree {
	t.Helper()
	rootId := pageId(len(keys))
	parent := &internalNode{parent: invalidPageId, firstChild: 0}
	pages := map[pageId]node{rootId: parent}
	for i, leafKeys := range keys {
		leaf := &leafNode{parent: rootId, prev: invalidPageId, next: invalidPageId}
		if i > 0 {
			leaf.prev = pageId(i - 1)
			parent.cells = append(parent.cells, internalCell{key: []byte(leafKeys[0]), rightChild: pageId(i)})
		}
		if i+1 < len(keys) {
			leaf.next = pageId(i + 1)
		}
		for _, key := range leafKeys {
			leaf.cells = append(leaf.cells, leafCell{key: []byte(key), value: []byte("v")})
		}
		pages[pageId(i)] = leaf
	}
	return newGetTestTree(t, rootId, 2, pages)
}

func assertDeleteBorrowLayout(t *testing.T, tree *BpTree, keys [][]string, separators []string) {
	t.Helper()
	rootId := pageId(len(keys))
	if tree.root != rootId || tree.level != 2 || tree.pageCount != uint64(len(keys)+1) || len(tree.freeBlocks) != 0 {
		t.Fatalf("unexpected root/level/count/free = %d/%d/%d/%v", tree.root, tree.level, tree.pageCount, tree.freeBlocks)
	}
	wantParent := &internalNode{parent: invalidPageId, firstChild: 0}
	for i, separator := range separators {
		wantParent.cells = append(wantParent.cells, internalCell{key: []byte(separator), rightChild: pageId(i + 1)})
	}
	decoded, err := tree.readAndDecodeNode(rootId)
	if err != nil {
		t.Fatal(err)
	}
	parent, ok := decoded.(*internalNode)
	if !ok {
		t.Fatalf("root is %T, want internal node", decoded)
	}
	assertInternalNodeEqual(t, parent, wantParent)
	for i, leafKeys := range keys {
		decoded, err := tree.readAndDecodeNode(pageId(i))
		if err != nil {
			t.Fatal(err)
		}
		leaf, ok := decoded.(*leafNode)
		if !ok {
			t.Fatalf("page %d is %T, want leaf", i, decoded)
		}
		want := &leafNode{parent: rootId, prev: invalidPageId, next: invalidPageId}
		if i > 0 {
			want.prev = pageId(i - 1)
		}
		if i+1 < len(keys) {
			want.next = pageId(i + 1)
		}
		for _, key := range leafKeys {
			want.cells = append(want.cells, leafCell{key: []byte(key), value: []byte("v")})
			assertGetResult(t, tree, []byte(key), []byte("v"), true)
		}
		assertLeafNodeEqual(t, leaf, want)
	}
}

func TestDeleteLeafBorrowing(t *testing.T) {
	for _, test := range []struct {
		name           string
		leaves         [][]string
		key            string
		wantLeaves     [][]string
		wantSeparators []string
	}{
		{
			name:   "borrow right for first child",
			leaves: [][]string{{"a", "b"}, {"c", "d", "e"}}, key: "a",
			wantLeaves: [][]string{{"b", "c"}, {"d", "e"}}, wantSeparators: []string{"d"},
		},
		{
			name:   "borrow left for second child",
			leaves: [][]string{{"a", "b", "c"}, {"d", "e"}}, key: "e",
			wantLeaves: [][]string{{"a", "b"}, {"c", "d"}}, wantSeparators: []string{"c"},
		},
		{
			name:   "prefer left when both siblings can lend",
			leaves: [][]string{{"a", "b", "c"}, {"d", "e"}, {"f", "g", "h"}}, key: "e",
			wantLeaves: [][]string{{"a", "b"}, {"c", "d"}, {"f", "g", "h"}}, wantSeparators: []string{"c", "f"},
		},
		{
			name:   "borrow right when left cannot lend",
			leaves: [][]string{{"a", "b"}, {"c", "d"}, {"e", "f", "g"}}, key: "d",
			wantLeaves: [][]string{{"a", "b"}, {"c", "e"}, {"f", "g"}}, wantSeparators: []string{"c", "f"},
		},
		{
			name:   "borrow left for last child beyond second position",
			leaves: [][]string{{"a", "b"}, {"c", "d", "e"}, {"f", "g"}}, key: "g",
			wantLeaves: [][]string{{"a", "b"}, {"c", "d"}, {"e", "f"}}, wantSeparators: []string{"c", "e"},
		},
		{
			name:   "two remaining records need no borrowing",
			leaves: [][]string{{"a", "b", "c"}, {"d", "e", "f"}}, key: "a",
			wantLeaves: [][]string{{"b", "c"}, {"d", "e", "f"}}, wantSeparators: []string{"d"},
		},
		{
			name:   "deleted minimum remains valid routing fence",
			leaves: [][]string{{"a", "b"}, {"c", "d", "e"}}, key: "c",
			wantLeaves: [][]string{{"a", "b"}, {"d", "e"}}, wantSeparators: []string{"c"},
		},
		{
			name:   "empty leaf borrows two from left",
			leaves: [][]string{{"a", "b", "c", "d"}, {"e"}}, key: "e",
			wantLeaves: [][]string{{"a", "b"}, {"c", "d"}}, wantSeparators: []string{"c"},
		},
		{
			name:   "empty leaf borrows two from right",
			leaves: [][]string{{"a"}, {"b", "c", "d", "e"}}, key: "a",
			wantLeaves: [][]string{{"b", "c"}, {"d", "e"}}, wantSeparators: []string{"d"},
		},
		{
			name:   "binary keys",
			leaves: [][]string{{"\x00", "\x01"}, {"\x80", "\xfe", "\xff"}}, key: "\x01",
			wantLeaves: [][]string{{"\x00", "\x80"}, {"\xfe", "\xff"}}, wantSeparators: []string{"\xfe"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := newDeleteBorrowTestTree(t, test.leaves)
			if err := tree.Delete([]byte(test.key)); err != nil {
				t.Fatal(err)
			}
			assertDeleteBorrowLayout(t, tree, test.wantLeaves, test.wantSeparators)
			assertGetResult(t, tree, []byte(test.key), nil, false)
			tree = reopenGetTestTree(t, tree)
			assertDeleteBorrowLayout(t, tree, test.wantLeaves, test.wantSeparators)
			assertGetResult(t, tree, []byte(test.key), nil, false)
		})
	}
}

func TestBorrowForLeafReportsResult(t *testing.T) {
	for _, test := range []struct {
		name     string
		leaves   [][]string
		key      string
		borrowed bool
	}{
		{name: "left sibling lends", leaves: [][]string{{"a", "b", "c"}, {"d", "e"}}, key: "e", borrowed: true},
		{name: "right sibling lends", leaves: [][]string{{"a", "b"}, {"c", "d", "e"}}, key: "a", borrowed: true},
		{name: "neither sibling can lend", leaves: [][]string{{"a", "b"}, {"c", "d"}}, key: "b", borrowed: false},
		{name: "no siblings", leaves: [][]string{{"a", "b"}}, key: "b", borrowed: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := newDeleteBorrowTestTree(t, test.leaves)
			leafId, childIndex, parent, leaf, err := tree.findLeafWithParent([]byte(test.key))
			if err != nil {
				t.Fatal(err)
			}
			if err := leaf.removeKey([]byte(test.key)); err != nil {
				t.Fatal(err)
			}
			operation := &treeOperation{
				tree: tree,
				pendingNodes: map[pageId]node{
					leafId:      leaf,
					leaf.parent: parent,
				},
			}
			borrowed, err := operation.borrowForLeaf(leaf, parent, childIndex)
			if err != nil {
				t.Fatal(err)
			}
			if borrowed != test.borrowed {
				t.Fatalf("borrowed = %t, want %t", borrowed, test.borrowed)
			}
		})
	}
}

func TestDeleteRootLeafAndMissingKey(t *testing.T) {
	tree := newGetTestTree(t, 0, 1, nil)
	if err := tree.Delete([]byte("missing")); !errors.Is(err, ErrKeyDoesntExist) {
		t.Fatalf("missing-key error = %v, want ErrKeyDoesntExist", err)
	}
	keys := [][]byte{nil, {0}, []byte("a"), {255}}
	for _, key := range keys {
		if err := tree.Put(key, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range keys {
		if err := tree.Delete(key); err != nil {
			t.Fatal(err)
		}
		assertGetResult(t, tree, key, nil, false)
	}
	tree = reopenGetTestTree(t, tree)
	if tree.root != 0 || tree.level != 1 || tree.pageCount != 1 {
		t.Fatalf("empty tree root/level/count = %d/%d/%d", tree.root, tree.level, tree.pageCount)
	}
	for _, key := range keys {
		assertGetResult(t, tree, key, nil, false)
	}
	if err := tree.Delete(nil); !errors.Is(err, ErrKeyDoesntExist) {
		t.Fatalf("repeated-delete error = %v, want ErrKeyDoesntExist", err)
	}
}

func TestDeleteDoesNotBorrowAcrossParents(t *testing.T) {
	tree := newThreeLevelGetTree(t)
	before := bytes.Clone(tree.pager.blocks[1].data)
	if err := tree.Delete([]byte("tiger")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, tree.pager.blocks[1].data) {
		t.Fatal("borrowed from leaf-chain neighbor belonging to another parent")
	}
	decoded, err := tree.readAndDecodeNode(2)
	if err != nil {
		t.Fatal(err)
	}
	leaf := decoded.(*leafNode)
	wantKeys := []string{"t", "z", "zebra"}
	if len(leaf.cells) != len(wantKeys) {
		t.Fatalf("leaf cells = %v, want %v", leaf.cells, wantKeys)
	}
	for i, key := range wantKeys {
		if string(leaf.cells[i].key) != key {
			t.Fatalf("leaf key %d = %q, want %q", i, leaf.cells[i].key, key)
		}
	}
	assertGetResult(t, tree, []byte("tiger"), nil, false)
	for _, key := range []string{"ant", "bee", "m", "mole", "s", "t", "z", "zebra"} {
		assertGetResult(t, tree, []byte(key), []byte(key+"-value"), true)
	}
}

func TestDeleteBorrowReadErrorPreservesLeaf(t *testing.T) {
	tree := newDeleteBorrowTestTree(t, [][]string{{"a", "b", "c"}, {"d", "e"}})
	before := bytes.Clone(tree.pager.blocks[1].data)
	if err := tree.pager.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	delete(tree.pager.blocks, 0)
	if err := tree.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tree.Delete([]byte("e")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("borrow read error = %v, want os.ErrClosed", err)
	}
	if !bytes.Equal(before, tree.pager.blocks[1].data) {
		t.Fatal("failed borrowing changed cached leaf")
	}
	assertGetResult(t, tree, []byte("e"), []byte("v"), true)
}

func TestDeleteBorrowEncodingErrorPreservesPages(t *testing.T) {
	longKey := func(prefix string) string { return prefix + strings.Repeat("x", 42) }
	tree := newDeleteBorrowTestTree(t, [][]string{
		{"a0", "a1", longKey("a")},
		{"b", "b1"},
		{longKey("c"), "c" + strings.Repeat("y", 42)},
		{"d", "d1"},
		{longKey("e"), "e" + strings.Repeat("y", 42)},
		{"f", "f1"},
		{longKey("g"), "g" + strings.Repeat("y", 42)},
	})
	before := make(map[pageId][]byte, len(tree.pager.blocks))
	for id, block := range tree.pager.blocks {
		before[id] = bytes.Clone(block.data)
	}
	if err := tree.Delete([]byte("b1")); !errors.Is(err, ErrNodeTooLarge) {
		t.Fatalf("borrow encoding error = %v, want ErrNodeTooLarge", err)
	}
	for id, data := range before {
		if !bytes.Equal(data, tree.pager.blocks[id].data) {
			t.Fatalf("failed encoding changed page %d", id)
		}
	}
	assertGetResult(t, tree, []byte("b1"), []byte("v"), true)
}
