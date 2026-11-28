// This package is temporary and is used for testing the interface.
// In later iterations Bplustree will implement the storage.
package memstore

import (
	"bytes"
	"fmt"

	"github.com/arnasmat/stupi-db/wal"
)

type Store struct {
	data map[string][]byte
}

func New() *Store {
	return &Store{data: make(map[string][]byte)}
}

func (s *Store) Get(key []byte) ([]byte, bool, error) {
	value, ok := s.data[string(key)]
	if !ok {
		return nil, false, nil
	}
	return bytes.Clone(value), true, nil
}

func (s *Store) Put(key, value []byte) error {
	s.data[string(key)] = bytes.Clone(value)
	return nil
}

func (s *Store) Delete(key []byte) (bool, error) {
	if _, ok := s.data[string(key)]; !ok {
		return false, nil
	}
	delete(s.data, string(key))
	return true, nil
}

func (s *Store) Apply(entry wal.Entry) (bool, error) {
	switch entry.Type {
	case wal.EntryPut:
		_, existed := s.data[string(entry.Key)]
		return existed, s.Put(entry.Key, entry.Value)
	case wal.EntryDelete:
		return s.Delete(entry.Key)
	default:
		return false, fmt.Errorf("memstore: unknown entry type %d", entry.Type)
	}
}
