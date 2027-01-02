package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

type diffFixture struct {
	t           *testing.T
	a           *app
	tt          *ui.Tester
	req         DiffRequest
	calls       atomic.Int32
	patchCalls  atomic.Int32
	saved       []Config
	answer      func(ctx context.Context, call int32, req DiffRequest) (FileDiff, error)
	patchMu     sync.Mutex
	patchAnswer func(ctx context.Context, req DiffRequest) (DiffPatch, error)
}

func newDiffFixture(t *testing.T, req DiffRequest, status ChangeStatus, answer ...func(ctx context.Context, call int32, req DiffRequest) (FileDiff, error)) *diffFixture {
	t.Helper()
	a, _ := newViewTestApp(appTestConfig())
	rr := req.Repo
	if rr.Root == "" {
		rr = fakeRepo("/repo/diff")
		req.Repo = rr
	}
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	f := &diffFixture{t: t, a: a, req: req}
	if len(answer) > 0 {
		f.answer = answer[0]
	}
	a.persist = func(cfg Config) { f.saved = append(f.saved, cfg) }
	a.hooks.loadFileDiff = func(ctx context.Context, _ *gitRunner, _ RepoInfo, r DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		n := f.calls.Add(1)
		if f.answer != nil {
			return f.answer(ctx, n, r)
		}
		return FileDiff{Key: diffKeyFor(r), Kind: DiffText, Old: "old line\n", New: "new line\n"}, nil
	}
	a.hooks.loadDiffPatch = func(ctx context.Context, _ *gitRunner, _ RepoInfo, r DiffRequest) (DiffPatch, error) {
		f.patchCalls.Add(1)
		f.patchMu.Lock()
		answer := f.patchAnswer
		f.patchMu.Unlock()
		if answer != nil {
			return answer(ctx, r)
		}
		return wcTestPatch(r), nil
	}
	f.tt = ui.NewTester(func() { diffPane(a, f.req, status) }, 900, 600)
	t.Cleanup(f.tt.Close)
	return f
}

func (f *diffFixture) setPatchAnswer(answer func(ctx context.Context, req DiffRequest) (DiffPatch, error)) {
	f.patchMu.Lock()
	f.patchAnswer = answer
	f.patchMu.Unlock()
}

func TestDiffViewNoSelection(t *testing.T) {
	f := newDiffFixture(t, DiffRequest{}, 0)
	f.tt.Frame()
	if !f.tt.HasText("选择文件查看差异") {
		t.Fatalf("empty diff state missing: %q", f.tt.Texts())
	}
	if f.calls.Load() != 0 {
		t.Fatalf("diff was loaded without a selection: %d calls", f.calls.Load())
	}
	if u := f.tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := f.tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestDiffViewTextAndLayout(t *testing.T) {
	req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: fakeRepo("/repo/diff")}
	f := newDiffFixture(t, req, 'M')
	waitTesterUntil(t, f.tt, "text diff loaded", func() bool { return f.tt.HasText("Old text") })
	if f.calls.Load() != 1 {
		t.Fatalf("diff loads = %d, want 1", f.calls.Load())
	}
	for _, want := range []string{"main.go", "修改", "并排", "统一", "打开", "Old text", "New text"} {
		if !f.tt.HasText(want) {
			t.Errorf("text diff does not show %q: %q", want, f.tt.Texts())
		}
	}
	if f.tt.HasText(lfsPointerHint) {
		t.Fatalf("ordinary text diff showed the Git LFS pointer hint: %q", f.tt.Texts())
	}
	oldSide, ok := f.tt.AccessByRole(ui.RoleTextField, "Old text")
	if !ok || !oldSide.ReadOnly {
		t.Fatalf("old side not read-only: %+v ok=%v", oldSide, ok)
	}
	newSide, ok := f.tt.AccessByRole(ui.RoleTextField, "New text")
	if !ok || !newSide.ReadOnly {
		t.Fatalf("new side not read-only: %+v ok=%v", newSide, ok)
	}

	// The state built for the mounted text diff is explicitly read-only and
	// follows the selected layout.
	state := diffStateFor(req, FileDiff{Kind: DiffText, Old: "old", New: "new"}, "unified")
	if state.Editable {
		t.Fatal("DiffState is editable")
	}
	if state.Layout != 1 { // editor.DiffUnified
		t.Fatalf("unified state layout = %v", state.Layout)
	}
	if state.Old.Language() == nil {
		t.Fatal("a .go diff has no syntax language")
	}
	if got := diffStateFor(req, FileDiff{Kind: DiffText}, "split"); got.Layout != 0 || got.Editable {
		t.Fatalf("split state = layout %v editable %v", got.Layout, got.Editable)
	}

	// Switching the segmented control updates the shared signal at once and
	// persists the config; the diff remounts through DynamicOn(layout).
	if err := f.tt.Click("统一"); err != nil {
		t.Fatalf("click unified: %v", err)
	}
	waitTesterUntil(t, f.tt, "layout applied", func() bool { return f.a.diffLayout.Peek() == "unified" })
	if f.a.cfg.DiffLayout != "unified" {
		t.Fatalf("config layout = %q", f.a.cfg.DiffLayout)
	}
	if len(f.saved) != 1 || f.saved[0].DiffLayout != "unified" {
		t.Fatalf("saved layouts = %+v", f.saved)
	}
	f.tt.Frame()
	if !f.tt.HasText("New text") {
		t.Fatalf("diff is missing after the layout remount: %q", f.tt.Texts())
	}
	if u := f.tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads after layout switch: %v", u)
	}
	if eff := f.tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects after layout switch: %v", eff)
	}
}

