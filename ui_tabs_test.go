package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func tabTestMeta(rr RepoInfo) Meta {
	m := sidebarTestMeta()
	m.Repo = rr
	name := filepath.Base(rr.Root)
	path := name + ".txt"
	m.Changes = []Change{{Group: GroupUnstaged, Status: 'M', Path: path, Key: "u\x00" + path}}
	return m
}

func tabTestApp(t *testing.T, callsA, callsB *atomic.Int32) (*app, *fakeSchedulerClock, RepoInfo, RepoInfo) {
	t.Helper()
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	a, clock := newViewTestApp(appTestConfig())
	a.hooks.loadMeta = func(_ context.Context, _ *gitRunner, rr RepoInfo) (Meta, error) {
		switch rr.Root {
		case rrA.Root:
			if callsA != nil {
				callsA.Add(1)
			}
		case rrB.Root:
			if callsB != nil {
				callsB.Add(1)
			}
		}
		if rr.Root == "" {
			return Meta{}, nil
		}
		return tabTestMeta(rr), nil
	}
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}
	return a, clock, rrA, rrB
}

func TestRepoTabOpenSwitchClose(t *testing.T) {
	var callsA, callsB atomic.Int32
	a, _, rrA, rrB := tabTestApp(t, &callsA, &callsB)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	if got := a.openRepos.Peek(); len(got) != 2 || got[0] != rrA.Root || got[1] != rrB.Root {
		t.Fatalf("openRepos after A/B = %v", got)
	}

	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "tab A loaded", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && a.sidebarPick.Peek() != "" && tt.HasText("alpha.txt")
	})
	if !tt.HasText("alpha") || !tt.HasText("beta") || !tt.HasText("alpha.txt") {
		t.Fatalf("two tabs or repo A content missing: %q", tt.Texts())
	}
	if !strings.Contains(a.cfg.OpenRepos[0], "alpha") || len(a.cfg.OpenRepos) != 2 {
		t.Fatalf("OpenRepos was not persisted after opening: %v", a.cfg.OpenRepos)
	}
	a.commitMessage.Set("draft A")
	beforeSwitchB := callsB.Load()
	if err := tt.Click("beta"); err != nil {
		t.Fatalf("click tab B: %v", err)
	}
	waitTesterUntil(t, tt, "tab B loaded", func() bool {
		return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != "" && callsB.Load() > beforeSwitchB && tt.HasText("beta.txt")
	})
	if a.repoPath.Peek() != rrB.Root || !tt.HasText("beta.txt") || tt.HasText("alpha.txt") {
		t.Fatalf("clicking B did not switch content: root=%q texts=%q", a.repoPath.Peek(), tt.Texts())
	}
	if a.commitMessage.Peek() != "" {
		t.Fatalf("B inherited A's draft: %q", a.commitMessage.Peek())
	}
	beforeSwitchA := callsA.Load()
	opens := 0
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		opens++
		return RepoInfo{}, nil
	}
	a.openRepo(rrA.Root) // already open: activate without a git open
	waitTesterUntil(t, tt, "tab A reloaded", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && callsA.Load() > beforeSwitchA &&
			a.sidebarPick.Peek() != "" && tt.HasText("alpha.txt")
	})
	if opens != 0 || a.openBusy.Peek() {
		t.Fatalf("open of existing tab called git (opens=%d busy=%v)", opens, a.openBusy.Peek())
	}
	if got := a.openRepos.Peek(); len(got) != 2 {
		t.Fatalf("opening an existing tab duplicated it: %v", got)
	}
	if a.commitMessage.Peek() != "draft A" {
		t.Fatalf("A draft was not restored: %q", a.commitMessage.Peek())
	}
	if got := a.recentRepos.Peek(); len(got) == 0 || got[0] != rrA.Root {
		t.Fatalf("reactivating an existing tab did not move it to the MRU head: %v", got)
	}
	if a.cfg.LastRepo != rrA.Root {
		t.Fatalf("LastRepo after tab activation = %q, want %q", a.cfg.LastRepo, rrA.Root)
	}
	if !tt.HasText("alpha.txt") {
		t.Fatalf("A content not restored: %q", tt.Texts())
	}

	// Closing the active left tab picks the right tab.
	if err := tt.Click("关闭页签 alpha"); err != nil {
		t.Fatalf("click close tab A: %v", err)
	}
	if got := a.openRepos.Peek(); len(got) != 1 || got[0] != rrB.Root {
		t.Fatalf("openRepos after closing A = %v", got)
	}
	waitTesterUntil(t, tt, "neighbor B activated", func() bool {
		return a.repoPath.Peek() == rrB.Root && tt.HasText("beta.txt")
	})
	if a.commitMessage.Peek() != "" {
		t.Fatalf("closed tab's draft leaked to B: %q", a.commitMessage.Peek())
	}
	if !a.closeRepo(rrB.Root) {
		t.Fatal("close B returned false")
	}
	if a.repoPath.Peek() != "" || a.repoInfo.Peek().Root != "" || len(a.openRepos.Peek()) != 0 {
		t.Fatalf("last close left repo state: path=%q info=%+v open=%v",
			a.repoPath.Peek(), a.repoInfo.Peek(), a.openRepos.Peek())
	}
	tt.Frame()
	if !tt.HasText("打开仓库") || !tt.HasText("初始化仓库") {
		t.Fatalf("closing the last tab did not return to welcome: %q", tt.Texts())
	}
}

