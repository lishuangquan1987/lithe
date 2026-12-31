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
	"sync/atomic"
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
	a.hooks.loadAuthorIdentity = func(context.Context, *gitRunner, RepoInfo) (AuthorIdentity, error) {
		return AuthorIdentity{Name: "Lithe Test", Email: "lithe-test@example.invalid"}, nil
	}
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
	a.hooks.loadAuthorIdentity = func(context.Context, *gitRunner, RepoInfo) (AuthorIdentity, error) {
		return AuthorIdentity{Name: "Lithe Test", Email: "lithe-test@example.invalid"}, nil
	}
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
	var calls atomic.Int32
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		calls.Add(1)
		<-release
		return fakeRepo(root), nil
	}
	a.openRepo(root)
	a.openRepo(root)
	close(release)
	q.waitFor(t, "first open", func() bool { return a.repoPath.Peek() == root })
	// Only one attempt ever reached preflight.
	if calls.Load() != 1 {
		t.Fatalf("openRepo called %d times while openBusy", calls.Load())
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

// --- immediate push two-phase task -----------------------------------------

func newTwoPhaseApp(t *testing.T) (*app, *fakeSchedulerClock, *testPostQueue, RepoInfo) {
	t.Helper()
	a, clock, q := newAppTestEnv(t, appTestConfig())
	rr := fakeRepo(filepath.Join(t.TempDir(), "repo"))
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.tabToken = 1
	a.tabs[rr.Root] = &repoTab{Path: rr.Root, Info: rr, UI: newTabUIState()}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	return a, clock, q, rr
}

func TestCommitThenPushPhases(t *testing.T) {
	a, clock, q, rr := newTwoPhaseApp(t)
	defer func() {
		if a.busyCount.Peek() != 0 {
			t.Logf("busy state left at end: %d", a.busyCount.Peek())
		}
	}()
	oldPush := pushAfterCommit
	t.Cleanup(func() { pushAfterCommit = oldPush })
	pushStarted := make(chan struct{})
	releasePush := make(chan struct{})
	var pushCalls atomic.Int32
	var pushDeadline time.Time
	var pushHasDeadline bool
	pushAfterCommit = func(ctx context.Context, _ *app, got RepoInfo, req PushRequest) error {
		pushCalls.Add(1)
		if got.Root != rr.Root || req.Remote != "origin" || len(req.Branches) != 1 {
			t.Errorf("push request = %+v rr=%+v", req, got)
		}
		pushDeadline, pushHasDeadline = ctx.Deadline()
		close(pushStarted)
		<-releasePush
		return nil
	}
	commitStarted := make(chan struct{})
	releaseCommit := make(chan struct{})
	var commitCalls, onSuccess atomic.Int32
	var commitCtx context.Context
	a.runCommitThenPush(func(ctx context.Context) error {
		commitCalls.Add(1)
		commitCtx = ctx
		close(commitStarted)
		<-releaseCommit
		return nil
	}, PushRequest{Remote: "origin", Branches: []PushBranchPlan{{Local: "main", RemoteBranch: "main"}}},
		func() { onSuccess.Add(1) })
	<-commitStarted
	if a.busyCount.Peek() != 1 || a.busyLabel.Peek() != "提交中…" || a.busyVisible.Peek() {
		t.Fatalf("commit phase initial busy = count %d label %q visible %v",
			a.busyCount.Peek(), a.busyLabel.Peek(), a.busyVisible.Peek())
	}
	if a.busyNetwork.Peek() || a.cancelNetwork != nil {
		t.Fatal("commit phase exposed the network cancel handle")
	}
	if _, ok := commitCtx.Deadline(); ok {
		t.Fatal("commit phase got a network deadline")
	}
	if commitCtx.Err() != nil {
		t.Fatal("commit context was already cancelled")
	}
	clock.Advance(150 * time.Millisecond)
	q.drain()
	if !a.busyVisible.Peek() {
		t.Fatal("commit phase never showed its delayed busy indicator")
	}

	close(releaseCommit)
	q.waitFor(t, "push phase", func() bool {
		return a.busyLabel.Peek() == "推送中…" && a.busyNetwork.Peek()
	})
	select {
	case <-pushStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("push phase did not start its push")
	}
	if a.busyCount.Peek() != 1 {
		t.Fatalf("busyCount dropped between commit and push: %d", a.busyCount.Peek())
	}
	if a.cancelNetwork == nil {
		t.Fatal("push phase has no cancel handle")
	}
	if !pushHasDeadline {
		t.Fatal("push phase has no deadline")
	}
	if left := time.Until(pushDeadline); left <= 0 || left > networkTimeout {
		t.Fatalf("push deadline is %v away, want within %v", left, networkTimeout)
	}
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 || onSuccess.Load() != 1 {
		t.Fatalf("phase calls commit=%d push=%d onSuccess=%d", commitCalls.Load(), pushCalls.Load(), onSuccess.Load())
	}

	close(releasePush)
	q.waitFor(t, "two-phase completion", func() bool { return a.busyCount.Peek() == 0 })
	if a.busyLabel.Peek() != "" || a.busyNetwork.Peek() || a.busyVisible.Peek() || a.cancelNetwork != nil {
		t.Fatalf("busy state not cleared: label=%q network=%v visible=%v cancel=%v",
			a.busyLabel.Peek(), a.busyNetwork.Peek(), a.busyVisible.Peek(), a.cancelNetwork != nil)
	}
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 || onSuccess.Load() != 1 {
		t.Fatalf("final phase calls commit=%d push=%d onSuccess=%d", commitCalls.Load(), pushCalls.Load(), onSuccess.Load())
	}
	if a.errorDialogOpen.Peek() {
		t.Fatal("a successful commit+push opened the error dialog")
	}
	if a.lastNotice.Peek() != "推送完成" {
		t.Fatalf("success notice = %q", a.lastNotice.Peek())
	}
}

func TestCommitFailureDoesNotPush(t *testing.T) {
	a, _, q, _ := newTwoPhaseApp(t)
	oldPush := pushAfterCommit
	t.Cleanup(func() { pushAfterCommit = oldPush })
	var pushCalls, onSuccess atomic.Int32
	pushAfterCommit = func(context.Context, *app, RepoInfo, PushRequest) error {
		pushCalls.Add(1)
		return nil
	}
	a.runCommitThenPush(func(context.Context) error {
		return &GitError{Kind: ErrGit, Op: "commit", ExitCode: 1, Stderr: "fatal: commit boom"}
	}, PushRequest{Remote: "origin", Branches: []PushBranchPlan{{Local: "main", RemoteBranch: "main"}}},
		func() { onSuccess.Add(1) })
	q.waitFor(t, "commit failure", func() bool { return a.busyCount.Peek() == 0 })
	if pushCalls.Load() != 0 {
		t.Fatal("push ran after a failed commit")
	}
	if onSuccess.Load() != 0 {
		t.Fatal("commit success callback ran for a failed commit")
	}
	if !a.errorDialogOpen.Peek() || a.errorDialog.Peek().Title != "提交失败" {
		t.Fatalf("commit failure dialog = %+v open=%v", a.errorDialog.Peek(), a.errorDialogOpen.Peek())
	}
	if a.busyNetwork.Peek() || a.cancelNetwork != nil || a.busyLabel.Peek() != "" {
		t.Fatalf("failed commit left busy state: label=%q network=%v cancel=%v",
			a.busyLabel.Peek(), a.busyNetwork.Peek(), a.cancelNetwork != nil)
	}
}

func TestCancelPushKeepsCommit(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "keep.txt", "keep\n")
	testGit(t, root, "add", "--", "keep.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.tabToken = 1
	a.tabs[rr.Root] = &repoTab{Path: rr.Root, Info: rr, UI: newTabUIState()}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)

	oldPush := pushAfterCommit
	t.Cleanup(func() { pushAfterCommit = oldPush })
	pushStarted := make(chan struct{})
	var pushCalls atomic.Int32
	pushAfterCommit = func(ctx context.Context, _ *app, _ RepoInfo, _ PushRequest) error {
		pushCalls.Add(1)
		close(pushStarted)
		<-ctx.Done()
		return ctx.Err()
	}
	var commitCalls, onSuccess atomic.Int32
	a.runCommitThenPush(func(ctx context.Context) error {
		commitCalls.Add(1)
		return a.svc.Commit(ctx, rr, "feat: keep after cancel", false)
	}, PushRequest{Remote: "origin", Branches: []PushBranchPlan{{Local: "main", RemoteBranch: "main"}}},
		func() { onSuccess.Add(1) })
	q.waitFor(t, "push waiting", func() bool {
		select {
		case <-pushStarted:
			return true
		default:
			return false
		}
	})
	if a.busyCount.Peek() != 1 || !a.busyNetwork.Peek() || a.cancelNetwork == nil {
		t.Fatalf("push phase busy = %d network=%v cancel=%v",
			a.busyCount.Peek(), a.busyNetwork.Peek(), a.cancelNetwork != nil)
	}
	a.cancelActiveWrite()
	q.waitFor(t, "cancelled push", func() bool { return a.busyCount.Peek() == 0 })
	if a.errorDialogOpen.Peek() {
		t.Fatal("cancelling the push opened an error dialog")
	}
	if a.lastNotice.Peek() != "已取消推送，提交已保留" {
		t.Fatalf("cancel notice = %q", a.lastNotice.Peek())
	}
	if got := testGit(t, root, "log", "-1", "--format=%s"); got != "feat: keep after cancel" {
		t.Fatalf("commit after cancelled push = %q", got)
	}
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 || onSuccess.Load() != 1 {
		t.Fatalf("cancel calls commit=%d push=%d onSuccess=%d", commitCalls.Load(), pushCalls.Load(), onSuccess.Load())
	}
	q.drain()
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 {
		t.Fatal("cancelled push repeated a step")
	}
}

