package bplustree

import "slices"

const minInternalSeparators = 1

func (op *treeOperation) rebalanceInternal(internalId pageId) error {
	for internalId != op.root {
		current, err := op.loadInternalForUpdate(internalId)
		if err != nil {
			return err
		}
		if len(current.cells) >= minInternalSeparators {
			return nil
		}

		parentId := current.parent
		parent, err := op.loadInternalForUpdate(parentId)
		if err != nil {
			return err
		}

		parentHasOnlyOneChild := len(parent.cells) == 0
		if parentHasOnlyOneChild {
			if err := op.rebalanceInternal(parentId); err != nil {
				return err
			}
			nodeWasFreed := slices.Contains(op.freedPageIds, internalId)
			if nodeWasFreed {
				return nil
			}
			continue
		}

		childIndex, found := parent.findChildIndex(internalId)
		if !found {
			return ErrInvalidPageId
		}
		borrowed, err := op.borrowForInternal(current, parent, childIndex)
		if err != nil {
			return err
		}
		if borrowed {
			return nil
		}

		merged, err := op.mergeInternal(current, parent, childIndex)
		if err != nil {
			return err
		}
		if !merged {
			return ErrNodeTooLarge
		}
		internalId = parentId
	}
	return op.shrinkRoot()
}

func (op *treeOperation) borrowForInternal(current *internalNode, parent *internalNode, childIndex int) (bool, error) {
	hasLeftSibling := childIndex > 0
	hasRightSibling := childIndex+1 < len(parent.cells)+1

	if hasLeftSibling {
		borrowed, err := op.tryBorrowInternalFromLeft(current, parent, childIndex)
		if err != nil {
			return false, err
		}
		if borrowed {
			return true, nil
		}
	}

	if hasRightSibling {
		borrowed, err := op.tryBorrowInternalFromRight(current, parent, childIndex)
		if err != nil {
			return false, err
		}
		if borrowed {
			return true, nil
		}
	}
	return false, nil
}

func (op *treeOperation) tryBorrowInternalFromLeft(current *internalNode, parent *internalNode, childIndex int) (bool, error) {
	leftChildIndex := childIndex - 1
	left, err := op.loadInternalForUpdate(parent.childAt(leftChildIndex))
	if err != nil {
		return false, err
	}

	leftSeparatorsAfterBorrow := len(left.cells) - 1
	if leftSeparatorsAfterBorrow < minInternalSeparators {
		return false, nil
	}

	parentSeparator := parent.cells[childIndex-1].key
	movedChildId, replacementSeparator := current.borrowFromLeft(left, parentSeparator)
	parent.setSeparatorBeforeChild(childIndex, replacementSeparator)
	if err := op.updateParentId(movedChildId, parent.childAt(childIndex)); err != nil {
		return false, err
	}
	return true, nil
}

func (op *treeOperation) tryBorrowInternalFromRight(current *internalNode, parent *internalNode, childIndex int) (bool, error) {
	rightChildIndex := childIndex + 1
	right, err := op.loadInternalForUpdate(parent.childAt(rightChildIndex))
	if err != nil {
		return false, err
	}

	rightSeparatorsAfterBorrow := len(right.cells) - 1
	if rightSeparatorsAfterBorrow < minInternalSeparators {
		return false, nil
	}

	parentSeparator := parent.cells[childIndex].key
	movedChildId, replacementSeparator := current.borrowFromRight(right, parentSeparator)
	parent.setSeparatorBeforeChild(rightChildIndex, replacementSeparator)
	if err := op.updateParentId(movedChildId, parent.childAt(childIndex)); err != nil {
		return false, err
	}
	return true, nil
}

func (op *treeOperation) mergeInternal(current *internalNode, parent *internalNode, childIndex int) (bool, error) {
	hasLeftSibling := childIndex > 0
	hasRightSibling := childIndex+1 < len(parent.cells)+1

	if hasLeftSibling {
		merged, err := op.tryMergeInternalWithLeft(current, parent, childIndex)
		if err != nil {
			return false, err
		}
		if merged {
			return true, nil
		}
	}

	if hasRightSibling {
		merged, err := op.tryMergeInternalWithRight(current, parent, childIndex)
		if err != nil {
			return false, err
		}
		if merged {
			return true, nil
		}
	}
	return false, nil
}

func (op *treeOperation) tryMergeInternalWithLeft(current *internalNode, parent *internalNode, childIndex int) (bool, error) {
	leftChildIndex := childIndex - 1
	leftId := parent.childAt(leftChildIndex)
	left, err := op.loadInternalForUpdate(leftId)
	if err != nil {
		return false, err
	}

	parentSeparator := parent.cells[childIndex-1].key
	merged, err := left.tryMergeWithRight(current, parentSeparator, op.tree.blockSize)
	if err != nil {
		return false, err
	}
	if !merged {
		return false, nil
	}

	if err := op.updateChildrenParentIds(current, leftId); err != nil {
		return false, err
	}
	removedId := parent.childAt(childIndex)
	parent.cells = slices.Delete(parent.cells, childIndex-1, childIndex)
	op.releasePage(removedId)
	return true, nil
}

func (op *treeOperation) tryMergeInternalWithRight(current *internalNode, parent *internalNode, childIndex int) (bool, error) {
	rightChildIndex := childIndex + 1
	rightId := parent.childAt(rightChildIndex)
	right, err := op.loadInternalForUpdate(rightId)
	if err != nil {
		return false, err
	}

	parentSeparator := parent.cells[childIndex].key
	merged, err := current.tryMergeWithRight(right, parentSeparator, op.tree.blockSize)
	if err != nil {
		return false, err
	}
	if !merged {
		return false, nil
	}

	if err := op.updateChildrenParentIds(right, parent.childAt(childIndex)); err != nil {
		return false, err
	}
	parent.cells = slices.Delete(parent.cells, rightChildIndex-1, rightChildIndex)
	op.releasePage(rightId)
	return true, nil
}

func (op *treeOperation) updateChildrenParentIds(source *internalNode, newParentId pageId) error {
	if err := op.updateParentId(source.firstChild, newParentId); err != nil {
		return err
	}
	for _, cell := range source.cells {
		if err := op.updateParentId(cell.rightChild, newParentId); err != nil {
			return err
		}
	}
	return nil
}

func (op *treeOperation) loadInternalForUpdate(id pageId) (*internalNode, error) {
	n, err := op.loadNodeForUpdate(id)
	if err != nil {
		return nil, err
	}
	internal, ok := n.(*internalNode)
	if !ok {
		return nil, ErrInvalidNodeKind
	}
	return internal, nil
}