func TestDiffViewKinds(t *testing.T) {
	rr := fakeRepo("/repo/diff")
	textReq := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: rr}

	t.Run("binary", func(t *testing.T) {
		f := newDiffFixture(t, DiffRequest{Source: DiffUnstaged, Path: "icon.png", Repo: rr}, '?', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffBinary, SizeNew: 1258291}, nil
		})
		// The first frame already shows the generic hint for a known binary
		// extension; wait for the async size before checking the final text.
		waitTesterUntil(t, f.tt, "binary state", func() bool { return f.tt.HasText("二进制文件不可预览 · 1.2 MB") })
		if f.tt.HasText("Old text") {
			t.Fatal("a binary diff mounted DiffView")
		}
	})

	t.Run("special", func(t *testing.T) {
		f := newDiffFixture(t, DiffRequest{Source: DiffUnstaged, Path: "link", Repo: rr}, 'T', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffSpecial, Note: "符号链接 → ../x", SizeNew: -1}, nil
		})
		waitTesterUntil(t, f.tt, "special state", func() bool { return f.tt.HasText("符号链接 → ../x") })
		if f.tt.HasText("Old text") {
			t.Fatal("a special entry mounted DiffView")
		}
	})

	t.Run("missing", func(t *testing.T) {
		f := newDiffFixture(t, textReq, 'M', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffMissing}, nil
		})
		waitTesterUntil(t, f.tt, "missing state", func() bool { return f.tt.HasText("文件不存在或已被删除") })
		before := f.a.refreshRev.Peek()
		if err := f.tt.Click("刷新"); err != nil {
			t.Fatalf("click missing refresh: %v", err)
		}
		waitTesterUntil(t, f.tt, "missing refresh", func() bool { return f.a.refreshRev.Peek() == before+1 })
		if !f.tt.HasText("文件不存在或已被删除") {
			t.Fatalf("missing state lost after refresh: %q", f.tt.Texts())
		}
	})

	t.Run("too large", func(t *testing.T) {
		f := newDiffFixture(t, textReq, 'M', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffTooLarge, Old: "old line\n", New: "new line\n", NewTruncated: true}, nil
		})
		waitTesterUntil(t, f.tt, "too large state", func() bool { return f.tt.HasText("Old text") })
		if !f.tt.HasText("文件过大，仅显示前 2 MiB（截断）") {
			t.Fatalf("too-large warning missing: %q", f.tt.Texts())
		}
	})
}

