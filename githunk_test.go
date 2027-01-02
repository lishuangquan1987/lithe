package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

const samplePatch = "diff --git a/a.txt b/a.txt\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/a.txt\n" +
	"+++ b/a.txt\n" +
	"@@ -1,2 +1,2 @@\n" +
	" one\n" +
	"-two\n" +
	"+two changed\n" +
	"@@ -10,2 +10,2 @@ section\n" +
	" ten\n" +
	"-old\n" +
	"+new\n" +
	"\\ No newline at end of file\n"

func TestParseDiffPatchKeepsVerbatimLines(t *testing.T) {
	doc, err := parseDiffPatch([]byte(samplePatch))
	if err != nil {
		t.Fatal(err)
	}
	if doc.UnsupportedNote != "" || len(doc.Hunks) != 2 {
		t.Fatalf("doc = %#v", doc)
	}
	first := doc.Hunks[0]
	if first.Header != "@@ -1,2 +1,2 @@" || first.Lines[0] != (DiffHunkLine{Kind: ' ', Text: "one"}) ||
		first.Lines[1] != (DiffHunkLine{Kind: '-', Text: "two"}) ||
		first.Lines[2] != (DiffHunkLine{Kind: '+', Text: "two changed"}) {
		t.Fatalf("first hunk = %#v", first)
	}
	second := doc.Hunks[1]
	if second.Header != "@@ -10,2 +10,2 @@ section" ||
		second.Lines[len(second.Lines)-1].Kind != '\\' {
		t.Fatalf("second hunk = %#v", second)
	}
	if got := doc.Header + first.Patch + second.Patch; got != samplePatch {
		t.Fatalf("reconstructed patch differs:\n%q", got)
	}
	if first.Fingerprint == "" || first.Fingerprint == second.Fingerprint {
		t.Fatalf("fingerprints = %q / %q", first.Fingerprint, second.Fingerprint)
	}
	patch, err := hunkPatchByFingerprint(doc, first.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	want := "diff --git a/a.txt b/a.txt\nindex 1111111..2222222 100644\n--- a/a.txt\n+++ b/a.txt\n" + first.Patch
	if string(patch) != want {
		t.Fatalf("hunk patch = %q, want %q", patch, want)
	}
	if _, err := hunkPatchByFingerprint(doc, "not-a-fingerprint"); err == nil {
		t.Fatal("wrong fingerprint was accepted")
	}
}

func TestParseDiffPatchMalformedAndDuplicate(t *testing.T) {
	for _, raw := range []string{
		"diff --git a/a b/a\n@@ -x +1 @@\n-a\n+b\n",
		"diff --git a/a b/a\n@@ -1 +1 @@\n-a\n*not a diff line\n",
		"@@ -1 +1 @@\n-a\n+b\n",
	} {
		if _, err := parseDiffPatch([]byte(raw)); err == nil {
			t.Errorf("malformed patch accepted: %q", raw)
		}
	}
	raw := "diff --git a/a b/a\n@@ -1 +1 @@\n-a\n+b\n@@ -1 +1 @@\n-a\n+b\n"
	if _, err := parseDiffPatch([]byte(raw)); err == nil {
		t.Fatal("duplicate hunk fingerprint accepted")
	}
	multi := samplePatch + "diff --git a/b b/b\n@@ -1 +1 @@\n-x\n+y\n"
	if _, err := parseDiffPatch([]byte(multi)); err == nil {
		t.Fatal("multiple file patch accepted")
	}
	if doc, err := parseDiffPatch(nil); err != nil || doc.UnsupportedNote == "" {
		t.Fatalf("empty patch doc=%#v err=%v", doc, err)
	}
	bin, err := parseDiffPatch([]byte("diff --git a/p.png b/p.png\nBinary files a/p.png and b/p.png differ\n"))
	if err != nil || len(bin.Hunks) != 0 || !strings.Contains(bin.UnsupportedNote, "二进制") {
		t.Fatalf("binary doc=%#v err=%v", bin, err)
	}
}

func TestParseDiffPatchBlankContextChineseAndDigest(t *testing.T) {
	raw := "diff --git a/中文 文件.txt b/中文 文件.txt\n" +
		"--- a/中文 文件.txt\n" +
		"+++ b/中文 文件.txt\n" +
		"@@ -1,3 +1,3 @@\n" +
		" first\n" +
		" \n" +
		"-old\n" +
		"+new\n"
	doc, err := parseDiffPatch([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Header == "" || len(doc.Hunks) != 1 {
		t.Fatalf("doc = %#v", doc)
	}
	h := doc.Hunks[0]
	if len(h.Lines) != 4 || h.Lines[1] != (DiffHunkLine{Kind: ' ', Text: ""}) {
		t.Fatalf("blank context line = %#v", h.Lines)
	}
	wantDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	if doc.Digest != wantDigest {
		t.Fatalf("digest = %q, want %q", doc.Digest, wantDigest)
	}
	if want := hunkFingerprintFor(doc.Digest, h.Patch); h.Fingerprint != want {
		t.Fatalf("fingerprint = %q, want %q", h.Fingerprint, want)
	}
}

func writeChangedLines(t *testing.T, root, name string, changed map[int]string) []string {
	t.Helper()
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "line " + string(rune('A'+i))
	}
	for idx, value := range changed {
		lines[idx] = value
	}
	writeTestFile(t, root, name, strings.Join(lines, "\n")+"\n")
	return lines
}

func TestHunkStageUnstageAndDiscard(t *testing.T) {
	root := newTestRepo(t)
	base := writeChangedLines(t, root, "multi.txt", nil)
	testGit(t, root, "add", "--", "multi.txt")
	testGit(t, root, "commit", "-qm", "base")
	changed := append([]string(nil), base...)
	changed[1] = "LINE 2 CHANGED"
	changed[17] = "LINE 18 CHANGED"
	writeTestFile(t, root, "multi.txt", strings.Join(changed, "\n")+"\n")

	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	req := DiffRequest{Source: DiffUnstaged, Path: "multi.txt"}
	doc, err := loadDiffPatch(ctx, newGitRunner(), rr, req)
	if err != nil {
		t.Fatal(err)
	}
	if doc.UnsupportedNote != "" || len(doc.Hunks) != 2 {
		t.Fatalf("initial doc note=%q hunks=%d", doc.UnsupportedNote, len(doc.Hunks))
	}
	fp0 := doc.Hunks[0].Fingerprint
	svc := newGitService(newGitRunner())
	if err := svc.ApplyHunk(ctx, rr, req, fp0, HunkStage); err != nil {
		t.Fatal(err)
	}
	cached := testGit(t, root, "diff", "--cached", "--", "multi.txt")
	if !strings.Contains(cached, "LINE 2 CHANGED") || strings.Contains(cached, "LINE 18 CHANGED") {
		t.Fatalf("staged diff did not isolate hunk 0:\n%s", cached)
	}
	unstaged := testGit(t, root, "diff", "--", "multi.txt")
	if strings.Contains(unstaged, "LINE 2 CHANGED") || !strings.Contains(unstaged, "LINE 18 CHANGED") {
		t.Fatalf("worktree diff after staging hunk 0:\n%s", unstaged)
	}

	staged := DiffRequest{Source: DiffStaged, Path: "multi.txt"}
	stagedDoc, err := loadDiffPatch(ctx, newGitRunner(), rr, staged)
	if err != nil {
		t.Fatal(err)
	}
	if len(stagedDoc.Hunks) != 1 {
		t.Fatalf("staged hunks = %d", len(stagedDoc.Hunks))
	}
	if err := svc.ApplyHunk(ctx, rr, staged, stagedDoc.Hunks[0].Fingerprint, HunkUnstage); err != nil {
		t.Fatalf("unstage hunk: %v", err)
	}
	if got := testGit(t, root, "diff", "--cached", "--", "multi.txt"); got != "" {
		t.Fatalf("cached diff after unstage not empty:\n%s", got)
	}
	unstaged = testGit(t, root, "diff", "--", "multi.txt")
	if !strings.Contains(unstaged, "LINE 2 CHANGED") || !strings.Contains(unstaged, "LINE 18 CHANGED") {
		t.Fatalf("worktree diff after unstage:\n%s", unstaged)
	}
	doc, err = loadDiffPatch(ctx, newGitRunner(), rr, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ApplyHunk(ctx, rr, req, doc.Hunks[0].Fingerprint, HunkDiscard); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "multi.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n")
	if lines[1] != base[1] || lines[17] != changed[17] {
		t.Fatalf("discard touched wrong hunk: %q / %q", lines[1], lines[17])
	}
}

func TestApplyHunkRejectsStaleFingerprint(t *testing.T) {
	root := newTestRepo(t)
	base := writeChangedLines(t, root, "stale.txt", nil)
	testGit(t, root, "add", "--", "stale.txt")
	testGit(t, root, "commit", "-qm", "base")
	changed := append([]string(nil), base...)
	changed[17] = "BOTTOM CHANGED"
	writeTestFile(t, root, "stale.txt", strings.Join(changed, "\n")+"\n")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	req := DiffRequest{Source: DiffUnstaged, Path: "stale.txt"}
	oldDoc, err := loadDiffPatch(ctx, newGitRunner(), rr, req)
	if err != nil || len(oldDoc.Hunks) != 1 {
		t.Fatalf("old doc hunks=%d err=%v", len(oldDoc.Hunks), err)
	}

	// Insert a new hunk before the old hunk. The old numeric index now points
	// at the new hunk, while the old fingerprint must still fail because the
	// document (and every hunk fingerprint) changed.
	changed[1] = "TOP CHANGED"
	writeTestFile(t, root, "stale.txt", strings.Join(changed, "\n")+"\n")
	before, _ := os.ReadFile(filepath.Join(root, "stale.txt"))
	svc := newGitService(newGitRunner())
	if err := svc.ApplyHunk(ctx, rr, req, oldDoc.Hunks[0].Fingerprint, HunkStage); err == nil {
		t.Fatal("stale fingerprint accepted after a new hunk was inserted")
	}
	after, _ := os.ReadFile(filepath.Join(root, "stale.txt"))
	if string(after) != string(before) {
		t.Fatal("stale hunk changed the file")
	}
	newDoc, err := loadDiffPatch(ctx, newGitRunner(), rr, req)
	if err != nil || len(newDoc.Hunks) != 2 {
		t.Fatalf("new doc hunks=%d err=%v", len(newDoc.Hunks), err)
	}
	if err := svc.ApplyHunk(ctx, rr, req, newDoc.Hunks[1].Fingerprint, HunkStage); err != nil {
		t.Fatalf("new bottom fingerprint: %v", err)
	}
	staged := testGit(t, root, "diff", "--cached", "--", "stale.txt")
	if !strings.Contains(staged, "BOTTOM CHANGED") || strings.Contains(staged, "TOP CHANGED") {
		t.Fatalf("new fingerprint applied wrong hunk:\n%s", staged)
	}
	// A second edit after the new snapshot makes the old fingerprint absent,
	// and a failed apply must not alter the index.
	changed[1] = "TOP CHANGED AGAIN"
	writeTestFile(t, root, "stale.txt", strings.Join(changed, "\n")+"\n")
	indexBefore := testGitBytes(t, root, "show", ":stale.txt")
	if err := svc.ApplyHunk(ctx, rr, req, oldDoc.Hunks[0].Fingerprint, HunkStage); err == nil {
		t.Fatal("absent stale fingerprint accepted")
	}
	indexAfter := testGitBytes(t, root, "show", ":stale.txt")
	if string(indexAfter) != string(indexBefore) {
		t.Fatal("failed ApplyHunk changed the index")
	}
}

func TestHunkKeepsTrailingWhitespaceWithApplyConfig(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "ws.txt", "base\n")
	testGit(t, root, "add", "--", "ws.txt")
	testGit(t, root, "commit", "-qm", "base")
	writeTestFile(t, root, "ws.txt", "new   \n")
	testGit(t, root, "config", "apply.whitespace", "fix")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	req := DiffRequest{Source: DiffUnstaged, Path: "ws.txt"}
	doc, err := loadDiffPatch(context.Background(), newGitRunner(), rr, req)
	if err != nil || len(doc.Hunks) != 1 {
		t.Fatalf("doc=%#v err=%v", doc, err)
	}
	if err := newGitService(newGitRunner()).ApplyHunk(context.Background(), rr, req,
		doc.Hunks[0].Fingerprint, HunkStage); err != nil {
		t.Fatal(err)
	}
	got := testGitBytes(t, root, "show", ":ws.txt")
	if string(got) != "new   \n" {
		t.Fatalf("apply.whitespace changed the staged text: %q", got)
	}
}

func TestHunkSuppressesBlankEmptyConfig(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "blank.txt", "one\n\ntwo\n")
	testGit(t, root, "add", "--", "blank.txt")
	testGit(t, root, "commit", "-qm", "base")
	writeTestFile(t, root, "blank.txt", "one\n\nTWO\n")
	testGit(t, root, "config", "diff.suppressBlankEmpty", "true")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := loadDiffPatch(context.Background(), newGitRunner(), rr, DiffRequest{Source: DiffUnstaged, Path: "blank.txt"})
	if err != nil || len(doc.Hunks) == 0 {
		t.Fatalf("diff with blank context: doc=%#v err=%v", doc, err)
	}
	hasEmptyContext := false
	for _, line := range doc.Hunks[0].Lines {
		if line.Kind == ' ' && line.Text == "" {
			hasEmptyContext = true
		}
	}
	if !hasEmptyContext {
		t.Fatalf("blank context not represented: %#v", doc.Hunks[0].Lines)
	}
}

