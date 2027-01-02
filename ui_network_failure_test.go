package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func newNetworkFailureFixture(t *testing.T) (*app, *ui.Tester, string) {
	t.Helper()
	root := newTestRepo(t)
	head := testGit(t, root, "rev-parse", "HEAD")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + ln.Addr().String() + "/unreachable.git"
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	testGit(t, root, "remote", "add", "origin", url)
	testGit(t, root, "update-ref", "refs/remotes/origin/main", head)
	testGit(t, root, "config", "branch.main.remote", "origin")
	testGit(t, root, "config", "branch.main.merge", "refs/heads/main")
	meta, err := loadMeta(context.Background(), newGitRunner(), opsRepoAt(t, root))
	if err != nil {
		t.Fatal(err)
	}
	a, _, tt := dialogFixture(t, meta)
	return a, tt, url
}

type networkDeadlineObservation struct {
	at time.Time
	ok bool
}

func checkNetworkDeadline(t *testing.T, start time.Time, got networkDeadlineObservation) {
	t.Helper()
	if !got.ok {
		t.Fatal("network operation context has no deadline")
	}
	span := got.at.Sub(start)
	if span < networkTimeout-15*time.Second || span > networkTimeout+time.Second {
		t.Fatalf("network deadline is %s after start, want about %s", span, networkTimeout)
	}
}

