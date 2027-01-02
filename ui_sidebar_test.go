package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func sidebarTestMeta() Meta {
	rr := RepoInfo{Root: "repo", GitDir: "repo/.git", CommonDir: "repo/.git", Name: "repo"}
	return Meta{
		Repo: rr,
		Branch: BranchInfo{
			Name: "main", ShortOID: "abc1234", OID: "abc1234", HasHead: true,
			Upstream: "origin/main",
		},
		Refs: []Ref{
			{Kind: RefRemoteBranch, Name: "origin/zeta", FullName: "refs/remotes/origin/zeta"},
			{Kind: RefTag, Name: "v1", FullName: "refs/tags/v1"},
			{Kind: RefLocalBranch, Name: "zeta", FullName: "refs/heads/zeta"},
			{Kind: RefLocalBranch, Name: "feature/x", FullName: "refs/heads/feature/x"},
			{Kind: RefLocalBranch, Name: "main", FullName: "refs/heads/main", Current: true},
			{Kind: RefTag, Name: "v0.9", FullName: "refs/tags/v0.9"},
		},
		Changes: []Change{
			{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"},
			{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"},
		},
		Stashes: []Stash{{Index: 0, Selector: "stash@{0}", Hash: "deadbeef", Message: "work"}},
	}
}

func TestBuildSidebarRows(t *testing.T) {
	m := sidebarTestMeta()
	rows := buildSidebarRows(m)
	if len(rows) != 12 {
		t.Fatalf("row count = %d: %+v", len(rows), rows)
	}
	wantKeys := []string{
		"working", "history", "search",
		"gb:feature", "b:refs/heads/feature/x", "b:refs/heads/main", "b:refs/heads/zeta",
		"t:refs/tags/v0.9", "t:refs/tags/v1",
		"gr:origin", "r:refs/remotes/origin/zeta",
		"st:stash@{0}",
	}
	for i, want := range wantKeys {
		if rows[i].Key != want {
			t.Fatalf("row %d key = %q, want %q; rows=%+v", i, rows[i].Key, want, rows)
		}
	}
	if rows[0].Label != "文件状态" || rows[0].Badge != len(m.Changes) ||
		rows[1].Label != "History" || rows[2].Label != "Search" {
		t.Fatalf("workspace rows = %+v %+v %+v", rows[0], rows[1], rows[2])
	}
	// Local branches are sorted by name and grouped by their first path segment.
	if rows[3].Kind != sideGroup || rows[3].Label != "feature" || rows[3].Section != "branch" {
		t.Fatalf("branch group row = %+v", rows[3])
	}
	if rows[4].Kind != sideLocalBranch || rows[4].Ref != "feature/x" || rows[4].Label != "x" ||
		rows[4].Parent != "gb:feature" || rows[4].Level != 1 {
		t.Fatalf("branch child row = %+v", rows[4])
	}
	if rows[5].Label != "main" || !rows[5].Current || rows[6].Label != "zeta" {
		t.Fatalf("local leaves = %+v %+v", rows[5], rows[6])
	}
	if rows[7].Label != "v0.9" || rows[8].Label != "v1" || rows[7].Kind != sideTag || rows[8].Kind != sideTag {
		t.Fatalf("tag order = %+v %+v", rows[7], rows[8])
	}
	if rows[9].Kind != sideGroup || rows[9].Section != "remote" || rows[9].Label != "origin" {
		t.Fatalf("remote group = %+v", rows[9])
	}
	if rows[10].Kind != sideRemoteBranch || rows[10].Label != "zeta" ||
		rows[10].Ref != "origin/zeta" || rows[10].Parent != "gr:origin" {
		t.Fatalf("remote leaf = %+v", rows[10])
	}
	if rows[11].Kind != sideStash || rows[11].Ref != "stash@{0}" ||
		rows[11].Stash.Selector != "stash@{0}" {
		t.Fatalf("stash leaf = %+v", rows[11])
	}
	for _, row := range rows {
		if row.Key == "" {
			t.Fatalf("row without key: %+v", row)
		}
		if row.Kind != sideWorkspace && row.Kind != sideGroup && row.Ref == "" {
			t.Fatalf("row without key/ref: %+v", row)
		}
	}
	if rows[11].Badge != 0 || rows[10].Badge != 0 || rows[5].Badge != 0 {
		t.Fatal("branch rows should not carry a badge")
	}

	// A snapshot without refs or stashes has only the three workspace rows.
	bare := buildSidebarRows(Meta{Repo: m.Repo, Branch: m.Branch})
	if len(bare) != 3 {
		t.Fatalf("bare rows = %+v", bare)
	}
	// An empty working copy has no badge.
	clean := buildSidebarRows(Meta{Repo: m.Repo, Branch: m.Branch})
	if clean[0].Badge != 0 {
		t.Fatal("clean working copy has a badge")
	}
	// Empty local/remote/tag/stash groups contribute no rows at all.
	for _, kind := range []sidebarKind{sideLocalBranch, sideRemoteBranch, sideTag, sideStash, sideGroup} {
		for _, row := range bare {
			if row.Kind == kind {
				t.Fatalf("empty %v group has a row %+v", kind, row)
			}
		}
	}
}

func TestSidebarRowsForPick(t *testing.T) {
	rows := buildSidebarRows(sidebarTestMeta())
	if got := sidebarRowsForPick(rows, "b:refs/heads/main"); got != 5 {
		t.Fatalf("index = %d, want 5", got)
	}
	if got := sidebarRowsForPick(rows, "b:refs/heads/gone"); got != -1 {
		t.Fatalf("missing pick index = %d, want -1", got)
	}
	if got := sidebarRowsForPick(rows, "history"); got != 1 {
		t.Fatalf("history index = %d", got)
	}
}

func TestSidebarSelectionFallsBack(t *testing.T) {
	a, _, _ := newAppTestEnv(t, appTestConfig())
	m := sidebarTestMeta()

	a.sidebarPick.Set("b:refs/heads/gone")
	a.historyRef.Set("gone")
	a.applyMetaDefaults(m)
	if a.sidebarPick.Peek() != "history" || a.historyRef.Peek() != "" {
		t.Fatalf("deleted branch did not fall back: %q %q", a.sidebarPick.Peek(), a.historyRef.Peek())
	}

	a.sidebarPick.Set("")
	a.historyRef.Set("")
	a.applyMetaDefaults(m)
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("with changes default = %q, want working", a.sidebarPick.Peek())
	}

	clean := m
	clean.Changes = nil
	a.sidebarPick.Set("")
	a.applyMetaDefaults(clean)
	if a.sidebarPick.Peek() != "history" {
		t.Fatalf("without changes default = %q, want history", a.sidebarPick.Peek())
	}

	// A branch pick records the ref it shows when none was set yet, and the
	// plain history pick always goes back to the current branch/HEAD.
	a.sidebarPick.Set("b:refs/heads/main")
	a.historyRef.Set("")
	a.applyMetaDefaults(m)
	if a.historyRef.Peek() != "main" {
		t.Fatalf("historyRef = %q, want main", a.historyRef.Peek())
	}
	a.sidebarPick.Set("history")
	a.applyMetaDefaults(m)
	if a.historyRef.Peek() != "" || a.sidebarPick.Peek() != "history" {
		t.Fatalf("history pick kept ref %q", a.historyRef.Peek())
	}
}

func TestSidebarMenuItems(t *testing.T) {
	rows := buildSidebarRows(sidebarTestMeta())
	var mainRow, featureRow, remoteRow, tagRow, stashRow sidebarRow
	for _, row := range rows {
		switch row.Key {
		case "b:refs/heads/main":
			mainRow = row
		case "b:refs/heads/feature/x":
			featureRow = row
		case "r:refs/remotes/origin/zeta":
			remoteRow = row
		case "t:refs/tags/v1":
			tagRow = row
		case "st:stash@{0}":
			stashRow = row
		}
	}
	if len(sidebarMenuItems(mainRow, false)) != 4 {
		t.Fatal("local branch menu should have four items")
	}
	items := sidebarMenuItems(mainRow, false)
	byID := map[string]sidebarMenuItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	if !byID[menuCheckout].Disabled || byID[menuCheckout].Reason == "" {
		t.Fatalf("checkout current branch should be disabled: %+v", byID[menuCheckout])
	}
	if !byID[menuDeleteBranch].Disabled || byID[menuDeleteBranch].Reason != "当前分支不能删除" {
		t.Fatalf("delete current branch should be disabled: %+v", byID[menuDeleteBranch])
	}
	if byID[menuCopyName].Disabled || byID[menuCreateBranch].Disabled {
		t.Fatalf("copy/create should be enabled: %+v %+v", byID[menuCopyName], byID[menuCreateBranch])
	}

	// A write in progress disables every write item, never the copy item.
	for _, row := range []sidebarRow{mainRow, featureRow, remoteRow} {
		for _, it := range sidebarMenuItems(row, true) {
			if it.ID == menuCopyName {
				if it.Disabled {
					t.Fatalf("copy disabled while busy: %+v", it)
				}
				continue
			}
			if !it.Disabled {
				t.Fatalf("write item %q enabled while busy: %+v", it.ID, it)
			}
		}
	}
	// The tag menu only has copy, and it always stays usable.
	tagItems := sidebarMenuItems(tagRow, true)
	if len(tagItems) != 1 || tagItems[0].ID != menuCopyName || tagItems[0].Disabled {
		t.Fatalf("tag menu = %+v", tagItems)
	}
	if got := sidebarMenuItems(rows[0], false); len(got) != 0 {
		t.Fatalf("workspace row has a context menu: %+v", got)
	}
	stashItems := sidebarMenuItems(stashRow, false)
	if len(stashItems) != 4 {
		t.Fatalf("stash menu = %+v", stashItems)
	}
	byID = map[string]sidebarMenuItem{}
	for _, it := range stashItems {
		byID[it.ID] = it
	}
	for _, id := range []string{menuStashApply, menuStashPop, menuStashDrop} {
		if it, ok := byID[id]; !ok || it.Disabled {
			t.Fatalf("stash write action %q = %+v", id, it)
		}
	}
	if !byID[menuStashDrop].Danger {
		t.Fatal("stash delete is not marked dangerous")
	}
	if it := byID[menuCopyHash]; it.Disabled || it.Label != "复制哈希" {
		t.Fatalf("stash copy hash = %+v", it)
	}
	for _, it := range sidebarMenuItems(stashRow, true) {
		if it.ID == menuCopyHash {
			if it.Disabled {
				t.Fatalf("copy hash disabled while busy: %+v", it)
			}
			continue
		}
		if !it.Disabled || it.Reason == "" {
			t.Fatalf("stash write item %q enabled or has no reason while busy: %+v", it.ID, it)
		}
	}
}

func TestSidebarBusyDoubleClickShowsReason(t *testing.T) {
	a, _, _ := newAppTestEnv(t, appTestConfig())
	m := sidebarTestMeta()
	a.busyCount.Set(1)
	a.sidebarDoubleClick(m, sidebarRow{Key: "b:refs/heads/zeta", Kind: sideLocalBranch, Ref: "zeta"})
	if got := a.lastNotice.Peek(); got != "正在执行其他写操作" {
		t.Fatalf("busy branch double-click notice = %q", got)
	}
	if a.busyCount.Peek() != 1 || a.activeWrite {
		t.Fatalf("busy double-click started a write or cleared busy: count=%d active=%v",
			a.busyCount.Peek(), a.activeWrite)
	}
	a.sidebarDoubleClick(m, sidebarRow{Key: "r:refs/remotes/origin/zeta", Kind: sideRemoteBranch, Ref: "origin/zeta"})
	if got := a.lastNotice.Peek(); got != "正在执行其他写操作" {
		t.Fatalf("busy remote double-click notice = %q", got)
	}
}

func TestStashSidebarApplyConflictKeepsStashAndDropWorks(t *testing.T) {
	t.Run("pop conflict keeps stash and reports conflict", func(t *testing.T) {
		root := opsInitEmptyRepo(t)
		writeTestFile(t, root, "a.txt", "base\n")
		opsCommitAll(t, root, "base")
		rr := opsRepoAt(t, root)
		ctx := context.Background()
		svc := newGitService(newGitRunner())
		writeTestFile(t, root, "a.txt", "stashed\n")
		if err := svc.StashPush(ctx, rr, StashOptions{Message: "conflict"}); err != nil {
			t.Fatalf("create stash: %v", err)
		}
		writeTestFile(t, root, "a.txt", "current\n")
		opsCommitAll(t, root, "current")
		meta, err := loadMeta(ctx, newGitRunner(), rr)
		if err != nil || len(meta.Stashes) != 1 {
			t.Fatalf("meta stashes = %+v err=%v", meta.Stashes, err)
		}
		a, _, q := newAppTestEnv(t, appTestConfig())
		a.repoInfo.Set(rr)
		a.repoPath.Set(rr.Root)
		a.doStashApply(meta.Stashes[0], true)
		q.waitFor(t, "conflicting pop finished", func() bool { return a.busyCount.Peek() == 0 })
		if got := a.lastNotice.Peek(); got != "已产生冲突，请解决后提交或中止" {
			t.Fatalf("pop conflict notice = %q dialog=%v spec=%+v", got, a.errorDialogOpen.Peek(), a.errorDialog.Peek())
		}
		if a.errorDialogOpen.Peek() {
			t.Fatal("pop conflict opened a fatal error dialog")
		}
		if got := testGit(t, root, "stash", "list"); got == "" {
			t.Fatal("conflicting pop dropped the stash")
		}
	})
	t.Run("drop removes stash", func(t *testing.T) {
		root := opsInitEmptyRepo(t)
		writeTestFile(t, root, "a.txt", "base\n")
		opsCommitAll(t, root, "base")
		rr := opsRepoAt(t, root)
		ctx := context.Background()
		svc := newGitService(newGitRunner())
		writeTestFile(t, root, "a.txt", "change\n")
		if err := svc.StashPush(ctx, rr, StashOptions{Message: "drop me"}); err != nil {
			t.Fatalf("create stash: %v", err)
		}
		meta, err := loadMeta(ctx, newGitRunner(), rr)
		if err != nil || len(meta.Stashes) != 1 {
			t.Fatalf("meta stashes = %+v err=%v", meta.Stashes, err)
		}
		a, _, q := newAppTestEnv(t, appTestConfig())
		a.repoInfo.Set(rr)
		a.repoPath.Set(rr.Root)
		a.doStashDrop(meta.Stashes[0])
		q.waitFor(t, "stash drop finished", func() bool { return a.busyCount.Peek() == 0 })
		if got := testGit(t, root, "stash", "list"); got != "" {
			t.Fatalf("stash list after drop = %q", got)
		}
		if got := a.lastNotice.Peek(); got != "已删除贮藏 stash@{0}" {
			t.Fatalf("drop notice = %q", got)
		}
	})
}

func TestStashSummaryTracksNewMetadataAndFallsBackOnDrop(t *testing.T) {
	metaWithStash := func(message, hash string, present bool) Meta {
		m := sidebarTestMeta()
		m.Repo = fakeRepo("/repo/lithe")
		if present {
			m.Stashes = []Stash{{Index: 0, Selector: "stash@{0}", Hash: hash, Message: message}}
		} else {
			m.Stashes = nil
		}
		return m
	}
	current := metaWithStash("first message", "hash-one", true)
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(current.Repo)
	a.repoPath.Set(current.Repo.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return current, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	var stashRow sidebarRow
	for _, row := range buildSidebarRows(current) {
		if row.Kind == sideStash {
			stashRow = row
			break
		}
	}
	if stashRow.Key == "" {
		t.Fatal("test meta has no stash row")
	}
	a.setSidebarPick(current, stashRow)
	waitTesterUntil(t, tt, "stash summary first", func() bool {
		return tt.HasText("first message") && tt.HasText("hash-one")
	})
	// Same selector now names a different stash: the summary must follow.
	current = metaWithStash("second message", "hash-two", true)
	a.refreshRev.Set(a.refreshRev.Peek() + 1)
	waitTesterUntil(t, tt, "stash summary updated", func() bool {
		return tt.HasText("second message") && tt.HasText("hash-two") && !tt.HasText("first message")
	})
	if a.sidebarPick.Peek() != stashRow.Key {
		t.Fatalf("same-selector stash pick changed: %q", a.sidebarPick.Peek())
	}
	// Dropping the selected stash falls back to History on the real snapshot.
	current = metaWithStash("", "", false)
	a.refreshRev.Set(a.refreshRev.Peek() + 1)
	waitTesterUntil(t, tt, "dropped stash falls back to history", func() bool {
		return a.sidebarPick.Peek() == "history"
	})
	if tt.HasText("hash-two") || tt.HasText("second message") {
		t.Fatalf("stale stash summary remains after drop: %q", tt.Texts())
	}
}

func TestSidebarView(t *testing.T) {
	meta := sidebarTestMeta()
	meta.Submodules = []Submodule{{Path: "vendor/lib", Commit: strings.Repeat("a", 40), State: SubmoduleClean}}
	meta.Repo = fakeRepo("/repo/lithe")
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}

	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("default sidebar pick = %q, want working", a.sidebarPick.Peek())
	}
	for _, want := range []string{"WORKSPACE", "文件状态", "History", "Search", "main", "feature", "x", "zeta", "origin", "v0.9", "v1", "stash@{0}", "子模块", "vendor/lib · 已同步"} {
		if !tt.HasText(want) {
			t.Errorf("sidebar does not show %q; texts=%q", want, tt.Texts())
		}
	}
	if !tt.HasText("2") {
		t.Errorf("working badge 2 not shown: %q", tt.Texts())
	}

	// The submodule row is read-only information and never changes the pick.
	beforePick := a.sidebarPick.Peek()
	beforeHistory := a.historyRef.Peek()
	if err := tt.Click("vendor/lib · 已同步"); err != nil {
		t.Fatalf("click submodule row: %v", err)
	}
	if a.sidebarPick.Peek() != beforePick {
		t.Fatalf("clicking a submodule row changed pick from %q to %q", beforePick, a.sidebarPick.Peek())
	}
	subRow := buildSidebarRows(meta)[sidebarRowsForPick(buildSidebarRows(meta), "sm:vendor/lib")]
	switch err := tt.RightClick("vendor/lib · 已同步"); {
	case err == nil:
		menu := tt.Menu()
		if len(menu) == 0 {
			t.Fatalf("RightClick reported a menu but tt.Menu is empty")
		}
		for _, item := range menu {
			switch item {
			case "Copy", "-", "Select All":
			default:
				t.Fatalf("submodule row opened a custom context menu item %q: %q", item, menu)
			}
		}
		tt.CloseMenu()
	case !strings.Contains(err.Error(), "opens its own menu"):
		t.Fatalf("right-click submodule row: %v", err)
	}
	if a.sidebarPick.Peek() != beforePick || a.historyRef.Peek() != beforeHistory {
		t.Fatalf("submodule right click changed pick/history: pick=%q ref=%q", a.sidebarPick.Peek(), a.historyRef.Peek())
	}
	a.sidebarDoubleClick(meta, subRow)
	if a.sidebarPick.Peek() != beforePick || a.historyRef.Peek() != beforeHistory {
		t.Fatalf("submodule double click changed pick/history: pick=%q ref=%q", a.sidebarPick.Peek(), a.historyRef.Peek())
	}
	a.sidebarFilter.Set("uninitialized")
	tt.Frame()
	if tt.HasText("vendor/lib · 已同步") || !tt.HasText("没有子模块") {
		t.Fatalf("submodule filter did not reach the empty state: %q", tt.Texts())
	}
	a.sidebarFilter.Set("")
	tt.Frame()
	if !tt.HasText("vendor/lib · 已同步") {
		t.Fatalf("clearing the filter did not restore the submodule row: %q", tt.Texts())
	}
	// Clicking a branch row selects it and makes it the history source.
	if err := tt.Click("x"); err != nil {
		t.Fatalf("click branch: %v", err)
	}
	if a.sidebarPick.Peek() != "b:refs/heads/feature/x" || a.historyRef.Peek() != "feature/x" {
		t.Fatalf("branch click pick=%q ref=%q", a.sidebarPick.Peek(), a.historyRef.Peek())
	}
	// Back to the working copy.
	if err := tt.Click("文件状态"); err != nil {
		t.Fatalf("click working: %v", err)
	}
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("working click pick = %q", a.sidebarPick.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestSidebarFilterAndCollapseAffectOnlyTheTree(t *testing.T) {
	meta := sidebarTestMeta()
	meta.Repo = fakeRepo("/repo/lithe")
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}

	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	if tt.HasText("子模块") {
		t.Fatalf("repository without submodules showed the section: %q", tt.Texts())
	}

	a.sidebarFilter.Set("feat")
	tt.Frame()
	if !tt.HasText("feature") || !tt.HasText("x") {
		t.Fatalf("matching branch missing: %q", tt.Texts())
	}
	// Exact labels: the commit box also words "立即推送变更到 origin/main",
	// which must not make the filtered sidebar look unfiltered.
	if tt.HasExactText("v0.9") || tt.HasExactText("stash@{0}") || tt.HasExactText("origin") {
		t.Fatalf("filter did not hide non-matching references: %q", tt.Texts())
	}
	if !tt.HasText("没有标签") || !tt.HasText("没有远程分支") || !tt.HasText("没有贮藏") {
		t.Fatalf("empty filtered groups need messages: %q", tt.Texts())
	}
	// Workspace navigation and the user's view pick are untouched by reference filtering.
	if a.sidebarPick.Peek() != "working" || !tt.HasText("文件状态") {
		t.Fatalf("filter changed workspace selection: pick=%q", a.sidebarPick.Peek())
	}
	a.sidebarFilter.Set("")
	tt.Frame()
	if !tt.HasText("v0.9") || !tt.HasText("stash@{0}") {
		t.Fatalf("clearing filter did not restore tree: %q", tt.Texts())
	}
	// Collapse the feature path group.
	if err := tt.Click("feature"); err != nil {
		t.Fatalf("collapse branch group: %v", err)
	}
	tt.Frame()
	if tt.HasExactText("x") {
		t.Fatalf("collapsed branch group still shows its child: %q", tt.Texts())
	}
	if err := tt.Click("feature"); err != nil {
		t.Fatalf("expand branch group: %v", err)
	}
	tt.Frame()
	if !tt.HasExactText("x") {
		t.Fatalf("expanded branch group lost its child: %q", tt.Texts())
	}
}

func TestRemoteSidebarGroupsByRemote(t *testing.T) {
	m := sidebarTestMeta()
	m.Remotes = []string{"upstream", "team/remote", "origin"}
	m.Refs = []Ref{
		{Kind: RefRemoteBranch, Name: "origin/zeta", FullName: "refs/remotes/origin/zeta"},
		{Kind: RefRemoteBranch, Name: "origin/feat/x", FullName: "refs/remotes/origin/feat/x"},
		{Kind: RefRemoteBranch, Name: "team/remote/topic", FullName: "refs/remotes/team/remote/topic"},
	}
	rows := buildSidebarRows(m)
	var remoteRows []sidebarRow
	for _, row := range rows {
		if row.Section == "remote" {
			remoteRows = append(remoteRows, row)
		}
	}
	want := []struct {
		key, label, parent string
		group              bool
	}{
		{"gr:origin", "origin", "", true},
		{"r:refs/remotes/origin/feat/x", "feat/x", "gr:origin", false},
		{"r:refs/remotes/origin/zeta", "zeta", "gr:origin", false},
		{"gr:team/remote", "team/remote", "", true},
		{"r:refs/remotes/team/remote/topic", "topic", "gr:team/remote", false},
		{"gr:upstream", "upstream", "", true},
	}
	if len(remoteRows) != len(want) {
		t.Fatalf("remote rows = %+v", remoteRows)
	}
	for i, w := range want {
		row := remoteRows[i]
		if row.Key != w.key || row.Label != w.label || row.Parent != w.parent ||
			(row.Kind == sideGroup) != w.group {
			t.Fatalf("remote row %d = %+v, want %+v", i, row, w)
		}
	}
}

func TestSubmoduleSidebarRowsAndFilter(t *testing.T) {
	m := sidebarTestMeta()
	sha := strings.Repeat("a", 40)
	m.Submodules = []Submodule{
		{Path: "vendor/lib", Commit: sha, State: SubmoduleClean},
		{Path: "vendor/uninitialized", Commit: sha, State: SubmoduleUninitialized},
	}
	rows := buildSidebarRows(m)
	var subRows []sidebarRow
	for _, row := range rows {
		if row.Kind == sideSubmodule {
			subRows = append(subRows, row)
		}
	}
	if len(subRows) != 2 || subRows[0].Submodule.Path != "vendor/lib" ||
		subRows[1].Submodule.Path != "vendor/uninitialized" {
		t.Fatalf("submodule rows = %+v", subRows)
	}
	if subRows[0].Section != "submodule" || subRows[0].Key != "sm:vendor/lib" ||
		subRows[0].Ref != "vendor/lib" || subRows[0].Submodule.Commit != sha {
		t.Fatalf("submodule row identity = %+v", subRows[0])
	}
	if subRows[0].Label != "vendor/lib · 已同步" ||
		subRows[1].Label != "vendor/uninitialized · 未初始化" {
		t.Fatalf("submodule labels = %q / %q", subRows[0].Label, subRows[1].Label)
	}
	for _, row := range subRows {
		if items := sidebarMenuItems(row, false); len(items) != 0 {
			t.Fatalf("submodule row has custom menu items: %+v", items)
		}
	}
	for state, want := range map[SubmoduleState]string{
		SubmoduleClean: "已同步", SubmoduleMismatch: "提交不一致",
		SubmoduleUninitialized: "未初始化", SubmoduleConflict: "合并冲突",
	} {
		got := submoduleRowLabel(Submodule{Path: "lib", Commit: sha, State: state})
		if got != "lib · "+want {
			t.Fatalf("submodule label for state %v = %q, want state %q", state, got, want)
		}
	}
	filtered := filterSidebarReferences(m, "uninitial")
	if len(filtered.Submodules) != 1 || filtered.Submodules[0].Path != "vendor/uninitialized" {
		t.Fatalf("filtered submodules = %+v", filtered.Submodules)
	}
}
