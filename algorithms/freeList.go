package algorithms

// A free list tracks which nodes have been freed up and can be replaced on write

type freeList []offset

func (f *freeList) push(off offset) {
	*f = append(*f, off)
}

func (f *freeList) pop() (off offset, ok bool) {
	s := *f
	if len(s) == 0 {
		return 0, false
	}
	off = s[len(s)-1]
	*f = s[:len(s)-1]
	return off, true
}
