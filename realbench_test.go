package main

import (
	"context"
	"os"
	"testing"
)

// Run with LITHE_BENCH_REPO pointing at a repository made by tools/benchrepo.
// These benchmarks intentionally include the real git subprocess cost.
func realBenchRepo(b *testing.B) RepoInfo {
	b.Helper()
	dir := os.Getenv("LITHE_BENCH_REPO")
	if dir == "" {
		b.Skip("set LITHE_BENCH_REPO to a generated benchmark repository")
	}
	rr, err := openRepo(context.Background(), newGitRunner(), dir)
	if err != nil {
		b.Fatal(err)
	}
	return rr
}

func BenchmarkLoadMetaReal(b *testing.B) {
	rr := realBenchRepo(b)
	g := newGitRunner()
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := loadMeta(ctx, g, rr); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoadLog400Real(b *testing.B) {
	rr := realBenchRepo(b)
	g := newGitRunner()
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := loadLog(ctx, g, rr, "main", 400, 1); err != nil {
			b.Fatal(err)
		}
	}
}
