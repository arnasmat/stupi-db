package db

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/wal"
)

const (
	treeFileName = "tree.db"
	walFileName  = "wal.db"
)

var ErrClosed = errors.New("db: closed")

type DB struct {
	mu        sync.Mutex
	wal       *wal.WAL
	tree      *bplustree.BpTree
	nextIndex uint64
	err       error
}

func (d *DB) apply(e wal.Entry) error {
	switch e.Type {
	case wal.EntryPut:
		return d.tree.Put(e.Key, e.Value)
	case wal.EntryDelete:
		return d.tree.Delete(e.Key)
	default:
		return fmt.Errorf("db: unknown entry type %d at index %d", e.Type, e.Index)
	}
}

func (d *DB) replay(entries []wal.Entry, appliedIndex uint64) error {
	for _, e := range entries {
		if e.Index <= appliedIndex {
			continue
		}
		err := d.apply(e)
		if err != nil {
			return fmt.Errorf("db: replay index %d: %w", e.Index, err)
		}
	}
	return nil
}

func Create(dir string, blockSize uint32) (*DB, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("db: make directory %q: %w", dir, err)
	}

	walPath := filepath.Join(dir, walFileName)
	if _, err := os.Stat(walPath); err == nil {
		return nil, fmt.Errorf("db: create: wal already exists: %w", fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("db: create: stat wal: %w", err)
	}

	tree, err := bplustree.Create(filepath.Join(dir, treeFileName), blockSize)
	if err != nil {
		return nil, fmt.Errorf("db: create tree: %w", err)
	}
	return openWithTree(dir, tree)
}

func Open(dir string) (*DB, error) {
	walPath := filepath.Join(dir, walFileName)
	if _, err := os.Stat(walPath); err != nil {
		return nil, fmt.Errorf("db: open wal: %w", err)
	}

	tree, err := bplustree.Open(filepath.Join(dir, treeFileName))
	if err != nil {
		return nil, fmt.Errorf("db: open tree: %w", err)
	}
	return openWithTree(dir, tree)
}

func openWithTree(dir string, tree *bplustree.BpTree) (*DB, error) {
	var w *wal.WAL
	ok := false
	defer func() {
		if !ok {
			_ = tree.Abort()
			if w != nil {
				_ = w.Close()
			}
		}
	}()

	walPath := filepath.Join(dir, walFileName)
	var entries []wal.Entry
	w, entries, err := wal.Open(walPath)

	if err != nil {
		return nil, fmt.Errorf("db: open wal: %w", err)
	}

	d := &DB{wal: w, tree: tree, nextIndex: 1}
	if err := d.replay(entries, 0); err != nil {
		return nil, err
	}
	if len(entries) > 0 {
		d.nextIndex = entries[len(entries)-1].Index + 1
	}

	ok = true
	return d, nil
}

func (d *DB) Get(key []byte) ([]byte, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tree == nil {
		return nil, false, ErrClosed
	}
	return d.tree.Get(key)
}

func (d *DB) Put(key []byte, value []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tree == nil {
		return ErrClosed
	}
	if d.err != nil {
		return d.err
	}
	if err := d.tree.ValidatePut(key, value); err != nil {
		return err
	}
	e := wal.Entry{Index: d.nextIndex, Type: wal.EntryPut, Key: key, Value: value}
	if err := d.wal.Append(e); err != nil {
		return fmt.Errorf("db: put: %w", err)
	}
	d.nextIndex++
	if err := d.apply(e); err != nil {
		d.err = fmt.Errorf("db: tree diverged from wal: %w", err)
		return d.err
	}
	return nil
}

func (d *DB) Delete(key []byte) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tree == nil {
		return false, ErrClosed
	}
	if d.err != nil {
		return false, d.err
	}
	_, found, err := d.tree.Get(key)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	e := wal.Entry{Index: d.nextIndex, Type: wal.EntryDelete, Key: key, Value: nil}
	if err := d.wal.Append(e); err != nil {
		return false, fmt.Errorf("db: delete: %w", err)
	}
	d.nextIndex++
	if err := d.apply(e); err != nil {
		d.err = fmt.Errorf("db: tree diverged from wal: %w", err)
		return false, d.err
	}
	return true, nil
}

func (d *DB) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tree == nil {
		return ErrClosed
	}
	var treeErr error
	if d.err != nil {
		treeErr = d.tree.Abort()
	} else {
		treeErr = d.tree.Close()
	}
	walErr := d.wal.Close()
	d.tree, d.wal = nil, nil
	return errors.Join(d.err, treeErr, walErr)
}
