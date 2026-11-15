// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func newGetTestTree(t *testing.T, root pageId, level uint32, pages map[pageId]node) *BpTree {
	t.Helper()
	tree, err := Create(filepath.Join(t.TempDir(), "tree.db"), 256)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, tree.file)
	for id, n := range pages {
		if err := tree.pager.storeBlock(id, mustEncodeNode(t, n, tree.blockSize)); err != nil {
			t.Fatal(err)
		}
		if uint64(id)+1 > tree.pageCount {
			tree.pageCount = uint64(id) + 1
		}
	}
	tree.root = root
	tree.level = level
	return tree
}

func reopenGetTestTree(t *testing.T, tree *BpTree) *BpTree {
	t.Helper()
	path := tree.file.Name()
	if err := tree.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, reopened.file)
	return reopened
}

func assertGetResult(t *testing.T, tree *BpTree, key, wantValue []byte, wantFound bool) {
	t.Helper()
	value, found, err := tree.Get(key)
	if err != nil {
		t.Fatalf("Get(%x): %v", key, err)
	}
	if found != wantFound || !bytes.Equal(value, wantValue) {
		t.Fatalf("Get(%x) = (%x, %t), want (%x, %t)", key, value, found, wantValue, wantFound)
	}
	if !found && value != nil {
		t.Fatalf("Get(%x) returned a non-nil value for missing key", key)
	}
}

func newTwoLevelGetTree(t *testing.T) *BpTree {
	t.Helper()
	return newGetTestTree(t, 4, 2, map[pageId]node{
		0: &leafNode{
			parent: 4, prev: invalidPageId, next: 1,
			cells: []leafCell{
				{key: []byte("ant"), value: []byte("ant-value")},
				{key: []byte("bee"), value: []byte("bee-value")},
			},
		},
		1: &leafNode{
			parent: 4, prev: 0, next: 2,
			cells: []leafCell{
				{key: []byte("m"), value: []byte("m-value")},
				{key: []byte("mole"), value: []byte("mole-value")},
				{key: []byte("s"), value: []byte("s-value")},
			},
		},
		2: &leafNode{
			parent: 4, prev: 1, next: invalidPageId,
			cells: []leafCell{
				{key: []byte("t"), value: []byte("t-value")},
				{key: []byte("tiger"), value: []byte("tiger-value")},
				{key: []byte("z"), value: []byte("z-value")},
				{key: []byte("zebra"), value: []byte("zebra-value")},
			},
		},
		4: &internalNode{
			parent: invalidPageId, firstChild: 0,
			cells: []internalCell{
				{key: []byte("m"), rightChild: 1},
				{key: []byte("t"), rightChild: 2},
			},
		},
	})
}

func newThreeLevelGetTree(t *testing.T) *BpTree {
	t.Helper()
	// Root 6 -> internal nodes 4/5 -> leaves 0/1/2/3.
	return newGetTestTree(t, 6, 3, map[pageId]node{
		0: &leafNode{
			parent: 4, prev: invalidPageId, next: 1,
			cells: []leafCell{
				{key: []byte("ant"), value: []byte("ant-value")},
				{key: []byte("bee"), value: []byte("bee-value")},
			},
		},
		1: &leafNode{
			parent: 4, prev: 0, next: 2,
			cells: []leafCell{
				{key: []byte("m"), value: []byte("m-value")},
				{key: []byte("mole"), value: []byte("mole-value")},
				{key: []byte("s"), value: []byte("s-value")},
			},
		},
		2: &leafNode{
			parent: 5, prev: 1, next: 3,
			cells: []leafCell{
				{key: []byte("t"), value: []byte("t-value")},
				{key: []byte("tiger"), value: []byte("tiger-value")},
			},
		},
		3: &leafNode{
			parent: 5, prev: 2, next: invalidPageId,
			cells: []leafCell{
				{key: []byte("z"), value: []byte("z-value")},
				{key: []byte("zebra"), value: []byte("zebra-value")},
			},
		},
		4: &internalNode{
			parent: 6, firstChild: 0,
			cells: []internalCell{{key: []byte("m"), rightChild: 1}},
		},
		5: &internalNode{
			parent: 6, firstChild: 2,
			cells: []internalCell{{key: []byte("z"), rightChild: 3}},
		},
		6: &internalNode{
			parent: invalidPageId, firstChild: 4,
			cells: []internalCell{{key: []byte("t"), rightChild: 5}},
		},
	})
}

func TestGetEmptyTree(t *testing.T) {
	t.Parallel()
	tree := newGetTestTree(t, 0, 1, nil)
	for _, key := range [][]byte{nil, {}, []byte("missing")} {
		assertGetResult(t, tree, key, nil, false)
	}
	tree = reopenGetTestTree(t, tree)
	for _, key := range [][]byte{nil, {}, []byte("missing")} {
		assertGetResult(t, tree, key, nil, false)
	}
}

