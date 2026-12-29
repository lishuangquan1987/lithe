package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func benchCommits(n int) []Commit {
	out := make([]Commit, n)
	for pos := 0; pos < n; pos++ {
		idx := n - 1 - pos
		hash := fmt.Sprintf("%040x", idx+1)
		c := Commit{Hash: hash, ShortHash: strconv.FormatInt(int64(idx+1), 16),
			AuthorName: "Bench Author", AuthorEmail: "bench@example.invalid",
			Subject: fmt.Sprintf("commit %d", idx), Body: "benchmark body"}
		if idx > 0 {
			c.Parents = []string{fmt.Sprintf("%040x", idx)}
		}
		out[pos] = c
	}
	return out
}

func BenchmarkLayoutGraph10k(b *testing.B) {
	commits := benchCommits(10000)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if rows, _ := layoutGraph(commits); len(rows) != len(commits) {
			b.Fatal("short layout")
		}
	}
}

func BenchmarkParseStatus10k(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("# branch.oid 1111111111111111111111111111111111111111\x00")
	sb.WriteString("# branch.head main\x00")
	for i := 0; i < 10000; i++ {
		sb.WriteString("1 .M N... 100644 100644 100644 aaa bbb dir/file-")
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString(".go\x00")
	}
	data := []byte(sb.String())
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		got, err := parseStatus(data)
		if err != nil || len(got.Changes) != 10000 {
			b.Fatalf("parse: %v, %d", err, len(got.Changes))
		}
	}
}

func BenchmarkFilter10kCommits(b *testing.B) {
	rows := make([]CommitRow, 10000)
	commits := benchCommits(10000)
	for i := range rows {
		rows[i].Commit = commits[i]
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if len(filterCommits(rows, "commit 9999")) == 0 {
			b.Fatal("filter returned no match")
		}
	}
}
