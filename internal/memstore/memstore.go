// This package is temporary and is used for testing the interface.
// In later iterations Bplustree will implement the storage.
package memstore

import "bytes"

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
