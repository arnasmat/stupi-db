// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestCursorRoundTrip(t *testing.T) {
	allBytes := make([]byte, 256)
	for i := range allBytes {
		allBytes[i] = byte(i)
	}
	for _, test := range []struct {
		name string
		key  []byte
	}{
		{name: "readable", key: []byte("abc")},
		{name: "nil"},
		{name: "empty", key: []byte{}},
		{name: "delimiters", key: []byte(";)(Cursor(\"\\")},
		{name: "control and binary", key: []byte{0x00, '\n', '\r', '\t', 0x80, 0xff}},
		{name: "unicode", key: []byte("ą猫")},
		{name: "all bytes", key: allBytes},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, pageSize := range []int{1, 20, math.MaxInt} {
				original := &Cursor{PageSize: pageSize, LastReturnedKey: test.key}
				token := original.Serialize()
				restored, err := Deserialize(token)
				if err != nil {
					t.Fatal(err)
				}
				if restored.PageSize != pageSize || !bytes.Equal(restored.LastReturnedKey, test.key) {
					t.Fatalf("round trip = %+v, want %+v", restored, original)
				}
				if restored.Serialize() != token {
					t.Fatal("round trip changed token")
				}
			}
		})
	}
}

func TestCursorTokenFormat(t *testing.T) {
	cursor := &Cursor{PageSize: 20, LastReturnedKey: []byte("abc")}
	if got := cursor.Serialize(); got != "Cursor(20;3;abc)" {
		t.Fatalf("Serialize = %q, want Cursor(20;3;abc)", got)
	}
	cursor.LastReturnedKey = nil
	if got := cursor.Serialize(); got != "Cursor(20;0;)" {
		t.Fatalf("empty key token = %q, want Cursor(20;0;)", got)
	}
	var absent *Cursor
	if got := absent.Serialize(); got != "" {
		t.Fatalf("nil cursor token = %q, want empty string", got)
	}
}

func TestDeserializeMalformedCursor(t *testing.T) {
	overflow := strconv.FormatUint(uint64(math.MaxInt)+1, 10)
	for _, token := range []string{
		"", "C", "Cursor", "Cursor(", ")", "Cursor()",
		"cursor(20;3;abc)", "Other(20;3;abc)",
		"Cursor(20;3;abc", "Cursor20;3;abc)",
		" Cursor(20;3;abc)", "Cursor(20;3;abc) ",
		"Cursor(20)", "Cursor(20;3)", "Cursor(;3;abc)",
		"Cursor(z;3;abc)", "Cursor(0;3;abc)", "Cursor(-1;3;abc)",
		"Cursor(1.5;3;abc)", "Cursor( 20;3;abc)",
		"Cursor(20;;abc)", "Cursor(20;z;abc)", "Cursor(20;-1;abc)",
		"Cursor(20;2;abc)", "Cursor(20;4;abc)", "Cursor(20;0;abc)",
		"Cursor(20;1;)", "Cursor(20;3;abc;extra)",
		"Cursor(20;3;abc))", "Cursor((20;3;abc)",
		fmt.Sprintf("Cursor(%s;3;abc)", overflow),
		fmt.Sprintf("Cursor(20;%s;abc)", overflow),
	} {
		t.Run(token, func(t *testing.T) {
			cursor, err := Deserialize(token)
			if cursor != nil || !errors.Is(err, ErrWrongCursorFormat) {
				t.Fatalf("Deserialize(%q) = (%v, %v), want ErrWrongCursorFormat", token, cursor, err)
			}
		})
	}
}

func TestContinueDeserializedCursor(t *testing.T) {
	keys := []string{"", "\x00", "(", ")", ";", "abc", "\xff"}
	tree, records := newRangeTestTree(t, keys)
	result, cursor, err := tree.Traverse(nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	var got []Entry
	for {
		got = append(got, result.Entries...)
		if !result.HasMore {
			if cursor != nil || cursor.Serialize() != "" {
				t.Fatal("final result retained a cursor token")
			}
			break
		}
		token := cursor.Serialize()
		if strings.Contains(token, "v:") {
			t.Fatal("token contains an entry value")
		}
		restored, err := Deserialize(token)
		if err != nil {
			t.Fatal(err)
		}
		result, cursor, err = tree.Continue(restored)
		if err != nil {
			t.Fatal(err)
		}
	}
	assertRangeEntries(t, got, referenceRangeEntries(records, nil, nil))
}
