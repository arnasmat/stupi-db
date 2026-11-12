// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func encodedSplitPageBytes(t *testing.T, n node, blockSize uint32) int64 {
	t.Helper()
	var headerBytes int64
	var cellCount int
	switch n := n.(type) {
	case *leafNode:
		headerBytes = leafNodeHeaderSize
		cellCount = len(n.cells)
	case *internalNode:
		headerBytes = internalNodeHeaderSize
		cellCount = len(n.cells)
	default:
		t.Fatal("expected leaf or internal node")
	}
	encoded := mustEncodeNode(t, n, blockSize)
	if cellCount == 0 {
		return headerBytes
	}
	slotDirectoryBytes := int64(cellCount) * slotSize
	lastSlotOffset := headerBytes + slotDirectoryBytes - slotSize
	firstCellOffset := binary.LittleEndian.Uint32(encoded[lastSlotOffset : lastSlotOffset+slotSize])
	return headerBytes + slotDirectoryBytes + int64(blockSize) - int64(firstCellOffset)
}

func TestLeafByteSplitBalancesUnevenValues(t *testing.T) {
	for _, heavyFirst := range []bool{true, false} {
		leaf := &leafNode{parent: 7, prev: 8, next: 9}
		for i := 0; i < 12; i++ {
			cell := leafCell{key: []byte{byte('a' + i)}}
			if heavyFirst && i < 4 || !heavyFirst && i >= 8 {
				cell.value = bytes.Repeat([]byte("v"), 107)
			}
			leaf.cells = append(leaf.cells, cell)
		}
		split, err := leaf.split()
		if err != nil {
			t.Fatal(err)
		}
		wantLeftCount := 3
		wantLeftBytes, wantRightBytes := int64(389), int64(253)
		if !heavyFirst {
			wantLeftCount = 10
			wantLeftBytes, wantRightBytes = 373, 269
		}
		if len(leaf.cells) != wantLeftCount || len(split.rightCells) != 12-wantLeftCount {
			t.Fatalf("heavyFirst=%t: left/right = %d/%d", heavyFirst, len(leaf.cells), len(split.rightCells))
		}
		if !bytes.Equal(split.separator, split.rightCells[0].key) {
			t.Fatal("leaf separator is not first right key")
		}
		if leaf.parent != 7 || leaf.prev != 8 || leaf.next != 9 {
			t.Fatal("split changed page links")
		}
		right := &leafNode{cells: split.rightCells}
		leftBytes := encodedSplitPageBytes(t, leaf, 512)
		rightBytes := encodedSplitPageBytes(t, right, 512)
		if leftBytes != wantLeftBytes || rightBytes != wantRightBytes {
			t.Fatalf("occupied bytes: left=%d right=%d, want %d/%d", leftBytes, rightBytes, wantLeftBytes, wantRightBytes)
		}
	}
}

func TestInternalByteSplitBalancesUnevenKeys(t *testing.T) {
	for _, heavyFirst := range []bool{true, false} {
		internal := &internalNode{parent: 7, firstChild: 0}
		for i := 0; i < 12; i++ {
			key := []byte{byte('a' + i)}
			if heavyFirst && i < 4 || !heavyFirst && i >= 8 {
				key = bytes.Repeat(key, 100)
			}
			internal.cells = append(internal.cells, internalCell{key: key, rightChild: pageId(i + 1)})
		}
		original := slices.Clone(internal.cells)
		split, err := internal.split()
		if err != nil {
			t.Fatal(err)
		}
		wantLeftCount := 2
		wantLeftBytes, wantRightBytes := int64(253), int64(273)
		if !heavyFirst {
			wantLeftCount = 9
			wantLeftBytes, wantRightBytes = 273, 253
		}
		if len(internal.cells) != wantLeftCount || len(split.rightCells) != 11-wantLeftCount {
			t.Fatalf("heavyFirst=%t: left/right = %d/%d", heavyFirst, len(internal.cells), len(split.rightCells))
		}
		if !bytes.Equal(split.separator, original[wantLeftCount].key) || split.rightFirstChild != original[wantLeftCount].rightChild {
			t.Fatal("wrong promoted key or right first child")
		}
		if internal.parent != 7 || internal.firstChild != 0 {
			t.Fatal("split changed left metadata")
		}
		right := &internalNode{firstChild: split.rightFirstChild, cells: split.rightCells}
		leftBytes := encodedSplitPageBytes(t, internal, 512)
		rightBytes := encodedSplitPageBytes(t, right, 512)
		if leftBytes != wantLeftBytes || rightBytes != wantRightBytes {
			t.Fatalf("occupied bytes: left=%d right=%d, want %d/%d", leftBytes, rightBytes, wantLeftBytes, wantRightBytes)
		}
	}
}

