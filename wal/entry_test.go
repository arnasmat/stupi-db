// VIBECODED TESTS BY AI

package wal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"testing"
)

// splitRecord parses the 8-byte header of one encoded record and returns its
// body, the stored CRC, and the total record length.
func splitRecord(t *testing.T, rec []byte) (body []byte, crc uint32, total int) {
	t.Helper()
	if len(rec) < headerSize {
		t.Fatalf("record shorter than header: %d bytes", len(rec))
	}
	crc = binary.LittleEndian.Uint32(rec[0:4])
	n := int(binary.LittleEndian.Uint32(rec[4:8]))
	if headerSize+n > len(rec) {
		t.Fatalf("header length %d exceeds record size %d", n, len(rec)-headerSize)
	}
	return rec[headerSize : headerSize+n], crc, headerSize + n
}

// encodeBody encodes e and returns just its body, failing the test on error.
func encodeBody(t *testing.T, e Entry) []byte {
	t.Helper()
	rec, err := appendEntry(nil, e)
	if err != nil {
		t.Fatalf("appendEntry: %v", err)
	}
	body, _, _ := splitRecord(t, rec)
	return body
}

// assertEntryEqual compares field by field. reflect.DeepEqual is not used
// because decoding returns []byte{} where nil was encoded.
func assertEntryEqual(t *testing.T, got, want Entry) {
	t.Helper()
	if got.Index != want.Index {
		t.Errorf("Index = %d, want %d", got.Index, want.Index)
	}
	if got.Term != want.Term {
		t.Errorf("Term = %d, want %d", got.Term, want.Term)
	}
	if got.Type != want.Type {
		t.Errorf("Type = %d, want %d", got.Type, want.Type)
	}
	if !bytes.Equal(got.Key, want.Key) {
		t.Errorf("Key = %q, want %q", got.Key, want.Key)
	}
	if !bytes.Equal(got.Value, want.Value) {
		t.Errorf("Value len %d, want len %d (or contents differ)", len(got.Value), len(want.Value))
	}
}

func TestEntryRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		e    Entry
	}{
		{"put", Entry{Index: 1, Term: 1, Type: EntryPut, Key: []byte("key"), Value: []byte("value")}},
		{"delete without value", Entry{Index: 2, Term: 1, Type: EntryDelete, Key: []byte("key")}},
		{"empty key and value", Entry{Index: 3, Term: 2, Type: EntryPut}},
		{"empty non-nil key and value", Entry{Index: 3, Term: 2, Type: EntryPut, Key: []byte{}, Value: []byte{}}},
		{"max key size", Entry{Index: 4, Term: 2, Type: EntryPut, Key: bytes.Repeat([]byte("k"), MaxKeySize), Value: []byte("v")}},
		{"max value size", Entry{Index: 5, Term: 2, Type: EntryPut, Key: []byte("k"), Value: bytes.Repeat([]byte("v"), MaxValueSize)}},
		{"max uint64 index and term", Entry{Index: math.MaxUint64, Term: math.MaxUint64, Type: EntryPut, Key: []byte("k"), Value: []byte("v")}},
		{"binary key and value", Entry{Index: 6, Term: 3, Type: EntryPut, Key: []byte{0x00, 0xFF, 0x00}, Value: []byte{0xFF, 0x00, 0xFF}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, err := appendEntry(nil, tt.e)
			if err != nil {
				t.Fatalf("appendEntry: %v", err)
			}
			body, crc, total := splitRecord(t, rec)
			if total != len(rec) {
				t.Fatalf("header length covers %d bytes, record is %d", total, len(rec))
			}
			got, err := decodeEntry(body, crc)
			if err != nil {
				t.Fatalf("decodeEntry: %v", err)
			}
			assertEntryEqual(t, got, tt.e)
		})
	}
}

func TestAppendEntryLittleEndianLayout(t *testing.T) {
	e := Entry{Index: 0x0102030405060708, Term: 0x1112131415161718, Type: EntryPut, Key: []byte("ab"), Value: []byte("xyz")}
	body := encodeBody(t, e)

	want := []byte{
		0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01, // Index
		0x18, 0x17, 0x16, 0x15, 0x14, 0x13, 0x12, 0x11, // Term
		0x01,                   // Type
		0x02, 0x00, 0x00, 0x00, // key length
		'a', 'b',
		0x03, 0x00, 0x00, 0x00, // value length
		'x', 'y', 'z',
	}
	if !bytes.Equal(body, want) {
		t.Fatalf("body = % x\nwant   % x", body, want)
	}
}

func TestAppendEntryMultipleRecords(t *testing.T) {
	entries := []Entry{
		{Index: 1, Term: 1, Type: EntryPut, Key: []byte("a"), Value: []byte("1")},
		{Index: 2, Term: 1, Type: EntryDelete, Key: []byte("bb")},
		{Index: 3, Term: 2, Type: EntryPut, Key: []byte("ccc"), Value: []byte("333")},
	}

	buf := []byte("existing-prefix")
	prefixLen := len(buf)
	for _, e := range entries {
		var err error
		buf, err = appendEntry(buf, e)
		if err != nil {
			t.Fatalf("appendEntry: %v", err)
		}
	}

	if string(buf[:prefixLen]) != "existing-prefix" {
		t.Fatalf("prefix was overwritten: %q", buf[:prefixLen])
	}

	rest := buf[prefixLen:]
	for i, want := range entries {
		body, crc, total := splitRecord(t, rest)
		got, err := decodeEntry(body, crc)
		if err != nil {
			t.Fatalf("record %d: decodeEntry: %v", i, err)
		}
		assertEntryEqual(t, got, want)
		rest = rest[total:]
	}
	if len(rest) != 0 {
		t.Fatalf("%d trailing bytes after last record", len(rest))
	}
}