func checkNetworkFailureDialog(t *testing.T, a *app, tt *ui.Tester, elapsed time.Duration, wantTitle, url string) {
	t.Helper()
	if elapsed > 30*time.Second {
		t.Fatalf("network failure took %s, want well below the %s timeout", elapsed, networkTimeout)
	}
	if !a.errorDialogOpen.Peek() {
		t.Fatalf("no error dialog after %s; notice=%q", wantTitle, a.lastNotice.Peek())
	}
	spec := a.errorDialog.Peek()
	if spec.Title != wantTitle {
		t.Fatalf("error dialog title = %q, want %q", spec.Title, wantTitle)
	}
	if spec.Summary != "网络连接失败，请检查网络与远程地址。" || spec.Next != "检查网络与远程地址" {
		t.Fatalf("network explanation = summary %q next %q", spec.Summary, spec.Next)
	}
	if !strings.Contains(spec.Raw, url) {
		t.Fatalf("raw diagnostic does not contain the unreachable URL %q: %q", url, spec.Raw)
	}
	if !strings.Contains(strings.ToLower(spec.Raw), "fatal") &&
		!strings.Contains(strings.ToLower(spec.Raw), "failed to connect") {
		t.Fatalf("raw git diagnostic is not readable: %q", spec.Raw)
	}
	if !tt.HasText(spec.Summary) {
		t.Fatalf("error dialog does not display the network explanation: %q", tt.Texts())
	}
	if !tt.HasText(spec.Raw) {
		t.Fatalf("error dialog does not display the raw git diagnostic: %q", tt.Texts())
	}
	if a.busyCount.Peek() != 0 || a.busyVisible.Peek() || a.busyNetwork.Peek() ||
		a.busyLabel.Peek() != "" || a.cancelNetwork != nil {
		t.Fatalf("busy state left behind: count=%d visible=%v network=%v label=%q cancel=%v",
			a.busyCount.Peek(), a.busyVisible.Peek(), a.busyNetwork.Peek(), a.busyLabel.Peek(), a.cancelNetwork != nil)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.errorDialogOpen.Peek() {
		t.Fatal("Escape did not close the network error dialog")
	}
}

func switchViewsAfterFailure(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	if b := shellButton(t, tt, "获取"); b.Disabled {
		t.Fatalf("toolbar stayed disabled after closing the failed dialog: %+v", b)
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.sidebarPick.Peek() != "history" {
		t.Fatalf("cannot switch to History after network failure: %q", a.sidebarPick.Peek())
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("cannot switch back to Working Copy after network failure: %q", a.sidebarPick.Peek())
	}
}

func TestRemoteNetworkFailureKeepsUiResponsive(t *testing.T) {
	t.Run("fetch", func(t *testing.T) {
		a, tt, url := newNetworkFailureFixture(t)
		if err := tt.Click("获取"); err != nil {
			t.Fatalf("open fetch dialog: %v", err)
		}
		waitDialogUntil(t, tt, "fetch dialog open", func() bool { return a.dialogs().fetch.open.Peek() })
		deadlineCh := make(chan networkDeadlineObservation, 1)
		orig := a.hooks.fetchWithOptions
		a.hooks.fetchWithOptions = func(ctx context.Context, svc *gitService, rr RepoInfo, o FetchOptions) error {
			at, ok := ctx.Deadline()
			deadlineCh <- networkDeadlineObservation{at: at, ok: ok}
			return orig(ctx, svc, rr, o)
		}
		start := time.Now()
		if err := tt.Click("确定"); err != nil {
			t.Fatalf("submit fetch: %v", err)
		}
		waitDialogUntil(t, tt, "fetch network failure", func() bool {
			return a.busyCount.Peek() == 0 && a.errorDialogOpen.Peek()
		})
		elapsed := time.Since(start)
		checkNetworkDeadline(t, start, waitRemoteCall(t, tt, "fetch network deadline", deadlineCh))
		checkNetworkFailureDialog(t, a, tt, elapsed, "获取失败", url)
		if !tt.HasText("网络连接失败，请检查网络与远程地址。") {
			t.Fatalf("fetch inline error missing: %q", tt.Texts())
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatalf("close failed fetch dialog: %v", err)
		}
		tt.Frame()
		if a.dialogs().fetch.open.Peek() {
			t.Fatal("failed fetch dialog stayed open after Cancel")
		}
		switchViewsAfterFailure(t, a, tt)
		t.Logf("fetch unreachable remote failed in %s", elapsed)
	})

	t.Run("pull", func(t *testing.T) {
		a, tt, url := newNetworkFailureFixture(t)
		if err := tt.Click("拉取"); err != nil {
			t.Fatalf("open pull dialog: %v", err)
		}
		waitDialogUntil(t, tt, "pull dialog open", func() bool { return a.dialogs().pull.open.Peek() })
		p := a.dialogs().pull
		if p.remote.Peek() != "origin" || p.remoteBranch.Peek() != "main" || p.localBranch.Peek() != "main" {
			t.Fatalf("pull defaults remote=%q branch=%q local=%q", p.remote.Peek(), p.remoteBranch.Peek(), p.localBranch.Peek())
		}
		if msg := pullDialogBlockReason(p.request()); msg != "" {
			t.Fatalf("pull request blocked before submit: %q", msg)
		}
		deadlineCh := make(chan networkDeadlineObservation, 1)
		orig := a.hooks.pullWithOptions
		a.hooks.pullWithOptions = func(ctx context.Context, svc *gitService, rr RepoInfo, req PullRequest) error {
			at, ok := ctx.Deadline()
			deadlineCh <- networkDeadlineObservation{at: at, ok: ok}
			return orig(ctx, svc, rr, req)
		}
		start := time.Now()
		if err := tt.Click("拉取"); err != nil {
			t.Fatalf("submit pull: %v", err)
		}
		waitDialogUntil(t, tt, "pull network failure", func() bool {
			return a.busyCount.Peek() == 0 && a.errorDialogOpen.Peek()
		})
		elapsed := time.Since(start)
		checkNetworkDeadline(t, start, waitRemoteCall(t, tt, "pull network deadline", deadlineCh))
		checkNetworkFailureDialog(t, a, tt, elapsed, "拉取失败", url)
		if !tt.HasText("网络连接失败，请检查网络与远程地址。") {
			t.Fatalf("pull inline error missing: %q", tt.Texts())
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatalf("close failed pull dialog: %v", err)
		}
		tt.Frame()
		if p.open.Peek() {
			t.Fatal("failed pull dialog stayed open after Cancel")
		}
		switchViewsAfterFailure(t, a, tt)
		t.Logf("pull unreachable remote failed in %s", elapsed)
	})

	t.Run("push", func(t *testing.T) {
		a, tt, url := newNetworkFailureFixture(t)
		if err := tt.Click("推送"); err != nil {
			t.Fatalf("open push dialog: %v", err)
		}
		waitDialogUntil(t, tt, "push dialog open", func() bool { return a.dialogs().push.open.Peek() })
		p := a.dialogs().push
		if p.remote.Peek() != "origin" || len(p.selectedPlans(p.force.Peek())) == 0 {
			t.Fatalf("push defaults remote=%q plans=%d", p.remote.Peek(), len(p.selectedPlans(p.force.Peek())))
		}
		if msg := pushDialogBlockReason(p.remote.Peek(), p.selectedPlans(p.force.Peek()), p.allTags.Peek(), metaHasTags(p.meta)); msg != "" {
			t.Fatalf("push request blocked before submit: %q", msg)
		}
		deadlineCh := make(chan networkDeadlineObservation, 1)
		orig := a.hooks.pushWithOptions
		a.hooks.pushWithOptions = func(ctx context.Context, svc *gitService, rr RepoInfo, req PushRequest) error {
			at, ok := ctx.Deadline()
			deadlineCh <- networkDeadlineObservation{at: at, ok: ok}
			return orig(ctx, svc, rr, req)
		}
		start := time.Now()
		if err := tt.Click("推送"); err != nil {
			t.Fatalf("submit push: %v", err)
		}
		waitDialogUntil(t, tt, "push network failure", func() bool {
			return a.busyCount.Peek() == 0 && a.errorDialogOpen.Peek()
		})
		elapsed := time.Since(start)
		checkNetworkDeadline(t, start, waitRemoteCall(t, tt, "push network deadline", deadlineCh))
		checkNetworkFailureDialog(t, a, tt, elapsed, "推送失败", url)
		if !tt.HasText("网络连接失败，请检查网络与远程地址。") {
			t.Fatalf("push inline error missing: %q", tt.Texts())
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatalf("close failed push dialog: %v", err)
		}
		tt.Frame()
		if p.open.Peek() {
			t.Fatal("failed push dialog stayed open after Cancel")
		}
		switchViewsAfterFailure(t, a, tt)
		t.Logf("push unreachable remote failed in %s", elapsed)
	})
}
