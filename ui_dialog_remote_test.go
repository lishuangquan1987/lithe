package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// waitRemoteCall waits for an async write hook to reach its channel while
// continuing to pump the UI, instead of assuming the goroutine already ran.
func waitRemoteCall[T any](t *testing.T, tt *ui.Tester, what string, ch <-chan T) T {
	t.Helper()
	var got T
	waitDialogUntil(t, tt, what, func() bool {
		select {
		case got = <-ch:
			return true
		default:
			return false
		}
	})
	return got
}

func remoteDialogTestMeta() Meta {
	m := shellTestMeta()
	m.Remotes = []string{"origin", "upstream"}
	m.Refs = append(m.Refs,
		Ref{Kind: RefRemoteBranch, Name: "origin/main", FullName: "refs/remotes/origin/main"},
		Ref{Kind: RefRemoteBranch, Name: "origin/feature/x", FullName: "refs/remotes/origin/feature/x"},
		Ref{Kind: RefRemoteBranch, Name: "upstream/main", FullName: "refs/remotes/upstream/main"},
		Ref{Kind: RefTag, Name: "release-1", FullName: "refs/tags/release-1"},
	)
	return m
}

func anyDisabledButton(tt *ui.Tester, name string) bool {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Disabled {
			return true
		}
	}
	return false
}

func clickRoleButton(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == name && info.Bounds.W > 0 && info.Bounds.H > 0 {
			tt.ClickAt(ui.Point{
				X: float32(info.Bounds.X + info.Bounds.W/2),
				Y: float32(info.Bounds.Y + info.Bounds.H/2),
			})
			tt.Frame()
			return
		}
	}
	t.Fatalf("no visible button named %q; texts=%q", name, tt.Texts())
}

func TestPullDialogDefaultsAndRequest(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		return map[string]string{"origin": "https://example.invalid/origin.git"}, nil
	}
	calls := make(chan PullRequest, 4)
	a.hooks.pullWithOptions = func(_ context.Context, _ *gitService, _ RepoInfo, req PullRequest) error {
		calls <- req
		return nil
	}
	if err := tt.Click("拉取"); err != nil {
		t.Fatalf("click toolbar Pull: %v", err)
	}
	waitDialogUntil(t, tt, "pull dialog open", func() bool { return a.dialogs().pull.open.Peek() })
	p := a.dialogs().pull
	if p.remote.Peek() != "origin" || p.remoteBranch.Peek() != "main" || p.localBranch.Peek() != "main" {
		t.Fatalf("pull defaults remote=%q branch=%q local=%q",
			p.remote.Peek(), p.remoteBranch.Peek(), p.localBranch.Peek())
	}
	if !p.commitMerge.Peek() || p.include.Peek() || p.noFastForward.Peek() || p.rebase.Peek() {
		t.Fatalf("pull option defaults merge=%v include=%v noff=%v rebase=%v",
			p.commitMerge.Peek(), p.include.Peek(), p.noFastForward.Peek(), p.rebase.Peek())
	}
	for _, want := range []string{
		"拉取", "从远端拉取", "要拉取的远端分支：", "拉取到本地的分支：",
		"立即提交合并的改动", "包括被合并提交的信息内容",
		"无论快进更新是否可以被执行都创建一个新的提交",
		"用变基代替合并（警告：请确保您还没有推送您的变更）",
		"https://example.invalid/origin.git",
	} {
		if !tt.HasText(want) {
			t.Fatalf("pull dialog missing %q: %q", want, tt.Texts())
		}
	}
	// Missing selections disable the button and explain why.
	p.remoteBranch.Set("")
	tt.Frame()
	if !anyDisabledButton(tt, "拉取") {
		t.Fatalf("pull dialog button with empty branch should be disabled: %+v", tt.AccessAll())
	}
	if !tt.HasText("请选择要拉取的远端分支") {
		t.Fatalf("missing empty-branch reason: %q", tt.Texts())
	}
	if msg := pullDialogBlockReason(PullRequest{Remote: "origin"}); !strings.Contains(msg, "远端分支") {
		t.Fatalf("pure pull validation = %q", msg)
	}
	p.remoteBranch.Set("main")
	// Busy disables the button regardless of valid input.
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "拉取") {
		t.Fatalf("pull dialog button while busy should be disabled")
	}
	a.busyCount.Set(0)
	tt.Frame()
	// Cancel does not write.
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel pull: %v", err)
	}
	tt.Frame()
	select {
	case req := <-calls:
		t.Fatalf("cancel ran pull: %+v", req)
	default:
	}

	// Reopen resets defaults; options map to the real request.
	if err := tt.Click("拉取"); err != nil {
		t.Fatalf("reopen pull: %v", err)
	}
	waitDialogUntil(t, tt, "pull reopened", func() bool { return p.open.Peek() })
	p.include.Set(true)
	p.noFastForward.Set(true)
	tt.Frame()
	if err := tt.Click("拉取"); err != nil {
		t.Fatalf("submit pull: %v", err)
	}
	req := waitRemoteCall(t, tt, "pull write hook", calls)
	if req != (PullRequest{Remote: "origin", RemoteBranch: "main", LocalBranch: "main",
		CommitMerge: true, IncludeMessages: true, NoFastForward: true}) {
		t.Fatalf("pull request = %+v", req)
	}
	waitDialogUntil(t, tt, "pull finished", func() bool {
		return !p.open.Peek() && a.lastNotice.Peek() == "已拉取 origin/main"
	})

	// Rebase clears conflicting options in the UI and pure validation rejects
	// any combination that survives a programmatic change.
	if err := tt.Click("拉取"); err != nil {
		t.Fatalf("open pull for rebase: %v", err)
	}
	waitDialogUntil(t, tt, "pull reopened rebase", func() bool { return p.open.Peek() })
	if err := tt.Click("用变基代替合并（警告：请确保您还没有推送您的变更）"); err != nil {
		t.Fatalf("check rebase: %v", err)
	}
	tt.Frame()
	if !p.rebase.Peek() || !p.commitMerge.Peek() || p.include.Peek() || p.noFastForward.Peek() {
		t.Fatalf("rebase did not clear conflicting options: %+v", p.request())
	}
	bad := PullRequest{Remote: "origin", RemoteBranch: "main", LocalBranch: "main", Rebase: true, NoFastForward: true}
	if msg := pullDialogBlockReason(bad); !strings.Contains(msg, "变基") {
		t.Fatalf("rebase conflict reason = %q", msg)
	}
	fine := PullRequest{Remote: "origin", RemoteBranch: "main", LocalBranch: "main", Rebase: true, CommitMerge: true}
	if msg := pullDialogBlockReason(fine); msg != "" {
		t.Fatalf("valid rebase reason = %q", msg)
	}
}

