package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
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
	a.hooks.verifyCommit = func(context.Context, *gitRunner, RepoInfo, string) error { return nil }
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

func TestHistoryControls(t *testing.T) {
	meta := shellTestMeta()
	raw := []Commit{
		{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "Fix race", AuthorName: "Ada Lovelace", AuthorEmail: "ada@example.invalid"},
		{Hash: strings.Repeat("b", 40), ShortHash: "bbbbbbb", Subject: "Write docs", AuthorName: "Grace Hopper", AuthorEmail: "grace@example.invalid"},
	}
	rows, maxLanes := layoutGraph(raw)
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	var loads atomic.Int32
	queries := make(chan HistoryQuery, 64)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		loads.Add(1)
		queries <- q
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes, HasMore: true}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history controls rendered", func() bool {
		return loads.Load() >= 1 && tt.HasText("分支范围") && tt.HasText("显示远程分支")
	})
	for _, want := range []string{"分支范围", "显示远程分支", "排序", "作者", "过滤提交", "跳转到…"} {
		if !tt.HasText(want) {
			t.Fatalf("history controls missing %q: %q", want, tt.Texts())
		}
	}
	waitQuery := func(what string, want func(HistoryQuery) bool) HistoryQuery {
		t.Helper()
		var got HistoryQuery
		waitTesterUntil(t, tt, what, func() bool {
			for {
				select {
				case got = <-queries:
					if want(got) {
						return true
					}
				default:
					return false
				}
			}
		})
		return got
	}
	if q := waitQuery("initial query", func(q HistoryQuery) bool { return q.Scope == HistoryAllBranches }); !q.ShowRemote || q.Order != HistoryDateOrder {
		t.Fatalf("initial query = %#v", q)
	}

	// Show remote drives the real query.
	if err := tt.Click("显示远程分支"); err != nil {
		t.Fatalf("toggle show remote: %v", err)
	}
	if a.historyShowRemote.Peek() {
		t.Fatal("show remote checkbox did not toggle the signal")
	}
	if a.cfg.HistoryShowRemote {
		t.Fatal("show remote toggle was not persisted in the config snapshot")
	}
	if q := waitQuery("show remote off", func(q HistoryQuery) bool { return !q.ShowRemote && q.Scope == HistoryAllBranches }); q.Scope != HistoryAllBranches {
		t.Fatalf("query after show remote = %#v", q)
	}

	// The scope combo switches the query to the current branch and back.
	if err := tt.Click("所有分支"); err != nil {
		t.Fatalf("open scope combo: %v", err)
	}
	if err := tt.Click("当前分支"); err != nil {
		t.Fatalf("choose current branch: %v", err)
	}
	if q := waitQuery("current branch query", func(q HistoryQuery) bool { return q.Scope == HistoryCurrentBranch }); q.Ref != "main" {
		t.Fatalf("current branch query = %#v", q)
	}
	if err := tt.Click("当前分支"); err != nil {
		t.Fatalf("open scope combo again: %v", err)
	}
	if err := tt.Click("所有分支"); err != nil {
		t.Fatalf("choose all branches: %v", err)
	}
	q := waitQuery("all branches query", func(q HistoryQuery) bool { return q.Scope == HistoryAllBranches })
	if q.ShowRemote {
		t.Fatalf("all branches query lost show remote signal: %#v", q)
	}

	// Order drives the query.
	if err := tt.Click("按日期排序"); err != nil {
		t.Fatalf("open order combo: %v", err)
	}
	if err := tt.Click("按祖先排序"); err != nil {
		t.Fatalf("choose ancestor order: %v", err)
	}
	if q := waitQuery("ancestor query", func(q HistoryQuery) bool { return q.Order == HistoryAncestorOrder }); q.Order != HistoryAncestorOrder {
		t.Fatalf("order query = %#v", q)
	}
	if a.cfg.HistoryOrder != "ancestor" {
		t.Fatalf("order control did not update the config snapshot: %q", a.cfg.HistoryOrder)
	}

	// The commit filter input is bound to the view filter signal and filters
	// only loaded rows (no new git request).
	before := loads.Load()
	if err := tt.Focus("过滤提交"); err != nil {
		t.Fatalf("focus commit filter: %v", err)
	}
	tt.Type("Write")
	if a.logQuery.Peek() != "Write" {
		t.Fatalf("commit filter input = %q", a.logQuery.Peek())
	}
	waitTesterUntil(t, tt, "commit filter narrows loaded rows", func() bool {
		return !tt.HasText("Fix race")
	})
	if after := loads.Load(); after != before {
		t.Fatalf("commit filter input reloaded history: %d -> %d", before, after)
	}
	tt.Key(0, ui.KeyEscape)
	if a.logQuery.Peek() != "" {
		t.Fatalf("Escape did not clear the commit filter: %q", a.logQuery.Peek())
	}
	tt.Frame()
	before = loads.Load()

	// Author filters only the loaded rows; it never triggers git.
	if err := tt.Focus("作者"); err != nil {
		t.Fatalf("focus author: %v", err)
	}
	tt.Type("Ada")
	if a.historyAuthor.Peek() != "Ada" {
		t.Fatalf("author input = %q", a.historyAuthor.Peek())
	}
	waitTesterUntil(t, tt, "author filtered", func() bool { return !tt.HasText("Write docs") })
	if after := loads.Load(); after != before {
		t.Fatalf("author input reloaded history: %d -> %d", before, after)
	}

	// Jump to a loaded commit (even through the active author filter) and
	// clear the filters so the row is visible.
	if err := tt.Click("跳转到…"); err != nil {
		t.Fatalf("open jump: %v", err)
	}
	if err := tt.Focus("跳转目标"); err != nil {
		t.Fatalf("focus jump: %v", err)
	}
	tt.Type("Write docs")
	tt.Key(0, ui.KeyEnter)
	waitTesterUntil(t, tt, "jump selects commit", func() bool {
		return a.selectedCommit.Peek() == strings.Repeat("b", 40)
	})
	if a.historyAuthor.Peek() != "" || a.logQuery.Peek() != "" {
		t.Fatalf("jump kept filters: author=%q log=%q", a.historyAuthor.Peek(), a.logQuery.Peek())
	}

	// A missing jump asks for the next 400 commits instead of pretending.
	if err := tt.Click("跳转到…"); err != nil {
		t.Fatalf("reopen jump: %v", err)
	}
	if err := tt.Focus("跳转目标"); err != nil {
		t.Fatalf("focus jump again: %v", err)
	}
	beforeLimit := a.logLimit.Peek()
	tt.Type("zzz-no-such-commit")
	tt.Key(0, ui.KeyEnter)
	waitTesterUntil(t, tt, "jump loads more", func() bool { return a.logLimit.Peek() == beforeLimit+400 })
	if !tt.HasText("正在加载更多") {
		t.Fatalf("missing jump message: %q", tt.Texts())
	}
	if q := waitQuery("expanded limit", func(q HistoryQuery) bool { return q.Scope == HistoryAllBranches }); q.Scope != HistoryAllBranches {
		t.Fatalf("expanded query = %#v", q)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestHistoryControlsDiscardStaleQueryResult(t *testing.T) {
	meta := shellTestMeta()
	makeRows := func(subject string) ([]CommitRow, int) {
		return layoutGraph([]Commit{
			{Hash: strings.Repeat("c", 40), ShortHash: "ccccccc", Subject: subject, AuthorName: "Ada"},
		})
	}
	initialRows, maxLanes := makeRows("initial result")
	staleRows, _ := makeRows("stale result")
	freshRows, _ := makeRows("fresh result")
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	var calls atomic.Int32
	releaseStale := make(chan struct{})
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(ctx context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		n := calls.Add(1)
		switch n {
		case 1:
			return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: initialRows, MaxLanes: maxLanes}, nil
		case 2:
			<-releaseStale
			return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: staleRows, MaxLanes: maxLanes}, nil
		default:
			return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: freshRows, MaxLanes: maxLanes}, nil
		}
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "initial result", func() bool { return tt.HasText("initial result") })

	if err := tt.Click("按日期排序"); err != nil {
		t.Fatalf("open order combo: %v", err)
	}
	if err := tt.Click("按祖先排序"); err != nil {
		t.Fatalf("choose ancestor: %v", err)
	}
	waitTesterUntil(t, tt, "stale request started", func() bool { return calls.Load() == 2 })
	if err := tt.Click("显示远程分支"); err != nil {
		t.Fatalf("toggle show remote while pending: %v", err)
	}
	waitTesterUntil(t, tt, "fresh result", func() bool { return tt.HasText("fresh result") })
	close(releaseStale)
	for i := 0; i < 30; i++ {
		tt.Frame()
	}
	if tt.HasText("stale result") {
		t.Fatalf("stale query result was shown: %q", tt.Texts())
	}
	if !tt.HasText("fresh result") {
		t.Fatalf("fresh result lost after stale return: %q", tt.Texts())
	}
}