func TestHunkDeletedFile(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "gone.txt", "first\nsecond\n")
	testGit(t, root, "add", "--", "gone.txt")
	testGit(t, root, "commit", "-qm", "base")
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	req := DiffRequest{Source: DiffUnstaged, Path: "gone.txt", ExpectedDeleted: true}
	doc, err := loadDiffPatch(ctx, newGitRunner(), rr, req)
	if err != nil || doc.UnsupportedNote != "" || len(doc.Hunks) == 0 {
		t.Fatalf("deleted diff doc=%#v err=%v", doc, err)
	}
	svc := newGitService(newGitRunner())
	if err := svc.ApplyHunk(ctx, rr, req, doc.Hunks[0].Fingerprint, HunkStage); err != nil {
		t.Fatalf("stage deleted hunk: %v", err)
	}
	if names := testGit(t, root, "diff", "--cached", "--name-status", "--", "gone.txt"); !strings.HasPrefix(names, "D\t") {
		t.Fatalf("deletion was not staged: %q", names)
	}
	staged := DiffRequest{Source: DiffStaged, Path: "gone.txt", ExpectedDeleted: true}
	stagedDoc, err := loadDiffPatch(ctx, newGitRunner(), rr, staged)
	if err != nil || len(stagedDoc.Hunks) == 0 {
		t.Fatalf("staged deleted doc=%#v err=%v", stagedDoc, err)
	}
	if err := svc.ApplyHunk(ctx, rr, staged, stagedDoc.Hunks[0].Fingerprint, HunkUnstage); err != nil {
		t.Fatalf("unstage deleted hunk: %v", err)
	}
	if names := testGit(t, root, "diff", "--name-status", "--", "gone.txt"); !strings.HasPrefix(names, "D\t") {
		t.Fatalf("deletion was not restored to unstaged: %q", names)
	}
	unstaged, err := loadDiffPatch(ctx, newGitRunner(), rr, req)
	if err != nil || len(unstaged.Hunks) == 0 {
		t.Fatalf("reloaded deleted doc=%#v err=%v", unstaged, err)
	}
	if err := svc.ApplyHunk(ctx, rr, req, unstaged.Hunks[0].Fingerprint, HunkDiscard); err != nil {
		t.Fatalf("discard deleted hunk: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "gone.txt"))
	if err != nil || string(got) != "first\nsecond\n" {
		t.Fatalf("discard hunk did not restore file: %q err=%v", got, err)
	}
}

func TestLoadDiffPatchUnsupportedRequests(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "untracked.txt", "new\n")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, req := range []DiffRequest{
		{Source: DiffCommit, Path: "a.txt", Hash: "HEAD"},
		{Source: DiffUnstaged, Path: "untracked.txt", Untracked: true},
		{Source: DiffUnstaged, Path: "new.txt", OrigPath: "old.txt"},
	} {
		doc, err := loadDiffPatch(ctx, newGitRunner(), rr, req)
		if err != nil || doc.UnsupportedNote == "" {
			t.Errorf("request %#v: doc=%#v err=%v", req, doc, err)
		}
	}
	svc := newGitService(newGitRunner())
	req := DiffRequest{Source: DiffUnstaged, Path: "untracked.txt", Untracked: true}
	if err := svc.ApplyHunk(ctx, rr, req, "anything", HunkStage); err == nil {
		t.Fatal("untracked hunk action accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "untracked.txt")); err != nil {
		t.Fatalf("untracked file disappeared: %v", err)
	}
}

func TestLoadDiffPatchRejectsSpecialEntries(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "base.txt", "base\n")
	testGit(t, root, "add", "--", "base.txt")
	testGit(t, root, "commit", "-qm", "base")
	head := testGit(t, root, "rev-parse", "HEAD")
	blob := testGit(t, root, "hash-object", "-w", "base.txt")
	testGit(t, root, "update-index", "--add", "--cacheinfo", "120000,"+blob+",link.txt")
	testGit(t, root, "update-index", "--add", "--cacheinfo", "160000,"+head+",sub")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"link.txt", "sub"} {
		for _, source := range []DiffSource{DiffUnstaged, DiffStaged} {
			doc, err := loadDiffPatch(context.Background(), newGitRunner(), rr,
				DiffRequest{Source: source, Path: path})
			if err != nil || doc.UnsupportedNote == "" {
				t.Errorf("%s %d: doc=%#v err=%v", path, source, doc, err)
			}
			if err := newGitService(newGitRunner()).ApplyHunk(context.Background(), rr,
				DiffRequest{Source: source, Path: path}, "anything", HunkStage); err == nil {
				t.Errorf("%s %d: special entry hunk action accepted", path, source)
			}
		}
	}
}

