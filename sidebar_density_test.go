package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func r73SidebarMeta(branchCount, tagCount, remoteCount int) Meta {
	m := shellTestMeta()
	m.Changes = nil
	m.Stashes = nil
	m.Refs = []Ref{{Kind: RefLocalBranch, Name: "main", FullName: "refs/heads/main", Current: true}}
	for i := 0; i < branchCount; i++ {
		name := fmt.Sprintf("feature/%03d", i)
		m.Refs = append(m.Refs, Ref{Kind: RefLocalBranch, Name: name, FullName: "refs/heads/" + name})
	}
	for i := 0; i < tagCount; i++ {
		name := fmt.Sprintf("v1.%03d", i)
		m.Refs = append(m.Refs, Ref{Kind: RefTag, Name: name, FullName: "refs/tags/" + name})
	}
	for i := 0; i < remoteCount; i++ {
		name := fmt.Sprintf("origin/release/%03d", i)
		m.Refs = append(m.Refs, Ref{Kind: RefRemoteBranch, Name: name, FullName: "refs/remotes/" + name})
	}
	return m
}

func TestSidebarDenseReferencesStartCollapsed(t *testing.T) {
	a, _ := newShellFixture(t, r73SidebarMeta(304, 12, 9))
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "dense sidebar", func() bool {
		return tt.HasText("History") && tt.HasExactText("分支") && tt.HasText("所有分支") && a.sidebarCollapsed.Peek()["branch"]
	})
	if tt.HasExactText("000") || tt.HasExactText("v1.000") || tt.HasExactText("release") {
		t.Fatalf("dense reference tree exposed leaf rows on first open: %q", tt.Texts())
	}
	if !tt.HasExactText("分支") || !tt.HasExactText("标签") || !tt.HasExactText("远程") || !tt.HasExactText("所有分支") {
		t.Fatalf("dense sections or normal History missing: %q", tt.Texts())
	}
	if a.sidebarPick.Peek() != "history" || !a.historyAllBranches.Peek() {
		t.Fatalf("sidebar density replaced initial all-branches History: %q all=%v", a.sidebarPick.Peek(), a.historyAllBranches.Peek())
	}
}

func TestSidebarNormalReferencesStartExpanded(t *testing.T) {
	for _, count := range []int{0, 10, 24, 25, 26} {
		a, _ := newShellFixture(t, r73SidebarMeta(count, 0, 0))
		tt := ui.NewTester(a.view, 1080, 700)
		waitTesterUntil(t, tt, "small sidebar", func() bool {
			return tt.HasText("History") && tt.HasText("WORKSPACE") && !tt.HasText("加载工作区状态")
		})
		hasLeaf := tt.HasExactText(fmt.Sprintf("%03d", 0))
		tt.Close()
		if hasLeaf != (count > 0) {
			t.Fatalf("branches=%d leaf visibility=%v", count, hasLeaf)
		}
	}
}

