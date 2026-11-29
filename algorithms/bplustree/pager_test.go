// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"testing"
)

func TestPagerPageOffset(t *testing.T) {
	t.Parallel()
	const blockSize = 4096
	const firstUnaddressablePage = pageId(math.MaxInt64 / blockSize)
	for _, test := range []struct {
		name      string
		blockSize uint32
		id        pageId
		want      int64
		wantErr   error
	}{
		{name: "first page", blockSize: blockSize},
		{name: "third page", blockSize: blockSize, id: 2, want: 8192},
		{name: "64-bit ID", blockSize: blockSize, id: 1 << 32, want: 1 << 44},
		{name: "last full page", blockSize: blockSize, id: firstUnaddressablePage - 1, want: int64(firstUnaddressablePage-1) * blockSize},
		{name: "file range overflow", blockSize: blockSize, id: firstUnaddressablePage, wantErr: ErrInvalidPageId},
		{name: "invalid sentinel", blockSize: blockSize, id: invalidPageId, wantErr: ErrInvalidPageId},
		{name: "zero block size", wantErr: ErrInvalidBlockSize},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := &pager{blockSize: test.blockSize}
			got, err := p.pageOffset(test.id)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("pageOffset error = %v, want %v", err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Errorf("pageOffset = %d, want %d", got, test.want)
			}
		})
	}
}

func TestPagerStoreCopiesDataAndDefersDiskWrite(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	p := newPager(file, 16)
	original := bytes.Repeat([]byte{7}, 16)
	if err := p.storeBlock(2, original); err != nil {
		t.Fatal(err)
	}
	clear(original)
	got, err := p.readBlock(2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, bytes.Repeat([]byte{7}, 16)) {
		t.Fatal("cache shares caller's input buffer")
	}
	if !p.blocks[2].modified {
		t.Error("stored page is not marked modified")
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Errorf("store wrote to disk before flush: file size = %d", info.Size())
	}
	latest := bytes.Repeat([]byte{9}, 16)
	if err := p.storeBlock(2, latest); err != nil {
		t.Fatal(err)
	}
	got, err = p.readBlock(2)
	if err != nil || !bytes.Equal(got, latest) {
		t.Fatalf("replacement page = %x, error %v; want %x", got, err, latest)
	}
}

func TestPagerReadCachesCleanAndModifiedPages(t *testing.T) {
	t.Parallel()
	for _, modified := range []bool{false, true} {
		name := "clean disk page"
		if modified {
			name = "modified cached page"
		}
		t.Run(name, func(t *testing.T) {
			file := newTestFile(t)
			p := newPager(file, 16)
			want := bytes.Repeat([]byte{5}, 16)
			if modified {
				if err := p.storeBlock(0, want); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := file.WriteAt(want, 0); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := p.readBlock(0); err != nil {
				t.Fatal(err)
			}
			if p.blocks[0].modified != modified {
				t.Errorf("modified = %t, want %t", p.blocks[0].modified, modified)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := p.readBlock(0)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("cached read = %x, error %v; want %x despite closed file", got, err, want)
			}
		})
	}
}

func TestPagerRejectsInvalidStores(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		id   pageId
		data []byte
		want error
	}{
		{name: "nil data", want: ErrInvalidDataSize},
		{name: "short data", data: make([]byte, 15), want: ErrInvalidDataSize},
		{name: "long data", data: make([]byte, 17), want: ErrInvalidDataSize},
		{name: "invalid page ID", id: invalidPageId, data: make([]byte, 16), want: ErrInvalidPageId},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := newPager(newTestFile(t), 16)
			if err := p.storeBlock(test.id, test.data); !errors.Is(err, test.want) {
				t.Fatalf("storeBlock error = %v, want %v", err, test.want)
			}
			if len(p.blocks) != 0 {
				t.Fatal("invalid store changed cache")
			}
		})
	}
}

func TestPagerReadRejectsMissingAndPartialPages(t *testing.T) {
	t.Parallel()
	for _, length := range []uint32{0, 7, 15} {
		t.Run(fmt.Sprintf("%d_bytes", length), func(t *testing.T) {
			file := newTestFile(t)
			if _, err := file.Write(make([]byte, length)); err != nil {
				t.Fatal(err)
			}
			p := newPager(file, 16)
			if _, err := p.readBlock(0); !errors.Is(err, io.EOF) {
				t.Fatalf("readBlock error = %v, want EOF", err)
			}
			if len(p.blocks) != 0 {
				t.Fatal("incomplete read was cached")
			}
		})
	}
	p := newPager(newTestFile(t), 16)
	if _, err := p.readBlock(invalidPageId); !errors.Is(err, ErrInvalidPageId) {
		t.Fatalf("invalid ID read error = %v, want %v", err, ErrInvalidPageId)
	}
}

func TestPagerFlushPersistsPagesAndClearsModifiedFlags(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	p := newPager(file, 16)
	pages := map[pageId][]byte{
		0: bytes.Repeat([]byte{1}, 16),
		2: bytes.Repeat([]byte{3}, 16),
	}
	for id, page := range pages {
		if err := p.storeBlock(id, page); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	freshPager := newPager(file, 16)
	for id, want := range pages {
		if p.blocks[id].modified {
			t.Errorf("page %d remains modified after successful flush", id)
		}
		got, err := freshPager.readBlock(id)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("persisted page %d = %x, error %v; want %x", id, got, err, want)
		}
	}
	if err := p.writeModifiedBlocks(); err != nil {
		t.Fatalf("second flush without changes: %v", err)
	}
}

