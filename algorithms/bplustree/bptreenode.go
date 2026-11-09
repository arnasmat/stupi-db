package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
)

var (
	ErrNodeTooLarge      = errors.New("node exceeds page capacity")
	ErrPageEmpty         = errors.New("page empty/no kind detected")
	ErrInvalidNodeKind   = errors.New("invalid node kind")
	ErrInvalidCellCount  = errors.New("invalid cell count")
	ErrInvalidCellOffset = errors.New("invalid cell offset")
	ErrInvalidKeyLength  = errors.New("invalid key length")
)

// pretty much making inheritance and polymorphism here, but cant say I'm the biggest fan of this :D
type node interface {
	encode(blockSize int) (page []byte, err error)
}

func decodeNode(page []byte) (node, error) {
	if len(page) == 0 {
		return nil, ErrPageEmpty
	}

	switch page[0] {
	case leafNodeKind:
		return decodeLeafNode(page)
	case internalNodeKind:
		return decodeInternalNode(page)
	default:
		return nil, ErrInvalidNodeKind
	}
}

// todo: experiment with something like orderded maps instead of arrays/slices to keep up sorting automatically here
type leafNode struct {
	parent pageId
	prev   pageId
	next   pageId
	cells  []leafCell
}

type leafCell struct {
	key   []byte
	value []byte
}

const (
	leafNodeKind byte = 1
)

func decodeLeafNode(node []byte) (*leafNode, error) {

}

func (n *leafNode) encode(blockSize int) (page []byte, err error) {
}

type internalNode struct {
	parent     pageId
	firstChild pageId
	cells      []internalCell
}

type internalCell struct {
	key        []byte
	rightChild pageId
}

const (
	internalNodeKind         byte = 2
	internalNodeHeaderSize        = 1 + 4 + 8 + 8
	slotSize                      = 4
	keyLengthSize                 = 4
	pageIdSize                    = 8
	internalCellMetadataSize      = keyLengthSize + pageIdSize
)

type internalPageHeader struct {
	Kind             byte
	CellCount        uint32
	ParentPageId     pageId
	FirstChildPageId pageId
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
	maxCellCount := (len(page) - internalNodeHeaderSize) / (slotSize + internalCellMetadataSize)
	if uint64(cellCount) > uint64(maxCellCount) {
		return nil, ErrInvalidCellCount
	}

	slotsEnd := internalNodeHeaderSize + int(cellCount)*slotSize
	slotDirectory := page[internalNodeHeaderSize:slotsEnd]
	cells := make([]internalCell, 0, int(cellCount))

	for i := 0; i < int(cellCount); i++ {
		slotStart := i * slotSize
		cellOffset := binary.LittleEndian.Uint32(slotDirectory[slotStart : slotStart+slotSize])
		pointsIntoHeaderOrSlots := uint64(cellOffset) < uint64(slotsEnd)
		pointsOutsidePage := uint64(cellOffset) >= uint64(len(page))
		if pointsIntoHeaderOrSlots || pointsOutsidePage {
			return nil, ErrInvalidCellOffset
		}

		cell, err := decodeInternalCell(page[int(cellOffset):])
		if err != nil {
			return nil, err
		}
		cells = append(cells, cell)
	}

	return cells, nil
}

func decodeInternalCell(cellBytes []byte) (internalCell, error) {
	if len(cellBytes) < internalCellMetadataSize {
		return internalCell{}, ErrPageEmpty
	}

	keyLength := binary.LittleEndian.Uint32(cellBytes[:keyLengthSize])
	availableKeyBytes := len(cellBytes) - internalCellMetadataSize
	if uint64(keyLength) > uint64(availableKeyBytes) {
		return internalCell{}, ErrInvalidKeyLength
	}

	keyStart := keyLengthSize
	keyEnd := keyStart + int(keyLength)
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

func (n *internalNode) encode(blockSize int) ([]byte, error) {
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

func (n *internalNode) checkPageCapacity(blockSize int) error {
	if blockSize < internalNodeHeaderSize {
		return ErrInvalidBlockSize
	}

	remainingPageBytes := blockSize - internalNodeHeaderSize
	cellMetadataAndSlotBytes := internalCellMetadataSize + slotSize
	for _, cell := range n.cells {
		if len(cell.key) > remainingPageBytes-cellMetadataAndSlotBytes {
			return ErrNodeTooLarge
		}
		remainingPageBytes -= cellMetadataAndSlotBytes + len(cell.key)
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
	cellStart := len(page)
	for i, cell := range n.cells {
		if cell.rightChild == invalidPageId {
			return ErrInvalidPageId
		}

		cellByteCount := internalCellMetadataSize + len(cell.key)
		cellStart -= cellByteCount
		cell.encodeTo(page[cellStart : cellStart+cellByteCount])

		slotStart := internalNodeHeaderSize + i*slotSize
		binary.LittleEndian.PutUint32(page[slotStart:slotStart+slotSize], uint32(cellStart))
	}
	return nil
}

func (c internalCell) encodeTo(cellBytes []byte) {
	keyStart := keyLengthSize
	keyEnd := keyStart + len(c.key)

	keyLengthField := cellBytes[:keyStart]
	keyBytes := cellBytes[keyStart:keyEnd]
	childPageIdField := cellBytes[keyEnd : keyEnd+pageIdSize]

	binary.LittleEndian.PutUint32(keyLengthField, uint32(len(c.key)))
	copy(keyBytes, c.key)
	binary.LittleEndian.PutUint64(childPageIdField, uint64(c.rightChild))
}
