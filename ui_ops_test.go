package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func waitTesterReal(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	tt.Frame()
	if cond() {
		return
	}
	t.Fatalf("timed out waiting for %s; texts=%q", what, tt.Texts())
}

// conflictRepoForBanner creates a real repository with an interrupted
// rebase/merge conflict and returns its root and RepoInfo.
func rebaseConflictRepoForBanner(t *testing.T) (string, RepoInfo) {
	t.Helper()
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "shared.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "checkout", "-qb", "feature")
	writeTestFile(t, root, "shared.txt", "feature\n")
	opsCommitAll(t, root, "feature")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "shared.txt", "main\n")
	opsCommitAll(t, root, "main")
	testGit(t, root, "checkout", "-q", "feature")
	return root, opsRepoAt(t, root)
}

func TestConflictBannerRealRebaseContinue(t *testing.T) {
	root, rr := rebaseConflictRepoForBanner(t)
	mainHash := testGit(t, root, "rev-parse", "main")
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	if err := svc.Rebase(ctx, rr, "main"); err == nil {
		t.Fatal("conflicting rebase succeeded")
	}
	if ops, err := detectOps(rr.GitDir); err != nil || !ops.Rebase {
		t.Fatalf("rebase state not detected: %+v err=%v", ops, err)
	}

	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 800)
	t.Cleanup(tt.Close)
	waitTesterReal(t, tt, "rebase banner", func() bool { return tt.HasText("变基进行中") })
	if info, ok := tt.AccessByRole(ui.RoleButton, "继续"); !ok || !info.Disabled {
		t.Fatalf("continue should be disabled while conflict markers remain: ok=%v info=%+v", ok, info)
	}
	if !tt.HasText("请先解决并暂存冲突文件") {
		t.Fatalf("conflict reason missing: %q", tt.Texts())
	}

	// Resolve and stage the file with real git; the next meta shows no
	// unresolved conflict and enables Continue.
	writeTestFile(t, root, "shared.txt", "resolved\n")
	testGit(t, root, "add", "--", "shared.txt")
	a.refreshNow()
	waitTesterReal(t, tt, "continue enabled after staging", func() bool {
		info, ok := tt.AccessByRole(ui.RoleButton, "继续")
		return ok && !info.Disabled
	})
	if err := tt.Click("继续"); err != nil {
		t.Fatalf("click continue: %v", err)
	}
	waitTesterReal(t, tt, "rebase finished after ContinueOp", func() bool {
		ops, err := detectOps(rr.GitDir)
		return err == nil && !ops.Rebase && a.busyCount.Peek() == 0 && !tt.HasText("变基进行中")
	})
	if got := testGit(t, root, "rev-parse", "HEAD^"); got != mainHash {
		t.Fatalf("rebased HEAD^ = %s, want %s", got, mainHash)
	}
	if got := testGit(t, root, "symbolic-ref", "--short", "HEAD"); got != "feature" {
		t.Fatalf("rebase left branch %q, want feature", got)
	}
	if got := testGit(t, root, "show", "HEAD:shared.txt"); got != "resolved" {
		t.Fatalf("resolved content on HEAD = %q", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestMergeConflictBannerAbort(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "shared.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "checkout", "-qb", "feature")
	writeTestFile(t, root, "shared.txt", "feature\n")
	opsCommitAll(t, root, "feature")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "shared.txt", "main\n")
	opsCommitAll(t, root, "main")
	rr := opsRepoAt(t, root)
	mainHash := testGit(t, root, "rev-parse", "HEAD")
	svc := newGitService(newGitRunner())
	if err := svc.Merge(context.Background(), rr, "feature", MergeOptions{}); err == nil {
		t.Fatal("conflicting merge succeeded")
	}
	if ops, err := detectOps(rr.GitDir); err != nil || !ops.Merge {
		t.Fatalf("merge state not detected: %+v err=%v", ops, err)
	}

	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 800)
	t.Cleanup(tt.Close)
	waitTesterReal(t, tt, "merge banner", func() bool { return tt.HasText("合并进行中") })
	if info, ok := tt.AccessByRole(ui.RoleButton, "中止"); !ok || info.Disabled {
		t.Fatalf("abort should be enabled during a merge conflict: ok=%v info=%+v", ok, info)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "跳过"); ok {
		t.Fatal("merge banner offered a skip button")
	}
	if err := tt.Click("中止"); err != nil {
		t.Fatalf("click abort: %v", err)
	}
	waitTesterReal(t, tt, "merge aborted", func() bool {
		ops, err := detectOps(rr.GitDir)
		return err == nil && !ops.Merge && a.busyCount.Peek() == 0 && !tt.HasText("合并进行中")
	})
	if got := testGit(t, root, "rev-parse", "HEAD"); got != mainHash {
		t.Fatalf("merge abort moved HEAD: %s, want %s", got, mainHash)
	}
	if got := testGit(t, root, "show", "HEAD:shared.txt"); got != "main" {
		t.Fatalf("after abort HEAD file = %q", got)
	}
	if status := testGit(t, root, "status", "--porcelain"); status != "" {
		t.Fatalf("merge abort left a dirty work tree: %q", status)
	}
}
