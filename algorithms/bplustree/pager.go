package bplustree

import (
	"errors"
	"math"
	"os"
)

// todo - pager + creation etc functions

var (
	ErrInvalidPageId   = errors.New("invalid page ID")
	ErrInvalidDataSize = errors.New("data should be the same size as blocksize")
)

type cachedBlock struct {
	data     []byte
	modified bool // modified in cache, changes not yet in disk
}

type pager struct {
	file      *os.File
	blockSize uint32
	blocks    map[pageId]cachedBlock
}

func newPager(file *os.File, blockSize uint32) *pager {
	p := &pager{
		file:      file,
		blockSize: blockSize,
		blocks:    make(map[pageId]cachedBlock),
	}

	return p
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

	if block, ok := p.blocks[id]; ok {
		return block.data, nil
	}

	data := make([]byte, p.blockSize)

	// todo: ai review says we should return full 0s if err is io.EOF. figure out a good approach for this, cuz I disagree
	if _, err := p.file.ReadAt(data, off); err != nil {
		return nil, err
	}

	p.blocks[id] = cachedBlock{data: data, modified: false}
	return data, nil
}

func (p *pager) storeBlock(id pageId, data []byte) error {
	if _, err := p.pageOffset(id); err != nil {
		return err
	}
	if int64(len(data)) != int64(p.blockSize) {
		return ErrInvalidDataSize
	}

	buf := make([]byte, p.blockSize)
	copy(buf, data)

	// todo: think abt concurrency, afaik maps arent goroutine safe, so may be race conditions
	p.blocks[id] = cachedBlock{data: buf, modified: true}
	return nil
}

// flush() but with clearer naming ig
func (p *pager) writeModifiedBlocks() error {
	for id, cachedBlock := range p.blocks {
		if !cachedBlock.modified {
			continue
		}

		off, err := p.pageOffset(id)
		if err != nil {
			return err
		}
		if _, err := p.file.WriteAt(cachedBlock.data, off); err != nil {
			return err
		}
	}

	if err := p.file.Sync(); err != nil {
		return err
	}

	for id, cachedBlock := range p.blocks {
		if cachedBlock.modified {
			cachedBlock.modified = false
			p.blocks[id] = cachedBlock
		}
	}
	return nil
}