func TestPushDialogDefaultsRemoteBranchAndForce(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		return map[string]string{"origin": "https://example.invalid/origin.git"}, nil
	}
	calls := make(chan PushRequest, 4)
	a.hooks.pushWithOptions = func(_ context.Context, _ *gitService, _ RepoInfo, req PushRequest) error {
		calls <- req
		return nil
	}
	if err := tt.Click("推送"); err != nil {
		t.Fatalf("click toolbar Push: %v", err)
	}
	waitDialogUntil(t, tt, "push dialog open", func() bool { return a.dialogs().push.open.Peek() })
	p := a.dialogs().push
	if p.remote.Peek() != "origin" || len(p.rows) == 0 {
		t.Fatalf("push defaults remote=%q rows=%d", p.remote.Peek(), len(p.rows))
	}
	var checked []string
	for _, row := range p.rows {
		if row.checked.Peek() {
			checked = append(checked, row.local)
		}
		if row.remoteBranch.Peek() != row.local {
			t.Fatalf("default remote branch %q for %q", row.remoteBranch.Peek(), row.local)
		}
	}
	if len(checked) != 1 || checked[0] != "main" {
		t.Fatalf("push default selection = %v", checked)
	}
	findRow := func(local string) *pushDialogRow {
		for _, row := range p.rows {
			if row.local == local {
				return row
			}
		}
		t.Fatalf("push dialog has no row for %q", local)
		return nil
	}
	for _, want := range []string{"推送：main", "推送到仓库：", "是否推送？", "本地分支", "远程分支", "跟踪？",
		"推送所有标签", "强制推送（使用 --force-with-lease）", "https://example.invalid/origin.git"} {
		if !tt.HasText(want) {
			t.Fatalf("push dialog missing %q: %q", want, tt.Texts())
		}
	}
	// Empty selection disables Push with a reason.
	mainRow := findRow("main")
	mainRow.checked.Set(false)
	tt.Frame()
	if !anyDisabledButton(tt, "推送") {
		t.Fatalf("push dialog button with empty selection should be disabled")
	}
	if !tt.HasText("请选择至少一个要推送的分支") {
		t.Fatalf("empty push reason missing: %q", tt.Texts())
	}
	mainRow.checked.Set(true)
	mainRow.remoteBranch.Set("main-target")
	mainRow.track.Set(true)
	tt.Frame()
	// Busy disablement and cancel do nothing.
	a.busyCount.Set(1)
	tt.Frame()
	if !anyDisabledButton(tt, "推送") {
		t.Fatalf("push dialog button while busy should be disabled")
	}
	a.busyCount.Set(0)
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel push: %v", err)
	}
	tt.Frame()
	select {
	case req := <-calls:
		t.Fatalf("cancel push wrote: %+v", req)
	default:
	}

	if err := tt.Click("推送"); err != nil {
		t.Fatalf("reopen push: %v", err)
	}
	waitDialogUntil(t, tt, "push reopened", func() bool { return p.open.Peek() })
	mainRow = findRow("main")
	mainRow.remoteBranch.Set("main-target")
	mainRow.track.Set(true)
	tt.Frame()
	if err := tt.Click("推送"); err != nil {
		t.Fatalf("submit push: %v", err)
	}
	req := waitRemoteCall(t, tt, "push write hook", calls)
	if req.Remote != "origin" || len(req.Branches) != 1 || req.Branches[0].Local != "main" ||
		req.Branches[0].RemoteBranch != "main-target" || !req.Branches[0].Track ||
		req.Branches[0].Force || req.AllTags {
		t.Fatalf("push request = %+v", req)
	}
	waitDialogUntil(t, tt, "push finished", func() bool {
		return !p.open.Peek() && a.lastNotice.Peek() == "已推送 origin"
	})

	// AllTags with no branch selection is allowed when the repo has tags.
	if err := tt.Click("推送"); err != nil {
		t.Fatalf("open push all tags: %v", err)
	}
	waitDialogUntil(t, tt, "push reopened for tags", func() bool { return p.open.Peek() })
	findRow("main").checked.Set(false)
	p.allTags.Set(true)
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "强制推送（使用 --force-with-lease）"); !ok || !info.Disabled {
		t.Fatalf("force push without a selected branch should be disabled: ok=%v info=%+v", ok, info)
	}
	// Even a stale/programmatic true cannot turn tag-only push into a
	// branch-force confirmation.
	p.force.Set(true)
	tt.Frame()
	if anyDisabledButton(tt, "推送") {
		t.Fatal("all-tags Push button is disabled")
	}
	if err := tt.Click("推送"); err != nil {
		t.Fatalf("submit all-tags push: %v", err)
	}
	req = waitRemoteCall(t, tt, "all-tags push hook", calls)
	if !req.AllTags || len(req.Branches) != 0 {
		t.Fatalf("all-tags push request = %+v", req)
	}
	if p.forceConfirm.Peek() || p.force.Peek() {
		t.Fatal("all-tags-only push treated stale Force as a branch-force confirmation")
	}
	waitDialogUntil(t, tt, "all-tags push finished", func() bool { return !p.open.Peek() })

	// Force requires the second confirmation and still sends force-with-lease.
	if err := tt.Click("推送"); err != nil {
		t.Fatalf("open push force: %v", err)
	}
	waitDialogUntil(t, tt, "push reopened force", func() bool { return p.open.Peek() })
	p.force.Set(true)
	tt.Frame()
	if !tt.HasText("安全前缀策略") || !tt.HasText("绝不使用裸 --force") {
		t.Fatalf("force safety wording missing: %q", tt.Texts())
	}
	if err := tt.Click("推送"); err != nil {
		t.Fatalf("first force push click: %v", err)
	}
	waitDialogUntil(t, tt, "force confirm modal", func() bool { return p.forceConfirm.Peek() })
	select {
	case req := <-calls:
		t.Fatalf("force push wrote before confirmation: %+v", req)
	default:
	}
	if !tt.HasText("确认强制推送") || !tt.HasText("--force-with-lease") {
		t.Fatalf("force confirm text missing: %q", tt.Texts())
	}
	if err := tt.Click("确认强制推送"); err != nil {
		t.Fatalf("confirm force push: %v", err)
	}
	req = waitRemoteCall(t, tt, "force push hook", calls)
	if len(req.Branches) != 1 || !req.Branches[0].Force {
		t.Fatalf("force push request = %+v", req)
	}
	waitDialogUntil(t, tt, "force push finished", func() bool { return !p.open.Peek() })
}

