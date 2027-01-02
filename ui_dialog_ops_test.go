package main

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func mergeDialogTestRows() ([]CommitRow, string, string) {
	hashA := strings.Repeat("a", 40)
	hashB := strings.Repeat("b", 40)
	raw := []Commit{
		{Hash: hashA, ShortHash: "aaaaaaa", Subject: "Ada first", AuthorName: "Ada"},
		{Hash: hashB, ShortHash: "bbbbbbb", Subject: "Grace second", AuthorName: "Grace"},
		{Hash: strings.Repeat("c", 40), ShortHash: "ccccccc", Subject: "Grace mentions Ada", AuthorName: "Grace"},
	}
	rows, _ := layoutGraph(raw)
	return rows, hashA, hashB
}

func recvTestChannel[T any](t *testing.T, tt *ui.Tester, what string, ch <-chan T) T {
	t.Helper()
	for i := 0; i < 5000; i++ {
		tt.Frame()
		select {
		case v := <-ch:
			return v
		default:
		}
		runtime.Gosched()
	}
	var zero T
	t.Fatalf("timed out waiting for %s; texts=%q", what, tt.Texts())
	return zero
}

func TestMergeDialogValidationAndRebaseMutex(t *testing.T) {
	if got := mergeDialogBlockReason("", true, false, false, false, false, "90"); got != "请选择要合并的提交" {
		t.Fatalf("empty merge selection reason = %q", got)
	}
	o, reason := mergeDialogOptions(false, false, false, false, false, "90")
	if reason != "" || !o.NoCommit {
		t.Fatalf("unchecked commit-merge mapping: opts=%+v reason=%q", o, reason)
	}
	o, reason = mergeDialogOptions(true, true, true, false, true, "75")
	if reason != "" || o.NoCommit || !o.IncludeMessages || !o.NoFastForward || o.RenameThreshold != 75 {
		t.Fatalf("merge option mapping: opts=%+v reason=%q", o, reason)
	}
	if _, reason := mergeDialogOptions(false, true, false, false, false, "90"); reason == "" {
		t.Fatal("include-messages with NoCommit should be rejected")
	}
	for _, bad := range []string{"", "0", "101", "abc"} {
		if _, reason := mergeDialogOptions(true, false, false, false, true, bad); reason == "" {
			t.Errorf("rename threshold %q should be rejected", bad)
		}
	}
	for _, good := range []string{"1", "100", " 90 "} {
		if _, reason := mergeDialogOptions(true, false, false, false, true, good); reason != "" {
			t.Errorf("rename threshold %q rejected: %q", good, reason)
		}
	}
	if _, reason := mergeDialogOptions(true, false, false, false, false, "not-a-number"); reason != "" {
		t.Fatalf("omitted detection should omit threshold: %q", reason)
	}
	if _, reason := mergeDialogOptions(true, false, true, true, false, "90"); reason == "" ||
		!strings.Contains(reason, "变基") {
		t.Fatalf("rebase + no-ff reason = %q", reason)
	}
	if _, reason := mergeDialogOptions(true, false, false, true, true, "90"); reason == "" {
		t.Fatal("rebase + rename detection should be rejected")
	}
	o, reason = mergeDialogOptions(true, false, false, true, false, "90")
	if reason != "" || !o.Rebase || o.NoCommit || o.NoFastForward || o.RenameThreshold != 0 {
		t.Fatalf("valid rebase mapping: opts=%+v reason=%q", o, reason)
	}
}

