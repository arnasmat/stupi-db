// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"slices"
	"testing"
)

func newRangeTestTree(t *testing.T, keys []string) (*BpTree, map[string][]byte) {
	t.Helper()
	tree := newGetTestTree(t, 0, 1, nil)
	records := make(map[string][]byte)
	for _, key := range keys {
		value := []byte("v:" + key)
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatal(err)
		}
		records[key] = value
	}
	return tree, records
}

func referenceRangeEntries(records map[string][]byte, startKey, endKey []byte) []Entry {
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var entries []Entry
	for _, key := range keys {
		if startKey != nil && key < string(startKey) {
			continue
		}
		if endKey != nil && key > string(endKey) {
			continue
		}
		entries = append(entries, Entry{Key: []byte(key), Value: bytes.Clone(records[key])})
	}
	return entries
}

func assertRangeEntries(t *testing.T, got, want []Entry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("entry count = %d, want %d; entries = %v", len(got), len(want), got)
	}
	for i := range want {
		if !bytes.Equal(got[i].Key, want[i].Key) || !bytes.Equal(got[i].Value, want[i].Value) {
			t.Fatalf("entry %d = (%x, %x), want (%x, %x)", i, got[i].Key, got[i].Value, want[i].Key, want[i].Value)
		}
	}
}

func assertTraversalPages(t *testing.T, tree *BpTree, result *TraversalResult, cursor *Cursor, want []Entry, pageSize int) {
	t.Helper()
	for {
		pageLength := min(pageSize, len(want))
		assertRangeEntries(t, result.Entries, want[:pageLength])
		want = want[pageLength:]
		if result.HasMore != (len(want) > 0) {
			t.Fatalf("HasMore = %t with %d entries remaining", result.HasMore, len(want))
		}
		if !result.HasMore {
			if cursor != nil {
				t.Fatal("exhausted traversal returned a continuation cursor")
			}
			return
		}
		if cursor == nil || cursor.PageSize != pageSize || !bytes.Equal(cursor.LastReturnedKey, result.Entries[pageLength-1].Key) {
			t.Fatal("cursor continuation state does not match its traversal result")
		}
		previous := cursor
		nextResult, nextCursor, err := tree.Continue(cursor)
		if err != nil {
			t.Fatal(err)
		}
		if nextCursor == previous {
			t.Fatal("Continue returned its input cursor instead of new continuation state")
		}
		result, cursor = nextResult, nextCursor
	}
}

func TestGetRangeInclusiveBoundsAndBinaryKeys(t *testing.T) {
	keys := []string{"", "\x00", "\x00a", "a", "a\x00", "a\x00\x00", "a\x01", "b", "\x7f", "\x80", "\xff"}
	tree, records := newRangeTestTree(t, keys)
	if err := tree.Put(nil, nil); err != nil {
		t.Fatal(err)
	}
	records[""] = nil
	bounds := [][]byte{nil, {}, []byte("\x00"), []byte("\x00b"), []byte("a"), []byte("a\x00"), []byte("a\x00a"), []byte("b"), []byte("c"), []byte("\x80"), []byte("\xff"), []byte("\xff\x00")}
	for i, startKey := range bounds {
		for j, endKey := range bounds {
			t.Run(fmt.Sprintf("start=%d/end=%d", i, j), func(t *testing.T) {
				entries, err := tree.GetRange(startKey, endKey)
				if err != nil {
					t.Fatal(err)
				}
				assertRangeEntries(t, entries, referenceRangeEntries(records, startKey, endKey))
			})
		}
	}
	tree = reopenGetTestTree(t, tree)
	entries, err := tree.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRangeEntries(t, entries, referenceRangeEntries(records, nil, nil))
}

func TestGetRangeEmptyTree(t *testing.T) {
	tree, _ := newRangeTestTree(t, nil)
	for _, bounds := range [][2][]byte{{nil, nil}, {{}, {}}, {[]byte("a"), []byte("z")}} {
		entries, err := tree.GetRange(bounds[0], bounds[1])
		if err != nil || len(entries) != 0 {
			t.Fatalf("empty range = (%v, %v)", entries, err)
		}
	}
}

