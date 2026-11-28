package bplustree

import (
	"container/list"
	"errors"
	"math"
	"os"
	"sync"
)

// todo: load from some config file, make that config file for other things in db
const defaultPagerCapacity = 1024

var (
	ErrInvalidPageId          = errors.New("invalid page ID")
	ErrInvalidDataSize        = errors.New("data should be the same size as blocksize")
	ErrPagerCacheInconsistent = errors.New("pager cache is inconsistent")
)

type cachedBlock struct {
	data      []byte
	modified  bool // modified in cache, changes not yet in disk
	listEntry *list.Element
}

type pager struct {
	mu sync.Mutex

	file      *os.File
	blockSize uint32
	maxPages  int
	blocks    map[pageId]cachedBlock
	blockList list.List // most recently used page at start of list/last used is at end
}

func newPager(file *os.File, blockSize uint32) *pager {
	return newPagerWithCapacity(file, blockSize, defaultPagerCapacity)
}

func newPagerWithCapacity(file *os.File, blockSize uint32, maxPages int) *pager {
	if maxPages < 1 {
		maxPages = 1
	}

	return &pager{
		file:      file,
		blockSize: blockSize,
		maxPages:  maxPages,
		blocks:    make(map[pageId]cachedBlock),
	}
}

func (p *pager) pageOffset(id pageId) (int64, error) {
	if p.blockSize == 0 {
		return 0, ErrInvalidBlockSize
	}
	if id == invalidPageId || uint64(id) >= math.MaxInt64/uint64(p.blockSize) {
		return 0, ErrInvalidPageId
	}
	return int64(uint64(id) * uint64(p.blockSize)), nil
}

func (p *pager) readBlock(id pageId) ([]byte, error) {
	off, err := p.pageOffset(id)
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	block, cached := p.blocks[id]
	if cached {
		p.blockList.MoveToFront(block.listEntry)
		return block.data, nil
	}

	data := make([]byte, p.blockSize)
	if _, err := p.file.ReadAt(data, off); err != nil {
		return nil, err
	}

	if err := p.ensureCapacity(1, 0); err != nil {
		return nil, err
	}
	p.addBlock(id, data, false)
	return data, nil
}

func (p *pager) storeBlock(id pageId, data []byte) error {
	return p.storeBlocksAtomically(map[pageId][]byte{id: data})
}

func (p *pager) storeBlocksAtomically(pages map[pageId][]byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	type pageCopy struct {
		id   pageId
		data []byte
	}

	pageCopies := make([]pageCopy, 0, len(pages))
	newPagesCount := 0
	cachedPagesCount := 0
	for id, data := range pages {
		if _, err := p.pageOffset(id); err != nil {
			return err
		}
		if int64(len(data)) != int64(p.blockSize) {
			return ErrInvalidDataSize
		}

		block, cached := p.blocks[id]
		if cached {
			cachedPagesCount++
			p.blockList.MoveToFront(block.listEntry)
		} else {
			newPagesCount++
		}

		dataCopy := make([]byte, p.blockSize)
		copy(dataCopy, data)
		pageCopies = append(pageCopies, pageCopy{id: id, data: dataCopy})
	}

	if err := p.ensureCapacity(newPagesCount, cachedPagesCount); err != nil {
		return err
	}

	for _, page := range pageCopies {
		block, cached := p.blocks[page.id]
		if !cached {
			p.addBlock(page.id, page.data, true)
			continue
		}

		block.data = page.data
		block.modified = true
		p.blocks[page.id] = block
		p.blockList.MoveToFront(block.listEntry)
	}
	return nil
}

func (p *pager) discardBlock(id pageId) {
	p.mu.Lock()
	defer p.mu.Unlock()

	block, cached := p.blocks[id]
	if !cached {
		return
	}
	p.blockList.Remove(block.listEntry)
	delete(p.blocks, id)
}

func (p *pager) addBlock(id pageId, data []byte, modified bool) {
	listEntry := p.blockList.PushFront(id)
	p.blocks[id] = cachedBlock{
		data:      data,
		modified:  modified,
		listEntry: listEntry,
	}
}

func (p *pager) ensureCapacity(newPagesCount, cachedPagesBeingReplacedCount int) error {
	pagesToEvictCount := len(p.blocks) + newPagesCount - p.maxPages
	if pagesToEvictCount <= 0 {
		return nil
	}

	evictablePagesCount := len(p.blocks) - cachedPagesBeingReplacedCount
	if pagesToEvictCount > evictablePagesCount {
		pagesToEvictCount = evictablePagesCount
	}
	for range pagesToEvictCount {
		if err := p.evictOldest(); err != nil {
			return err
		}
	}
	return nil
}

func (p *pager) evictOldest() error {
	oldest := p.blockList.Back()
	if oldest == nil {
		return ErrPagerCacheInconsistent
	}

	id := oldest.Value.(pageId)
	block, cached := p.blocks[id]
	if !cached {
		return ErrPagerCacheInconsistent
	}
	if block.modified {
		if err := p.writePageAt(id, block.data); err != nil {
			return err
		}
	}

	p.blockList.Remove(oldest)
	delete(p.blocks, id)
	return nil
}

func (p *pager) writePageAt(id pageId, data []byte) error {
	off, err := p.pageOffset(id)
	if err != nil {
		return err
	}
	_, err = p.file.WriteAt(data, off)
	return err
}

func (p *pager) writeModifiedBlocks() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	for id, block := range p.blocks {
		if !block.modified {
			continue
		}
		if err := p.writePageAt(id, block.data); err != nil {
			return err
		}
	}

	// sync also includes modified pages that may have been prev removed from pager
	if err := p.file.Sync(); err != nil {
		return err
	}

	for id, block := range p.blocks {
		if block.modified {
			block.modified = false
			p.blocks[id] = block
		}
	}
	return p.ensureCapacity(0, 0)
}
