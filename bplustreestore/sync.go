package bplustreestore

import (
	"fmt"
	"time"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
)

const defaultSyncInterval = 30 * time.Second

func newStore(tree *bplustree.BpTree, syncInterval time.Duration) *Store {
	store := &Store{
		tree:        tree,
		stopSync:    make(chan struct{}),
		syncDone:    make(chan struct{}),
		syncedIndex: tree.AppliedIndex(),
	}
	go store.syncPeriodically(syncInterval)
	return store
}

func (store *Store) syncPeriodically(interval time.Duration) {
	defer close(store.syncDone)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-store.stopSync:
			return
		case <-ticker.C:
		}

		// Keep pages and applied index from the same completed Apply together.
		store.mu.Lock()
		if store.tree == nil {
			store.mu.Unlock()
			return
		}
		appliedIndex := store.tree.AppliedIndex()
		if appliedIndex != store.syncedIndex {
			if err := store.tree.Sync(); err != nil {
				store.syncErr = store.abort(fmt.Errorf("bplustreestore: periodic sync: %w", err))
				store.mu.Unlock()
				return
			}
			store.syncedIndex = appliedIndex
		}
		store.mu.Unlock()
	}
}