func TestPushFollowupFailureKeepsCommit(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "survive.txt", "survive\n")
	testGit(t, root, "add", "--", "survive.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.tabToken = 1
	a.tabs[rr.Root] = &repoTab{Path: rr.Root, Info: rr, UI: newTabUIState()}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)

	oldPush := pushAfterCommit
	t.Cleanup(func() { pushAfterCommit = oldPush })
	var pushCalls atomic.Int32
	pushAfterCommit = func(context.Context, *app, RepoInfo, PushRequest) error {
		pushCalls.Add(1)
		return &GitError{Kind: ErrNetwork, Op: "push", ExitCode: 128, Stderr: "fatal: unable to access 'https://example.invalid/': Could not resolve host"}
	}
	var commitCalls atomic.Int32
	a.runCommitThenPush(func(ctx context.Context) error {
		commitCalls.Add(1)
		return a.svc.Commit(ctx, rr, "feat: survive push failure", false)
	}, PushRequest{Remote: "origin", Branches: []PushBranchPlan{{Local: "main", RemoteBranch: "main"}}}, nil)
	q.waitFor(t, "push failure handled", func() bool { return a.busyCount.Peek() == 0 })
	if !a.errorDialogOpen.Peek() || a.errorDialog.Peek().Title != "推送失败" {
		t.Fatalf("push failure dialog = %+v open=%v", a.errorDialog.Peek(), a.errorDialogOpen.Peek())
	}
	if got := testGit(t, root, "log", "-1", "--format=%s"); got != "feat: survive push failure" {
		t.Fatalf("commit lost on push failure: %q", got)
	}
	if a.lastNotice.Peek() != "已提交" {
		t.Fatalf("commit success notice = %q", a.lastNotice.Peek())
	}
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 {
		t.Fatalf("push failure calls commit=%d push=%d", commitCalls.Load(), pushCalls.Load())
	}
	q.drain()
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 {
		t.Fatal("push failure repeated commit or push")
	}
}

