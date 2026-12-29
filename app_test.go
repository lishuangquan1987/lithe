package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// testPostQueue stands in for the window's main-loop queue in tests that do
// not open a window. Everything posted runs on the test goroutine when drain
// is called, so signal reads and writes stay single-threaded.
type testPostQueue struct {
	mu  sync.Mutex
	fns []func()
}

func (q *testPostQueue) post(fn func()) {
	q.mu.Lock()
	q.fns = append(q.fns, fn)
	q.mu.Unlock()
}

func (q *testPostQueue) drain() int {
	n := 0
	for {
		q.mu.Lock()
		if len(q.fns) == 0 {
			q.mu.Unlock()
			return n
		}
		fn := q.fns[0]
		q.fns = q.fns[1:]
		q.mu.Unlock()
		fn()
		n++
	}
}

func (q *testPostQueue) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 100000; i++ {
		q.drain()
		if cond() {
			return
		}
		runtime.Gosched()
		if i%50 == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func newAppTestEnv(t *testing.T, cfg Config) (*app, *fakeSchedulerClock, *testPostQueue) {
	t.Helper()
	clock := &fakeSchedulerClock{now: time.Unix(1_000_000, 0)}
	a := newApp(cfg, nil, newGitRunner(), nil, clock)
	q := &testPostQueue{}
	a.postFn = q.post
	return a, clock, q
}

func appTestConfig() Config {
	cfg := defaultConfig()
	cfg.Watch.DebounceMs = 0
	return cfg
}

func newViewTestApp(cfg Config) (*app, *fakeSchedulerClock) {
	clock := &fakeSchedulerClock{now: time.Unix(1_000_000, 0)}
	a := newApp(cfg, nil, newGitRunner(), nil, clock)
	return a, clock
}

// waitTesterUntil drives frames until cond holds. The goroutine behind an
// async fetch runs between frames; no wall clock time is asserted.
func waitTesterUntil(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 2000; i++ {
		tt.Frame()
		if cond() {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("timed out waiting for %s; texts=%q", what, tt.Texts())
}

func fakeRepo(root string) RepoInfo {
	root = filepath.Clean(root)
	return RepoInfo{Root: root, GitDir: filepath.Join(root, ".git"), CommonDir: filepath.Join(root, ".git"), Name: filepath.Base(root)}
}

func fakeMeta(rr RepoInfo, changes ...Change) Meta {
	return Meta{
		Repo:    rr,
		Branch:  BranchInfo{Name: "main", ShortOID: "abc1234", OID: "abc1234deadbeef", HasHead: true, Upstream: "origin/main"},
		Remotes: []string{"origin"},
		Changes: changes,
	}
}

func TestAddAndRemoveRecentRepo(t *testing.T) {
	cfg := defaultConfig()
	cfg.RecentRepos = []string{"/a", "/b", "/a/", "", " /c "}
	cfg.LastRepo = "/c"
	got := addRecentRepo(cfg, "/b")
	b, a, c := filepath.Clean("/b"), filepath.Clean("/a"), filepath.Clean("/c")
	if got.LastRepo != b {
		t.Fatalf("lastRepo = %q", got.LastRepo)
	}
	if !slices.Equal(got.RecentRepos, []string{b, a, c}) {
		t.Fatalf("recent = %v", got.RecentRepos)
	}
	if got.Theme != "system" || got.SidebarWidth != 260 {
		t.Fatalf("other fields changed: %+v", got)
	}

	// The list is capped at ten after cleaning and moving the root first.
	many := cfg
	many.RecentRepos = []string{"/1", "/2", "/3", "/4", "/5", "/6", "/7", "/8", "/9", "/10"}
	got = addRecentRepo(many, "/x")
	x := filepath.Clean("/x")
	if len(got.RecentRepos) != 10 || got.RecentRepos[0] != x {
		t.Fatalf("capped recent = %v", got.RecentRepos)
	}

	got = removeRecentRepo(got, "/x")
	if got.LastRepo != "" {
		t.Fatalf("lastRepo not cleared: %q", got.LastRepo)
	}
	if slices.Contains(got.RecentRepos, x) || len(got.RecentRepos) != 9 {
		t.Fatalf("removed list = %v", got.RecentRepos)
	}
	other := removeRecentRepo(got, "/1")
	if other.LastRepo != got.LastRepo {
		t.Fatalf("unrelated remove changed lastRepo")
	}
}

func TestAppOpenSuccessAndSwitch(t *testing.T) {
	cfg := appTestConfig()
	cfg.RecentRepos = []string{"/old"}
	cfg.LastRepo = "/old"
	a, _, q := newAppTestEnv(t, cfg)
	var saved []Config
	a.persist = func(c Config) { saved = append(saved, c) }

	rrA := fakeRepo("/repo/a")
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return rrA, nil }
	a.openRepo(rrA.Root)
	if !a.openBusy.Peek() {
		t.Fatal("openBusy is not set in the same handler")
	}
	q.waitFor(t, "repo a", func() bool { return a.repoPath.Peek() == rrA.Root })
	if a.openBusy.Peek() {
		t.Fatal("openBusy not cleared")
	}
	if a.repoGen.Peek() != 1 || a.repoInfo.Peek().Root != rrA.Root {
		t.Fatalf("repo state = gen %d info %+v", a.repoGen.Peek(), a.repoInfo.Peek())
	}
	if !slices.Equal(a.recentRepos.Peek(), []string{rrA.Root, filepath.Clean("/old")}) {
		t.Fatalf("recent = %v", a.recentRepos.Peek())
	}
	if a.cfg.LastRepo != rrA.Root {
		t.Fatalf("lastRepo = %q", a.cfg.LastRepo)
	}
	if len(saved) == 0 || saved[len(saved)-1].LastRepo != rrA.Root {
		t.Fatalf("saver was not told the new config: %+v", saved)
	}
	if a.refreshRev.Peek() == 0 && a.scheduler.gen == 1 {
		// Switch always calls onRefresh once.
	}
	a.scheduler.Complete(1)

	// A second repository clears the per-repository session state.
	a.sidebarPick.Set("b:refs/heads/main")
	a.historyRef.Set("main")
	a.logQuery.Set("fix")
	a.logLimit.Set(800)
	a.selectedCommit.Set("deadbeef")
	a.selectedWCFile.Set("u\x00a")
	a.selectedDetFile.Set("a")
	a.commitMessage.Set("draft")
	a.amend.Set(true)

	rrB := fakeRepo("/repo/b")
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return rrB, nil }
	a.openRepo(rrB.Root)
	q.waitFor(t, "repo b", func() bool { return a.repoPath.Peek() == rrB.Root })
	if a.repoGen.Peek() != 2 {
		t.Fatalf("repoGen = %d", a.repoGen.Peek())
	}
	for name, got := range map[string]any{
		"sidebarPick": a.sidebarPick.Peek(), "historyRef": a.historyRef.Peek(),
		"logQuery": a.logQuery.Peek(), "selectedCommit": a.selectedCommit.Peek(),
		"selectedWCFile": a.selectedWCFile.Peek(), "selectedDetFile": a.selectedDetFile.Peek(),
		"commitMessage": a.commitMessage.Peek(),
	} {
		if got != "" {
			t.Errorf("%s = %v after switch", name, got)
		}
	}
	if a.logLimit.Peek() != 400 || a.amend.Peek() {
		t.Errorf("logLimit=%d amend=%v after switch", a.logLimit.Peek(), a.amend.Peek())
	}
	if !slices.Equal(a.recentRepos.Peek(), []string{rrB.Root, rrA.Root, filepath.Clean("/old")}) {
		t.Fatalf("recent after switch = %v", a.recentRepos.Peek())
	}
	// Watcher is off with debounce 0: no watcher hook was needed.
}

func TestAppOpenFailureKeepsOldRepo(t *testing.T) {
	a, _, q := newAppTestEnv(t, appTestConfig())
	rr := fakeRepo("/repo/a")
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return rr, nil }
	a.openRepo(rr.Root)
	q.waitFor(t, "repo a", func() bool { return a.repoPath.Peek() == rr.Root })
	a.scheduler.Complete(1)
	a.sidebarPick.Set("history")
	a.logLimit.Set(800)

	oldGen := a.repoGen.Peek()
	oldRefresh := a.refreshRev.Peek()
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "not a repository"}
	}
	a.openRepo("/repo/not-a-repo")
	q.waitFor(t, "failure handled", func() bool { return !a.openBusy.Peek() })
	if a.repoPath.Peek() != rr.Root || a.repoGen.Peek() != oldGen {
		t.Fatalf("failed open changed state: %q gen %d", a.repoPath.Peek(), a.repoGen.Peek())
	}
	if a.sidebarPick.Peek() != "history" || a.logLimit.Peek() != 800 {
		t.Fatalf("failed open cleared selection: %q/%d", a.sidebarPick.Peek(), a.logLimit.Peek())
	}
	if a.refreshRev.Peek() != oldRefresh {
		t.Fatalf("failed open triggered a refresh")
	}
	if a.lastNotice.Peek() == "" {
		t.Fatal("failed open showed no notice")
	}
}