func TestSidebarDensityBoundaryAndUserExpansion(t *testing.T) {
	small := r73SidebarMeta(1, 0, 0)
	large := r73SidebarMeta(300, 0, 0)
	if !sidebarReferencesAreDense(large, "") || sidebarReferencesAreDense(small, "") {
		t.Fatalf("must collapse only above 300 references including main")
	}
	if !sidebarReferencesAreDense(r73SidebarMeta(0, 301, 0), "") || sidebarReferencesAreDense(large, "000") {
		t.Fatal("must count tags and use the current filter for the threshold")
	}
	a, _ := newShellFixture(t, small)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "small initial", func() bool {
		return tt.HasText("History") && tt.HasExactText("feature") && tt.HasExactText("main")
	})
	// Keep the real click on the first feature group. No signal assigns it.
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleText && info.Name == "feature" {
			tt.ClickAt(info.Bounds.Center())
			break
		}
	}
	tt.Frame()
	if !a.sidebarCollapsed.Peek()["gb:feature"] || tt.HasExactText("000") {
		t.Fatalf("first click should collapse this group: %v; %q", a.sidebarCollapsed.Peek(), tt.Texts())
	}
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return r73SidebarMeta(350, 0, 0), nil }
	a.refreshNow()
	waitTesterUntil(t, tt, "large refresh does not expand a collapsed group", func() bool {
		return a.dialogs().lastMeta.Repo.Root != "" && len(a.dialogs().lastMeta.Refs) > 300
	})
	if tt.HasExactText("000") || !a.sidebarCollapsed.Peek()["gb:feature"] {
		t.Fatalf("refresh overrode an explicitly collapsed group: %v; %q", a.sidebarCollapsed.Peek(), tt.Texts())
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleText && info.Name == "▸" && info.Bounds.W > 0 {
			tt.ClickAt(info.Bounds.Center())
			break
		}
	}
	tt.Frame()
	if !tt.HasExactText("000") || !tt.HasExactText("main") {
		t.Fatalf("user expansion did not show branch rows: %q", tt.Texts())
	}
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return r73SidebarMeta(350, 0, 0), nil }
	a.refreshNow()
	waitTesterUntil(t, tt, "large refresh preserves user expansion", func() bool {
		return tt.HasExactText("分支") && a.dialogs().lastMeta.Repo.Root != "" && len(a.dialogs().lastMeta.Refs) > 300
	})
	if !tt.HasExactText("main") || !tt.HasExactText("000") {
		t.Fatalf("newly large tree collapsed without a user click: %q", tt.Texts())
	}
	// Branch groups under a closed parent have no active controls or caret.
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleText && info.Name == "▸" && info.Bounds.X < 30 {
			tt.ClickAt(info.Bounds.Center())
			break
		}
	}
	tt.Frame()
	if a.sidebarCollapsed.Peek()["branch"] || len(a.sidebarCollapsed.Peek()) == 0 {
		t.Fatalf("top branch group toggle was not local: %v", a.sidebarCollapsed.Peek())
	}
	if tt.HasExactText("▾") && a.sidebarCollapsed.Peek()["branch"] {
		t.Fatal("caret contradicts collapse state")
	}
	a.sidebarCollapsed.Set(initialSidebarCollapse(large, ""))
	a.sidebarFilter.Set("feature")
	tt.Frame()
	if !a.sidebarCollapsed.Peek()["branch"] || tt.HasExactText("000") || a.sidebarFilter.Peek() != "feature" {
		t.Fatalf("filter should not reopen collapsed ancestors: %v", a.sidebarCollapsed.Peek())
	}
	a.sidebarFilter.Set("")
	tt.Frame()
	// The feature toggle seen above belonged to the shared outer branch heading:
	// row with manually collapsed gb:feature is itself hidden, matching explicit
	// user state rather than auto-opening it when its section changes.
	if tt.HasExactText("000") || !a.sidebarCollapsed.Peek()["branch"] {
		t.Fatalf("section filter should not reopen collapsed rows: %v", a.sidebarCollapsed.Peek())
	}

	a.toggleSidebarGroup("branch")
	tt.Frame()
	a.sidebarFilter.Set("no-such-ref")
	tt.Frame()
	if !tt.HasExactText("没有分支") {
		t.Fatalf("opened dense branch section should show an empty result: texts=%q", tt.Texts())
	}
	if tt.HasExactText("没有标签") || tt.HasExactText("没有远程分支") {
		t.Fatal("unopened dense sections should remain hidden")
	}
	a.sidebarFilter.Set("")
	tt.Frame()
	if !tt.HasExactText("main") || !tt.HasExactText("分支") || tt.HasExactText("000") || a.sidebarCollapsed.Peek()["branch"] || !a.sidebarCollapsed.Peek()["gb:feature"] {
		t.Fatalf("clearing the filter should retain user state and remain closed: %v, %q", a.sidebarCollapsed.Peek(), tt.Texts())
	}
}

