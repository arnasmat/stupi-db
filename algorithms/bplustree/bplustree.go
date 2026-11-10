package bplustree

import (
	"errors"
	"fmt"
	"math"
	"os"
)

const invalidPageId pageId = math.MaxUint64

type pageId uint64

type BpTree struct {
	file       *os.File
	level      uint32
	root       pageId
	pageCount  uint64
	pager      *pager
	freeBlocks freeList
	blockSize  uint32
}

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
		file:       file,
		pager:      pager,
		pageCount:  header.pageCount,
		freeBlocks: freeList,
		root:       header.root,
		blockSize:  header.blockSize,
		level:      header.level,
	}

	return tree, nil
}

func (tree *BpTree) Close() error {
	if err := tree.pager.writeModifiedBlocks(); err != nil {
		return err
	}

	if err := tree.writeBoot(); err != nil {
		return err
	}

	if err := tree.file.Close(); err != nil {
		return err
	}

	return nil
}

// todo: impl
//  get(key), X
//  delete(key),
//  put(key, value),
//  getRange(startKey, endKey),
//  traverse(startKey, pageSize): cursor,
//  continue(cursor)`

func (t *BpTree) Get(key []byte) ([]byte, bool, error) {
	_, leaf, err := t.findLeaf(key)
	if err != nil {
		return nil, false, err
	}

	value, found := leaf.findKey(key)
	return value, found, nil
}

const maxKeySize = 100

var (
	ErrKeyTooLong = fmt.Errorf("key can not exceed %d", maxKeySize)
)

// Put inserts or replaces an entry and copies its bytes before returning.
// Success updates the cache; Close writes cached pages and metadata to disk.
func (t *BpTree) Put(key, value []byte) error {
	if len(key) > maxKeySize {
		return ErrKeyTooLong
	}

	entrySize := slotSize + leafCellMetadataSize +
		int64(len(key)) + int64(len(value))
	maxEntrySize := int64((t.blockSize - leafNodeHeaderSize) / 4)
	if entrySize > maxEntrySize {
		return fmt.Errorf("key and value len combined can not exceed %d", maxEntrySize)
	}

	leafId, leaf, err := t.findLeaf(key)
	if err != nil {
		return err
	}
	split, err := leaf.addNewValueOrSplit(key, value, t.blockSize)
	if err != nil {
		return err
	}
	if split == nil {
		return t.storeNode(leafId, leaf)
	}
	operation := &putOperation{
		tree:                   t,
		pendingNodes:           map[pageId]node{leafId: leaf},
		root:                   t.root,
		pageCount:              t.pageCount,
		remainingFreePageCount: uint64(len(t.freeBlocks)),
	}
	rightId, err := operation.createRightLeaf(leafId, leaf, split.rightCells)
	if err != nil {
		return err
	}
	if err := operation.insertSeparatorIntoParent(leaf.parent, split.separator, rightId); err != nil {
		return err
	}
	return operation.applyOperationToTree()
}

func (t *BpTree) findLeaf(key []byte) (pageId, *leafNode, error) {
	currentPageId := t.root

	for {
		page, err := t.pager.readBlock(currentPageId)
		if err != nil {
			return invalidPageId, nil, err
		}

		decoded, err := decodeNode(page)
		if err != nil {
			return invalidPageId, nil, err
		}

		switch n := decoded.(type) {
		case *internalNode:
			currentPageId = n.findChild(key)

		case *leafNode:
			return currentPageId, n, nil

		default:
			return invalidPageId, nil, ErrInvalidNodeKind
		}
	}
}
