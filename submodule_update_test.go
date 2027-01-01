package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func submoduleUpdateRepo(t *testing.T) (RepoInfo, *gitService) {
	t.Helper()
	root, child := newTestRepo(t), newTestRepo(t)
	const subPath = "vendor/my lib (copy)"
	testGit(t, root, "-c", "protocol.file.allow=always", "submodule", "add", child, subPath)
	testGit(t, root, "commit", "-qm", "add submodule")
	testGit(t, root, "submodule", "deinit", "-f", "--", subPath)
	g := newGitRunner()
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	return rr, newGitService(g)
}

func TestSubmoduleUpdateTarget(t *testing.T) {
	path := "vendor/中文 (copy)"
	got, err := submoduleUpdateTarget("update-submodule", path, []Submodule{{Path: path, State: SubmoduleMismatch}})
	if err != nil || got != path {
		t.Fatalf("update target = %q, %v; want %q", got, err, path)
	}
	for _, bad := range []string{"", "  ", ".git", ".git/config", "../escape", "vendor/../../escape", "/abs", `vendor\bad`, "vendor\x00bad", "-c", ":(glob)vendor/*"} {
		if _, err := submoduleUpdateTarget("update-submodule", bad, nil); err == nil {
			t.Errorf("accepted invalid submodule path %q", bad)
		}
	}
}

func TestSubmoduleUpdateChecksOutRecordedCommit(t *testing.T) {
	ctx := context.Background()
	rr, svc := submoduleUpdateRepo(t)
	const subPath = "vendor/my lib (copy)"
	meta, err := loadMeta(ctx, svc.g, rr)
	if err != nil || len(meta.Submodules) != 1 || meta.Submodules[0].State != SubmoduleUninitialized {
		t.Fatalf("before update = %+v, %v", meta.Submodules, err)
	}
	if err := svc.UpdateSubmodule(ctx, rr, subPath); err != nil {
		t.Fatal(err)
	}
	meta, err = loadMeta(ctx, svc.g, rr)
	if err != nil || len(meta.Submodules) != 1 || meta.Submodules[0].State != SubmoduleClean {
		t.Fatalf("after update = %+v, %v", meta.Submodules, err)
	}
	head := strings.TrimSpace(testGit(t, rr.Root, "rev-parse", ":"+subPath))
	if meta.Submodules[0].Commit != head {
		t.Fatalf("submodule head = %s, superproject commit = %s", meta.Submodules[0].Commit, head)
	}
}

func TestSubmoduleUpdateKeepsRecordedCommitAndMismatch(t *testing.T) {
	ctx := context.Background()
	root, child := newTestRepo(t), newTestRepo(t)
	opsConfigureGitUser(t, child)
	writeTestFile(t, child, "next.txt", "new upstream content\n")
	opsCommitAll(t, child, "new upstream child commit")
	const subPath = "vendor/reference"
	testGit(t, root, "-c", "protocol.file.allow=always", "submodule", "add", child, subPath)
	testGit(t, root, "commit", "-qm", "reference child")
	recorded := strings.TrimSpace(testGit(t, root, "rev-parse", ":"+subPath))
	checkout := filepath.Join(root, subPath)
	opsConfigureGitUser(t, checkout)
	writeTestFile(t, checkout, "next.txt", "moved child content\n")
	opsCommitAll(t, checkout, "move child past recorded commit")
	moved := strings.TrimSpace(testGit(t, filepath.Join(root, subPath), "rev-parse", "HEAD"))
	if recorded == moved {
		t.Fatal("fixture did not set child head away from recorded gitlink")
	}
	g := newGitRunner()
	rr, err := openRepo(ctx, g, root)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := loadMeta(ctx, g, rr)
	if err != nil || len(meta.Submodules) != 1 || meta.Submodules[0].State != SubmoduleMismatch {
		t.Fatalf("before update = %+v, %v", meta.Submodules, err)
	}
	beforeParent := testGit(t, root, "rev-parse", "HEAD")
	svc := newGitService(g)
	if err := svc.UpdateSubmodule(ctx, rr, subPath); err != nil {
		t.Fatal(err)
	}
	if after := testGit(t, root, "rev-parse", "HEAD"); beforeParent != after {
		t.Fatalf("superproject moved from %s to %s", beforeParent, after)
	}
	if after := strings.TrimSpace(testGit(t, filepath.Join(root, subPath), "rev-parse", "HEAD")); recorded != after {
		t.Fatalf("update returned to %s, want recorded %s rather than moved %s", after, recorded, moved)
	}
	meta, err = loadMeta(ctx, g, rr)
	if err != nil || len(meta.Submodules) != 1 || meta.Submodules[0].State != SubmoduleClean || meta.Submodules[0].Commit != recorded {
		t.Fatalf("after plain update = %+v, %v", meta.Submodules, err)
	}
}