func TestDiffViewShowsLFSPointerHint(t *testing.T) {
	rr := fakeRepo("/repo/diff")
	pointer := testLFSPointer('a', 12345)

	t.Run("text pointer", func(t *testing.T) {
		req := DiffRequest{Source: DiffUnstaged, Path: "asset.bin", Repo: rr}
		f := newDiffFixture(t, req, 'M', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffText, Old: pointer, New: pointer, LFSPointer: true}, nil
		})
		waitTesterUntil(t, f.tt, "text LFS pointer hint and diff", func() bool {
			return f.tt.HasText(lfsPointerHint) && f.tt.HasText("Old text") && f.tt.HasText("New text")
		})
		for _, want := range []string{"差异块 (1)", "暂存此块", "丢弃此块"} {
			if !f.tt.HasText(want) {
				t.Errorf("text LFS pointer diff missing %q: %q", want, f.tt.Texts())
			}
		}
		if u := f.tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
	})

	t.Run("binary pointer side", func(t *testing.T) {
		req := DiffRequest{Source: DiffUnstaged, Path: "asset.bin", Repo: rr}
		f := newDiffFixture(t, req, 'M', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffBinary, SizeNew: 2048, LFSPointer: true}, nil
		})
		waitTesterUntil(t, f.tt, "binary LFS pointer hint", func() bool {
			return f.tt.HasText(lfsPointerHint) && f.tt.HasText("二进制文件不可预览 · 2.0 KB")
		})
		if f.tt.HasText("Old text") || f.tt.HasText("New text") {
			t.Fatalf("binary LFS pointer mounted DiffView: %q", f.tt.Texts())
		}
	})

	t.Run("too large pointer side", func(t *testing.T) {
		req := DiffRequest{Source: DiffUnstaged, Path: "asset.bin", Repo: rr}
		f := newDiffFixture(t, req, 'M', func(context.Context, int32, DiffRequest) (FileDiff, error) {
			return FileDiff{Kind: DiffTooLarge, Old: pointer, New: pointer, NewTruncated: true, LFSPointer: true}, nil
		})
		waitTesterUntil(t, f.tt, "too-large LFS pointer hint", func() bool {
			return f.tt.HasText(lfsPointerHint) && f.tt.HasText("文件过大，仅显示前 2 MiB（截断）") &&
				f.tt.HasText("Old text")
		})
		if f.tt.HasText("二进制文件不可预览") {
			t.Fatalf("too-large LFS pointer showed binary state: %q", f.tt.Texts())
		}
	})
}

func TestDiffViewErrorAndRetry(t *testing.T) {
	req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: fakeRepo("/repo/diff")}
	var pendingFail atomic.Bool
	pendingFail.Store(true)
	f := newDiffFixture(t, req, 'M', func(context.Context, int32, DiffRequest) (FileDiff, error) {
		if pendingFail.Swap(false) {
			return FileDiff{}, errors.New("boom")
		}
		return FileDiff{Kind: DiffText, Old: "old line\n", New: "new line\n"}, nil
	})
	waitTesterUntil(t, f.tt, "diff error", func() bool { return f.tt.HasText("加载差异失败") })
	if !f.tt.HasText("boom") || !f.tt.HasText("重试") {
		t.Fatalf("diff error texts = %q", f.tt.Texts())
	}
	before := f.a.refreshRev.Peek()
	if err := f.tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	waitTesterUntil(t, f.tt, "retry loaded", func() bool { return f.tt.HasText("Old text") })
	if f.a.refreshRev.Peek() != before+1 {
		t.Fatalf("retry refreshes = %d, want exactly one scheduler immediate", f.a.refreshRev.Peek()-before)
	}
	if f.tt.HasText("加载差异失败") {
		t.Fatal("error state stayed after a successful retry")
	}
	if u := f.tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := f.tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestDiffViewPendingKeepsOldDiff(t *testing.T) {
	req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: fakeRepo("/repo/diff")}
	release := make(chan struct{})
	f := newDiffFixture(t, req, 'M', func(ctx context.Context, call int32, r DiffRequest) (FileDiff, error) {
		if call == 1 {
			return FileDiff{Kind: DiffText, Old: "old line\n", New: "new line\n"}, nil
		}
		select {
		case <-release:
		case <-ctx.Done():
			return FileDiff{}, ctx.Err()
		}
		return FileDiff{Kind: DiffText, Old: "changed old\n", New: "changed new\n"}, nil
	})
	waitTesterUntil(t, f.tt, "first diff", func() bool { return f.tt.HasText("Old text") })
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "diff pending indicator", func() bool { return f.tt.HasText("正在刷新…") })
	waitTesterUntil(t, f.tt, "diff refetch started", func() bool { return f.calls.Load() >= 2 })
	if !f.tt.HasText("Old text") {
		t.Fatalf("old diff disappeared while pending: %q", f.tt.Texts())
	}
	close(release)
	waitTesterUntil(t, f.tt, "pending cleared", func() bool { return !f.tt.HasText("正在刷新…") })
	if !f.tt.HasText("Old text") {
		t.Fatalf("diff missing after refresh: %q", f.tt.Texts())
	}
}