func TestFetchDialogDefaultsOptionsAndSubmit(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	calls := make(chan FetchOptions, 4)
	a.hooks.fetchWithOptions = func(_ context.Context, _ *gitService, _ RepoInfo, o FetchOptions) error {
		calls <- o
		return nil
	}
	if err := tt.Click("获取"); err != nil {
		t.Fatalf("click toolbar Fetch: %v", err)
	}
	waitDialogUntil(t, tt, "fetch dialog open", func() bool { return a.dialogs().fetch.open.Peek() })
	f := a.dialogs().fetch
	if !f.allRemotes.Peek() || f.prune.Peek() || f.tags.Peek() {
		t.Fatalf("fetch defaults all=%v prune=%v tags=%v", f.allRemotes.Peek(), f.prune.Peek(), f.tags.Peek())
	}
	for _, want := range []string{"获取", "从全部远端获取更新", "删掉所有远端现已不存在的跟踪分支", "获取所有标签", "确定"} {
		if !tt.HasText(want) {
			t.Fatalf("fetch dialog missing %q: %q", want, tt.Texts())
		}
	}
	a.busyCount.Set(1)
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "确定"); !ok || !info.Disabled {
		t.Fatalf("fetch button while busy: ok=%v info=%+v", ok, info)
	}
	a.busyCount.Set(0)
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel fetch: %v", err)
	}
	tt.Frame()
	select {
	case o := <-calls:
		t.Fatalf("cancel fetch wrote: %+v", o)
	default:
	}
	if err := tt.Click("获取"); err != nil {
		t.Fatalf("reopen fetch: %v", err)
	}
	waitDialogUntil(t, tt, "fetch reopened", func() bool { return f.open.Peek() })
	if err := tt.Click("获取所有标签"); err != nil {
		t.Fatalf("check fetch tags: %v", err)
	}
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("submit fetch: %v", err)
	}
	o := waitRemoteCall(t, tt, "fetch write hook", calls)
	if !o.AllRemotes || o.Prune || !o.Tags {
		t.Fatalf("fetch options = %+v", o)
	}
	waitDialogUntil(t, tt, "fetch finished", func() bool {
		return !f.open.Peek() && a.lastNotice.Peek() == "已获取远程更新"
	})

	// No remotes disables the dialog's OK button with an explicit reason.
	empty := meta
	empty.Remotes = nil
	a2, _, tt2 := dialogFixture(t, empty)
	if err := tt2.Click("获取"); err != nil {
		t.Fatalf("open fetch with no remotes: %v", err)
	}
	waitDialogUntil(t, tt2, "fetch no remotes", func() bool { return a2.dialogs().fetch.open.Peek() })
	if info, ok := tt2.AccessByRole(ui.RoleButton, "确定"); !ok || !info.Disabled {
		t.Fatalf("fetch button with no remotes: ok=%v info=%+v", ok, info)
	}
	if !tt2.HasText("没有配置远程仓库") {
		t.Fatalf("fetch no-remotes reason missing: %q", tt2.Texts())
	}
}

