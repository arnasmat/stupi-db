// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"testing"
)

func TestInternalNodeFindChild(t *testing.T) {
	t.Parallel()
	populated := &internalNode{firstChild: 0, cells: []internalCell{
		{key: []byte("cat"), rightChild: 7},
		{key: []byte("dog"), rightChild: 42},
		{key: []byte("fox"), rightChild: 1 << 40},
	}}
	singleSeparator := &internalNode{firstChild: 0, cells: []internalCell{
		{key: []byte("cat"), rightChild: 7},
	}}
	binaryKeys := &internalNode{firstChild: 3, cells: []internalCell{
		{key: []byte{0}, rightChild: 5},
		{key: []byte{0, 255}, rightChild: 8},
		{key: []byte{128}, rightChild: 13},
		{key: []byte{255}, rightChild: 1 << 40},
	}}
	emptySeparator := &internalNode{firstChild: 3, cells: []internalCell{
		{key: []byte{}, rightChild: 9},
	}}
	for _, test := range []struct {
		name string
		node *internalNode
		key  []byte
		want pageId
	}{
		{name: "nil cells", node: &internalNode{firstChild: 9}, key: []byte("cat"), want: 9},
		{name: "empty cells and page zero", node: &internalNode{firstChild: 0, cells: []internalCell{}}, want: 0},
		{name: "before single separator", node: singleSeparator, key: []byte("ant"), want: 0},
		{name: "equal to single separator", node: singleSeparator, key: []byte("cat"), want: 7},
		{name: "after single separator", node: singleSeparator, key: []byte("dog"), want: 7},
		{name: "before first separator", node: populated, key: []byte("ant"), want: 0},
		{name: "equal to first separator", node: populated, key: []byte("cat"), want: 7},
		{name: "between first and middle", node: populated, key: []byte("cow"), want: 7},
		{name: "equal to middle separator", node: populated, key: []byte("dog"), want: 42},
		{name: "between middle and last", node: populated, key: []byte("eel"), want: 42},
		{name: "equal to last separator", node: populated, key: []byte("fox"), want: 1 << 40},
		{name: "after last separator", node: populated, key: []byte("zebra"), want: 1 << 40},
		{name: "separator prefix", node: populated, key: []byte("ca"), want: 0},
		{name: "longer key with separator prefix", node: populated, key: []byte("catnap"), want: 7},
		{name: "nil key before first separator", node: populated, want: 0},
		{name: "empty key equals empty separator", node: emptySeparator, key: []byte{}, want: 9},
		{name: "nil key equals empty separator", node: emptySeparator, want: 9},
		{name: "empty key before zero byte", node: binaryKeys, key: []byte{}, want: 3},
		{name: "equal to zero byte", node: binaryKeys, key: []byte{0}, want: 5},
		{name: "between binary keys sharing prefix", node: binaryKeys, key: []byte{0, 1}, want: 5},
		{name: "equal to binary key sharing prefix", node: binaryKeys, key: []byte{0, 255}, want: 8},
		{name: "between low and high bytes", node: binaryKeys, key: []byte{127}, want: 8},
		{name: "equal to high byte", node: binaryKeys, key: []byte{128}, want: 13},
		{name: "equal to maximum byte", node: binaryKeys, key: []byte{255}, want: 1 << 40},
		{name: "after maximum-byte separator", node: binaryKeys, key: []byte{255, 0}, want: 1 << 40},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, index := test.node.findChild(test.key)
			if got != test.want {
				t.Fatalf("child = %d, want %d", got, test.want)
			}
			wantIndex := 0
			for i, cell := range test.node.cells {
				if cell.rightChild == test.want {
					wantIndex = i + 1
					break
				}
			}
			if index != wantIndex {
				t.Fatalf("child index = %d, want %d", index, wantIndex)
			}
		})
	}
}

func TestInternalNodePageLayout(t *testing.T) {
	t.Parallel()
	want := internalNodeFixture()
	page := mustEncodeNode(t, want, 64)
	if !bytes.Equal(page, internalPageFixture()) {
		t.Errorf("encoded page = %x, want %x", page, internalPageFixture())
	}
	decoded, err := decodeInternalNode(internalPageFixture())
	if err != nil {
		t.Fatal(err)
	}
	assertInternalNodeEqual(t, decoded, want)
}

func TestInternalNodeRoundTrip(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		node *internalNode
	}{
		{name: "root with one child", node: &internalNode{parent: invalidPageId, firstChild: 0}},
		{name: "empty separator", node: &internalNode{cells: []internalCell{{rightChild: 1}}}},
		{name: "binary separator", node: &internalNode{cells: []internalCell{{key: []byte{0, 128, 255}, rightChild: 1}}}},
		{name: "variable length separators", node: internalNodeFixture()},
		{
			name: "64-bit child IDs",
			node: &internalNode{
				parent: 1 << 40, firstChild: 1 << 41,
				cells: []internalCell{{key: []byte("k"), rightChild: 1 << 42}},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := mustEncodeNode(t, test.node, 256)
			decoded, err := decodeInternalNode(page)
			if err != nil {
				t.Fatal(err)
			}
			assertInternalNodeEqual(t, decoded, test.node)
		})
	}
}

