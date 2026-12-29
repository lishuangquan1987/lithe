package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSearchQueryAndSelectionDoNotRebuildAll keeps the loaded Search page
// virtualized: narrowing the query and changing the selected result may update
// rows/detail, but must not remount the whole 10k-row History/path view.
func TestSearchQueryAndSelectionDoNotRebuildAll(t *testing.T) {
	a, clock := newShellFixture(t, shellTestMeta())
	commits := benchCommits(10000)
	rows, maxLanes := layoutGraph(commits)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash}, nil
	}
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool {
		return tt.HasText("输入搜索内容开始查找") && tt.HasText("搜索全部历史")
	})
	a.search.text.Set("commit")
	waitTesterUntil(t, tt, "all hits", func() bool { return tt.HasText("命中 10000 条") })
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	initial := tt.Stats().Made
	if initial > 600 {
		t.Fatalf("10k Search result built %d nodes; list is not virtualized", initial)
	}

	a.search.text.Set("commit 9999")
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "commit" {
		t.Fatalf("executed before debounce: %q", got)
	}
	clock.Advance(searchDebounce)
	tt.Frame()
	waitTesterUntil(t, tt, "one hit", func() bool { return tt.HasText("命中 1 条") })
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	narrowDelta := tt.Stats().Made - initial
	t.Logf("10k search Made=%d, narrowing delta=%d", initial, narrowDelta)
	if narrowDelta > 100 {
		t.Fatalf("narrowing a loaded Search query rebuilt %d nodes", narrowDelta)
	}

	a.search.text.Set("commit")
	clock.Advance(searchDebounce)
	tt.Frame()
	waitTesterUntil(t, tt, "all hits again", func() bool { return tt.HasText("命中 10000 条") })
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	beforeSelection := tt.Stats().Made
	a.search.selected.Set(commits[1].Hash)
	tt.Frame()
	waitTesterUntil(t, tt, "selection detail", func() bool { return tt.HasText("提交： " + commits[1].Hash) })
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	selectionDelta := tt.Stats().Made - beforeSelection
	t.Logf("Search selection Made delta=%d", selectionDelta)
	if selectionDelta > 200 {
		t.Fatalf("changing Search selection rebuilt %d nodes", selectionDelta)
	}
}