func TestAppendEntryRejectsInvalid(t *testing.T) {
	tests := []struct {
		name    string
		e       Entry
		wantErr error
	}{
		{"key too large", Entry{Type: EntryPut, Key: make([]byte, MaxKeySize+1)}, ErrKeyTooLarge},
		{"value too large", Entry{Type: EntryPut, Value: make([]byte, MaxValueSize+1)}, ErrValueTooLarge},
		{"zero type", Entry{Type: 0, Key: []byte("k")}, ErrInvalidType},
		{"unknown type", Entry{Type: 5, Key: []byte("k")}, ErrInvalidType},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dst := []byte("prefix")
			got, err := appendEntry(dst, tt.e)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if !bytes.Equal(got, []byte("prefix")) {
				t.Fatalf("dst modified on error: %q", got)
			}
		})
	}
}

func TestDecodeEntryChecksumMismatch(t *testing.T) {
	body := encodeBody(t, Entry{Index: 7, Term: 3, Type: EntryPut, Key: []byte("key"), Value: []byte("value")})
	crc := crc32.Checksum(body, castagnoli)

	t.Run("wrong crc", func(t *testing.T) {
		if _, err := decodeEntry(body, crc^1); !errors.Is(err, ErrChecksum) {
			t.Fatalf("err = %v, want ErrChecksum", err)
		}
	})

	t.Run("bit flip in every byte", func(t *testing.T) {
		for i := range body {
			corrupted := bytes.Clone(body)
			corrupted[i] ^= 0x01
			if _, err := decodeEntry(corrupted, crc); !errors.Is(err, ErrChecksum) {
				t.Fatalf("flip at byte %d: err = %v, want ErrChecksum", i, err)
			}
		}
	})
}

func TestDecodeEntryRejectsCorrupt(t *testing.T) {
	// Layout offsets for this entry: type @16, key length @17, key @21..24,
	// value length @24, value @28..33.
	valid := Entry{Index: 1, Term: 1, Type: EntryPut, Key: []byte("abc"), Value: []byte("hello")}
	const (
		typeOff   = 16
		keyLenOff = 17
		valLenOff = 21 + 3
	)

	tests := []struct {
		name    string
		mutate  func(b []byte) []byte
		wantErr error
	}{
		{"empty body", func(b []byte) []byte { return nil }, ErrCorrupt},
		{"shorter than minimum", func(b []byte) []byte { return b[:minBodySize-1] }, ErrCorrupt},
		{"zero type", func(b []byte) []byte { b[typeOff] = 0; return b }, ErrInvalidType},
		{"unknown type", func(b []byte) []byte { b[typeOff] = 5; return b }, ErrInvalidType},
		{"key length above max", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[keyLenOff:], MaxKeySize+1)
			return b
		}, ErrCorrupt},
		{"key length past end of body", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[keyLenOff:], 100)
			return b
		}, ErrCorrupt},
		{"key length huge uint32", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[keyLenOff:], math.MaxUint32)
			return b
		}, ErrCorrupt},
		{"value length above max", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[valLenOff:], MaxValueSize+1)
			return b
		}, ErrCorrupt},
		{"value length past end of body", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[valLenOff:], 100)
			return b
		}, ErrCorrupt},
		{"value truncated", func(b []byte) []byte { return b[:len(b)-1] }, ErrCorrupt},
		{"trailing bytes", func(b []byte) []byte { return append(b, 0x00) }, ErrCorrupt},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.mutate(encodeBody(t, valid))
			// Recompute the CRC so the length/type checks are reached instead
			// of failing early with ErrChecksum.
			crc := crc32.Checksum(body, castagnoli)
			if _, err := decodeEntry(body, crc); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestDecodeEntryDoesNotAliasInput(t *testing.T) {
	body := encodeBody(t, Entry{Index: 1, Term: 1, Type: EntryPut, Key: []byte("key"), Value: []byte("value")})
	crc := crc32.Checksum(body, castagnoli)

	e, err := decodeEntry(body, crc)
	if err != nil {
		t.Fatalf("decodeEntry: %v", err)
	}
	for i := range body {
		body[i] = 0xAA
	}
	if string(e.Key) != "key" || string(e.Value) != "value" {
		t.Fatalf("decoded entry changed after input was overwritten: key=%q value=%q", e.Key, e.Value)
	}
}

func FuzzDecodeEntry(f *testing.F) {
	seeds := []Entry{
		{Index: 1, Term: 1, Type: EntryPut, Key: []byte("k"), Value: []byte("v")},
		{Index: 2, Term: 1, Type: EntryDelete, Key: []byte("key")},
		{Index: 0, Term: 0, Type: EntryPut},
		{Index: math.MaxUint64, Term: math.MaxUint64, Type: EntryPut, Key: []byte{0}, Value: []byte{0xFF}},
	}
	for _, e := range seeds {
		rec, err := appendEntry(nil, e)
		if err != nil {
			f.Fatalf("appendEntry: %v", err)
		}
		f.Add(rec[headerSize:])
	}

	f.Fuzz(func(t *testing.T, body []byte) {
		// Use a matching CRC so the fuzzer exercises the parser, not just the
		// checksum check.
		e, err := decodeEntry(body, crc32.Checksum(body, castagnoli))
		if err != nil {
			return
		}
		// Anything that decodes must re-encode to the identical bytes.
		rec, err := appendEntry(nil, e)
		if err != nil {
			t.Fatalf("decoded entry failed to re-encode: %v", err)
		}
		if !bytes.Equal(rec[headerSize:], body) {
			t.Fatalf("re-encoded body differs\n got % x\nwant % x", rec[headerSize:], body)
		}
	})
}
