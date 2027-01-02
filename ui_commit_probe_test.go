package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

type verifyProbeCall struct {
	rev      string
	respond  chan error
	returned chan struct{}
}

func installBlockingVerifyProbe(a *app) chan verifyProbeCall {
	calls := make(chan verifyProbeCall, 8)
	a.hooks.verifyCommit = func(_ context.Context, _ *gitRunner, _ RepoInfo, rev string) error {
		call := verifyProbeCall{rev: rev, respond: make(chan error, 1), returned: make(chan struct{}, 1)}
		calls <- call
		err := <-call.respond
		call.returned <- struct{}{}
		return err
	}
	return calls
}

func finishVerifyCall(t *testing.T, tt *ui.Tester, call verifyProbeCall, err error) {
	t.Helper()
	call.respond <- err
	recvTestChannel(t, tt, "verify hook returned", call.returned)
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
}

func TestBranchCommitProbeLoadingErrorStaleAndRetry(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	calls := installBlockingVerifyProbe(a)
	created := make(chan string, 2)
	a.hooks.createBranchEx = func(_ context.Context, _ *gitService, _ RepoInfo, name, start string, _ bool) error {
		created <- name + ":" + start
		return nil
	}
	a.openBranchDialog("")
	waitTesterUntil(t, tt, "branch probe dialog opens", func() bool { return a.dialogs().branch.open.Peek() })
	b := a.dialogs().branch
	b.name.Set("feature/probe")
	b.startKind.Set("commit")
	b.commitHash.Set("missing")
	call := recvTestChannel(t, tt, "missing branch target verified", calls)
	if call.rev != "missing" || b.probe.state.Peek() != "loading" {
		t.Fatalf("first branch probe call=%q state=%q", call.rev, b.probe.state.Peek())
	}
	if !anyDisabledButton(tt, "创建分支") || !tt.HasText("正在校验指定的提交…") {
		t.Fatalf("loading branch probe should disable confirm with reason: %q", tt.Texts())
	}
	// A real Enter on the focused name field while the probe is loading must
	// leave the province of the message to the probe, not persist it in b.err.
	if err := tt.Focus("新分支"); err != nil {
		t.Fatalf("focus branch name for pending Enter: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if b.err.Peek() != "" || !tt.HasText("正在校验指定的提交…") {
		t.Fatalf("Enter while probe pending persisted temporary branch err=%q: %q",
			b.err.Peek(), tt.Texts())
	}
	select {
	case got := <-created:
		t.Fatalf("pending branch probe Enter called service: %q", got)
	default:
	}
	finishVerifyCall(t, tt, call, &GitError{Kind: ErrGit, Op: "verify-commit", ExitCode: 1, Stderr: "fatal: Needed a single revision"})
	waitTesterUntil(t, tt, "missing branch target rejected", func() bool { return b.probe.state.Peek() == "error" })
	if !tt.HasText("指定的提交不存在或不是提交对象：missing") || !anyDisabledButton(tt, "创建分支") ||
		b.err.Peek() != "" || tt.HasText("正在校验指定的提交…") {
		t.Fatalf("invalid commit should be inline and disable confirm: %q", tt.Texts())
	}

	// Two quick edits leave the first probe in flight; its late result for
	// "stale-target" must not overwrite the newer "good" probe.
	b.commitHash.Set("stale-target")
	oldCall := recvTestChannel(t, tt, "stale branch target verified", calls)
	b.commitHash.Set("good")
	newCall := recvTestChannel(t, tt, "good branch target verified", calls)
	finishVerifyCall(t, tt, oldCall, &GitError{Kind: ErrGit, Op: "verify-commit", ExitCode: 1, Stderr: "stale failure"})
	if b.probe.state.Peek() != "loading" || b.probe.rev != "good" {
		t.Fatalf("late stale probe overwrote newer branch target: state=%q rev=%q", b.probe.state.Peek(), b.probe.rev)
	}
	if tt.HasText("stale-target") || tt.HasText("指定的提交不存在或不是提交对象：stale-target") {
		t.Fatalf("stale branch probe error leaked into UI: %q", tt.Texts())
	}
	// Enter while the newer probe is pending, then let it succeed: the old
	// loading red line must disappear rather than stay above the valid target.
	if err := tt.Focus("新分支"); err != nil {
		t.Fatalf("focus branch name for successful pending Enter: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if b.err.Peek() != "" {
		t.Fatalf("Enter while newer branch probe pending persisted err=%q", b.err.Peek())
	}
	finishVerifyCall(t, tt, newCall, nil)
	waitTesterUntil(t, tt, "good branch target verified", func() bool { return b.probe.state.Peek() == "ok" })
	if anyDisabledButton(tt, "创建分支") || tt.HasText("正在校验指定的提交…") || b.err.Peek() != "" {
		t.Fatalf("valid branch target and name should enable confirm: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "创建分支")
	got := recvTestChannel(t, tt, "branch create with verified start", created)
	if got != "feature/probe:good" {
		t.Fatalf("created branch = %q, want verified target", got)
	}
	waitTesterUntil(t, tt, "branch after verified target", func() bool {
		return !b.open.Peek() && a.lastNotice.Peek() == "已创建分支 feature/probe"
	})
}

func TestTagCommitProbeLoadingErrorRetry(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	calls := installBlockingVerifyProbe(a)
	added := make(chan TagOptions, 2)
	a.hooks.createTag = func(_ context.Context, _ *gitService, _ RepoInfo, o TagOptions) error {
		added <- o
		return nil
	}
	a.openTagDialog(meta)
	waitTesterUntil(t, tt, "tag probe dialog opens", func() bool { return a.dialogs().tag.open.Peek() })
	st := a.dialogs().tag
	focusTagName := func() {
		t.Helper()
		if tt.Focused("标签名称") {
			return
		}
		field, ok := tt.AccessByRole(ui.RoleTextField, "标签名称")
		if !ok {
			t.Fatalf("tag name field missing for pending Enter: %q", tt.Texts())
		}
		tt.ClickAt(field.Bounds.Center())
		waitTesterUntil(t, tt, "tag name focused for pending Enter", func() bool { return tt.Focused("标签名称") })
	}
	st.name.Set("v7.0.0")
	st.advanced.Set(true)
	st.message.Set("probed tag")
	st.targetKind.Set("commit")
	st.commitHash.Set("missing")
	call := recvTestChannel(t, tt, "missing tag target verified", calls)
	if call.rev != "missing" || st.probe.state.Peek() != "loading" {
		t.Fatalf("first tag probe call=%q state=%q", call.rev, st.probe.state.Peek())
	}
	if !anyDisabledButton(tt, "添加标签") || !tt.HasText("正在校验指定的提交…") {
		t.Fatalf("loading tag probe should disable confirm with reason: %q", tt.Texts())
	}
	focusTagName()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if st.err.Peek() != "" || !tt.HasText("正在校验指定的提交…") {
		t.Fatalf("Enter while tag probe pending persisted temporary err=%q: %q",
			st.err.Peek(), tt.Texts())
	}
	select {
	case got := <-added:
		t.Fatalf("pending tag probe Enter called service: %+v", got)
	default:
	}
	finishVerifyCall(t, tt, call, &GitError{Kind: ErrGit, Op: "verify-commit", ExitCode: 1, Stderr: "fatal: Needed a single revision"})
	waitTesterUntil(t, tt, "missing tag target rejected", func() bool { return st.probe.state.Peek() == "error" })
	if !tt.HasText("指定的提交不存在或不是提交对象：missing") || !anyDisabledButton(tt, "添加标签") ||
		st.err.Peek() != "" || tt.HasText("正在校验指定的提交…") {
		t.Fatalf("invalid tag target should be inline and disable confirm: %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("retry tag commit probe: %v", err)
	}
	retry := recvTestChannel(t, tt, "tag probe retry verified", calls)
	if retry.rev != "missing" || st.probe.state.Peek() != "loading" {
		t.Fatalf("tag probe retry call=%q state=%q", retry.rev, st.probe.state.Peek())
	}
	focusTagName()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if st.err.Peek() != "" {
		t.Fatalf("Enter during retried tag probe persisted err=%q", st.err.Peek())
	}
	finishVerifyCall(t, tt, retry, nil)
	waitTesterUntil(t, tt, "tag probe retry verified", func() bool { return st.probe.state.Peek() == "ok" })
	if anyDisabledButton(tt, "添加标签") || tt.HasText("正在校验指定的提交…") || st.err.Peek() != "" {
		t.Fatalf("verified tag target should enable confirm: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "添加标签")
	got := recvTestChannel(t, tt, "tag added with verified target", added)
	if got.Name != "v7.0.0" || got.Target != "missing" || got.Message != "probed tag" || got.Lightweight {
		t.Fatalf("tag created from verified target = %+v", got)
	}
	waitTesterUntil(t, tt, "tag after verified target", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已创建标签 v7.0.0"
	})
}

func TestVerifyCommitObjectRealGit(t *testing.T) {
	root := newTestRepo(t)
	rr := opsRepoAt(t, root)
	g := newGitRunner()
	ctx := context.Background()
	if err := verifyCommitObject(ctx, g, rr, "HEAD"); err != nil {
		t.Fatalf("verify HEAD: %v", err)
	}
	if err := verifyCommitObject(ctx, g, rr, "HEAD^{tree}"); err == nil {
		t.Fatal("a tree object was accepted as a commit")
	}
	if err := verifyCommitObject(ctx, g, rr, "no-such-commit"); err == nil {
		t.Fatal("a missing revision was accepted as a commit")
	}
	if err := verifyCommitObject(ctx, g, rr, "-bad"); err == nil || !strings.Contains(err.Error(), "无效") {
		t.Fatalf("unsafe revision error = %v", err)
	}
	// A tag that points at a blob must not pass as a commit target either.
	blob := testGit(t, root, "rev-parse", "HEAD:seed.txt")
	testGit(t, root, "tag", "blob-tag", blob)
	if err := verifyCommitObject(ctx, g, rr, "blob-tag"); err == nil {
		t.Fatal("a blob-pointing tag was accepted as a commit")
	}
}

func TestCommitProbeFailureMessage(t *testing.T) {
	if got := commitProbeFailureMessage("abc", errors.New("boom")); !strings.Contains(got, "boom") {
		t.Fatalf("generic verification failure = %q", got)
	}
	if got := commitProbeFailureMessage("abc", &GitError{Kind: ErrCanceled, Op: "verify-commit"}); !strings.Contains(got, "取消") {
		t.Fatalf("canceled verification failure = %q", got)
	}
}