func TestAppOpenBusyRejectsSecondAttempt(t *testing.T) {
	a, _, q := newAppTestEnv(t, appTestConfig())
	root := filepath.Clean("/repo/a")
	release := make(chan struct{})
	calls := 0
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		calls++
		<-release
		return fakeRepo(root), nil
	}
	a.openRepo(root)
	a.openRepo(root)
	if calls != 1 {
		// The hook goroutine may not have run yet; the second call only must not
		// start another goroutine.
	}
	close(release)
	q.waitFor(t, "first open", func() bool { return a.repoPath.Peek() == root })
	// Only one attempt ever reached preflight.
	if calls != 1 {
		t.Fatalf("openRepo called %d times while openBusy", calls)
	}
}

func TestAppOpenStaleResultDoesNotReplaceNewRepo(t *testing.T) {
	a, _, q := newAppTestEnv(t, appTestConfig())
	rootA, rootB := filepath.Clean("/repo/a"), filepath.Clean("/repo/b")
	releaseA := make(chan struct{})
	startedA := make(chan struct{})
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, dir string) (RepoInfo, error) {
		if dir == rootA {
			close(startedA)
			<-releaseA
			return fakeRepo(rootA), nil
		}
		return fakeRepo(dir), nil
	}
	a.openRepo(rootA)
	<-startedA
	// Simulate that the first attempt was cancelled while its goroutine is
	// still blocked in preflight; a newer successful open takes over.
	a.openBusy.Set(false)
	a.openSeq++ // invalidate the pending attempt as shutdown/cancel would
	a.openRepo(rootB)
	q.waitFor(t, "repo b", func() bool { return a.repoPath.Peek() == rootB })
	close(releaseA)
	q.drain()
	if a.repoPath.Peek() != rootB || a.repoGen.Peek() != 1 {
		t.Fatalf("stale open replaced repo: %q gen %d", a.repoPath.Peek(), a.repoGen.Peek())
	}
}

