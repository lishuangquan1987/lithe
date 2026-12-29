package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func opsRepoAt(t *testing.T, dir string) RepoInfo {
	t.Helper()
	rr, err := openRepo(context.Background(), newGitRunner(), dir)
	if err != nil {
		t.Fatalf("openRepo(%q): %v", dir, err)
	}
	return rr
}

func opsConfigureGitUser(t *testing.T, dir string) {
	t.Helper()
	testGit(t, dir, "config", "user.name", "Lithe Ops Test")
	testGit(t, dir, "config", "user.email", "lithe-ops@example.invalid")
	testGit(t, dir, "config", "core.autocrlf", "false")
}

func opsGitErr(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	return cmd.Run()
}

func opsInitEmptyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testGit(t, dir, "init", "-q", "-b", "main")
	opsConfigureGitUser(t, dir)
	return dir
}

func opsCommitAll(t *testing.T, dir, message string) string {
	t.Helper()
	testGit(t, dir, "add", "-A", "--")
	testGit(t, dir, "commit", "-m", message)
	return testGit(t, dir, "rev-parse", "HEAD")
}

func opsCachedFiles(t *testing.T, dir string) []string {
	t.Helper()
	raw := testGitBytes(t, dir, "ls-files", "--cached", "-z")
	if len(raw) == 0 {
		return nil
	}
	raw = bytes.TrimSuffix(raw, []byte{0})
	parts := bytes.Split(raw, []byte{0})
	out := make([]string, len(parts))
	for i := range parts {
		out[i] = string(parts[i])
	}
	return out
}

func opsStoredHeadMessage(t *testing.T, dir string) string {
	t.Helper()
	raw := testGitBytes(t, dir, "cat-file", "commit", "HEAD")
	i := bytes.Index(raw, []byte("\n\n"))
	if i < 0 {
		t.Fatalf("cat-file commit HEAD has no header terminator: %q", raw)
	}
	return string(raw[i+2:])
}

func TestWriteQueueSerializes(t *testing.T) {
	q := newWriteQueue()
	var mu sync.Mutex
	var seq []string
	entered := make(chan string, 4)
	releaseA := make(chan struct{})
	var wg sync.WaitGroup

	run := func(name string, block bool) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := q.Do(context.Background(), "serial", func(context.Context) error {
				mu.Lock()
				seq = append(seq, name+" start")
				mu.Unlock()
				entered <- name
				if block {
					<-releaseA
				}
				mu.Lock()
				seq = append(seq, name+" end")
				mu.Unlock()
				return nil
			})
			if err != nil {
				t.Errorf("%s: Do: %v", name, err)
			}
		}()
	}

	run("A", true)
	if got := <-entered; got != "A" {
		t.Fatalf("first fn entered is %q, want A", got)
	}
	run("B", false)
	time.Sleep(40 * time.Millisecond)
	run("C", false)
	time.Sleep(40 * time.Millisecond)
	select {
	case got := <-entered:
		t.Fatalf("%q started while A was still inside the queue", got)
	default:
	}
	close(releaseA)
	for i := 0; i < 2; i++ {
		<-entered
	}
	wg.Wait()

	mu.Lock()
	got := append([]string(nil), seq...)
	mu.Unlock()
	want := []string{"A start", "A end", "B start", "B end", "C start", "C end"}
	if !slices.Equal(got, want) {
		t.Fatalf("queue sequence = %q, want %q", got, want)
	}
}

func TestWriteQueueCancelWaiting(t *testing.T) {
	q := newWriteQueue()
	started := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- q.Do(context.Background(), "first", func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	canceled := make(chan error, 1)
	go func() {
		canceled <- q.Do(ctx, "waiting", func(context.Context) error {
			close(ran)
			return nil
		})
	}()
	cancel()
	err := <-canceled
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrCanceled || ge.Op != "waiting" || ge.ExitCode != -1 {
		t.Fatalf("canceled waiting Do = %#v (%v), want *GitError{Kind: ErrCanceled, Op: waiting, ExitCode: -1}", err, err)
	}
	select {
	case <-ran:
		t.Fatal("canceled waiter entered fn")
	default:
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first Do: %v", err)
	}
	// The queue must still accept work after a canceled waiter.
	if err := q.Do(context.Background(), "after", func(context.Context) error { return nil }); err != nil {
		t.Fatalf("Do after cancellation: %v", err)
	}
}

func TestStageAndUnstageEmptyRepo(t *testing.T) {
	dir := opsInitEmptyRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "a.txt", "a\n")
	writeTestFile(t, dir, "b.txt", "b\n")
	if err := svc.Stage(ctx, rr, []string{"a.txt", "b.txt"}); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	cached := opsCachedFiles(t, dir)
	for _, name := range []string{"a.txt", "b.txt"} {
		if !slices.Contains(cached, name) {
			t.Fatalf("after Stage ls-files = %q, missing %q", cached, name)
		}
	}
	if err := svc.Unstage(ctx, rr, []string{"a.txt", "b.txt"}, false); err != nil {
		t.Fatalf("Unstage without HEAD: %v", err)
	}
	if cached := opsCachedFiles(t, dir); len(cached) != 0 {
		t.Fatalf("after Unstage ls-files = %q, want empty", cached)
	}
	status := testGit(t, dir, "status", "--porcelain", "--untracked-files=all")
	for _, line := range []string{"?? a.txt", "?? b.txt"} {
		if !strings.Contains(status, line) {
			t.Fatalf("after Unstage status = %q, missing %q", status, line)
		}
	}
}

