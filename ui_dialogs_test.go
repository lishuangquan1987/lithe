package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// dialogFixture is a loaded shell whose latest meta snapshot the dialog
// controller has recorded. It drives the real dialog hooks through the very
// widgets the app shows (no real system modal).
func dialogFixture(t *testing.T, meta Meta) (*app, *fakeSchedulerClock, *ui.Tester) {
	t.Helper()
	a, clock := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitDialogUntil(t, tt, "shell loaded", func() bool { return a.sidebarPick.Peek() != "" })
	for i := 0; i < 200 && a.dialogs().lastMeta.Repo.Root == ""; i++ {
		tt.Frame()
	}
	if a.dialogs().lastMeta.Repo.Root == "" {
		t.Fatal("dialog controller never recorded the meta snapshot")
	}
	return a, clock, tt
}

// waitDialogUntil keeps pumping the tester while a real git process runs.
// Use a wall-clock budget and yield a little: a fixed frame count can expire
// on a slow runner while the real clone/write just needs more time.
func waitDialogUntil(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	tt.Frame()
	if cond() {
		return
	}
	t.Fatalf("timed out waiting for %s; texts=%q", what, tt.Texts())
}

func dialogRepoMeta(t *testing.T) (Meta, RepoInfo) {
	t.Helper()
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	m := fakeMeta(rr)
	m.Refs = []Ref{
		{Kind: RefLocalBranch, Name: "main", FullName: "refs/heads/main", Current: true},
	}
	return m, rr
}

func settleDialog(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
}