func TestRepoTabSwitchDoesNotCancelWrite(t *testing.T) {
	var callsA, callsB atomic.Int32
	a, _, rrA, rrB := tabTestApp(t, &callsA, &callsB)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "A loaded", func() bool { return a.sidebarPick.Peek() != "" && a.repoInfo.Peek().Root == rrA.Root })
	a.commitMessage.Set("draft A")
	a.amend.Set(true)

	started := make(chan struct{})
	release := make(chan struct{})
	var writeCtx context.Context
	onSuccess := atomic.Bool{}
	a.runWrite("commit", "提交中…", false, func() { onSuccess.Store(true) }, func(ctx context.Context) error {
		writeCtx = ctx
		close(started)
		<-release
		return nil
	})
	<-started
	if a.busyCount.Peek() != 1 {
		t.Fatal("write did not mark busy")
	}
	beforeB := callsB.Load()
	// Switch to B while the write is waiting. This must only cancel reads.
	a.activateTab(rrB.Root)
	waitTesterUntil(t, tt, "B loaded while write waits", func() bool {
		return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != "" && callsB.Load() > beforeB && tt.HasText("beta.txt")
	})
	if writeCtx == nil || writeCtx.Err() != nil {
		t.Fatalf("tab switch cancelled the write context: %v", writeCtx.Err())
	}
	if a.busyCount.Peek() != 1 || a.busyLabel.Peek() != "提交中…" {
		t.Fatalf("busy state lost on switch: count=%d label=%q", a.busyCount.Peek(), a.busyLabel.Peek())
	}
	if info, ok := tt.AccessByRole(ui.RoleButton, "关闭页签 alpha"); !ok || !info.Disabled {
		t.Fatalf("busy owner A's close button = %+v ok=%v, want disabled", info, ok)
	}
	if info, ok := tt.AccessByRole(ui.RoleButton, "关闭页签 beta"); !ok || info.Disabled {
		t.Fatalf("inactive B's close button = %+v ok=%v, want enabled", info, ok)
	}
	if !tt.HasText("beta.txt") || tt.HasText("alpha.txt") {
		t.Fatalf("B page shows wrong repo/meta: %q", tt.Texts())
	}
	close(release)
	waitTesterUntil(t, tt, "write complete while on B", func() bool { return a.busyCount.Peek() == 0 })
	if onSuccess.Load() {
		t.Fatal("A's onSuccess ran on B")
	}
	if tab, ok := a.tabs[rrA.Root]; !ok || !tab.AfterWrite {
		t.Fatalf("A was not marked for refresh: %+v", tab)
	}
	if !tt.HasText("beta.txt") || tt.HasText("alpha.txt") || a.repoInfo.Peek().Root != rrB.Root {
		t.Fatalf("write completion leaked A into B: %q", tt.Texts())
	}
	beforeA := callsA.Load()
	a.activateTab(rrA.Root)
	waitTesterUntil(t, tt, "A reloads after background write", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && callsA.Load() > beforeA && a.sidebarPick.Peek() != "" && tt.HasText("alpha.txt")
	})
	if a.commitMessage.Peek() != "" || a.amend.Peek() {
		t.Fatalf("stale A draft/amend not cleared after write: message=%q amend=%v",
			a.commitMessage.Peek(), a.amend.Peek())
	}
	if tab := a.tabs[rrA.Root]; tab.AfterWrite {
		t.Fatal("A stayed AfterWrite after activation")
	}
}

func TestRepoTabAToBToAWhileWriteInFlight(t *testing.T) {
	var callsA, callsB atomic.Int32
	a, _, rrA, rrB := tabTestApp(t, &callsA, &callsB)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "A loaded", func() bool { return a.sidebarPick.Peek() != "" && a.repoInfo.Peek().Root == rrA.Root })

	started := make(chan struct{})
	release := make(chan struct{})
	onSuccess := atomic.Bool{}
	ownerToken := a.tabToken
	a.runWrite("commit", "提交中…", false, func() { onSuccess.Store(true) }, func(ctx context.Context) error {
		close(started)
		<-release
		return nil
	})
	<-started

	// A → B → A before the write finishes: the activation token changed.
	a.activateTab(rrB.Root)
	waitTesterUntil(t, tt, "B loaded", func() bool {
		return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != ""
	})
	beforeA := callsA.Load()
	a.activateTab(rrA.Root)
	waitTesterUntil(t, tt, "A reloaded with new activation", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && callsA.Load() > beforeA && a.sidebarPick.Peek() != ""
	})
	if a.tabToken == ownerToken {
		t.Fatal("A → B → A did not change the activation token")
	}
	a.commitMessage.Set("new draft typed after returning")
	if a.amend.Peek() {
		t.Fatal("unexpected amend state")
	}
	currentGen := a.repoGen.Peek()
	refreshBefore := a.refreshRev.Peek()
	loadsBefore := callsA.Load()
	close(release)
	waitTesterUntil(t, tt, "write complete back on A", func() bool { return a.busyCount.Peek() == 0 })
	if onSuccess.Load() {
		t.Fatal("old-token onSuccess ran after A → B → A")
	}
	if a.repoGen.Peek() != currentGen {
		t.Fatalf("write completion used another repo generation: got %d want %d", a.repoGen.Peek(), currentGen)
	}
	if a.refreshRev.Peek() <= refreshBefore {
		t.Fatalf("write completion did not refresh the current A generation: rev %d -> %d",
			refreshBefore, a.refreshRev.Peek())
	}
	waitTesterUntil(t, tt, "A reloaded after stale-token write", func() bool {
		return callsA.Load() > loadsBefore && a.sidebarPick.Peek() != ""
	})
	if a.commitMessage.Peek() != "new draft typed after returning" {
		t.Fatalf("stale onSuccess cleared the new A draft: %q", a.commitMessage.Peek())
	}
	if a.repoPath.Peek() != rrA.Root || a.repoInfo.Peek().Root != rrA.Root {
		t.Fatalf("write switched the current repo: %q %+v", a.repoPath.Peek(), a.repoInfo.Peek())
	}
	if tab := a.tabs[rrA.Root]; tab.AfterWrite {
		t.Fatal("same-path stale-token completion marked A afterWrite")
	}
}

