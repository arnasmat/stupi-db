// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func bootBytes(fileVersion byte, blockSize uint32, root, pageCount uint64, level uint32, appliedIndex, freeCount uint64, freeIds ...uint64) []byte {
	content := []byte(bootPrefix)
	content = append(content, fileVersion)
	content = binary.LittleEndian.AppendUint32(content, blockSize)
	content = binary.LittleEndian.AppendUint64(content, root)
	content = binary.LittleEndian.AppendUint64(content, pageCount)
	content = binary.LittleEndian.AppendUint32(content, level)
	content = binary.LittleEndian.AppendUint64(content, appliedIndex)
	content = binary.LittleEndian.AppendUint64(content, freeCount)
	for _, id := range freeIds {
		content = binary.LittleEndian.AppendUint64(content, id)
	}
	return content
}

// version1BootBytes builds a boot file in the old layout (no appliedIndex), as
// left on disk by builds before the format change.
func version1BootBytes() []byte {
	content := []byte(bootPrefix)
	content = append(content, 1)
	content = binary.LittleEndian.AppendUint32(content, 128)
	content = binary.LittleEndian.AppendUint64(content, 0)
	content = binary.LittleEndian.AppendUint64(content, 3)
	content = binary.LittleEndian.AppendUint32(content, 1)
	content = binary.LittleEndian.AppendUint64(content, 1)
	content = binary.LittleEndian.AppendUint64(content, 2)
	return content
}

func validBootFixture() []byte {
	return bootBytes(version, 128, 0, 1, 1, 0, 0)
}

func writeBootFixture(t *testing.T, treePath string, content []byte) {
	t.Helper()
	if err := os.WriteFile(treePath+bootFileSuffix, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBootRoundTrip(t *testing.T) {
	t.Parallel()
	longFreeList := make(freeList, 2048)
	for i := uint64(0); i < uint64(len(longFreeList)); i++ {
		longFreeList[i] = pageId(i + 1)
	}
	for _, test := range []struct {
		name         string
		root         pageId
		pageCount    uint64
		level        uint32
		appliedIndex uint64
		free         freeList
	}{
		{name: "empty free list", root: 0, pageCount: 1, level: 1},
		{name: "multiple free pages", root: 2, pageCount: 8, level: 3, free: freeList{1, 7, 3}},
		{name: "64-bit page IDs", root: 1 << 40, pageCount: 1 << 48, level: 5, free: freeList{1 << 41, 1 << 42}},
		{name: "free list spans reader buffer", pageCount: 4096, level: 1, free: longFreeList},
		// A non-zero index with a non-empty free list catches offset mix-ups
		// between appliedIndex and freeCount, which an all-zero case would hide.
		{name: "applied index with free pages", root: 3, pageCount: 9, level: 2, appliedIndex: 7, free: freeList{4, 5}},
		{name: "64-bit applied index", pageCount: 1, level: 1, appliedIndex: 1<<63 + 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := newTestFile(t)
			tree := &BpTree{
				file: file, blockSize: 8192, root: test.root,
				pageCount: test.pageCount, level: test.level, freeBlocks: test.free,
				appliedIndex: test.appliedIndex,
			}
			if err := tree.writeBoot(); err != nil {
				t.Fatal(err)
			}
			header, free, err := readBoot(file.Name())
			if err != nil {
				t.Fatal(err)
			}
			want := bootHeader{blockSize: 8192, root: test.root, pageCount: test.pageCount, level: test.level, appliedIndex: test.appliedIndex}
			if header != want {
				t.Errorf("header = %+v, want %+v", header, want)
			}
			if !slices.Equal(free, test.free) {
				t.Errorf("free list = %v, want %v", free, test.free)
			}
			if _, err := os.Stat(file.Name() + bootFileSuffix + ".tmp"); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("temporary file still exists or cannot be checked: %v", err)
			}
		})
	}
}

func TestWriteBootReplacesPreviousContents(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	tree := &BpTree{file: file, blockSize: 128, root: 0, pageCount: 1, level: 1}
	writeBootFixture(t, file.Name(), []byte(strings.Repeat("old contents\n", 100)))
	if err := tree.writeBoot(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file.Name() + bootFileSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if want := validBootFixture(); !bytes.Equal(got, want) {
		t.Errorf("boot contents = %x, want %x", got, want)
	}
}

func TestReadBootRejectsMalformedFiles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		content []byte
		want    error
	}{
		{name: "empty file", content: nil, want: ErrNotStupiFile},
		{name: "incomplete header", content: validBootFixture()[:bootHeaderSize-1], want: ErrNotStupiFile},
		{name: "wrong prefix", content: append([]byte("OTHER"), validBootFixture()[len(bootPrefix):]...), want: ErrNotStupiFile},
		{name: "old text format", content: []byte("STUPI\n1\n128\n0\n1\n1\n0\n"), want: ErrNotStupiFile},
		{name: "wrong version", content: bootBytes(version+1, 128, 0, 1, 1, 0, 0), want: ErrInvalidVersion},
		{name: "version 1 file", content: version1BootBytes(), want: ErrInvalidVersion},
		{name: "zero block size", content: bootBytes(version, 0, 0, 1, 1, 0, 0), want: ErrInvalidBlockSize},
		{name: "block smaller than leaf header", content: bootBytes(version, leafNodeHeaderSize-1, 0, 1, 1, 0, 0), want: ErrInvalidBlockSize},
		{name: "missing free page", content: bootBytes(version, 128, 0, 3, 1, 0, 2, 1), want: ErrInvalidFreeCount},
		{name: "extra free page", content: bootBytes(version, 128, 0, 3, 1, 0, 1, 1, 2), want: ErrInvalidFreeCount},
		{name: "truncated free page", content: append(bootBytes(version, 128, 0, 3, 1, 0, 1), 1, 2, 3), want: ErrInvalidFreeCount},
		{name: "corrupted huge free count", content: bootBytes(version, 128, 0, 3, 1, 0, 1<<62), want: ErrInvalidFreeCount},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tree.db")
			writeBootFixture(t, path, test.content)
			_, _, err := readBoot(path)
			if err == nil {
				t.Fatal("malformed boot file was accepted")
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("readBoot error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestReadBootMissingFile(t *testing.T) {
	t.Parallel()
	if _, _, err := readBoot(filepath.Join(t.TempDir(), "missing.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("readBoot error = %v, want missing-file error", err)
	}
}

func TestWriteBootReportsFilesystemErrors(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{bootFileSuffix + ".tmp", bootFileSuffix} {
		t.Run(fmt.Sprintf("directory_at_%s", suffix), func(t *testing.T) {
			file := newTestFile(t)
			if err := os.Mkdir(file.Name()+suffix, 0o700); err != nil {
				t.Fatal(err)
			}
			tree := &BpTree{file: file, blockSize: 128, pageCount: 1, level: 1}
			if err := tree.writeBoot(); err == nil {
				t.Fatal("writing boot file over a directory succeeded")
			}
		})
	}
}

func TestWriteContentToTempFileTruncatesExistingFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "boot.tmp")
	if err := os.WriteFile(path, []byte(strings.Repeat("old", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeContentToTempFile(path, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new\n" {
		t.Errorf("temporary file = %q, want %q", got, "new\n")
	}
	if err := writeContentToTempFile(filepath.Join(t.TempDir(), "missing", "boot.tmp"), []byte("data")); err == nil {
		t.Fatal("writing into missing parent directory succeeded")
	}
}
