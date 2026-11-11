package bplustree

import "slices"

// kinda like a "transaction" object, so we dont have halfway changed objects if smt runs into an error halfway
// but this is jut for 1 operation, not real transactions
type treeOperation struct {
	tree                   *BpTree
	pendingNodes           map[pageId]node
	root                   pageId
	level                  uint32
	pageCount              uint64
	remainingFreePageCount uint64
	freedPageIds           []pageId
}

func (t *BpTree) storeNode(id pageId, n node) error {
	page, err := n.encode(t.blockSize)
	if err != nil {
		return err
	}
	return t.pager.storeBlock(id, page)
}

func (op *treeOperation) borrowForLeaf(leaf *leafNode, parent *internalNode, childIndex int) (bool, error) {
	hasLeftSibling := childIndex > 0
	hasRightSibling := childIndex+1 < len(parent.cells)+1

	if hasLeftSibling {
		borrowed, err := op.tryBorrowFromLeft(leaf, parent, childIndex)
		if err != nil {
			return false, err
		}
		if borrowed {
			return true, nil
		}
	}

	if hasRightSibling {
		borrowed, err := op.tryBorrowFromRight(leaf, parent, childIndex)
		if err != nil {
			return false, err
		}
		if borrowed {
			return true, nil
		}
	}

	return false, nil
}

// todo: cj galima simplifyint kazkaip? kzn gal su kokiu lambda butu verta pabandyt? db laiko neturiu knistis.
// badnziau sita makint ncier bet nepavyko xd
func (op *treeOperation) tryBorrowFromLeft(leaf *leafNode, parent *internalNode, childIndex int) (bool, error) {
	leftChildIndex := childIndex - 1
	left, err := op.loadLeafForUpdate(parent.childAt(leftChildIndex))
	if err != nil {
		return false, err
	}

	recordsToBorrow := minLeafRecords - len(leaf.cells)
	leftRecordsAfterBorrow := len(left.cells) - recordsToBorrow
	if leftRecordsAfterBorrow < minLeafRecords {
		return false, nil
	}

	leaf.borrowFromLeft(left, recordsToBorrow)
	parent.setSeparatorBeforeChild(childIndex, leaf.cells[0].key)
	return true, nil
}

func (op *treeOperation) tryBorrowFromRight(leaf *leafNode, parent *internalNode, childIndex int) (bool, error) {
	rightChildIndex := childIndex + 1
	right, err := op.loadLeafForUpdate(parent.childAt(rightChildIndex))
	if err != nil {
		return false, err
	}

	recordsToBorrow := minLeafRecords - len(leaf.cells)
	rightRecordsAfterBorrow := len(right.cells) - recordsToBorrow
	if rightRecordsAfterBorrow < minLeafRecords {
		return false, nil
	}

	leaf.borrowFromRight(right, recordsToBorrow)
	parent.setSeparatorBeforeChild(rightChildIndex, right.cells[0].key)
	return true, nil
}

func (op *treeOperation) mergeLeaf(leaf *leafNode, parent *internalNode, childIndex int) (bool, error) {
	hasLeftSibling := childIndex > 0
	hasRightSibling := childIndex+1 < len(parent.cells)+1

	if hasLeftSibling {
		merged, err := op.tryMergeWithLeft(leaf, parent, childIndex)
		if err != nil {
			return false, err
		}
		if merged {
			return true, nil
		}
	}

	if hasRightSibling {
		merged, err := op.tryMergeWithRight(leaf, parent, childIndex)
		if err != nil {
			return false, err
		}
		if merged {
			return true, nil
		}
	}

	return false, nil
}

func (op *treeOperation) tryMergeWithLeft(leaf *leafNode, parent *internalNode, childIndex int) (bool, error) {
	leftId := parent.childAt(childIndex - 1)
	left, err := op.loadLeafForUpdate(leftId)
	if err != nil {
		return false, err
	}

	merged, err := left.tryMergeWithRight(leaf, op.tree.blockSize)
	if err != nil {
		return false, err
	}
	if !merged {
		return false, nil
	}

	if err := op.linkLeaves(leftId, leaf.next); err != nil {
		return false, err
	}
	leafId := parent.childAt(childIndex)
	parent.cells = slices.Delete(parent.cells, childIndex-1, childIndex)
	op.releasePage(leafId)
	return true, nil
}

func (op *treeOperation) tryMergeWithRight(leaf *leafNode, parent *internalNode, childIndex int) (bool, error) {
	rightChildIndex := childIndex + 1
	rightId := parent.childAt(rightChildIndex)
	right, err := op.loadLeafForUpdate(rightId)
	if err != nil {
		return false, err
	}

	merged, err := leaf.tryMergeWithRight(right, op.tree.blockSize)
	if err != nil {
		return false, err
	}
	if !merged {
		return false, nil
	}

	leafId := parent.childAt(childIndex)
	if err := op.linkLeaves(leafId, right.next); err != nil {
		return false, err
	}
	parent.cells = slices.Delete(parent.cells, rightChildIndex-1, rightChildIndex)
	op.releasePage(rightId)
	return true, nil
}

func (op *treeOperation) linkLeaves(leftId, rightId pageId) error {
	left, err := op.loadLeafForUpdate(leftId)
	if err != nil {
		return err
	}
	left.next = rightId

	if rightId != invalidPageId {
		right, err := op.loadLeafForUpdate(rightId)
		if err != nil {
			return err
		}
		right.prev = leftId
	}
	return nil
}

func (op *treeOperation) releasePage(id pageId) {
	delete(op.pendingNodes, id)
	op.freedPageIds = append(op.freedPageIds, id)
}

func (op *treeOperation) shrinkRoot() error {
	for {
		n, err := op.loadNodeForUpdate(op.root)
		if err != nil {
			return err
		}
		root, isInternal := n.(*internalNode)
		if !isInternal || len(root.cells) != 0 {
			return nil
		}

		newRoot := root.firstChild
		if err := op.updateParentId(newRoot, invalidPageId); err != nil {
			return err
		}
		op.releasePage(op.root)
		op.root = newRoot
		op.level--
	}
}

func (op *treeOperation) loadLeafForUpdate(id pageId) (*leafNode, error) {
	n, err := op.loadNodeForUpdate(id)
	if err != nil {
		return nil, err
	}
	leaf, ok := n.(*leafNode)
	if !ok {
		return nil, ErrInvalidNodeKind
	}
	return leaf, nil
}

func (op *treeOperation) loadNodeForUpdate(id pageId) (node, error) {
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

func (op *treeOperation) updateParentId(childId, parentId pageId) error {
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

func (op *treeOperation) applyOperationToTree() error {
	pages := make(map[pageId][]byte, len(op.pendingNodes))
	for id, n := range op.pendingNodes {
		if _, err := op.tree.pager.pageOffset(id); err != nil {
			return err
		}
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

	for _, id := range op.freedPageIds {
		delete(op.tree.pager.blocks, id)
	}
	op.tree.root = op.root
	op.tree.level = op.level
	op.tree.pageCount = op.pageCount
	op.tree.freeBlocks = append(op.tree.freeBlocks[:op.remainingFreePageCount], op.freedPageIds...)
	return nil
}
