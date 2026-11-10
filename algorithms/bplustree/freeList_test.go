// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import "testing"

func TestFreeListPopEmpty(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		list freeList
	}{
		{name: "nil"},
		{name: "initialized", list: freeList{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if id, ok := test.list.pop(); id != 0 || ok {
				t.Fatalf("pop = (%d, %t), want (0, false)", id, ok)
			}
			if len(test.list) != 0 {
				t.Fatal("pop changed empty list length")
			}
		})
	}
}

func TestFreeListUsesLastInFirstOutOrder(t *testing.T) {
	t.Parallel()
	var list freeList
	ids := []pageId{0, 7, 1 << 40}
	for _, id := range ids {
		list.push(id)
	}
	for i := int64(len(ids)) - 1; i >= 0; i-- {
		if id, ok := list.pop(); !ok || id != ids[i] {
			t.Fatalf("pop = (%d, %t), want (%d, true)", id, ok, ids[i])
		}
	}
	if _, ok := list.pop(); ok {
		t.Fatal("drained list returned another page")
	}
	list.push(9)
	if id, ok := list.pop(); !ok || id != 9 {
		t.Fatalf("pop after reuse = (%d, %t), want (9, true)", id, ok)
	}
}