func TestHistoryCommitDetail(t *testing.T) {
	meta := shellTestMeta()
	ts := time.Date(2026, 12, 28, 15, 4, 0, 0, time.UTC)
	hash := strings.Repeat("a", 40)
	parent1 := strings.Repeat("b", 40)
	parent2 := strings.Repeat("c", 40)
	raw := []Commit{
		{
			Hash: hash, ShortHash: "aaaaaaa", Parents: []string{parent1, parent2},
			AuthorName: "Ada Lovelace", AuthorEmail: "ada@example.invalid", AuthorTime: ts,
			CommitterName: "Grace Hopper", CommitterEmail: "grace@example.invalid",
			CommitTime: ts, Subject: "Merge feature into main", Body: "Body line",
		},
		{Hash: parent1, ShortHash: "bbbbbbb", Subject: "first parent", AuthorName: "Ada"},
		{Hash: parent2, ShortHash: "ccccccc", Subject: "second parent", AuthorName: "Grace"},
	}
	rows, maxLanes := layoutGraph(raw)
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	details := make(chan Commit, 4)
	var diffMu = make(chan DiffRequest, 8)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		details <- c
		return CommitDetail{Hash: c.Hash, IsMerge: len(c.Parents) > 1, Files: []FileChange{
			{Status: 'M', Path: "docs/guide.md"},
			{Status: 'A', Path: "internal/x.go"},
			{Status: 'R', Path: "new/name.go", OrigPath: "old/name.go"},
		}, Signature: CommitSignature{
			Status: SignatureGood, Signer: "Ada Lovelace <ada@example.invalid>", Fingerprint: "SHA256:test-fingerprint",
		}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		diffMu <- req
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old line\n", New: "new line\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "commit detail loaded", func() bool {
		return tt.HasText("Merge feature into main") && tt.HasText("变更文件")
	})
	select {
	case c := <-details:
		if c.Hash != hash {
			t.Fatalf("detail loaded for %q", c.Hash)
		}
	default:
		t.Fatal("loadCommitDetail was not called")
	}
	for _, want := range []string{
		"提交： " + hash + " [aaaaaaa]",
		"父级：", "bbbbbbb", "ccccccc",
		"作者： Ada Lovelace <ada@example.invalid>",
		"日期： " + ts.In(time.Local).Format("2006-01-02 15:04"),
		"提交者： Grace Hopper <grace@example.invalid>",
		"签名： 签名有效",
		"Body line",
		"合并提交 · 以下差异相对第一父提交",
		"变更文件", "(3 文件)", "docs", "internal", "guide.md", "x.go",
	} {
		if !tt.HasText(want) {
			t.Fatalf("commit detail missing %q; texts=%q", want, tt.Texts())
		}
	}

	// Selecting a file in the tree requests the commit diff against the first
	// parent only.
	if err := tt.Click("x.go"); err != nil {
		t.Fatalf("select detail file: %v", err)
	}
	waitTesterUntil(t, tt, "detail diff loaded", func() bool {
		return a.selectedDetFile.Peek() == "internal/x.go" && tt.HasText("Old text")
	})
	var req DiffRequest
	select {
	case req = <-diffMu:
		// drain older requests until the selected file one is seen
		for req.Path != "internal/x.go" {
			select {
			case req = <-diffMu:
			default:
				t.Fatalf("no diff request for internal/x.go, last=%#v", req)
			}
		}
	default:
		t.Fatal("no diff request captured")
	}
	if req.Source != DiffCommit || req.Hash != hash || req.ParentHash != parent1 || req.Path != "internal/x.go" {
		t.Fatalf("detail diff request = %#v", req)
	}

	// The file pane's real view toggle switches to a flat list without the
	// folder rows. The rename keeps its old → new label.
	if err := tt.Click("平铺"); err != nil {
		t.Fatalf("switch flat view: %v", err)
	}
	waitTesterUntil(t, tt, "flat file list", func() bool { return !tt.HasExactText("docs") })
	if !tt.HasText("old/name.go → new/name.go") {
		t.Fatalf("flat list lost the rename label: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestHistoryContextActions(t *testing.T) {
	meta := shellTestMeta()
	hashA := strings.Repeat("a", 40)
	hashB := strings.Repeat("b", 40)
	raw := []Commit{
		{
			Hash: hashA, ShortHash: "aaaaaaa", Subject: "First change",
			AuthorName: "Ada", AuthorEmail: "ada@example.invalid",
			Body: "First body", Parents: []string{hashB},
		},
		{Hash: hashB, ShortHash: "bbbbbbb", Subject: "Second change", AuthorName: "Grace"},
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
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history rows", func() bool { return tt.HasText("Second change") })

	// Right-click selects the row before its menu is built.
	if a.selectedCommit.Peek() == hashB {
		t.Fatal("second commit was preselected; the test needs a change")
	}
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click history row: %v", err)
	}
	if a.selectedCommit.Peek() != hashB {
		t.Fatalf("right-click did not select the row: %q", a.selectedCommit.Peek())
	}
	for _, want := range []string{
		"检出此提交", "从此提交创建分支…", "为此提交创建标签…",
		"合并到当前分支…", "将当前分支变基到所选提交…", "拣选提交…", "回退提交…",
		"重置到该提交…", "复制哈希", "复制提交信息",
	} {
		if _, ok := tt.AccessByRole(ui.RoleMenuItem, want); !ok {
			t.Fatalf("drawn History menu missing item %q", want)
		}
	}
	if tt.SystemMenu() != nil {
		t.Fatal("History row opened a system menu; it should be drawn in the window")
	}

	// Copy actions use the right-clicked row, not the previously selected one.
	if err := tt.Click("复制哈希"); err != nil {
		t.Fatalf("copy hash menu: %v", err)
	}
	if got := tt.Clipboard(); got != hashB {
		t.Fatalf("copied hash = %q, want %q", got, hashB)
	}
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click again: %v", err)
	}
	if err := tt.Click("复制提交信息"); err != nil {
		t.Fatalf("copy message menu: %v", err)
	}
	if got := tt.Clipboard(); got != "Second change" {
		t.Fatalf("copied message = %q", got)
	}

	// Create branch and tag dialogs receive the right-clicked commit.
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click for branch: %v", err)
	}
	if err := tt.Click("从此提交创建分支…"); err != nil {
		t.Fatalf("create branch menu: %v", err)
	}
	b := a.dialogs().branch
	if !b.open.Peek() || b.start != hashB {
		t.Fatalf("branch dialog start = %q open=%v", b.start, b.open.Peek())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel branch dialog: %v", err)
	}
	if b.open.Peek() {
		t.Fatal("branch dialog stayed open after cancel")
	}

	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click for tag: %v", err)
	}
	if err := tt.Click("为此提交创建标签…"); err != nil {
		t.Fatalf("tag menu: %v", err)
	}
	tag := a.dialogs().tag
	if !tag.open.Peek() || tag.rev != hashB || !strings.Contains(tag.label, "Second change") {
		t.Fatalf("tag dialog rev=%q label=%q open=%v", tag.rev, tag.label, tag.open.Peek())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel tag dialog: %v", err)
	}

	// Every write action opens its real confirmation, seeded with the commit.
	type dialogCase struct {
		label string
		title string
		open  func() bool
		rev   func() string
	}
	dialogs := []dialogCase{
		{"检出此提交", "检出此提交", func() bool { return a.dialogs().historyCheckout.open.Peek() },
			func() string { return a.dialogs().historyCheckout.rev }},
		{"合并到当前分支…", "选择一个提交合并到当前的分支", func() bool { return a.dialogs().merge.open.Peek() },
			func() string { return a.dialogs().merge.selectedHash.Peek() }},
		{"将当前分支变基到所选提交…", "将当前分支变基到所选提交", func() bool { return a.dialogs().historyRebase.open.Peek() },
			func() string { return a.dialogs().historyRebase.rev }},
		{"拣选提交…", "拣选提交", func() bool { return a.dialogs().historyCherryPick.open.Peek() },
			func() string { return a.dialogs().historyCherryPick.rev }},
		{"回退提交…", "回退提交", func() bool { return a.dialogs().historyRevert.open.Peek() },
			func() string { return a.dialogs().historyRevert.rev }},
		{"重置到该提交…", "重置到该提交", func() bool { return a.dialogs().reset.open.Peek() },
			func() string { return a.dialogs().reset.rev }},
	}
	for _, dc := range dialogs {
		if err := tt.RightClick("Second change"); err != nil {
			t.Fatalf("right-click for %s: %v", dc.label, err)
		}
		if err := tt.Click(dc.label); err != nil {
			t.Fatalf("choose %s: %v", dc.label, err)
		}
		if !dc.open() || dc.rev() != hashB {
			t.Fatalf("%s dialog open=%v rev=%q", dc.label, dc.open(), dc.rev())
		}
		if !tt.HasText(dc.title) {
			t.Fatalf("%s dialog title missing; texts=%q", dc.label, tt.Texts())
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatalf("cancel %s dialog: %v", dc.label, err)
		}
		if dc.open() {
			t.Fatalf("%s dialog remained open", dc.label)
		}
	}

	// Reset defaults to Mixed; Hard stays disabled until its consequence is
	// explicitly acknowledged.
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click for reset modes: %v", err)
	}
	if err := tt.Click("重置到该提交…"); err != nil {
		t.Fatalf("open reset dialog: %v", err)
	}
	if a.dialogs().reset.mode.Peek() != "mixed" {
		t.Fatalf("reset default mode = %q", a.dialogs().reset.mode.Peek())
	}
	if err := tt.Click("Hard"); err != nil {
		t.Fatalf("select Hard: %v", err)
	}
	if a.dialogs().reset.mode.Peek() != "hard" {
		t.Fatalf("reset mode after click = %q", a.dialogs().reset.mode.Peek())
	}
	if info, ok := tt.AccessByRole(ui.RoleButton, "重置"); !ok || !info.Disabled {
		t.Fatalf("Hard reset should be disabled until acknowledged: ok=%v info=%+v", ok, info)
	}
	if err := tt.Click("我了解 Hard 会丢失未提交的更改"); err != nil {
		t.Fatalf("acknowledge Hard: %v", err)
	}
	waitTesterUntil(t, tt, "Hard reset enabled after acknowledgement", func() bool {
		info, ok := tt.AccessByRole(ui.RoleButton, "重置")
		return ok && !info.Disabled
	})
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel reset dialog: %v", err)
	}
	if a.dialogs().reset.open.Peek() {
		t.Fatal("reset dialog stayed open after cancel")
	}

	// Busy disables every write item with a reason; copy stays available and
	// choosing a disabled item does not open a dialog or start a write.
	a.busyCount.Set(1)
	tt.Frame()
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click while busy: %v", err)
	}
	for _, want := range []string{
		"检出此提交", "合并到当前分支…", "将当前分支变基到所选提交…", "拣选提交…", "回退提交…", "重置到该提交…",
	} {
		if info, ok := tt.AccessByRole(ui.RoleMenuItem, want); !ok || !info.Disabled {
			t.Fatalf("busy drawn menu item %q should be disabled: ok=%v info=%+v", want, ok, info)
		}
	}
	for _, want := range []string{"复制哈希", "复制提交信息"} {
		if info, ok := tt.AccessByRole(ui.RoleMenuItem, want); !ok || info.Disabled {
			t.Fatalf("copy drawn menu item %q should stay enabled: ok=%v info=%+v", want, ok, info)
		}
	}
	beforeDialog := a.dialogs().historyCheckout.open.Peek()
	_ = tt.Click("检出此提交")
	if a.dialogs().historyCheckout.open.Peek() != beforeDialog || a.busyCount.Peek() != 1 {
		t.Fatal("disabled menu item started an action")
	}
	tt.Key(0, ui.KeyEscape)
	a.busyCount.Set(0)
	tt.Frame()

	// Pure table check: busy gates writes, never copy.
	items := historyMenuItems(rows[1], meta, true)
	for _, it := range items {
		if it.Separator {
			continue
		}
		switch it.ID {
		case histMenuCopyHash, histMenuCopyMessage:
			if it.Disabled {
				t.Fatalf("copy %q disabled while busy", it.ID)
			}
		default:
			if !it.Disabled || it.Reason == "" {
				t.Fatalf("write %q not disabled with reason while busy: %+v", it.ID, it)
			}
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestHistoryLoadErrorAndRetry(t *testing.T) {
	meta := shellTestMeta()
	rows, maxLanes := layoutGraph([]Commit{{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "after retry"}})
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	var failing atomic.Bool
	failing.Store(true)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		if failing.Load() {
			return LogModel{}, errors.New("history boom")
		}
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history error", func() bool {
		return tt.HasText("加载历史失败") && tt.HasText("history boom") && tt.HasText("重试")
	})
	failing.Store(false)
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click history retry: %v", err)
	}
	waitTesterUntil(t, tt, "history retry loaded", func() bool {
		return !tt.HasText("加载历史失败") && tt.HasText("after retry")
	})
}