func TestFetchDialogCancelCancelsInFlightWrite(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	started := make(chan struct{}, 1)
	stopped := make(chan error, 1)
	a.hooks.fetchWithOptions = func(ctx context.Context, _ *gitService, _ RepoInfo, _ FetchOptions) error {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- ctx.Err()
		return ctx.Err()
	}
	if err := tt.Click("获取"); err != nil {
		t.Fatalf("open fetch: %v", err)
	}
	waitDialogUntil(t, tt, "fetch dialog open", func() bool { return a.dialogs().fetch.open.Peek() })
	f := a.dialogs().fetch
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("start fetch: %v", err)
	}
	waitDialogUntil(t, tt, "fetch hook in flight", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	if a.busyCount.Peek() != 1 || !a.busyNetwork.Peek() {
		t.Fatalf("fetch busy state = count %d network %v", a.busyCount.Peek(), a.busyNetwork.Peek())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel in-flight fetch: %v", err)
	}
	waitDialogUntil(t, tt, "fetch canceled", func() bool {
		return a.busyCount.Peek() == 0 && !f.open.Peek()
	})
	err := waitRemoteCall(t, tt, "fetch hook released by Cancel", stopped)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight fetch context error = %v", err)
	}
	if a.lastNotice.Peek() != "已取消" {
		t.Fatalf("canceled fetch notice = %q", a.lastNotice.Peek())
	}
	if a.errorDialogOpen.Peek() {
		t.Fatal("canceled fetch opened the error dialog")
	}
}