func TestRepoTabCloseStopsWatcherAndBusyOwnerIsProtected(t *testing.T) {
	cfg := appTestConfig()
	cfg.Watch.DebounceMs = 25
	rrA := fakeRepo(filepath.Join(t.TempDir(), "watch-a"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "watch-b"))
	a, _ := newViewTestApp(cfg)
	q := &testPostQueue{}
	a.postFn = q.post
	stops := atomic.Int32{}
	started := make(chan string, 4)
	a.hooks.startWatcher = func(ctx context.Context, rr RepoInfo, interval int, onChange func(), onUnavailable func(error)) (<-chan struct{}, func(), error) {
		started <- rr.Root
		return nil, func() {
			stops.Add(1)
		}, nil
	}
	a.acceptRepo(rrA)
	<-started
	q.waitFor(t, "watcher A installed", func() bool { return a.watchStop != nil })
	a.acceptRepo(rrB)
	<-started
	q.waitFor(t, "watcher B installed", func() bool { return a.watchStop != nil })
	if stops.Load() < 1 {
		t.Fatal("switching tabs did not stop the previous watcher")
	}
	// The active B's write protects B from closing, but not the inactive A.
	release := make(chan struct{})
	writeStarted := make(chan struct{})
	a.runWrite("commit", "提交中…", false, nil, func(context.Context) error {
		close(writeStarted)
		<-release
		return nil
	})
	<-writeStarted
	if a.closeRepo(rrB.Root) {
		t.Fatal("busy owner tab was closed")
	}
	if _, ok := a.tabs[rrB.Root]; !ok {
		t.Fatal("busy owner tab disappeared")
	}
	if a.lastNotice.Peek() == "" || !strings.Contains(a.lastNotice.Peek(), "完成后才能关闭") {
		t.Fatalf("busy close has no reason: %q", a.lastNotice.Peek())
	}
	if !a.closeRepo(rrA.Root) {
		t.Fatal("inactive tab was not closed while another tab wrote")
	}
	if _, ok := a.tabs[rrA.Root]; ok {
		t.Fatal("inactive A still registered")
	}
	close(release)
	q.waitFor(t, "busy write finished", func() bool { return a.busyCount.Peek() == 0 })
	before := stops.Load()
	if !a.closeRepo(rrB.Root) {
		t.Fatal("close B after its write finished failed")
	}
	q.waitFor(t, "closing B stopped its watcher", func() bool { return stops.Load() > before })
}

func TestCloseLastTabChoosesLeftNeighbor(t *testing.T) {
	a, _, rrA, rrB := tabTestApp(t, nil, nil)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	if a.repoPath.Peek() != rrB.Root {
		t.Fatalf("active tab = %q, want B", a.repoPath.Peek())
	}
	if !a.closeRepo(rrB.Root) {
		t.Fatal("close B failed")
	}
	if a.repoPath.Peek() != rrA.Root || a.repoInfo.Peek().Root != rrA.Root {
		t.Fatalf("closing the last (active) tab did not choose left neighbor: %q %+v",
			a.repoPath.Peek(), a.repoInfo.Peek())
	}
}

func TestStartupRestoreOpenReposSkipsInvalidAndActivatesLastRepo(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "missing-repo")
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	cfg := appTestConfig()
	cfg.OpenRepos = []string{gone, rrA.Root, rrB.Root}
	cfg.RecentRepos = []string{gone, rrA.Root, rrB.Root}
	cfg.LastRepo = rrA.Root
	a, _, q := newAppTestEnv(t, cfg)
	var opens []string
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		opens = append(opens, path)
		if filepath.Clean(path) == filepath.Clean(gone) {
			return RepoInfo{}, os.ErrNotExist
		}
		return fakeRepo(path), nil
	}
	saved := 0
	a.persist = func(c Config) {
		saved++
		a.cfg = c
	}
	a.startRestoreTabs(cfg.OpenRepos, cfg.LastRepo)
	q.waitFor(t, "restore queue drained", func() bool {
		return !a.restoring && !a.openBusy.Peek() && len(a.openRepos.Peek()) == 2
	})
	if len(opens) != 3 || opens[0] != gone || opens[1] != rrA.Root || opens[2] != rrB.Root {
		t.Fatalf("restore open order = %v", opens)
	}
	if got := a.openRepos.Peek(); len(got) != 2 || got[0] != rrA.Root || got[1] != rrB.Root {
		t.Fatalf("restored tabs = %v", got)
	}
	if a.repoPath.Peek() != rrA.Root || a.repoInfo.Peek().Root != rrA.Root {
		t.Fatalf("LastRepo was not activated after restoring tabs: path=%q info=%+v",
			a.repoPath.Peek(), a.repoInfo.Peek())
	}
	if len(a.cfg.OpenRepos) != 2 || a.cfg.OpenRepos[0] != rrA.Root || a.cfg.OpenRepos[1] != rrB.Root {
		t.Fatalf("openRepos not persisted after skipping invalid path: %v", a.cfg.OpenRepos)
	}
	if a.cfg.LastRepo != rrA.Root {
		t.Fatalf("LastRepo after restore = %q, want %q", a.cfg.LastRepo, rrA.Root)
	}
	if s := a.lastNotice.Peek(); !strings.Contains(s, "仓库路径不存在") || !strings.Contains(s, gone) {
		t.Fatalf("invalid restored tab notice = %q", s)
	}
	if slices.Contains(a.recentRepos.Peek(), gone) || !slices.Contains(a.recentRepos.Peek(), rrA.Root) ||
		!slices.Contains(a.recentRepos.Peek(), rrB.Root) {
		t.Fatalf("recent repos after skipped restore = %v", a.recentRepos.Peek())
	}
	if saved == 0 {
		t.Fatal("restore did not persist the cleaned tab list")
	}
}

