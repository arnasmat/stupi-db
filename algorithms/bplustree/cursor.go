package bplustree

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Cursor struct {
	PageSize        int
	LastReturnedKey []byte
}

var ErrWrongCursorFormat = errors.New("deserialize failed, wrong cursor format")

const (
	cursorTokenPrefix = "Cursor("
	cursorTokenSuffix = ")"
	cursorSeparator   = ";"
)

func (c *Cursor) Serialize() string {
	if c == nil {
		return ""
	}

	return fmt.Sprintf("Cursor(%d;%d;%s)", c.PageSize, len(c.LastReturnedKey), c.LastReturnedKey)
}

func Deserialize(in string) (*Cursor, error) {
	if !strings.HasPrefix(in, cursorTokenPrefix) || !strings.HasSuffix(in, cursorTokenSuffix) {
		return nil, ErrWrongCursorFormat
	}

	body := strings.TrimPrefix(in, cursorTokenPrefix)
	body = strings.TrimSuffix(body, cursorTokenSuffix)

	pageSizeText, remainingFields, found := strings.Cut(body, cursorSeparator)
	if !found {
		return nil, ErrWrongCursorFormat
	}
	pageSize, err := strconv.Atoi(pageSizeText)
	if err != nil || pageSize <= 0 {
		return nil, ErrWrongCursorFormat
	}

	keyLengthText, lastReturnedKey, found := strings.Cut(remainingFields, cursorSeparator)
	if !found {
		return nil, ErrWrongCursorFormat
	}
	keyLength, err := strconv.Atoi(keyLengthText)
	if err != nil || keyLength != len(lastReturnedKey) {
		return nil, ErrWrongCursorFormat
	}

	return &Cursor{
		PageSize:        pageSize,
		LastReturnedKey: []byte(lastReturnedKey),
	}, nil
}
