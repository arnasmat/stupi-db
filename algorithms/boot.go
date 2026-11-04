package algorithms

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/arnasmat/stupi-db/internal"
)

const bootPrefix = "STUPI"
const bootFileSuffix = ".stupiboot"
const version = "1"

const bootFormat = "%s\n%s\n%d\n%d\n%d\n%d\n"

type bootHeader struct {
	blockSize uint32
	root      offset
	fileSize  offset
}

func (t *BpTree) writeBoot() error {
	bootFile := t.file.Name() + bootFileSuffix
	tmpFile := bootFile + ".tmp"

	var sb strings.Builder
	fmt.Fprintf(&sb, bootFormat,
		bootPrefix, version, t.blockSize, t.root, t.fileSize, len(t.freeBlocks))
	for _, off := range t.freeBlocks {
		fmt.Fprintf(&sb, "%d\n", off)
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

var ErrNotStupiFile = errors.New("not a stupi file")
var ErrInvalidVersion = errors.New("boot file format version doesn't match")
var ErrInvalidBlockSize = errors.New("block size is invalid")
var ErrInvalidFreeCount = errors.New("free count is invalid")

func readBoot(treeFilePath string) (bootHeader, freeList, error) {
	file, err := os.Open(treeFilePath + bootFileSuffix)
	if err != nil {
		return bootHeader{}, nil, err
	}

	defer file.Close()

	reader := bufio.NewReader(file)
	var prefix, fileVersion string
	var blockSize int
	var root, filesize offset
	var freeCount int

	_, err = fmt.Fscanf(reader, bootFormat,
		&prefix, &fileVersion, &blockSize, &root, &filesize, &freeCount)
	if err != nil {
		return bootHeader{}, nil, err
	}
	if prefix != bootPrefix {
		return bootHeader{}, nil, ErrNotStupiFile
	}
	if fileVersion != version {
		return bootHeader{}, nil, ErrInvalidVersion
	}
	if blockSize <= 0 {
		return bootHeader{}, nil, ErrInvalidBlockSize
	}

	if freeCount < 0 {
		return bootHeader{}, nil, ErrInvalidFreeCount
	}

	freeList := make(freeList, 0, freeCount)
	var off offset

	for i := 0; i < freeCount; i++ {
		_, err = fmt.Fscanf(reader, "%d\n", &off)
		if err != nil {
			return bootHeader{}, nil, err
		}
		freeList = append(freeList, off)
	}

	header := bootHeader{
		blockSize: uint32(blockSize),
		root:      root,
		fileSize:  filesize,
	}
	return header, freeList, nil
}

func writeContentToTempFile(path string, content string) error {
	// todo: create some generic way to open and work with files safely?
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	defer f.Close()

	n, err := f.WriteString(content)
	if err != nil {
		return err
	}

	err = f.Sync()
	if err != nil {
		return err
	}

	internal.Log(fmt.Sprintf("Wrote %d bytes to %s", n, path))
	return nil
}