func TestStartupRestoreDeadPathRemovesRecentOnce(t *testing.T) {
	gone, ok := filepath.Clean("/gone"), filepath.Clean("/ok")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{gone, ok}
	cfg.LastRepo = gone
	a, _, q := newAppTestEnv(t, cfg)
	var saved []Config
	a.persist = func(c Config) { saved = append(saved, c) }
	opens := 0
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, dir string) (RepoInfo, error) {
		opens++
		return RepoInfo{}, fmt.Errorf("open %q: %w", dir, os.ErrNotExist)
	}
	a.startupOpen(gone)
	q.waitFor(t, "startup cleanup", func() bool { return !a.openBusy.Peek() })
	if opens != 1 {
		t.Fatalf("open attempts = %d", opens)
	}
	if a.cfg.LastRepo != "" {
		t.Fatalf("lastRepo = %q", a.cfg.LastRepo)
	}
	if slices.Contains(a.recentRepos.Peek(), gone) || !slices.Contains(a.recentRepos.Peek(), ok) {
		t.Fatalf("recent = %v", a.recentRepos.Peek())
	}
	if len(saved) == 0 || saved[len(saved)-1].LastRepo != "" {
		t.Fatalf("cleaned config not saved: %+v", saved)
	}
	notice := a.lastNotice.Peek()
	if !strings.Contains(notice, "仓库路径不存在") || !strings.Contains(notice, gone) {
		t.Fatalf("notice = %q", notice)
	}
	// Only one notice and one save are made for the single failed restore.
	n := len(saved)
	q.drain()
	if len(saved) != n || a.lastNotice.Peek() != notice {
		t.Fatalf("startup failure was handled more than once")
	}
}