func TestStagePartialAndMultiplePaths(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "seed.txt", "changed\n")
	writeTestFile(t, dir, "new.txt", "new\n")
	if err := svc.Stage(ctx, rr, []string{"seed.txt"}); err != nil {
		t.Fatalf("Stage seed.txt: %v", err)
	}
	if got := testGit(t, dir, "diff", "--cached", "--name-only"); got != "seed.txt" {
		t.Fatalf("staged = %q, want seed.txt", got)
	}
	if got := testGit(t, dir, "diff", "--name-only"); got != "" {
		t.Fatalf("unstaged = %q, want empty after staging seed.txt", got)
	}
	status := testGit(t, dir, "status", "--porcelain", "--untracked-files=all")
	if !strings.Contains(status, "?? new.txt") {
		t.Fatalf("partial staging status = %q, want new.txt untracked", status)
	}
	if err := svc.Stage(ctx, rr, []string{"new.txt"}); err != nil {
		t.Fatalf("Stage new.txt: %v", err)
	}
	if got := testGit(t, dir, "diff", "--cached", "--name-only"); got != "new.txt\nseed.txt" {
		t.Fatalf("staged after second Stage = %q", got)
	}
	// Unstage just one of the two staged paths.
	if err := svc.Unstage(ctx, rr, []string{"new.txt"}, true); err != nil {
		t.Fatalf("Unstage new.txt: %v", err)
	}
	if got := testGit(t, dir, "diff", "--cached", "--name-only"); got != "seed.txt" {
		t.Fatalf("staged after partial Unstage = %q, want seed.txt", got)
	}
}

func TestUnstageWithHead(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "seed.txt", "changed\n")
	if err := svc.Stage(ctx, rr, []string{"seed.txt"}); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if err := svc.Unstage(ctx, rr, []string{"seed.txt"}, true); err != nil {
		t.Fatalf("Unstage with HEAD: %v", err)
	}
	if got := testGit(t, dir, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged after Unstage = %q, want empty", got)
	}
	if got := testGit(t, dir, "diff", "--name-only"); got != "seed.txt" {
		t.Fatalf("unstaged after Unstage = %q, want seed.txt", got)
	}
}

func TestStageUnstageSpecialFileNames(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	names := []string{"-dash.txt", "中 文.txt"}
	if runtime.GOOS != "windows" {
		names = append(names, ":(top)literal.txt")
	}
	for _, name := range names {
		writeTestFile(t, dir, name, "content\n")
	}
	if err := svc.Stage(ctx, rr, names); err != nil {
		t.Fatalf("Stage special names: %v", err)
	}
	cached := opsCachedFiles(t, dir)
	for _, name := range names {
		if !slices.Contains(cached, name) {
			t.Fatalf("ls-files = %q, missing %q", cached, name)
		}
	}
	if err := svc.Unstage(ctx, rr, names, true); err != nil {
		t.Fatalf("Unstage special names: %v", err)
	}
	cached = opsCachedFiles(t, dir)
	for _, name := range names {
		if slices.Contains(cached, name) {
			t.Fatalf("ls-files = %q still contains %q after Unstage", cached, name)
		}
	}
	if runtime.GOOS == "windows" {
		// A colon cannot appear in a Windows file name. With literal pathspecs
		// enabled (plus --), git must treat this as a literal path instead of
		// the :(top) magic pathspec, so the existing literal.txt stays untracked.
		writeTestFile(t, dir, "literal.txt", "literal\n")
		if err := svc.Stage(ctx, rr, []string{":(top)literal.txt"}); err == nil {
			t.Fatal("Stage of literal :(top)literal.txt unexpectedly succeeded on Windows")
		}
		status := testGit(t, dir, "status", "--porcelain", "--untracked-files=all")
		if !strings.Contains(status, "?? literal.txt") {
			t.Fatalf("magic-like path staged literal.txt: %q", status)
		}
	}
}