func TestRestoreDoesNotPersistPartialQueue(t *testing.T) {
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	cfg := appTestConfig()
	cfg.OpenRepos = []string{rrA.Root, rrB.Root}
	cfg.RecentRepos = []string{rrA.Root, rrB.Root}
	cfg.LastRepo = rrB.Root
	a, _, q := newAppTestEnv(t, cfg)
	bStarted := make(chan struct{})
	releaseB := make(chan struct{})
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		if filepath.Clean(path) == rrB.Root {
			close(bStarted)
			<-releaseB
		}
		return fakeRepo(path), nil
	}
	saved := 0
	a.persist = func(c Config) { saved++ }
	a.startRestoreTabs(cfg.OpenRepos, cfg.LastRepo)
	q.waitFor(t, "second restore attempt waiting", func() bool {
		select {
		case <-bStarted:
			return true
		default:
			return false
		}
	})
	if len(a.openRepos.Peek()) != 1 || a.openBusy.Peek() != true || !a.restoring {
		t.Fatalf("restore not midway: open=%v busy=%v restoring=%v",
			a.openRepos.Peek(), a.openBusy.Peek(), a.restoring)
	}
	if saved != 0 {
		t.Fatalf("partial restore queue was written to config %d time(s)", saved)
	}
	if !slices.Equal(a.cfg.OpenRepos, []string{rrA.Root, rrB.Root}) || a.cfg.LastRepo != rrB.Root {
		t.Fatalf("mid-restore config was clobbered: openRepos=%v lastRepo=%q", a.cfg.OpenRepos, a.cfg.LastRepo)
	}
	close(releaseB)
	q.waitFor(t, "restore finish", func() bool {
		return !a.restoring && !a.openBusy.Peek() && a.repoPath.Peek() == rrB.Root
	})
	if !slices.Equal(a.cfg.OpenRepos, []string{rrA.Root, rrB.Root}) || a.cfg.LastRepo != rrB.Root {
		t.Fatalf("completed restore config = open %v last %q", a.cfg.OpenRepos, a.cfg.LastRepo)
	}
	if got := a.recentRepos.Peek(); len(got) != 2 || got[0] != rrB.Root || got[1] != rrA.Root {
		t.Fatalf("recent after restore = %v, want active target first", got)
	}
	if saved == 0 {
		t.Fatal("restore completion was never persisted")
	}
}

func TestRestoreRepairableTargetKeepsLastRepo(t *testing.T) {
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	cfg := appTestConfig()
	cfg.OpenRepos = []string{rrA.Root, rrB.Root}
	cfg.RecentRepos = []string{rrA.Root, rrB.Root}
	cfg.LastRepo = rrB.Root
	a, _, q := newAppTestEnv(t, cfg)
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		if filepath.Clean(path) == rrB.Root {
			return RepoInfo{}, &GitError{Kind: ErrGitMissing, Op: "version", ExitCode: -1, Stderr: "not found"}
		}
		return fakeRepo(path), nil
	}
	a.startRestoreTabs(cfg.OpenRepos, cfg.LastRepo)
	q.waitFor(t, "repairable target failure handled", func() bool {
		return !a.restoring && !a.openBusy.Peek() && a.repoPath.Peek() == rrA.Root
	})
	if a.cfg.LastRepo != rrB.Root {
		t.Fatalf("repairable target lost LastRepo: %q, want %q", a.cfg.LastRepo, rrB.Root)
	}
	if got := a.cfg.OpenRepos; len(got) != 1 || got[0] != rrA.Root {
		t.Fatalf("OpenRepos after repairable target failure = %v", got)
	}
	if !slices.Equal(a.recentRepos.Peek(), []string{rrA.Root, rrB.Root}) {
		t.Fatalf("repairable failure lost recents: %v", a.recentRepos.Peek())
	}
	if !a.errorDialogOpen.Peek() {
		t.Fatal("ErrGitMissing target did not open its repair modal")
	}
}

