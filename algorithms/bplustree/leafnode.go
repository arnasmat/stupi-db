package bplustree

import (
	"bytes"
	"encoding/binary"
	"slices"
)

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
	leafNodeKind         byte  = 1
	leafNodeHeaderSize   int64 = 1 + 4 + 8 + 8 + 8
	leafCellMetadataSize       = keyLengthSize + valueLengthSize
)

type leafPageHeader struct {
	Kind         byte
	CellCount    uint32
	ParentPageId pageId
	PrevPageId   pageId
	NextPageId   pageId
}

// todo: probably possible to do search without decoding? may be ab it more
// efficient. investigate later on (if we ahve time :D)
func (n *leafNode) findKey(key []byte) (value []byte, found bool) {
	index, found := slices.BinarySearchFunc(n.cells, key,
		func(cell leafCell, target []byte) int {
			return bytes.Compare(cell.key, target)
		})

	if !found {
		return nil, false
	}

	return n.cells[index].value, true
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
	pageByteCount := int64(len(page))
	maxCellCount := (pageByteCount - leafNodeHeaderSize) / (slotSize + leafCellMetadataSize)
	if int64(cellCount) > maxCellCount {
		return nil, ErrInvalidCellCount
	}

	slotsEnd := leafNodeHeaderSize + int64(cellCount)*slotSize
	slotBytes := page[leafNodeHeaderSize:slotsEnd]
	cells := make([]leafCell, 0, cellCount)

	for i := range cellCount {
		slotStart := int64(i) * slotSize
		cellOffset := int64(binary.LittleEndian.Uint32(slotBytes[slotStart : slotStart+slotSize]))
		pointsIntoHeaderOrSlots := cellOffset < slotsEnd
		pointsOutsidePage := cellOffset >= pageByteCount
		if pointsIntoHeaderOrSlots || pointsOutsidePage {
			return nil, ErrInvalidCellOffset
		}

		cell, err := decodeLeafCell(page[cellOffset:])
		if err != nil {
			return nil, err
		}
		cells = append(cells, cell)
	}

	return cells, nil
}

func decodeLeafCell(cellBytes []byte) (leafCell, error) {
	if int64(len(cellBytes)) < leafCellMetadataSize {
		return leafCell{}, ErrPageEmpty
	}

	keyLength := int64(binary.LittleEndian.Uint32(cellBytes[:keyLengthSize]))
	valueLength := int64(binary.LittleEndian.Uint32(cellBytes[keyLengthSize:leafCellMetadataSize]))
	availablePayloadBytes := int64(len(cellBytes)) - leafCellMetadataSize
	if keyLength > availablePayloadBytes {
		return leafCell{}, ErrInvalidKeyLength
	}

	availableValueBytes := availablePayloadBytes - keyLength
	if valueLength > availableValueBytes {
		return leafCell{}, ErrInvalidValueLength
	}

	keyStart := leafCellMetadataSize
	keyEnd := keyStart + keyLength
	valueEnd := keyEnd + valueLength
	keyCopy := bytes.Clone(cellBytes[keyStart:keyEnd])
	valueCopy := bytes.Clone(cellBytes[keyEnd:valueEnd])
	return leafCell{key: keyCopy, value: valueCopy}, nil
}

func (n *leafNode) encode(blockSize uint32) ([]byte, error) {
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

func (n *leafNode) checkPageCapacity(blockSize uint32) error {
	if int64(blockSize) < leafNodeHeaderSize {
		return ErrInvalidBlockSize
	}

	remainingPageBytes := int64(blockSize) - leafNodeHeaderSize
	for _, cell := range n.cells {
		availablePayloadBytes := remainingPageBytes - leafCellMetadataSize - slotSize
		keyByteCount := int64(len(cell.key))
		valueByteCount := int64(len(cell.value))
		if keyByteCount > availablePayloadBytes {
			return ErrNodeTooLarge
		}
		if valueByteCount > availablePayloadBytes-keyByteCount {
			return ErrNodeTooLarge
		}
		remainingPageBytes -= leafCellMetadataSize + slotSize + keyByteCount + valueByteCount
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
	cellStart := int64(len(page))
	slotStart := leafNodeHeaderSize
	for _, cell := range n.cells {
		cellByteCount := leafCellMetadataSize + int64(len(cell.key)) + int64(len(cell.value))
		cellStart -= cellByteCount
		cell.encodeTo(page[cellStart : cellStart+cellByteCount])

		binary.LittleEndian.PutUint32(page[slotStart:slotStart+slotSize], uint32(cellStart))
		slotStart += slotSize
	}
}

func (c leafCell) encodeTo(cellBytes []byte) {
	keyStart := leafCellMetadataSize
	keyEnd := keyStart + int64(len(c.key))
	valueEnd := keyEnd + int64(len(c.value))

	keyLengthField := cellBytes[:keyLengthSize]
	valueLengthField := cellBytes[keyLengthSize:leafCellMetadataSize]
	keyBytes := cellBytes[keyStart:keyEnd]
	valueBytes := cellBytes[keyEnd:valueEnd]

	binary.LittleEndian.PutUint32(keyLengthField, uint32(len(c.key)))
	binary.LittleEndian.PutUint32(valueLengthField, uint32(len(c.value)))
	copy(keyBytes, c.key)
	copy(valueBytes, c.value)
}
