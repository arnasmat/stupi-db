package wal

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

var ErrClosed = errors.New("wal: closed")

var ErrOutOfOrder = errors.New("wal: out of order")

var ErrBeforeStart = errors.New("wal: index is before the start of the log")

type WAL struct {
	mu           sync.Mutex
	f            *os.File
	buf          []byte
	path         string
	err          error
	lastIndex    uint64
	recordStarts []int64
	end          int64
}

func recordSize(e Entry) int64 {
	return headerSize + minBodySize + int64(len(e.Key)) + int64(len(e.Value))
}

func readAll(r io.Reader, fileSize int64) (entries []Entry, offset int64, err error) {
	var hdr [headerSize]byte
	for {
		_, err := io.ReadFull(r, hdr[:])
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return entries, offset, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("read header at offset %d: %w", offset, err)
		}

		crc := binary.LittleEndian.Uint32(hdr[0:4])
		n := binary.LittleEndian.Uint32(hdr[4:8])
		if n < minBodySize || n > maxBodySize {
			return nil, 0, fmt.Errorf("record at offset %d: bad length %d: %w", offset, n, ErrCorrupt)
		}

		body := make([]byte, n)
		_, err = io.ReadFull(r, body)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return entries, offset, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("read body at offset %d: %w", offset, err)
		}

		e, err := decodeEntry(body, crc)
		if errors.Is(err, ErrChecksum) && offset+headerSize+int64(n) == fileSize {
			return entries, offset, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("decode entry at offset %d: %w", offset, err)
		}
		if len(entries) > 0 && e.Index != entries[len(entries)-1].Index+1 {
			return nil, 0, fmt.Errorf("index %d follows %d: %w", e.Index, entries[len(entries)-1].Index, ErrCorrupt)
		}

		entries = append(entries, e)
		offset += headerSize + int64(n)
	}
}

func Open(path string) (w *WAL, entries []Entry, err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("wal: open %q: %w", path, err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("wal: stat %q: %w", path, err)
	}
	entries, goodOffset, err := readAll(bufio.NewReader(f), info.Size())
	if err != nil {
		return nil, nil, fmt.Errorf("wal: open %q: %w", path, err)
	}
	if goodOffset < info.Size() {
		if err := f.Truncate(goodOffset); err != nil {
			return nil, nil, fmt.Errorf("wal: truncate %q: %w", path, err)
		}
		if err := f.Sync(); err != nil {
			return nil, nil, fmt.Errorf("wal: sync %q: %w", path, err)
		}
	}
	if _, err := f.Seek(goodOffset, io.SeekStart); err != nil {
		return nil, nil, fmt.Errorf("wal: seek %q: %w", path, err)
	}
	w = &WAL{f: f, path: path, end: goodOffset}
	w.recordStarts = make([]int64, 0, len(entries))
	var start int64
	for _, e := range entries {
		w.recordStarts = append(w.recordStarts, start)
		start += recordSize(e)
	}
	if len(entries) > 0 {
		w.lastIndex = entries[len(entries)-1].Index
	}
	ok = true
	return w, entries, nil
}

func (w *WAL) Append(entries ...Entry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.f == nil {
		return ErrClosed
	}

	if w.err != nil {
		return w.err
	}
	if len(entries) == 0 {
		return nil
	}

	buf := w.buf[:0]
	starts := make([]int64, 0, len(entries))
	next := w.lastIndex + 1
	for _, e := range entries {
		if e.Index != next {
			return fmt.Errorf("wal: index %d, want %d: %w", e.Index, next, ErrOutOfOrder)
		}
		starts = append(starts, w.end+int64(len(buf)))
		var err error
		buf, err = appendEntry(buf, e)
		if err != nil {
			return err
		}
		next++
	}
	w.buf = buf
	if _, err := w.f.Write(buf); err != nil {
		w.err = fmt.Errorf("wal: write: %w", err)
		return w.err
	}
	if err := w.f.Sync(); err != nil {
		w.err = fmt.Errorf("wal: sync: %w", err)
		return w.err
	}
	w.recordStarts = append(w.recordStarts, starts...)
	w.end += int64(len(buf))
	w.lastIndex = next - 1
	return nil
}

func (w *WAL) Entries() ([]Entry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.f == nil {
		return nil, ErrClosed
	}
	if w.err != nil {
		return nil, w.err
	}
	entries, _, err := readAll(bufio.NewReader(io.NewSectionReader(w.f, 0, w.end)), w.end)
	if err != nil {
		return nil, fmt.Errorf("wal: read entries: %w", err)
	}
	return entries, nil
}

func (w *WAL) TruncateAfter(index uint64) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.f == nil {
		return ErrClosed
	}
	if w.err != nil {
		return w.err
	}
	if index >= w.lastIndex {
		return nil
	}

	firstIndex := w.lastIndex - uint64(len(w.recordStarts)) + 1
	if index+1 < firstIndex {
		return fmt.Errorf("wal: truncate after %d, log starts at %d: %w", index, firstIndex, ErrBeforeStart)
	}
	kept := index + 1 - firstIndex
	cut := w.recordStarts[kept]

	if err := w.f.Truncate(cut); err != nil {
		w.err = fmt.Errorf("wal: truncate: %w", err)
		return w.err
	}
	if err := w.f.Sync(); err != nil {
		w.err = fmt.Errorf("wal: sync: %w", err)
		return w.err
	}
	if _, err := w.f.Seek(cut, io.SeekStart); err != nil {
		w.err = fmt.Errorf("wal: seek: %w", err)
		return w.err
	}
	w.recordStarts = w.recordStarts[:kept]
	w.end = cut
	w.lastIndex = index
	return nil
}

func (w *WAL) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	if err != nil {
		return fmt.Errorf("wal: close: %w", err)
	}
	return nil
}
