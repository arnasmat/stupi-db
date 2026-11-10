package bplustree

// kinda like a "transaction" object, so we dont have halfway changed objects if smt runs into an error halfway
// but this is jut for 1 operation, not real transactions
type putOperation struct {
	tree                   *BpTree
	pendingNodes           map[pageId]node
	root                   pageId
	pageCount              uint64
	remainingFreePageCount uint64
}

func (t *BpTree) storeNode(id pageId, n node) error {
	page, err := n.encode(t.blockSize)
	if err != nil {
		return err
	}
	return t.pager.storeBlock(id, page)
}

func (op *putOperation) createRightLeaf(leftId pageId, left *leafNode, rightCells []leafCell) (pageId, error) {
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

func (op *putOperation) insertSeparatorIntoParent(parentId pageId, separator []byte, rightId pageId) error {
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

func (op *putOperation) createRightInternalNode(parentId, firstChild pageId, rightCells []internalCell) (pageId, error) {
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

func (op *putOperation) createNewRoot(separator []byte, rightId pageId) error {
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
	return nil
}

func (op *putOperation) getFreePageId() (pageId, error) {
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

func (op *putOperation) loadNodeForUpdate(id pageId) (node, error) {
	if n, ok := op.pendingNodes[id]; ok {
		return n, nil
	}
	page, err := op.tree.pager.readBlock(id)
	if err != nil {
		return nil, err
	}
	n, err := decodeNode(page)
	if err != nil {
		return nil, err
	}
	op.pendingNodes[id] = n
	return n, nil
}

func (op *putOperation) updateParentId(childId, parentId pageId) error {
	n, err := op.loadNodeForUpdate(childId)
	if err != nil {
		return err
	}
	switch n := n.(type) {
	case *leafNode:
		n.parent = parentId
	case *internalNode:
		n.parent = parentId
	default:
		return ErrInvalidNodeKind
	}
	return nil
}

func (op *putOperation) applyOperationToTree() error {
	pages := make(map[pageId][]byte, len(op.pendingNodes))
	for id, n := range op.pendingNodes {
		page, err := n.encode(op.tree.blockSize)
		if err != nil {
			return err
		}
		pages[id] = page
	}
	for id, page := range pages {
		if err := op.tree.pager.storeBlock(id, page); err != nil {
			return err
		}
	}

	if op.root != op.tree.root {
		op.tree.level++
	}
	op.tree.root = op.root
	op.tree.pageCount = op.pageCount
	op.tree.freeBlocks = op.tree.freeBlocks[:op.remainingFreePageCount]
	return nil
}