func TestRestoreInvalidTargetClearsLastRepo(t *testing.T) {
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	cfg := appTestConfig()
	cfg.OpenRepos = []string{rrA.Root, rrB.Root}
	cfg.RecentRepos = []string{rrA.Root, rrB.Root}
	cfg.LastRepo = rrB.Root
	a, _, q := newAppTestEnv(t, cfg)
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		if filepath.Clean(path) == rrB.Root {
			return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "not a repository"}
		}
		return fakeRepo(path), nil
	}
	a.startRestoreTabs(cfg.OpenRepos, cfg.LastRepo)
	q.waitFor(t, "invalid target removed", func() bool {
		return !a.restoring && !a.openBusy.Peek() && a.repoPath.Peek() == rrA.Root
	})
	if a.cfg.LastRepo != "" {
		t.Fatalf("invalid target LastRepo = %q, want empty", a.cfg.LastRepo)
	}
	if got := a.cfg.OpenRepos; len(got) != 1 || got[0] != rrA.Root {
		t.Fatalf("OpenRepos after invalid target = %v", got)
	}
	if !slices.Equal(a.recentRepos.Peek(), []string{rrA.Root}) {
		t.Fatalf("invalid target stayed in recents: %v", a.recentRepos.Peek())
	}
	if s := a.lastNotice.Peek(); !strings.Contains(s, "不是 Git 工作区") {
		t.Fatalf("invalid target notice = %q", s)
	}
}

func TestRestoreTargetClosedByUserIsNotResurrected(t *testing.T) {
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	cfg := appTestConfig()
	cfg.OpenRepos = []string{rrA.Root, rrB.Root}
	cfg.RecentRepos = []string{rrA.Root, rrB.Root}
	cfg.LastRepo = rrA.Root
	a, _, q := newAppTestEnv(t, cfg)
	bStarted := make(chan struct{})
	releaseB := make(chan struct{})
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		if filepath.Clean(path) == rrB.Root {
			close(bStarted)
			<-releaseB
		}
		return fakeRepo(path), nil
	}
	a.startRestoreTabs(cfg.OpenRepos, cfg.LastRepo)
	q.waitFor(t, "B restore began while A is visible", func() bool {
		select {
		case <-bStarted:
			return true
		default:
			return false
		}
	})
	if a.repoPath.Peek() != rrA.Root {
		t.Fatalf("active during restore = %q, want A", a.repoPath.Peek())
	}
	if !a.closeRepo(rrA.Root) {
		t.Fatal("closing the restored lastRepo tab during restore failed")
	}
	if a.restoreTarget != "" || a.cfg.LastRepo != "" {
		t.Fatalf("closed restore target was not cleared: target=%q lastRepo=%q",
			a.restoreTarget, a.cfg.LastRepo)
	}
	close(releaseB)
	q.waitFor(t, "restore completed after user closed A", func() bool {
		return !a.restoring && !a.openBusy.Peek() && a.repoPath.Peek() == rrB.Root
	})
	if _, ok := a.tabs[rrA.Root]; ok {
		t.Fatal("closed A came back to the tab set")
	}
	if got := a.cfg.OpenRepos; len(got) != 1 || got[0] != rrB.Root {
		t.Fatalf("OpenRepos after closing target A = %v", got)
	}
	if a.cfg.LastRepo != rrB.Root {
		t.Fatalf("LastRepo after closing target A and finishing B = %q, want %q", a.cfg.LastRepo, rrB.Root)
	}
	// Closing the remaining tab outside restore leaves an empty saved session.
	if !a.closeRepo(rrB.Root) {
		t.Fatal("close B failed")
	}
	if a.repoPath.Peek() != "" || len(a.cfg.OpenRepos) != 0 || a.cfg.LastRepo != "" {
		t.Fatalf("after closing all tabs: path=%q open=%v lastRepo=%q",
			a.repoPath.Peek(), a.cfg.OpenRepos, a.cfg.LastRepo)
	}
}

func TestRestoreTargetClosedThenShutdownDoesNotResurrect(t *testing.T) {
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	cfg := appTestConfig()
	cfg.OpenRepos = []string{rrA.Root, rrB.Root}
	cfg.RecentRepos = []string{rrA.Root, rrB.Root}
	cfg.LastRepo = rrA.Root
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	saver := newConfigSaver(cfgPath, cfg, 10*time.Millisecond, saveConfigAtomic)
	clock := &fakeSchedulerClock{now: time.Unix(1_000_000, 0)}
	a := newApp(cfg, saver, newGitRunner(), nil, clock)
	q := &testPostQueue{}
	a.postFn = q.post
	bStarted := make(chan struct{})
	releaseB := make(chan struct{})
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		if filepath.Clean(path) == rrB.Root {
			close(bStarted)
			<-releaseB
		}
		return fakeRepo(path), nil
	}
	a.startRestoreTabs(cfg.OpenRepos, cfg.LastRepo)
	q.waitFor(t, "B in flight while A visible", func() bool {
		select {
		case <-bStarted:
			return true
		default:
			return false
		}
	})
	if !a.closeRepo(rrA.Root) {
		t.Fatal("close A during restore failed")
	}
	// Persist synchronously at close. Exiting immediately must not fall back
	// to the pre-restore config that still names A.
	a.shutdown()
	got, notice := loadConfigAt(cfgPath, defaultConfigNowForTest())
	if notice != configNoticeNone {
		t.Fatalf("reloaded config notice = %v", notice)
	}
	if slices.Contains(got.OpenRepos, rrA.Root) {
		t.Fatalf("closed A resurrected in OpenRepos after shutdown: %v", got.OpenRepos)
	}
	if len(got.OpenRepos) != 1 || got.OpenRepos[0] != rrB.Root {
		t.Fatalf("pending B not retained in OpenRepos after shutdown: %v", got.OpenRepos)
	}
	if got.LastRepo == rrA.Root {
		t.Fatalf("closed A resurrected as LastRepo after shutdown: %q", got.LastRepo)
	}
	if got.LastRepo != "" {
		t.Fatalf("LastRepo after closing target with B still pending = %q, want empty", got.LastRepo)
	}
	close(releaseB)
	q.drain()
}