func TestInternalNodeCapacityAndChildReferences(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		node      *internalNode
		blockSize uint32
		want      error
	}{
		{name: "zero size", node: &internalNode{}, want: ErrInvalidBlockSize},
		{name: "header truncated", node: &internalNode{}, blockSize: 20, want: ErrInvalidBlockSize},
		{name: "header exactly fits", node: &internalNode{}, blockSize: 21},
		{name: "no room for slot and metadata", node: &internalNode{cells: []internalCell{{}}}, blockSize: 21, want: ErrNodeTooLarge},
		{name: "empty separator exactly fits", node: &internalNode{cells: []internalCell{{}}}, blockSize: 37},
		{name: "key exceeds by one byte", node: &internalNode{cells: []internalCell{{key: []byte("k")}}}, blockSize: 37, want: ErrNodeTooLarge},
		{name: "multiple cells exactly fit", node: internalNodeFixture(), blockSize: 59},
		{name: "multiple cells exceed by one byte", node: internalNodeFixture(), blockSize: 58, want: ErrNodeTooLarge},
		{name: "invalid first child", node: &internalNode{firstChild: invalidPageId}, blockSize: 64, want: ErrInvalidPageId},
		{name: "invalid right child", node: &internalNode{cells: []internalCell{{rightChild: invalidPageId}}}, blockSize: 64, want: ErrInvalidPageId},
	} {
		t.Run(test.name, func(t *testing.T) {
			page, err := test.node.encode(test.blockSize)
			if !errors.Is(err, test.want) {
				t.Fatalf("encode error = %v, want %v", err, test.want)
			}
			if test.want != nil {
				if page != nil {
					t.Error("failed encoding returned a page")
				}
				return
			}
			if int64(len(page)) != int64(test.blockSize) {
				t.Fatalf("page length = %d, want %d", len(page), test.blockSize)
			}
			decoded, err := decodeInternalNode(page)
			if err != nil {
				t.Fatal(err)
			}
			assertInternalNodeEqual(t, decoded, test.node)
		})
	}
}

func TestDecodeInternalNodeRejectsWrongKind(t *testing.T) {
	t.Parallel()
	page := internalPageFixture()
	page[0] = leafNodeKind
	if _, err := decodeInternalNode(page); !errors.Is(err, ErrInvalidNodeKind) {
		t.Fatalf("decode error = %v, want %v", err, ErrInvalidNodeKind)
	}
}

func TestDecodeInternalNodeRejectsMalformedPages(t *testing.T) {
	t.Parallel()
	const (
		cellCountOffset = 1
		firstSlot       = 21
		firstKeyLength  = 49
	)
	for _, test := range []struct {
		name   string
		offset uint32
		value  uint32
		want   error
	}{
		{"too many cells", cellCountOffset, 3, ErrInvalidCellCount},
		{"maximum cell count", cellCountOffset, math.MaxUint32, ErrInvalidCellCount},
		{"slot points into header", firstSlot, 0, ErrInvalidCellOffset},
		{"slot points into slots", firstSlot, 28, ErrInvalidCellOffset},
		{"slot points to page end", firstSlot, 64, ErrInvalidCellOffset},
		{"slot exceeds page", firstSlot, math.MaxUint32, ErrInvalidCellOffset},
		{"truncated cell metadata", firstSlot, 53, ErrPageEmpty},
		{"key exceeds page", firstKeyLength, 4, ErrInvalidKeyLength},
		{"maximum key length", firstKeyLength, math.MaxUint32, ErrInvalidKeyLength},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := internalPageFixture()
			binary.LittleEndian.PutUint32(page[test.offset:], test.value)
			if _, err := decodeInternalNode(page); !errors.Is(err, test.want) {
				t.Fatalf("decode error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestDecodeInternalNodeRejectsInvalidChildren(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		offset uint32
	}{
		{name: "first child", offset: 13},
		{name: "right child", offset: 56},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := internalPageFixture()
			binary.LittleEndian.PutUint64(page[test.offset:], math.MaxUint64)
			if _, err := decodeInternalNode(page); !errors.Is(err, ErrInvalidPageId) {
				t.Fatalf("decode error = %v, want %v", err, ErrInvalidPageId)
			}
		})
	}
}

func TestDecodeInternalNodeRejectsEveryTruncatedPrefix(t *testing.T) {
	t.Parallel()
	page := internalPageFixture()
	for length := uint64(0); length < uint64(len(page)); length++ {
		t.Run(fmt.Sprintf("%d_bytes", length), func(t *testing.T) {
			if _, err := decodeInternalNode(page[:length]); err == nil {
				t.Fatal("truncated page decoded successfully")
			}
		})
	}
}

func TestInternalNodeByteOwnership(t *testing.T) {
	t.Parallel()
	t.Run("encoding copies separator into page", func(t *testing.T) {
		original := internalNodeFixture()
		page := mustEncodeNode(t, original, 64)
		original.cells[0].key[0] = 'X'
		if !bytes.Equal(page, internalPageFixture()) {
			t.Fatal("changing source key changed encoded page")
		}
	})
	t.Run("decoded separators own their bytes", func(t *testing.T) {
		page := internalPageFixture()
		decoded, err := decodeInternalNode(page)
		if err != nil {
			t.Fatal(err)
		}
		decoded.cells[0].key[0] = 'C'
		if !bytes.Equal(page, internalPageFixture()) {
			t.Fatal("changing decoded key changed source page")
		}
		clear(page)
		want := internalNodeFixture()
		want.cells[0].key[0] = 'C'
		assertInternalNodeEqual(t, decoded, want)
	})
}