func TestPagerFlushDoesNotRewriteCleanPages(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	if _, err := file.WriteAt(bytes.Repeat([]byte{1}, 16), 0); err != nil {
		t.Fatal(err)
	}
	p := newPager(file, 16)
	if _, err := p.readBlock(0); err != nil {
		t.Fatal(err)
	}
	externalChange := bytes.Repeat([]byte{9}, 16)
	if _, err := file.WriteAt(externalChange, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.storeBlock(1, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	if err := p.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 16)
	if _, err := file.ReadAt(got, 0); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, externalChange) {
		t.Fatal("flush rewrote a clean cached page")
	}
}

func TestPagerFlushErrorsKeepPagesModified(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	readOnly, err := os.Open(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, readOnly)
	p := newPager(readOnly, 16)
	if err := p.storeBlock(0, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	if err := p.writeModifiedBlocks(); err == nil {
		t.Fatal("flush to read-only file succeeded")
	}
	if !p.blocks[0].modified {
		t.Fatal("failed flush cleared modified flag")
	}
}

func TestPagerFlushReportsSyncError(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	p := newPager(file, 16)
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.writeModifiedBlocks(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("flush error = %v, want closed-file Sync error", err)
	}
}

func TestPagerEvictsLeastRecentlyUsedDirtyPage(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	p := newPagerWithCapacity(file, 16, 2)
	pageZero := bytes.Repeat([]byte{0}, 16)
	pageOne := bytes.Repeat([]byte{1}, 16)
	pageTwo := bytes.Repeat([]byte{2}, 16)

	for id, page := range map[pageId][]byte{0: pageZero, 1: pageOne} {
		if err := p.storeBlock(id, page); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.readBlock(0); err != nil {
		t.Fatal(err)
	}
	if err := p.storeBlock(2, pageTwo); err != nil {
		t.Fatal(err)
	}

	if _, cached := p.blocks[0]; !cached {
		t.Fatal("recently accessed page 0 was evicted")
	}
	if _, cached := p.blocks[1]; cached {
		t.Fatal("least-recently-used page 1 remains cached")
	}
	if _, cached := p.blocks[2]; !cached {
		t.Fatal("new page 2 is not cached")
	}

	written := make([]byte, 16)
	if _, err := file.ReadAt(written, 16); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(written, pageOne) {
		t.Fatalf("evicted dirty page = %x, want %x", written, pageOne)
	}
}

func TestPagerFailedBatchWritebackDoesNotInstallPages(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	if _, err := file.Write(bytes.Repeat([]byte{1}, 32)); err != nil {
		t.Fatal(err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	readOnly, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closeFileOnCleanup(t, readOnly)
	p := newPagerWithCapacity(readOnly, 16, 1)
	if err := p.storeBlock(0, bytes.Repeat([]byte{7}, 16)); err != nil {
		t.Fatal(err)
	}
	if err := p.storeBlocksAtomically(map[pageId][]byte{1: bytes.Repeat([]byte{9}, 16)}); err == nil {
		t.Fatal("batch store succeeded despite dirty-victim writeback failure")
	}
	if len(p.blocks) != 1 || !p.blocks[0].modified {
		t.Fatalf("cache after failed batch = %#v, want original dirty page only", p.blocks)
	}
	if _, cached := p.blocks[1]; cached {
		t.Fatal("failed batch installed page 1")
	}
}

func TestPagerOversizedBatchTrimsOnFlush(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	p := newPagerWithCapacity(file, 16, 1)
	pages := map[pageId][]byte{
		0: bytes.Repeat([]byte{3}, 16),
		1: bytes.Repeat([]byte{4}, 16),
	}

	if err := p.storeBlocksAtomically(pages); err != nil {
		t.Fatal(err)
	}
	if len(p.blocks) != 2 {
		t.Fatalf("cache size after oversized batch = %d, want 2", len(p.blocks))
	}
	if err := p.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	if len(p.blocks) != 1 {
		t.Fatalf("cache size after flush = %d, want capacity 1", len(p.blocks))
	}

	freshPager := newPagerWithCapacity(file, 16, 2)
	for id, want := range pages {
		got, err := freshPager.readBlock(id)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("page %d after oversized batch = %x, error %v; want %x", id, got, err, want)
		}
	}
}

func TestPagerConcurrentCacheOperations(t *testing.T) {
	t.Parallel()
	file := newTestFile(t)
	p := newPagerWithCapacity(file, 16, 4)
	const workerCount = 8
	const iterationCount = 25

	var workers sync.WaitGroup
	for worker := range workerCount {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			id := pageId(worker)
			page := bytes.Repeat([]byte{byte(worker + 1)}, 16)
			for iteration := range iterationCount {
				if err := p.storeBlock(id, page); err != nil {
					t.Errorf("store page %d: %v", id, err)
					return
				}
				if _, err := p.readBlock(id); err != nil {
					t.Errorf("read page %d: %v", id, err)
					return
				}
				if iteration%5 == 0 {
					if err := p.writeModifiedBlocks(); err != nil {
						t.Errorf("flush pages: %v", err)
						return
					}
				}
			}
		}(worker)
	}
	workers.Wait()

	wantPages := make(map[pageId][]byte, workerCount)
	for worker := range workerCount {
		id := pageId(worker)
		page := bytes.Repeat([]byte{byte(worker + 20)}, 16)
		wantPages[id] = page
		if err := p.storeBlock(id, page); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}

	freshPager := newPagerWithCapacity(file, 16, workerCount)
	for id, want := range wantPages {
		got, err := freshPager.readBlock(id)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("page %d after concurrent access = %x, error %v; want %x", id, got, err, want)
		}
	}
}