func TestDiffOpenOnlyForExistingWorktree(t *testing.T) {
	rr := fakeRepo("/repo/diff")
	unstaged := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: rr}
	if !openWorktreeAllowed(unstaged, FileDiff{Kind: DiffText}) {
		t.Fatal("an existing unstaged file cannot be opened")
	}
	if openWorktreeAllowed(unstaged, FileDiff{Kind: DiffMissing}) {
		t.Fatal("a missing file can be opened")
	}
	deleted := unstaged
	deleted.ExpectedDeleted = true
	if openWorktreeAllowed(deleted, FileDiff{Kind: DiffText}) {
		t.Fatal("a deleted file can be opened")
	}
	staged := DiffRequest{Source: DiffStaged, Path: "main.go", Repo: rr}
	if openWorktreeAllowed(staged, FileDiff{Kind: DiffText}) {
		t.Fatal("a staged diff can be opened")
	}
	commit := commitDiffRequest(Commit{Hash: "abc"}, FileChange{Status: 'M', Path: "main.go"})
	if openWorktreeAllowed(commit, FileDiff{Kind: DiffText}) {
		t.Fatal("a commit diff can be opened")
	}
}

// hunkProbe replaces the two write hooks of the hunk panel and records what
// the button click asked the queue to do.
type hunkProbe struct {
	t      *testing.T
	writes []wcWriteCall
	req    DiffRequest
	fp     string
	action HunkAction
	calls  int
	err    error
}

func newHunkProbe(t *testing.T) *hunkProbe {
	t.Helper()
	p := &hunkProbe{t: t}
	oldWrite, oldApply := workcopyWrite, workcopyApplyHunk
	t.Cleanup(func() {
		workcopyWrite, workcopyApplyHunk = oldWrite, oldApply
	})
	workcopyWrite = func(a *app, op, label string, network bool, onSuccess func(), fn func(context.Context) error) {
		p.writes = append(p.writes, wcWriteCall{op: op, label: label, network: network, onSuccess: onSuccess, fn: fn})
	}
	workcopyApplyHunk = func(_ context.Context, _ *app, _ RepoInfo, req DiffRequest, fp string, action HunkAction) error {
		p.calls++
		p.req, p.fp, p.action = req, fp, action
		return p.err
	}
	return p
}