func newHistoryDialogStub(t *testing.T, meta *Meta) (*app, *ui.Tester, string, string) {
	t.Helper()
	hashA := strings.Repeat("a", 40)
	hashB := strings.Repeat("b", 40)
	raw := []Commit{
		{
			Hash: hashA, ShortHash: "aaaaaaa", Subject: "First change",
			AuthorName: "Ada", AuthorEmail: "ada@example.invalid",
			Body: "First body", Parents: []string{hashB},
		},
		{Hash: hashB, ShortHash: "bbbbbbb", Subject: "Second change", AuthorName: "Grace"},
	}
	rows, maxLanes := layoutGraph(raw)
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return *meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.hooks.verifyCommit = func(context.Context, *gitRunner, RepoInfo, string) error { return nil }
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(*meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history rows", func() bool { return tt.HasText("Second change") })
	return a, tt, hashA, hashB
}

func TestHistoryDialogTagSubmitAndValidation(t *testing.T) {
	meta := shellTestMeta()
	a, tt, _, hashB := newHistoryDialogStub(t, &meta)
	type tagCall struct{ opts TagOptions }
	calls := make(chan tagCall, 8)
	var fail atomic.Bool
	a.hooks.createTag = func(_ context.Context, _ *gitService, _ RepoInfo, o TagOptions) error {
		calls <- tagCall{o}
		if fail.Load() {
			return errors.New("tag boom")
		}
		return nil
	}
	openTag := func() {
		t.Helper()
		if err := tt.RightClick("Second change"); err != nil {
			t.Fatalf("right-click for tag: %v", err)
		}
		if err := tt.Click("为此提交创建标签…"); err != nil {
			t.Fatalf("tag menu: %v", err)
		}
		waitTesterUntil(t, tt, "tag dialog open", func() bool { return a.dialogs().tag.open.Peek() })
	}
	nextTagCall := func() TagOptions {
		t.Helper()
		var got TagOptions
		found := false
		waitTesterUntil(t, tt, "tag write hook", func() bool {
			select {
			case call := <-calls:
				got = call.opts
				found = true
				return true
			default:
				return false
			}
		})
		if !found {
			t.Fatal("tag write hook was not called")
		}
		return got
	}
	waitTagAddEnabled := func() {
		t.Helper()
		waitDialogUntil(t, tt, "tag add button enabled", func() bool {
			info, ok := tt.AccessByRole(ui.RoleButton, "添加标签")
			return ok && !info.Disabled
		})
	}

	// The name field owns the initial focus; typing goes into it rather than
	// the Cancel button. Annotated is the default, so an empty message is
	// rejected inline until the user explicitly chooses a lightweight tag.
	openTag()
	waitTesterUntil(t, tt, "tag name focus", func() bool { return tt.Focused("标签名称") })
	tt.Type("v1.0.0")
	if got := a.dialogs().tag.name.Peek(); got != "v1.0.0" {
		t.Fatalf("tag name after typing = %q", got)
	}
	tt.Frame()
	if !anyDisabledButton(tt, "添加标签") || !tt.HasText("附注标签需要填写信息") {
		t.Fatalf("annotated tag with empty message should disable Add with reason: %q", tt.Texts())
	}
	select {
	case call := <-calls:
		t.Fatalf("empty annotated tag wrote: %+v", call.opts)
	default:
	}
	a.dialogs().tag.lightweight.Set(true)
	tt.Frame()
	waitTagAddEnabled()
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "lightweight tag accepted", func() bool {
		return !a.dialogs().tag.open.Peek() && a.lastNotice.Peek() == "已创建标签 v1.0.0"
	})
	got := nextTagCall()
	if got.Name != "v1.0.0" || got.Target != hashB || !got.Lightweight || got.Message != "" {
		t.Fatalf("lightweight TagOptions = %+v", got)
	}

	// A message makes an annotated tag and is passed as-is.
	openTag()
	waitTesterUntil(t, tt, "tag name focus on reopen", func() bool { return tt.Focused("标签名称") })
	tt.Type("v1.1.0")
	a.dialogs().tag.advanced.Set(true)
	tt.Frame()
	a.dialogs().tag.message.Set("release notes")
	tt.Frame()
	waitTagAddEnabled()
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "annotated tag accepted", func() bool {
		return !a.dialogs().tag.open.Peek() && a.lastNotice.Peek() == "已创建标签 v1.1.0"
	})
	got = nextTagCall()
	if got.Name != "v1.1.0" || got.Target != hashB || got.Lightweight || got.Message != "release notes" {
		t.Fatalf("annotated TagOptions = %+v", got)
	}

	// Service failure keeps the input open and does not run the success
	// callback (fields stay, no success notice).
	openTag()
	waitTesterUntil(t, tt, "tag name focus with pending failure", func() bool { return tt.Focused("标签名称") })
	tt.Type("v1.2.0")
	a.dialogs().tag.advanced.Set(true)
	tt.Frame()
	a.dialogs().tag.message.Set("bad")
	tt.Frame()
	fail.Store(true)
	waitTagAddEnabled()
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "tag failure inline error", func() bool { return a.dialogs().tag.err.Peek() != "" })
	if a.lastNotice.Peek() != "已创建标签 v1.1.0" {
		t.Fatalf("failed tag wrote success notice %q", a.lastNotice.Peek())
	}
	if !a.dialogs().tag.open.Peek() || a.dialogs().tag.name.Peek() != "v1.2.0" {
		t.Fatalf("failed tag lost input: open=%v name=%q", a.dialogs().tag.open.Peek(), a.dialogs().tag.name.Peek())
	}
	got = nextTagCall()
	if got.Name != "v1.2.0" || got.Message != "bad" || got.Lightweight {
		t.Fatalf("failing TagOptions = %+v", got)
	}
}