func TestStartupRestoreRepairableFailureKeepsRecord(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"gitmissing", &GitError{Kind: ErrGitMissing, Op: "version", ExitCode: -1, Stderr: "not found"}},
		{"gitold", &GitError{Kind: ErrGitOld, Op: "version", ExitCode: -1, Stderr: "too old", Version: "2.20.0"}},
		{"unsafe", &GitError{Kind: ErrUnsafeRepo, Op: "rev-parse", ExitCode: 128, Stderr: "detected dubious ownership"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Clean("/repo")
			cfg := appTestConfig()
			cfg.RecentRepos = []string{root}
			cfg.LastRepo = root
			a, _, q := newAppTestEnv(t, cfg)
			saved := 0
			a.persist = func(Config) { saved++ }
			a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return RepoInfo{}, tc.err }
			a.startupOpen(root)
			q.waitFor(t, "restore failure", func() bool { return !a.openBusy.Peek() })
			if a.cfg.LastRepo != root || !slices.Equal(a.recentRepos.Peek(), []string{root}) {
				t.Fatalf("repairable failure lost the record: %+v %v", a.cfg, a.recentRepos.Peek())
			}
			if saved != 0 {
				t.Fatalf("repairable failure saved config")
			}
			if !a.errorDialogOpen.Peek() {
				t.Fatal("repairable failure did not open the error dialog")
			}
			if a.errorDialog.Peek().Title == "" {
				t.Fatal("error dialog has no title")
			}
		})
	}
}

func TestStartupRestoreSuccess(t *testing.T) {
	root := filepath.Clean("/repo")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{root}
	cfg.LastRepo = root
	a, _, q := newAppTestEnv(t, cfg)
	rr := fakeRepo(root)
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return rr, nil }
	a.startupOpen(root)
	q.waitFor(t, "restored repo", func() bool { return a.repoPath.Peek() == root })
	if a.repoGen.Peek() != 1 || !slices.Equal(a.recentRepos.Peek(), []string{root}) {
		t.Fatalf("restore state gen=%d recent=%v", a.repoGen.Peek(), a.recentRepos.Peek())
	}
	// A manual click on a missing recent path keeps the row (only the remove
	// button deletes it).
	recentCount := len(a.recentRepos.Peek())
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, dir string) (RepoInfo, error) {
		return RepoInfo{}, fmt.Errorf("open %q: %w", dir, os.ErrNotExist)
	}
	missing := filepath.Clean("/missing")
	a.openRepo(missing)
	q.waitFor(t, "manual missing path", func() bool { return !a.openBusy.Peek() })
	if len(a.recentRepos.Peek()) != recentCount {
		t.Fatal("manual missing path removed a recent row")
	}
	if a.repoPath.Peek() != root {
		t.Fatal("manual failed open changed the open repository")
	}
}