func TestMergeDialogChooserRequestCancelAndBusy(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	rows, hashA, _ := mergeDialogTestRows()
	queries := make(chan HistoryQuery, 16)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		queries <- q
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: 2}, nil
	}
	type mergeCall struct {
		rev  string
		opts MergeOptions
	}
	calls := make(chan mergeCall, 4)
	a.hooks.mergeWithOptions = func(_ context.Context, _ *gitService, _ RepoInfo, rev string, o MergeOptions) error {
		calls <- mergeCall{rev: rev, opts: o}
		return nil
	}

	a.openMergeDialog(meta)
	st := a.dialogs().merge
	waitTesterUntil(t, tt, "merge dialog and fake history rows", func() bool {
		return st.open.Peek() && tt.HasText("Ada first") && tt.HasText("Grace second")
	})
	for _, want := range []string{
		"选择一个提交合并到当前的分支", "立即提交合并（如果没有冲突）",
		"包括被合并提交的信息内容", "无论快进更新是否可以被执行都创建一个新的提交",
		"用变基代替合并（警告：请确保您还没有推送您的变更）", "检测相似的重命名", "重命名阈值（百分比）",
	} {
		if !tt.HasText(want) {
			t.Errorf("merge dialog missing %q: %q", want, tt.Texts())
		}
	}
	if !st.commitMerge.Peek() || st.includeMessages.Peek() || st.noFastForward.Peek() ||
		st.rebase.Peek() || st.detectRenames.Peek() || st.renameThreshold.Peek() != "90" {
		t.Fatalf("merge defaults = merge:%v include:%v noff:%v rebase:%v detect:%v threshold:%q",
			st.commitMerge.Peek(), st.includeMessages.Peek(), st.noFastForward.Peek(),
			st.rebase.Peek(), st.detectRenames.Peek(), st.renameThreshold.Peek())
	}
	q := recvTestChannel(t, tt, "merge dialog history loader", queries)
	if q.Scope != HistoryAllBranches || q.ShowRemote != a.historyShowRemote.Peek() || q.Order != a.historyOrder.Peek() {
		t.Fatalf("default merge chooser query = %+v", q)
	}
	if !anyDisabledButton(tt, "确定") {
		t.Fatal("Merge confirm should be disabled before a commit is selected")
	}

	// Author filtering only filters loaded rows; changing scope/remote/order
	// reloads with the History query fields.
	st.author.Set("Ada")
	tt.Frame()
	if tt.HasText("Grace second") || tt.HasText("Grace mentions Ada") || !tt.HasText("Ada first") {
		t.Fatalf("author filter did not narrow loaded merge rows: %q", tt.Texts())
	}
	// Drain the initial query before changing the loader inputs.
	for len(queries) > 0 {
		<-queries
	}
	st.scope.Set(historyScopeCurrentLabel)
	st.showRemote.Set(false)
	st.order.Set(historyOrderAncestorLabel)
	tt.Frame()
	waitTesterUntil(t, tt, "merge chooser reload query", func() bool {
		select {
		case q = <-queries:
			return q.Scope == HistoryCurrentBranch && !q.ShowRemote && q.Order == HistoryAncestorOrder
		default:
			return false
		}
	})
	if q.ShowRemote || q.Order != HistoryAncestorOrder {
		t.Fatalf("merge chooser query after filters = %+v", q)
	}

	// Cancel never writes.
	st.selectedHash.Set(hashA)
	tt.Frame()
	if anyDisabledButton(tt, "确定") {
		t.Fatal("Merge confirm still disabled after selecting a commit")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel merge: %v", err)
	}
	tt.Frame()
	if st.open.Peek() {
		t.Fatal("merge dialog stayed open after cancel")
	}
	select {
	case c := <-calls:
		t.Fatalf("cancelled Merge wrote: %+v", c)
	default:
	}

	// Busy disables confirm and cannot start a write.
	a.openMergeDialog(meta)
	waitTesterUntil(t, tt, "merge reopens", func() bool { return st.open.Peek() && tt.HasText("Ada first") })
	st.selectedHash.Set(hashA)
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "确定") {
		t.Fatal("Merge confirm not disabled while busy")
	}
	a.busyCount.Set(0)
	tt.Frame()

	// The checkboxes map to the service options; the hook receives them all.
	st.includeMessages.Set(true)
	st.noFastForward.Set(true)
	st.detectRenames.Set(true)
	st.renameThreshold.Set("75")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("submit merge: %v", err)
	}
	c := recvTestChannel(t, tt, "merge hook", calls)
	if c.rev != hashA || c.opts.NoCommit || !c.opts.IncludeMessages || !c.opts.NoFastForward ||
		c.opts.Rebase || c.opts.RenameThreshold != 75 {
		t.Fatalf("merge request = rev %q opts %+v", c.rev, c.opts)
	}
	waitTesterUntil(t, tt, "merge finished", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已合并到当前分支"
	})

	// Rebase clears the conflicting options through the real checkbox handler
	// and disables them with a visible explanation.
	a.openMergeDialog(meta)
	waitTesterUntil(t, tt, "merge reopens for rebase", func() bool { return st.open.Peek() && tt.HasText("Ada first") })
	st.noFastForward.Set(true)
	st.includeMessages.Set(true)
	st.detectRenames.Set(true)
	tt.Frame()
	if err := tt.Click("用变基代替合并（警告：请确保您还没有推送您的变更）"); err != nil {
		t.Fatalf("check rebase: %v", err)
	}
	waitTesterUntil(t, tt, "rebase mutex cleared", func() bool {
		return st.rebase.Peek() && !st.noFastForward.Peek() && !st.includeMessages.Peek() && !st.detectRenames.Peek()
	})
	if !tt.HasText("这些冲突选项已禁用") {
		t.Fatalf("rebase mutex explanation missing: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel rebase dialog: %v", err)
	}
	tt.Frame()
}

