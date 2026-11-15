package bplustree

func (op *treeOperation) createRightLeaf(leftId pageId, left *leafNode, rightCells []leafCell) (pageId, error) {
	rightId, err := op.getFreePageId()
	if err != nil {
		return invalidPageId, err
	}
	right := &leafNode{
		parent: left.parent,
		prev:   leftId,
		next:   left.next,
		cells:  rightCells,
	}
	op.pendingNodes[rightId] = right
	left.next = rightId

	if right.next != invalidPageId {
		n, err := op.loadNodeForUpdate(right.next)
		if err != nil {
			return invalidPageId, err
		}
		nextLeaf, ok := n.(*leafNode)
		if !ok {
			return invalidPageId, ErrInvalidNodeKind
		}
		nextLeaf.prev = rightId
	}
	return rightId, nil
}

func (op *treeOperation) insertSeparatorIntoParent(parentId pageId, separator []byte, rightId pageId) error {
	if parentId == invalidPageId {
		return op.createNewRoot(separator, rightId)
	}

	n, err := op.loadNodeForUpdate(parentId)
	if err != nil {
		return err
	}
	parent, ok := n.(*internalNode)
	if !ok {
		return ErrInvalidNodeKind
	}
	split, err := parent.insertAndSplit(separator, rightId, op.tree.blockSize)
	if err != nil {
		return err
	}
	if split == nil {
		return nil
	}

	newRightId, err := op.createRightInternalNode(parent.parent, split.rightFirstChild, split.rightCells)
	if err != nil {
		return err
	}
	return op.insertSeparatorIntoParent(parent.parent, split.separator, newRightId)
}

func (op *treeOperation) createRightInternalNode(parentId, firstChild pageId, rightCells []internalCell) (pageId, error) {
	rightId, err := op.getFreePageId()
	if err != nil {
		return invalidPageId, err
	}
	right := &internalNode{
		parent:     parentId,
		firstChild: firstChild,
		cells:      rightCells,
	}
	op.pendingNodes[rightId] = right

	if err := op.updateParentId(right.firstChild, rightId); err != nil {
		return invalidPageId, err
	}
	for _, cell := range right.cells {
		if err := op.updateParentId(cell.rightChild, rightId); err != nil {
			return invalidPageId, err
		}
	}
	return rightId, nil
}

func (op *treeOperation) createNewRoot(separator []byte, rightId pageId) error {
	rootId, err := op.getFreePageId()
	if err != nil {
		return err
	}
	op.pendingNodes[rootId] = &internalNode{
		parent:     invalidPageId,
		firstChild: op.root,
		cells:      []internalCell{{key: separator, rightChild: rightId}},
	}
	if err := op.updateParentId(op.root, rootId); err != nil {
		return err
	}
	if err := op.updateParentId(rightId, rootId); err != nil {
		return err
	}
	op.root = rootId
	op.level++
	return nil
}

func (op *treeOperation) getFreePageId() (pageId, error) {
	id := pageId(op.pageCount)
	if op.remainingFreePageCount > 0 {
		id = op.tree.freeBlocks[op.remainingFreePageCount-1]
	}
	if _, err := op.tree.pager.pageOffset(id); err != nil {
		return invalidPageId, err
	}
	if op.remainingFreePageCount > 0 {
		op.remainingFreePageCount--
	} else {
		op.pageCount++
	}
	return id, nil
}
