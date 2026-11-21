package bplustree

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

const (
	bootPrefix     = "STUPI"
	bootFileSuffix = ".stupiboot"
	version        = 1
)

const bootFormat = "%s\n%d\n%d\n%d\n%d\n%d\n%d\n"

type bootHeader struct {
	blockSize uint32
	root      pageId
	pageCount uint64
	level     uint32
}

// todo: bootfile cjr eiks pakeist, nes pakeiciau bp tree formata, kad butu galima arbitrary values laikty

func (t *BpTree) writeBoot() error {
	bootFile := t.file.Name() + bootFileSuffix
	tmpFile := bootFile + ".tmp"

	content := []byte(bootPrefix)
	content = append(content, byte(version))
	content = binary.LittleEndian.AppendUint32(content, t.blockSize)
	content = binary.LittleEndian.AppendUint64(content, uint64(t.root))
	content = binary.LittleEndian.AppendUint64(content, t.pageCount)
	content = binary.LittleEndian.AppendUint32(content, t.level)
	content = binary.LittleEndian.AppendUint64(content, uint64(len(t.freeBlocks)))
	for _, id := range t.freeBlocks {
		content = binary.LittleEndian.AppendUint64(content, uint64(id))
	}

	if err := writeContentToTempFile(tmpFile, content); err != nil {
		return err
	}

	return os.Rename(tmpFile, bootFile)
}

var (
	ErrNotStupiFile     = errors.New("not a stupi boot file")
	ErrInvalidVersion   = errors.New("boot file format version doesn't match")
	ErrInvalidBlockSize = errors.New("block size is invalid")
	ErrInvalidFreeCount = errors.New("free count is invalid")
)

func readBoot(treeFilePath string) (bootHeader, freeList, error) {
	file, err := os.Open(treeFilePath + bootFileSuffix)
	if err != nil {
		return bootHeader{}, nil, err
	}

	defer file.Close()

	reader := bufio.NewReader(file)
	var prefix string
	var fileVersion int
	var blockSize int64
	var level uint32
	var root pageId
	var pageCount uint64
	var freeCount int64

	_, err = fmt.Fscanf(reader, bootFormat,
		&prefix, &fileVersion, &blockSize, &root, &pageCount, &level, &freeCount)
	if err != nil {
		return bootHeader{}, nil, err
	}
	if prefix != bootPrefix {
		return bootHeader{}, nil, ErrNotStupiFile
	}
	if fileVersion != version {
		return bootHeader{}, nil, ErrInvalidVersion
	}
	if blockSize < leafNodeHeaderSize || blockSize > math.MaxUint32 {
		return bootHeader{}, nil, ErrInvalidBlockSize
	}

	if freeCount < 0 {
		return bootHeader{}, nil, ErrInvalidFreeCount
	}

	freeList := make(freeList, 0, freeCount)
	var id pageId

	for i := int64(0); i < freeCount; i++ {
		_, err = fmt.Fscanf(reader, "%d\n", &id)
		if err != nil {
			return bootHeader{}, nil, err
		}
		freeList = append(freeList, id)
	}

	header := bootHeader{
		blockSize: uint32(blockSize),
		root:      root,
		pageCount: pageCount,
		level:     level,
	}
	return header, freeList, nil
}

func writeContentToTempFile(path string, content []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	defer func() {
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
	}()

	n, err := f.Write(content)
	if err != nil {
		return err
	}
	if n != len(content) {
		return io.ErrShortWrite
	}
	return f.Sync()
}
