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

func TestLeafNodePageLayout(t *testing.T) {
	t.Parallel()
	want := leafNodeFixture()
	page := mustEncodeNode(t, want, 64)
	if !bytes.Equal(page, leafPageFixture()) {
		t.Errorf("encoded page = %x, want %x", page, leafPageFixture())
	}
	decoded, err := decodeLeafNode(leafPageFixture())
	if err != nil {
		t.Fatal(err)
	}
	assertLeafNodeEqual(t, decoded, want)
}

func TestLeafNodeRoundTrip(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		node *leafNode
	}{
		{name: "empty root", node: &leafNode{parent: invalidPageId, prev: invalidPageId, next: invalidPageId}},
		{name: "nil key and value", node: &leafNode{cells: []leafCell{{}}}},
		{name: "empty key and value", node: &leafNode{cells: []leafCell{{key: []byte{}, value: []byte{}}}}},
		{
			name: "binary data",
			node: &leafNode{cells: []leafCell{{key: []byte{0, 128, 255}, value: []byte{255, 0, 1}}}},
		},
		{
			name: "unicode",
			node: &leafNode{cells: []leafCell{{key: []byte("ąžuolas"), value: []byte("世界")}}},
		},
		{name: "variable length cells", node: leafNodeFixture()},
		{name: "64-bit links", node: &leafNode{parent: 1 << 40, prev: 1 << 41, next: 1 << 42}},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := mustEncodeNode(t, test.node, 256)
			decoded, err := decodeLeafNode(page)
			if err != nil {
				t.Fatal(err)
			}
			assertLeafNodeEqual(t, decoded, test.node)
		})
	}
}

func TestLeafNodeCapacity(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		node      *leafNode
		blockSize int
		want      error
	}{
		{name: "negative size", node: &leafNode{}, blockSize: -1, want: ErrInvalidBlockSize},
		{name: "zero size", node: &leafNode{}, want: ErrInvalidBlockSize},
		{name: "header truncated", node: &leafNode{}, blockSize: 28, want: ErrInvalidBlockSize},
		{name: "header exactly fits", node: &leafNode{}, blockSize: 29},
		{name: "no room for slot and metadata", node: &leafNode{cells: []leafCell{{}}}, blockSize: 29, want: ErrNodeTooLarge},
		{name: "empty cell exactly fits", node: &leafNode{cells: []leafCell{{}}}, blockSize: 41},
		{name: "key too large", node: &leafNode{cells: []leafCell{{key: []byte("1234567")}}}, blockSize: 47, want: ErrNodeTooLarge},
		{
			name:      "value too large",
			node:      &leafNode{cells: []leafCell{{key: []byte("abc"), value: []byte("123")}}},
			blockSize: 46, want: ErrNodeTooLarge,
		},
		{
			name:      "key and value exactly fit",
			node:      &leafNode{cells: []leafCell{{key: []byte("abc"), value: []byte("123")}}},
			blockSize: 47,
		},
		{name: "multiple cells exactly fit", node: leafNodeFixture(), blockSize: 62},
		{name: "multiple cells exceed by one byte", node: leafNodeFixture(), blockSize: 61, want: ErrNodeTooLarge},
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
			decoded, err := decodeLeafNode(page)
			if err != nil {
				t.Fatal(err)
			}
			assertLeafNodeEqual(t, decoded, test.node)
		})
	}
}

func TestDecodeLeafNodeRejectsWrongKind(t *testing.T) {
	t.Parallel()
	page := leafPageFixture()
	page[0] = internalNodeKind
	if _, err := decodeLeafNode(page); !errors.Is(err, ErrInvalidNodeKind) {
		t.Fatalf("decode error = %v, want %v", err, ErrInvalidNodeKind)
	}
}

func TestDecodeLeafNodeRejectsMalformedPages(t *testing.T) {
	t.Parallel()
	const (
		cellCountOffset  = 1
		firstSlot        = 29
		firstKeyLength   = 50
		firstValueLength = 54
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
		{"slot points into slots", firstSlot, 36, ErrInvalidCellOffset},
		{"slot points to page end", firstSlot, 64, ErrInvalidCellOffset},
		{"slot exceeds page", firstSlot, math.MaxUint32, ErrInvalidCellOffset},
		{"truncated cell metadata", firstSlot, 57, ErrPageEmpty},
		{"key exceeds page", firstKeyLength, 7, ErrInvalidKeyLength},
		{"maximum key length", firstKeyLength, math.MaxUint32, ErrInvalidKeyLength},
		{"value exceeds remaining bytes", firstValueLength, 4, ErrInvalidValueLength},
		{"maximum value length", firstValueLength, math.MaxUint32, ErrInvalidValueLength},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := leafPageFixture()
			binary.LittleEndian.PutUint32(page[test.offset:], test.value)
			if _, err := decodeLeafNode(page); !errors.Is(err, test.want) {
				t.Fatalf("decode error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestDecodeLeafNodeRejectsEveryTruncatedPrefix(t *testing.T) {
	t.Parallel()
	page := leafPageFixture()
	for length := 0; length < len(page); length++ {
		t.Run(fmt.Sprintf("%d_bytes", length), func(t *testing.T) {
			if _, err := decodeLeafNode(page[:length]); err == nil {
				t.Fatal("truncated page decoded successfully")
			}
		})
	}
}

func TestLeafNodeByteOwnership(t *testing.T) {
	t.Parallel()
	t.Run("encoding copies key and value into page", func(t *testing.T) {
		original := leafNodeFixture()
		page := mustEncodeNode(t, original, 64)
		original.cells[0].key[0] = 'X'
		original.cells[0].value[0] = '9'
		if !bytes.Equal(page, leafPageFixture()) {
			t.Fatal("changing source cell changed encoded page")
		}
	})
	t.Run("decoded key and value own their bytes", func(t *testing.T) {
		page := leafPageFixture()
		decoded, err := decodeLeafNode(page)
		if err != nil {
			t.Fatal(err)
		}
		decoded.cells[0].key[0] = 'A'
		decoded.cells[0].value[0] = '9'
		if !bytes.Equal(page, leafPageFixture()) {
			t.Fatal("changing decoded cell changed source page")
		}
		clear(page)
		want := leafNodeFixture()
		want.cells[0].key[0] = 'A'
		want.cells[0].value[0] = '9'
		assertLeafNodeEqual(t, decoded, want)
	})
}
