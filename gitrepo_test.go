package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepoTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repoTestGit(t, dir, "init", "-q", "-b", "main")
	repoTestGit(t, dir, "config", "user.name", "Repo Test")
	repoTestGit(t, dir, "config", "user.email", "repo-test@example.invalid")
	if err := os.WriteFile(filepath.Join(dir, "seed.txt"), []byte("seed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repoTestGit(t, dir, "add", "--", "seed.txt")
	repoTestGit(t, dir, "commit", "-qm", "seed")
	return dir
}

func TestOpenRepoResolvesRootAndGitDirs(t *testing.T) {
	root := newRepoTestRepo(t)
	sub := filepath.Join(root, "sub", "dir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := openRepo(context.Background(), newGitRunner(), sub)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got.Root) != filepath.Clean(root) {
		t.Fatalf("root=%q want %q", got.Root, root)
	}
	if !filepath.IsAbs(got.GitDir) || !filepath.IsAbs(got.CommonDir) {
		t.Fatalf("non-absolute dirs: %+v", got)
	}
}

func TestOpenRepoRejectsBareAndNonRepository(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "bare.git")
	repoTestGit(t, filepath.Dir(bare), "init", "--bare", "-q", bare)
	plain := t.TempDir()
	for _, dir := range []string{bare, plain} {
		if _, err := openRepo(context.Background(), newGitRunner(), dir); err == nil {
			t.Fatalf("openRepo(%q) succeeded", dir)
		}
	}
}

func TestOpenRepoMissingPath(t *testing.T) {
	_, err := openRepo(context.Background(), newGitRunner(), filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err=%v, want os.ErrNotExist", err)
	}
}

func TestWorktreeUsesSeparateAdminAndCommonDirs(t *testing.T) {
	root := newRepoTestRepo(t)
	wt := filepath.Join(t.TempDir(), "linked")
	repoTestGit(t, root, "worktree", "add", "-q", "-b", "linked-test", wt)
	got, err := openRepo(context.Background(), newGitRunner(), wt)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got.GitDir) == filepath.Clean(got.CommonDir) {
		t.Fatalf("worktree GitDir and CommonDir should differ: %+v", got)
	}
	if filepath.Clean(got.Root) != filepath.Clean(wt) {
		t.Fatalf("root=%q want %q", got.Root, wt)
	}
}

func TestDetectOps(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"MERGE_HEAD", "rebase-merge"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := detectOps(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Merge || !got.Rebase || got.CherryPick || got.Revert {
		t.Fatalf("ops=%+v", got)
	}
}
