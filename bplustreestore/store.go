package bplustreestore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/wal"
)

const treeFileName = "tree.db"

var (
	ErrClosed   = errors.New("bplustreestore: closed")
	ErrAborted  = errors.New("bplustreestore: aborted after failure, reopen the database")
	ErrIndexGap = errors.New("bplustreestore: entry index skips ahead of applied index")
)

type Store struct {
	mu   sync.RWMutex
	tree *bplustree.BpTree

	stopSync    chan struct{}
	syncDone    chan struct{}
	syncErr     error
	syncedIndex uint64
}

func Create(dir string, blockSize uint32) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("bplustreestore: make directory %q: %w", dir, err)
	}
	tree, err := bplustree.Create(filepath.Join(dir, treeFileName), blockSize)
	if err != nil {
		return nil, fmt.Errorf("bplustreestore: create tree: %w", err)
	}
	return newStore(tree, defaultSyncInterval), nil
}

func Open(dir string) (*Store, error) {
	tree, err := bplustree.Open(filepath.Join(dir, treeFileName))
	if err != nil {
		return nil, fmt.Errorf("bplustreestore: open tree: %w", err)
	}
	return newStore(tree, defaultSyncInterval), nil
}

func (store *Store) Apply(entry wal.Entry) (bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.tree == nil {
		return false, errors.Join(ErrClosed, store.syncErr)
	}
	applied := store.tree.AppliedIndex()
	if entry.Index <= applied {
		return false, nil
	}
	if entry.Index != applied+1 {
		return false, fmt.Errorf("%w: got %d, want %d", ErrIndexGap, entry.Index, applied+1)
	}
	switch entry.Type {
	case wal.EntryPut:
		if err := store.tree.ValidatePut(entry.Key, entry.Value); err != nil {
			return false, fmt.Errorf("bplustreestore: apply entry %d: %w", entry.Index, err)
		}
	case wal.EntryDelete:
	case wal.EntryNoop, wal.EntryMembership:
		store.tree.SetAppliedIndex(entry.Index)
		return false, nil
	default:
		return false, fmt.Errorf("bplustreestore: apply: unknown entry type %d at index %d", entry.Type, entry.Index)
	}

	_, existed, err := store.tree.Get(entry.Key)
	if err != nil {
		return false, err
	}
	if entry.Type == wal.EntryDelete && !existed {
		store.tree.SetAppliedIndex(entry.Index)
		return false, nil
	}
	if err := store.applyToTree(entry); err != nil {
		return false, store.abort(err)
	}
	store.tree.SetAppliedIndex(entry.Index)
	return existed, nil
}

func (store *Store) applyToTree(entry wal.Entry) error {
	switch entry.Type {
	case wal.EntryPut:
		return store.tree.Put(entry.Key, entry.Value)
	case wal.EntryDelete:
		return store.tree.Delete(entry.Key)
	default:
		return fmt.Errorf("bplustreestore: apply: unknown entry type %d at index %d", entry.Type, entry.Index)
	}
}

func (store *Store) Get(key []byte) ([]byte, bool, error) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return nil, false, errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.Get(key)
}

func (store *Store) GetRange(startKey, endKey []byte) ([]bplustree.Entry, error) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return []bplustree.Entry{}, errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.GetRange(startKey, endKey)
}

func (store *Store) Traverse(startKey []byte, pageSize int) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return nil, nil, errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.Traverse(startKey, pageSize)
}

func (store *Store) Continue(cursor *bplustree.Cursor) (*bplustree.TraversalResult, *bplustree.Cursor, error) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return nil, nil, errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.Continue(cursor)
}

func (store *Store) PageSize() (uint32, error) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return 0, errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.BlockSize(), nil
}

func (store *Store) ValidatePut(key, value []byte) error {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.ValidatePut(key, value)
}

func (store *Store) AppliedIndex() (uint64, error) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if store.tree == nil {
		return 0, errors.Join(ErrClosed, store.syncErr)
	}
	return store.tree.AppliedIndex(), nil
}

func (store *Store) Close() error {
	store.mu.Lock()
	if store.tree == nil {
		err := errors.Join(ErrClosed, store.syncErr)
		store.mu.Unlock()
		return err
	}
	close(store.stopSync)
	err := store.tree.Close()
	store.tree = nil
	store.mu.Unlock()
	<-store.syncDone
	return err
}

func (store *Store) abort(cause error) error {
	close(store.stopSync)
	_ = store.tree.Abort()
	store.tree = nil
	return fmt.Errorf("%w: %w", ErrAborted, cause)
}