func TestSubmoduleUpdateIgnoresInheritedCommitIdentity(t *testing.T) {
	ctx := context.Background()
	root, child := newTestRepo(t), newTestRepo(t)
	opsConfigureGitUser(t, child)
	writeTestFile(t, child, "next.txt", "child content\n")
	opsCommitAll(t, child, "child change")
	const subPath = "vendor/reference"
	testGit(t, root, "-c", "protocol.file.allow=always", "submodule", "add", child, subPath)
	testGit(t, root, "commit", "-qm", "reference child")
	recorded := strings.TrimSpace(testGit(t, root, "rev-parse", ":"+subPath))
	checkout := filepath.Join(root, subPath)
	opsConfigureGitUser(t, checkout)
	writeTestFile(t, checkout, "next.txt", "newer child content\n")
	opsCommitAll(t, checkout, "move child")
	moved := strings.TrimSpace(testGit(t, checkout, "rev-parse", "HEAD"))
	svc := newGitService(newGitRunner())
	rr := opsRepoAt(t, root)
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "inherited CI identity")
	}
	base := exec.Command("git", "-C", checkout, "commit", "--allow-empty", "-m", "ambient identity")
	base.Env = append(testGitEnv(), "GIT_AUTHOR_NAME=inherited", "GIT_AUTHOR_EMAIL=inherited@example.invalid",
		"GIT_COMMITTER_NAME=inherited", "GIT_COMMITTER_EMAIL=inherited@example.invalid")
	if err := base.Run(); err != nil {
		t.Fatalf("control commit with inherited identity: %v", err)
	}
	configPath := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(configPath, []byte("[user]\n\tuseConfigOnly = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", configPath)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err := svc.UpdateSubmodule(ctx, rr, subPath); err != nil {
		t.Fatalf("update: %v", err)
	}
	if head := strings.TrimSpace(testGit(t, checkout, "rev-parse", "HEAD")); head != recorded || moved == recorded {
		t.Fatalf("update returned %q, recorded %q, moved %q", head, recorded, moved)
	}
}

func TestSubmoduleUpdateSerializedWithLocalWrites(t *testing.T) {
	ctx := context.Background()
	rr, svc := submoduleUpdateRepo(t)
	started, release := make(chan struct{}), make(chan struct{})
	holding := make(chan error, 1)
	go func() {
		holding <- svc.writes.Do(ctx, "hold-write", func(ctx context.Context) error {
			close(started)
			<-release
			return ctx.Err()
		})
	}()
	<-started
	done := make(chan error, 1)
	go func() { done <- svc.UpdateSubmodule(ctx, rr, "vendor/my lib (copy)") }()
	select {
	case <-done:
		close(release)
		t.Fatalf("update bypassed held write queue: %v", <-done)
	case <-ctx.Done():
		close(release)
		t.Fatal(ctx.Err())
	default:
	}
	close(release)
	if err := <-holding; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSubmoduleUpdateFailureKeepsDialogRetryable(t *testing.T) {
	a, _ := newShellFixture(t, fakeMeta(RepoInfo{Root: t.TempDir(), Name: "demo"}))
	a.backgroundCtx = context.Background()
	st := a.dialogs().submodule
	tt := ui.NewTester(a.view, 1080, 720)
	t.Cleanup(tt.Close)
	attempts := 0
	a.hooks.updateSubmodule = func(context.Context, *gitService, RepoInfo, string) error {
		attempts++
		return &GitError{Kind: ErrDirtyOverwrite, Op: "update-submodule", ExitCode: 1, Stderr: "fatal: local changes would be overwritten"}
	}
	a.openSubmoduleUpdate(a.repoInfo.Peek(), "vendor/lib")
	if a.busyCount.Peek() != 1 || !st.open.Get() || st.path.Get() != "vendor/lib" || !tt.HasText("更新子模块") {
		t.Fatalf("processing did not start: busy=%d open=%v path=%q", a.busyCount.Peek(), st.open.Get(), st.path.Get())
	}
	waitTesterReal(t, tt, "failed update keeps dialog", func() bool {
		tt.Frame()
		return !a.activeWrite && tt.HasText("本地改动会被覆盖")
	})
	if !st.open.Peek() || !tt.HasText("本地改动会被覆盖") || a.errorDialogOpen.Get() {
		t.Fatalf("failed update open=%v errorDialog=%v texts=%s", st.open.Peek(), a.errorDialogOpen.Get(), tt.Texts())
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v static effects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestSubmoduleUpdateValidation(t *testing.T) {
	for _, row := range []Submodule{
		{Path: "vendor/new", State: SubmoduleUninitialized},
		{Path: "vendor/conflicted", State: SubmoduleConflict},
		{Path: "vendor/pending", State: SubmoduleMismatch},
	} {
		if reason := validateSubmoduleUpdate(row, []Submodule{{Path: row.Path, State: row.State}}, false, false); reason != "" {
			t.Errorf("valid %+v rejected: %s", row, reason)
		}
	}
	for _, tc := range []struct {
		row            Submodule
		known          []Submodule
		busy, readOnly bool
	}{
		{row: Submodule{Path: "vendor/missing"}, known: []Submodule{{Path: "vendor/existing"}}},
		{row: Submodule{Path: "vendor/existing"}, known: []Submodule{{Path: "vendor/existing"}}, busy: true},
		{row: Submodule{Path: "vendor/existing"}, known: []Submodule{{Path: "vendor/existing"}}, readOnly: true},
	} {
		if reason := validateSubmoduleUpdate(tc.row, tc.known, tc.busy, tc.readOnly); reason == "" {
			t.Errorf("invalid request %+v accepted", tc)
		}
	}
}