func TestOpenReposRuntimeLimit(t *testing.T) {
	a, _, _, _ := tabTestApp(t, nil, nil)
	dir := t.TempDir()
	for i := 0; i < 20; i++ {
		a.acceptRepo(fakeRepo(filepath.Join(dir, fmt.Sprintf("repo-%02d", i))))
	}
	if len(a.openRepos.Peek()) != 20 {
		t.Fatalf("openRepos before limit = %d", len(a.openRepos.Peek()))
	}
	extra := fakeRepo(filepath.Join(dir, "repo-20"))
	a.acceptRepo(extra)
	if len(a.openRepos.Peek()) != 20 {
		t.Fatalf("runtime allowed more than 20 tabs: %d", len(a.openRepos.Peek()))
	}
	if _, ok := a.tabs[extra.Root]; ok {
		t.Fatal("21st repository was registered despite the limit")
	}
	if a.repoPath.Peek() == extra.Root {
		t.Fatal("21st repository became active")
	}
	if s := a.lastNotice.Peek(); !strings.Contains(s, "20") || !strings.Contains(s, "关闭") {
		t.Fatalf("limit notice = %q", s)
	}
}

func TestTabSidebarCollapsedStateIsPerTab(t *testing.T) {
	a, _, rrA, rrB := tabTestApp(t, nil, nil)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	if a.repoPath.Peek() != rrB.Root {
		t.Fatalf("active after accepts = %q, want B", a.repoPath.Peek())
	}
	a.sidebarCollapsed.Set(map[string]bool{"remote": true})
	a.activateTab(rrA.Root)
	if len(a.sidebarCollapsed.Peek()) != 0 {
		t.Fatalf("B's collapsed state leaked into A: %v", a.sidebarCollapsed.Peek())
	}
	a.sidebarCollapsed.Set(map[string]bool{"branch": true, "gb:feature": true})
	a.activateTab(rrB.Root)
	if !a.sidebarCollapsed.Peek()["remote"] || len(a.sidebarCollapsed.Peek()) != 1 {
		t.Fatalf("B's collapsed state not restored: %v", a.sidebarCollapsed.Peek())
	}
	a.activateTab(rrA.Root)
	if !a.sidebarCollapsed.Peek()["branch"] || !a.sidebarCollapsed.Peek()["gb:feature"] ||
		a.sidebarCollapsed.Peek()["remote"] {
		t.Fatalf("A's collapsed state not restored: %v", a.sidebarCollapsed.Peek())
	}
	a.toggleSidebarGroup("branch")
	if a.sidebarCollapsed.Peek()["branch"] {
		t.Fatal("toggle did not expand A's branch group")
	}
	a.activateTab(rrB.Root)
	a.activateTab(rrA.Root)
	if a.sidebarCollapsed.Peek()["branch"] {
		t.Fatal("A's toggle was not saved for this tab")
	}
	if !a.closeRepo(rrB.Root) {
		t.Fatal("close B failed")
	}
	a.acceptRepo(rrB)
	if len(a.sidebarCollapsed.Peek()) != 0 {
		t.Fatalf("a closed-and-reopened tab inherited its old collapsed map: %v", a.sidebarCollapsed.Peek())
	}
}

func TestTabWorkcopyFilterAndViewStateIsPerTab(t *testing.T) {
	a, _, rrA, rrB := tabTestApp(t, nil, nil)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	if a.repoPath.Peek() != rrB.Root {
		t.Fatalf("active after accepts = %q, want B", a.repoPath.Peek())
	}
	a.workcopyFilter.Set(workcopyFilterStaged)
	a.workcopySort.Set(workcopySortStatus)
	a.workcopyViewMode.Set(workcopyViewFlat)
	a.workcopyQuery.Set("src")
	a.workcopyCollapsed.Set(map[string]bool{"d:0:src": true})
	a.activateTab(rrA.Root)
	if a.workcopyFilter.Peek() != workcopyFilterAll || a.workcopySort.Peek() != workcopySortPath ||
		a.workcopyViewMode.Peek() != workcopyViewTree || a.workcopyQuery.Peek() != "" ||
		len(a.workcopyCollapsed.Peek()) != 0 {
		t.Fatalf("B workcopy state leaked into A: filter=%q sort=%q view=%q query=%q collapsed=%v",
			a.workcopyFilter.Peek(), a.workcopySort.Peek(), a.workcopyViewMode.Peek(),
			a.workcopyQuery.Peek(), a.workcopyCollapsed.Peek())
	}
	a.workcopyFilter.Set(workcopyFilterConflict)
	a.workcopySort.Set(workcopySortStatus)
	a.workcopyViewMode.Set(workcopyViewFlat)
	a.workcopyQuery.Set("app")
	a.workcopyCollapsed.Set(map[string]bool{"d:1:docs": true})
	a.activateTab(rrB.Root)
	if a.workcopyFilter.Peek() != workcopyFilterStaged || a.workcopySort.Peek() != workcopySortStatus ||
		a.workcopyViewMode.Peek() != workcopyViewFlat || a.workcopyQuery.Peek() != "src" ||
		!a.workcopyCollapsed.Peek()["d:0:src"] {
		t.Fatalf("B workcopy state not restored: filter=%q sort=%q view=%q query=%q collapsed=%v",
			a.workcopyFilter.Peek(), a.workcopySort.Peek(), a.workcopyViewMode.Peek(),
			a.workcopyQuery.Peek(), a.workcopyCollapsed.Peek())
	}
	a.workcopyCollapsed.Set(map[string]bool{"d:0:src": false})
	a.activateTab(rrA.Root)
	if a.workcopyFilter.Peek() != workcopyFilterConflict || a.workcopySort.Peek() != workcopySortStatus ||
		a.workcopyViewMode.Peek() != workcopyViewFlat || a.workcopyQuery.Peek() != "app" ||
		!a.workcopyCollapsed.Peek()["d:1:docs"] || a.workcopyCollapsed.Peek()["d:0:src"] {
		t.Fatalf("A workcopy state not restored: filter=%q sort=%q view=%q query=%q collapsed=%v",
			a.workcopyFilter.Peek(), a.workcopySort.Peek(), a.workcopyViewMode.Peek(),
			a.workcopyQuery.Peek(), a.workcopyCollapsed.Peek())
	}
	a.activateTab(rrB.Root)
	if a.workcopyCollapsed.Peek()["d:0:src"] || a.workcopyFilter.Peek() != workcopyFilterStaged {
		t.Fatalf("B workcopy state was mutated after switching away: %v filter=%q",
			a.workcopyCollapsed.Peek(), a.workcopyFilter.Peek())
	}
}

