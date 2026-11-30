package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const searchBenchFiles = 100_000

func BenchmarkFileTree(b *testing.B) {
	if os.Getenv("HUNCROW_SEARCH_BENCH") != "1" {
		b.Skip("set HUNCROW_SEARCH_BENCH=1 to create the 100k-file fixture")
	}
	root := b.TempDir()
	for group := range searchBenchFiles / 1000 {
		dir := filepath.Join(root, fmt.Sprintf("package-%03d", group))
		if err := os.Mkdir(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		for i := range 1000 {
			name := filepath.Join(dir, fmt.Sprintf("handler-%04d.go", i))
			if err := os.WriteFile(name, []byte("needle\n"), 0o600); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("Refresh", func(b *testing.B) {
		ix := NewIndex(root, IndexOptions{})
		for b.Loop() {
			if err := ix.Refresh(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
		if ix.Len() != searchBenchFiles || ix.Truncated() {
			b.Fatalf("Refresh indexed %d files, truncated = %t", ix.Len(), ix.Truncated())
		}
	})
	b.Run("RunFirstResult", benchmarkRunFirst(root))
}

func benchmarkRunFirst(root string) func(b *testing.B) {
	return func(b *testing.B) {
		query := Query{Pattern: "needle"}
		var elapsed time.Duration
		for b.Loop() {
			ctx, cancel := context.WithCancel(b.Context())
			start := time.Now()
			var first time.Duration
			_, err := Run(ctx, root, query, func(FileResult) {
				if first == 0 {
					first = time.Since(start)
				}
				cancel()
			})
			cancel()
			if !errors.Is(err, context.Canceled) || first == 0 {
				b.Fatalf("first result = %v, Run = %v", first, err)
			}
			elapsed += first
		}
		b.ReportMetric(float64(elapsed.Nanoseconds())/float64(b.N)/1e6, "ms-first/op")
	}
}

func BenchmarkIndexFind(b *testing.B) {
	ix := NewIndex(".", IndexOptions{})
	for i := range searchBenchFiles {
		path := fmt.Sprintf("package-%03d/handler-%05d.go", i/1000, i)
		if err := addIndexedFile(ix.files, path, ix.max); err != nil {
			b.Fatal(err)
		}
	}
	for _, tt := range []struct{ name, pattern string }{
		{"Subsequence", "hnd7"},
		{"BroadBasename", "handler"},
		{"Directory", "package"},
	} {
		b.Run(tt.name, func(b *testing.B) {
			for b.Loop() {
				if found := ix.Find(tt.pattern, 50); len(found) != 50 {
					b.Fatalf("Find returned %d matches", len(found))
				}
			}
		})
	}
}