func TestLoadDiffPatchRejectsIntentToAddUnstaged(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "intent.txt", "added\n")
	testGit(t, root, "add", "-N", "--", "intent.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	req := DiffRequest{Source: DiffUnstaged, Path: "intent.txt"}
	doc, err := loadDiffPatch(context.Background(), newGitRunner(), rr, req)
	if err != nil || doc.UnsupportedNote == "" || len(doc.Hunks) != 0 {
		t.Fatalf("intent-to-add doc=%#v err=%v", doc, err)
	}
	if err := newGitService(newGitRunner()).ApplyHunk(context.Background(), rr, req, "anything", HunkStage); err == nil {
		t.Fatal("intent-to-add unstaged hunk action accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "intent.txt")); err != nil {
		t.Fatalf("intent-to-add worktree file disappeared: %v", err)
	}
}

func TestLoadDiffPatchRejectsRealRename(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "old.txt", "old\n")
	testGit(t, root, "add", "--", "old.txt")
	testGit(t, root, "commit", "-qm", "base")
	testGit(t, root, "mv", "old.txt", "new.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := loadDiffPatch(context.Background(), newGitRunner(), rr,
		DiffRequest{Source: DiffStaged, Path: "new.txt", OrigPath: "old.txt"})
	if err != nil || doc.UnsupportedNote == "" || len(doc.Hunks) != 0 {
		t.Fatalf("real rename doc=%#v err=%v", doc, err)
	}
}

