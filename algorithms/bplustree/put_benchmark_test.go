// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func BenchmarkPutSequentialJSON(b *testing.B) {
	records := make([]struct{ key, value []byte }, b.N)
	for i := range records {
		records[i].key = fmt.Appendf(nil, "user:%010d", i)
		value, err := json.Marshal(struct {
			ID   uint64 `json:"id"`
			Name string `json:"name"`
		}{ID: uint64(i), Name: "Ada"})
		if err != nil {
			b.Fatal(err)
		}
		records[i].value = value
	}

	path := filepath.Join(b.TempDir(), "benchmark.db")
	tree, err := Create(path, 8192)
	if err != nil {
		b.Fatal(err)
	}
	closeBenchmarkFileOnCleanup(b, tree.file)

	b.ReportAllocs()
	b.ResetTimer()
	for _, record := range records {
		if err := tree.Put(record.key, record.value); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	insertTime := b.Elapsed()
	b.ReportMetric(insertTime.Seconds(), "insert-s")
	b.ReportMetric(float64(b.N)/insertTime.Seconds(), "inserts/s")
	b.ReportMetric(float64(tree.level), "levels")
	b.ReportMetric(float64(tree.pageCount), "pages")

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
		record := records[index]
		value, found, err := reopened.Get(record.key)
		if err != nil || !found || !bytes.Equal(value, record.value) {
			b.Fatalf("reopened Get(%q) = (%q, %t, %v), want %q", record.key, value, found, err, record.value)
		}
	}
	if err := reopened.Close(); err != nil {
		b.Fatal(err)
	}
}

func closeBenchmarkFileOnCleanup(b *testing.B, file *os.File) {
	b.Helper()
	b.Cleanup(func() {
		if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			b.Errorf("close benchmark file: %v", err)
		}
	})
}