func TestByteSplitsCrossHalfOfEncodedBytes(t *testing.T) {
	const maxLeafCellBytes = (512 - leafNodeHeaderSize) / 4
	random := rand.New(rand.NewSource(42))
	for attempt := 0; attempt < 200; attempt++ {
		leaf := &leafNode{}
		var totalLeafBytes int64
		for i := 0; ; i++ {
			key := bytes.Repeat([]byte{byte(i + 1)}, 1+random.Intn(30))
			maxValueBytes := int(maxLeafCellBytes-slotSize-leafCellMetadataSize) - len(key)
			valueLength := random.Intn(maxValueBytes + 1)
			cell := leafCell{key: key, value: make([]byte, valueLength)}
			leaf.cells = append(leaf.cells, cell)
			totalLeafBytes += encodedSplitPageBytes(t, &leafNode{cells: []leafCell{cell}}, 512) - leafNodeHeaderSize
			if errors.Is(leaf.checkPageCapacity(512), ErrNodeTooLarge) {
				break
			}
		}
		originalLeaf := slices.Clone(leaf.cells)
		leafSplit, err := leaf.split()
		if err != nil {
			t.Fatal(err)
		}
		if len(leaf.cells) < minLeafRecords || len(leafSplit.rightCells) < minLeafRecords {
			t.Fatal("leaf split violated minimum record counts")
		}
		rightLeaf := &leafNode{cells: leafSplit.rightCells}
		leftLeafBytes := encodedSplitPageBytes(t, leaf, 512) - leafNodeHeaderSize
		encodedSplitPageBytes(t, rightLeaf, 512)
		lastLeftCell := &leafNode{cells: leaf.cells[len(leaf.cells)-1:]}
		lastLeftCellBytes := encodedSplitPageBytes(t, lastLeftCell, 512) - leafNodeHeaderSize
		if leftLeafBytes <= totalLeafBytes/2 || leftLeafBytes-lastLeftCellBytes > totalLeafBytes/2 {
			t.Fatal("last left record does not contain middle byte")
		}
		if !reflect.DeepEqual(slices.Concat(leaf.cells, leafSplit.rightCells), originalLeaf) {
			t.Fatal("leaf split lost or reordered records")
		}

		internal := &internalNode{firstChild: 0}
		var totalInternalBytes int64
		for i := 0; ; i++ {
			key := bytes.Repeat([]byte{byte(i + 1)}, 1+random.Intn(100))
			cell := internalCell{key: key, rightChild: pageId(i + 1)}
			internal.cells = append(internal.cells, cell)
			single := &internalNode{firstChild: 0, cells: []internalCell{cell}}
			totalInternalBytes += encodedSplitPageBytes(t, single, 512) - internalNodeHeaderSize
			if errors.Is(internal.checkPageCapacity(512), ErrNodeTooLarge) {
				break
			}
		}
		originalInternal := slices.Clone(internal.cells)
		internalSplit, err := internal.split()
		if err != nil {
			t.Fatal(err)
		}
		if len(internal.cells) < minInternalSeparators || len(internalSplit.rightCells) < minInternalSeparators {
			t.Fatal("internal split violated minimum separator counts")
		}
		rightInternal := &internalNode{firstChild: internalSplit.rightFirstChild, cells: internalSplit.rightCells}
		leftInternalBytes := encodedSplitPageBytes(t, internal, 512) - internalNodeHeaderSize
		encodedSplitPageBytes(t, rightInternal, 512)
		promoted := internalCell{key: internalSplit.separator, rightChild: internalSplit.rightFirstChild}
		single := &internalNode{firstChild: 0, cells: []internalCell{promoted}}
		promotedBytes := encodedSplitPageBytes(t, single, 512) - internalNodeHeaderSize
		if leftInternalBytes > totalInternalBytes/2 || leftInternalBytes+promotedBytes <= totalInternalBytes/2 {
			t.Fatal("promoted separator does not contain middle byte")
		}
		combined := slices.Concat(internal.cells, []internalCell{promoted}, internalSplit.rightCells)
		if !reflect.DeepEqual(combined, originalInternal) {
			t.Fatal("internal split lost or reordered separators/children")
		}
	}
}

func TestByteSplitsUseCellContainingMiddleByte(t *testing.T) {
	leaf := &leafNode{}
	for _, key := range []string{"a", "b", "c", "d", "e", "f"} {
		leaf.cells = append(leaf.cells, leafCell{key: []byte(key)})
	}
	if _, err := leaf.split(); err != nil || len(leaf.cells) != 4 {
		t.Fatalf("uniform leaf split: count=%d error=%v", len(leaf.cells), err)
	}
	internal := &internalNode{firstChild: 0}
	for i, key := range []string{"a", "b", "c", "d"} {
		internal.cells = append(internal.cells, internalCell{key: []byte(key), rightChild: pageId(i + 1)})
	}
	if _, err := internal.split(); err != nil || len(internal.cells) != 2 {
		t.Fatalf("uniform internal split: count=%d error=%v", len(internal.cells), err)
	}
}

func TestPutByteSplitAcceptsUnevenValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "uneven.db")
	tree, err := Create(path, 512)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tree.file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Error(err)
		}
	})
	for _, key := range []string{"a", "b", "c", "e", "f", "g", "h", "i", "j", "k", "l", "d"} {
		var value []byte
		if key <= "d" {
			value = bytes.Repeat([]byte("v"), 107)
		}
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatalf("Put(%q): %v", key, err)
		}
	}
	assertBalancedDeleteTree(t, tree)
	tree = reopenGetTestTree(t, tree)
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		var value []byte
		if key <= "d" {
			value = bytes.Repeat([]byte("v"), 107)
		}
		assertGetResult(t, tree, []byte(key), value, true)
	}
}
