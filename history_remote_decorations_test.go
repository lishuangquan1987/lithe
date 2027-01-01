package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHistoryHidesRemoteDecorationWhenShowRemoteIsOff(t *testing.T) {
	meta := shellTestMeta()
	hash := strings.Repeat("a", 40)
	row := Commit{Hash: hash, ShortHash: "aaaaaaa", Subject: "Current commit", AuthorName: "Ada",
		Decorations: []Decoration{
			{Kind: DecLocalBranch, Name: "main", Current: true},
			{Kind: DecRemoteBranch, Name: "origin/main"},
			{Kind: DecRemoteBranch, Name: "upstream/main"},
			{Kind: DecTag, Name: "v1"},
		}}
	rows, maxLanes := layoutGraph([]Commit{row})
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		// Current-branch History excludes unmerged remote commits, but Git's
		// %D still annotates commits reachable from both local and remote refs.
		result := LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}
		if q.Scope != HistoryCurrentBranch || q.ShowRemote {
			// The first History lookup populates the list before the view
			// applies its initial current-branch scope.
			result.Commits = []CommitRow{rows[0]}
		}
		return result, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "current commit row", func() bool { return tt.HasText("Current commit") })
	a.historyShowRemote.Set(false)
	if tt.HasText("origin/main") || tt.HasText("upstream/main") {
		t.Fatalf("remote tag shown when hidden: %q", tt.Texts())
	}
	if !tt.HasText("main") || !tt.HasText("v1") {
		t.Fatalf("local branch or tag lost with remote hidden: %q", tt.Texts())
	}
	a.historyShowRemote.Set(true)
	waitTesterUntil(t, tt, "remote decorations restored", func() bool {
		return tt.HasText("origin/main") && tt.HasText("upstream/main")
	})
}

func TestHistoryDecorationOverflowFollowsRemoteVisibility(t *testing.T) {
	c := Commit{Decorations: []Decoration{
		{Kind: DecLocalBranch, Name: "main", Current: true},
		{Kind: DecRemoteBranch, Name: "origin/main"},
		{Kind: DecRemoteBranch, Name: "upstream/main"},
		{Kind: DecTag, Name: "v1"},
	}}
	show := ui.NewSignal(false)
	a, _ := newViewTestApp(appTestConfig())
	a.historyShowRemote = show
	tt := ui.NewTester(func() {
		ui.Column().Children(func() { ui.Dynamic(func() { historyBadges(c, show.Get()) }) })
	}, 980, 600)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "local labels", func() bool { return tt.HasText("main") && tt.HasText("v1") })
	show.Set(true)
	tt.Frame()
	waitTesterUntil(t, tt, "restored remote labels", func() bool {
		return tt.HasText("origin/main") && tt.HasText("upstream/main")
	})
	show.Set(false)
	tt.Frame()
	waitTesterUntil(t, tt, "hidden remote labels after second toggle", func() bool {
		return !tt.HasText("origin/main") && !tt.HasText("upstream/main") && tt.HasText("v1")
	})
}

func TestHistoryDecorationVisibilityKeepsOtherRefKinds(t *testing.T) {
	commit := Commit{Decorations: []Decoration{
		{Kind: DecHead, Name: "HEAD"},
		{Kind: DecOther, Name: "unexpected-decoration"},
		{Kind: DecLocalBranch, Name: "main", Current: true},
		{Kind: DecTag, Name: "v1"},
		{Kind: DecRemoteBranch, Name: "origin/main"},
	}}
	hidden, more := visibleDecorationsFor(commit, false)
	if len(hidden) != 2 || hidden[0].Name != "main" || hidden[1].Name != "v1" || more != 0 {
		t.Fatalf("without remotes: visible=%+v overflow=%d", hidden, more)
	}
	shown, more := visibleDecorationsFor(commit, true)
	if len(shown) != 3 || shown[0].Name != "main" || shown[1].Name != "v1" || shown[2].Name != "origin/main" || more != 0 {
		t.Fatalf("with remotes: visible=%+v overflow=%d", shown, more)
	}
	if len(commit.Decorations) != 5 || commit.Decorations[4].Kind != DecRemoteBranch {
		t.Fatal("History rendering changed the source decorations")
	}
	commit.Decorations = append(commit.Decorations,
		Decoration{Kind: DecLocalBranch, Name: "feature"}, Decoration{Kind: DecLocalBranch, Name: "hotfix"})
	hidden, more = visibleDecorationsFor(commit, false)
	if len(hidden) != 3 || hidden[2].Name != "feature" || more != 1 {
		t.Fatalf("visible local badges=%+v overflow=%d", hidden, more)
	}
	if got := decorationsTooltip(commit, false); got != "main, v1, feature, hotfix" {
		t.Fatalf("tooltip with remotes hidden = %q", got)
	}
	if got := decorationsTooltip(commit, true); got != "main, v1, origin/main, feature, hotfix" {
		t.Fatalf("tooltip with remotes shown = %q", got)
	}
	shown, more = visibleDecorationsFor(commit, true)
	if len(shown) != 3 || shown[2].Kind != DecRemoteBranch || more != 2 {
		t.Fatalf("visible badges with remotes=%+v overflow=%d", shown, more)
	}
}