func TestGetRootLeaf(t *testing.T) {
	t.Parallel()
	tree := newGetTestTree(t, 0, 1, map[pageId]node{
		0: &leafNode{
			parent: invalidPageId, prev: invalidPageId, next: invalidPageId,
			cells: []leafCell{
				{key: []byte("ant"), value: []byte("first")},
				{key: []byte("cat"), value: nil},
				{key: []byte("dog"), value: []byte{}},
				{key: []byte("mole"), value: []byte{0, 128, 255}},
			},
		},
	})
	for _, test := range []struct {
		name  string
		key   []byte
		value []byte
		found bool
	}{
		{name: "first key", key: []byte("ant"), value: []byte("first"), found: true},
		{name: "nil value", key: []byte("cat"), found: true},
		{name: "empty value", key: []byte("dog"), value: []byte{}, found: true},
		{name: "last key and binary value", key: []byte("mole"), value: []byte{0, 128, 255}, found: true},
		{name: "before first key", key: []byte("a")},
		{name: "between keys", key: []byte("bee")},
		{name: "after last key", key: []byte("zebra")},
		{name: "key prefix", key: []byte("an")},
		{name: "longer key with matching prefix", key: []byte("antler")},
		{name: "nil key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertGetResult(t, tree, test.key, test.value, test.found)
		})
	}
}

func TestGetBinaryKeys(t *testing.T) {
	t.Parallel()
	tree := newGetTestTree(t, 2, 2, map[pageId]node{
		0: &leafNode{
			parent: 2, prev: invalidPageId, next: 1,
			cells: []leafCell{
				{key: []byte{}, value: []byte("empty")},
				{key: []byte{0}, value: []byte("zero")},
				{key: []byte{0, 255}, value: []byte("prefix")},
			},
		},
		1: &leafNode{
			parent: 2, prev: 0, next: invalidPageId,
			cells: []leafCell{
				{key: []byte{128}, value: []byte("high")},
				{key: []byte{255}, value: []byte("maximum")},
			},
		},
		2: &internalNode{
			parent: invalidPageId, firstChild: 0,
			cells: []internalCell{{key: []byte{128}, rightChild: 1}},
		},
	})
	tree = reopenGetTestTree(t, tree)
	for _, test := range []struct {
		name  string
		key   []byte
		value []byte
		found bool
	}{
		{name: "empty key", key: []byte{}, value: []byte("empty"), found: true},
		{name: "nil key matches empty key", value: []byte("empty"), found: true},
		{name: "zero byte", key: []byte{0}, value: []byte("zero"), found: true},
		{name: "shared prefix", key: []byte{0, 255}, value: []byte("prefix"), found: true},
		{name: "gap sharing prefix", key: []byte{0, 1}},
		{name: "high byte", key: []byte{128}, value: []byte("high"), found: true},
		{name: "maximum byte", key: []byte{255}, value: []byte("maximum"), found: true},
		{name: "beyond maximum-byte key", key: []byte{255, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertGetResult(t, tree, test.key, test.value, test.found)
		})
	}
}

func TestGetAcrossInternalNodesAndReopen(t *testing.T) {
	t.Parallel()
	for _, shape := range []struct {
		name  string
		build func(*testing.T) *BpTree
	}{
		{name: "two levels", build: newTwoLevelGetTree},
		{name: "three levels", build: newThreeLevelGetTree},
	} {
		for _, source := range []string{"cached", "reopened"} {
			t.Run(shape.name+"/"+source, func(t *testing.T) {
				tree := shape.build(t)
				if source == "reopened" {
					tree = reopenGetTestTree(t, tree)
				}
				for _, key := range []string{"ant", "bee", "m", "mole", "s", "t", "tiger", "z", "zebra"} {
					t.Run(key, func(t *testing.T) {
						assertGetResult(t, tree, []byte(key), []byte(key+"-value"), true)
					})
				}
				for _, key := range []string{"", "a", "cat", "l", "n", "ti", "zz"} {
					t.Run("missing_"+key, func(t *testing.T) {
						assertGetResult(t, tree, []byte(key), nil, false)
					})
				}
			})
		}
	}
}

func TestGetRepeatedLookupsUseCleanCachedPath(t *testing.T) {
	t.Parallel()
	tree := reopenGetTestTree(t, newThreeLevelGetTree(t))
	if len(tree.pager.blocks) != 0 {
		t.Fatal("reopened tree unexpectedly has cached pages")
	}
	for range uint32(3) {
		assertGetResult(t, tree, []byte("tiger"), []byte("tiger-value"), true)
		if len(tree.pager.blocks) != 3 {
			t.Fatalf("cached page count = %d, want one page per level", len(tree.pager.blocks))
		}
		for _, id := range []pageId{6, 5, 2} {
			block, ok := tree.pager.blocks[id]
			if !ok || block.modified {
				t.Errorf("path page %d: cached = %t, modified = %t; want cached and clean", id, ok, block.modified)
			}
		}
	}
}