func TestSidebarDenseOpeningOneGroupKeepsSiblingBranchesHidden(t *testing.T) {
	m := r73SidebarMeta(320, 0, 0)
	m.Refs = append(m.Refs, Ref{Kind: RefLocalBranch, Name: "zeta/hidden", FullName: "refs/heads/zeta/hidden"})
	a, _ := newShellFixture(t, m)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "dense sibling groups", func() bool {
		return tt.HasExactText("分支") && a.sidebarCollapsed.Peek()["gb:zeta"]
	})
	a.toggleSidebarGroup("branch")
	tt.Frame()
	if a.sidebarCollapsed.Peek()["branch"] || tt.HasExactText("000") || tt.HasExactText("hidden") {
		t.Fatalf("opening the branch section revealed nested branch leaves: %v", a.sidebarCollapsed.Peek())
	}
	if !tt.HasExactText("feature") || !tt.HasExactText("zeta") {
		t.Fatalf("closed sibling groups should remain discoverable: %q", tt.Texts())
	}
	if err := tt.Click("feature"); err != nil {
		t.Fatalf("open only feature: %v", err)
	}
	tt.Frame()
	if !tt.HasExactText("000") || tt.HasExactText("hidden") || !a.sidebarCollapsed.Peek()["gb:zeta"] {
		t.Fatalf("opening one group leaked sibling branches: %v", a.sidebarCollapsed.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads while changing groups: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Fatalf("static effects while changing groups: %v", eff)
	}
}

func TestSidebarDenseCurrentSlashedBranchKeepsItsPathGroup(t *testing.T) {
	m := r73SidebarMeta(320, 2, 0)
	m.Refs[0].Name = "work/release"
	m.Refs[0].FullName = "refs/heads/work/release"
	m.Refs[0].Current = true
	m.Branch.Name = "work/release"
	m.Refs = append(m.Refs, Ref{Kind: RefLocalBranch, Name: "trunk", FullName: "refs/heads/trunk"})
	m.Refs = append(m.Refs, Ref{Kind: RefLocalBranch, Name: "team/remote/unrelated", FullName: "refs/heads/team/remote/unrelated"})
	m.Refs = append(m.Refs, Ref{Kind: RefTag, Name: "work/tag", FullName: "refs/tags/work/tag"})
	a, _ := newShellFixture(t, m)
	a.dialogs().noteMeta(m)
	a.sidebarCollapsed.Set(initialSidebarCollapse(m, ""))
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "dense current root", func() bool {
		return tt.HasExactText("分支") && a.sidebarPick.Peek() != ""
	})
	// Opening the root explicitly through its control reveals the current path
	// only; other groups keep their default and their nested branches stay out.
	var root ui.AccessInfo
	found := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleText && info.Name == "▸" {
			root, found = info, true
			break
		}
	}
	if !found {
		t.Fatal("no root group control")
	}
	tt.ClickAt(root.Bounds.Center())
	waitTesterUntil(t, tt, "opened root current path", func() bool {
		return !a.sidebarCollapsed.Peek()["branch"] && tt.HasExactText("work") && tt.HasExactText("release")
	})
	if a.sidebarCollapsed.Peek()["gb:work"] {
		t.Fatalf("current path still collapsed: %v", a.sidebarCollapsed.Peek())
	}
	if tt.HasExactText("000") || !a.sidebarCollapsed.Peek()["gb:feature"] || !a.sidebarCollapsed.Peek()["gb:team"] || !tt.HasExactText("feature") || !tt.HasExactText("trunk") {
		t.Fatalf("ordinary groups should remain collapsed: %v %q", a.sidebarCollapsed.Peek(), tt.Texts())
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleText && info.Name == "feature" {
			tt.ClickAt(info.Bounds.Center())
			break
		}
	}
	tt.Frame()
	if !tt.HasExactText("000") || !tt.HasExactText("release") {
		t.Fatalf("opened group lost its children: %v", a.sidebarCollapsed.Peek())
	}
	if !tt.HasExactText("feature") {
		t.Fatal("opened group lost its title")
	}
}

func TestSidebarDenseUnselectedNestedBranchStaysHidden(t *testing.T) {
	m := r73SidebarMeta(320, 10, 0)
	m.Refs = append(m.Refs, Ref{Kind: RefLocalBranch, Name: "feature/selected", FullName: "refs/heads/feature/selected"})
	a, _ := newShellFixture(t, m)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "dense sidebar", func() bool {
		return tt.HasExactText("分支") && tt.HasText("History") && tt.HasText("所有分支") && a.sidebarCollapsed.Peek()["branch"] && a.sidebarPick.Peek() != ""
	})
	if !a.sidebarCollapsed.Peek()["gb:feature"] {
		t.Fatal("ordinary dense branch group should start closed")
	}
	if a.sidebarPick.Peek() != "history" || !a.historyAllBranches.Peek() || tt.HasExactText("selected") {
		t.Fatalf("dense startup changed default selection or exposed closed child")
	}
}
