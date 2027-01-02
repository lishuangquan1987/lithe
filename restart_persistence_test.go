package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// TestRestartRestoresRepoAndLayoutFromSavedConfig closes the gap between the
// split-persistence test and the startup-restore tests: the layout values go
// through a real config.json write and load before a new app restores the
// repository. It is an automated config/persistence check, not a real window.
func TestRestartRestoresRepoAndLayoutFromSavedConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	root := filepath.Join(dir, "repo")
	want := appTestConfig()
	want.Theme = "dark"
	want.DiffLayout = "unified"
	want.SidebarWidth = 300
	want.HistorySplit = 0.6
	want.WorkcopySplit = 0.5
	want.LastRepo = root
	want.RecentRepos = []string{root}
	if err := saveConfigAtomic(path, want); err != nil {
		t.Fatalf("save config: %v", err)
	}

	got, notice := loadConfigAt(path, time.Now())
	if notice != configNoticeNone {
		t.Fatalf("reloaded config notice = %v, want none", notice)
	}
	if got.Theme != "dark" || got.DiffLayout != "unified" || got.SidebarWidth != 300 ||
		got.HistorySplit != 0.6 || got.WorkcopySplit != 0.5 || got.LastRepo != root ||
		len(got.RecentRepos) != 1 || got.RecentRepos[0] != root {
		t.Fatalf("reloaded config = %+v", got)
	}

	a, _, q := newAppTestEnv(t, got)
	if a.sidebarWidth.Peek() != 300 || a.historySplit.Peek() != 60 ||
		a.workcopySplit.Peek() != 50 || a.diffLayout.Peek() != "unified" {
		t.Fatalf("new app layout = sidebar %v history %v workcopy %v diff %q",
			a.sidebarWidth.Peek(), a.historySplit.Peek(), a.workcopySplit.Peek(),
			a.diffLayout.Peek())
	}
	rr := fakeRepo(root)
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return rr, nil
	}
	a.startupOpen(got.LastRepo)
	q.waitFor(t, "restart restored repo", func() bool { return a.repoPath.Peek() == root })
	if a.repoGen.Peek() != 1 {
		t.Fatalf("restored repo generation = %d, want 1", a.repoGen.Peek())
	}
	recent := a.recentRepos.Peek()
	if len(recent) != 1 || recent[0] != root {
		t.Fatalf("restored recent repos = %v, want [%s]", recent, root)
	}
	if a.sidebarWidth.Peek() != 300 || a.historySplit.Peek() != 60 ||
		a.workcopySplit.Peek() != 50 || a.diffLayout.Peek() != "unified" {
		t.Fatalf("restore changed layout: sidebar %v history %v workcopy %v diff %q",
			a.sidebarWidth.Peek(), a.historySplit.Peek(), a.workcopySplit.Peek(),
			a.diffLayout.Peek())
	}
	t.Logf("restart restored repo=%s with sidebar=300 history=60 workcopy=50 diffLayout=unified",
		root)
}