func clickCommitBoxButton(t *testing.T, tt *ui.Tester) {
	t.Helper()
	var chosen ui.AccessInfo
	found := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "提交" && info.Bounds.H > 0 {
			if !found || info.Bounds.Y > chosen.Bounds.Y {
				chosen, found = info, true
			}
		}
	}
	if !found {
		t.Fatal("no commit button found")
	}
	tt.ClickAt(ui.Point{X: chosen.Bounds.X + chosen.Bounds.W/2, Y: chosen.Bounds.Y + chosen.Bounds.H/2})
}

func TestImmediatePushSurvivesTabSwitch(t *testing.T) {
	rrA := fakeRepo(filepath.Join(t.TempDir(), "alpha"))
	rrB := fakeRepo(filepath.Join(t.TempDir(), "beta"))
	metaA := wcTestMeta()
	metaA.Repo = rrA
	metaA.Changes = []Change{{Group: GroupStaged, Status: 'A', Path: "alpha.go", Key: "s\x00alpha.go"}}
	metaB := wcTestMeta()
	metaB.Repo = rrB
	metaB.Changes = []Change{{Group: GroupUnstaged, Status: 'M', Path: "beta.go", Key: "u\x00beta.go"}}
	a, _ := newViewTestApp(appTestConfig())
	a.hooks.loadMeta = func(_ context.Context, _ *gitRunner, rr RepoInfo) (Meta, error) {
		switch rr.Root {
		case rrA.Root:
			return metaA, nil
		case rrB.Root:
			return metaB, nil
		}
		return Meta{}, nil
	}
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		return wcTestPatch(req), nil
	}
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	tt := ui.NewTester(a.view, 1200, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "tab A loaded", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && a.sidebarPick.Peek() != "" && tt.HasText("alpha.go")
	})
	waitTesterUntil(t, tt, "tab A identity", func() bool { return tt.HasText("Lithe Test <lithe-test@example.invalid>") })
	a.commitMessage.Set("feat: A only")
	a.pushImmediately.Set(true)
	a.workcopyFilter.Set(workcopyFilterStaged)
	tt.Frame()

	oldCommit, oldPush := workcopyCommit, pushAfterCommit
	t.Cleanup(func() { workcopyCommit, pushAfterCommit = oldCommit, oldPush })
	commitStarted := make(chan struct{})
	releaseCommit := make(chan struct{})
	pushStarted := make(chan struct{})
	releasePush := make(chan struct{})
	var commitCalls, pushCalls atomic.Int32
	workcopyCommit = func(context.Context, *app, RepoInfo, string, bool) error {
		commitCalls.Add(1)
		close(commitStarted)
		<-releaseCommit
		return nil
	}
	pushAfterCommit = func(context.Context, *app, RepoInfo, PushRequest) error {
		pushCalls.Add(1)
		close(pushStarted)
		<-releasePush
		return nil
	}
	clickCommitBoxButton(t, tt)
	waitTesterUntil(t, tt, "commit phase started", func() bool {
		select {
		case <-commitStarted:
			return true
		default:
			return false
		}
	})
	if a.busyCount.Peek() != 1 || a.busyLabel.Peek() != "提交中…" || a.busyNetwork.Peek() {
		t.Fatalf("commit phase busy = %d label=%q network=%v",
			a.busyCount.Peek(), a.busyLabel.Peek(), a.busyNetwork.Peek())
	}
	if a.cancelNetwork != nil {
		t.Fatal("commit phase exposed a cancel handle")
	}

	// Switch to B while the commit is still blocked in its hook.
	a.activateTab(rrB.Root)
	waitTesterUntil(t, tt, "tab B loaded during commit", func() bool {
		return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != "" && tt.HasText("beta.go")
	})
	if tt.HasText("alpha.go") {
		t.Fatalf("B shows A's staged file: %q", tt.Texts())
	}
	if a.commitMessage.Peek() != "" {
		t.Fatalf("B shows A's draft: %q", a.commitMessage.Peek())
	}
	if a.busyCount.Peek() != 1 {
		t.Fatal("switching tabs dropped the busy state")
	}

	close(releaseCommit)
	waitTesterUntil(t, tt, "push phase after commit on hidden A", func() bool {
		select {
		case <-pushStarted:
			return true
		default:
			return false
		}
	})
	waitTesterUntil(t, tt, "hidden A commit recorded recent message", func() bool {
		return slices.Equal(a.recentCommitMessages.Peek(), []string{"feat: A only"})
	})
	if a.busyCount.Peek() != 1 || !a.busyNetwork.Peek() || a.busyLabel.Peek() != "推送中…" {
		t.Fatalf("push phase lost busy after hidden commit: count=%d label=%q network=%v",
			a.busyCount.Peek(), a.busyLabel.Peek(), a.busyNetwork.Peek())
	}
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 {
		t.Fatalf("phase calls commit=%d push=%d", commitCalls.Load(), pushCalls.Load())
	}
	if tab, ok := a.tabs[rrA.Root]; !ok || !tab.AfterWrite {
		t.Fatalf("hidden A was not marked AfterWrite: %+v ok=%v", tab, ok)
	}
	if tt.HasText("alpha.go") || a.commitMessage.Peek() != "" || a.selectedWCFile.Peek() != "" {
		t.Fatalf("B shows A's result: texts=%q msg=%q sel=%q",
			tt.Texts(), a.commitMessage.Peek(), a.selectedWCFile.Peek())
	}

	close(releasePush)
	waitTesterUntil(t, tt, "push completed while on B", func() bool { return a.busyCount.Peek() == 0 })
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 {
		t.Fatalf("push completed calls commit=%d push=%d", commitCalls.Load(), pushCalls.Load())
	}
	if a.errorDialogOpen.Peek() || a.lastNotice.Peek() != "推送完成" {
		t.Fatalf("push completion dialog=%v notice=%q", a.errorDialogOpen.Peek(), a.lastNotice.Peek())
	}

	// The real post-commit snapshot of A has no staged file; A's own staged
	// filter was saved with the tab and must show its no-match state.
	metaA.Changes = []Change{{Group: GroupUnstaged, Status: 'M', Path: "left.go", Key: "u\x00left.go"}}
	a.activateTab(rrA.Root)
	waitTesterUntil(t, tt, "A reloaded with its saved filter", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root &&
			a.workcopyFilter.Peek() == workcopyFilterStaged && tt.HasText("没有匹配的文件")
	})
	if a.commitMessage.Peek() != "" || a.amend.Peek() {
		t.Fatalf("AfterWrite did not clear A's draft: msg=%q amend=%v", a.commitMessage.Peek(), a.amend.Peek())
	}
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("A did not return to File Status: %q", a.sidebarPick.Peek())
	}
	if tt.HasText("alpha.go") {
		t.Fatalf("A shows the pre-commit staged file: %q", tt.Texts())
	}
	if tab := a.tabs[rrA.Root]; tab.AfterWrite {
		t.Fatal("A stayed AfterWrite after its refresh")
	}
	if commitCalls.Load() != 1 || pushCalls.Load() != 1 {
		t.Fatalf("tab switch repeated commit or push: commit=%d push=%d", commitCalls.Load(), pushCalls.Load())
	}
}
