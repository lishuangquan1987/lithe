package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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

func TestHistoryUncommittedRowUsesSharedFileArea(t *testing.T) {
	meta := shellTestMeta() // two uncommitted files: new.go staged, main.go unstaged
	raw := []Commit{
		{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "one", AuthorName: "Ada Lovelace"},
	}
	rows, maxLanes := layoutGraph(raw)
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		return wcTestPatch(req), nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history uncommitted row", func() bool {
		return tt.HasText("未提交的更改") && tt.HasText("2 个文件")
	})
	if a.selectedCommit.Peek() == historyUncommittedHash {
		t.Fatal("history selected the uncommitted row without a user choice")
	}
	if tt.HasText("提交信息") || tt.HasText("立即推送变更") {
		t.Fatalf("history showed the File Status commit box: %q", tt.Texts())
	}

	// Choosing the uncommitted row swaps in the same file list and diff area,
	// still without the commit box.
	a.selectedCommit.Set(historyUncommittedHash)
	waitTesterUntil(t, tt, "embedded file area", func() bool {
		return tt.HasText("已暂存文件 (1 文件)") && tt.HasText("未暂存文件 (1 文件)")
	})
	for _, want := range []string{"new.go", "main.go", "暂存所有", "取消所有暂存", "暂存所选", "取消选定暂存"} {
		if !tt.HasText(want) {
			t.Fatalf("embedded area missing %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("提交信息") || tt.HasText("立即推送变更") {
		t.Fatalf("embedded history file area has a commit box: %q", tt.Texts())
	}
	if err := tt.Click("main.go"); err != nil {
		t.Fatalf("select embedded file: %v", err)
	}
	waitTesterUntil(t, tt, "embedded diff loaded", func() bool {
		return a.selectedWCFile.Peek() == "u\x00main.go" && tt.HasText("Old text")
	})
}
