package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sync"
)

const invalidPageId pageId = math.MaxUint64

type pageId uint64

type BpTree struct {
	mu           sync.RWMutex
	file         *os.File
	level        uint32
	root         pageId
	pageCount    uint64
	pager        *pager
	freeBlocks   freeList
	blockSize    uint32
	appliedIndex uint64
}

type Entry struct {
	Key   []byte
	Value []byte
}

type TraversalResult struct {
	Entries []Entry
	HasMore bool
}

var (
	ErrInvalidPageSize = errors.New("traversal page size must be greater than zero")
	ErrInvalidCursor   = errors.New("invalid cursor")
)

var ErrFileExists = errors.New("tree file already exists, use open instead")

func Create(path string, blockSize uint32) (*BpTree, error) {
	if int64(blockSize) < leafNodeHeaderSize {
		return nil, ErrInvalidBlockSize
	}

	emptyRoot := &leafNode{
		parent: invalidPageId,
		prev:   invalidPageId,
		next:   invalidPageId,
	}
	rootPage, err := emptyRoot.encode(blockSize)
	if err != nil {
		return nil, err
	}

	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	pager := newPager(f, blockSize)

	if err := pager.storeBlock(0, rootPage); err != nil {
		f.Close()
		return nil, err
	}
	if err := pager.writeModifiedBlocks(); err != nil {
		f.Close()
		return nil, err
	}

	t := &BpTree{
		file:       f,
		pager:      pager,
		blockSize:  blockSize,
		level:      1,
		root:       0,
		pageCount:  1,
		freeBlocks: freeList{},
	}

	if err := t.writeBoot(); err != nil {
		f.Close()
		return nil, err
	}

	return t, nil
}

func Open(path string) (*BpTree, error) {
	header, freeList, err := readBoot(path)
	if err != nil {
		return nil, err
	}

	file, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}

	pager := newPager(file, header.blockSize)

	tree := &BpTree{
		file:         file,
		pager:        pager,
		pageCount:    header.pageCount,
		freeBlocks:   freeList,
		root:         header.root,
		blockSize:    header.blockSize,
		level:        header.level,
		appliedIndex: header.appliedIndex,
	}

	return tree, nil
}

func (tree *BpTree) BlockSize() uint32 {
	return tree.blockSize
}

func (tree *BpTree) Abort() error {
	return tree.file.Close()
}

// Sync persists cached pages and tree metadata without closing the tree.
func (tree *BpTree) Sync() error {
	tree.mu.Lock()
	defer tree.mu.Unlock()

	return tree.sync()
}

func (tree *BpTree) sync() error {
	if err := tree.pager.writeModifiedBlocks(); err != nil {
		return err
	}
	return tree.writeBoot()
}

func (tree *BpTree) Close() error {
	tree.mu.Lock()
	defer tree.mu.Unlock()

	if err := tree.sync(); err != nil {
		return err
	}
	return tree.file.Close()
}

func (t *BpTree) Get(key []byte) ([]byte, bool, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	_, leaf, err := t.findLeaf(key)
	if err != nil {
		return nil, false, err
	}

	value, found := leaf.findKey(key)
	return value, found, nil
}

