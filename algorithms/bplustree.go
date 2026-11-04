package algorithms

import (
	"errors"
	"os"
)

// Based on https://github.com/begeekmyfriend/bplustree/blob/disk-io/lib/bplustree.c, but with changes

const minCacheNum = 5

const invalidOffset offset = -1

type offset int64

type BpNode struct {
	self   offset
	parent offset
	next   offset
	prev   offset
	isLeaf bool
	// If leaf -> specifies count of entries
	// If internal -> specifies count of children (branches)
	children int
}

type BpTree struct {
	file       *os.File
	level      int
	root       offset
	fileSize   offset
	pager      *pager
	freeBlocks freeList
	blockSize  int
	maxOrder   int
	maxEntries int
}

var ErrFileExists = errors.New("tree file already exists, use open instead")

func Create(path string, blockSize int) (*BpTree, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	pager := newPager(f, blockSize)

	// emptyRootBlock := &BpNode{
	// 	isLeaf:   true,
	// 	children: 0,
	// 	parent:   -1,
	// 	prev:     -1,
	// 	next:     -1,
	// }

	// todo: serialization. for now just write whatever.

	if err := pager.storeBlock(0); err != nil {
		f.Close()
		return nil, err
	}
	pager.writeModifiedBlocks()

	t := &BpTree{
		file:       f,
		pager:      pager,
		blockSize:  blockSize,
		root:       0,
		fileSize:   offset(blockSize),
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

	// caches     []byte
	// used       [minCacheNum]bool
	// file       *os.File
	// level      int
	// root       offset
	// fileSize   offset
	// pager      *pager
	// freeBlocks freeList
	// blockSize  int
	// maxOrder   int
	// maxEntries int

	tree := &BpTree{
		file:       file,
		pager:      pager,
		fileSize:   header.fileSize,
		freeBlocks: freeList,
		root:       header.root,
		blockSize:  int(header.blockSize),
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
