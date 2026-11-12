package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"sort"
)

type internalNode struct {
	parent     pageId
	firstChild pageId
	cells      []internalCell
}

type internalCell struct {
	key        []byte
	rightChild pageId
}

type internalSplit struct {
	separator       []byte
	rightFirstChild pageId
	rightCells      []internalCell
}

const (
	internalNodeKind         byte  = 2
	internalNodeHeaderSize   int64 = 1 + 4 + 8 + 8
	internalCellMetadataSize       = keyLengthSize + pageIdSize
)

type internalPageHeader struct {
	Kind             byte
	CellCount        uint32
	ParentPageId     pageId
	FirstChildPageId pageId
}

func (n *internalNode) insertAndSplit(key []byte, rightChild pageId, blocksize uint32) (*internalSplit, error) {
	n.insert(key, rightChild)

	err := n.checkPageCapacity(blocksize)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, ErrNodeTooLarge) {
		return nil, err
	}

	return n.split()
}

func (n *internalNode) insert(key []byte, rightChild pageId) {
	index, _ := slices.BinarySearchFunc(n.cells, key,
		func(cell internalCell, target []byte) int {
			return bytes.Compare(cell.key, target)
		})

	n.cells = slices.Insert(n.cells, index, internalCell{
		key:        key,
		rightChild: rightChild,
	})
}

// see comment in leafNode.split()
func (n *internalNode) split() (*internalSplit, error) {
	var totalCellBytes int64
	for _, cell := range n.cells {
		totalCellBytes += slotSize + internalCellMetadataSize + int64(len(cell.key))
	}

	middlePointBytes := totalCellBytes / 2
	var scannedCellBytes int64
	splitAt := 0
	for index, cell := range n.cells {
		scannedCellBytes += slotSize + internalCellMetadataSize + int64(len(cell.key))
		if scannedCellBytes > middlePointBytes {
			splitAt = index
			break
		}
	}

	separator := n.cells[splitAt].key
	firstChild := n.cells[splitAt].rightChild

	rightCells := slices.Clone(n.cells[splitAt+1:])
	n.cells = n.cells[:splitAt:splitAt] // left side from separator of existing cells
	// todo: a way to fix n next somehow? actually perhaps

	return &internalSplit{
		separator:       separator,
		rightFirstChild: firstChild,
		rightCells:      rightCells,
	}, nil
}

func (n *internalNode) findChild(key []byte) (pageId, int) {
	nextSeparator := sort.Search(len(n.cells), func(i int) bool {
		return bytes.Compare(n.cells[i].key, key) > 0
	})

	return n.childAt(nextSeparator), nextSeparator
}

func (n *internalNode) childAt(index int) pageId {
	if index == 0 {
		return n.firstChild
	}
	return n.cells[index-1].rightChild
}

func (n *internalNode) setSeparatorBeforeChild(childIndex int, key []byte) {
	n.cells[childIndex-1].key = key
}

func (n *internalNode) findChildIndex(childId pageId) (int, bool) {
	if n.firstChild == childId {
		return 0, true
	}
	for i, cell := range n.cells {
		if cell.rightChild == childId {
			return i + 1, true
		}
	}
	return 0, false
}

func (n *internalNode) borrowFromLeft(left *internalNode, parentSeparator []byte) (movedChildId pageId, replacementSeparator []byte) {
	lastIndex := len(left.cells) - 1
	borrowed := left.cells[lastIndex]

	n.cells = slices.Insert(n.cells, 0, internalCell{key: parentSeparator, rightChild: n.firstChild})
	n.firstChild = borrowed.rightChild
	left.cells = slices.Delete(left.cells, lastIndex, len(left.cells))
	return borrowed.rightChild, borrowed.key
}

func (n *internalNode) borrowFromRight(right *internalNode, parentSeparator []byte) (movedChildId pageId, replacementSeparator []byte) {
	movedChildId = right.firstChild
	promoted := right.cells[0]

	n.cells = append(n.cells, internalCell{key: parentSeparator, rightChild: movedChildId})
	right.firstChild = promoted.rightChild
	right.cells = slices.Delete(right.cells, 0, 1)
	return movedChildId, promoted.key
}

func (n *internalNode) tryMergeWithRight(right *internalNode, parentSeparator []byte, blockSize uint32) (bool, error) {
	merged := *n
	separatorCell := internalCell{key: parentSeparator, rightChild: right.firstChild}
	merged.cells = slices.Concat(n.cells, []internalCell{separatorCell}, right.cells)

	err := merged.checkPageCapacity(blockSize)
	if errors.Is(err, ErrNodeTooLarge) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	n.cells = merged.cells
	return true, nil
}

func decodeInternalNode(page []byte) (*internalNode, error) {
	header, err := decodeInternalHeader(page)
	if err != nil {
		return nil, err
	}

	cells, err := decodeInternalCells(page, header.CellCount)
	if err != nil {
		return nil, err
	}

	return &internalNode{
		parent:     header.ParentPageId,
		firstChild: header.FirstChildPageId,
		cells:      cells,
	}, nil
}

