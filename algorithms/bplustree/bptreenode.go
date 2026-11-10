package bplustree

import "errors"

var (
	ErrNodeTooLarge       = errors.New("node exceeds page capacity")
	ErrPageEmpty          = errors.New("page empty/no kind detected")
	ErrInvalidNodeKind    = errors.New("invalid node kind")
	ErrInvalidCellCount   = errors.New("invalid cell count")
	ErrInvalidCellOffset  = errors.New("invalid cell offset")
	ErrInvalidKeyLength   = errors.New("invalid key length")
	ErrInvalidValueLength = errors.New("invalid value length")
)

const (
	slotSize        int64 = 4
	keyLengthSize   int64 = 4
	valueLengthSize int64 = 4
	pageIdSize      int64 = 8
)

// pretty much making inheritance and polymorphism here, but cant say I'm the biggest fan of this :D
type node interface {
	encode(blockSize uint32) (page []byte, err error)
}

func decodeNode(page []byte) (node, error) {
	if len(page) == 0 {
		return nil, ErrPageEmpty
	}

	switch page[0] {
	case leafNodeKind:
		return decodeLeafNode(page)
	case internalNodeKind:
		return decodeInternalNode(page)
	default:
		return nil, ErrInvalidNodeKind
	}
}
