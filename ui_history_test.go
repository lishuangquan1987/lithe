package main

import (
	"testing"
	"time"
)

func TestFilterCommitsAndDecorations(t *testing.T) {
	rows := []CommitRow{
		{Commit: Commit{Hash: "aaaa", ShortHash: "aaa", Subject: "Fix Race", AuthorName: "Ada", Decorations: []Decoration{
			{Kind: DecHead, Name: "HEAD"}, {Kind: DecLocalBranch, Name: "main", Current: true},
			{Kind: DecRemoteBranch, Name: "origin/main"}, {Kind: DecTag, Name: "v1"},
			{Kind: DecLocalBranch, Name: "extra"},
		}}},
		{Commit: Commit{Hash: "bbbb", ShortHash: "bbb", Subject: "docs", AuthorName: "Grace", Body: "readme"}},
	}
	if got := filterCommits(rows, "FIX"); len(got) != 1 || got[0].Hash != "aaaa" {
		t.Fatalf("filter=%v", historyKeyRows(got))
	}
	if got := filterCommits(rows, "readme"); len(got) != 1 || got[0].Hash != "bbbb" {
		t.Fatalf("body filter=%v", historyKeyRows(got))
	}
	if got := filterCommits(rows, ""); len(got) != 2 {
		t.Fatalf("empty filter=%v", historyKeyRows(got))
	}
	vis, more := visibleDecorations(rows[0].Commit)
	if len(vis) != 3 || more != 1 || vis[0].Kind != DecLocalBranch || vis[1].Kind != DecRemoteBranch {
		t.Fatalf("visible=%#v more=%d", vis, more)
	}
	if got := historyCommitFallback(rows, "bbbb"); got != "bbbb" {
		t.Fatal(got)
	}
	if got := historyCommitFallback(rows, "missing"); got != "aaaa" {
		t.Fatal(got)
	}
	if got := historyCommitFallback(nil, "x"); got != "" {
		t.Fatal(got)
	}
}

func TestHistoryTimeAndFileFallback(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-time.Hour, "刚刚"},
		{59 * time.Second, "刚刚"},
		{2 * time.Minute, "2 分钟前"},
		{3 * time.Hour, "3 小时前"},
		{4 * 24 * time.Hour, "4 天前"},
	}
	for _, c := range cases {
		if got := historyRelativeTime(now, now.Add(-c.d)); got != c.want {
			t.Errorf("d=%v got=%q want=%q", c.d, got, c.want)
		}
	}
	files := []FileChange{{Path: "a"}, {Path: "b"}}
	if got := historyFileFallback(files, "b"); got != "b" {
		t.Fatal(got)
	}
	if got := historyFileFallback(files, "missing"); got != "a" {
		t.Fatal(got)
	}
	if got := historyFileFallback(nil, "x"); got != "" {
		t.Fatal(got)
	}
}