func TestMapsEqualDistinguishesFalseKeys(t *testing.T) {
	if mapsEqual(map[string]bool{"branch": false}, map[string]bool{"remote": false}) {
		t.Fatal("mapsEqual treated different false-valued keys as equal")
	}
	if !mapsEqual(map[string]bool{"branch": true}, map[string]bool{"branch": true}) {
		t.Fatal("mapsEqual rejected identical maps")
	}
}

func waitTabTest(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 20000; i++ {
		if cond() {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestToolbarAvailabilityAfterHookWiring(t *testing.T) {
	rr := fakeRepo("/repo/state")
	head := Meta{Repo: rr, Branch: BranchInfo{Name: "main", HasHead: true, Upstream: "origin/main"},
		Changes: []Change{{Group: GroupUnstaged, Status: 'M', Path: "x", Key: "u\x00x"}}}
	st := topActionState(head, false, false)
	if !st.Commit.Enabled || !st.Merge.Enabled || !st.Stash.Enabled || !st.Tag.Enabled ||
		!st.GitFlow.Enabled || !st.Discard.Enabled || !st.Terminal.Enabled || !st.Explorer.Enabled {
		t.Fatalf("head repo toolbar availability = %+v", st)
	}
	noHooks := applyToolbarHooks(st, toolbarHooksReady{})
	for name, got := range map[string]actionAvail{
		"pull": noHooks.Pull, "push": noHooks.Push, "fetch": noHooks.Fetch,
		"merge": noHooks.Merge, "stash": noHooks.Stash, "discard": noHooks.Discard,
		"tag": noHooks.Tag, "remote": noHooks.Remote, "flow": noHooks.GitFlow,
		"settings": noHooks.Settings, "terminal": noHooks.Terminal,
	} {
		if got.Enabled || got.Reason == "" {
			t.Errorf("%s without hook = %+v, want disabled with a reason", name, got)
		}
	}
	ready := toolbarHooksReady{Pull: true, Push: true, Fetch: true, Merge: true, Stash: true,
		Discard: true, Tag: true, Remote: true, GitFlow: true, Settings: true, Terminal: true}
	wired := applyToolbarHooks(st, ready)
	if !wired.Pull.Enabled || !wired.Merge.Enabled || !wired.Settings.Enabled || !wired.Terminal.Enabled {
		t.Fatalf("wired toolbar still disabled: %+v", wired)
	}
	empty := applyToolbarHooks(topActionState(Meta{}, false, false), ready)
	if empty.Commit.Enabled || empty.Pull.Enabled || empty.Merge.Enabled {
		t.Fatalf("empty-repo toolbar has an action: %+v", empty)
	}
	busy := topActionState(head, true, false)
	if busy.Merge.Enabled || busy.Stash.Enabled || busy.Tag.Enabled || busy.Discard.Enabled ||
		busy.Fetch.Enabled || busy.Pull.Enabled || busy.Push.Enabled {
		t.Fatalf("busy did not disable writes: %+v", busy)
	}
	if !busy.Commit.Enabled || !busy.Refresh.Enabled || !busy.Settings.Enabled || !busy.Remote.Enabled {
		t.Fatalf("busy disabled a non-write action: %+v", busy)
	}
	detached := head
	detached.Branch.Detached = true
	detached.Branch.Upstream = ""
	st = topActionState(detached, false, false)
	if !st.Pull.Enabled || st.Push.Enabled || !st.Merge.Enabled || !st.Fetch.Enabled {
		t.Fatalf("detached toolbar state = %+v", st)
	}
	unborn := Meta{Repo: rr, Branch: BranchInfo{Name: "main"}}
	st = topActionState(unborn, false, false)
	if st.Merge.Enabled || st.Stash.Enabled || st.Tag.Enabled || st.GitFlow.Enabled || !st.Fetch.Enabled {
		t.Fatalf("unborn toolbar state = %+v", st)
	}
	if st.Merge.Reason != "先完成首次提交" {
		t.Fatalf("unborn merge reason = %q", st.Merge.Reason)
	}
}

func TestSourceTreeShellAndWorkspaceOrder(t *testing.T) {
	stubParityDialogs(t)
	a, _ := newShellFixture(t, shellTestMeta())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	texts := tt.Texts()
	order := []string{
		"文件(F)", "编辑(E)", "查看(V)", "仓库(R)", "操作(A)", "工具(T)", "帮助(H)",
		"提交", "拉取", "推送", "获取", "分支", "合并", "贮藏", "丢弃", "标签",
		"Git工作流", "远端", "命令行模式", "资源管理器", "设置",
		"WORKSPACE", "文件状态", "History", "Search", "分支", "标签", "远程", "贮藏",
	}
	last := -1
	for _, want := range order {
		found := -1
		for i, text := range texts {
			if text == want && i > last {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("text %q missing or out of order after index %d: %q", want, last, texts)
		}
		last = found
	}
	// The refresh action lives in the View menu; opening it must show real items.
	if err := tt.Click("查看(V)"); err != nil {
		t.Fatalf("open View menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("文件状态") || !tt.HasText("History") || !tt.HasText("Search") || !tt.HasText("刷新") {
		t.Fatalf("View menu did not show its items: %q", tt.Texts())
	}
}

func TestWorkspaceShortcutsCtrl1To3(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if a.sidebarPick.Peek() != "search" {
		t.Fatalf("Ctrl/Cmd+3 pick = %q", a.sidebarPick.Peek())
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("Ctrl/Cmd+1 pick = %q", a.sidebarPick.Peek())
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.sidebarPick.Peek() != "history" || a.historyRef.Peek() != "" || !a.historyAllBranches.Peek() {
		t.Fatalf("Ctrl/Cmd+2 pick=%q ref=%q all=%v", a.sidebarPick.Peek(), a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
	// With no repository Ctrl+3 does not navigate.
	a.repoPath.Set("")
	a.repoGen.Set(0)
	a.sidebarPick.Set("working")
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("Ctrl/Cmd+3 with no repo changed pick to %q", a.sidebarPick.Peek())
	}
}

func TestDisabledMenusExplainReasonsAndCloneEntry(t *testing.T) {
	oldDialogs, oldTerminal := parityDialogs, openTerminalRepo
	parityDialogs = parityDialogHooks{}
	openTerminalRepo = nil
	t.Cleanup(func() { parityDialogs, openTerminalRepo = oldDialogs, oldTerminal })
	a, _ := newShellFixture(t, shellTestMeta())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	if err := tt.Click("操作(A)"); err != nil {
		t.Fatalf("open operations menu: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"获取…（获取对话框尚未接入）", "拉取…（拉取对话框尚未接入）", "推送…（推送对话框尚未接入）",
	} {
		if !tt.HasText(want) {
			t.Fatalf("disabled operations menu item lacks reason %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("文件(F)"); err != nil {
		t.Fatalf("open file menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("克隆 / 新建…（克隆对话框尚未接入）") {
		t.Fatalf("clone entry missing its disabled reason: %q", tt.Texts())
	}
}

func TestRepoTabBarOverflowArrowsScroll(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	dir := t.TempDir()
	paths := make([]string, 24)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("tab-%02d-with-a-very-long-repository-name", i))
	}
	a.openRepos.Set(paths)
	a.repoPath.Set(paths[0])
	a.repoInfo.Set(fakeRepo(paths[0]))
	tt := ui.NewTester(a.view, 900, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "tabs laid out with overflow", func() bool { return a.repoTabScroll.MaxX() > 1 })
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	info, ok := tt.AccessByRole(ui.RoleButton, "向右滚动页签")
	if !ok || info.Bounds.W <= 0 {
		t.Fatalf("right scroll arrow missing when tabs overflow: %q", tt.Texts())
	}
	if err := tt.Click("向右滚动页签"); err != nil {
		t.Fatalf("click right scroll arrow: %v", err)
	}
	waitTesterUntil(t, tt, "tabs scrolled right", func() bool { return a.repoTabScroll.X() > 0 })
	x := a.repoTabScroll.X()
	if err := tt.Click("向左滚动页签"); err != nil {
		t.Fatalf("click left scroll arrow: %v", err)
	}
	waitTesterUntil(t, tt, "tabs scrolled left", func() bool { return a.repoTabScroll.X() < x })
}

func TestSelectableTextCanBeCopiedFromEditMenu(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" })
	rect, ok := tt.Find("WORKSPACE")
	if !ok || rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("WORKSPACE label rect = %+v ok=%v", rect, ok)
	}
	tt.Drag(ui.Point{X: rect.X + 2, Y: rect.Y + rect.H/2},
		ui.Point{X: rect.X + rect.W - 2, Y: rect.Y + rect.H/2})
	tt.Frame()
	if err := tt.Click("编辑(E)"); err != nil {
		t.Fatalf("open Edit menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("复制") || tt.HasText("复制（没有选中的文本）") {
		t.Fatalf("Copy item not enabled for the selected text: %q", tt.Texts())
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click Copy: %v", err)
	}
	if got := tt.Clipboard(); !strings.Contains(got, "WORKSPACE") {
		t.Fatalf("clipboard after Edit → Copy = %q", got)
	}
}
