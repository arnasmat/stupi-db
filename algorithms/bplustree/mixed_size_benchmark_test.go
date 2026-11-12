// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package bplustree

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func BenchmarkPutMixedPayloadSizes(b *testing.B) {
	keyByteCount := len(fmt.Appendf(nil, "user:%010d", 0))
	keyValueByteCounts := [...]int{30, 30, 1900, 1900}
	var values [4][]byte
	for index, byteCount := range keyValueByteCounts {
		values[index] = bytes.Repeat([]byte("v"), byteCount-keyByteCount)
	}

	records := make([]struct{ key, value []byte }, b.N)
	var totalPayloadBytes int64
	for i := range records {
		records[i].key = fmt.Appendf(nil, "user:%010d", i)
		records[i].value = values[i%len(values)]
		totalPayloadBytes += int64(len(records[i].key) + len(records[i].value))
	}

	path := filepath.Join(b.TempDir(), "mixed-size.db")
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
	b.ReportMetric(float64(totalPayloadBytes)/(1024*1024), "payload-MiB")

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
