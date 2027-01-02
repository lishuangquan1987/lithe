package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func watchWaitReady(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for watcher ready")
	}
}

func watchWaitChange(t *testing.T, changed <-chan struct{}) {
	t.Helper()
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for onChange")
	}
}

func watchDrain(changed chan struct{}) {
	for {
		select {
		case <-changed:
		default:
			return
		}
	}
}

func watchAssertQuiet(t *testing.T, changed <-chan struct{}, d time.Duration) {
	t.Helper()
	select {
	case <-changed:
		t.Fatal("unexpected onChange")
	case <-time.After(d):
	}
}

func TestGitIgnoredWatchPaths(t *testing.T) {
	gitDir := filepath.Join(t.TempDir(), ".git")
	ignored := []string{
		filepath.Join(gitDir, "objects", "aa", "x"),
		filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(gitDir, "hooks", "pre-commit"),
		filepath.Join(gitDir, "lost-found", "x"),
		filepath.Join(gitDir, "worktrees", "w", "x"),
		filepath.Join(gitDir, "objects"),
	}
	for _, p := range ignored {
		if !gitIgnoredWatchPath(gitDir, p) {
			t.Errorf("gitIgnoredWatchPath(gitDir, %q) = false, want true", p)
		}
	}
	watched := []string{
		filepath.Join(gitDir, "HEAD"),
		filepath.Join(gitDir, "refs", "heads", "main"),
		filepath.Join(gitDir, "packed-refs"),
		filepath.Join(filepath.Dir(gitDir), "worktree-file.txt"),
	}
	for _, p := range watched {
		if gitIgnoredWatchPath(gitDir, p) {
			t.Errorf("gitIgnoredWatchPath(gitDir, %q) = true, want false", p)
		}
	}
	// Relative form, as passed by callers that keep gitDir relative.
	if !gitIgnoredWatchPath(".git", filepath.Join(".git", "objects", "aa", "x")) {
		t.Error("relative .git/objects path was not ignored")
	}
	if gitIgnoredWatchPath(".git", filepath.Join(".git", "refs", "heads", "main")) {
		t.Error("relative .git/refs path was ignored")
	}
}

func TestStartRepoWatcher(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	changed := make(chan struct{}, 256)
	unavailable := make(chan error, 4)
	onChange := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	onUnavailable := func(err error) {
		select {
		case unavailable <- err:
		default:
		}
	}

	ready, stop, err := startRepoWatcher(ctx, rr, 100, onChange, onUnavailable)
	if err != nil {
		t.Fatalf("startRepoWatcher: %v", err)
	}
	defer stop()
	watchWaitReady(t, ready)

	writeTestFile(t, dir, "hello.txt", "hello\n")
	watchWaitChange(t, changed)
	time.Sleep(150 * time.Millisecond)
	watchDrain(changed)

	// Changes inside .git/objects must not produce events: the directory is
	// not in the watched set.
	objDir := filepath.Join(dir, ".git", "objects", "zz")
	if err := os.MkdirAll(objDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(objDir, "probe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	watchAssertQuiet(t, changed, 300*time.Millisecond)

	// A new subdirectory is picked up and files created inside it are seen.
	newDir := filepath.Join(dir, "newdir")
	if err := os.Mkdir(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	watchWaitChange(t, changed)
	watchDrain(changed)
	writeTestFile(t, dir, "newdir/inside.txt", "inside\n")
	watchWaitChange(t, changed)
	time.Sleep(100 * time.Millisecond)
	watchDrain(changed)

	select {
	case err := <-unavailable:
		t.Fatalf("unexpected onUnavailable before stop: %v", err)
	default:
	}

	stop()
	stop() // idempotent
	writeTestFile(t, dir, "after-stop.txt", "x\n")
	watchAssertQuiet(t, changed, 400*time.Millisecond)
	select {
	case err := <-unavailable:
		t.Fatalf("normal stop called onUnavailable: %v", err)
	default:
	}

	// maxDirs below the repo's directory count fails synchronously.
	done := make(chan error, 1)
	go func() {
		_, _, err := startRepoWatcher(context.Background(), rr, 1, func() {}, func(error) {})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("startRepoWatcher with maxDirs=1 succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("startRepoWatcher blocked the caller")
	}
}

func TestStartRepoWatcherDegradesAtLimit(t *testing.T) {
	// A minimal directory layout: only the work-tree root and the git dir are
	// watched, so maxDirs=2 succeeds and the next new directory exceeds it.
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.Mkdir(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rr := RepoInfo{Root: root, GitDir: gitDir, CommonDir: gitDir, Name: filepath.Base(root)}

	changed := make(chan struct{}, 64)
	unavailable := make(chan error, 4)
	ready, stop, err := startRepoWatcher(context.Background(), rr, 2, func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, func(err error) {
		select {
		case unavailable <- err:
		default:
		}
	})
	if err != nil {
		t.Fatalf("startRepoWatcher: %v", err)
	}
	defer stop()
	watchWaitReady(t, ready)

	if err := os.Mkdir(filepath.Join(root, "newdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-unavailable:
		if err == nil {
			t.Fatal("onUnavailable got nil error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for onUnavailable after exceeding maxDirs")
	}
	watchDrain(changed)

	// After degradation there must be no more refreshes and no second report.
	writeTestFile(t, root, "after-limit.txt", "x\n")
	watchAssertQuiet(t, changed, 300*time.Millisecond)
	select {
	case err := <-unavailable:
		t.Fatalf("onUnavailable was called more than once: %v", err)
	default:
	}
}

func TestStartRepoWatcherContextCancel(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	ctx, cancel := context.WithCancel(context.Background())

	changed := make(chan struct{}, 64)
	unavailable := make(chan error, 1)
	ready, stop, err := startRepoWatcher(ctx, rr, 100, func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, func(err error) {
		select {
		case unavailable <- err:
		default:
		}
	})
	if err != nil {
		t.Fatalf("startRepoWatcher: %v", err)
	}
	defer stop()
	watchWaitReady(t, ready)
	cancel()
	time.Sleep(100 * time.Millisecond)
	writeTestFile(t, dir, "after-cancel.txt", "x\n")
	watchAssertQuiet(t, changed, 400*time.Millisecond)
	select {
	case err := <-unavailable:
		t.Fatalf("context cancellation called onUnavailable: %v", err)
	default:
	}
}