func TestDialogsCreateBranchValidationAndSuccess(t *testing.T) {
	meta, rr := dialogRepoMeta(t)
	topic := Ref{Kind: RefLocalBranch, Name: "feature/exists", FullName: "refs/heads/feature/exists"}
	meta.Refs = append(meta.Refs, topic)
	a, _, tt := dialogFixture(t, meta)
	a.hooks.verifyCommit = func(context.Context, *gitRunner, RepoInfo, string) error { return nil }

	a.openBranchDialog("")
	settleDialog(tt)
	if !tt.HasText("分支") || !tt.HasText("新分支") || !tt.HasText("删除分支") {
		t.Fatalf("create-branch modal not shown; texts=%q", tt.Texts())
	}
	if !tt.HasText("当前分支：main") || !tt.HasText("Preview") {
		t.Fatalf("branch dialog lacks current branch or preview: %q", tt.Texts())
	}
	if !tt.HasText("当前 HEAD · main (abc1234)") {
		t.Errorf("start label missing current HEAD text: %q", tt.Texts())
	}
	in, ok := tt.AccessByRole(ui.RoleTextField, "新分支")
	if !ok || !in.Focused {
		t.Fatalf("branch name field should be focused on open: %+v ok=%v", in, ok)
	}
	if in.Placeholder != "例如 feature/login" {
		t.Errorf("placeholder = %q, want 例如 feature/login", in.Placeholder)
	}

	// Each local validation error keeps the dialog open, shows under the
	// field, and never starts a write.
	b := a.dialogs().branch
	cases := []struct{ name, want string }{
		{"", "请输入分支名称"},
		{"   ", "请输入分支名称"},
		{"-bad", "分支名称不能以 - 开头"},
		{"a b", "分支名称包含无效字符"},
		{"a..b", "分支名称包含无效字符"},
		{"foo@{bar", "分支名称包含无效字符"},
		{"foo~", "分支名称包含无效字符"},
		{"foo^", "分支名称包含无效字符"},
		{"foo:bar", "分支名称包含无效字符"},
		{"foo?", "分支名称包含无效字符"},
		{"foo*bar", "分支名称包含无效字符"},
		{"foo[bar", "分支名称包含无效字符"},
		{`foo\bar`, "分支名称包含无效字符"},
		{"@", "分支名称包含无效字符"},
		{"foo.", "分支名称包含无效字符"},
		{"foo/", "分支名称包含无效字符"},
		{"/foo", "分支名称包含无效字符"},
		{"foo//bar", "分支名称包含无效字符"},
		{"foo.lock", "分支名称包含无效字符"},
		{"feature/exists", "本地分支已存在"},
		{"main", "本地分支已存在"},
	}
	for _, tc := range cases {
		b.name.Set(tc.name)
		a.submitCreateBranch()
		tt.Frame()
		if got := b.err.Peek(); got != tc.want {
			t.Errorf("name %q: error = %q, want %q", tc.name, got, tc.want)
		}
		if !b.open.Peek() {
			t.Errorf("name %q: validation failure closed the dialog", tc.name)
		}
		if a.busyCount.Peek() != 0 {
			t.Errorf("name %q: validation failure started a write", tc.name)
		}
		if !tt.HasText(tc.want) {
			t.Errorf("name %q: error text %q not shown", tc.name, tc.want)
		}
	}

	// The confirm button is disabled whenever a write is in progress (the
	// whole modal disables, including the footer buttons).
	b.name.Set("feature/new")
	b.err.Set("")
	a.busyCount.Set(1)
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "创建分支"); !ok || !info.Disabled {
		t.Errorf("create button while busy: %+v ok=%v", info, ok)
	}
	a.busyCount.Set(0)
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "创建分支"); !ok || info.Disabled {
		t.Errorf("create button while idle: %+v ok=%v", info, ok)
	}

	// Valid name: the dialog stays open while the write runs, then clears,
	// closes and announces success; the current branch must not move.
	if !b.checkout.Peek() {
		t.Fatal("检出新分支 should default to checked")
	}
	b.checkout.Set(false)
	b.name.Set("feature/new")
	a.submitCreateBranch()
	if a.busyCount.Peek() != 1 {
		t.Fatal("submitting a valid name did not start the write immediately")
	}
	waitDialogUntil(t, tt, "branch created", func() bool {
		return a.busyCount.Peek() == 0 && !b.open.Peek() && a.lastNotice.Peek() == "已创建分支 feature/new"
	})
	if b.name.Peek() != "" || b.err.Peek() != "" || b.startLabel.Peek() != "" {
		t.Errorf("successful create did not clear the form: name=%q err=%q start=%q", b.name.Peek(), b.err.Peek(), b.startLabel.Peek())
	}
	settleDialog(tt)
	if tt.HasExactText("创建分支") {
		t.Errorf("create-branch modal stayed open after success: %q", tt.Texts())
	}
	if got := testGit(t, rr.Root, "branch", "--list", "feature/new"); got == "" {
		t.Fatal("feature/new was not created")
	}
	if got := strings.TrimSpace(testGit(t, rr.Root, "rev-parse", "--abbrev-ref", "HEAD")); got != "main" {
		t.Fatalf("create branch switched HEAD to %q", got)
	}

	// "从此分支创建…" passes the existing branch as the start; its label is
	// the branch name and git creates it at that branch without checking out.
	waitDialogUntil(t, tt, "meta still loaded", func() bool { return a.dialogs().lastMeta.Repo.Root == rr.Root })
	a.openBranchDialog("feature/new")
	settleDialog(tt)
	if !tt.HasText("feature/new") {
		t.Fatalf("start label for a branch: %q", tt.Texts())
	}
	if b.startKind.Peek() != "commit" || b.commitHash.Peek() != "feature/new" {
		t.Fatalf("branch start mode=%q hash=%q", b.startKind.Peek(), b.commitHash.Peek())
	}
	waitDialogUntil(t, tt, "branch start ref probe ok", func() bool { return b.probe.state.Peek() == "ok" })
	b.checkout.Set(false)
	b.name.Set("feature/from-new")
	a.submitCreateBranch()
	waitDialogUntil(t, tt, "branch from branch created", func() bool {
		return a.busyCount.Peek() == 0 && !b.open.Peek() && a.lastNotice.Peek() == "已创建分支 feature/from-new"
	})
	if got := strings.TrimSpace(testGit(t, rr.Root, "rev-parse", "--abbrev-ref", "HEAD")); got != "main" {
		t.Fatalf("branch from branch switched HEAD to %q", got)
	}

	// A commit start shows 提交 <short> · <shortened subject>.
	subject := "一个非常长的提交主题用来验证截断不超过四十个字并且保持可读"
	openBranchFromCommit(a, "0123456789abcdef", subject)
	settleDialog(tt)
	label := a.dialogs().branch.startLabel.Peek()
	if !strings.HasPrefix(label, "提交 0123456 · ") {
		t.Fatalf("commit start label = %q", label)
	}
	runes := []rune(strings.TrimPrefix(label, "提交 0123456 · "))
	if len(runes) > 40 {
		t.Errorf("commit subject was not shortened to 40 runes: %q (%d)", label, len(runes))
	}
}

