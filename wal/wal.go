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

// ErrClosed is returned by Append after Close.
var ErrClosed = errors.New("wal: closed")

// ErrOutOfOrder is returned by Append when e.Index is not the next index.
var ErrOutOfOrder = errors.New("wal: out of order")

// WAL is an append-only write-ahead log stored in a single file.
//
// Each record is framed as:
//
//	crc32c (4 bytes, LE) | body length (4 bytes, LE) | body
//
// Guarantees:
//   - Append returns nil only after the record has been written and fsynced,
//     so an acknowledged entry survives a crash or power loss.
//   - Open returns every complete record in the order it was appended.
//   - A partially written record at the end of the file (a torn write from a
//     crash) is discarded and truncated away. A damaged record that is not at
//     the end of the file is reported as an error.
//   - After a failed write or fsync, the WAL is unusable: every later Append
//     returns the original error. Close it and Open it again to recover.
//   - A WAL is safe for concurrent use by multiple goroutines. Appends are
//     serialized: records are written one at a time, in the order the calls
//     acquire the lock. Callers that append from several goroutines must
//     coordinate index assignment themselves (for example, under the Raft lock).
//   - The caller assigns Index. Append rejects any entry whose Index is not
//     exactly one more than the last appended index, so indexes are always
//     consecutive in file order.
type WAL struct {
	mu        sync.Mutex
	f         *os.File
	buf       []byte
	path      string
	err       error
	lastIndex uint64
}

// readAll reads records from r until the end of the log. It returns the
// decoded entries and the byte offset just past the last valid
// record. size is the total file size.
func readAll(r io.Reader, size int64) ([]Entry, int64, error) {
	var entries []Entry
	var offset int64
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
		if errors.Is(err, ErrChecksum) && offset+headerSize+int64(n) == size {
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

// Open opens the log at path, creating it if it does not exist, and returns all recovered entries.
// A torn record at the end of the file is truncated.
func Open(path string) (*WAL, []Entry, error) {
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
	w := &WAL{f: f, path: path}
	if len(entries) > 0 {
		w.lastIndex = entries[len(entries)-1].Index
	}
	ok = true
	return w, entries, nil
}

// Append writes e to the log and fsyncs.
func (w *WAL) Append(e Entry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.f == nil {
		return ErrClosed
	}

	if w.err != nil {
		return w.err
	}

	if e.Index != w.lastIndex+1 {
		return fmt.Errorf("wal: index %d, want %d: %w", e.Index, w.lastIndex+1, ErrOutOfOrder)
	}
	buf, err := appendEntry(w.buf[:0], e)
	if err != nil {
		return err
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
	w.lastIndex = e.Index
	return nil
}

// Close flushes and closes the log. Calling Close more than once is safe.
func (w *WAL) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	syncErr := w.f.Sync()
	closeErr := w.f.Close()
	w.f = nil
	return errors.Join(syncErr, closeErr)
}