func TestStashDialogDefaultsOptionsCancelAndBusy(t *testing.T) {
	meta := shellTestMeta()
	meta.Changes = []Change{
		{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"},
		{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"},
	}
	a, _, tt := dialogFixture(t, meta)
	a.selectedWCFile.Set("")
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) { return true, nil }
	type stashCall struct{ opts StashOptions }
	calls := make(chan stashCall, 4)
	a.hooks.stashPush = func(_ context.Context, _ *gitService, _ RepoInfo, o StashOptions) error {
		calls <- stashCall{o}
		return nil
	}
	open := func(m Meta) {
		t.Helper()
		a.openStashDialog(m)
		waitTesterUntil(t, tt, "stash dialog opens", func() bool {
			return a.dialogs().stash.open.Peek() && tt.HasText("是否贮藏变更？")
		})
	}
	open(meta)
	st := a.dialogs().stash
	for _, want := range []string{
		"是否贮藏变更？", "已暂存文件 / 选中的文件", "保留暂存的更改", "未跟踪的文件", "所有",
		"确定", "取消",
	} {
		if !tt.HasText(want) {
			t.Errorf("stash dialog missing %q: %q", want, tt.Texts())
		}
	}
	if st.message.Peek() != "" || st.stagedOnly.Peek() || st.keepIndex.Peek() ||
		st.includeUntracked.Peek() || st.allStash.Peek() {
		t.Fatal("stash dialog defaults are not all unchecked/empty")
	}
	if st.selectedPath != "" {
		t.Fatalf("stash unexpectedly captured a selected path: %q", st.selectedPath)
	}

	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "确定") {
		t.Fatal("Stash confirm should be disabled while busy")
	}
	a.busyCount.Set(0)
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel stash: %v", err)
	}
	tt.Frame()
	select {
	case c := <-calls:
		t.Fatalf("cancelled stash wrote: %+v", c)
	default:
	}

	// Include-untracked and a message map straight to StashOptions.
	open(meta)
	st.message.Set("work in progress")
	st.includeUntracked.Set(true)
	tt.Frame()
	clickRoleButton(t, tt, "确定")
	call := recvTestChannel(t, tt, "stash hook", calls)
	if call.opts.Message != "work in progress" || !call.opts.IncludeUntracked ||
		call.opts.KeepIndex || call.opts.StagedOnly || call.opts.AllStash || len(call.opts.Paths) != 0 {
		t.Fatalf("stash include-untracked request = %+v", call.opts)
	}
	waitTesterUntil(t, tt, "stash finished", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已贮藏更改"
	})
	for len(calls) > 0 {
		<-calls
	}

	// With a selected work-copy file the same checkbox becomes "selected
	// files": pass the path and do NOT add --staged.
	a.selectedWCFile.Set("u\x00main.go")
	open(meta)
	if st.selectedPath != "main.go" {
		t.Fatalf("stash selected path = %q", st.selectedPath)
	}
	waitTesterUntil(t, tt, "stash staged/selected checkbox enabled", func() bool {
		info, ok := tt.AccessByRole(ui.RoleCheckBox, "已暂存文件 / 选中的文件")
		return ok && !info.Disabled
	})
	if err := tt.Click("已暂存文件 / 选中的文件"); err != nil {
		t.Fatalf("select stash mode: %v", err)
	}
	tt.Frame()
	if !st.stagedOnly.Peek() {
		t.Fatal("stash mode checkbox did not become checked")
	}
	clickRoleButton(t, tt, "确定")
	call = recvTestChannel(t, tt, "selected-file stash hook", calls)
	if call.opts.StagedOnly || len(call.opts.Paths) != 1 || call.opts.Paths[0] != "main.go" {
		t.Fatalf("selected-file stash request = %+v", call.opts)
	}
	waitTesterUntil(t, tt, "selected-file stash finished", func() bool { return !st.open.Peek() })

	// Without a selected file it is the --staged mode.
	a.selectedWCFile.Set("")
	open(meta)
	st.stagedOnly.Set(true)
	tt.Frame()
	if !st.stagedOnly.Peek() || st.selectedPath != "" {
		t.Fatal("staged-only mode did not keep an empty path")
	}
	// Wait for the staged-support Async; then submit.
	waitTesterUntil(t, tt, "staged-only enabled", func() bool { return !anyDisabledButton(tt, "确定") })
	clickRoleButton(t, tt, "确定")
	call = recvTestChannel(t, tt, "staged-only stash hook", calls)
	if !call.opts.StagedOnly || len(call.opts.Paths) != 0 {
		t.Fatalf("staged-only stash request = %+v", call.opts)
	}
	waitTesterUntil(t, tt, "staged-only stash finished", func() bool { return !st.open.Peek() })

	// Old Git: the --staged checkbox is disabled with a readable reason.
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) { return false, nil }
	open(meta)
	waitTesterUntil(t, tt, "old git staged support notice", func() bool {
		return tt.HasText("当前 Git 版本不支持只贮藏已暂存文件")
	})
	box, ok := tt.AccessByRole(ui.RoleCheckBox, "已暂存文件 / 选中的文件")
	if !ok || !box.Disabled {
		t.Fatalf("old Git staged-only checkbox: ok=%v info=%+v", ok, box)
	}

	// No changes: confirm disabled with a clear reason and no hook call.
	empty := meta
	empty.Changes = nil
	open(empty)
	if !anyDisabledButton(tt, "确定") || !tt.HasText("没有可贮藏的变更") {
		t.Fatalf("empty-change stash should disable confirm with reason: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel empty stash: %v", err)
	}
	tt.Frame()
}

func TestStashDialogPureMutexAndMapping(t *testing.T) {
	o, reason := stashDialogOptions("msg", false, false, false, true, "", true)
	if reason != "" || !o.AllStash || o.Message != "msg" {
		t.Fatalf("all-stash mapping = %+v reason %q", o, reason)
	}
	if _, reason := stashDialogOptions("", true, true, false, false, "", true); reason == "" {
		t.Fatal("staged + keep-index should be rejected")
	}
	if _, reason := stashDialogOptions("", true, false, true, false, "", true); reason == "" {
		t.Fatal("staged + untracked should be rejected")
	}
	if _, reason := stashDialogOptions("", false, true, true, false, "", true); reason == "" {
		t.Fatal("keep-index + untracked should be rejected")
	}
	o, reason = stashDialogOptions("", false, false, false, true, "a.go", true)
	if reason != "" || !o.AllStash || len(o.Paths) != 0 || o.StagedOnly {
		t.Fatalf("all with an unselected current path = %+v reason %q", o, reason)
	}
	if _, reason := stashDialogOptions("", true, false, false, false, "", false); reason == "" ||
		!strings.Contains(reason, "2.35") {
		t.Fatalf("staged-only on old Git reason = %q", reason)
	}
	o, reason = stashDialogOptions("", true, false, false, false, "a.go", false)
	if reason != "" || o.StagedOnly || len(o.Paths) != 1 || o.Paths[0] != "a.go" {
		t.Fatalf("selected-file mapping = %+v reason %q", o, reason)
	}
	if got := stashDialogBlockReason(0, "", false, false, false, false, "", true); got != "没有可贮藏的变更" {
		t.Fatalf("empty-change reason = %q", got)
	}
}

