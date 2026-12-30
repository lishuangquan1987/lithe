package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestGitLargePathListsUsePathspecStdin(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows CreateProcess command-line limit; existing small-path tests cover pathspec stdin on other systems")
	}
	root := newTestRepo(t)
	if err := os.Mkdir(filepath.Join(root, "bulk"), 0o755); err != nil {
		t.Fatal(err)
	}
	const count = 2000
	paths := make([]string, count)
	for i := range paths {
		paths[i] = fmt.Sprintf("bulk/file-%04d.txt", i)
	}
	writeAll := func(content func(int) []byte) {
		t.Helper()
		var wg sync.WaitGroup
		errs := make(chan error, 16)
		for w := 0; w < 16; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := w; i < count; i += 16 {
					if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(paths[i])), content(i), 0o644); err != nil {
						errs <- err
						return
					}
				}
			}(w)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
	}
	bulkContent := func(i int) []byte { return []byte(fmt.Sprintf("bulk %d\n", i)) }
	start := time.Now()
	writeAll(bulkContent)
	t.Logf("wrote %d files in %s", count, time.Since(start))
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	start = time.Now()
	if err := svc.Stage(ctx, rr, paths); err != nil {
		t.Fatalf("Stage 2000 paths: %v", err)
	}
	t.Logf("Stage %d paths in %s", count, time.Since(start))
	if got := bytes.Count(testGitBytes(t, root, "diff", "--cached", "--name-only", "-z"), []byte{0}); got != count {
		t.Fatalf("after large Stage: cached=%d want %d", got, count)
	}
	start = time.Now()
	if err := svc.Unstage(ctx, rr, paths, true); err != nil {
		t.Fatalf("Unstage 2000 paths: %v", err)
	}
	t.Logf("Unstage %d paths in %s", count, time.Since(start))
	if cached := opsCachedFiles(t, root); len(cached) != 1 || cached[0] != "seed.txt" {
		t.Fatalf("after large Unstage: cached=%q, want only seed.txt", cached)
	}
	start = time.Now()
	if err := svc.Stage(ctx, rr, paths); err != nil {
		t.Fatalf("restage 2000 paths: %v", err)
	}
	testGit(t, root, "commit", "-qm", "bulk")
	t.Logf("restage + commit in %s", time.Since(start))

	start = time.Now()
	writeAll(func(i int) []byte { return []byte(fmt.Sprintf("changed %d\n", i)) })
	t.Logf("rewrote %d files in %s", count, time.Since(start))
	start = time.Now()
	if err := svc.Discard(ctx, rr, paths); err != nil {
		t.Fatalf("Discard 2000 paths: %v", err)
	}
	t.Logf("Discard %d paths in %s", count, time.Since(start))
	if unstaged := testGitBytes(t, root, "diff", "--name-only", "-z"); len(unstaged) != 0 {
		t.Fatalf("after large Discard: unstaged=%q", unstaged)
	}
	for _, i := range []int{0, count / 2, count - 1} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(paths[i])))
		if err != nil {
			t.Fatal(err)
		}
		if want := bulkContent(i); !bytes.Equal(got, want) {
			t.Fatalf("after large Discard: %s=%q want %q", paths[i], got, want)
		}
	}
}
