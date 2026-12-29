package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

type diffFixture struct {
	t      *testing.T
	a      *app
	tt     *ui.Tester
	req    DiffRequest
	calls  atomic.Int32
	saved  []Config
	answer func(ctx context.Context, call int32, req DiffRequest) (FileDiff, error)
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
	f.tt = ui.NewTester(func() { diffPane(a, f.req, status) }, 900, 600)
	t.Cleanup(f.tt.Close)
	return f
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
		waitTesterUntil(t, f.tt, "binary state", func() bool { return f.tt.HasText("二进制文件不可预览") })
		if !f.tt.HasText("二进制文件不可预览 · 1.2 MB") {
			t.Fatalf("binary text = %q", f.tt.Texts())
		}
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