func TestTagValidationUsesTagWording(t *testing.T) {
	meta := shellTestMeta()
	cases := []struct{ name, want string }{
		{"", "请输入标签名称"},
		{"-bad", "标签名称不能以 - 开头"},
		{"bad name", "标签名称包含无效字符"},
		{"bad..name", "标签名称包含无效字符"},
	}
	for _, tc := range cases {
		got := tagDialogNameError(tc.name, meta)
		if got != tc.want {
			t.Errorf("tagDialogNameError(%q) = %q, want %q", tc.name, got, tc.want)
		}
		if strings.Contains(got, "分支") {
			t.Errorf("tag validation mentions a branch: %q", got)
		}
	}
	if got := tagDialogNameError("v1", meta); !strings.Contains(got, "标签已存在") {
		t.Fatalf("existing tag error = %q", got)
	}
	if got := tagNameError("bad name"); strings.Contains(got, "分支") || !strings.Contains(got, "标签") {
		t.Fatalf("service tag wording = %q", got)
	}
}

func TestHistoryDialogResetSubmitSoftAndHard(t *testing.T) {
	meta := shellTestMeta()
	a, tt, hashA, hashB := newHistoryDialogStub(t, &meta)
	type resetCall struct{ rev, mode string }
	calls := make(chan resetCall, 8)
	var fail atomic.Bool
	a.hooks.resetCommit = func(_ context.Context, _ *gitService, _ RepoInfo, rev, mode string) error {
		calls <- resetCall{rev, mode}
		if fail.Load() {
			return errors.New("reset boom")
		}
		return nil
	}
	openReset := func(subject string) {
		t.Helper()
		if err := tt.RightClick(subject); err != nil {
			t.Fatalf("right-click for reset: %v", err)
		}
		if err := tt.Click("重置到该提交…"); err != nil {
			t.Fatalf("reset menu: %v", err)
		}
		waitTesterUntil(t, tt, "reset dialog open", func() bool { return a.dialogs().reset.open.Peek() })
	}
	nextResetCall := func() resetCall {
		t.Helper()
		var got resetCall
		waitTesterUntil(t, tt, "reset write hook", func() bool {
			select {
			case call := <-calls:
				got = call
				return true
			default:
				return false
			}
		})
		return got
	}

	// Soft reuses the default mode selection, submits exactly that mode and
	// closes the dialog on success.
	openReset("Second change")
	if got := a.dialogs().reset.mode.Peek(); got != "mixed" {
		t.Fatalf("reset default mode = %q", got)
	}
	if err := tt.Click("Soft"); err != nil {
		t.Fatalf("select Soft: %v", err)
	}
	if err := tt.Click("重置"); err != nil {
		t.Fatalf("submit Soft: %v", err)
	}
	waitTesterUntil(t, tt, "soft reset accepted", func() bool {
		return !a.dialogs().reset.open.Peek() && a.lastNotice.Peek() == "已重置到 "+shortHashLabel(hashB)
	})
	if got := nextResetCall(); got.rev != hashB || got.mode != "soft" {
		t.Fatalf("soft reset call = %+v", got)
	}

	// Hard is gated by the explicit acknowledgement; only then submits hard.
	openReset("Second change")
	if err := tt.Click("Hard"); err != nil {
		t.Fatalf("select Hard: %v", err)
	}
	waitTesterUntil(t, tt, "Hard reset disabled before ack", func() bool {
		info, ok := tt.AccessByRole(ui.RoleButton, "重置")
		return ok && info.Disabled
	})
	_ = tt.Click("重置")
	tt.Frame()
	select {
	case call := <-calls:
		t.Fatalf("Hard reset wrote before ack: %+v", call)
	default:
	}
	if err := tt.Click("我了解 Hard 会丢失未提交的更改"); err != nil {
		t.Fatalf("acknowledge Hard: %v", err)
	}
	waitTesterUntil(t, tt, "Hard reset enabled after ack", func() bool {
		info, ok := tt.AccessByRole(ui.RoleButton, "重置")
		return ok && !info.Disabled
	})
	if err := tt.Click("重置"); err != nil {
		t.Fatalf("submit Hard: %v", err)
	}
	waitTesterUntil(t, tt, "hard reset accepted", func() bool {
		return !a.dialogs().reset.open.Peek() && a.busyCount.Peek() == 0
	})
	if got := nextResetCall(); got.rev != hashB || got.mode != "hard" {
		t.Fatalf("hard reset call = %+v", got)
	}

	// A failing reset does not run the success path: the dialog closes, the
	// success notice is not replaced with a reset target, and no busy remains.
	fail.Store(true)
	openReset("First change")
	beforeNotice := a.lastNotice.Peek()
	if err := tt.Click("重置"); err != nil {
		t.Fatalf("submit failing reset: %v", err)
	}
	waitTesterUntil(t, tt, "reset failure error dialog", func() bool { return a.errorDialogOpen.Peek() })
	if got := nextResetCall(); got.rev != hashA || got.mode != "mixed" {
		t.Fatalf("failing reset call = %+v", got)
	}
	if a.dialogs().reset.open.Peek() {
		t.Fatal("failed reset left the confirmation dialog open")
	}
	if a.lastNotice.Peek() != beforeNotice || a.busyCount.Peek() != 0 {
		t.Fatalf("failed reset ran success path: notice %q -> %q busy=%d", beforeNotice, a.lastNotice.Peek(), a.busyCount.Peek())
	}
}

