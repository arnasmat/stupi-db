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

var (
	ErrClosed  = errors.New("db: closed")
	ErrAborted = errors.New("db: aborted after failure, reopen the database")
)

type DB struct {
	mu        sync.Mutex
	wal       *wal.WAL
	tree      *bplustree.BpTree
	nextIndex uint64
}

func (db *DB) applyToTree(e wal.Entry) error {
	switch e.Type {
	case wal.EntryPut:
		return db.tree.Put(e.Key, e.Value)
	case wal.EntryDelete:
		return db.tree.Delete(e.Key)
	default:
		return fmt.Errorf("db: unknown entry type %d at index %d", e.Type, e.Index)
	}
}

func (db *DB) replay(entries []wal.Entry, appliedIndex uint64) error {
	for _, e := range entries {
		if e.Index <= appliedIndex {
			continue
		}
		err := db.applyToTree(e)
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
	w, entries, err := wal.Open(walPath)

	if err != nil {
		return nil, fmt.Errorf("db: open wal: %w", err)
	}

	db := &DB{wal: w, tree: tree, nextIndex: 1}
	if err := db.replay(entries, 0); err != nil {
		return nil, err
	}
	if len(entries) > 0 {
		db.nextIndex = entries[len(entries)-1].Index + 1
	}

	ok = true
	return db, nil
}

func (db *DB) Get(key []byte) ([]byte, bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return nil, false, ErrClosed
	}
	return db.tree.Get(key)
}

func (db *DB) GetRange(startKey, endKey []byte) ([]bplustree.Entry, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return []bplustree.Entry{}, ErrClosed
	}
	return db.tree.GetRange(startKey, endKey)
}

func (db *DB) Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return nil, nil, ErrClosed
	}
	return db.tree.Traverse(startKey, pageSize)
}

func (db *DB) Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return nil, nil, ErrClosed
	}
	return db.tree.Continue(cursor)
}

func (db *DB) Put(key []byte, value []byte) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return ErrClosed
	}
	if err := db.tree.ValidatePut(key, value); err != nil {
		return err
	}
	e := wal.Entry{Index: db.nextIndex, Type: wal.EntryPut, Key: key, Value: value}
	if err := db.wal.Append(e); err != nil {
		return fmt.Errorf("db: put: %w", err)
	}
	db.nextIndex++
	if err := db.applyToTree(e); err != nil {
		return db.abort(err)
	}

	return nil
}

func (db *DB) Delete(key []byte) (bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return false, ErrClosed
	}
	_, found, err := db.tree.Get(key)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	e := wal.Entry{Index: db.nextIndex, Type: wal.EntryDelete, Key: key, Value: nil}
	if err := db.wal.Append(e); err != nil {
		return false, fmt.Errorf("db: delete: %w", err)
	}
	db.nextIndex++
	if err := db.applyToTree(e); err != nil {
		return false, db.abort(err)
	}

	return true, nil
}

func (db *DB) Apply(entry wal.Entry) (bool, error) {
	switch entry.Type {
	case wal.EntryPut:
		_, existed, err := db.Get(entry.Key)
		if err != nil {
			return false, err
		}
		return existed, db.Put(entry.Key, entry.Value)
	case wal.EntryDelete:
		return db.Delete(entry.Key)
	default:
		return false, fmt.Errorf("db: apply: unknown entry type %d", entry.Type)
	}
}

func (db *DB) ValidatePut(key, value []byte) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return ErrClosed
	}
	return db.tree.ValidatePut(key, value)
}

func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.tree == nil {
		return ErrClosed
	}
	treeErr := db.tree.Close()
	walErr := db.wal.Close()
	db.tree, db.wal = nil, nil
	return errors.Join(treeErr, walErr)
}

func (db *DB) abort(cause error) error {
	_ = db.tree.Abort()
	_ = db.wal.Close()
	db.tree, db.wal = nil, nil
	return fmt.Errorf("%w: %w", ErrAborted, cause)
}
