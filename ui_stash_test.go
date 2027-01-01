package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func stashRow(rows []sidebarRow) (sidebarRow, bool) {
	for _, row := range rows {
		if row.Kind == sideStash {
			return row, true
		}
	}
	return sidebarRow{}, false
}

func TestStashSelectionLoadsDetailAndDiff(t *testing.T) {
	meta := shellTestMeta()
	hash := strings.Repeat("d", 40)
	meta.Stashes = []Stash{{
		Index: 0, Selector: "stash@{0}", Hash: hash, Message: "work in progress",
		Time: time.Date(2026, 12, 28, 10, 30, 0, 0, time.Local),
	}}
	base := strings.Repeat("f", 40)
	row, ok := stashRow(buildSidebarRows(meta))
	if !ok {
		t.Fatal("test meta has no stash row")
	}
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	gotStash := make(chan Stash, 4)
	requests := make(chan DiffRequest, 8)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		rows, maxLanes := layoutGraph([]Commit{{Hash: strings.Repeat("c", 40), ShortHash: "ccccccc", Subject: "history-only subject"}})
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.hooks.loadStashDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, st Stash) (StashDetail, error) {
		gotStash <- st
		return StashDetail{Stash: st, Base: base, Files: []FileChange{
			{Status: 'M', Path: "main.go"},
			{Status: 'A', Path: "new.go"},
		}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		requests <- req
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText,
			Old: "old side " + req.Path + "\n", New: "new side " + req.Path + "\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	beforeRefresh := a.refreshRev.Peek()
	a.setSidebarPick(meta, row)
	waitTesterUntil(t, tt, "stash detail loaded", func() bool {
		return tt.HasText("work in progress") && tt.HasText("main.go") && tt.HasText("(2 文件)")
	})
	var st Stash
	select {
	case st = <-gotStash:
	default:
		t.Fatal("loadStashDetail was not called")
	}
	if st.Selector != "stash@{0}" || st.Hash != hash {
		t.Fatalf("loadStashDetail stash = %+v", st)
	}
	if !tt.HasText("只读差异：贮藏基线 → 贮藏提交") || !tt.HasText(hash) {
		t.Fatalf("stash header missing readonly/hash text: %q", tt.Texts())
	}
	if tt.HasText("history-only subject") {
		t.Fatal("stash view leaked History rows")
	}
	if a.refreshRev.Peek() != beforeRefresh || a.busyCount.Peek() != 0 || a.activeWrite {
		t.Fatalf("selecting a stash started a write: refresh %d->%d busy=%d active=%v",
			beforeRefresh, a.refreshRev.Peek(), a.busyCount.Peek(), a.activeWrite)
	}

	if err := tt.Click("new.go"); err != nil {
		t.Fatalf("select stash file: %v", err)
	}
	var req DiffRequest
	requested := false
	waitTesterUntil(t, tt, "stash file diff", func() bool {
		for {
			select {
			case r := <-requests:
				if r.Path == "new.go" {
					req, requested = r, true
				}
			default:
				old, ok := tt.AccessByRole(ui.RoleTextField, "Old text")
				return a.selectedDetFile.Peek() == "new.go" && requested && ok &&
					strings.Contains(old.Value, "old side new.go")
			}
		}
	})
	if req.Source != DiffCommit || req.Hash != hash || req.ParentHash != base || req.Path != "new.go" {
		t.Fatalf("stash diff request = %#v", req)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestStashDetailEmptyLoadingAndErrorStates(t *testing.T) {
	meta := shellTestMeta()
	hash := strings.Repeat("e", 40)
	meta.Stashes = []Stash{{Index: 0, Selector: "stash@{0}", Hash: hash, Message: "empty work"}}
	row, ok := stashRow(buildSidebarRows(meta))
	if !ok {
		t.Fatal("test meta has no stash row")
	}

	t.Run("loading then empty files", func(t *testing.T) {
		a, _ := newViewTestApp(appTestConfig())
		a.repoInfo.Set(meta.Repo)
		a.repoPath.Set(meta.Repo.Root)
		a.repoGen.Set(1)
		release := make(chan struct{})
		started := make(chan struct{})
		a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
		a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
			return LogModel{RepoGen: gen, Query: q, Limit: limit}, nil
		}
		a.hooks.loadStashDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, st Stash) (StashDetail, error) {
			close(started)
			<-release
			return StashDetail{Stash: st, Base: strings.Repeat("f", 40)}, nil
		}
		a.scheduler.Switch(1)
		a.scheduler.Complete(1)
		tt := ui.NewTester(a.view, 1280, 760)
		t.Cleanup(tt.Close)
		waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
		a.setSidebarPick(meta, row)
		waitTesterUntil(t, tt, "stash loading state", func() bool {
			return tt.HasText("正在加载贮藏详情…")
		})
		<-started
		close(release)
		waitTesterUntil(t, tt, "stash empty files", func() bool {
			return tt.HasText("该贮藏没有文件变更") && tt.HasText("(0 文件)")
		})
	})

	t.Run("error then retry", func(t *testing.T) {
		a, _ := newViewTestApp(appTestConfig())
		a.repoInfo.Set(meta.Repo)
		a.repoPath.Set(meta.Repo.Root)
		a.repoGen.Set(1)
		var calls int
		a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
		a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
			return LogModel{RepoGen: gen, Query: q, Limit: limit}, nil
		}
		a.hooks.loadStashDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, st Stash) (StashDetail, error) {
			calls++
			if calls == 1 {
				return StashDetail{}, errors.New("boom")
			}
			return StashDetail{Stash: st, Base: strings.Repeat("f", 40), Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
		}
		a.scheduler.Switch(1)
		a.scheduler.Complete(1)
		tt := ui.NewTester(a.view, 1280, 760)
		t.Cleanup(tt.Close)
		waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
		a.setSidebarPick(meta, row)
		waitTesterUntil(t, tt, "stash detail error", func() bool {
			return tt.HasText("加载贮藏详情失败") && tt.HasText("boom") && tt.HasText("重试")
		})
		if err := tt.Click("重试"); err != nil {
			t.Fatalf("click stash retry: %v", err)
		}
		waitTesterUntil(t, tt, "stash detail after retry", func() bool {
			return !tt.HasText("加载贮藏详情失败") && tt.HasText("main.go")
		})
	})
}