func TestHunkButtonsBySourceAndFingerprint(t *testing.T) {
	rr := fakeRepo("/repo/diff")
	t.Run("unstaged", func(t *testing.T) {
		req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: rr}
		f := newDiffFixture(t, req, 'M')
		waitTesterUntil(t, f.tt, "patch loaded", func() bool { return f.tt.HasText("差异块 (1)") })
		if b, ok := f.tt.AccessByRole(ui.RoleButton, "暂存此块"); !ok || b.Disabled {
			t.Fatalf("stage hunk button = %+v ok=%v", b, ok)
		}
		if b, ok := f.tt.AccessByRole(ui.RoleButton, "丢弃此块"); !ok || b.Disabled {
			t.Fatalf("discard hunk button = %+v ok=%v", b, ok)
		}
		if _, ok := f.tt.AccessByRole(ui.RoleButton, "取消暂存此块"); ok {
			t.Fatal("unstaged hunk offered an unstage button")
		}

		p := newHunkProbe(t)
		if err := f.tt.Click("暂存此块"); err != nil {
			t.Fatalf("click stage hunk: %v", err)
		}
		if len(p.writes) != 1 || p.writes[0].op != "hunk-stage" || p.writes[0].network {
			t.Fatalf("stage hunk write = %+v", p.writes)
		}
		if err := p.writes[0].fn(context.Background()); err != nil {
			t.Fatal(err)
		}
		wantFP := wcTestPatch(req).Hunks[0].Fingerprint
		if p.calls != 1 || p.fp != wantFP || p.action != HunkStage || p.req != req {
			t.Fatalf("ApplyHunk got fp=%q action=%v req=%+v", p.fp, p.action, p.req)
		}
	})

	t.Run("staged", func(t *testing.T) {
		req := DiffRequest{Source: DiffStaged, Path: "main.go", Repo: rr}
		f := newDiffFixture(t, req, 'M')
		waitTesterUntil(t, f.tt, "staged patch loaded", func() bool { return f.tt.HasText("差异块 (1)") })
		if b, ok := f.tt.AccessByRole(ui.RoleButton, "取消暂存此块"); !ok || b.Disabled {
			t.Fatalf("unstage hunk button = %+v ok=%v", b, ok)
		}
		if _, ok := f.tt.AccessByRole(ui.RoleButton, "暂存此块"); ok {
			t.Fatal("staged hunk offered a stage button")
		}
		if _, ok := f.tt.AccessByRole(ui.RoleButton, "丢弃此块"); ok {
			t.Fatal("staged hunk offered a discard button")
		}
		p := newHunkProbe(t)
		if err := f.tt.Click("取消暂存此块"); err != nil {
			t.Fatalf("click unstage hunk: %v", err)
		}
		if len(p.writes) != 1 || p.writes[0].op != "hunk-unstage" {
			t.Fatalf("unstage hunk write = %+v", p.writes)
		}
		if err := p.writes[0].fn(context.Background()); err != nil {
			t.Fatal(err)
		}
		if p.action != HunkUnstage || p.fp != wcTestPatch(req).Hunks[0].Fingerprint {
			t.Fatalf("unstage ApplyHunk = %v %q", p.action, p.fp)
		}
	})
}

func TestHunkDiscardNeedsConfirmation(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	p := newHunkProbe(t)
	if err := f.tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	waitTesterUntil(t, f.tt, "hunk loaded", func() bool { return f.tt.HasText("差异块 (1)") })
	if f.a.dialogs().discardDlg.open.Peek() {
		t.Fatal("discard confirmation is already open")
	}
	if err := f.tt.Click("丢弃此块"); err != nil {
		t.Fatalf("click discard hunk: %v", err)
	}
	waitTesterUntil(t, f.tt, "discard confirm", func() bool {
		return f.a.dialogs().discardDlg.open.Peek() && f.a.dialogs().discardDlg.hunkMode &&
			f.tt.HasText("将丢弃以下差异块，且无法恢复：")
	})
	if len(p.writes) != 0 {
		t.Fatalf("discard ran before confirmation: %+v", p.writes)
	}
	if err := f.tt.Click("取消"); err != nil {
		t.Fatalf("cancel discard: %v", err)
	}
	f.tt.Frame()
	if f.a.dialogs().discardDlg.open.Peek() {
		t.Fatal("cancel left the discard confirmation open")
	}
	if len(p.writes) != 0 {
		t.Fatal("cancel started a hunk write")
	}

	if err := f.tt.Click("丢弃此块"); err != nil {
		t.Fatal(err)
	}
	waitTesterUntil(t, f.tt, "discard confirm again", func() bool {
		return f.a.dialogs().discardDlg.open.Peek() && f.a.dialogs().discardDlg.hunkMode
	})
	clickRoleButton(t, f.tt, "丢弃更改")
	if len(p.writes) != 1 || p.writes[0].op != "hunk-discard" {
		t.Fatalf("discard write = %+v", p.writes)
	}
	if err := p.writes[0].fn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.action != HunkDiscard {
		t.Fatalf("discard action = %v", p.action)
	}
}

