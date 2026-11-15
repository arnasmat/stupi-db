// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"errors"
	"testing"
)

// Literal fixtures pin the disk format independently of the production encoder.
func leafPageFixture() []byte {
	return []byte{
		1, 2, 0, 0, 0, // Kind, cell count.
		7, 0, 0, 0, 0, 0, 0, 0, // Parent.
		3, 0, 0, 0, 0, 0, 0, 0, // Previous leaf.
		11, 0, 0, 0, 0, 0, 0, 0, // Next leaf.
		50, 0, 0, 0, 39, 0, 0, 0, // Slots: ant, bee.
		0, 0, // Free gap.
		3, 0, 0, 0, 0, 0, 0, 0, 'b', 'e', 'e',
		3, 0, 0, 0, 3, 0, 0, 0, 'a', 'n', 't', '1', '2', '3',
	}
}

func leafNodeFixture() *leafNode {
	return &leafNode{
		parent: 7, prev: 3, next: 11,
		cells: []leafCell{
			{key: []byte("ant"), value: []byte("123")},
			{key: []byte("bee"), value: []byte{}},
		},
	}
}

func internalPageFixture() []byte {
	return []byte{
		2, 2, 0, 0, 0, // Kind, cell count.
		7, 0, 0, 0, 0, 0, 0, 0, // Parent.
		2, 0, 0, 0, 0, 0, 0, 0, // First child.
		49, 0, 0, 0, 34, 0, 0, 0, // Slots: cat, dog.
		0, 0, 0, 0, 0, // Free gap.
		3, 0, 0, 0, 'd', 'o', 'g', 5, 0, 0, 0, 0, 0, 0, 0,
		3, 0, 0, 0, 'c', 'a', 't', 3, 0, 0, 0, 0, 0, 0, 0,
	}
}

func internalNodeFixture() *internalNode {
	return &internalNode{
		parent: 7, firstChild: 2,
		cells: []internalCell{
			{key: []byte("cat"), rightChild: 3},
			{key: []byte("dog"), rightChild: 5},
		},
	}
}

func TestDecodeNodeDispatch(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		page []byte
		want error
	}{
		{name: "nil page", want: ErrPageEmpty},
		{name: "empty page", page: []byte{}, want: ErrPageEmpty},
		{name: "zero kind", page: []byte{0}, want: ErrInvalidNodeKind},
		{name: "unknown kind", page: []byte{255}, want: ErrInvalidNodeKind},
		{name: "truncated leaf", page: []byte{1}, want: ErrPageEmpty},
		{name: "truncated internal node", page: []byte{2}, want: ErrPageEmpty},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeNode(test.page); !errors.Is(err, test.want) {
				t.Fatalf("decodeNode error = %v, want %v", err, test.want)
			}
		})
	}

	t.Run("leaf", func(t *testing.T) {
		decoded, err := decodeNode(leafPageFixture())
		if err != nil {
			t.Fatal(err)
		}
		leaf, ok := decoded.(*leafNode)
		if !ok {
			t.Fatalf("decoded type = %T, want *leafNode", decoded)
		}
		assertLeafNodeEqual(t, leaf, leafNodeFixture())
	})
	t.Run("internal node", func(t *testing.T) {
		decoded, err := decodeNode(internalPageFixture())
		if err != nil {
			t.Fatal(err)
		}
		internal, ok := decoded.(*internalNode)
		if !ok {
			t.Fatalf("decoded type = %T, want *internalNode", decoded)
		}
		assertInternalNodeEqual(t, internal, internalNodeFixture())
	})
}

func FuzzDecodeNode(f *testing.F) {
	for _, seed := range [][]byte{nil, {0}, {1}, {2}, leafPageFixture(), internalPageFixture()} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, page []byte) {
		if len(page) > 8192 {
			t.Skip("bound fuzzing allocations; not a storage-format limit")
		}
		// Arbitrary page bytes may fail decoding, but must never panic.
		_, _ = decodeNode(page)
	})
}
