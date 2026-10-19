package algorithms

import (
	"fmt"
	"os"

	"github.com/arnasmat/stupi-db/internal"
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
	children int32
}

type BpTree struct {
	caches     []byte
	used       [minCacheNum]bool
	filename   string
	indexFile  *os.File
	level      int32
	root       offset
	fileSize   offset
	freeBlocks freeList
	blockSize  int
	maxOrder   int
	maxEntries int
}

func newTree(path string, blockSize int32) (tree BpTree, error error) {
	internal.Log(fmt.Sprintf("Creating new tree in %s with blocksize %d", path, blockSize))

}