func TestHunkStaleFailureDoesNotRetryOldFingerprint(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	var applies atomic.Int32
	oldApply := workcopyApplyHunk
	t.Cleanup(func() { workcopyApplyHunk = oldApply })
	workcopyApplyHunk = func(context.Context, *app, RepoInfo, DiffRequest, string, HunkAction) error {
		applies.Add(1)
		return &GitError{Kind: ErrGit, Op: "hunk-stage", ExitCode: 1, Stderr: "所选差异块已变化或不再存在，请刷新后重试"}
	}
	if err := f.tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	var button ui.AccessInfo
	waitTesterUntil(t, f.tt, "hunk loaded", func() bool {
		if f.tt.HasText("正在加载差异块…") || f.tt.HasText("正在刷新差异块…") {
			return false
		}
		var ok bool
		button, ok = f.tt.AccessByRole(ui.RoleButton, "暂存此块")
		return f.tt.HasText("差异块 (1)") && ok && !button.Disabled && button.Bounds.W > 0 && button.Bounds.H > 0
	})
	patchReqs := f.patchRequests()
	oldFP := wcTestPatch(patchReqs[len(patchReqs)-1]).Hunks[0].Fingerprint
	if err := f.tt.Click("暂存此块"); err != nil {
		t.Fatalf("click stale hunk: %v; button=%+v", err, button)
	}
	waitTesterUntil(t, f.tt, "stale error dialog", func() bool { return f.a.errorDialogOpen.Peek() })
	if title := f.a.errorDialog.Peek().Title; title != "暂存差异块失败" {
		t.Fatalf("stale error title = %q", title)
	}
	if applies.Load() != 1 {
		t.Fatalf("stale apply ran %d times", applies.Load())
	}
	beforePatch := len(f.patchRequests())
	f.setPatchLoader(func(_ context.Context, req DiffRequest) (DiffPatch, error) {
		p := wcTestPatch(req)
		p.Digest = "updated"
		p.Hunks[0].Fingerprint = "new-fingerprint"
		return p, nil
	})
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "patch reloaded after stale failure", func() bool {
		return len(f.patchRequests()) > beforePatch
	})
	for i := 0; i < 6; i++ {
		f.tt.Frame()
	}
	if applies.Load() != 1 {
		t.Fatalf("a stale fingerprint was retried automatically: applies=%d", applies.Load())
	}
	if oldFP == "new-fingerprint" {
		t.Fatal("test fixture produced an unchanged fingerprint")
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "暂存此块"); !ok {
		t.Fatal("reloaded patch lost its hunk action")
	}
}

