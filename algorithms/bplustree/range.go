package bplustree

import "bytes"

func (t *BpTree) collectRangeEntries(leaf *leafNode, startCellIndex int, endKey []byte) (entries []Entry, err error) {
	cellIndex := startCellIndex
	for leavesRead := uint64(0); leaf != nil; leavesRead++ {
		if leavesRead >= t.pageCount {
			return nil, ErrInvalidPageId
		}
		for _, cell := range leaf.cells[cellIndex:] {
			if endKey != nil && bytes.Compare(cell.key, endKey) > 0 {
				return entries, nil
			}
			entries = append(entries, Entry{Key: cell.key, Value: cell.value})
			if endKey != nil && bytes.Equal(cell.key, endKey) {
				return entries, nil
			}
		}

		leaf, err = t.readNextLeaf(leaf)
		if err != nil {
			return nil, err
		}
		cellIndex = 0
	}
	return entries, nil
}

func (t *BpTree) collectPageEntries(leaf *leafNode, startCellIndex, pageSize int) (entries []Entry, hasMore bool, err error) {
	cellIndex := startCellIndex
	for leavesRead := uint64(0); leaf != nil; leavesRead++ {
		if leavesRead >= t.pageCount {
			return nil, false, ErrInvalidPageId
		}
		for _, cell := range leaf.cells[cellIndex:] {
			if len(entries) == pageSize {
				return entries, true, nil
			}
			entries = append(entries, Entry{Key: cell.key, Value: cell.value})
		}

		leaf, err = t.readNextLeaf(leaf)
		if err != nil {
			return nil, false, err
		}
		cellIndex = 0
	}
	return entries, false, nil
}

func (t *BpTree) readNextLeaf(leaf *leafNode) (*leafNode, error) {
	if leaf.next == invalidPageId {
		return nil, nil
	}
	if uint64(leaf.next) >= t.pageCount {
		return nil, ErrInvalidPageId
	}
	n, err := t.readAndDecodeNode(leaf.next)
	if err != nil {
		return nil, err
	}
	nextLeaf, isLeaf := n.(*leafNode)
	if !isLeaf {
		return nil, ErrInvalidNodeKind
	}
	return nextLeaf, nil
}