func TestDiscardDialogTabsResetConfirmAndUntracked(t *testing.T) {
	meta := shellTestMeta()
	meta.Changes = append(meta.Changes, Change{
		Group: GroupUnstaged, Status: '?', Path: "temp.txt", Key: "u\x00temp.txt",
	})
	a, _, tt := dialogFixture(t, meta)
	type discardCall struct{ paths []string }
	discards := make(chan discardCall, 4)
	a.hooks.discard = func(_ context.Context, _ *gitService, _ RepoInfo, paths []string) error {
		discards <- discardCall{paths: append([]string(nil), paths...)}
		return nil
	}
	type resetCall struct{ rev, mode string }
	resets := make(chan resetCall, 4)
	a.hooks.resetCommit = func(_ context.Context, _ *gitService, _ RepoInfo, rev, mode string) error {
		resets <- resetCall{rev, mode}
		return nil
	}
	openDiscard := func() {
		t.Helper()
		a.openDiscardDialog(meta)
		waitTesterUntil(t, tt, "discard dialog opens", func() bool {
			return a.dialogs().discardDlg.open.Peek() && tt.HasText("恢复文件改动") && tt.HasText("main.go")
		})
	}
	openDiscard()
	st := a.dialogs().discardDlg
	for _, want := range []string{"丢弃更改", "恢复文件改动", "重置所有", "过滤文件", "new.go", "temp.txt"} {
		if !tt.HasText(want) {
			t.Errorf("discard dialog missing %q: %q", want, tt.Texts())
		}
	}
	if !anyDisabledButton(tt, "丢弃更改") || !tt.HasText("请选择要丢弃的文件") {
		t.Fatalf("discard without selection should be disabled with reason: %q", tt.Texts())
	}
	if st.tab.Peek() != 0 {
		t.Fatal("discard dialog did not default to the restore tab")
	}

	// Cancel never writes.
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel discard: %v", err)
	}
	tt.Frame()
	select {
	case c := <-discards:
		t.Fatalf("cancelled discard wrote: %+v", c)
	default:
	}

	openDiscard()
	// Filtering is client-side; both the tree list and checkbox selection
	// operate on the real meta.Changes snapshot.
	st.filter.Set("main")
	tt.Frame()
	if !tt.HasText("main.go") {
		t.Fatalf("discard filter did not narrow rows: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleCheckBox, "选择 new.go"); ok {
		t.Fatal("discard filter did not remove the non-matching row checkbox")
	}
	if _, ok := tt.AccessByRole(ui.RoleCheckBox, "选择未跟踪文件 temp.txt"); ok {
		t.Fatal("discard filter did not remove the non-matching untracked checkbox")
	}
	st.filter.Set("")
	tt.Frame()
	if err := tt.Click("选择 main.go"); err != nil {
		t.Fatalf("check main.go for discard: %v", err)
	}
	tt.Frame()
	if anyDisabledButton(tt, "丢弃更改") {
		t.Fatal("discard confirm still disabled after selecting a tracked file")
	}
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "丢弃更改") {
		t.Fatal("discard confirm not disabled while busy")
	}
	a.busyCount.Set(0)
	tt.Frame()
	clickRoleButton(t, tt, "丢弃更改")
	dc := recvTestChannel(t, tt, "discard hook", discards)
	if len(dc.paths) != 1 || dc.paths[0] != "main.go" {
		t.Fatalf("discard request paths = %v", dc.paths)
	}
	waitTesterUntil(t, tt, "discard finished", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已丢弃改动"
	})

	// The reset-all tab is destructive and requires a second, acknowledged
	// confirmation before calling the hard-reset service hook.
	openDiscard()
	if err := tt.Click("重置所有"); err != nil {
		t.Fatalf("switch discard reset tab: %v", err)
	}
	tt.Frame()
	if st.tab.Peek() != 1 || !tt.HasText("点击“重置所有”来取消所有的本地变更，包括所有的文件变更和合并状态元数据。") {
		t.Fatalf("reset-all tab missing: tab=%d texts=%q", st.tab.Peek(), tt.Texts())
	}
	clickRoleButton(t, tt, "重置所有")
	waitTesterUntil(t, tt, "reset-all second confirmation", func() bool { return st.resetConfirm.Peek() })
	if !anyDisabledButton(tt, "确认重置所有") || !tt.HasText("我了解所有未提交的更改和合并状态将丢失") {
		t.Fatalf("reset-all confirm not gated by acknowledgement: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel reset-all confirmation: %v", err)
	}
	tt.Frame()
	if st.resetConfirm.Peek() || !st.open.Peek() {
		t.Fatal("cancel reset-all should only close the second confirmation")
	}
	clickRoleButton(t, tt, "重置所有")
	waitTesterUntil(t, tt, "reset-all second confirmation reopened", func() bool { return st.resetConfirm.Peek() })
	if err := tt.Click("我了解所有未提交的更改和合并状态将丢失"); err != nil {
		t.Fatalf("ack reset-all: %v", err)
	}
	tt.Frame()
	clickRoleButton(t, tt, "确认重置所有")
	rc := recvTestChannel(t, tt, "reset-all hook", resets)
	if rc.rev != "HEAD" || rc.mode != "hard" {
		t.Fatalf("reset-all request = %+v", rc)
	}
	waitTesterUntil(t, tt, "reset-all finished", func() bool {
		return !st.resetConfirm.Peek() && !st.open.Peek() && a.lastNotice.Peek() == "已重置所有更改"
	})

	// An untracked selection leaves Discard for the explicit delete flow.
	openDiscard()
	if err := tt.Click("选择未跟踪文件 temp.txt"); err != nil {
		t.Fatalf("check untracked for discard: %v", err)
	}
	tt.Frame()
	if err := tt.Click("丢弃更改"); err != nil {
		t.Fatalf("submit untracked discard: %v", err)
	}
	tt.Frame()
	if st.open.Peek() || !a.dialogs().untracked.open.Peek() {
		t.Fatalf("untracked selection should open explicit delete confirmation: discard=%v untracked=%v",
			st.open.Peek(), a.dialogs().untracked.open.Peek())
	}
	select {
	case c := <-discards:
		t.Fatalf("untracked selection must not go through restore discard: %+v", c)
	default:
	}
	if !tt.HasText("删除文件") || !tt.HasText("temp.txt") {
		t.Fatalf("untracked delete confirmation missing text: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
}

func TestTagDialogDefaultsValidationAndSubmit(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.verifyCommit = func(context.Context, *gitRunner, RepoInfo, string) error { return nil }
	type tagCall struct{ opts TagOptions }
	adds := make(chan tagCall, 8)
	a.hooks.createTag = func(_ context.Context, _ *gitService, _ RepoInfo, o TagOptions) error {
		adds <- tagCall{o}
		return nil
	}
	type pushCall struct {
		remote, name string
		force        bool
	}
	pushes := make(chan pushCall, 8)
	a.hooks.pushTag = func(_ context.Context, _ *gitService, _ RepoInfo, remote, name string, force bool) error {
		pushes <- pushCall{remote: remote, name: name, force: force}
		return nil
	}
	open := func() {
		t.Helper()
		a.openTagDialog(meta)
		waitTesterUntil(t, tt, "tag dialog opens", func() bool {
			return a.dialogs().tag.open.Peek() && tt.HasText("标签名称")
		})
	}
	open()
	st := a.dialogs().tag
	for _, want := range []string{
		"标签", "添加标签", "删除标签", "标签名称", "工作副本原本", "指定的提交：",
		"推送标签", "高级选项",
	} {
		if !tt.HasText(want) {
			t.Errorf("tag dialog missing %q: %q", want, tt.Texts())
		}
	}
	if st.tab.Peek() != 0 || st.targetKind.Peek() != "working" || st.lightweight.Peek() ||
		st.message.Peek() != "" || st.push.Peek() || st.forceMove.Peek() {
		t.Fatal("tag dialog defaults are wrong")
	}
	if !anyDisabledButton(tt, "添加标签") {
		t.Fatal("tag add button should be disabled with an empty name")
	}

	// Cancel never writes.
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel tag: %v", err)
	}
	tt.Frame()
	select {
	case c := <-adds:
		t.Fatalf("cancelled tag wrote: %+v", c)
	default:
	}

	// Annotated is the default; a missing message must disable the button
	// with a reason and never call the hook.
	open()
	st.name.Set("v2.0.0")
	tt.Frame()
	if !anyDisabledButton(tt, "添加标签") || !tt.HasText("附注标签需要填写信息") {
		t.Fatalf("annotated tag should require a message: %q", tt.Texts())
	}
	if err := tt.Click("高级选项"); err != nil {
		t.Fatalf("expand tag advanced options: %v", err)
	}
	tt.Frame()
	if !st.advanced.Peek() || !tt.HasText("移动现有标签") || !tt.HasText("轻量级标签（不推荐使用）") || !tt.HasText("信息:") {
		t.Fatalf("advanced tag options missing: %q", tt.Texts())
	}
	st.message.Set("release notes")
	st.push.Set(true)
	st.remote.Set("upstream")
	tt.Frame()
	// busy disables the primary action even when the form is valid
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "添加标签") {
		t.Fatal("tag add button should be disabled while busy")
	}
	a.busyCount.Set(0)
	tt.Frame()
	clickRoleButton(t, tt, "添加标签")
	got := recvTestChannel(t, tt, "tag create hook", adds)
	if got.opts.Name != "v2.0.0" || got.opts.Target != "HEAD" || got.opts.Message != "release notes" ||
		got.opts.Lightweight || got.opts.ForceMove || got.opts.PushRemote != "" {
		t.Fatalf("local annotated TagOptions = %+v", got.opts)
	}
	pc := recvTestChannel(t, tt, "tag push hook", pushes)
	if pc.remote != "upstream" || pc.name != "v2.0.0" || pc.force {
		t.Fatalf("tag push request = %+v", pc)
	}
	waitTesterUntil(t, tt, "tag create finished", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已创建标签 v2.0.0"
	})

	// Lightweight maps to Lightweight=true with no message; moving an existing
	// tag is an explicit advanced option and reaches ForceMove.
	open()
	st.name.Set("v1")
	tt.Frame()
	if !anyDisabledButton(tt, "添加标签") || !tt.HasText("标签已存在") {
		t.Fatalf("existing tag without move should be rejected: %q", tt.Texts())
	}
	st.advanced.Set(true)
	st.lightweight.Set(true)
	st.forceMove.Set(true)
	tt.Frame()
	if anyDisabledButton(tt, "添加标签") {
		t.Fatalf("forced lightweight existing tag should be enabled: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "添加标签")
	got = recvTestChannel(t, tt, "lightweight tag hook", adds)
	if got.opts.Name != "v1" || !got.opts.Lightweight || !got.opts.ForceMove ||
		got.opts.Message != "" || got.opts.Target != "HEAD" || got.opts.PushRemote != "" {
		t.Fatalf("lightweight move TagOptions = %+v", got.opts)
	}
	waitTesterUntil(t, tt, "lightweight move finished", func() bool { return !st.open.Peek() })

	// A History entry preselects the specified commit as the tag target.
	a.openTagDialogForCommit(meta, CommitRow{Commit: Commit{
		Hash: strings.Repeat("c", 40), Subject: "Target commit",
	}})
	waitTesterUntil(t, tt, "tag dialog from commit opens", func() bool { return st.open.Peek() })
	hashC := strings.Repeat("c", 40)
	if st.targetKind.Peek() != "commit" || st.commitHash.Peek() != hashC || st.rev != hashC ||
		!strings.Contains(st.label, "Target commit") {
		t.Fatalf("history tag target: kind=%q hash=%q rev=%q label=%q",
			st.targetKind.Peek(), st.commitHash.Peek(), st.rev, st.label)
	}
	st.name.Set("v2.1.0")
	st.advanced.Set(true)
	st.message.Set("on target")
	waitTesterUntil(t, tt, "tag commit probe ok", func() bool { return st.probe.state.Peek() == "ok" })
	clickRoleButton(t, tt, "添加标签")
	got = recvTestChannel(t, tt, "history tag hook", adds)
	if got.opts.Target != hashC || got.opts.Name != "v2.1.0" || got.opts.Message != "on target" || got.opts.Lightweight {
		t.Fatalf("history tag TagOptions = %+v", got.opts)
	}
	waitTesterUntil(t, tt, "history tag finished", func() bool { return !st.open.Peek() })

	// The delete tab removes locally and from every configured remote.
	opens := 0
	var deleted []string
	var remoteCalls []string
	a.hooks.deleteTag = func(_ context.Context, _ *gitService, _ RepoInfo, name string) error {
		deleted = append(deleted, name)
		return nil
	}
	a.hooks.deleteTagRemote = func(_ context.Context, _ *gitService, _ RepoInfo, remote, name string) error {
		remoteCalls = append(remoteCalls, remote+"/"+name)
		return nil
	}
	open()
	opens++
	if err := tt.Click("删除标签"); err != nil {
		t.Fatalf("switch to delete tag tab: %v", err)
	}
	tt.Frame()
	if st.tab.Peek() != 1 || !tt.HasText("需要移除的标签:") || !tt.HasText("从全部远端删除标签") {
		t.Fatalf("delete tag tab missing: tab=%d texts=%q", st.tab.Peek(), tt.Texts())
	}
	if !anyDisabledButton(tt, "删除标签") || !tt.HasText("请选择要删除的标签") {
		t.Fatalf("delete tag without selection should be disabled: %q", tt.Texts())
	}
	st.deleteName.Set("v1")
	st.deleteAllRemotes.Set(true)
	tt.Frame()
	clickRoleButton(t, tt, "删除标签")
	var wantCalls int
	waitTesterUntil(t, tt, "delete tag finished", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已删除标签 v1"
	})
	_ = wantCalls
	_ = opens
	if len(deleted) != 1 || deleted[0] != "v1" || len(remoteCalls) != 2 ||
		remoteCalls[0] != "origin/v1" || remoteCalls[1] != "upstream/v1" {
		t.Fatalf("delete tag calls: local=%v remotes=%v", deleted, remoteCalls)
	}
}