func TestStashSplitIsIndependentOfHistorySplit(t *testing.T) {
	meta := shellTestMeta()
	hash := strings.Repeat("d", 40)
	meta.Stashes = []Stash{{Index: 0, Selector: "stash@{0}", Hash: hash, Message: "work in progress"}}
	row, ok := stashRow(buildSidebarRows(meta))
	if !ok {
		t.Fatal("test meta has no stash row")
	}
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit}, nil
	}
	a.hooks.loadStashDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, st Stash) (StashDetail, error) {
		return StashDetail{Stash: st, Base: strings.Repeat("f", 40),
			Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, row)
	waitTesterUntil(t, tt, "stash file pane", func() bool { return tt.HasText("main.go") })

	mainSplit := func() (now float64, center ui.Point, ok bool) {
		for _, n := range tt.AccessAll() {
			if n.Role == ui.RoleSplitter && n.Name == "Divider" && n.Bounds.X > 300 {
				_, err := fmt.Sscan(n.Value, &now)
				return now, n.Bounds.Center(), err == nil
			}
		}
		return 0, ui.Point{}, false
	}
	baseline, center, ok := mainSplit()
	if !ok || baseline <= 0 {
		t.Fatalf("no stash divider found in accessibility tree: ok=%v now=%v", ok, baseline)
	}
	if a.historySplit.Peek() != 45 {
		t.Fatalf("default history split = %v, want 45", a.historySplit.Peek())
	}

	// Changing the History vertical proportion must not resize the stash's
	// horizontal file/diff split.
	a.historySplit.Set(80)
	tt.Frame()
	tt.Frame()
	got80, _, _ := mainSplit()
	if math.Abs(got80-baseline) > 0.5 {
		t.Fatalf("stash split followed historySplit: baseline=%v after historySplit=80: %v", baseline, got80)
	}
	a.historySplit.Set(45)
	tt.Frame()
	tt.Frame()

	// Conversely, dragging the stash divider changes only its local percent.
	tt.Drag(center, ui.Point{X: center.X + 80, Y: center.Y})
	tt.Frame()
	tt.Frame()
	afterDrag, _, _ := mainSplit()
	if math.Abs(afterDrag-baseline) < 0.5 {
		t.Fatalf("dragging the stash divider did not move it: baseline=%v after=%v", baseline, afterDrag)
	}
	if a.historySplit.Peek() != 45 {
		t.Fatalf("dragging the stash divider wrote historySplit = %v", a.historySplit.Peek())
	}
}

