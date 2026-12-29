package main

import (
	"context"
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
	if len(rows) != 2+3+1+2 {
		t.Fatalf("row count = %d: %+v", len(rows), rows)
	}
	if rows[0].Kind != sideWorkspace || rows[0].Key != "history" || rows[1].Kind != sideWorkspace || rows[1].Key != "working" {
		t.Fatalf("workspace rows first: %+v %+v", rows[0], rows[1])
	}
	if rows[1].Badge != len(m.Changes) {
		t.Fatalf("working badge = %d, want %d", rows[1].Badge, len(m.Changes))
	}
	for i := 2; i < len(rows); i++ {
		if rows[i].Kind == sideWorkspace && rows[i].Badge != 0 {
			t.Fatalf("non-working row has a badge: %+v", rows[i])
		}
	}
	// Local: current branch first, then the rest by name.
	if rows[2].Label != "main" || !rows[2].Current || rows[2].Kind != sideLocalBranch {
		t.Fatalf("current branch not first: %+v", rows[2])
	}
	if rows[3].Label != "feature/x" || rows[4].Label != "zeta" {
		t.Fatalf("local order = %q %q", rows[3].Label, rows[4].Label)
	}
	if rows[5].Kind != sideRemoteBranch || rows[5].Label != "origin/zeta" {
		t.Fatalf("remote row = %+v", rows[5])
	}
	if rows[6].Label != "v0.9" || rows[7].Label != "v1" || rows[6].Kind != sideTag || rows[7].Kind != sideTag {
		t.Fatalf("tag order = %+v %+v", rows[6], rows[7])
	}
	for _, row := range rows {
		if row.Key == "" || (row.Kind != sideWorkspace && row.Ref == "") {
			t.Fatalf("row without key/ref: %+v", row)
		}
		if len(row.Key) > 2 && row.Key[:2] == "st" {
			t.Fatalf("stash appears in sidebar: %+v", row)
		}
	}
	if rows[7].Badge != 0 || rows[5].Badge != 0 || rows[2].Badge != 0 {
		t.Fatal("branch rows should not carry a badge")
	}

	// A snapshot without refs has only the two workspace rows.
	bare := buildSidebarRows(Meta{Repo: m.Repo, Branch: m.Branch})
	if len(bare) != 2 {
		t.Fatalf("bare rows = %+v", bare)
	}
	// An empty working copy has no badge.
	clean := buildSidebarRows(Meta{Repo: m.Repo, Branch: m.Branch})
	if clean[1].Badge != 0 {
		t.Fatal("clean working copy has a badge")
	}
	// Empty local/remote/tag groups contribute no rows at all.
	for _, kind := range []sidebarKind{sideLocalBranch, sideRemoteBranch, sideTag} {
		for _, row := range bare {
			if row.Kind == kind {
				t.Fatalf("empty %v group has a row %+v", kind, row)
			}
		}
	}
}

func TestSidebarRowsForPick(t *testing.T) {
	rows := buildSidebarRows(sidebarTestMeta())
	if got := sidebarRowsForPick(rows, "b:refs/heads/main"); got != 2 {
		t.Fatalf("index = %d, want 2", got)
	}
	if got := sidebarRowsForPick(rows, "b:refs/heads/gone"); got != -1 {
		t.Fatalf("missing pick index = %d, want -1", got)
	}
	if got := sidebarRowsForPick(rows, "history"); got != 0 {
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
	var mainRow, featureRow, remoteRow, tagRow sidebarRow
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
}

func TestSidebarView(t *testing.T) {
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
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("default sidebar pick = %q, want working", a.sidebarPick.Peek())
	}
	for _, want := range []string{"历史 · main", "工作区", "main", "feature/x", "zeta", "origin/zeta", "v0.9", "v1"} {
		if !tt.HasText(want) {
			t.Errorf("sidebar does not show %q; texts=%q", want, tt.Texts())
		}
	}
	if !tt.HasText("2") {
		t.Errorf("working badge 2 not shown: %q", tt.Texts())
	}

	// Clicking a branch row selects it and makes it the history source.
	if err := tt.Click("feature/x"); err != nil {
		t.Fatalf("click branch: %v", err)
	}
	if a.sidebarPick.Peek() != "b:refs/heads/feature/x" || a.historyRef.Peek() != "feature/x" {
		t.Fatalf("branch click pick=%q ref=%q", a.sidebarPick.Peek(), a.historyRef.Peek())
	}
	// Back to the working copy.
	if err := tt.Click("工作区"); err != nil {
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