func TestTagDialogRemoteDeleteFailureIsInline(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.deleteTag = func(context.Context, *gitService, RepoInfo, string) error { return nil }
	var remoteCalls []string
	a.hooks.deleteTagRemote = func(_ context.Context, _ *gitService, _ RepoInfo, remote, name string) error {
		remoteCalls = append(remoteCalls, remote+"/"+name)
		if remote == "origin" {
			return errors.New("push denied")
		}
		return nil
	}
	a.openTagDialog(meta)
	st := a.dialogs().tag
	waitTesterUntil(t, tt, "tag dialog opens for delete failure", func() bool { return st.open.Peek() })
	if err := tt.Click("删除标签"); err != nil {
		t.Fatalf("switch delete tag tab: %v", err)
	}
	tt.Frame()
	st.deleteName.Set("v0.9")
	st.deleteAllRemotes.Set(true)
	tt.Frame()
	clickRoleButton(t, tt, "删除标签")
	waitTesterUntil(t, tt, "remote tag delete failure inline", func() bool {
		return st.deleteErr.Peek() != "" && a.busyCount.Peek() == 0
	})
	if !strings.Contains(st.deleteErr.Peek(), "origin") || !strings.Contains(st.deleteErr.Peek(), "push denied") {
		t.Fatalf("remote delete inline error = %q", st.deleteErr.Peek())
	}
	if !st.open.Peek() || a.errorDialogOpen.Peek() {
		t.Fatalf("remote delete failure state: open=%v errorDialog=%v", st.open.Peek(), a.errorDialogOpen.Peek())
	}
	if len(remoteCalls) != 1 || remoteCalls[0] != "origin/v0.9" {
		t.Fatalf("remote delete should stop after the first failure: %v", remoteCalls)
	}
	if !tt.HasText("push denied") {
		t.Fatalf("inline remote delete error not rendered: %q", tt.Texts())
	}
}