func TestStashDetailDoesNotShowStaleRepoResult(t *testing.T) {
	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	meta1 := shellTestMeta()
	meta1.Stashes = []Stash{{Index: 0, Selector: "stash@{0}", Hash: h1, Message: "repo one"}}
	meta2 := shellTestMeta()
	meta2.Repo = fakeRepo("/repo/other")
	meta2.Stashes = []Stash{{Index: 0, Selector: "stash@{0}", Hash: h2, Message: "repo two"}}
	row1, ok := stashRow(buildSidebarRows(meta1))
	if !ok {
		t.Fatal("meta1 has no stash row")
	}

	a, _ := newViewTestApp(appTestConfig())
	repo := meta1
	a.repoInfo.Set(repo.Repo)
	a.repoPath.Set(repo.Repo.Root)
	a.repoGen.Set(1)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return repo, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit}, nil
	}
	a.hooks.loadStashDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, st Stash) (StashDetail, error) {
		if st.Hash == h1 {
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			return StashDetail{Stash: st, Base: strings.Repeat("3", 40),
				Files: []FileChange{{Status: 'A', Path: "repo1.txt"}}}, nil
		}
		return StashDetail{Stash: st, Base: strings.Repeat("4", 40),
			Files: []FileChange{{Status: 'A', Path: "repo2.txt"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta1, row1)
	waitTesterUntil(t, tt, "old stash detail request started", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})

	// Switch repository generation before the old detail lands.
	repo = meta2
	a.repoInfo.Set(repo.Repo)
	a.repoPath.Set(repo.Repo.Root)
	a.repoGen.Set(2)
	a.scheduler.Switch(2)
	waitTesterUntil(t, tt, "new repo stash detail", func() bool {
		return tt.HasText("repo two") && tt.HasText("repo2.txt")
	})
	close(release)
	for i := 0; i < 30; i++ {
		tt.Frame()
	}
	if tt.HasText("repo1.txt") || tt.HasText("repo one") {
		t.Fatalf("stale repo stash result shown: %q", tt.Texts())
	}
	if !tt.HasText("repo2.txt") {
		t.Fatalf("current repo stash detail lost: %q", tt.Texts())
	}
}

func r74StashQueryMeta() Meta {
	m := shellTestMeta()
	m.Changes = nil
	m.Stashes = []Stash{{Index: 0, Selector: "stash@{0}", Hash: strings.Repeat("a", 40), Message: "筛选"}}
	return m
}

func TestStashFilePaneShowsMatchingCountAndClearQuery(t *testing.T) {
	meta := r74StashQueryMeta()
	row, _ := stashRow(buildSidebarRows(meta))
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	before := a.repoInfo.Peek()
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit}, nil
	}
	a.hooks.loadStashDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, st Stash) (StashDetail, error) {
		return StashDetail{Stash: st, Base: strings.Repeat("b", 40), Files: []FileChange{
			{Status: 'M', Path: "README.md"}, {Status: 'M', Path: "internal/README.txt"}, {Status: 'A', Path: "go.txt"},
		}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "stash file pane fixture loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, row)
	waitTesterUntil(t, tt, "stash file pane loaded", func() bool { return tt.HasText("(3 文件)") && !tt.HasText("没有匹配的文件") })
	refreshBefore := a.refreshRev.Peek()
	if err := tt.Focus("搜索文件"); err != nil {
		t.Fatal(err)
	}
	tt.Type("go")
	waitTesterUntil(t, tt, "stash file query", func() bool {
		all := strings.Join(tt.Texts(), " | ")
		return strings.Contains(all, "go.txt") && strings.Contains(all, "README.md") && !tt.HasText("internal") && !tt.HasText("README.txt")
	})
	if !tt.HasText("(1 文件)") {
		t.Fatalf("partial filter should show only the matching count: %q", tt.Texts())
	}
	tt.Type(" missing")
	waitTesterUntil(t, tt, "stash file empty result", func() bool { return tt.HasText("没有匹配的文件") })
	if !tt.HasText("(0 文件)") {
		t.Fatalf("empty stash result should display zero matching files: %q", tt.Texts())
	}
	foundClear := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "清除筛选" {
			foundClear = true
			break
		}
	}
	if !foundClear {
		t.Fatal("clear control not present for an empty query result")
	}
	tt.Focus("搜索文件")
	tt.Type("xyz-no-such-file")
	waitTesterUntil(t, tt, "empty result for nonempty query", func() bool { return tt.HasText("(0 文件)") })
	if err := tt.Click("清除筛选"); err != nil {
		t.Fatalf("clear nonempty filtered stash: %v", err)
	}
	waitTesterUntil(t, tt, "cleared stash query", func() bool {
		return tt.HasText("(3 文件)") && tt.HasText("go.txt") && !tt.HasText("没有匹配的文件")
	})
	for i := 0; i < len("go missing xyz-no-such-file"); i++ {
		tt.Key(0, ui.KeyBackspace)
	}
	waitTesterUntil(t, tt, "stash file query cleared", func() bool {
		all := strings.Join(tt.Texts(), " | ")
		return strings.Contains(all, "README.md") && strings.Contains(all, "go.txt") && strings.Contains(all, "internal") && !tt.HasText("没有匹配的文件")
	})
	if !tt.HasText("(3 文件)") {
		t.Fatalf("cleared stash search did not restore the file count: %q", tt.Texts())
	}
	if a.selectedDetFile.Peek() != "README.md" || a.repoInfo.Peek() != before || a.refreshRev.Peek() != refreshBefore || a.busyCount.Peek() != 0 {
		t.Fatalf("filtering changed selection or repository work: selected=%q repo=%v refresh=%d busy=%d", a.selectedDetFile.Peek(), a.repoInfo.Peek(), a.refreshRev.Peek(), a.busyCount.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads while filtering stash files: %v", u)
	}
	if effects := tt.StaticEffects(); len(effects) > 0 {
		t.Fatalf("static effects while filtering stash files: %v", effects)
	}
}
