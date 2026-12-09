package wal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	MaxKeySize   = 1024
	MaxValueSize = 1 << 20 // 1MiB
	headerSize   = 8
	minBodySize  = 25
	maxBodySize  = minBodySize + MaxKeySize + MaxValueSize
)

var (
	ErrChecksum      = errors.New("wal: checksum mismatch")
	ErrCorrupt       = errors.New("wal: corrupt record")
	ErrKeyTooLarge   = errors.New("wal: key too large")
	ErrValueTooLarge = errors.New("wal: value too large")
	ErrInvalidType   = errors.New("wal: invalid type")
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

type EntryType uint8

const (
	EntryPut        EntryType = 1
	EntryDelete     EntryType = 2
	EntryNoop       EntryType = 3
	EntryMembership EntryType = 4
)

func (t EntryType) valid() bool {
	switch t {
	case EntryPut, EntryDelete, EntryNoop, EntryMembership:
		return true
	}
	return false
}

type Entry struct {
	Index uint64
	Term  uint64
	Type  EntryType
	Key   []byte
	Value []byte
}

func appendEntry(dst []byte, e Entry) ([]byte, error) {
	if len(e.Key) > MaxKeySize {
		return dst, ErrKeyTooLarge
	}
	if len(e.Value) > MaxValueSize {
		return dst, ErrValueTooLarge
	}
	if !e.Type.valid() {
		return dst, ErrInvalidType
	}

	start := len(dst)
	dst = append(dst, make([]byte, headerSize)...)
	dst = binary.LittleEndian.AppendUint64(dst, e.Index)
	dst = binary.LittleEndian.AppendUint64(dst, e.Term)
	dst = append(dst, byte(e.Type))
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(e.Key)))
	dst = append(dst, e.Key...)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(e.Value)))
	dst = append(dst, e.Value...)

	body := dst[start+headerSize:]
	crc := crc32.Checksum(body, castagnoli)
	binary.LittleEndian.PutUint32(dst[start:], crc)
	binary.LittleEndian.PutUint32(dst[start+4:], uint32(len(body)))

	return dst, nil
}

func decodeEntry(body []byte, wantCRC uint32) (Entry, error) {
	if crc32.Checksum(body, castagnoli) != wantCRC {
		return Entry{}, ErrChecksum
	}
	if len(body) < minBodySize {
		return Entry{}, ErrCorrupt
	}

	var e Entry
	off := 0
	e.Index = binary.LittleEndian.Uint64(body[off:])
	off += 8
	e.Term = binary.LittleEndian.Uint64(body[off:])
	off += 8
	e.Type = EntryType(body[off])
	if !e.Type.valid() {
		return Entry{}, ErrInvalidType
	}
	off++
	keyLen := binary.LittleEndian.Uint32(body[off:])
	off += 4
	if keyLen > MaxKeySize {
		return Entry{}, ErrCorrupt
	}
	if off+int(keyLen)+4 > len(body) {
		return Entry{}, ErrCorrupt
	}
	e.Key = bytes.Clone(body[off : off+int(keyLen)])
	off += int(keyLen)
	valLen := binary.LittleEndian.Uint32(body[off:])
	off += 4
	if valLen > MaxValueSize {
		return Entry{}, ErrCorrupt
	}
	if off+int(valLen) > len(body) {
		return Entry{}, ErrCorrupt
	}
	e.Value = bytes.Clone(body[off : off+int(valLen)])
	off += int(valLen)
	if off != len(body) {
		return Entry{}, ErrCorrupt
	}
	return e, nil
}
