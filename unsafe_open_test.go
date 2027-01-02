package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenUnsafeRepositorySuggestsTheSelectedPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "selected repo")
	previous := filepath.Join(t.TempDir(), "already open")
	cfg := appTestConfig()
	cfg.LastRepo = previous
	a, _, q := newAppTestEnv(t, cfg)
	a.openRepos.Set([]string{previous})
	a.repoPath.Set(previous)
	a.repoInfo.Set(fakeRepo(previous))
	a.tabs[previous] = &repoTab{Path: previous, Info: fakeRepo(previous), UI: newTabUIState()}
	a.repoGen.Set(1)
	refresh := a.refreshRev.Peek()
	a.sidebarPick.Set("history")
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return RepoInfo{}, &GitError{
			Kind: ErrUnsafeRepo, Op: "rev-parse", ExitCode: 128, Stderr: "fatal: detected dubious ownership",
		}
	}
	a.openRepo(root)
	q.waitFor(t, "unsafe open result", func() bool { return !a.openBusy.Peek() })
	spec := a.errorDialog.Peek()
	if !a.errorDialogOpen.Peek() || spec.Title != "打开仓库失败" || spec.Summary == "" {
		t.Fatalf("unsafe open dialog = %v %+v", a.errorDialogOpen.Peek(), spec)
	}
	if !strings.Contains(spec.Next, "safe.directory "+quoteGitPath(root)) {
		t.Fatalf("safe.directory suggestion did not identify selected path %q: %q", root, spec.Next)
	}
	if strings.Contains(spec.Next, previous) {
		t.Fatalf("safe.directory suggestion named the previously open repository: %q", spec.Next)
	}
	if a.repoPath.Peek() != previous || a.repoInfo.Peek().Root != previous {
		t.Fatalf("unsafe attempt replaced open repo: path=%q root=%q", a.repoPath.Peek(), a.repoInfo.Peek().Root)
	}
	if a.repoGen.Peek() != 1 || a.refreshRev.Peek() != refresh || a.sidebarPick.Peek() != "history" {
		t.Fatal("unsafe open mutated the old repository's view or refresh state")
	}
	if !strings.Contains(spec.Raw, "detected dubious ownership") {
		t.Fatalf("actual Git diagnostic missing: %q", spec.Raw)
	}
}

func TestStartupUnsafeRepositoryDoesNotSuggestTheRecentlyOpenedPath(t *testing.T) {
	selected := filepath.Clean("/startup/unsafe repo")
	recent := filepath.Clean("/startup/previous")
	cfg := appTestConfig()
	cfg.LastRepo = selected
	cfg.RecentRepos = []string{selected, recent}
	a, _, q := newAppTestEnv(t, cfg)
	a.repoPath.Set(recent)
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return RepoInfo{}, &GitError{Kind: ErrUnsafeRepo, Op: "rev-parse", Stderr: "detected dubious ownership"}
	}
	a.startupOpen(selected)
	q.waitFor(t, "startup unsafe failure", func() bool { return !a.openBusy.Peek() })
	spec := a.errorDialog.Peek()
	if !strings.Contains(spec.Next, "safe.directory "+quoteGitPath(selected)) {
		t.Fatalf("safe.directory suggestion = %q", spec.Next)
	}
	if strings.Contains(spec.Next, recent) {
		t.Fatalf("safe.directory suggestion leaked another repository: %q", spec.Next)
	}
	if a.repoPath.Peek() != recent {
		t.Fatalf("restore failure changed the open repository: %q", a.repoPath.Peek())
	}
}

func TestOpenUnsafeRepositoryWithoutAnotherRepoFillsThePlaceholder(t *testing.T) {
	selected := filepath.Join(t.TempDir(), "unsafe repo")
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		return RepoInfo{}, &GitError{Kind: ErrUnsafeRepo, Op: "rev-parse", Stderr: "detected dubious ownership"}
	}
	a.openRepo(selected)
	q.waitFor(t, "unsafe failure with no repository", func() bool { return !a.openBusy.Peek() })
	if got := a.errorDialog.Peek().Next; !strings.Contains(got, "safe.directory "+quoteGitPath(selected)) || strings.Contains(got, "<仓库路径>") {
		t.Fatalf("safe.directory suggestion = %q", got)
	}
}

func TestUnsafeRepositoryErrorElsewhereStillUsesCurrentRepositoryPath(t *testing.T) {
	current := filepath.Join(t.TempDir(), "current")
	a, _ := newViewTestApp(appTestConfig())
	a.repoPath.Set(current)
	a.showErrorDialog("获取", &GitError{Kind: ErrUnsafeRepo, Op: "fetch", Stderr: "detected dubious ownership"})
	if got := a.errorDialog.Peek().Next; !strings.Contains(got, "safe.directory "+current) {
		t.Fatalf("existing repository action lost its suggestion: %q", got)
	}
}
