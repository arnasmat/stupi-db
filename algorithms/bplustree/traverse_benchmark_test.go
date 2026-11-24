// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
)

func BenchmarkTraverseMillionSequentialJSON(b *testing.B) {
	const entryCount = 1_000_000
	const pageSize = 1_000

	path := filepath.Join(b.TempDir(), "traverse.db")
	tree, err := Create(path, 8192)
	if err != nil {
		b.Fatal(err)
	}
	closeBenchmarkFileOnCleanup(b, tree.file)

	for i := 0; i < entryCount; i++ {
		key := fmt.Appendf(nil, "user:%010d", i)
		value, err := json.Marshal(struct {
			ID   uint64 `json:"id"`
			Name string `json:"name"`
		}{ID: uint64(i), Name: "Ada"})
		if err != nil {
			b.Fatal(err)
		}
		if err := tree.Put(key, value); err != nil {
			b.Fatal(err)
		}
	}

	totalEntries := 0
	totalBatches := 0
	b.ReportAllocs()
	for b.Loop() {
		result, cursor, err := tree.Traverse(nil, pageSize)
		if err != nil {
			b.Fatal(err)
		}
		totalEntries += len(result.Entries)
		totalBatches++
		for result.HasMore {
			result, cursor, err = tree.Continue(cursor)
			if err != nil {
				b.Fatal(err)
			}
			totalEntries += len(result.Entries)
			totalBatches++
		}
	}

	traverseTime := b.Elapsed()
	b.ReportMetric(traverseTime.Seconds()/float64(b.N), "traverse-s/op")
	b.ReportMetric(float64(totalEntries)/traverseTime.Seconds(), "entries/s")
	b.ReportMetric(float64(totalEntries)/float64(b.N), "entries/op")
	b.ReportMetric(float64(totalBatches)/float64(b.N), "batches/op")
	b.ReportMetric(float64(pageSize), "entries/batch")
	b.ReportMetric(float64(tree.pageCount), "db-pages")
	b.ReportMetric(float64(tree.level), "levels")

	if err := tree.Close(); err != nil {
		b.Fatal(err)
	}
}