func TestTraverseAndContinuePages(t *testing.T) {
	keys := make([]string, 300)
	for i := range keys {
		keys[i] = fmt.Sprintf("%04d", i)
	}
	tree, records := newRangeTestTree(t, keys)
	if tree.level < 3 {
		t.Fatalf("fixture levels = %d, want at least 3", tree.level)
	}
	for _, startKey := range [][]byte{nil, {}, []byte("0000"), []byte("0000a"), []byte("0123"), []byte("0299"), []byte("0300")} {
		for _, pageSize := range []int{1, 2, 5, 16, 100, 300, 301, math.MaxInt} {
			t.Run(fmt.Sprintf("start=%x/pageSize=%d", startKey, pageSize), func(t *testing.T) {
				result, cursor, err := tree.Traverse(startKey, pageSize)
				if err != nil {
					t.Fatal(err)
				}
				assertTraversalPages(t, tree, result, cursor, referenceRangeEntries(records, startKey, nil), pageSize)
			})
		}
	}
	tree = reopenGetTestTree(t, tree)
	result, cursor, err := tree.Traverse(nil, 17)
	if err != nil {
		t.Fatal(err)
	}
	assertTraversalPages(t, tree, result, cursor, referenceRangeEntries(records, nil, nil), 17)
}

func TestTraverseEmptyKeysAndExhaustion(t *testing.T) {
	tree, records := newRangeTestTree(t, []string{"", "\x00", "a", "a\x00", "\xff"})
	result, cursor, err := tree.Traverse(nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	assertTraversalPages(t, tree, result, cursor, referenceRangeEntries(records, nil, nil), 1)
	ended, endedCursor, err := tree.Traverse([]byte("\xff\xff"), 2)
	if err != nil || len(ended.Entries) != 0 || ended.HasMore || endedCursor != nil {
		t.Fatalf("past-end traversal = (%v, %v, %v)", ended, endedCursor, err)
	}
	if err := tree.Put([]byte("\xff\xff\xff"), []byte("new")); err != nil {
		t.Fatal(err)
	}
	empty, _ := newRangeTestTree(t, nil)
	result, cursor, err = empty.Traverse(nil, 3)
	if err != nil || result.HasMore || len(result.Entries) != 0 || cursor != nil {
		t.Fatalf("empty traversal = (%v, %v, %v)", result, cursor, err)
	}
}

func TestContinueSeesLiveChangesWithoutMutatingPreviousPage(t *testing.T) {
	tree, _ := newRangeTestTree(t, []string{"a", "c", "e", "g", "i"})
	first, firstCursor, err := tree.Traverse(nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"b": "behind", "d": "ahead", "e": "updated", "z": "last"} {
		if err := tree.Put([]byte(key), []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"c", "g"} {
		if err := tree.Delete([]byte(key)); err != nil {
			t.Fatal(err)
		}
	}
	second, secondCursor, err := tree.Continue(firstCursor)
	if err != nil {
		t.Fatal(err)
	}
	if second == first || !second.HasMore {
		t.Fatal("Continue did not produce a distinct non-final page")
	}
	assertRangeEntries(t, second.Entries, []Entry{{Key: []byte("d"), Value: []byte("ahead")}, {Key: []byte("e"), Value: []byte("updated")}})
	assertRangeEntries(t, first.Entries, []Entry{{Key: []byte("a"), Value: []byte("v:a")}, {Key: []byte("c"), Value: []byte("v:c")}})
	third, thirdCursor, err := tree.Continue(secondCursor)
	if err != nil || third.HasMore || thirdCursor != nil {
		t.Fatalf("last page = (%v, %v)", third, err)
	}
	assertRangeEntries(t, third.Entries, []Entry{{Key: []byte("i"), Value: []byte("v:i")}, {Key: []byte("z"), Value: []byte("last")}})
	repeated, _, err := tree.Continue(firstCursor)
	if err != nil {
		t.Fatal(err)
	}
	assertRangeEntries(t, repeated.Entries, second.Entries)
}

func TestContinueAfterMergesRootChangesAndPageReuse(t *testing.T) {
	keys := make([]string, 256)
	for i := range keys {
		keys[i] = fmt.Sprintf("k:%03d", i)
	}
	tree, records := newRangeTestTree(t, keys)
	result, cursor, err := tree.Traverse(nil, 5)
	if err != nil {
		t.Fatal(err)
	}
	bookmark := bytes.Clone(result.Entries[4].Key)
	originalPageCount := tree.pageCount
	for i := 0; i <= 200; i++ {
		if err := tree.Delete([]byte(keys[i])); err != nil {
			t.Fatal(err)
		}
		delete(records, keys[i])
	}
	newKeys := []string{"k:003a", "k:005a"}
	for i := 300; i < 380; i++ {
		newKeys = append(newKeys, fmt.Sprintf("k:%03d", i))
	}
	for _, key := range newKeys {
		value := []byte("v:" + key)
		if err := tree.Put([]byte(key), value); err != nil {
			t.Fatal(err)
		}
		records[key] = value
	}
	if tree.pageCount != originalPageCount {
		t.Fatalf("page count = %d, want reused allocation within %d pages", tree.pageCount, originalPageCount)
	}
	want := referenceRangeEntries(records, nil, nil)
	for len(want) > 0 && bytes.Compare(want[0].Key, bookmark) <= 0 {
		want = want[1:]
	}
	next, nextCursor, err := tree.Continue(cursor)
	if err != nil {
		t.Fatal(err)
	}
	assertTraversalPages(t, tree, next, nextCursor, want, 5)
	tree = reopenGetTestTree(t, tree)
	entries, err := tree.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRangeEntries(t, entries, referenceRangeEntries(records, nil, nil))
}

func TestRangeResultsAndCursorBookmarkAreCallerOwned(t *testing.T) {
	tree, _ := newRangeTestTree(t, []string{"a", "b", "c", "d"})
	entries, err := tree.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries[0].Key[0] = 'z'
	entries[0].Value[0] = 'X'
	assertGetResult(t, tree, []byte("a"), []byte("v:a"), true)
	result, cursor, err := tree.Traverse(nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	result.Entries[1].Key[0] = 'z'
	result.Entries[1].Value[0] = 'X'
	next, _, err := tree.Continue(cursor)
	if err != nil {
		t.Fatal(err)
	}
	assertRangeEntries(t, next.Entries, []Entry{{Key: []byte("c"), Value: []byte("v:c")}, {Key: []byte("d"), Value: []byte("v:d")}})
	assertGetResult(t, tree, []byte("b"), []byte("v:b"), true)
}

func TestRangeArgumentValidation(t *testing.T) {
	tree, _ := newRangeTestTree(t, []string{"a", "b"})
	for _, size := range []int{0, -1, math.MinInt} {
		result, cursor, err := tree.Traverse(nil, size)
		if result != nil || cursor != nil || !errors.Is(err, ErrInvalidPageSize) {
			t.Fatalf("Traverse pageSize %d = (%v, %v, %v)", size, result, cursor, err)
		}
	}
	for _, cursor := range []*Cursor{nil, {}, {PageSize: -1}} {
		next, nextCursor, err := tree.Continue(cursor)
		if next != nil || nextCursor != nil || !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("invalid Continue = (%v, %v, %v)", next, nextCursor, err)
		}
	}
}

func TestContinueReconstructedOnAnotherTree(t *testing.T) {
	for _, test := range []struct {
		name         string
		sourceKeys   []string
		receiverKeys []string
		pageSize     int
	}{
		{name: "missing last key", sourceKeys: []string{"a", "c", "e", "g"}, receiverKeys: []string{"a", "b", "d", "e", "g"}, pageSize: 2},
		{name: "empty key", sourceKeys: []string{"", "a"}, receiverKeys: []string{"", "\x00", "b"}, pageSize: 1},
		{name: "binary key", sourceKeys: []string{"\x00", "\x80", "\xff"}, receiverKeys: []string{"", "\x00a", "\x81", "\xff"}, pageSize: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			source, _ := newRangeTestTree(t, test.sourceKeys)
			result, cursor, err := source.Traverse(nil, test.pageSize)
			if err != nil {
				t.Fatal(err)
			}
			if !result.HasMore {
				t.Fatal("fixture did not produce a continuation")
			}
			encoded := cursor.Serialize()
			if err := source.Close(); err != nil {
				t.Fatal(err)
			}
			restored, err := Deserialize(encoded)
			if err != nil {
				t.Fatal(err)
			}
			receiver, records := newRangeTestTree(t, test.receiverKeys)
			want := referenceRangeEntries(records, nil, nil)
			for len(want) > 0 && bytes.Compare(want[0].Key, restored.LastReturnedKey) <= 0 {
				want = want[1:]
			}
			next, nextCursor, err := receiver.Continue(restored)
			if err != nil {
				t.Fatal(err)
			}
			assertTraversalPages(t, receiver, next, nextCursor, want, test.pageSize)
		})
	}
}

func TestContinueInvalidCursorDoesNotReadTree(t *testing.T) {
	tree, _ := newRangeTestTree(t, []string{"a"})
	ended, cursor, err := tree.Traverse(nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ended.HasMore || cursor != nil {
		t.Fatal("final result contains continuation state")
	}
	if err := tree.Close(); err != nil {
		t.Fatal(err)
	}
	tree.pager = newPager(tree.file, tree.blockSize)
	for _, cursor := range []*Cursor{cursor, {}} {
		next, nextCursor, err := tree.Continue(cursor)
		if next != nil || nextCursor != nil || !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("invalid Continue = (%v, %v, %v)", next, nextCursor, err)
		}
	}
}

func TestRangesSkipEmptyLeaves(t *testing.T) {
	tree := newTwoLevelGetTree(t)
	n, err := tree.readAndDecodeNode(1)
	if err != nil {
		t.Fatal(err)
	}
	leaf := n.(*leafNode)
	leaf.cells = nil
	if err := tree.storeNode(1, leaf); err != nil {
		t.Fatal(err)
	}
	var want []Entry
	for _, key := range []string{"ant", "bee", "t", "tiger", "z", "zebra"} {
		want = append(want, Entry{Key: []byte(key), Value: []byte(key + "-value")})
	}
	entries, err := tree.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRangeEntries(t, entries, want)
	result, cursor, err := tree.Traverse(nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	assertTraversalPages(t, tree, result, cursor, want, 2)
}

func TestRangeReadErrorsAndInclusiveEndDoesNotReadBeyondBound(t *testing.T) {
	tree := newTwoLevelGetTree(t)
	_, cursor, err := tree.Traverse([]byte("s"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.pager.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	tree.pager.discardBlock(2)
	if err := tree.file.Close(); err != nil {
		t.Fatal(err)
	}
	if entries, err := tree.GetRange(nil, nil); entries != nil || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("GetRange read error = (%v, %v)", entries, err)
	}
	if result, cursor, err := tree.Traverse([]byte("t"), 1); result != nil || cursor != nil || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Traverse read error = (%v, %v, %v)", result, cursor, err)
	}
	if next, nextCursor, err := tree.Continue(cursor); next != nil || nextCursor != nil || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Continue read error = (%v, %v, %v)", next, nextCursor, err)
	}
	tree.pager.discardBlock(1)
	entries, err := tree.GetRange([]byte("ant"), []byte("bee"))
	if err != nil {
		t.Fatal(err)
	}
	assertRangeEntries(t, entries, []Entry{{Key: []byte("ant"), Value: []byte("ant-value")}, {Key: []byte("bee"), Value: []byte("bee-value")}})
}

func TestRangeInitialSeekErrors(t *testing.T) {
	tree, _ := newRangeTestTree(t, []string{"a", "b", "c"})
	_, cursor, err := tree.Traverse(nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.pager.writeModifiedBlocks(); err != nil {
		t.Fatal(err)
	}
	tree.pager.discardBlock(tree.root)
	if err := tree.file.Close(); err != nil {
		t.Fatal(err)
	}
	if entries, err := tree.GetRange(nil, nil); entries != nil || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("GetRange seek error = (%v, %v)", entries, err)
	}
	if next, cursor, err := tree.Traverse(nil, 1); next != nil || cursor != nil || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Traverse seek error = (%v, %v, %v)", next, cursor, err)
	}
	if next, nextCursor, err := tree.Continue(cursor); next != nil || nextCursor != nil || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Continue seek error = (%v, %v, %v)", next, nextCursor, err)
	}
}