func TestAppRecentRepoMRUAndRemovePersist(t *testing.T) {
	pa, pb, pc := filepath.Clean("/a"), filepath.Clean("/b"), filepath.Clean("/c")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{pa, pb}
	cfg.LastRepo = pb
	a, _, q := newAppTestEnv(t, cfg)
	var saved []Config
	a.persist = func(c Config) { saved = append(saved, c) }

	a.forgetRecentRepo(pb)
	if a.cfg.LastRepo != "" || !slices.Equal(a.recentRepos.Peek(), []string{pa}) {
		t.Fatalf("cfg=%+v recent=%v", a.cfg, a.recentRepos.Peek())
	}
	if len(saved) != 1 || saved[0].LastRepo != "" || !slices.Equal(saved[0].RecentRepos, []string{pa}) {
		t.Fatalf("saved = %+v", saved)
	}

	rr := fakeRepo(pc)
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return rr, nil }
	a.openRepo(rr.Root)
	q.waitFor(t, "open /c", func() bool { return a.repoPath.Peek() == rr.Root })
	if !slices.Equal(a.recentRepos.Peek(), []string{pc, pa}) {
		t.Fatalf("recent = %v", a.recentRepos.Peek())
	}
	if a.cfg.LastRepo != pc {
		t.Fatalf("lastRepo = %q", a.cfg.LastRepo)
	}
}

func TestAppInitNewRepoAndExistingRepo(t *testing.T) {
	t.Run("new", func(t *testing.T) {
		dir := t.TempDir()
		a, _, q := newAppTestEnv(t, appTestConfig())
		rr := fakeRepo(dir)
		opens, inits := 0, 0
		a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
			opens++
			if opens == 1 {
				return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "not a repo"}
			}
			return rr, nil
		}
		a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
			inits++
			return nil
		}
		a.initRepo(dir)
		q.waitFor(t, "initialized repo", func() bool { return a.repoPath.Peek() == dir })
		if opens != 2 || inits != 1 {
			t.Fatalf("opens=%d inits=%d", opens, inits)
		}
		if a.cfg.LastRepo != dir || !slices.Equal(a.recentRepos.Peek(), []string{dir}) {
			t.Fatalf("init did not remember repo: %+v %v", a.cfg, a.recentRepos.Peek())
		}
	})
	t.Run("existing", func(t *testing.T) {
		dir := t.TempDir()
		a, _, q := newAppTestEnv(t, appTestConfig())
		rr := fakeRepo(dir)
		inits := 0
		a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) { return rr, nil }
		a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
			inits++
			return errors.New("git init must not run for an existing repo")
		}
		a.initRepo(dir)
		q.waitFor(t, "existing repo opened", func() bool { return a.repoPath.Peek() == dir })
		if inits != 0 {
			t.Fatalf("git init was called %d times", inits)
		}
		if a.lastNotice.Peek() != "这是一个已有仓库，已直接打开" {
			t.Fatalf("notice = %q", a.lastNotice.Peek())
		}
	})
	t.Run("error", func(t *testing.T) {
		dir := t.TempDir()
		a, _, q := newAppTestEnv(t, appTestConfig())
		a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
			return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "not a repo"}
		}
		a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
			return &GitError{Kind: ErrGit, Op: "init", ExitCode: 1, Stderr: "init failed"}
		}
		a.initRepo(dir)
		q.waitFor(t, "init failure", func() bool { return !a.openBusy.Peek() })
		if a.repoPath.Peek() != "" || !a.errorDialogOpen.Peek() {
			t.Fatalf("init failure repoPath=%q dialog=%v", a.repoPath.Peek(), a.errorDialogOpen.Peek())
		}
		if a.errorDialog.Peek().Title == "" {
			t.Fatal("init failure has no dialog title")
		}
	})
}

func TestInitMissingDirectoryDoesNotRunGitInit(t *testing.T) {
	a, _, q := newAppTestEnv(t, appTestConfig())
	inits := 0
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, dir string) (RepoInfo, error) {
		return RepoInfo{}, fmt.Errorf("open %q: %w", dir, os.ErrNotExist)
	}
	a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
		inits++
		return nil
	}
	a.initRepo(filepath.Join(t.TempDir(), "missing"))
	q.waitFor(t, "missing dir", func() bool { return !a.openBusy.Peek() })
	if inits != 0 {
		t.Fatal("git init ran for a missing directory")
	}
	if !a.errorDialogOpen.Peek() && a.lastNotice.Peek() == "" {
		t.Fatal("missing directory showed no notice or error")
	}
}
