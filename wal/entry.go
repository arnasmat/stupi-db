package wal

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	MaxKeySize   = 1024
	MaxValueSize = 1 << 20
	headerSize   = 8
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
	EntryPut    EntryType = 1
	EntryDelete EntryType = 2
)

func (t EntryType) valid() bool {
	switch t {
	case EntryPut, EntryDelete:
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

func decodeEntry(buf []byte) (Entry, error) {
	return Entry{}, errors.New("not implemented")
}
