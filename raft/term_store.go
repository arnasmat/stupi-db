package raft

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

type TermStore interface {
	Load() (term uint64, votedFor int, err error)
	Save(term uint64, votedFor int) error
}

const termFileSize = 16

type FileTermStore struct {
	path string
}

func NewFileTermStore(path string) *FileTermStore {
	return &FileTermStore{path: path}
}

func (store *FileTermStore) Load() (uint64, int, error) {
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("raft: read term file: %w", err)
	}
	if len(data) != termFileSize {
		return 0, 0, fmt.Errorf("raft: term file %q has %d bytes, want %d", store.path, len(data), termFileSize)
	}
	return binary.LittleEndian.Uint64(data), int(binary.LittleEndian.Uint64(data[8:])), nil
}

func (store *FileTermStore) Save(term uint64, votedFor int) error {
	data := binary.LittleEndian.AppendUint64(nil, term)
	data = binary.LittleEndian.AppendUint64(data, uint64(votedFor))

	tempPath := store.path + ".tmp"
	if err := writeAndSync(tempPath, data); err != nil {
		return fmt.Errorf("raft: write term file: %w", err)
	}
	if err := os.Rename(tempPath, store.path); err != nil {
		return fmt.Errorf("raft: replace term file: %w", err)
	}
	if err := syncDirectory(filepath.Dir(store.path)); err != nil {
		return fmt.Errorf("raft: sync term file directory: %w", err)
	}
	return nil
}

func writeAndSync(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
}

func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