func decodeInternalHeader(page []byte) (internalPageHeader, error) {
	var header internalPageHeader
	if _, err := binary.Decode(page, binary.LittleEndian, &header); err != nil {
		return header, ErrPageEmpty
	}
	if header.Kind != internalNodeKind {
		return header, ErrInvalidNodeKind
	}
	if header.FirstChildPageId == invalidPageId {
		return header, ErrInvalidPageId
	}
	return header, nil
}

func decodeInternalCells(page []byte, cellCount uint32) ([]internalCell, error) {
	pageByteCount := int64(len(page))
	maxCellCount := (pageByteCount - internalNodeHeaderSize) / (slotSize + internalCellMetadataSize)
	if int64(cellCount) > maxCellCount {
		return nil, ErrInvalidCellCount
	}

	slotsEnd := internalNodeHeaderSize + int64(cellCount)*slotSize
	slotBytes := page[internalNodeHeaderSize:slotsEnd]
	cells := make([]internalCell, 0, cellCount)

	for i := range cellCount {
		slotStart := int64(i) * slotSize
		cellOffset := int64(binary.LittleEndian.Uint32(slotBytes[slotStart : slotStart+slotSize]))
		pointsIntoHeaderOrSlots := cellOffset < slotsEnd
		pointsOutsidePage := cellOffset >= pageByteCount
		if pointsIntoHeaderOrSlots || pointsOutsidePage {
			return nil, ErrInvalidCellOffset
		}

		cell, err := decodeInternalCell(page[cellOffset:])
		if err != nil {
			return nil, err
		}
		cells = append(cells, cell)
	}

	return cells, nil
}

func decodeInternalCell(cellBytes []byte) (internalCell, error) {
	if int64(len(cellBytes)) < internalCellMetadataSize {
		return internalCell{}, ErrPageEmpty
	}

	keyLength := int64(binary.LittleEndian.Uint32(cellBytes[:keyLengthSize]))
	availableKeyBytes := int64(len(cellBytes)) - internalCellMetadataSize
	if keyLength > availableKeyBytes {
		return internalCell{}, ErrInvalidKeyLength
	}

	keyStart := keyLengthSize
	keyEnd := keyStart + keyLength
	childPageId := pageId(binary.LittleEndian.Uint64(cellBytes[keyEnd : keyEnd+pageIdSize]))
	if childPageId == invalidPageId {
		return internalCell{}, ErrInvalidPageId
	}

	keyCopy := bytes.Clone(cellBytes[keyStart:keyEnd])
	return internalCell{
		key:        keyCopy,
		rightChild: childPageId,
	}, nil
}

func (n *internalNode) encode(blockSize uint32) ([]byte, error) {
	if err := n.checkPageCapacity(blockSize); err != nil {
		return nil, err
	}

	page := make([]byte, blockSize)
	if err := n.encodeHeader(page); err != nil {
		return nil, err
	}
	if err := n.encodeCells(page); err != nil {
		return nil, err
	}

	return page, nil
}

func (n *internalNode) checkPageCapacity(blockSize uint32) error {
	if int64(blockSize) < internalNodeHeaderSize {
		return ErrInvalidBlockSize
	}

	remainingPageBytes := int64(blockSize) - internalNodeHeaderSize
	for _, cell := range n.cells {
		keyByteCount := int64(len(cell.key))
		if keyByteCount > remainingPageBytes-internalCellMetadataSize-slotSize {
			return ErrNodeTooLarge
		}
		remainingPageBytes -= internalCellMetadataSize + slotSize + keyByteCount
	}

	return nil
}

func (n *internalNode) encodeHeader(page []byte) error {
	if n.firstChild == invalidPageId {
		return ErrInvalidPageId
	}

	header := internalPageHeader{
		Kind:             internalNodeKind,
		CellCount:        uint32(len(n.cells)),
		ParentPageId:     n.parent,
		FirstChildPageId: n.firstChild,
	}
	_, err := binary.Encode(page, binary.LittleEndian, header)
	return err
}

func (n *internalNode) encodeCells(page []byte) error {
	cellStart := int64(len(page))
	slotStart := internalNodeHeaderSize
	for _, cell := range n.cells {
		if cell.rightChild == invalidPageId {
			return ErrInvalidPageId
		}

		cellByteCount := internalCellMetadataSize + int64(len(cell.key))
		cellStart -= cellByteCount
		cell.encodeTo(page[cellStart : cellStart+cellByteCount])

		binary.LittleEndian.PutUint32(page[slotStart:slotStart+slotSize], uint32(cellStart))
		slotStart += slotSize
	}
	return nil
}

func (c internalCell) encodeTo(cellBytes []byte) {
	keyStart := keyLengthSize
	keyEnd := keyStart + int64(len(c.key))

	keyLengthField := cellBytes[:keyStart]
	keyBytes := cellBytes[keyStart:keyEnd]
	childPageIdField := cellBytes[keyEnd : keyEnd+pageIdSize]

	binary.LittleEndian.PutUint32(keyLengthField, uint32(len(c.key)))
	copy(keyBytes, c.key)
	binary.LittleEndian.PutUint64(childPageIdField, uint64(c.rightChild))
}
