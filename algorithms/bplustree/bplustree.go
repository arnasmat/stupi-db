package bplustree

import (
	"errors"
	"math"
	"os"
)

const minCacheNum = 5

const invalidPageId pageId = math.MaxUint64

type pageId uint64

type BpTree struct {
	file       *os.File
	level      int
	root       pageId
	pageCount  uint64
	pager      *pager
	freeBlocks freeList
	blockSize  int
}

var ErrFileExists = errors.New("tree file already exists, use open instead")

const nodeHeaderSize = 40

func Create(path string, blockSize int) (*BpTree, error) {
	if blockSize < leafNodeHeaderSize || uint64(blockSize) > math.MaxUint32 {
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

	pager := newPager(file, int(header.blockSize))

	tree := &BpTree{
		file:       file,
		pager:      pager,
		pageCount:  header.pageCount,
		freeBlocks: freeList,
		root:       header.root,
		blockSize:  int(header.blockSize),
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
