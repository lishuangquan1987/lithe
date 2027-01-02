package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitUnsafeRepositoryUsesTheAttemptedDirectory(t *testing.T) {
	selected := filepath.Join(t.TempDir(), "unsafe directory")
	if err := os.Mkdir(selected, 0o755); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(t.TempDir(), "already open")
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.repoPath.Set(previous)
	a.repoInfo.Set(fakeRepo(previous))
	a.tabs[previous] = &repoTab{Path: previous, Info: fakeRepo(previous), UI: newTabUIState()}
	a.repoGen.Set(1)
	a.hooks.openRepo = func(_ context.Context, _ *gitRunner, path string) (RepoInfo, error) {
		if path != selected {
			return RepoInfo{}, fmt.Errorf("openRepo path=%q want=%q", path, selected)
		}
		return RepoInfo{}, &GitError{
			Kind: ErrUnsafeRepo, Op: "rev-parse", ExitCode: 128, Stderr: "fatal: detected dubious ownership",
		}
	}
	a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
		t.Fatal("init attempted for a repository Git refused as unsafe")
		return nil
	}
	a.initRepo(selected)
	q.waitFor(t, "unsafe initialization result", func() bool { return !a.openBusy.Peek() })
	spec := a.errorDialog.Peek()
	if !a.errorDialogOpen.Peek() || spec.Title != "初始化仓库失败" {
		t.Fatalf("unsafe init error dialog = %v %q", a.errorDialogOpen.Peek(), spec.Title)
	}
	if !strings.Contains(spec.Next, "safe.directory "+quoteGitPath(selected)) {
		t.Fatalf("safe.directory suggestion = %q", spec.Next)
	}
	if strings.Contains(spec.Next, previous) {
		t.Fatalf("safe.directory suggestion names the existing repository: %q", spec.Next)
	}
	if a.repoPath.Peek() != previous || a.repoInfo.Peek().Root != previous || a.repoGen.Peek() != 1 {
		t.Fatal("unsafe initialization changed the open repository")
	}
	if !strings.Contains(spec.Raw, "fatal: detected dubious ownership") {
		t.Fatalf("raw error diagnostic changed: %q", spec.Raw)
	}
}

func TestInitUnsafeRepositoryWhileLoadingFreshConfigUsesTheTarget(t *testing.T) {
	selected := filepath.Join(t.TempDir(), "unsafe directory")
	if err := os.Mkdir(selected, 0o755); err != nil {
		t.Fatal(err)
	}
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return RepoInfo{}, &GitError{
			Kind: ErrUnsafeRepo, Op: "rev-parse", ExitCode: 128, Stderr: "fatal: detected dubious ownership",
		}
	}
	a.initRepo(selected)
	q.waitFor(t, "unsafe initialization without existing repo", func() bool { return !a.openBusy.Peek() })
	got := a.errorDialog.Peek().Next
	if !strings.Contains(got, "safe.directory "+quoteGitPath(selected)) || strings.Contains(got, "<仓库路径>") {
		t.Fatalf("safe.directory suggestion = %q", got)
	}
	if a.repoPath.Peek() != "" {
		t.Fatalf("unsafe initialization opened a repository unexpectedly: %q", a.repoPath.Peek())
	}
}

func TestInitFailureStillUsesTargetWithoutPriorRepository(t *testing.T) {
	selected := filepath.Join(t.TempDir(), "failing init")
	if err := os.Mkdir(selected, 0o755); err != nil {
		t.Fatal(err)
	}
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: 128, Stderr: "not a repository"}
	}
	a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
		return &GitError{Kind: ErrUnsafeRepo, Op: "git init", ExitCode: 128, Stderr: "fatal: detected dubious ownership"}
	}
	a.initRepo(selected)
	q.waitFor(t, "init refused", func() bool { return !a.openBusy.Peek() })
	if got := a.errorDialog.Peek().Next; !strings.Contains(got, "safe.directory "+quoteGitPath(selected)) || strings.Contains(got, "<仓库路径>") {
		t.Fatalf("safe.directory suggestion after failed init = %q", got)
	}
}
