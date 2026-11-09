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
		blockSize int
		want      error
	}{
		{name: "negative size", node: &internalNode{}, blockSize: -1, want: ErrInvalidBlockSize},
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
			if len(page) != test.blockSize {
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
		offset int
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
		offset int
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
	for length := 0; length < len(page); length++ {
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
