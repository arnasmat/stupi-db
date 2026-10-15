package algorithms

import "os"

// Based on https://github.com/begeekmyfriend/bplustree/blob/disk-io/lib/bplustree.c, but with changes

const MIN_CACHE_NUM = 5

type offset int64

type BpNode struct {
	self   offset
	parent offset
	next   offset
	prev   offset
	isLeaf bool
	// If leaf -> specifies count of entries
	// If internal -> specifies count of children (branches)
	children int32
}

type BpTree struct {
	caches     []byte
	used       [MIN_CACHE_NUM]bool
	filename   string
	indexFile  *os.File
	level      int32
	root       offset
	fileSize   offset
	freeBlocks freeList
}
