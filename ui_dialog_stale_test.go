package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStashStaleTabFailureDoesNotClaimSuccess(t *testing.T) {
	var callsA, callsB atomic.Int32
	a, _, rrA, rrB := tabTestApp(t, &callsA, &callsB)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "stale stash owner tab A loaded", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && a.sidebarPick.Peek() != "" &&
			a.dialogs().lastMeta.Repo.Root == rrA.Root
	})
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) { return true, nil }
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.stashPush = func(context.Context, *gitService, RepoInfo, StashOptions) error {
		started <- struct{}{}
		<-release
		return errors.New("stash boom")
	}
	ownerToken := a.tabToken
	a.openStashDialog(a.dialogs().lastMeta)
	st := a.dialogs().stash
	waitTesterUntil(t, tt, "stash opens before stale tab switch", func() bool {
		return st.open.Peek() && !anyDisabledButton(tt, "确定")
	})
	clickRoleButton(t, tt, "确定")
	recvTestChannel(t, tt, "stash starts before stale tab switch", started)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close stash dialog before switching tab: %v", err)
	}
	tt.Frame()
	a.activateTab(rrB.Root)
	waitTesterUntil(t, tt, "stash switches to tab B", func() bool {
		return a.tabToken != ownerToken && a.repoInfo.Peek().Root == rrB.Root &&
			a.sidebarPick.Peek() != "" && a.dialogs().lastMeta.Repo.Root == rrB.Root
	})
	close(release)
	waitTesterUntil(t, tt, "stale stash failure settles on tab B", func() bool {
		return a.busyCount.Peek() == 0
	})
	notice := a.lastNotice.Peek()
	if strings.Contains(notice, "完成") || !strings.Contains(notice, "贮藏失败") {
		t.Fatalf("stale stash failure notice = %q, must not claim success", notice)
	}
	if st.open.Peek() || st.err.Peek() != "" || a.errorDialogOpen.Peek() {
		t.Fatalf("stale stash error leaked into dialog/new tab: open=%v err=%q errorDialog=%v",
			st.open.Peek(), st.err.Peek(), a.errorDialogOpen.Peek())
	}
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if st.open.Peek() || a.repoInfo.Peek().Root != rrB.Root {
		t.Fatalf("stale stash completion reopened dialog or changed active tab: open=%v root=%q",
			st.open.Peek(), a.repoInfo.Peek().Root)
	}
}

func TestMergeDialogFailureShowsInlineReasonAndRetries(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	rows, hashA, _ := mergeDialogTestRows()
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: 2}, nil
	}
	var calls atomic.Int32
	failFirst := atomic.Bool{}
	failFirst.Store(true)
	a.hooks.mergeWithOptions = func(context.Context, *gitService, RepoInfo, string, MergeOptions) error {
		calls.Add(1)
		if failFirst.CompareAndSwap(true, false) {
			return errors.New("merge boom")
		}
		return nil
	}
	a.openMergeDialog(meta)
	st := a.dialogs().merge
	waitTesterUntil(t, tt, "merge chooser ready for failure retry", func() bool {
		return st.open.Peek() && tt.HasText("Ada first") && tt.HasText("Grace second")
	})
	st.selectedHash.Set(hashA)
	tt.Frame()
	if anyDisabledButton(tt, "确定") {
		t.Fatal("Merge confirm disabled after selecting a commit")
	}
	clickRoleButton(t, tt, "确定")
	waitTesterUntil(t, tt, "merge failure is inline", func() bool {
		return a.busyCount.Peek() == 0 && st.err.Peek() != "" && st.open.Peek()
	})
	if !strings.Contains(st.err.Peek(), "merge boom") || a.errorDialogOpen.Peek() {
		t.Fatalf("merge failure err=%q errorDialog=%v, want inline only",
			st.err.Peek(), a.errorDialogOpen.Peek())
	}
	if !tt.HasText("merge boom") {
		t.Fatalf("inline merge failure is not visible: %q", tt.Texts())
	}
	if anyDisabledButton(tt, "确定") {
		t.Fatalf("merge failure left Confirm permanently disabled: %q", tt.Texts())
	}
	// Resubmitting clears st.err before the write; it must not permanently
	// keep the confirm disabled or leave stale text behind after success.
	clickRoleButton(t, tt, "确定")
	waitTesterUntil(t, tt, "merge retry succeeds", func() bool {
		return a.busyCount.Peek() == 0 && !st.open.Peek() && a.lastNotice.Peek() == "已合并到当前分支"
	})
	if calls.Load() != 2 {
		t.Fatalf("merge attempts = %d, want 2", calls.Load())
	}
}

