package bplustree

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

const (
	bootPrefix     = "STUPI"
	bootFileSuffix = ".stupiboot"
	version        = 2
)

const bootHeaderSize = len(bootPrefix) + 1 + 4 + 8 + 8 + 4 + 8 + 8

type bootHeader struct {
	blockSize    uint32
	root         pageId
	pageCount    uint64
	level        uint32
	appliedIndex uint64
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
	content = binary.LittleEndian.AppendUint64(content, t.appliedIndex)
	content = binary.LittleEndian.AppendUint64(content, uint64(len(t.freeBlocks)))
	for _, id := range t.freeBlocks {
		content = binary.LittleEndian.AppendUint64(content, uint64(id))
	}

	if err := writeContentToTempFile(tmpFile, content); err != nil {
		return err
	}

	if err := os.Rename(tmpFile, bootFile); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(bootFile))
}

func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

var (
	ErrNotStupiFile     = errors.New("not a stupi boot file")
	ErrInvalidVersion   = errors.New("boot file format version doesn't match")
	ErrInvalidBlockSize = errors.New("block size is invalid")
	ErrInvalidFreeCount = errors.New("free count is invalid")
)

func readBoot(treeFilePath string) (bootHeader, freeList, error) {
	content, err := os.ReadFile(treeFilePath + bootFileSuffix)
	if err != nil {
		return bootHeader{}, nil, err
	}
	if len(content) < bootHeaderSize || string(content[:len(bootPrefix)]) != bootPrefix {
		return bootHeader{}, nil, ErrNotStupiFile
	}
	content = content[len(bootPrefix):]
	if content[0] != version {
		return bootHeader{}, nil, ErrInvalidVersion
	}
	content = content[1:]

	header := bootHeader{
		blockSize:    binary.LittleEndian.Uint32(content[0:4]),
		root:         pageId(binary.LittleEndian.Uint64(content[4:12])),
		pageCount:    binary.LittleEndian.Uint64(content[12:20]),
		level:        binary.LittleEndian.Uint32(content[20:24]),
		appliedIndex: binary.LittleEndian.Uint64(content[24:32]),
	}
	freeCount := binary.LittleEndian.Uint64(content[32:40])
	freeIds := content[40:]

	if header.blockSize < leafNodeHeaderSize {
		return bootHeader{}, nil, ErrInvalidBlockSize
	}
	if len(freeIds)%8 != 0 || freeCount != uint64(len(freeIds)/8) {
		return bootHeader{}, nil, ErrInvalidFreeCount
	}

	freeList := make(freeList, 0, freeCount)
	for i := 0; i < len(freeIds); i += 8 {
		freeList = append(freeList, pageId(binary.LittleEndian.Uint64(freeIds[i:])))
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