func TestGetReturnedValueDoesNotChangeStoredData(t *testing.T) {
	t.Parallel()
	tree := newThreeLevelGetTree(t)
	value, found, err := tree.Get([]byte("tiger"))
	if err != nil || !found || len(value) == 0 {
		t.Fatalf("Get = (%x, %t, %v), want a nonempty value", value, found, err)
	}
	value[0] ^= 255
	assertGetResult(t, tree, []byte("tiger"), []byte("tiger-value"), true)
	tree = reopenGetTestTree(t, tree)
	assertGetResult(t, tree, []byte("tiger"), []byte("tiger-value"), true)
}

func TestGetReadErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		change func(*testing.T, *BpTree)
		want   error
	}{
		{
			name: "closed file with uncached root", want: os.ErrClosed,
			change: func(t *testing.T, tree *BpTree) {
				t.Helper()
				if err := tree.file.Close(); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing root page", want: io.EOF,
			change: func(t *testing.T, tree *BpTree) {
				t.Helper()
				if err := tree.file.Truncate(0); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "partial root page", want: io.EOF,
			change: func(t *testing.T, tree *BpTree) {
				t.Helper()
				rootOffset, err := tree.pager.pageOffset(tree.root)
				if err != nil {
					t.Fatal(err)
				}
				if err := tree.file.Truncate(rootOffset + int64(tree.blockSize)/2); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing descendant page", want: io.EOF,
			change: func(t *testing.T, tree *BpTree) {
				t.Helper()
				missingChild := &internalNode{parent: 6, firstChild: 99}
				if err := tree.pager.storeBlock(4, mustEncodeNode(t, missingChild, tree.blockSize)); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := reopenGetTestTree(t, newThreeLevelGetTree(t))
			test.change(t, tree)
			value, found, err := tree.Get([]byte("ant"))
			if !errors.Is(err, test.want) || found || value != nil {
				t.Fatalf("Get = (%x, %t, %v), want (nil, false, %v)", value, found, err, test.want)
			}
		})
	}
}

func TestGetDecodeErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		target pageId
		mutate func([]byte)
		want   error
	}{
		{
			name: "unknown root kind", target: 6, want: ErrInvalidNodeKind,
			mutate: func(page []byte) { page[0] = 255 },
		},
		{
			name: "invalid root cell count", target: 6, want: ErrInvalidCellCount,
			mutate: func(page []byte) { binary.LittleEndian.PutUint32(page[1:5], math.MaxUint32) },
		},
		{
			name: "invalid intermediate child ID", target: 4, want: ErrInvalidPageId,
			mutate: func(page []byte) { binary.LittleEndian.PutUint64(page[13:21], uint64(invalidPageId)) },
		},
		{
			name: "unknown leaf kind", target: 0, want: ErrInvalidNodeKind,
			mutate: func(page []byte) { page[0] = 255 },
		},
	} {
		for _, source := range []string{"cached", "reopened"} {
			t.Run(test.name+"/"+source, func(t *testing.T) {
				tree := newThreeLevelGetTree(t)
				page, err := tree.pager.readBlock(test.target)
				if err != nil {
					t.Fatal(err)
				}
				corrupted := bytes.Clone(page)
				test.mutate(corrupted)
				if err := tree.pager.storeBlock(test.target, corrupted); err != nil {
					t.Fatal(err)
				}
				if source == "reopened" {
					tree = reopenGetTestTree(t, tree)
				}
				value, found, err := tree.Get([]byte("ant"))
				if !errors.Is(err, test.want) || found || value != nil {
					t.Fatalf("Get = (%x, %t, %v), want (nil, false, %v)", value, found, err, test.want)
				}
			})
		}
	}
}

func TestGetDoesNotModifyFiles(t *testing.T) {
	t.Parallel()
	tree := reopenGetTestTree(t, newThreeLevelGetTree(t))
	snapshots := make(map[string][]byte)
	for _, path := range []string{tree.file.Name(), tree.file.Name() + bootFileSuffix} {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		snapshots[path] = contents
	}
	assertGetResult(t, tree, []byte("ant"), []byte("ant-value"), true)
	assertGetResult(t, tree, []byte("tiger"), []byte("tiger-value"), true)
	assertGetResult(t, tree, []byte("missing"), nil, false)
	for path, before := range snapshots {
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, before) {
			t.Errorf("Get changed %s", filepath.Base(path))
		}
	}
}