func (t *BpTree) GetRange(startKey, endKey []byte) ([]Entry, error) {
	startAfterEnd := startKey != nil && endKey != nil && bytes.Compare(startKey, endKey) > 0
	if startAfterEnd {
		return nil, nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	_, leaf, err := t.findLeaf(startKey)
	if err != nil {
		return nil, err
	}
	startCellIndex, _ := slices.BinarySearchFunc(leaf.cells, startKey,
		func(cell leafCell, target []byte) int {
			return bytes.Compare(cell.key, target)
		})

	return t.collectRangeEntries(leaf, startCellIndex, endKey)
}

func (t *BpTree) Traverse(startKey []byte, pageSize int) (*TraversalResult, *Cursor, error) {
	if pageSize <= 0 {
		return nil, nil, ErrInvalidPageSize
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	_, leaf, err := t.findLeaf(startKey)
	if err != nil {
		return nil, nil, err
	}
	startCellIndex, _ := slices.BinarySearchFunc(leaf.cells, startKey,
		func(cell leafCell, target []byte) int {
			return bytes.Compare(cell.key, target)
		})

	entries, hasMore, err := t.collectPageEntries(leaf, startCellIndex, pageSize)
	if err != nil {
		return nil, nil, err
	}
	result, nextCursor := makeTraversalResult(entries, hasMore, pageSize)
	return result, nextCursor, nil
}

func (t *BpTree) Continue(cursor *Cursor) (*TraversalResult, *Cursor, error) {
	if cursor == nil || cursor.PageSize <= 0 {
		return nil, nil, ErrInvalidCursor
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	_, leaf, err := t.findLeaf(cursor.LastReturnedKey)
	if err != nil {
		return nil, nil, err
	}
	startCellIndex, found := slices.BinarySearchFunc(leaf.cells, cursor.LastReturnedKey,
		func(cell leafCell, target []byte) int {
			return bytes.Compare(cell.key, target)
		})
	if found {
		startCellIndex++
	}

	entries, hasMore, err := t.collectPageEntries(leaf, startCellIndex, cursor.PageSize)
	if err != nil {
		return nil, nil, err
	}
	result, nextCursor := makeTraversalResult(entries, hasMore, cursor.PageSize)
	return result, nextCursor, nil
}

func makeTraversalResult(entries []Entry, hasMore bool, pageSize int) (*TraversalResult, *Cursor) {
	result := &TraversalResult{Entries: entries, HasMore: hasMore}
	if !hasMore {
		return result, nil
	}

	cursor := &Cursor{
		PageSize:        pageSize,
		LastReturnedKey: bytes.Clone(entries[len(entries)-1].Key),
	}
	return result, cursor
}

const maxKeySize = 100

var ErrKeyTooLong = fmt.Errorf("key can not exceed %d", maxKeySize)

// todo: blet galimai cia nera very safe? nes jis ideda value i leaf node, bet jei failina kiti dalykai ir pacios operacijos susiknisa tai realiia nepataiso to value :// ffs
// sugalvot koki geresni modeli sitam ig.. arba bbd kzn

func (t *BpTree) ValidatePut(key, value []byte) error {
	if len(key) > maxKeySize {
		return ErrKeyTooLong
	}
	entrySize := slotSize + leafCellMetadataSize +
		int64(len(key)) + int64(len(value))
	maxEntrySize := int64((t.blockSize - leafNodeHeaderSize) / 4)
	if entrySize > maxEntrySize {
		return fmt.Errorf("key and value len combined can not exceed %d", maxEntrySize)
	}
	return nil
}

func (t *BpTree) Put(key, value []byte) error {
	if err := t.ValidatePut(key, value); err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	leafId, leaf, err := t.findLeaf(key)
	if err != nil {
		return err
	}
	splitData, err := leaf.addNewValueOrSplit(key, value, t.blockSize)
	if err != nil {
		return err
	}

	if splitData == nil {
		return t.storeNode(leafId, leaf)
	}

	operation := &treeOperation{
		tree:                   t,
		pendingNodes:           map[pageId]node{leafId: leaf},
		root:                   t.root,
		level:                  t.level,
		pageCount:              t.pageCount,
		remainingFreePageCount: uint64(len(t.freeBlocks)),
	}
	rightId, err := operation.createRightLeaf(leafId, leaf, splitData.rightCells)
	if err != nil {
		return err
	}
	if err := operation.insertSeparatorIntoParent(leaf.parent, splitData.separator, rightId); err != nil {
		return err
	}

	return operation.applyOperationToTree()
}

var ErrKeyDoesntExist = errors.New("key does not exist, nothing to delete")

const minLeafRecords = 2

func (t *BpTree) Delete(key []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	leafId, childIndex, parent, leaf, err := t.findLeafWithParent(key)
	if err != nil {
		return err
	}

	if err := leaf.removeKey(key); err != nil {
		return err
	}

	// todo: handle deletes in node byte size, not by len. for now tsg sita darau whatever
	if parent == nil || len(leaf.cells) >= minLeafRecords {
		return t.storeNode(leafId, leaf)
	}

	operation := &treeOperation{
		tree: t,
		pendingNodes: map[pageId]node{
			leafId:      leaf,
			leaf.parent: parent,
		},
		root:                   t.root,
		level:                  t.level,
		pageCount:              t.pageCount,
		remainingFreePageCount: uint64(len(t.freeBlocks)),
	}
	leafHasNoSiblings := len(parent.cells) == 0
	if leafHasNoSiblings {
		if err := operation.rebalanceInternal(leaf.parent); err != nil {
			return err
		}
		if operation.root == leafId {
			return operation.applyOperationToTree()
		}
		parent, err = operation.loadInternalForUpdate(leaf.parent)
		if err != nil {
			return err
		}
		var found bool
		childIndex, found = parent.findChildIndex(leafId)
		if !found {
			return ErrInvalidPageId
		}
	}

	borrowed, err := operation.borrowForLeaf(leaf, parent, childIndex)
	if err != nil {
		return err
	}
	if borrowed {
		return operation.applyOperationToTree()
	}

	merged, err := operation.mergeLeaf(leaf, parent, childIndex)
	if err != nil {
		return err
	}
	if merged {
		if err := operation.rebalanceInternal(leaf.parent); err != nil {
			return err
		}
	}
	return operation.applyOperationToTree()
}

func (t *BpTree) findLeaf(key []byte) (pageId, *leafNode, error) {
	leafPageId, _, _, leaf, err := t.findLeafWithParent(key)
	return leafPageId, leaf, err
}

func (t *BpTree) findLeafWithParent(key []byte) (leafPageId pageId, leafIdxInParent int, parent *internalNode, leaf *leafNode, err error) {
	currentPageId := t.root
	var parentNode *internalNode

	for {
		node, err := t.readAndDecodeNode(currentPageId)
		if err != nil {
			return invalidPageId, -1, nil, nil, err
		}

		switch n := node.(type) {
		case *internalNode:
			parentNode = n
			currentPageId, leafIdxInParent = n.findChild(key)

		case *leafNode:
			return currentPageId, leafIdxInParent, parentNode, n, nil

		default:
			return invalidPageId, -1, nil, nil, ErrInvalidNodeKind
		}
	}
}

func (t *BpTree) readAndDecodeNode(pageId pageId) (node, error) {
	page, err := t.pager.readBlock(pageId)
	if err != nil {
		return nil, err
	}
	node, err := decodeNode(page)
	if err != nil {
		return nil, err
	}

	return node, nil
}

func (t *BpTree) AppliedIndex() uint64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.appliedIndex
}

func (t *BpTree) SetAppliedIndex(i uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.appliedIndex = i
}
