package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

type benchSchedulerClock struct{}

func (benchSchedulerClock) AfterFunc(time.Duration, func()) schedulerTimer {
	return benchSchedulerTimer{}
}

type benchSchedulerTimer struct{}

func (benchSchedulerTimer) Stop() bool { return true }

func benchRows10k() []CommitRow {
	commits := benchCommits(10000)
	rows := make([]CommitRow, len(commits))
	for i := range commits {
		rows[i].Commit = commits[i]
		rows[i].Paths = []string{fmt.Sprintf("dir/file-%d.go", i)}
	}
	return rows
}

func BenchmarkSearchLoadedMessage10k(b *testing.B) {
	rows := benchRows10k()
	q := SearchQuery{Field: SearchMessage, Text: "commit 9999"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := searchCommits(rows, q); len(got) == 0 {
			b.Fatal("message query returned no match")
		}
	}
}

func BenchmarkSearchLoadedPath10k(b *testing.B) {
	rows := benchRows10k()
	q := SearchQuery{Field: SearchPath, Text: "file-9999.go"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := searchCommits(rows, q); len(got) == 0 {
			b.Fatal("path query returned no match")
		}
	}
}

// A non-first keystroke reschedules one debounce timer. It must not start a
// git query or rebuild the Search view; the timer itself is verified by
// TestSearchViewDebouncesAndSearchButtonAccelerates.
func BenchmarkSearchDebounceReschedule(b *testing.B) {
	a := newApp(appTestConfig(), nil, newGitRunner(), nil, benchSchedulerClock{})
	a.search.lastDraft = SearchQuery{Field: SearchMessage, Text: "alpha"}
	a.search.executed.Set(SearchQuery{Field: SearchMessage, Text: "a"})
	q := SearchQuery{Field: SearchMessage, Text: "alpha"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.searchDraftChanged(q, false)
	}
	b.StopTimer()
	if a.search.executed.Peek().Text != "a" {
		b.Fatal("debounced draft executed a query before its timer")
	}
}

func BenchmarkSearchAllHistoryMessageReal(b *testing.B) {
	rr := realBenchRepo(b)
	g := newGitRunner()
	ctx := context.Background()
	q := SearchQuery{Field: SearchMessage, Text: "benchmark commit 9999", AllHistory: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := loadSearchAll(ctx, g, rr, q, 400, 1)
		if err != nil {
			b.Fatal(err)
		}
		if len(res.Commits) != 1 {
			b.Fatalf("message matches = %d, want 1", len(res.Commits))
		}
	}
}

func BenchmarkSearchAllHistoryPathReal(b *testing.B) {
	rr := realBenchRepo(b)
	g := newGitRunner()
	ctx := context.Background()
	q := SearchQuery{Field: SearchPath, Text: "file.txt", AllHistory: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := loadSearchAll(ctx, g, rr, q, 400, 1)
		if err != nil {
			b.Fatal(err)
		}
		// All fast-import commits reuse one tree, so Git's default history
		// simplification reports only the commit that introduced file.txt.
		// The scan still covers all history and exercises the icase pathspec.
		if len(res.Commits) != 1 {
			b.Fatalf("path matches = %d, want 1", len(res.Commits))
		}
	}
}

func BenchmarkSearchLoadedPathIndex400Real(b *testing.B) {
	rr := realBenchRepo(b)
	g := newGitRunner()
	ctx := context.Background()
	lm, err := loadLog(ctx, g, rr, "main", 400, 1)
	if err != nil {
		b.Fatal(err)
	}
	hashes := hashesFromSignature(commitHashSignature(lm.Commits))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		paths, err := loadSearchPaths(ctx, g, rr, hashes, 1)
		if err != nil {
			b.Fatal(err)
		}
		if len(paths) != len(hashes) {
			b.Fatalf("indexed commits = %d, want %d", len(paths), len(hashes))
		}
	}
}

func BenchmarkHistoryAllBranches400Real(b *testing.B) {
	rr := realBenchRepo(b)
	g := newGitRunner()
	ctx := context.Background()
	q := HistoryQuery{Scope: HistoryAllBranches, Order: HistoryDateOrder}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lm, err := loadHistory(ctx, g, rr, q, 400, 1)
		if err != nil {
			b.Fatal(err)
		}
		if len(lm.Commits) != 400 {
			b.Fatalf("rows = %d, want 400", len(lm.Commits))
		}
	}
}

func BenchmarkHistoryAuthorFilter400(b *testing.B) {
	commits := benchCommits(400)
	rows := make([]CommitRow, len(commits))
	for i := range commits {
		rows[i].Commit = commits[i]
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := filterHistoryByAuthor(rows, "no-such-author"); len(got) != 0 {
			b.Fatal("filter unexpectedly matched")
		}
	}
}
