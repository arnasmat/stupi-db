package bplustree

// A free list tracks which nodes have been freed up and can be replaced on write

type freeList []pageId

func (f *freeList) push(id pageId) {
	*f = append(*f, id)
}

func (f *freeList) pop() (id pageId, ok bool) {
	s := *f
	if len(s) == 0 {
		return 0, false
	}
	id = s[len(s)-1]
	*f = s[:len(s)-1]
	return id, true
}
