// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func BenchmarkDeleteMixedPayloadSizes(b *testing.B) {
	keyByteCount := len(fmt.Appendf(nil, "user:%010d", 0))
	keyValueByteCounts := [...]int{30, 30, 1900, 1900}
	var values [4][]byte
	for index, byteCount := range keyValueByteCounts {
		values[index] = make([]byte, byteCount-keyByteCount)
	}

	path := filepath.Join(b.TempDir(), "delete-mixed-size.db")
	tree, err := Create(path, 8192)
	if err != nil {
		b.Fatal(err)
	}
	closeBenchmarkFileOnCleanup(b, tree.file)
	keys := make([][]byte, b.N)
	for index := range keys {
		key := fmt.Appendf(nil, "user:%010d", index)
		keys[index] = key
		if err := tree.Put(key, values[index%len(values)]); err != nil {
			b.Fatal(err)
		}
	}
	initialPages := tree.pageCount
	initialLevels := tree.level
	if err := tree.Close(); err != nil {
		b.Fatal(err)
	}
	tree, err = Open(path)
	if err != nil {
		b.Fatal(err)
	}
	closeBenchmarkFileOnCleanup(b, tree.file)
	runtime.GC()

	b.ReportAllocs()
	b.ResetTimer()
	for _, key := range keys {
		if err := tree.Delete(key); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()

	deleteTime := b.Elapsed()
	b.ReportMetric(deleteTime.Seconds(), "delete-s")
	b.ReportMetric(float64(b.N)/deleteTime.Seconds(), "deletes/s")
	b.ReportMetric(float64(initialPages), "initial-pages")
	b.ReportMetric(float64(initialLevels), "initial-levels")
	b.ReportMetric(float64(tree.pageCount-uint64(len(tree.freeBlocks))), "live-pages")
	b.ReportMetric(float64(len(tree.freeBlocks)), "free-pages")
	b.ReportMetric(float64(tree.level), "levels")

	closeStart := time.Now()
	if err := tree.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(time.Since(closeStart).Seconds(), "close-s")
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(info.Size())/(1024*1024), "db-MiB")

	reopened, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	closeBenchmarkFileOnCleanup(b, reopened.file)
	for _, index := range []int{0, b.N / 2, b.N - 1} {
		if _, found, err := reopened.Get(keys[index]); err != nil || found {
			b.Fatalf("deleted key %q found=%t, error=%v", keys[index], found, err)
		}
	}
	if err := reopened.Close(); err != nil {
		b.Fatal(err)
	}
}