func TestHunkUnsupportedNoteHasNoButtons(t *testing.T) {
	meta := wcTestMeta()
	meta.Changes = []Change{{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"}}
	f := newWCFixture(t, meta)
	f.setPatchLoader(func(context.Context, DiffRequest) (DiffPatch, error) {
		return DiffPatch{UnsupportedNote: "未跟踪文件只能整文件暂存"}, nil
	})
	if err := f.tt.Click("notes.txt"); err != nil {
		t.Fatal(err)
	}
	waitTesterUntil(t, f.tt, "unsupported patch note", func() bool {
		return f.tt.HasText("未跟踪文件只能整文件暂存")
	})
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "暂存此块"); ok {
		t.Fatal("unsupported patch still offered a hunk stage button")
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "丢弃此块"); ok {
		t.Fatal("unsupported patch still offered a discard button")
	}
}

func TestHunkPatchErrorRetries(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	fail := true
	f.setPatchLoader(func(ctx context.Context, req DiffRequest) (DiffPatch, error) {
		if fail {
			return DiffPatch{}, errors.New("patch boom")
		}
		return wcTestPatch(req), nil
	})
	if err := f.tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	waitTesterUntil(t, f.tt, "patch error", func() bool { return f.tt.HasText("加载可操作的差异块失败") })
	if !f.tt.HasText("patch boom") {
		t.Fatalf("patch error message missing: %q", f.tt.Texts())
	}
	// The file diff remains available below the failed hunk panel.
	waitTesterUntil(t, f.tt, "file diff still loaded", func() bool { return f.tt.HasText("Old text") })
	fail = false
	if err := f.tt.Click("重试"); err != nil {
		t.Fatalf("retry patch: %v", err)
	}
	waitTesterUntil(t, f.tt, "patch retried", func() bool { return f.tt.HasText("差异块 (1)") })
	if f.tt.HasText("加载可操作的差异块失败") {
		t.Fatal("patch error stayed after a successful retry")
	}
}

func TestHunkPanelKeepsScrollOnUnchangedRefresh(t *testing.T) {
	req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: fakeRepo("/repo/diff")}
	f := newDiffFixture(t, req, 'M')
	f.setPatchAnswer(func(context.Context, DiffRequest) (DiffPatch, error) {
		hunks := make([]DiffHunk, 16)
		for i := range hunks {
			lines := []DiffHunkLine{{Kind: '-', Text: fmt.Sprintf("old-%02d", i)}, {Kind: '+', Text: fmt.Sprintf("new-%02d", i)}}
			hunks[i] = DiffHunk{Header: fmt.Sprintf("@@ -%d +%d @@", i+1, i+1), Lines: lines,
				Patch:       fmt.Sprintf("@@ -%d +%d @@\n-old-%02d\n+new-%02d\n", i+1, i+1, i, i),
				Fingerprint: fmt.Sprintf("fp-%02d", i)}
		}
		return DiffPatch{Digest: "stable-digest", Hunks: hunks}, nil
	})
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "many hunks loaded", func() bool { return f.tt.HasText("差异块 (16)") })
	firstHunk, ok := f.tt.Find("-old-00")
	if !ok {
		t.Fatal("hunk line not found")
	}
	t.Logf("first hunk line rect=%+v", firstHunk)
	if r, ok := f.tt.Find("-old-15"); ok {
		t.Logf("last hunk line initial rect=%+v", r)
	} else {
		t.Logf("last hunk line not initially made")
	}
	f.tt.Scroll(ui.Point{X: firstHunk.X + 30, Y: firstHunk.Y + firstHunk.H/2}, 0, 600)
	f.tt.Frame()
	scrolled, ok := f.tt.Find("-old-00")
	if ok && scrolled.Y >= firstHunk.Y {
		t.Fatalf("first hunk did not move after scrolling: before=%+v after=%+v", firstHunk, scrolled)
	}
	beforePatch := f.patchCalls.Load()
	beforeMade := f.tt.Stats().Made
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "patch reloaded after refresh", func() bool {
		return f.patchCalls.Load() > beforePatch
	})
	for i := 0; i < 6; i++ {
		f.tt.Frame()
	}
	reloadDelta := f.tt.Stats().Made - beforeMade
	t.Logf("reload Made stats: before=%d after=%d delta=%d", beforeMade, f.tt.Stats().Made, reloadDelta)
	if reloadDelta > 100 {
		t.Fatalf("unchanged hunk refresh rebuilt %d nodes", reloadDelta)
	}
	after, ok := f.tt.Find("-old-00")
	t.Logf("after refresh first hunk rect=%+v ok=%v scrolled=%+v", after, ok, scrolled)
	if ok && after.Y >= firstHunk.Y {
		t.Fatalf("unchanged refresh remounted the hunk panel and reset its scroll position: before=%+v after=%+v",
			scrolled, after)
	}
	if !f.tt.HasText("差异块 (16)") {
		t.Fatalf("hunk panel disappeared after refresh: %q", f.tt.Texts())
	}
}