func TestDiscardRestoresOnlyWorktree(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "seed.txt", "staged version\n")
	if err := svc.Stage(ctx, rr, []string{"seed.txt"}); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	writeTestFile(t, dir, "seed.txt", "working version\n")
	if err := svc.Discard(ctx, rr, []string{"seed.txt"}); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "seed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "staged version\n" {
		t.Fatalf("working tree after Discard = %q, want index content", got)
	}
	if names := testGit(t, dir, "diff", "--cached", "--name-only"); names != "seed.txt" {
		t.Fatalf("index changed by Discard: staged = %q", names)
	}
	if names := testGit(t, dir, "diff", "--name-only"); names != "" {
		t.Fatalf("unstaged changes after Discard = %q, want empty", names)
	}
	// HEAD still has the original seed content; only the index and worktree changed.
	if origin := testGit(t, dir, "show", "HEAD:seed.txt"); origin != "seed" {
		t.Fatalf("HEAD:seed.txt = %q, want seed", origin)
	}
}

func TestDiscardUnstagedRestoresFromIndex(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "seed.txt", "edited\n")
	if err := svc.Discard(ctx, rr, []string{"seed.txt"}); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "seed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "seed\n" {
		t.Fatalf("working tree after Discard = %q, want original seed", got)
	}
	if names := testGit(t, dir, "status", "--porcelain"); names != "" {
		t.Fatalf("status after Discard = %q, want clean", names)
	}
}

func TestDeleteUntrackedFiles(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "notes.txt", "notes\n")
	writeTestFile(t, dir, "sub/nested.txt", "nested\n")
	paths := []string{"notes.txt", "sub/nested.txt"}

	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("seed.txt", link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatalf("os.Symlink: %v", err)
		}
		t.Logf("skipping symlink deletion check: cannot create symlink: %v", err)
	} else {
		paths = append(paths, "link.txt")
	}

	if err := svc.DeleteUntracked(ctx, rr, paths); err != nil {
		t.Fatalf("DeleteUntracked: %v", err)
	}
	for _, p := range paths {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after DeleteUntracked (err=%v)", p, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "seed.txt")); err != nil {
		t.Fatalf("tracked seed.txt was affected: %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, "sub")); err != nil || !info.IsDir() {
		t.Fatalf("parent directory was removed: info=%v err=%v", info, err)
	}
}

func TestDeleteUntrackedRejectsDirectoriesAndEscapes(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "keepdir/inside.txt", "keep\n")
	if err := svc.DeleteUntracked(ctx, rr, []string{"keepdir"}); err == nil {
		t.Fatal("DeleteUntracked accepted a directory")
	}
	if _, err := os.Stat(filepath.Join(dir, "keepdir", "inside.txt")); err != nil {
		t.Fatalf("directory content was removed: %v", err)
	}

	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUntracked(ctx, rr, []string{filepath.ToSlash(outside)}); err == nil {
		t.Fatal("DeleteUntracked accepted an absolute path")
	}
	rel, err := filepath.Rel(dir, outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUntracked(ctx, rr, []string{filepath.ToSlash(rel)}); err == nil {
		t.Fatal("DeleteUntracked accepted a path escaping the work tree")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file was deleted: %v", err)
	}

	// Validation errors must release the queue token.
	writeTestFile(t, dir, "ok.txt", "ok\n")
	if err := svc.DeleteUntracked(ctx, rr, []string{"ok.txt"}); err != nil {
		t.Fatalf("DeleteUntracked valid path after errors: %v", err)
	}
}

func TestCleanGitPathsAndWorktreePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	bad := []string{"", "a\x00b", "/abs/path", "../x", "..", ".", "a/../../x", ".git/config", ".git"}
	if runtime.GOOS == "windows" {
		bad = append(bad, "a\\..\\b", "C:/x", "C:x")
	}
	for _, p := range bad {
		if _, err := cleanGitPaths([]string{p}); err == nil {
			t.Errorf("cleanGitPaths(%q) accepted an unsafe path", p)
		}
	}
	good := map[string]string{
		"a.txt":        "a.txt",
		"dir/file.txt": "dir/file.txt",
		"a/../b.txt":   "b.txt",
		"./sub/./name": "sub/name",
		"中 文.txt":      "中 文.txt",
		"-dash.txt":    "-dash.txt",
	}
	for in, want := range good {
		got, err := cleanGitPaths([]string{in})
		if err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("cleanGitPaths(%q) = %v, %v; want [%q]", in, got, err, want)
		}
	}
	if _, err := worktreePath(root, "../escape.txt"); err == nil {
		t.Fatal("worktreePath accepted an escaping path")
	}
	if _, err := worktreePath(root, "/abs/escape.txt"); err == nil {
		t.Fatal("worktreePath accepted an absolute path")
	}
	got, err := worktreePath(root, "sub/dir/file.txt")
	if err != nil {
		t.Fatalf("worktreePath: %v", err)
	}
	want := filepath.Join(root, "sub", "dir", "file.txt")
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("worktreePath = %q, want %q", got, want)
	}
}

