package algorithms

import (
	"errors"
	"os"
)

// todo - pager + creation etc functions

var ErrInvalidOffset = errors.New("invalid offset")
var ErrInvalidDataSize = errors.New("data should be the same size as blocksize")

type cachedBlock struct {
	data     []byte
	modified bool // modified in cache, changes not yet in disk
}

type pager struct {
	file      *os.File
	blockSize int
	blocks    map[offset]cachedBlock
}

func newPager(file *os.File, blockSize int) *pager {
	p := &pager{
		file:      file,
		blockSize: blockSize,
		blocks:    nil,
	}

	return p
}

// todo: maybe it's worth to change from offset to pageIds (offset = pageId * blocksize), seems to be a common way of approaching this

func (p *pager) readBlock(off offset) ([]byte, error) {
	if off == invalidOffset {
		return nil, ErrInvalidOffset
	}

	if block, ok := p.blocks[off]; ok {
		return block.data, nil
	}

	data := make([]byte, p.blockSize)

	// todo: ai review says we should return full 0s if err is io.EOF. figure out a good approach for this, cuz I disagree
	if _, err := p.file.ReadAt(data, int64(off)); err != nil {
		return nil, err
	}

	p.blocks[off] = cachedBlock{data: data, modified: false}
	return data, nil
}

func (p *pager) storeBlock(off offset, data []byte) error {
	if off == invalidOffset {
		return ErrInvalidOffset
	}
	if len(data) != p.blockSize {
		return ErrInvalidDataSize
	}

	buf := make([]byte, p.blockSize)
	copy(buf, data)

	// todo: think abt concurrency, afaik maps arent goroutine safe, so may be race conditions
	p.blocks[off] = cachedBlock{data: buf, modified: true}
	return nil
}

// flush() but with clearer naming ig
func (p *pager) writeModifiedBlocks() error {
	for off, cachedBlock := range p.blocks {
		if !cachedBlock.modified {
			continue
		}

		if _, err := p.file.WriteAt(cachedBlock.data, int64(off)); err != nil {
			return err
		}
	}

	if err := p.file.Sync(); err != nil {
		return err
	}

	for off, cachedBlock := range p.blocks {
		if cachedBlock.modified {
			cachedBlock.modified = false
			p.blocks[off] = cachedBlock
		}
	}
	return nil
}