func TestHistoryMenuActionRechecksLatestState(t *testing.T) {
	meta := shellTestMeta()
	a, tt, _, hashB := newHistoryDialogStub(t, &meta)
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click before busy: %v", err)
	}
	if a.selectedCommit.Peek() != hashB {
		t.Fatalf("right-click selected %q", a.selectedCommit.Peek())
	}
	// The menu item was enabled when drawn; it must be re-read against the
	// current busy state when chosen, and do nothing.
	a.busyCount.Set(1)
	tt.Frame()
	if err := tt.Click("合并到当前分支…"); err != nil {
		t.Fatalf("choose stale merge item: %v", err)
	}
	if a.dialogs().merge.open.Peek() {
		t.Fatal("stale merge item opened a confirmation while busy")
	}
	if a.busyCount.Peek() != 1 {
		t.Fatal("stale merge item unexpectedly cleared busy")
	}
	if tt.HasText("合并到当前分支…") {
		t.Fatal("drawn merge menu stayed open after choosing a stale item")
	}
	a.busyCount.Set(0)
	tt.Frame()

	// A new menu after busy clears works normally again.
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click after busy: %v", err)
	}
	if err := tt.Click("合并到当前分支…"); err != nil {
		t.Fatalf("choose merge after busy: %v", err)
	}
	if !a.dialogs().merge.open.Peek() {
		t.Fatal("merge dialog did not open after busy cleared")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close merge dialog: %v", err)
	}

	// The same stale-menu guard applies when the meta snapshot gains an
	// in-progress operation after the menu was drawn.
	if err := tt.RightClick("Second change"); err != nil {
		t.Fatalf("right-click before Ops change: %v", err)
	}
	meta.Ops = OpsState{Merge: true}
	a.refreshRev.Set(a.refreshRev.Peek() + 1)
	waitTesterUntil(t, tt, "ops banner after meta refresh", func() bool {
		return tt.HasText("合并进行中")
	})
	if tt.HasText("合并到当前分支…") {
		// The drawn menu may still be up from before the refresh; choosing
		// it must re-check the new meta and do nothing.
		_ = tt.Click("合并到当前分支…")
		if a.dialogs().merge.open.Peek() {
			t.Fatal("stale merge item opened a confirmation after Ops started")
		}
	} else {
		if err := tt.RightClick("Second change"); err != nil {
			t.Fatalf("right-click after Ops change: %v", err)
		}
		if info, ok := tt.AccessByRole(ui.RoleMenuItem, "合并到当前分支…"); !ok || !info.Disabled {
			t.Fatalf("merge item should be disabled while an operation is in progress: ok=%v info=%+v", ok, info)
		}
		tt.Key(0, ui.KeyEscape)
	}

	// Also verify the pure table treats an in-progress operation as a write
	// blocker for a menu that was already open.
	opsMeta := Meta{Branch: BranchInfo{Name: "main", HasHead: true}, Ops: OpsState{Merge: true}}
	blocked := historyMenuItems(CommitRow{Commit: Commit{Hash: hashB}}, opsMeta, false)
	it, ok := findHistoryMenuItem(blocked, histMenuMerge)
	if !ok || !it.Disabled || it.Reason == "" {
		t.Fatalf("merge item with active operation = %+v ok=%v", it, ok)
	}
}

