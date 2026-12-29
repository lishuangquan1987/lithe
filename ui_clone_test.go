package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCloneRequestValidationAndDerivedName(t *testing.T) {
	parent := t.TempDir()
	for _, tc := range []struct{ url, want string }{
		{"https://example.invalid/org/lithe.git", "lithe"},
		{"git@example.invalid:org/lithe.git", "lithe"},
		{"/tmp/repos/mirror.git", "mirror"},
		{"https://example.invalid/org/", "org"},
	} {
		if got := cloneDirNameFromURL(tc.url); got != tc.want {
			t.Fatalf("derived name for %q = %q, want %q", tc.url, got, tc.want)
		}
	}
	if msg := cloneInputsReason("https://example.invalid/org/repo.git", "relative/dir", ""); msg == "" {
		t.Fatal("relative target directory accepted")
	}
	if msg := cloneInputsReason("https://example.invalid/org/repo.git", parent, "../escape"); msg == "" {
		t.Fatal("directory name with traversal accepted")
	}
	if msg := cloneInputsReason("https://example.invalid/org/repo.git", parent, "a/b"); msg == "" {
		t.Fatal("directory name with slash accepted")
	}
	if msg := cloneInputsReason("not a url", parent, "good"); msg == "" {
		t.Fatal("invalid clone URL accepted")
	}
	if msg := cloneInputsReason("https://example.invalid/org/repo.git", parent, ""); msg != "" {
		t.Fatalf("valid clone inputs rejected: %s", msg)
	}
	req, err := validateCloneRequest("https://example.invalid/org/repo.git", parent, "")
	if err != nil {
		t.Fatal(err)
	}
	if req.DirName != "repo" || req.Destination() != filepath.Join(parent, "repo") {
		t.Fatalf("normalized clone request = %+v", req)
	}
}

func TestCloneRealBareRepoAndProgress(t *testing.T) {
	fixture := newRemoteFixture(t)
	testGit(t, fixture.a, "branch", "topic")
	testGit(t, fixture.a, "push", "-q", "origin", "topic")
	parent := t.TempDir()
	g := newGitRunner()
	var lines []string
	rr, err := cloneGitRepository(context.Background(), g,
		CloneRequest{URL: fixture.bare, ParentDir: parent},
		func(line string) { lines = append(lines, line) })
	if err != nil {
		t.Fatalf("cloneGitRepository: %v", err)
	}
	dest := filepath.Join(parent, "remote")
	if rr.Root != dest {
		t.Fatalf("cloned root = %q, want %q", rr.Root, dest)
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatalf("cloned repo lacks .git: %v", err)
	}
	if got := testGit(t, dest, "remote"); got != "origin" {
		t.Fatalf("origin missing in clone: %q", got)
	}
	if got := testGit(t, dest, "rev-parse", "HEAD"); got != testGit(t, fixture.a, "rev-parse", "HEAD") {
		t.Fatalf("cloned HEAD %q != source HEAD", got)
	}
	if len(lines) == 0 {
		t.Fatal("clone callback received no progress lines")
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Cloning into") && !strings.Contains(joined, "Receiving objects") {
		t.Fatalf("progress did not look like git clone output: %q", joined)
	}
	heads, err := probeCloneSource(context.Background(), g, fixture.bare)
	if err != nil {
		t.Fatalf("probeCloneSource: %v", err)
	}
	if !slices.Contains(heads, "main") || !slices.Contains(heads, "topic") || !slices.IsSorted(heads) {
		t.Fatalf("probed heads = %v", heads)
	}
	parsed := parseLsRemoteHeads([]byte("aaaa\trefs/heads/topic\nbbbb\trefs/heads/main\ncccc\tHEAD\n"))
	if !slices.Equal(parsed, []string{"main", "topic"}) {
		t.Fatalf("parseLsRemoteHeads = %v", parsed)
	}
}

func TestCloneRelativeLocalURLResolvesAgainstOriginalParent(t *testing.T) {
	for _, tc := range []struct {
		name, sourceRel, dirName string
	}{
		{"dot relative", "./source.git", "from-dot"},
		{"parent relative", "../source.git", "from-parent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			parent := filepath.Join(base, "work")
			if err := os.MkdirAll(parent, 0o755); err != nil {
				t.Fatal(err)
			}
			sourceRoot := filepath.Join(parent, "source.git")
			if strings.HasPrefix(tc.sourceRel, "../") {
				sourceRoot = filepath.Join(base, "source.git")
			}
			seed := newTestRepo(t)
			testGit(t, base, "clone", "--bare", "-q", seed, sourceRoot)
			seedHead := testGit(t, seed, "rev-parse", "HEAD")
			rr, err := cloneGitRepository(context.Background(), newGitRunner(),
				CloneRequest{URL: tc.sourceRel, ParentDir: parent, DirName: tc.dirName}, nil)
			if err != nil {
				t.Fatalf("clone relative URL %q: %v", tc.sourceRel, err)
			}
			dest := filepath.Join(parent, tc.dirName)
			if rr.Root != dest {
				t.Fatalf("cloned root = %q, want %q", rr.Root, dest)
			}
			if got := testGit(t, dest, "rev-parse", "HEAD"); got != seedHead {
				t.Fatalf("cloned HEAD = %q, want %q", got, seedHead)
			}
		})
	}
}