func TestOrdinaryRunWriteAToBToAKeepsErrorClassification(t *testing.T) {
	cases := []struct {
		name       string
		op, label  string
		err        error
		wantNotice string
		wantTitle  string
		wantDialog bool
	}{
		{
			name: "generic error dialog", op: "commit", label: "提交中…",
			err:       &GitError{Kind: ErrGit, Op: "commit", ExitCode: 1, Stderr: "fatal: boom"},
			wantTitle: "提交失败", wantDialog: true,
		},
		{
			name: "conflict", op: "pull", label: "拉取中…",
			err:        &GitError{Kind: ErrConflict, Op: "pull", ExitCode: 1, Stderr: "CONFLICT"},
			wantNotice: "已产生冲突，请解决后提交或中止",
		},
		{
			name: "nothing to do", op: "commit", label: "提交中…",
			err:        &GitError{Kind: ErrNothingToDo, Op: "commit", ExitCode: 1, Stderr: "nothing to commit"},
			wantNotice: "没有可提交的改动",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var callsA, callsB atomic.Int32
			a, _, rrA, rrB := tabTestApp(t, &callsA, &callsB)
			a.acceptRepo(rrA)
			a.acceptRepo(rrB)
			a.activateTab(rrA.Root)
			tt := ui.NewTester(a.view, 1080, 700)
			t.Cleanup(tt.Close)
			waitTesterUntil(t, tt, "ordinary write tab A loaded", func() bool {
				return a.repoInfo.Peek().Root == rrA.Root && a.sidebarPick.Peek() != ""
			})
			oldToken := a.tabToken
			started := make(chan struct{})
			release := make(chan struct{})
			a.runWrite(tc.op, tc.label, false, nil, func(context.Context) error {
				close(started)
				<-release
				return tc.err
			})
			recvTestChannel(t, tt, "ordinary write started", started)
			a.activateTab(rrB.Root)
			waitTesterUntil(t, tt, "ordinary write tab B loaded", func() bool {
				return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != ""
			})
			beforeA := callsA.Load()
			a.activateTab(rrA.Root)
			waitTesterUntil(t, tt, "ordinary write returned to tab A", func() bool {
				return a.repoInfo.Peek().Root == rrA.Root && a.tabToken != oldToken &&
					callsA.Load() > beforeA && a.sidebarPick.Peek() != ""
			})
			close(release)
			waitTesterUntil(t, tt, "ordinary write A to B to A finished", func() bool {
				return a.busyCount.Peek() == 0
			})
			if tc.wantDialog {
				if !a.errorDialogOpen.Peek() || a.errorDialog.Peek().Title != tc.wantTitle {
					t.Fatalf("A→B→A ordinary error dialog = %+v open=%v, want %q",
						a.errorDialog.Peek(), a.errorDialogOpen.Peek(), tc.wantTitle)
				}
			} else {
				if a.errorDialogOpen.Peek() {
					t.Fatalf("A→B→A ordinary %s opened an error dialog", tc.name)
				}
				if a.lastNotice.Peek() != tc.wantNotice {
					t.Fatalf("A→B→A ordinary %s notice = %q, want %q",
						tc.name, a.lastNotice.Peek(), tc.wantNotice)
				}
			}
		})
	}
}

func TestRunWriteResultAToBToAStaleFailureDoesNotClaimSuccess(t *testing.T) {
	var callsA, callsB atomic.Int32
	a, _, rrA, rrB := tabTestApp(t, &callsA, &callsB)
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "result write tab A loaded", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && a.sidebarPick.Peek() != ""
	})
	oldToken := a.tabToken
	started := make(chan struct{})
	release := make(chan struct{})
	type result struct {
		err            error
		sameActivation bool
	}
	results := make(chan result, 1)
	a.runWriteResult("stash", "贮藏变更中…", false, func(err error, sameActivation bool) {
		results <- result{err: err, sameActivation: sameActivation}
		if sameActivation {
			a.notifySuccess("已贮藏更改")
			return
		}
		a.notifyStaleWrite("stash", rrA.Root, err)
	}, func(context.Context) error {
		close(started)
		<-release
		return errors.New("stale boom")
	})
	recvTestChannel(t, tt, "result write started", started)
	a.activateTab(rrB.Root)
	waitTesterUntil(t, tt, "result write tab B loaded", func() bool {
		return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != ""
	})
	beforeA := callsA.Load()
	a.activateTab(rrA.Root)
	waitTesterUntil(t, tt, "result write returned to tab A", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && a.tabToken != oldToken &&
			callsA.Load() > beforeA && a.sidebarPick.Peek() != ""
	})
	close(release)
	waitTesterUntil(t, tt, "stale result write finished", func() bool { return a.busyCount.Peek() == 0 })
	got := recvTestChannel(t, tt, "stale result callback", results)
	if got.sameActivation || got.err == nil {
		t.Fatalf("A→B→A result callback = sameActivation %v err %v", got.sameActivation, got.err)
	}
	notice := a.lastNotice.Peek()
	if strings.Contains(notice, "完成") || !strings.Contains(notice, "贮藏失败") {
		t.Fatalf("A→B→A stale result notice = %q, must not claim success", notice)
	}
	if a.errorDialogOpen.Peek() {
		t.Fatal("A→B→A stale result opened an error dialog")
	}
}