func TestHistoryRapidFiveSelectionShowsOnlyFinalDetail(t *testing.T) {
	meta := shellTestMeta()
	letters := []string{"a", "b", "c", "d", "e", "f"}
	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	hashes := make([]string, len(letters))
	files := make([]string, len(letters))
	raw := make([]Commit, len(letters))
	for i := range letters {
		hashes[i] = strings.Repeat(letters[i], 40)
		files[i] = hashes[i][:7] + ".txt"
		raw[i] = Commit{Hash: hashes[i], ShortHash: hashes[i][:7], Subject: "commit " + names[i]}
		if i+1 < len(hashes) {
			raw[i].Parents = []string{hashes[i+1]}
		}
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

	final := hashes[len(hashes)-1]
	var gate atomic.Bool
	release := make(chan struct{})
	started := make(chan string, 8)
	returned := make(chan string, 8)
	detailFor := func(c Commit) CommitDetail {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: c.Hash[:7] + ".txt"}}}
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		if gate.Load() && c.Hash != final {
			started <- c.Hash
			<-release
			returned <- c.Hash
		}
		return detailFor(c), nil
	}

	var diffMu sync.Mutex
	var diffReqs []DiffRequest
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		diffMu.Lock()
		diffReqs = append(diffReqs, req)
		diffMu.Unlock()
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "OLD " + req.Path, New: "NEW " + req.Path}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "initial commit detail loaded", func() bool { return tt.HasText(files[0]) })
	hasDiffFor := func(want string) bool {
		diffMu.Lock()
		defer diffMu.Unlock()
		for _, req := range diffReqs {
			if req.Hash == want && req.Path == want[:7]+".txt" {
				return true
			}
		}
		return false
	}
	waitTesterUntil(t, tt, "initial commit diff requested", func() bool { return hasDiffFor(hashes[0]) })

	// Make the remaining four in-flight loads return successfully only after
	// the final choice is on screen. They deliberately ignore ctx cancellation,
	// as a slow hook could finish after the selection has moved on.
	diffMu.Lock()
	diffReqs = nil
	diffMu.Unlock()
	gate.Store(true)
	for i := 1; i < len(hashes)-1; i++ {
		a.selectedCommit.Set(hashes[i])
		tt.Frame()
		select {
		case got := <-started:
			if got != hashes[i] {
				t.Fatalf("detail load started for %q, want %q", got, hashes[i])
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("detail load for switch %d did not start", i)
		}
	}
	a.selectedCommit.Set(final)
	tt.Frame()
	waitTesterUntil(t, tt, "final commit detail loaded", func() bool {
		return tt.HasText("提交： "+final+" ["+final[:7]+"]") && tt.HasText(files[len(files)-1])
	})

	close(release)
	for i := 1; i < len(hashes)-1; i++ {
		select {
		case <-returned:
		case <-time.After(2 * time.Second):
			t.Fatalf("old detail load %d did not return", i)
		}
	}
	for i := 0; i < 20; i++ {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("提交： "+final) || !tt.HasText(files[len(files)-1]) {
		t.Fatalf("late detail replaced the final selection: %q", tt.Texts())
	}
	for i := 0; i < len(hashes)-1; i++ {
		if tt.HasText(files[i]) || tt.HasText("提交： "+hashes[i]) {
			t.Fatalf("stale commit %d detail is shown after final selection: %q", i, tt.Texts())
		}
	}
	waitTesterUntil(t, tt, "final file diff requested", func() bool {
		return hasDiffFor(final)
	})
	diffMu.Lock()
	reqs := append([]DiffRequest(nil), diffReqs...)
	diffMu.Unlock()
	for _, req := range reqs {
		if req.Hash != final || req.Path != files[len(files)-1] {
			t.Fatalf("late diff request for an old selection: %+v", req)
		}
	}
	if a.selectedDetFile.Peek() != files[len(files)-1] {
		t.Fatalf("selected detail file = %q, want final %q", a.selectedDetFile.Peek(), files[len(files)-1])
	}
}

// The commit row's own menu must win over the selectable text inside it:
// right-clicking the subject has to open the History menu rather than the
// text's Copy / Select All menu.
func TestHistoryRightClickOnSubjectTextOpensRowMenu(t *testing.T) {
	meta := shellTestMeta()
	hashA := strings.Repeat("a", 40)
	hashB := strings.Repeat("b", 40)
	raw := []Commit{
		{
			Hash: hashA, ShortHash: "aaaaaaa", Subject: "First change",
			AuthorName: "Ada", AuthorEmail: "ada@example.invalid",
			Body: "First body", Parents: []string{hashB},
		},
		{Hash: hashB, ShortHash: "bbbbbbb", Subject: "Second change", AuthorName: "Grace"},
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
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history rows", func() bool { return tt.HasText("Second change") })

	rect, ok := tt.Find("Second change")
	if !ok {
		t.Fatal("subject text not found")
	}
	tt.RightClickAt(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
	if !tt.HasText("重置到该提交…") {
		t.Fatalf("right-click on commit subject opened no History menu; texts=%q", tt.Texts())
	}
	if tt.HasText("Select All") {
		t.Fatalf("right-click on commit subject opened the text menu: %q", tt.Texts())
	}
	if a.selectedCommit.Peek() != hashB {
		t.Fatalf("right-click on commit subject selected %q, want %q", a.selectedCommit.Peek(), hashB)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("重置到该提交…") {
		t.Fatal("Escape did not close the drawn History menu")
	}

	// Unselectable text must still let the row take clicks and the history
	// list take the arrow keys.
	point := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
	tt.ClickAt(point)
	tt.Frame()
	if a.selectedCommit.Peek() != hashB {
		t.Fatalf("left-click on commit subject selected %q, want %q", a.selectedCommit.Peek(), hashB)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.selectedCommit.Peek() != hashA {
		t.Fatalf("Up after clicking the subject selected %q, want %q", a.selectedCommit.Peek(), hashA)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.selectedCommit.Peek() != hashB {
		t.Fatalf("Down after Up selected %q, want %q", a.selectedCommit.Peek(), hashB)
	}
	tt.RightClickAt(point)
	if !tt.HasText("重置到该提交…") || tt.HasText("Select All") {
		t.Fatalf("after keyboard selection the subject right-click is not the row menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
}