func TestBranchDialogFakeHooksAndValidation(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.verifyCommit = func(context.Context, *gitRunner, RepoInfo, string) error { return nil }
	type createCall struct {
		name, start string
		checkout    bool
	}
	creates := make(chan createCall, 4)
	a.hooks.createBranchEx = func(_ context.Context, _ *gitService, _ RepoInfo, name, start string, checkout bool) error {
		creates <- createCall{name, start, checkout}
		return nil
	}
	type deleteCall struct{ kind, first, second string }
	deletes := make(chan deleteCall, 8)
	a.hooks.deleteBranch = func(_ context.Context, _ *gitService, _ RepoInfo, name string, force bool) error {
		deletes <- deleteCall{"local", name, "force=" + strings.TrimSpace(map[bool]string{true: "1", false: "0"}[force])}
		return nil
	}
	a.hooks.deleteRemoteBranch = func(_ context.Context, _ *gitService, _ RepoInfo, remote, branch string) error {
		deletes <- deleteCall{"remote", remote, branch}
		return nil
	}

	// Pure field validation and target mapping.
	if got := branchDialogCreateBlockReason("", "working", "", meta); got != "请输入分支名称" {
		t.Fatalf("empty branch name reason = %q", got)
	}
	if got := branchDialogCreateBlockReason("feature/new", "commit", " ", meta); got != "请输入指定的提交" {
		t.Fatalf("empty specified commit reason = %q", got)
	}
	if got := branchDialogCreateBlockReason("feature/new", "commit", "-bad", meta); got == "" {
		t.Fatal("invalid specified commit should be rejected")
	}
	if got := branchDialogCreateBlockReason("main", "working", "", meta); got != "本地分支已存在" {
		t.Fatalf("existing branch reason = %q", got)
	}
	name, start, checkout, reason := branchDialogCreatePlan("feature/new", "commit", "deadbeef", false, meta)
	if reason != "" || name != "feature/new" || start != "deadbeef" || checkout {
		t.Fatalf("specified-commit plan = %q %q %v %q", name, start, checkout, reason)
	}
	name, start, checkout, reason = branchDialogCreatePlan("feature/new", "working", "", true, meta)
	if reason != "" || name != "feature/new" || start != "" || !checkout {
		t.Fatalf("working-copy plan = %q %q %v %q", name, start, checkout, reason)
	}

	a.openBranchDialog("")
	waitTesterUntil(t, tt, "branch dialog opens", func() bool {
		return a.dialogs().branch.open.Peek() && tt.HasText("新分支：")
	})
	b := a.dialogs().branch
	if !b.checkout.Peek() || b.startKind.Peek() != "working" || b.tab.Peek() != 0 {
		t.Fatalf("branch defaults: checkout=%v startKind=%q tab=%d",
			b.checkout.Peek(), b.startKind.Peek(), b.tab.Peek())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel branch dialog: %v", err)
	}
	tt.Frame()
	select {
	case c := <-creates:
		t.Fatalf("cancelled branch create wrote: %+v", c)
	default:
	}

	a.openBranchDialog("")
	waitTesterUntil(t, tt, "branch dialog reopens", func() bool { return b.open.Peek() })
	b.name.Set("feature/fake")
	b.startKind.Set("commit")
	b.commitHash.Set(strings.Repeat("d", 40))
	waitTesterUntil(t, tt, "branch commit probe ok", func() bool { return b.probe.state.Peek() == "ok" })
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "创建分支") {
		t.Fatal("branch create button should be disabled while busy")
	}
	a.busyCount.Set(0)
	tt.Frame()
	clickRoleButton(t, tt, "创建分支")
	cc := recvTestChannel(t, tt, "createBranchEx hook", creates)
	if cc.name != "feature/fake" || cc.start != strings.Repeat("d", 40) || !cc.checkout {
		t.Fatalf("create branch request = %+v", cc)
	}
	waitTesterUntil(t, tt, "branch created via hook", func() bool {
		return !b.open.Peek() && a.lastNotice.Peek() == "已创建分支 feature/fake"
	})

	// Delete tab uses the real ref rows, including a remote branch.
	a.openBranchDialog("")
	waitTesterUntil(t, tt, "branch dialog reopens for delete", func() bool { return b.open.Peek() })
	if err := tt.Click("删除分支"); err != nil {
		t.Fatalf("switch branch delete tab: %v", err)
	}
	tt.Frame()
	foundRemote := false
	for _, row := range b.deleteRows {
		if row.Kind == RefRemoteBranch && row.Name == "origin/main" {
			foundRemote = true
			row.checked.Set(true)
		}
	}
	if !foundRemote {
		t.Fatalf("remote branch row missing from real delete table")
	}
	tt.Frame()
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "删除分支") {
		t.Fatal("branch delete button should be disabled while busy")
	}
	a.busyCount.Set(0)
	tt.Frame()
	clickRoleButton(t, tt, "删除分支")
	dc := recvTestChannel(t, tt, "deleteRemoteBranch hook", deletes)
	if dc.kind != "remote" || dc.first != "origin" || dc.second != "main" {
		t.Fatalf("remote delete request = %+v", dc)
	}
	waitTesterUntil(t, tt, "remote branch deleted", func() bool {
		return !b.open.Peek() && a.lastNotice.Peek() == "已删除远端分支 origin/main"
	})
}