func textconvScript(t *testing.T) (script, sentinel string) {
	t.Helper()
	dir := t.TempDir()
	sentinel = filepath.Join(dir, "textconv-ran.txt")
	if runtime.GOOS == "windows" {
		script = filepath.Join(dir, "textconv.cmd")
		body := "@echo off\r\necho ran>\"" + sentinel + "\"\r\necho transformed\r\n"
		if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		return script, sentinel
	}
	script = filepath.Join(dir, "textconv.sh")
	body := "#!/bin/sh\nprintf ran > '" + sentinel + "'\necho transformed\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, sentinel
}

func TestDiffPatchDisablesTextconv(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, ".gitattributes", "textconv.txt diff=lithetest\n")
	writeTestFile(t, root, "textconv.txt", "first\n")
	testGit(t, root, "add", "--", ".gitattributes", "textconv.txt")
	testGit(t, root, "commit", "-qm", "base")
	writeTestFile(t, root, "textconv.txt", "second\n")
	script, sentinel := textconvScript(t)
	testGit(t, root, "config", "diff.lithetest.textconv", filepath.ToSlash(script))
	// Prove the fixture actually activates textconv without disabling it.
	_ = testGit(t, root, "diff", "--", "textconv.txt")
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("git textconv fixture did not execute (%v); cannot verify --no-textconv", err)
	}
	if err := os.Remove(sentinel); err != nil {
		t.Fatal(err)
	}
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := loadDiffPatch(context.Background(), newGitRunner(), rr,
		DiffRequest{Source: DiffUnstaged, Path: "textconv.txt"})
	if err != nil || len(doc.Hunks) == 0 {
		t.Fatalf("diff doc=%#v err=%v", doc, err)
	}
	if !strings.Contains(doc.Hunks[0].Patch, "-first") ||
		!strings.Contains(doc.Hunks[0].Patch, "+second") {
		t.Fatalf("textconv-disabled patch has wrong text: %q", doc.Hunks[0].Patch)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("loadDiffPatch executed repository textconv")
	}
}

func TestNewDiffPatchAsyncUsesHookAndRefreshKey(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	var calls atomic.Int32
	a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		calls.Add(1)
		return DiffPatch{Header: "diff-header:" + req.Path}, nil
	}
	tt := ui.NewTester(func() {
		patch := a.newDiffPatchAsync(DiffRequest{Source: DiffUnstaged, Path: "a.txt"})
		ui.Text(func() string { return patch.Get().Header })
	}, 640, 480)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "diff patch loaded", func() bool { return tt.HasText("diff-header:a.txt") })
	before := calls.Load()
	a.refreshRev.Set(1)
	waitTesterUntil(t, tt, "diff patch reloaded after refresh", func() bool { return calls.Load() > before })
	before = calls.Load()
	a.repoGen.Set(2)
	waitTesterUntil(t, tt, "diff patch reloaded after repo generation", func() bool { return calls.Load() > before })
}