func TestRangeRejectsBrokenLeafLinks(t *testing.T) {
	for _, test := range []struct {
		name    string
		next    pageId
		wantErr error
	}{
		{name: "out of range", next: 99, wantErr: ErrInvalidPageId},
		{name: "internal node", next: 4, wantErr: ErrInvalidNodeKind},
		{name: "cycle", next: 0, wantErr: ErrInvalidPageId},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := newTwoLevelGetTree(t)
			n, err := tree.readAndDecodeNode(0)
			if err != nil {
				t.Fatal(err)
			}
			leaf := n.(*leafNode)
			leaf.next = test.next
			if err := tree.storeNode(0, leaf); err != nil {
				t.Fatal(err)
			}
			if entries, err := tree.GetRange(nil, nil); entries != nil || !errors.Is(err, test.wantErr) {
				t.Fatalf("broken-link GetRange = (%v, %v)", entries, err)
			}
			if result, cursor, err := tree.Traverse(nil, 100); result != nil || cursor != nil || !errors.Is(err, test.wantErr) {
				t.Fatalf("broken-link Traverse = (%v, %v, %v)", result, cursor, err)
			}
		})
	}
}

func TestRangeQueriesDoNotModifyStoredPages(t *testing.T) {
	keys := make([]string, 64)
	for i := range keys {
		keys[i] = fmt.Sprintf("%03d", i)
	}
	tree, records := newRangeTestTree(t, keys)
	tree = reopenGetTestTree(t, tree)
	dataPath := tree.file.Name()
	beforeData, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeBoot, err := os.ReadFile(dataPath + bootFileSuffix)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := tree.GetRange(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := referenceRangeEntries(records, nil, nil)
	assertRangeEntries(t, entries, want)
	result, cursor, err := tree.Traverse(nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	assertTraversalPages(t, tree, result, cursor, want, 3)
	for id, block := range tree.pager.blocks {
		if block.modified {
			t.Fatalf("range read dirtied page %d", id)
		}
	}
	if err := tree.Close(); err != nil {
		t.Fatal(err)
	}
	afterData, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	afterBoot, err := os.ReadFile(dataPath + bootFileSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeData, afterData) || !bytes.Equal(beforeBoot, afterBoot) {
		t.Fatal("range reads changed persisted data or metadata")
	}
}

func TestGetRangeAgainstModelAfterMixedWrites(t *testing.T) {
	tree, records := newRangeTestTree(t, nil)
	random := rand.New(rand.NewSource(42))
	for i := 0; i < 500; i++ {
		key := fmt.Sprintf("%04d", random.Intn(300))
		if i%3 == 0 {
			if _, exists := records[key]; exists {
				if err := tree.Delete([]byte(key)); err != nil {
					t.Fatal(err)
				}
				delete(records, key)
			}
		} else {
			value := []byte(fmt.Sprintf("v:%04d", i))
			if err := tree.Put([]byte(key), value); err != nil {
				t.Fatal(err)
			}
			records[key] = value
		}
		startKey := []byte(fmt.Sprintf("%04d", random.Intn(350)))
		endKey := []byte(fmt.Sprintf("%04d", random.Intn(350)))
		entries, err := tree.GetRange(startKey, endKey)
		if err != nil {
			t.Fatal(err)
		}
		assertRangeEntries(t, entries, referenceRangeEntries(records, startKey, endKey))
		if i%100 == 0 {
			tree = reopenGetTestTree(t, tree)
		}
	}
}