func TestTagDialogPureValidation(t *testing.T) {
	meta := remoteDialogTestMeta()
	if got := tagDialogNameError("v1", meta); !strings.Contains(got, "标签已存在") {
		t.Fatalf("existing tag without force = %q", got)
	}
	if got := tagDialogNameErrorMode("v1", meta, true); got != "" {
		t.Fatalf("existing tag with force rejected: %q", got)
	}
	if got := tagDialogNameErrorMode("new-tag", meta, true); got == "" {
		t.Fatal("moving a nonexistent tag should be rejected")
	}
	if got := tagDialogTargetError("commit", " "); got != "请输入指定的提交" {
		t.Fatalf("empty tag target = %q", got)
	}
	if got := tagDialogTargetError("commit", "-bad"); got == "" {
		t.Fatal("invalid tag target should be rejected")
	}
	if got := tagDialogMessageError(false, " "); got == "" {
		t.Fatal("annotated tag with empty message should be rejected")
	}
	if got := tagDialogMessageError(true, "note"); got == "" {
		t.Fatal("lightweight tag with a message should be rejected")
	}
	if got := tagDialogPushError(true, "", meta); got == "" {
		t.Fatal("push tag without remote should be rejected")
	}
	if got := tagDialogPushError(true, "missing", meta); got == "" {
		t.Fatal("push tag to unknown remote should be rejected")
	}
	if got := tagDialogDeleteBlockReason("", false, meta); got != "请选择要删除的标签" {
		t.Fatalf("empty delete tag reason = %q", got)
	}
	if got := tagDialogDeleteBlockReason("missing", false, meta); got == "" {
		t.Fatal("deleting a nonexistent tag should be rejected")
	}
	if got := tagDialogDeleteBlockReason("v1", true, Meta{Refs: meta.Refs}); got != "没有配置远程仓库" {
		t.Fatalf("delete-all-remotes without remotes reason = %q", got)
	}
	opts, reason := tagDialogAddOptions("v2", "note", "working", "", false, false, true, "origin", meta)
	if reason != "" || opts.Target != "HEAD" || opts.PushRemote != "origin" || opts.Lightweight || opts.Message != "note" {
		t.Fatalf("tag add mapping = %+v reason %q", opts, reason)
	}
}

