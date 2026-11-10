package bplustree

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
)

const (
	bootPrefix     = "STUPI"
	bootFileSuffix = ".stupiboot"
	version        = "1"
)

const bootFormat = "%s\n%s\n%d\n%d\n%d\n%d\n%d\n"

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

	var sb strings.Builder
	fmt.Fprintf(&sb, bootFormat,
		bootPrefix, version, t.blockSize, t.root, t.pageCount, t.level, uint64(len(t.freeBlocks)))
	for _, id := range t.freeBlocks {
		fmt.Fprintf(&sb, "%d\n", id)
	}

	err := writeContentToTempFile(tmpFile, sb.String())
	if err != nil {
		return err
	}

	err = os.Rename(tmpFile, bootFile)
	if err != nil {
		return err
	}

	return nil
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
	var prefix, fileVersion string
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

func writeContentToTempFile(path string, content string) (err error) {
	// todo: create some generic way to open and work with files safely?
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

	if _, err = f.WriteString(content); err != nil {
		return err
	}
	return f.Sync()
}
