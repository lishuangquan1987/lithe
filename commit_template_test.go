package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestReadCommitTemplateCleansCommentsAndResolvesRelative(t *testing.T) {
	rr := testRepoInfo(t)
	testGit(t, rr.Root, "config", "commit.template", ".gitmessage")
	writeTestFile(t, rr.Root, ".gitmessage",
		"feat: subject   \n\n\nbody line\n# comment instruction\n# another\ntrailing detail\n\n\n")
	got, err := readCommitTemplate(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	want := "feat: subject\n\nbody line\ntrailing detail\n"
	if got != want {
		t.Fatalf("template = %q, want %q", got, want)
	}
}

func TestReadCommitTemplateMissingAndErrors(t *testing.T) {
	rr := testRepoInfo(t)
	got, err := readCommitTemplate(context.Background(), newGitRunner(), rr)
	if err != nil || got != "" {
		t.Fatalf("unconfigured template = %q, %v", got, err)
	}

	testGit(t, rr.Root, "config", "commit.template", filepath.Join("missing", "message.txt"))
	if _, err := readCommitTemplate(context.Background(), newGitRunner(), rr); err == nil {
		t.Fatal("missing template file returned no error")
	}

	writeTestFile(t, rr.Root, ".huge-template", strings.Repeat("x", maxCommitTemplateBytes+1))
	testGit(t, rr.Root, "config", "commit.template", ".huge-template")
	if _, err := readCommitTemplate(context.Background(), newGitRunner(), rr); err == nil || !strings.Contains(err.Error(), "64 KiB") {
		t.Fatalf("oversized template error = %v", err)
	}

	// stripspace adds a final newline: 65536 bytes without one becomes 65537
	// and must be rejected, while 65536 bytes with the newline already fit.
	writeTestFile(t, rr.Root, ".huge-template", strings.Repeat("x", maxCommitTemplateBytes))
	if _, err := readCommitTemplate(context.Background(), newGitRunner(), rr); err == nil || !strings.Contains(err.Error(), "64 KiB") {
		t.Fatalf("template that grew past 64 KiB error = %v", err)
	}
	fits := strings.Repeat("x", maxCommitTemplateBytes-1) + "\n"
	writeTestFile(t, rr.Root, ".huge-template", fits)
	got, err = readCommitTemplate(context.Background(), newGitRunner(), rr)
	if err != nil || got != fits {
		t.Fatalf("64 KiB template = len %d, %v; want len %d", len(got), err, maxCommitTemplateBytes)
	}
}

func TestReadCommitTemplateOnlyCommentsIsEmpty(t *testing.T) {
	rr := testRepoInfo(t)
	testGit(t, rr.Root, "config", "commit.template", ".gitmessage")
	writeTestFile(t, rr.Root, ".gitmessage", "# only comments\n\n   \n# more\n")
	got, err := readCommitTemplate(context.Background(), newGitRunner(), rr)
	if err != nil || got != "" {
		t.Fatalf("comment-only template = %q, %v", got, err)
	}
}

func TestReadCommitTemplateEmptyRoot(t *testing.T) {
	if _, err := readCommitTemplate(context.Background(), newGitRunner(), RepoInfo{}); err == nil {
		t.Fatal("empty RepoInfo returned no error")
	}
}

func TestCommitOptionsApplyTemplateToEmptyDraft(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	const template = "feat: template\n\nbody line"
	var calls atomic.Int32
	f.a.hooks.loadCommitTemplate = func(context.Context, *gitRunner, RepoInfo) (string, error) {
		calls.Add(1)
		return template, nil
	}
	openCommitOptionsMenu(t, f.tt)
	if _, ok := f.tt.AccessByRole(ui.RoleMenuItem, "套用提交模板…"); !ok {
		t.Fatalf("apply template menu item missing: %q", f.tt.Texts())
	}
	if err := f.tt.Click("套用提交模板…"); err != nil {
		t.Fatalf("apply template: %v", err)
	}
	waitTesterUntil(t, f.tt, "template applied to empty draft", func() bool {
		return f.a.commitMessage.Peek() == template
	})
	if !strings.Contains(f.a.lastNotice.Peek(), "已套用提交模板") {
		t.Fatalf("apply template notice = %q", f.a.lastNotice.Peek())
	}
	if calls.Load() != 1 {
		t.Fatalf("template loader calls = %d", calls.Load())
	}
	if len(f.a.recentCommitMessages.Peek()) != 0 {
		t.Fatalf("applying a template recorded commit history: %#v", f.a.recentCommitMessages.Peek())
	}
}

func TestCommitOptionsApplyTemplateKeepsNonEmptyDraft(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	var calls atomic.Int32
	f.a.hooks.loadCommitTemplate = func(context.Context, *gitRunner, RepoInfo) (string, error) {
		calls.Add(1)
		return "feat: template", nil
	}
	f.a.commitMessage.Set("my draft")
	f.tt.Frame()
	openCommitOptionsMenu(t, f.tt)
	if err := f.tt.Click("套用提交模板…"); err != nil {
		t.Fatalf("apply template with draft: %v", err)
	}
	waitTesterUntil(t, f.tt, "existing draft notice", func() bool {
		return strings.Contains(f.a.lastNotice.Peek(), "已有内容")
	})
	if f.a.commitMessage.Peek() != "my draft" {
		t.Fatalf("non-empty draft overwritten: %q", f.a.commitMessage.Peek())
	}
	if calls.Load() != 0 {
		t.Fatalf("template loader ran with non-empty draft: %d", calls.Load())
	}
}

func TestCommitOptionsApplyTemplateDiscardsStaleResult(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var marker atomic.Bool
	f.a.hooks.loadCommitTemplate = func(context.Context, *gitRunner, RepoInfo) (string, error) {
		started <- struct{}{}
		<-release
		f.a.post(func() { marker.Store(true) })
		return "stale template", nil
	}
	openCommitOptionsMenu(t, f.tt)
	if err := f.tt.Click("套用提交模板…"); err != nil {
		t.Fatalf("apply template: %v", err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("template loader did not start")
	}
	f.a.repoGen.Set(f.a.repoGen.Peek() + 1)
	close(release)
	waitTesterUntil(t, f.tt, "stale template hook returned", func() bool { return marker.Load() })
	for i := 0; i < 5; i++ {
		f.tt.Frame()
	}
	if f.a.commitMessage.Peek() != "" {
		t.Fatalf("stale template overwrote the new repo's empty draft: %q", f.a.commitMessage.Peek())
	}
	if strings.Contains(f.a.lastNotice.Peek(), "已套用提交模板") {
		t.Fatalf("stale template reported success: %q", f.a.lastNotice.Peek())
	}
}

func TestCommitOptionsApplyTemplateSeqKeepsLatestRequest(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	var marker atomic.Bool
	f.a.hooks.loadCommitTemplate = func(context.Context, *gitRunner, RepoInfo) (string, error) {
		if calls.Add(1) == 1 {
			started <- struct{}{}
			<-release
			f.a.post(func() { marker.Store(true) })
			return "stale template", nil
		}
		return "fresh template", nil
	}
	openCommitOptionsMenu(t, f.tt)
	if err := f.tt.Click("套用提交模板…"); err != nil {
		t.Fatalf("apply first template request: %v", err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first template loader did not start")
	}
	openCommitOptionsMenu(t, f.tt)
	if err := f.tt.Click("套用提交模板…"); err != nil {
		t.Fatalf("apply second template request: %v", err)
	}
	waitTesterUntil(t, f.tt, "latest template request wins", func() bool {
		return f.a.commitMessage.Peek() == "fresh template" &&
			f.a.lastNotice.Peek() == "已套用提交模板"
	})
	close(release)
	waitTesterUntil(t, f.tt, "first template hook returned", func() bool { return marker.Load() })
	for i := 0; i < 5; i++ {
		f.tt.Frame()
	}
	if f.a.commitMessage.Peek() != "fresh template" {
		t.Fatalf("superseded template overwrote latest: %q", f.a.commitMessage.Peek())
	}
	if f.a.lastNotice.Peek() != "已套用提交模板" {
		t.Fatalf("superseded template changed latest notice: %q", f.a.lastNotice.Peek())
	}
	if calls.Load() != 2 {
		t.Fatalf("template loader calls = %d", calls.Load())
	}
}

func TestCommitOptionsApplyTemplateTypedWhileLoadingKeepsDraft(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	f.a.hooks.loadCommitTemplate = func(context.Context, *gitRunner, RepoInfo) (string, error) {
		started <- struct{}{}
		<-release
		return "feat: loaded template", nil
	}
	openCommitOptionsMenu(t, f.tt)
	if err := f.tt.Click("套用提交模板…"); err != nil {
		t.Fatalf("apply template: %v", err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("template loader did not start")
	}
	f.a.commitMessage.Set("typed while loading")
	close(release)
	waitTesterUntil(t, f.tt, "typed draft protected", func() bool {
		return strings.Contains(f.a.lastNotice.Peek(), "未覆盖草稿")
	})
	if f.a.commitMessage.Peek() != "typed while loading" {
		t.Fatalf("late template overwrote typed draft: %q", f.a.commitMessage.Peek())
	}
}

func TestCommitOptionsApplyTemplateEmptyOrErrorDoesNotChangeDraft(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		err        error
		notice     string
	}{
		{"empty", "", nil, "未配置提交模板"},
		{"error", "", errors.New("boom"), "读取提交模板失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWCFixture(t, wcTestMeta())
			f.a.hooks.loadCommitTemplate = func(context.Context, *gitRunner, RepoInfo) (string, error) {
				return tc.text, tc.err
			}
			openCommitOptionsMenu(t, f.tt)
			if err := f.tt.Click("套用提交模板…"); err != nil {
				t.Fatalf("apply template: %v", err)
			}
			waitTesterUntil(t, f.tt, "template failure notice", func() bool {
				return strings.Contains(f.a.lastNotice.Peek(), tc.notice)
			})
			if f.a.commitMessage.Peek() != "" {
				t.Fatalf("empty/error template changed draft: %q", f.a.commitMessage.Peek())
			}
			if len(f.a.recentCommitMessages.Peek()) != 0 {
				t.Fatalf("template result recorded commit history: %#v", f.a.recentCommitMessages.Peek())
			}
		})
	}
}