func TestCommitRoundTripsMessageAndAmendKeepsAuthor(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	message := "Title with \"quotes\"\n\n-m looks like an option\n\n- leading dash paragraph\n\nlast paragraph\n"
	writeTestFile(t, dir, "feature.txt", "one\n")
	if err := svc.Stage(ctx, rr, []string{"feature.txt"}); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	beforeFirst := testGit(t, dir, "rev-parse", "HEAD")

	if err := svc.Commit(ctx, rr, message, false); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if got := opsStoredHeadMessage(t, dir); got != message {
		t.Fatalf("stored commit message = %q, want %q", got, message)
	}
	if got := testGit(t, dir, "rev-list", "--count", "HEAD"); got != "2" {
		t.Fatalf("commit count after commit = %q, want 2", got)
	}
	// Amend without staged content only replaces the message.
	authorBeforeAmend := testGit(t, dir, "log", "-1", "--format=%an|%ae|%aI", "HEAD")
	treeBeforeAmend := testGit(t, dir, "rev-parse", "HEAD^{tree}")
	if err := svc.Commit(ctx, rr, "message only amend\n", true); err != nil {
		t.Fatalf("Commit --amend without staged changes: %v", err)
	}
	if got := opsStoredHeadMessage(t, dir); got != "message only amend\n" {
		t.Fatalf("message-only amend stored %q", got)
	}
	if got := testGit(t, dir, "rev-list", "--count", "HEAD"); got != "2" {
		t.Fatalf("commit count after message-only amend = %q, want 2", got)
	}
	if got := testGit(t, dir, "rev-parse", "HEAD^{tree}"); got != treeBeforeAmend {
		t.Fatalf("message-only amend changed the tree: %s -> %s", treeBeforeAmend, got)
	}

	writeTestFile(t, dir, "feature.txt", "two\n")
	if err := svc.Stage(ctx, rr, []string{"feature.txt"}); err != nil {
		t.Fatalf("Stage before amend: %v", err)
	}
	amended := "amended subject\n\nnew body\n"
	if err := svc.Commit(ctx, rr, amended, true); err != nil {
		t.Fatalf("Commit --amend: %v", err)
	}
	if got := opsStoredHeadMessage(t, dir); got != amended {
		t.Fatalf("amended stored message = %q, want %q", got, amended)
	}
	if got := testGit(t, dir, "rev-list", "--count", "HEAD"); got != "2" {
		t.Fatalf("commit count after amend = %q, want 2 (amend must not add a commit)", got)
	}
	if got := testGit(t, dir, "log", "-1", "--format=%an|%ae|%aI", "HEAD"); got != authorBeforeAmend {
		t.Fatalf("amend changed author: got %q, want %q", got, authorBeforeAmend)
	}
	if got := testGit(t, dir, "rev-parse", "HEAD"); got == beforeFirst {
		t.Fatalf("amend did not replace the commit (%s)", got)
	}
}

func TestCommitNothingToDo(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	before := testGit(t, dir, "rev-parse", "HEAD")

	for _, message := range []string{"message without changes\n", "   \n\t"} {
		err := svc.Commit(ctx, rr, message, false)
		var ge *GitError
		if !errors.As(err, &ge) || ge.Kind != ErrNothingToDo {
			t.Fatalf("Commit(%q) err = %#v (%v), want ErrNothingToDo", message, err, err)
		}
	}
	if got := testGit(t, dir, "rev-parse", "HEAD"); got != before {
		t.Fatalf("failed Commit changed HEAD: %s -> %s", before, got)
	}
}

func TestCommitFirstCommit(t *testing.T) {
	dir := opsInitEmptyRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, dir, "first.txt", "first\n")
	if err := svc.Stage(ctx, rr, []string{"first.txt"}); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if err := svc.Commit(ctx, rr, "first\n", false); err != nil {
		t.Fatalf("Commit first: %v", err)
	}
	if got := testGit(t, dir, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("commit count = %q, want 1", got)
	}
	if got := opsStoredHeadMessage(t, dir); got != "first\n" {
		t.Fatalf("stored message = %q", got)
	}
}