func TestTask9DialogEntriesWired(t *testing.T) {
	if parityDialogs.Pull == nil || parityDialogs.Push == nil || parityDialogs.Fetch == nil ||
		parityDialogs.Merge == nil || parityDialogs.Stash == nil ||
		parityDialogs.Discard == nil || parityDialogs.Tag == nil {
		t.Fatal("task 9 toolbar/menu dialog hooks are not wired")
	}
	if confirmDeleteBranch == nil || confirmDiscardChanges == nil ||
		confirmDeleteUntracked == nil || openBranchDialog == nil {
		t.Fatal("sidebar/workcopy dialog entry points are not wired")
	}

	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) { return true, nil }

	// Toolbar buttons open the same dialog states exercised above.
	if err := tt.Click("合并"); err != nil {
		t.Fatalf("click toolbar Merge: %v", err)
	}
	waitTesterUntil(t, tt, "toolbar merge dialog", func() bool { return a.dialogs().merge.open.Peek() })
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel toolbar merge: %v", err)
	}
	tt.Frame()

	if err := tt.Click("贮藏"); err != nil {
		t.Fatalf("click toolbar Stash: %v", err)
	}
	waitTesterUntil(t, tt, "toolbar stash dialog", func() bool { return a.dialogs().stash.open.Peek() })
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel toolbar stash: %v", err)
	}
	tt.Frame()

	if err := tt.Click("丢弃"); err != nil {
		t.Fatalf("click toolbar Discard: %v", err)
	}
	waitTesterUntil(t, tt, "toolbar discard dialog", func() bool { return a.dialogs().discardDlg.open.Peek() })
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel toolbar discard: %v", err)
	}
	tt.Frame()

	// Repository menu reaches the same Tag dialog (the sidebar also has a
	// section labelled 标签, so the menu path is unambiguous).
	if err := tt.Click("仓库(R)"); err != nil {
		t.Fatalf("open repository menu: %v", err)
	}
	if err := tt.Click("标签…"); err != nil {
		t.Fatalf("click Tag menu item: %v", err)
	}
	waitTesterUntil(t, tt, "menu tag dialog", func() bool { return a.dialogs().tag.open.Peek() })
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel menu tag: %v", err)
	}
	tt.Frame()
}
