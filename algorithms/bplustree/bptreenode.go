package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
)

var (
	ErrNodeTooLarge       = errors.New("node exceeds page capacity")
	ErrPageEmpty          = errors.New("page empty/no kind detected")
	ErrInvalidNodeKind    = errors.New("invalid node kind")
	ErrInvalidCellCount   = errors.New("invalid cell count")
	ErrInvalidCellOffset  = errors.New("invalid cell offset")
	ErrInvalidKeyLength   = errors.New("invalid key length")
	ErrInvalidValueLength = errors.New("invalid value length")
)

const (
	slotSize        = 4
	keyLengthSize   = 4
	valueLengthSize = 4
	pageIdSize      = 8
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
	leafNodeKind         byte = 1
	leafNodeHeaderSize        = 1 + 4 + 8 + 8 + 8
	leafCellMetadataSize      = keyLengthSize + valueLengthSize
)

type leafPageHeader struct {
	Kind         byte
	CellCount    uint32
	ParentPageId pageId
	PrevPageId   pageId
	NextPageId   pageId
}

func decodeLeafNode(page []byte) (*leafNode, error) {
	header, err := decodeLeafHeader(page)
	if err != nil {
		return nil, err
	}

	cells, err := decodeLeafCells(page, header.CellCount)
	if err != nil {
		return nil, err
	}

	return &leafNode{
		parent: header.ParentPageId,
		prev:   header.PrevPageId,
		next:   header.NextPageId,
		cells:  cells,
	}, nil
}

func decodeLeafHeader(page []byte) (leafPageHeader, error) {
	var header leafPageHeader
	if _, err := binary.Decode(page, binary.LittleEndian, &header); err != nil {
		return header, ErrPageEmpty
	}
	if header.Kind != leafNodeKind {
		return header, ErrInvalidNodeKind
	}
	return header, nil
}

func decodeLeafCells(page []byte, cellCount uint32) ([]leafCell, error) {
	maxCellCount := (len(page) - leafNodeHeaderSize) / (slotSize + leafCellMetadataSize)
	if uint64(cellCount) > uint64(maxCellCount) {
		return nil, ErrInvalidCellCount
	}

	slotsEnd := leafNodeHeaderSize + int(cellCount)*slotSize
	slotBytes := page[leafNodeHeaderSize:slotsEnd]
	cells := make([]leafCell, 0, int(cellCount))

	for i := 0; i < int(cellCount); i++ {
		slotStart := i * slotSize
		cellOffset := binary.LittleEndian.Uint32(slotBytes[slotStart : slotStart+slotSize])
		pointsIntoHeaderOrSlots := uint64(cellOffset) < uint64(slotsEnd)
		pointsOutsidePage := uint64(cellOffset) >= uint64(len(page))
		if pointsIntoHeaderOrSlots || pointsOutsidePage {
			return nil, ErrInvalidCellOffset
		}

		cell, err := decodeLeafCell(page[int(cellOffset):])
		if err != nil {
			return nil, err
		}
		cells = append(cells, cell)
	}

	return cells, nil
}

func decodeLeafCell(cellBytes []byte) (leafCell, error) {
	if len(cellBytes) < leafCellMetadataSize {
		return leafCell{}, ErrPageEmpty
	}

	keyLength := binary.LittleEndian.Uint32(cellBytes[:keyLengthSize])
	valueLength := binary.LittleEndian.Uint32(cellBytes[keyLengthSize:leafCellMetadataSize])
	availablePayloadBytes := len(cellBytes) - leafCellMetadataSize
	if uint64(keyLength) > uint64(availablePayloadBytes) {
		return leafCell{}, ErrInvalidKeyLength
	}

	availableValueBytes := availablePayloadBytes - int(keyLength)
	if uint64(valueLength) > uint64(availableValueBytes) {
		return leafCell{}, ErrInvalidValueLength
	}

	keyStart := leafCellMetadataSize
	keyEnd := keyStart + int(keyLength)
	valueEnd := keyEnd + int(valueLength)
	keyCopy := bytes.Clone(cellBytes[keyStart:keyEnd])
	valueCopy := bytes.Clone(cellBytes[keyEnd:valueEnd])
	return leafCell{key: keyCopy, value: valueCopy}, nil
}

func (n *leafNode) encode(blockSize int) ([]byte, error) {
	if err := n.checkPageCapacity(blockSize); err != nil {
		return nil, err
	}

	page := make([]byte, blockSize)
	if err := n.encodeHeader(page); err != nil {
		return nil, err
	}
	n.encodeCells(page)

	return page, nil
}

func (n *leafNode) checkPageCapacity(blockSize int) error {
	if blockSize < leafNodeHeaderSize {
		return ErrInvalidBlockSize
	}

	remainingPageBytes := blockSize - leafNodeHeaderSize
	for _, cell := range n.cells {
		availablePayloadBytes := remainingPageBytes - leafCellMetadataSize - slotSize
		if len(cell.key) > availablePayloadBytes {
			return ErrNodeTooLarge
		}
		if len(cell.value) > availablePayloadBytes-len(cell.key) {
			return ErrNodeTooLarge
		}
		remainingPageBytes -= leafCellMetadataSize + slotSize + len(cell.key) + len(cell.value)
	}

	return nil
}

func (n *leafNode) encodeHeader(page []byte) error {
	header := leafPageHeader{
		Kind:         leafNodeKind,
		CellCount:    uint32(len(n.cells)),
		ParentPageId: n.parent,
		PrevPageId:   n.prev,
		NextPageId:   n.next,
	}
	_, err := binary.Encode(page, binary.LittleEndian, header)
	return err
}

func (n *leafNode) encodeCells(page []byte) {
	cellStart := len(page)
	for i, cell := range n.cells {
		cellByteCount := leafCellMetadataSize + len(cell.key) + len(cell.value)
		cellStart -= cellByteCount
		cell.encodeTo(page[cellStart : cellStart+cellByteCount])

		slotStart := leafNodeHeaderSize + i*slotSize
		binary.LittleEndian.PutUint32(page[slotStart:slotStart+slotSize], uint32(cellStart))
	}
}

func (c leafCell) encodeTo(cellBytes []byte) {
	keyStart := leafCellMetadataSize
	keyEnd := keyStart + len(c.key)
	valueEnd := keyEnd + len(c.value)

	keyLengthField := cellBytes[:keyLengthSize]
	valueLengthField := cellBytes[keyLengthSize:leafCellMetadataSize]
	keyBytes := cellBytes[keyStart:keyEnd]
	valueBytes := cellBytes[keyEnd:valueEnd]

	binary.LittleEndian.PutUint32(keyLengthField, uint32(len(c.key)))
	binary.LittleEndian.PutUint32(valueLengthField, uint32(len(c.value)))
	copy(keyBytes, c.key)
	copy(valueBytes, c.value)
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
	slotBytes := page[internalNodeHeaderSize:slotsEnd]
	cells := make([]internalCell, 0, int(cellCount))

	for i := 0; i < int(cellCount); i++ {
		slotStart := i * slotSize
		cellOffset := binary.LittleEndian.Uint32(slotBytes[slotStart : slotStart+slotSize])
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
	for _, cell := range n.cells {
		if len(cell.key) > remainingPageBytes-internalCellMetadataSize-slotSize {
			return ErrNodeTooLarge
		}
		remainingPageBytes -= internalCellMetadataSize + slotSize + len(cell.key)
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