func TestHeadMessage(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	got, err := svc.HeadMessage(ctx, rr)
	if err != nil {
		t.Fatalf("HeadMessage: %v", err)
	}
	if want := opsStoredHeadMessage(t, dir); got != want {
		t.Fatalf("HeadMessage = %q, want stored message %q", got, want)
	}

	message := "multi line\n\nbody\n"
	writeTestFile(t, dir, "seed.txt", "changed\n")
	if err := svc.Stage(ctx, rr, []string{"seed.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Commit(ctx, rr, message, false); err != nil {
		t.Fatal(err)
	}
	got, err = svc.HeadMessage(ctx, rr)
	if err != nil {
		t.Fatalf("HeadMessage after commit: %v", err)
	}
	if got != message {
		t.Fatalf("HeadMessage = %q, want %q", got, message)
	}
}

func TestBranchNameError(t *testing.T) {
	cases := []struct{ name, want string }{
		{"", "请输入分支名称"},
		{"   ", "请输入分支名称"},
		{"-bad", "分支名称不能以 - 开头"},
		{"bad name", "分支名称包含无效字符"},
		{"bad\tname", "分支名称包含无效字符"},
		{"bad\nname", "分支名称包含无效字符"},
		{"bad~name", "分支名称包含无效字符"},
		{"bad^name", "分支名称包含无效字符"},
		{"bad:name", "分支名称包含无效字符"},
		{"bad?name", "分支名称包含无效字符"},
		{"bad*name", "分支名称包含无效字符"},
		{"bad[name", "分支名称包含无效字符"},
		{"bad\\name", "分支名称包含无效字符"},
		{"bad..name", "分支名称包含无效字符"},
		{"bad@{name", "分支名称包含无效字符"},
		{"@", "分支名称包含无效字符"},
		{".hidden", "分支名称包含无效字符"},
		{"trailing.", "分支名称包含无效字符"},
		{"/leading", "分支名称包含无效字符"},
		{"trailing/", "分支名称包含无效字符"},
		{"double//slash", "分支名称包含无效字符"},
		{"name.lock", "分支名称包含无效字符"},
		{"feature/login", ""},
		{"中文分支", ""},
		{"v1.2.3", ""},
		{"  feature/trimmed  ", ""},
	}
	for _, c := range cases {
		if got := branchNameError(c.name); got != c.want {
			t.Errorf("branchNameError(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBranchCreateKeepsCurrentBranch(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	c1 := testGit(t, dir, "rev-parse", "HEAD")

	if err := svc.CreateBranch(ctx, rr, "feature", ""); err != nil {
		t.Fatalf("CreateBranch feature: %v", err)
	}
	if cur := testGit(t, dir, "branch", "--show-current"); cur != "main" {
		t.Fatalf("current branch after create = %q, want main", cur)
	}
	if tip := testGit(t, dir, "rev-parse", "feature"); tip != c1 {
		t.Fatalf("feature = %s, want %s", tip, c1)
	}

	writeTestFile(t, dir, "second.txt", "two\n")
	c2 := opsCommitAll(t, dir, "second")
	if err := svc.CreateBranch(ctx, rr, "from-hash", c1); err != nil {
		t.Fatalf("CreateBranch from hash: %v", err)
	}
	if tip := testGit(t, dir, "rev-parse", "from-hash"); tip != c1 {
		t.Fatalf("from-hash = %s, want %s", tip, c1)
	}
	if err := svc.CreateBranch(ctx, rr, "from-branch", "feature"); err != nil {
		t.Fatalf("CreateBranch from branch: %v", err)
	}
	if tip := testGit(t, dir, "rev-parse", "from-branch"); tip != c1 {
		t.Fatalf("from-branch = %s, want %s", tip, c1)
	}
	if got := testGit(t, dir, "branch", "--show-current"); got != "main" {
		t.Fatalf("current branch after creates = %q, want main", got)
	}
	if got := testGit(t, dir, "rev-parse", "HEAD"); got != c2 {
		t.Fatalf("HEAD moved to %s, want %s", got, c2)
	}

	if err := svc.CreateBranch(ctx, rr, "bad name", ""); err == nil {
		t.Fatal("CreateBranch accepted an invalid name")
	}
	if opsGitErr(dir, "rev-parse", "--verify", "refs/heads/bad name") == nil {
		t.Fatal("invalid branch was created")
	}
}

func TestCheckoutBranchAndCommit(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	c1 := testGit(t, dir, "rev-parse", "HEAD")
	testGit(t, dir, "branch", "other")
	writeTestFile(t, dir, "second.txt", "two\n")
	c2 := opsCommitAll(t, dir, "second")

	if err := svc.CheckoutBranch(ctx, rr, "other"); err != nil {
		t.Fatalf("CheckoutBranch: %v", err)
	}
	if got := testGit(t, dir, "branch", "--show-current"); got != "other" {
		t.Fatalf("branch after checkout = %q, want other", got)
	}
	if got := testGit(t, dir, "rev-parse", "HEAD"); got != c1 {
		t.Fatalf("HEAD after checkout = %s, want %s", got, c1)
	}

	if err := svc.CheckoutCommit(ctx, rr, c2); err != nil {
		t.Fatalf("CheckoutCommit: %v", err)
	}
	if got := testGit(t, dir, "rev-parse", "HEAD"); got != c2 {
		t.Fatalf("detached HEAD = %s, want %s", got, c2)
	}
	if got := testGit(t, dir, "branch", "--show-current"); got != "" {
		t.Fatalf("branch after detached checkout = %q, want empty", got)
	}
	if opsGitErr(dir, "symbolic-ref", "-q", "HEAD") == nil {
		t.Fatal("HEAD is not detached after CheckoutCommit")
	}

	if err := svc.CheckoutBranch(ctx, rr, "main"); err != nil {
		t.Fatalf("CheckoutBranch main: %v", err)
	}
	if got := testGit(t, dir, "rev-parse", "HEAD"); got != c2 {
		t.Fatalf("HEAD after returning to main = %s, want %s", got, c2)
	}

	if err := svc.CheckoutBranch(ctx, rr, "does-not-exist"); err == nil {
		t.Fatal("CheckoutBranch accepted a missing branch")
	}
	if got := testGit(t, dir, "branch", "--show-current"); got != "main" {
		t.Fatalf("failed checkout changed branch to %q", got)
	}
}

func TestCheckoutBlockedByDirtyWorktree(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	c1 := testGit(t, dir, "rev-parse", "HEAD")
	testGit(t, dir, "branch", "older")
	writeTestFile(t, dir, "seed.txt", "main version\n")
	c2 := opsCommitAll(t, dir, "main change")
	_ = c2
	writeTestFile(t, dir, "seed.txt", "dirty local version\n")

	for name, fn := range map[string]func() error{
		"CheckoutBranch": func() error { return svc.CheckoutBranch(ctx, rr, "older") },
		"CheckoutCommit": func() error { return svc.CheckoutCommit(ctx, rr, c1) },
	} {
		err := fn()
		var ge *GitError
		if !errors.As(err, &ge) || ge.Kind != ErrDirtyOverwrite {
			t.Fatalf("%s dirty error = %#v (%v), want ErrDirtyOverwrite", name, err, err)
		}
		if got := testGit(t, dir, "branch", "--show-current"); got != "main" {
			t.Fatalf("%s changed branch to %q despite dirty error", name, got)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "seed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "dirty local version\n" {
		t.Fatalf("dirty local content lost: %q", data)
	}
}

func TestCheckoutRemoteUsesDWIM(t *testing.T) {
	f := newRemoteFixture(t)
	ctx := context.Background()
	testGit(t, f.a, "switch", "-q", "-c", "feature")
	writeTestFile(t, f.a, "seed.txt", "feature version\n")
	opsCommitAll(t, f.a, "feature change")
	testGit(t, f.a, "push", "-q", "-u", "origin", "feature")
	testGit(t, f.a, "switch", "-q", "main")
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	if err := svc.Fetch(ctx, rrB); err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	writeTestFile(t, f.b, "seed.txt", "dirty local\n")
	err := svc.CheckoutRemote(ctx, rrB, "origin/feature")
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrDirtyOverwrite {
		t.Fatalf("dirty CheckoutRemote err = %#v (%v), want ErrDirtyOverwrite", err, err)
	}
	if got := testGit(t, f.b, "branch", "--show-current"); got != "main" {
		t.Fatalf("dirty CheckoutRemote changed branch to %q", got)
	}
	testGit(t, f.b, "restore", "--", "seed.txt")

	if err := svc.CheckoutRemote(ctx, rrB, "origin/feature"); err != nil {
		t.Fatalf("CheckoutRemote: %v", err)
	}
	if got := testGit(t, f.b, "branch", "--show-current"); got != "feature" {
		t.Fatalf("branch after CheckoutRemote = %q, want feature", got)
	}
	if got := testGit(t, f.b, "rev-parse", "--abbrev-ref", "feature@{upstream}"); got != "origin/feature" {
		t.Fatalf("upstream after CheckoutRemote = %q, want origin/feature", got)
	}
	if got := testGit(t, f.b, "rev-parse", "HEAD"); got != testGit(t, f.a, "rev-parse", "feature") {
		t.Fatalf("feature HEAD = %s, want remote feature commit", got)
	}
}

func TestDeleteBranchUnmergedThenForce(t *testing.T) {
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	testGit(t, dir, "branch", "wip")
	if err := svc.CheckoutBranch(ctx, rr, "wip"); err != nil {
		t.Fatalf("CheckoutBranch wip: %v", err)
	}
	writeTestFile(t, dir, "wip.txt", "wip\n")
	opsCommitAll(t, dir, "wip work")
	if err := svc.CheckoutBranch(ctx, rr, "main"); err != nil {
		t.Fatalf("CheckoutBranch main: %v", err)
	}

	err := svc.DeleteBranch(ctx, rr, "wip", false)
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrBranchUnmerged {
		t.Fatalf("DeleteBranch unmerged err = %#v (%v), want ErrBranchUnmerged", err, err)
	}
	if opsGitErr(dir, "rev-parse", "--verify", "refs/heads/wip") != nil {
		t.Fatal("unmerged branch was deleted without force")
	}
	if err := svc.DeleteBranch(ctx, rr, "wip", true); err != nil {
		t.Fatalf("DeleteBranch force: %v", err)
	}
	if opsGitErr(dir, "rev-parse", "--verify", "refs/heads/wip") == nil {
		t.Fatal("forced delete left the branch")
	}

	// The service must not silently switch away from the current branch.
	if err := svc.DeleteBranch(ctx, rr, "main", false); err == nil {
		t.Fatal("DeleteBranch deleted the current branch")
	}
	if got := testGit(t, dir, "branch", "--show-current"); got != "main" {
		t.Fatalf("current branch after refused delete = %q", got)
	}
}

func TestPushPlan(t *testing.T) {
	head := BranchInfo{Name: "main", HasHead: true}
	cases := []struct {
		name    string
		branch  BranchInfo
		remotes []string
		args    []string
		blocked string
	}{
		{"upstream", BranchInfo{Name: "topic", HasHead: true, Upstream: "origin/topic"}, []string{"origin"}, []string{"push"}, ""},
		{"origin", BranchInfo{Name: "topic", HasHead: true}, []string{"origin", "mirror"}, []string{"push", "-u", "origin", "topic"}, ""},
		{"unique", BranchInfo{Name: "topic", HasHead: true}, []string{"mirror"}, []string{"push", "-u", "mirror", "topic"}, ""},
		{"many-without-origin", BranchInfo{Name: "topic", HasHead: true}, []string{"mirror", "other"}, nil, "存在多个远程，请先在终端设置上游（M2 提供选择）"},
		{"no-remotes", head, nil, nil, "没有配置远程仓库"},
		{"no-head", BranchInfo{Name: "main"}, []string{"origin"}, nil, "当前不在可推送的分支上"},
		{"detached", BranchInfo{Name: "main", HasHead: true, Detached: true}, []string{"origin"}, nil, "当前不在可推送的分支上"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args, blocked := pushArgsFor(c.branch, c.remotes)
			if blocked != c.blocked {
				t.Fatalf("blocked = %q, want %q", blocked, c.blocked)
			}
			if !slices.Equal(args, c.args) {
				t.Fatalf("args = %q, want %q", args, c.args)
			}
		})
	}
}

func TestPushBlockedDoesNotRunGit(t *testing.T) {
	svc := newGitService(newGitRunner())
	svc.g.exe = filepath.Join(t.TempDir(), "git-does-not-exist")
	err := svc.Push(context.Background(), RepoInfo{Root: t.TempDir()},
		BranchInfo{Name: "topic", HasHead: true}, []string{"a", "b"})
	var ge *GitError
	if !errors.As(err, &ge) {
		t.Fatalf("blocked Push err = %v, want *GitError", err)
	}
	if ge.Kind == ErrGitMissing {
		t.Fatal("blocked Push tried to run git")
	}
	if ge.Stderr != "存在多个远程，请先在终端设置上游（M2 提供选择）" || ge.Op != "push" {
		t.Fatalf("blocked Push err = %#v, want blocked message with Op push", ge)
	}
}

func TestPushFirstUseSetsUpstream(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	testGit(t, f.b, "branch", "topic")
	if err := svc.CheckoutBranch(ctx, rrB, "topic"); err != nil {
		t.Fatalf("CheckoutBranch topic: %v", err)
	}
	if err := svc.Push(ctx, rrB, BranchInfo{Name: "topic", HasHead: true}, []string{"origin"}); err != nil {
		t.Fatalf("first Push: %v", err)
	}
	if got := testGit(t, f.b, "rev-parse", "--abbrev-ref", "topic@{upstream}"); got != "origin/topic" {
		t.Fatalf("upstream after first Push = %q, want origin/topic", got)
	}
	if opsGitErr(f.bare, "show-ref", "--verify", "--quiet", "refs/heads/topic") != nil {
		t.Fatal("first Push did not create the remote branch")
	}
	// The now-established upstream selects plain `git push`.
	if err := svc.Push(ctx, rrB, BranchInfo{Name: "topic", HasHead: true, Upstream: "origin/topic"}, []string{"origin"}); err != nil {
		t.Fatalf("Push with upstream: %v", err)
	}
}

func TestPushUniqueRemoteWithoutOrigin(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	testGit(t, f.b, "branch", "solo")
	if err := svc.CheckoutBranch(ctx, rrB, "solo"); err != nil {
		t.Fatalf("CheckoutBranch solo: %v", err)
	}
	testGit(t, f.b, "remote", "rename", "origin", "mirror")
	if err := svc.Push(ctx, rrB, BranchInfo{Name: "solo", HasHead: true}, []string{"mirror"}); err != nil {
		t.Fatalf("Push to unique remote: %v", err)
	}
	if got := testGit(t, f.b, "rev-parse", "--abbrev-ref", "solo@{upstream}"); got != "mirror/solo" {
		t.Fatalf("upstream = %q, want mirror/solo", got)
	}
	if opsGitErr(f.bare, "show-ref", "--verify", "--quiet", "refs/heads/solo") != nil {
		t.Fatal("Push to unique remote did not create the remote branch")
	}
}

func TestPushNonFastForward(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, f.a, "seed.txt", "a-side\n")
	aHead := opsCommitAll(t, f.a, "a side")
	testGit(t, f.a, "push", "-q", "origin", "main")
	bHead := testGit(t, f.b, "rev-parse", "HEAD")

	err := svc.Push(ctx, rrB, BranchInfo{Name: "main", HasHead: true, Upstream: "origin/main"}, []string{"origin"})
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrNonFastForward {
		t.Fatalf("Push non-fast-forward err = %#v (%v), want ErrNonFastForward", err, err)
	}
	if got := testGit(t, f.b, "rev-parse", "HEAD"); got != bHead {
		t.Fatalf("rejected Push moved local HEAD: %s -> %s", bHead, got)
	}
	if got := testGit(t, f.bare, "rev-parse", "refs/heads/main"); got != aHead {
		t.Fatalf("rejected Push changed remote main: %s, want %s", got, aHead)
	}
}

func TestFetchUpdatesAndPrunes(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	testGit(t, f.a, "branch", "feature")
	testGit(t, f.a, "push", "-q", "origin", "feature")
	writeTestFile(t, f.a, "remote-new.txt", "new\n")
	aHead := opsCommitAll(t, f.a, "remote new commit")
	testGit(t, f.a, "push", "-q", "origin", "main")

	if err := svc.Fetch(ctx, rrB); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got := testGit(t, f.b, "rev-parse", "refs/remotes/origin/main"); got != aHead {
		t.Fatalf("remote main after Fetch = %s, want %s", got, aHead)
	}
	if opsGitErr(f.b, "rev-parse", "--verify", "refs/remotes/origin/feature") != nil {
		t.Fatal("Fetch did not create refs/remotes/origin/feature")
	}
	if opsGitErr(f.bare, "branch", "-D", "feature") != nil {
		t.Fatal("could not delete feature branch on bare remote")
	}
	if err := svc.Fetch(ctx, rrB); err != nil {
		t.Fatalf("Fetch after prune: %v", err)
	}
	if opsGitErr(f.b, "rev-parse", "--verify", "refs/remotes/origin/feature") == nil {
		t.Fatal("Fetch did not prune the deleted remote branch")
	}
}

func TestFetchCanceled(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := svc.Fetch(ctx, rrB)
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrCanceled {
		t.Fatalf("canceled Fetch err = %#v (%v), want ErrCanceled", err, err)
	}
	// The queue is not stuck after a canceled network write.
	if err := svc.Fetch(context.Background(), rrB); err != nil {
		t.Fatalf("Fetch after canceled one: %v", err)
	}
}

func TestPullFastForward(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	before := testGit(t, f.b, "rev-parse", "HEAD")

	writeTestFile(t, f.a, "from-a.txt", "from a\n")
	aHead := opsCommitAll(t, f.a, "from a")
	testGit(t, f.a, "push", "-q", "origin", "main")

	if err := svc.Pull(ctx, rrB); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if got := testGit(t, f.b, "rev-parse", "HEAD"); got != aHead {
		t.Fatalf("HEAD after Pull = %s, want %s", got, aHead)
	}
	if got := testGit(t, f.b, "rev-parse", "HEAD"); got == before {
		t.Fatal("Pull did not move HEAD")
	}
	if _, err := os.Stat(filepath.Join(f.b, "from-a.txt")); err != nil {
		t.Fatalf("pulled file missing: %v", err)
	}
}

func TestPullConflict(t *testing.T) {
	f := newRemoteFixture(t)
	rrB := opsRepoAt(t, f.b)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	writeTestFile(t, f.b, "seed.txt", "b side\n")
	opsCommitAll(t, f.b, "b change")
	writeTestFile(t, f.a, "seed.txt", "a side\n")
	opsCommitAll(t, f.a, "a change")
	testGit(t, f.a, "push", "-q", "origin", "main")

	err := svc.Pull(ctx, rrB)
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrConflict {
		t.Fatalf("conflicting Pull err = %#v (%v), want ErrConflict", err, err)
	}
	meta, err := loadMeta(ctx, newGitRunner(), rrB)
	if err != nil {
		t.Fatalf("loadMeta after conflict: %v", err)
	}
	found := false
	for _, c := range meta.Changes {
		if c.Path == "seed.txt" && c.Conflict {
			found = true
		}
	}
	if !found {
		t.Fatalf("loadMeta changes after conflict = %+v, want a conflict entry for seed.txt", meta.Changes)
	}
}

type opsRemoteFixture struct {
	bare string
	a    string
	b    string
}

// newRemoteFixture builds a local bare remote and two clones with a seed
// commit pushed from clone a and main tracking origin/main in both clones.
func newRemoteFixture(t *testing.T) opsRemoteFixture {
	t.Helper()
	base := t.TempDir()
	bare := filepath.Join(base, "remote.git")
	testGit(t, base, "init", "--bare", "-q", bare)
	testGit(t, bare, "symbolic-ref", "HEAD", "refs/heads/main")

	a := filepath.Join(base, "a")
	testGit(t, base, "clone", "-q", bare, a)
	opsConfigureGitUser(t, a)
	writeTestFile(t, a, "seed.txt", "seed\n")
	testGit(t, a, "add", "--", "seed.txt")
	testGit(t, a, "commit", "-qm", "seed")
	testGit(t, a, "push", "-q", "-u", "origin", "main")

	b := filepath.Join(base, "b")
	testGit(t, base, "clone", "-q", bare, b)
	opsConfigureGitUser(t, b)
	return opsRemoteFixture{bare: bare, a: a, b: b}
}