func TestDialogsDeleteBranchConfirmAndForce(t *testing.T) {
	meta, rr := dialogRepoMeta(t)
	// topic is unmerged: commit on it, return to main.
	testGit(t, rr.Root, "checkout", "-q", "-b", "topic")
	writeTestFile(t, rr.Root, "topic.txt", "topic\n")
	testGit(t, rr.Root, "add", "--", "topic.txt")
	testGit(t, rr.Root, "commit", "-qm", "topic work")
	testGit(t, rr.Root, "checkout", "-q", "main")
	meta.Refs = append(meta.Refs, Ref{Kind: RefLocalBranch, Name: "topic", FullName: "refs/heads/topic"})

	a, _, tt := dialogFixture(t, meta)

	confirmDeleteBranch(a, "topic")
	settleDialog(tt)
	b := a.dialogs().branch
	if !b.open.Peek() || b.tab.Peek() != 1 || !tt.HasText("分支名") || !tt.HasText("类型") {
		t.Fatalf("delete branch tab did not open: %q", tt.Texts())
	}
	mainInfo, ok := tt.AccessByRole(ui.RoleCheckBox, "选择分支 main")
	if !ok || !mainInfo.Disabled || mainInfo.Checked {
		t.Fatalf("current branch checkbox in delete table: ok=%v info=%+v", ok, mainInfo)
	}
	topicInfo, ok := tt.AccessByRole(ui.RoleCheckBox, "选择分支 topic")
	if !ok || topicInfo.Disabled || !topicInfo.Checked {
		t.Fatalf("topic checkbox in delete table: ok=%v info=%+v", ok, topicInfo)
	}
	// Cancel by Esc changes nothing.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if b.open.Peek() {
		t.Fatal("Esc did not close the branch dialog")
	}
	if got := testGit(t, rr.Root, "branch", "--list", "topic"); got == "" {
		t.Fatal("cancelled delete removed the branch")
	}

	confirmDeleteBranch(a, "topic")
	settleDialog(tt)
	clickRoleButton(t, tt, "删除分支")
	waitDialogUntil(t, tt, "unmerged branch rejected inline", func() bool {
		return b.deleteErr.Peek() != "" && a.busyCount.Peek() == 0
	})
	if a.errorDialogOpen.Peek() {
		t.Fatal("ErrBranchUnmerged opened the ordinary error modal instead of an inline reason")
	}
	settleDialog(tt)
	if !b.open.Peek() || !strings.Contains(b.deleteErr.Peek(), "尚未合并") {
		t.Fatalf("unmerged delete error = %q open=%v", b.deleteErr.Peek(), b.open.Peek())
	}
	if !tt.HasText("尚未合并") {
		t.Fatalf("unmerged inline reason missing: %q", tt.Texts())
	}
	if got := testGit(t, rr.Root, "branch", "--list", "topic"); got == "" {
		t.Fatal("first confirm (-d) deleted an unmerged branch")
	}

	if err := tt.Click("忽略合并状态强行删除"); err != nil {
		t.Fatalf("check force delete: %v", err)
	}
	tt.Frame()
	if !b.forceDelete.Peek() {
		t.Fatal("force delete checkbox did not set state")
	}
	clickRoleButton(t, tt, "删除分支")
	waitDialogUntil(t, tt, "force deleted", func() bool {
		return a.busyCount.Peek() == 0 && !b.open.Peek() && a.lastNotice.Peek() == "已删除分支 topic"
	})
	if got := testGit(t, rr.Root, "branch", "--list", "topic"); got != "" {
		t.Fatalf("force delete left the branch behind: %q", got)
	}
	if a.errorDialogOpen.Peek() {
		t.Fatal("force delete left an error dialog open")
	}

	// A merged branch deletes without forcing.
	testGit(t, rr.Root, "branch", "merged")
	meta.Refs = append(meta.Refs, Ref{Kind: RefLocalBranch, Name: "merged", FullName: "refs/heads/merged"})
	a.dialogs().lastMeta = meta
	confirmDeleteBranch(a, "merged")
	settleDialog(tt)
	if !tt.HasText("merged") {
		t.Fatalf("merged branch is not in the real delete table: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "删除分支")
	waitDialogUntil(t, tt, "merged branch deleted", func() bool {
		return a.busyCount.Peek() == 0 && a.lastNotice.Peek() == "已删除分支 merged"
	})
	if b.forceDelete.Peek() {
		t.Fatal("merged branch deletion unexpectedly forced")
	}
	if got := testGit(t, rr.Root, "branch", "--list", "merged"); got != "" {
		t.Fatalf("merged branch remained: %q", got)
	}
}

func TestDialogsDiscardAndDeleteUntracked(t *testing.T) {
	meta, rr := dialogRepoMeta(t)
	a, _, tt := dialogFixture(t, meta)

	if err := os.WriteFile(filepath.Join(rr.Root, "seed.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	confirmDiscardChanges(a, rr, []string{"seed.txt"})
	settleDialog(tt)
	if !tt.HasText("丢弃更改") || !tt.HasText("恢复文件改动") || !tt.HasText("重置所有") || !tt.HasText("seed.txt") {
		t.Fatalf("discard confirm texts = %q", tt.Texts())
	}
	if !tt.HasText("无法恢复") || tt.HasText("永久删除") {
		t.Fatal("discard dialog lacks the irreversible warning or uses the untracked-delete wording")
	}
	// The confirm button disables while a write is in progress.
	a.busyCount.Set(1)
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "丢弃更改"); !ok || !info.Disabled {
		t.Errorf("discard button while busy: %+v ok=%v", info, ok)
	}
	a.busyCount.Set(0)
	tt.Frame()
	if err := tt.Click("丢弃更改"); err != nil {
		t.Fatalf("click discard: %v", err)
	}
	waitDialogUntil(t, tt, "discarded", func() bool {
		return a.busyCount.Peek() == 0 && !a.dialogs().discardDlg.open.Peek() && a.lastNotice.Peek() == "已丢弃改动"
	})
	if b, _ := os.ReadFile(filepath.Join(rr.Root, "seed.txt")); string(b) != "seed\n" {
		t.Fatalf("discard did not restore the file: %q", b)
	}

	// Untracked files use the permanent-delete wording, never the discard one.
	writeTestFile(t, rr.Root, "notes/new.txt", "new\n")
	confirmDeleteUntracked(a, rr, []string{"notes/new.txt"})
	settleDialog(tt)
	if !tt.HasText("删除文件") || !tt.HasText("以下未跟踪文件将被永久删除，且无法恢复：") || !tt.HasText("notes/new.txt") {
		t.Fatalf("untracked confirm texts = %q", tt.Texts())
	}
	if tt.HasText("尚未暂存") {
		t.Fatal("untracked delete uses the discard wording")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("click delete untracked: %v", err)
	}
	waitDialogUntil(t, tt, "untracked deleted", func() bool {
		return a.busyCount.Peek() == 0 && !a.dialogs().untracked.open.Peek() && a.lastNotice.Peek() == "已删除文件"
	})
	if _, err := os.Lstat(filepath.Join(rr.Root, "notes", "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("untracked file still exists: %v", err)
	}

	// Cancelling keeps the file, and a list longer than five ends with the
	// remainder summary.
	writeTestFile(t, rr.Root, "keep.txt", "keep\n")
	confirmDeleteUntracked(a, rr, []string{"keep.txt"})
	settleDialog(tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, err := os.Stat(filepath.Join(rr.Root, "keep.txt")); err != nil {
		t.Fatalf("Escancel deleted keep.txt: %v", err)
	}
	if a.dialogs().untracked.open.Peek() {
		t.Fatal("Esc did not close the untracked confirm")
	}

	many := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"}
	confirmDeleteUntracked(a, rr, many)
	settleDialog(tt)
	if !tt.HasText("…以及另外 2 个文件") {
		t.Fatalf("long confirm list has no remainder summary: %q", tt.Texts())
	}
	if tt.HasText("a6") || tt.HasText("a7") {
		t.Fatal("long confirm list shows more than five paths")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
}

func TestDialogsErrorDetailsCopyAndClose(t *testing.T) {
	meta, _ := dialogRepoMeta(t)
	a, _, tt := dialogFixture(t, meta)

	if err := tt.Focus("分支"); err != nil {
		t.Fatalf("focus trigger: %v", err)
	}
	a.showErrorDialog("提交", &GitError{
		Kind:   ErrGit,
		Op:     "commit",
		Args:   []string{"commit", "-m", "msg"},
		Stderr: "fatal: boom\nsecond line",
	})
	settleDialog(tt)
	if !tt.HasText("提交失败") || !tt.HasText("boom") || !tt.HasText("git commit -m msg") {
		t.Fatalf("error modal texts = %q", tt.Texts())
	}
	if !tt.HasText("复制详情") || !tt.HasText("关闭") {
		t.Fatalf("error modal buttons missing: %q", tt.Texts())
	}
	info, ok := tt.AccessByRole(ui.RoleDialog, "")
	if !ok {
		t.Fatal("error modal has no dialog role")
	}
	if info.Bounds.W < 555 || info.Bounds.W > 565 {
		t.Errorf("error modal width = %.1f, want 560", info.Bounds.W)
	}

	wantClip := dialogDetailText(a.errorDialog.Peek())
	if err := tt.Click("复制详情"); err != nil {
		t.Fatalf("click copy details: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != wantClip {
		t.Fatalf("clipboard = %q, want %q", got, wantClip)
	}
	if a.lastNotice.Peek() != "已复制" {
		t.Fatalf("copy notice = %q", a.lastNotice.Peek())
	}
	if !a.errorDialogOpen.Peek() {
		t.Fatal("copying details closed the error modal")
	}
	if !tt.HasText("提交失败") {
		t.Fatal("error modal vanished after copy details")
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click close: %v", err)
	}
	tt.Frame()
	if a.errorDialogOpen.Peek() || tt.HasText("提交失败") {
		t.Fatal("关闭 did not close the error modal")
	}
	if !tt.Focused("分支") {
		t.Error("focus did not return to the trigger after closing the error modal")
	}

	// Esc closes too and returns focus.
	if err := tt.Focus("分支"); err != nil {
		t.Fatal(err)
	}
	a.showErrorDialog("提交", &GitError{Kind: ErrGitMissing, Op: "version"})
	settleDialog(tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.errorDialogOpen.Peek() {
		t.Fatal("Esc did not close the error modal")
	}
	if !tt.Focused("分支") {
		t.Error("focus did not return to the trigger after Esc")
	}

	// Cancellation never opens a modal.
	a.showErrorDialog("提交", &GitError{Kind: ErrCanceled, Op: "commit"})
	tt.Frame()
	if a.errorDialogOpen.Peek() {
		t.Fatal("ErrCanceled opened an error dialog")
	}

	// showErrorDialog uses the task 20 explanation (Timeout text), not the old
	// duplicate wording.
	a.showErrorDialog("拉取", &GitError{Kind: ErrTimeout, Op: "pull"})
	settleDialog(tt)
	if !tt.HasText("操作超时（120 秒）") || !tt.HasText("检查网络或稍后重试") {
		t.Fatalf("timeout explanation missing: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
}

func TestShortcutRefreshViewsAndFilter(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)

	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("default pick = %q, want working", a.sidebarPick.Peek())
	}
	before := a.refreshRev.Peek()
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if a.refreshRev.Peek() <= before {
		t.Fatal("Ctrl/Cmd+R did not request a refresh")
	}
	// The scheduler coalesces a second request while the first refresh is in
	// flight; complete it before exercising F5 separately.
	a.scheduler.Complete(1)
	before = a.refreshRev.Peek()
	tt.Key(0, ui.KeyF5)
	tt.Frame()
	if a.refreshRev.Peek() <= before {
		t.Fatal("F5 did not request a refresh")
	}

	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.sidebarPick.Peek() != "history" {
		t.Fatalf("Ctrl/Cmd+2 pick = %q", a.sidebarPick.Peek())
	}
	a.historyAllBranches.Set(false)
	a.historyRef.Set("feature/x")
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.sidebarPick.Peek() != "history" || a.historyRef.Peek() != "" || !a.historyAllBranches.Peek() {
		t.Fatalf("Ctrl/Cmd+2 did not reset history scope: pick=%q ref=%q all=%v",
			a.sidebarPick.Peek(), a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
	a.historyRef.Set("b:zeta")
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("Ctrl/Cmd+1 pick = %q", a.sidebarPick.Peek())
	}

	calls := 0
	focusHistoryFilter = func(*app) bool { calls++; return true }
	t.Cleanup(func() { focusHistoryFilter = nil })
	tt.Key(ui.Cmd, ui.KeyF)
	if calls != 0 {
		t.Fatal("Ctrl/Cmd+F focused the history filter while working copy was shown")
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	// The history view installs its own focusHistoryFilter when built; swap
	// in the counting stub after that to observe the shortcut dispatch.
	focusHistoryFilter = func(*app) bool { calls++; return true }
	tt.Key(ui.Cmd, ui.KeyF)
	if calls != 1 {
		t.Fatalf("Ctrl/Cmd+F history filter calls = %d, want 1", calls)
	}

	// Without a repository none of the repo-scoped shortcuts refresh.
	a.repoPath.Set("")
	a.repoGen.Set(0)
	tt.Frame()
	before = a.refreshRev.Peek()
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Key(0, ui.KeyF5)
	tt.Frame()
	if a.refreshRev.Peek() != before {
		t.Fatal("repo shortcuts refreshed with no repository")
	}
}

func TestBranchesViewUsesDialogsAndKeepsRefreshShortcut(t *testing.T) {
	// Static-call smoke: the branch sidebar hook and shell hook both point at
	// the task 20 implementation, not at nil.
	if openBranchDialog == nil || confirmDeleteBranch == nil || confirmDiscardChanges == nil || confirmDeleteUntracked == nil {
		t.Fatal("a task 20 dialog hook is nil")
	}
}