func TestCloneCancelAndFailureCleanup(t *testing.T) {
	ctx := context.Background()
	g := newGitRunner()

	// A cancelled clone must report ErrCanceled and remove the fresh target.
	parent := t.TempDir()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := cloneGitRepository(canceled, g, CloneRequest{URL: "https://example.invalid/nope.git", ParentDir: parent}, nil)
	if err == nil {
		t.Fatal("cancelled clone returned success")
	}
	if kind, _ := gitErrorKind(err); kind != ErrCanceled {
		t.Fatalf("cancelled clone kind = %v err=%v", kind, err)
	}
	if _, statErr := os.Stat(filepath.Join(parent, "nope")); !os.IsNotExist(statErr) {
		t.Fatalf("cancelled clone left destination: %v", statErr)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("cancelled clone left temp entries: %v err=%v", entries, err)
	}

	// A real clone failure (missing local source) also leaves no partial dir.
	parent2 := t.TempDir()
	missing := filepath.Join(parent2, "missing.git")
	_, err = cloneGitRepository(ctx, g, CloneRequest{URL: missing, ParentDir: parent2}, nil)
	if err == nil {
		t.Fatal("clone of a missing source succeeded")
	}
	if _, statErr := os.Stat(filepath.Join(parent2, "missing")); !os.IsNotExist(statErr) {
		t.Fatalf("failed clone left destination: %v", statErr)
	}
	if entries, err := os.ReadDir(parent2); err != nil || len(entries) != 0 {
		t.Fatalf("failed clone left temp entries: %v err=%v", entries, err)
	}

	// An existing destination is refused before git runs, and is not deleted.
	parent3 := t.TempDir()
	dest := filepath.Join(parent3, "taken")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dest, "keep.txt")
	if err := os.WriteFile(marker, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = cloneGitRepository(ctx, g, CloneRequest{URL: "https://example.invalid/x.git", ParentDir: parent3, DirName: "taken"}, nil)
	if err == nil || !strings.Contains(readableError(err), "已存在") {
		t.Fatalf("existing destination error = %v", err)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "mine" {
		t.Fatalf("existing destination was modified: %q %v", b, err)
	}
}

func TestCloneDestinationAppearingMidCloneIsNotDeleted(t *testing.T) {
	fixture := newRemoteFixture(t)
	parent := t.TempDir()
	final := filepath.Join(parent, "remote")
	created := false
	_, err := cloneGitRepository(context.Background(), newGitRunner(),
		CloneRequest{URL: fixture.bare, ParentDir: parent},
		func(string) {
			if created {
				return
			}
			created = true
			if err := os.Mkdir(final, 0o755); err != nil {
				return
			}
			_ = os.WriteFile(filepath.Join(final, "owned-by-other.txt"), []byte("keep me"), 0o644)
		})
	if err == nil {
		t.Fatal("clone replaced a destination that appeared during the operation")
	}
	if !created {
		t.Fatal("clone produced no progress before completion; race was not exercised")
	}
	if !strings.Contains(readableError(err), "已存在") {
		t.Fatalf("destination race error = %v", err)
	}
	if b, statErr := os.ReadFile(filepath.Join(final, "owned-by-other.txt")); statErr != nil || string(b) != "keep me" {
		t.Fatalf("destination appearing during clone was changed: %q err=%v", b, statErr)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 || entries[0].Name() != "remote" {
		t.Fatalf("failed clone left temp entries beside destination: %v err=%v", entries, err)
	}
}

func TestCloneStderrLargeKeepsFinalFatal(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	t.Setenv("LITHE_GITX_CLONE_STDERR", "tail")
	t.Setenv("LITHE_GITX_CLONE_STDERR_BYTES", "90000")
	t.Setenv("LITHE_GITX_CLONE_FATAL", "fatal: Authentication failed for 'https://alice:s3cret@example.invalid/repo.git'\n")
	parent := t.TempDir()
	err := runGitClone(context.Background(), g,
		CloneRequest{URL: "https://example.invalid/repo.git", ParentDir: parent, DirName: "repo"}, nil)
	if err == nil {
		t.Fatal("failing clone returned success")
	}
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrAuth {
		t.Fatalf("large stderr lost final fatal classification: kind=%v stderr=%q", ge.Kind, ge.Stderr)
	}
	if !strings.Contains(ge.Stderr, "Authentication failed") {
		t.Fatalf("stderr tail lacks final fatal: %q", ge.Stderr)
	}
	if !strings.Contains(ge.Stderr, "截断") {
		t.Fatalf("stderr truncation marker missing: %q", ge.Stderr)
	}
	if strings.Contains(ge.Stderr, "s3cret") {
		t.Fatalf("stderr tail leaked credentials: %q", ge.Stderr)
	}
}

func TestCloneDialogDefersFilesystemValidationToHook(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "welcome", func() bool { return tt.HasText("克隆仓库…") })
	parityDialogs.Clone(a, Meta{})
	waitDialogUntil(t, tt, "clone dialog open", func() bool { return a.dialogs().clone.open.Peek() })
	st := a.dialogs().clone
	missingParent := filepath.Join(t.TempDir(), "does-not-exist")
	st.url.Set("https://example.invalid/org/repo.git")
	st.parent.Set(missingParent)
	hookCalled := make(chan CloneRequest, 1)
	a.hooks.cloneRepo = func(_ context.Context, _ *gitRunner, req CloneRequest, _ func(string)) (RepoInfo, error) {
		hookCalled <- req
		return RepoInfo{}, cloneGitError("clone", "目标目录不存在："+req.ParentDir)
	}
	tt.Frame()
	tt.Frame()
	if anyDisabledButton(tt, "克隆") {
		t.Fatalf("syntax-valid clone with absent directory was disabled on the UI thread: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "克隆")
	waitTesterUntil(t, tt, "background clone hook called", func() bool { return len(hookCalled) == 1 })
	req := <-hookCalled
	if req.ParentDir != missingParent || req.DirName != "repo" {
		t.Fatalf("clone hook request = %+v", req)
	}
	waitTesterUntil(t, tt, "filesystem validation reported inline", func() bool {
		return tt.HasText("目标目录不存在")
	})
}

func TestCloneTimeoutMessageUsesSixHundredSeconds(t *testing.T) {
	err := &GitError{Kind: ErrTimeout, Op: "clone"}
	spec := explainGitError("克隆仓库", err, "")
	if !strings.Contains(spec.Summary, "600 秒") || strings.Contains(spec.Summary, "120 秒") {
		t.Fatalf("clone timeout summary = %q", spec.Summary)
	}
	if got := readableError(err); !strings.Contains(got, "600 秒") {
		t.Fatalf("clone timeout readable error = %q", got)
	}
	if got := explainGitError("拉取", &GitError{Kind: ErrTimeout, Op: "pull"}, "").Summary; !strings.Contains(got, "120 秒") {
		t.Fatalf("ordinary network timeout summary changed: %q", got)
	}
}

func TestCloneDialogProgressAndCancel(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "welcome", func() bool { return tt.HasText("克隆仓库…") })

	if parityDialogs.Clone == nil {
		t.Fatal("clone dialog hook was not installed")
	}
	parityDialogs.Clone(a, Meta{})
	waitDialogUntil(t, tt, "clone dialog open", func() bool { return a.dialogs().clone.open.Peek() && tt.HasText("来源 URL") })
	st := a.dialogs().clone
	parent := t.TempDir()
	st.url.Set("https://example.invalid/org/repo.git")
	st.parent.Set(parent)
	tt.Frame()
	tt.Frame()
	if anyDisabledButton(tt, "克隆") {
		t.Fatalf("clone button disabled for valid inputs: %q", tt.Texts())
	}

	ctxSeen := make(chan context.Context, 1)
	progressSeen := make(chan string, 1)
	a.hooks.cloneRepo = func(ctx context.Context, _ *gitRunner, req CloneRequest, onProgress func(string)) (RepoInfo, error) {
		if req.Destination() != filepath.Join(parent, "repo") {
			return RepoInfo{}, errors.New("wrong destination: " + req.Destination())
		}
		onProgress("Receiving objects: 42% (42/100)")
		progressSeen <- "Receiving objects: 42% (42/100)"
		ctxSeen <- ctx
		<-ctx.Done()
		return RepoInfo{}, ctx.Err()
	}
	clickRoleButton(t, tt, "克隆")
	waitDialogUntil(t, tt, "progress displayed", func() bool { return tt.HasText("Receiving objects: 42% (42/100)") })
	waitDialogUntil(t, tt, "clone context visible", func() bool { return a.busyCount.Peek() > 0 })
	ctx := <-ctxSeen
	<-progressSeen
	clickRoleButton(t, tt, "取消")
	waitDialogUntil(t, tt, "clone canceled", func() bool { return a.busyCount.Peek() == 0 })
	select {
	case <-ctx.Done():
	default:
		t.Fatal("cancel button did not cancel the clone context")
	}
	if st.open.Peek() {
		t.Fatal("cancel did not close the clone dialog")
	}
	if a.repoPath.Peek() != "" || len(a.openRepos.Peek()) != 0 {
		t.Fatalf("cancelled clone was registered: path=%q tabs=%v", a.repoPath.Peek(), a.openRepos.Peek())
	}
}

func TestCloneDialogFailureStaysInlineAndDoesNotOpenRepo(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "welcome", func() bool { return tt.HasText("克隆仓库…") })
	parityDialogs.Clone(a, Meta{})
	waitDialogUntil(t, tt, "clone dialog open", func() bool { return a.dialogs().clone.open.Peek() })
	st := a.dialogs().clone
	st.url.Set("https://example.invalid/org/repo.git")
	st.parent.Set(t.TempDir())
	a.hooks.cloneRepo = func(context.Context, *gitRunner, CloneRequest, func(string)) (RepoInfo, error) {
		return RepoInfo{}, errors.New("simulated clone failure")
	}
	tt.Frame()
	tt.Frame()
	clickRoleButton(t, tt, "克隆")
	waitDialogUntil(t, tt, "clone failure inline", func() bool { return tt.HasText("simulated clone failure") })
	if !st.open.Peek() {
		t.Fatal("failed clone closed its dialog without showing the reason")
	}
	if a.repoPath.Peek() != "" || len(a.openRepos.Peek()) != 0 || len(a.recentRepos.Peek()) != 0 {
		t.Fatalf("failed clone registered a repo: path=%q tabs=%v recent=%v", a.repoPath.Peek(), a.openRepos.Peek(), a.recentRepos.Peek())
	}
	if a.lastNotice.Peek() == "克隆完成" || strings.Contains(a.lastNotice.Peek(), "成功") {
		t.Fatalf("failed clone claimed success: %q", a.lastNotice.Peek())
	}
}

func TestCloneDialogRealLocalBareSuccessAddsTabAndRecent(t *testing.T) {
	fixture := newRemoteFixture(t)
	parent := t.TempDir()
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "welcome", func() bool { return tt.HasText("克隆仓库…") })
	parityDialogs.Clone(a, Meta{})
	waitDialogUntil(t, tt, "clone dialog open", func() bool { return tt.HasText("来源 URL") })
	st := a.dialogs().clone
	st.url.Set(fixture.bare)
	var chosen string
	a.hooks.chooseDir = func() (string, bool) { return parent, true }
	clickRoleButton(t, tt, "选择…")
	waitDialogUntil(t, tt, "target directory set", func() bool { return st.parent.Peek() == parent })
	chosen = st.parent.Peek()
	if chosen != parent {
		t.Fatalf("selected parent = %q", chosen)
	}
	tt.Frame()
	tt.Frame()
	if anyDisabledButton(tt, "克隆") {
		t.Fatalf("clone button unexpectedly disabled: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "验证来源")
	waitDialogUntil(t, tt, "clone source verified", func() bool { return tt.HasText("来源可访问，发现 1 个分支：main") })
	clickRoleButton(t, tt, "克隆")
	dest := filepath.Join(parent, "remote")
	waitDialogUntil(t, tt, "cloned repo activated", func() bool { return a.repoPath.Peek() == dest && a.busyCount.Peek() == 0 })
	if st.open.Peek() {
		t.Fatal("successful clone left dialog open")
	}
	if _, ok := a.tabs[dest]; !ok {
		t.Fatalf("cloned repo is not a tab: %v", a.openRepos.Peek())
	}
	if !slices.Contains(a.openRepos.Peek(), dest) {
		t.Fatalf("openRepos missing clone: %v", a.openRepos.Peek())
	}
	if len(a.recentRepos.Peek()) == 0 || a.recentRepos.Peek()[0] != dest {
		t.Fatalf("recentRepos missing clone: %v", a.recentRepos.Peek())
	}
	if a.cfg.LastRepo != dest {
		t.Fatalf("LastRepo = %q, want cloned repo", a.cfg.LastRepo)
	}
}
