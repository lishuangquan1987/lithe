package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func mergeLongTestRows(n int) ([]CommitRow, []string, []string) {
	raw := make([]Commit, n)
	labels := make([]string, n)
	hashes := make([]string, n)
	for i := range raw {
		hash := fmt.Sprintf("%07x%s", i+1, strings.Repeat("0", 33))
		subject := fmt.Sprintf("Merge candidate %02d", i+1)
		raw[i] = Commit{Hash: hash, ShortHash: fmt.Sprintf("%07x", i+1), Subject: subject, AuthorName: "Ada"}
		labels[i] = shortHashLabel(hash) + " · " + subject
		hashes[i] = hash
	}
	rows, _ := layoutGraph(raw)
	return rows, labels, hashes
}

func TestMergeDialogLiveReasonsAndCommitMergeOnChange(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	rows, hashA, _ := mergeDialogTestRows()
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: 2}, nil
	}
	a.openMergeDialog(meta)
	st := a.dialogs().merge
	waitTesterUntil(t, tt, "merge dialog rows", func() bool { return tt.HasText("Ada first") })
	st.selectedHash.Set(hashA)
	st.detectRenames.Set(true)
	st.renameThreshold.Set("0")
	tt.Frame()
	if !anyDisabledButton(tt, "确定") ||
		!tt.HasText("重命名检测阈值必须是 1–100 之间的整数") {
		t.Fatalf("invalid rename threshold should show visible reason: %q", tt.Texts())
	}

	// A bad combination left by programmatic changes is also visible.
	st.renameThreshold.Set("80")
	st.includeMessages.Set(true)
	st.noFastForward.Set(true)
	tt.Frame()
	if err := tt.Click("立即提交合并（如果没有冲突）"); err != nil {
		t.Fatalf("uncheck commit merge: %v", err)
	}
	waitTesterUntil(t, tt, "commit merge clears dependent options", func() bool {
		return !st.commitMerge.Peek() && !st.includeMessages.Peek() && !st.detectRenames.Peek()
	})
	if !st.noFastForward.Peek() {
		t.Fatal("NoFastForward does not conflict with plain --no-commit merge")
	}
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "包括被合并提交的信息内容"); !ok || !info.Disabled {
		t.Fatalf("include-messages without commit should be disabled: ok=%v info=%+v", ok, info)
	}
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "用变基代替合并（警告：请确保您还没有推送您的变更）"); !ok || !info.Disabled {
		t.Fatalf("rebase must be disabled when NoCommit: ok=%v info=%+v", ok, info)
	}
	if !tt.HasText("取消立即提交后不能使用变基") || !tt.HasText("包含被合并提交信息和重命名检测已禁用并清空") {
		t.Fatalf("visible merge explanation missing: %q", tt.Texts())
	}
	if err := tt.Click("立即提交合并（如果没有冲突）"); err != nil {
		t.Fatalf("recheck commit merge: %v", err)
	}
	waitTesterUntil(t, tt, "commit merge re-enabled", func() bool { return st.commitMerge.Peek() })
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "用变基代替合并（警告：请确保您还没有推送您的变更）"); !ok || info.Disabled {
		t.Fatalf("rebase should be enabled again: ok=%v info=%+v", ok, info)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel merge: %v", err)
	}
	tt.Frame()
}

func TestMergeDialogLongListScrollsAndLoadsMore(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	rows, labels, hashes := mergeLongTestRows(24)
	more, moreLabels, _ := mergeLongTestRows(29)
	allRows := append(append([]CommitRow(nil), rows...), more[24:]...)
	limits := make(chan int, 8)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		limits <- limit
		if limit >= 800 {
			return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: allRows, HasMore: false}, nil
		}
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, HasMore: true}, nil
	}
	a.openMergeDialog(meta)
	st := a.dialogs().merge
	waitTesterUntil(t, tt, "24 merge candidate rows", func() bool { return tt.HasText("Merge candidate 24") })
	seenRadios := map[string]bool{}
	lastLabel := labels[23]
	lastVisible := false
	optionSeen := false
	for step := 0; step < 60; step++ {
		tt.Frame()
		var radios []ui.AccessInfo
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleRadio && strings.Contains(info.Name, "Merge candidate") {
				radios = append(radios, info)
				seenRadios[info.Name] = true
			}
		}
		sort.Slice(radios, func(i, j int) bool { return radios[i].Bounds.Y < radios[j].Bounds.Y })
		for i := 1; i < len(radios); i++ {
			if radios[i].Bounds.Y < radios[i-1].Bounds.Y+radios[i-1].Bounds.H-0.5 {
				t.Fatalf("merge row %d overlaps row %d: %+v %+v", i, i-1, radios[i].Bounds, radios[i-1].Bounds)
			}
		}
		if info, ok := tt.AccessByRole(ui.RoleCheckBox, "立即提交合并（如果没有冲突）"); ok {
			optionSeen = true
			if len(radios) > 0 {
				last := radios[len(radios)-1].Bounds
				if info.Bounds.Y < last.Y+last.H-0.5 {
					t.Fatalf("merge options overlap the list: option=%+v last row=%+v", info.Bounds, last)
				}
			}
		}
		if _, ok := tt.AccessByRole(ui.RoleRadio, lastLabel); ok {
			lastVisible = true
		}
		if len(seenRadios) == 24 && lastVisible && optionSeen {
			break
		}
		tt.Scroll(ui.Point{X: 480, Y: 320}, 0, 480)
	}
	if len(seenRadios) != 24 || !lastVisible {
		t.Fatalf("could not reach all 24 merge rows: seen=%d lastVisible=%v", len(seenRadios), lastVisible)
	}
	// The dialog's outer ScrollView makes the tail reachable; clicking the
	// last radio selects that commit rather than an option painted over it.
	clickedTail := false
	for i := 0; i < 30; i++ {
		tt.Frame()
		if err := tt.Click(lastLabel); err == nil {
			clickedTail = true
			break
		}
		tt.Scroll(ui.Point{X: 480, Y: 320}, 0, 120)
	}
	if !clickedTail {
		t.Fatalf("could not click tail merge candidate %q", lastLabel)
	}
	tt.Frame()
	if st.selectedHash.Peek() != hashes[23] {
		t.Fatalf("tail commit selection = %q, want %q", st.selectedHash.Peek(), hashes[23])
	}
	clickedMore := false
	for i := 0; i < 30; i++ {
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleButton, "加载更多"); ok {
			if err := tt.Click("加载更多"); err == nil {
				clickedMore = true
				break
			}
		}
		tt.Scroll(ui.Point{X: 480, Y: 320}, 0, 120)
	}
	if !clickedMore {
		t.Fatal("could not click load more")
	}
	waitTesterUntil(t, tt, "load more reaches 800", func() bool {
		select {
		case n := <-limits:
			return n >= 800
		default:
			return false
		}
	})
	waitTesterUntil(t, tt, "second page commit", func() bool { return tt.HasText(moreLabels[28]) })
	if st.limit.Peek() != 800 {
		t.Fatalf("merge load more limit = %d", st.limit.Peek())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel long merge list: %v", err)
	}
	tt.Frame()
}

func TestMergeDialogHistoryErrorRetry(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	rows, _, _ := mergeDialogTestRows()
	var failOnce atomic.Bool
	failOnce.Store(true)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		if failOnce.CompareAndSwap(true, false) {
			return LogModel{}, errors.New("history backend down")
		}
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: 2}, nil
	}
	a.openMergeDialog(meta)
	waitTesterUntil(t, tt, "merge history error shown", func() bool { return tt.HasText("加载提交失败") })
	if !tt.HasText("重试") {
		t.Fatalf("merge history error has no retry: %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("retry merge history: %v", err)
	}
	waitTesterUntil(t, tt, "merge history recovered", func() bool { return tt.HasText("Ada first") })
	if tt.HasText("加载提交失败") {
		t.Fatalf("merge history error remained after retry: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel retried merge: %v", err)
	}
	tt.Frame()
}

func TestPullRefreshRemoteBranchesAndRetry(t *testing.T) {
	fresh := remoteDialogTestMeta()
	old := fresh
	old.Refs = nil
	for _, r := range fresh.Refs {
		if r.Kind != RefRemoteBranch {
			old.Refs = append(old.Refs, r)
		}
	}
	a, _, tt := dialogFixture(t, old)
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		return map[string]string{"origin": "https://example.invalid/origin.git"}, nil
	}
	var failFirst atomic.Bool
	failFirst.Store(true)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) {
		if failFirst.CompareAndSwap(true, false) {
			return Meta{}, errors.New("meta refresh down")
		}
		return fresh, nil
	}
	a.openPullDialog(old)
	waitTesterUntil(t, tt, "pull opens with empty branches", func() bool {
		p := a.dialogs().pull
		return p.open.Peek() && p.remoteBranch.Peek() == ""
	})
	p := a.dialogs().pull
	if !anyDisabledButton(tt, "拉取") || !tt.HasText("请选择要拉取的远端分支") {
		t.Fatalf("empty remote branch should disable Pull with a reason: %q", tt.Texts())
	}
	if err := tt.Click("刷新远程分支"); err != nil {
		t.Fatalf("refresh pull branches: %v", err)
	}
	waitTesterUntil(t, tt, "pull refresh error", func() bool { return p.refresh.err.Peek() != "" })
	if !strings.Contains(p.refresh.err.Peek(), "meta refresh down") || !tt.HasText("刷新分支失败") {
		t.Fatalf("pull refresh error not readable: err=%q texts=%q", p.refresh.err.Peek(), tt.Texts())
	}
	if err := tt.Click("刷新远程分支"); err != nil {
		t.Fatalf("retry refresh pull branches: %v", err)
	}
	waitTesterUntil(t, tt, "pull refresh recovered", func() bool {
		return p.refresh.err.Peek() == "" && p.remoteBranch.Peek() == "main"
	})
	waitTesterUntil(t, tt, "pull branch options recovered", func() bool {
		return !anyDisabledButton(tt, "拉取") || strings.TrimSpace(p.remoteBranch.Peek()) != ""
	})
	if anyDisabledButton(tt, "拉取") {
		t.Fatalf("Pull still disabled after refreshing branches: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel refreshed pull: %v", err)
	}
	tt.Frame()
}

func TestPushRefreshBranchList(t *testing.T) {
	fresh := remoteDialogTestMeta()
	old := fresh
	old.Refs = nil
	for _, r := range fresh.Refs {
		if r.Kind == RefLocalBranch && r.Name == "zeta" {
			continue
		}
		old.Refs = append(old.Refs, r)
	}
	a, _, tt := dialogFixture(t, old)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return fresh, nil }
	a.openPushDialog(old)
	waitTesterUntil(t, tt, "push opens with old local list", func() bool {
		return a.dialogs().push.open.Peek() && len(a.dialogs().push.rows) > 0
	})
	p := a.dialogs().push
	if hasPushRow(p, "zeta") {
		t.Fatal("old Push snapshot unexpectedly already contains zeta")
	}
	if err := tt.Click("刷新分支列表"); err != nil {
		t.Fatalf("refresh push branches: %v", err)
	}
	waitTesterUntil(t, tt, "push branch list refreshed", func() bool { return hasPushRow(p, "zeta") })
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel refreshed push: %v", err)
	}
	tt.Frame()
}

func hasPushRow(p *pushDialogState, local string) bool {
	for _, row := range p.rows {
		if row.local == local {
			return true
		}
	}
	return false
}

func TestRemoteURLsErrorRetry(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	var failOnce atomic.Bool
	failOnce.Store(true)
	calls := 0
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		calls++
		if failOnce.CompareAndSwap(true, false) {
			return nil, errors.New("url backend down")
		}
		return map[string]string{"origin": "https://example.invalid/origin.git"}, nil
	}
	if err := tt.Click("拉取"); err != nil {
		t.Fatalf("open pull for URL failure: %v", err)
	}
	waitTesterUntil(t, tt, "remote URL error", func() bool { return tt.HasText("无法读取远端 URL") })
	if !tt.HasText("url backend down") || !tt.HasText("重试") {
		t.Fatalf("remote URL error lacks detail/retry: %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("retry remote URLs: %v", err)
	}
	waitTesterUntil(t, tt, "remote URL recovered", func() bool {
		return tt.HasText("https://example.invalid/origin.git")
	})
	if calls < 2 {
		t.Fatalf("remoteURLs retry attempts = %d", calls)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel URL retry pull: %v", err)
	}
	tt.Frame()
}

func TestStashStagedProbeErrorAndRetry(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	var failFirst atomic.Bool
	failFirst.Store(true)
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) {
		if failFirst.CompareAndSwap(true, false) {
			return false, errors.New("version probe down")
		}
		return true, nil
	}
	a.openStashDialog(meta)
	st := a.dialogs().stash
	waitTesterUntil(t, tt, "stash probe error", func() bool {
		return st.stagedSupport.Peek() == "error" && tt.HasText("检查 Git 版本失败")
	})
	if !tt.HasText("version probe down") || !tt.HasText("重试") {
		t.Fatalf("stash version error lacks detail/retry: %q", tt.Texts())
	}
	box, ok := tt.AccessByRole(ui.RoleCheckBox, "已暂存文件 / 选中的文件")
	if !ok || !box.Disabled {
		t.Fatalf("staged checkbox should be disabled while probe failed: ok=%v info=%+v", ok, box)
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("retry stash version probe: %v", err)
	}
	waitTesterUntil(t, tt, "stash probe recovered", func() bool {
		return st.stagedSupport.Peek() == "ready" && !tt.HasText("检查 Git 版本失败")
	})
	box, ok = tt.AccessByRole(ui.RoleCheckBox, "已暂存文件 / 选中的文件")
	if !ok || box.Disabled {
		t.Fatalf("staged checkbox should be enabled after retry: ok=%v info=%+v", ok, box)
	}
	st.stagedOnly.Set(true)
	tt.Frame()
	if anyDisabledButton(tt, "确定") {
		t.Fatal("staged-only stash should be enabled after successful probe retry")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel stash probe test: %v", err)
	}
	tt.Frame()
}

func TestStashSelectedPathAllIgnoresPath(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.selectedWCFile.Set("u\x00main.go")
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) { return true, nil }
	calls := make(chan StashOptions, 4)
	a.hooks.stashPush = func(_ context.Context, _ *gitService, _ RepoInfo, o StashOptions) error {
		calls <- o
		return nil
	}
	a.openStashDialog(meta)
	st := a.dialogs().stash
	waitTesterUntil(t, tt, "stash selected path dialog", func() bool {
		return st.open.Peek() && st.selectedPath == "main.go"
	})
	if err := tt.Click("所有"); err != nil {
		t.Fatalf("choose all stash mode while a file is selected: %v", err)
	}
	tt.Frame()
	if !st.allStash.Peek() || st.stagedOnly.Peek() {
		t.Fatalf("all selection state all=%v stagedOnly=%v", st.allStash.Peek(), st.stagedOnly.Peek())
	}
	if anyDisabledButton(tt, "确定") {
		t.Fatalf("all stash should be enabled with an unselected current file: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "确定")
	got := recvTestChannel(t, tt, "all-stash with selected path hook", calls)
	if !got.AllStash || got.StagedOnly || len(got.Paths) != 0 || got.KeepIndex || got.IncludeUntracked {
		t.Fatalf("all stash request with selected file = %+v", got)
	}
	waitTesterUntil(t, tt, "all stash finished", func() bool { return !st.open.Peek() })
}

func TestTagAddPushFailureRefreshesMetaAndRetriesPushOnly(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	fresh := meta
	fresh.Refs = append(append([]Ref(nil), meta.Refs...), Ref{
		Kind: RefTag, Name: "v3.0.0", FullName: "refs/tags/v3.0.0",
	})
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return fresh, nil }
	localCalls := 0
	a.hooks.createTag = func(_ context.Context, _ *gitService, _ RepoInfo, o TagOptions) error {
		localCalls++
		if o.PushRemote != "" {
			t.Fatalf("local-only create received PushRemote = %q", o.PushRemote)
		}
		return nil
	}
	type pushCall struct {
		remote, name string
		force        bool
	}
	var pushes []pushCall
	failPush := true
	a.hooks.pushTag = func(_ context.Context, _ *gitService, _ RepoInfo, remote, name string, force bool) error {
		pushes = append(pushes, pushCall{remote, name, force})
		if failPush {
			failPush = false
			return errors.New("push denied")
		}
		return nil
	}
	open := func() {
		t.Helper()
		a.openTagDialog(meta)
		waitTesterUntil(t, tt, "tag partial retry opens", func() bool { return a.dialogs().tag.open.Peek() })
	}
	fill := func(st *tagDialogState) {
		st.name.Set("v3.0.0")
		st.advanced.Set(true)
		st.message.Set("release notes")
		st.push.Set(true)
		st.remote.Set("origin")
		tt.Frame()
	}
	open()
	st := a.dialogs().tag
	fill(st)
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "tag local success but push failure inline", func() bool {
		return st.err.Peek() != "" && localCalls == 1 && len(pushes) == 1
	})
	if !strings.Contains(st.err.Peek(), "本地标签 v3.0.0 已创建") || !strings.Contains(st.err.Peek(), "push denied") {
		t.Fatalf("partial tag error = %q", st.err.Peek())
	}
	if !st.open.Peek() || a.errorDialogOpen.Peek() {
		t.Fatalf("push failure state open=%v errorDialog=%v", st.open.Peek(), a.errorDialogOpen.Peek())
	}
	if !metaHasTag(st.meta, "v3.0.0") {
		t.Fatalf("tag push failure did not refresh meta: %v", tagRefNames(st.meta))
	}
	if anyDisabledButton(tt, "添加标签") {
		t.Fatalf("retry push should be enabled after partial failure: %q", tt.Texts())
	}

	// Close/reopen and re-enter equal fields: local creation is skipped and
	// only the failed push is retried.
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close partial tag dialog: %v", err)
	}
	tt.Frame()
	open()
	st = a.dialogs().tag
	fill(st)
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "tag push retry succeeds", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已创建标签 v3.0.0"
	})
	if localCalls != 1 {
		t.Fatalf("push retry wrongly recreated local tag: localCalls=%d", localCalls)
	}
	if len(pushes) != 2 || pushes[0].name != "v3.0.0" || pushes[1].name != "v3.0.0" ||
		pushes[0].remote != "origin" || pushes[1].remote != "origin" {
		t.Fatalf("partial tag push attempts = %+v", pushes)
	}
	// Moving an existing tag + pushing marks the push call as force so the
	// service can use its safe lease flow; the UI says so up front.
	a.openTagDialog(meta)
	waitTesterUntil(t, tt, "tag force-move dialog opens", func() bool { return a.dialogs().tag.open.Peek() })
	st = a.dialogs().tag
	st.name.Set("v1")
	st.advanced.Set(true)
	st.lightweight.Set(true)
	st.forceMove.Set(true)
	st.push.Set(true)
	st.remote.Set("origin")
	tt.Frame()
	if !tt.HasText("--force-with-lease") || !tt.HasText("远端若在此期间被更新，推送会被拒绝") {
		t.Fatalf("force-move push warning missing: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "forced tag push call", func() bool { return len(pushes) == 3 })
	if !pushes[2].force || pushes[2].remote != "origin" || pushes[2].name != "v1" {
		t.Fatalf("force-move push call = %+v", pushes[2])
	}
	waitTesterUntil(t, tt, "force-move tag finished", func() bool { return !st.open.Peek() })
}

func TestTagCreateErrorIsInlineAndRetryable(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.verifyCommit = func(_ context.Context, _ *gitRunner, _ RepoInfo, rev string) error {
		if rev == "deadbeef" {
			return nil
		}
		return errors.New("missing commit object")
	}
	var localErr error = errors.New("object not found")
	a.hooks.createTag = func(context.Context, *gitService, RepoInfo, TagOptions) error { return localErr }
	a.openTagDialog(meta)
	st := a.dialogs().tag
	waitTesterUntil(t, tt, "tag inline error dialog opens", func() bool { return st.open.Peek() })
	st.name.Set("v9.0.0")
	st.advanced.Set(true)
	st.message.Set("needs valid target")
	st.targetKind.Set("commit")
	st.commitHash.Set("deadbeef")
	waitTesterUntil(t, tt, "tag target probe ok", func() bool { return st.probe.state.Peek() == "ok" })
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "tag create inline failure", func() bool {
		return st.err.Peek() != "" && a.busyCount.Peek() == 0
	})
	if !strings.Contains(st.err.Peek(), "object not found") || !st.open.Peek() || a.errorDialogOpen.Peek() {
		t.Fatalf("tag create failure state err=%q open=%v errorDialog=%v",
			st.err.Peek(), st.open.Peek(), a.errorDialogOpen.Peek())
	}
	if st.name.Peek() != "v9.0.0" || st.commitHash.Peek() != "deadbeef" {
		t.Fatal("tag create failure lost the fields for correction")
	}
	localErr = nil
	tt.Frame()
	clickRoleButton(t, tt, "添加标签")
	waitTesterUntil(t, tt, "tag create retry success", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已创建标签 v9.0.0"
	})
}

func TestTagDeletePartialFailureResumesAfterReopen(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	var live atomic.Value
	live.Store(meta)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) {
		return live.Load().(Meta), nil
	}
	stripTag := func(m Meta) Meta {
		out := m
		out.Refs = nil
		for _, r := range m.Refs {
			if !(r.Kind == RefTag && r.Name == "v0.9") {
				out.Refs = append(out.Refs, r)
			}
		}
		return out
	}
	localCalls := 0
	a.hooks.deleteTag = func(_ context.Context, _ *gitService, _ RepoInfo, name string) error {
		localCalls++
		live.Store(stripTag(live.Load().(Meta)))
		return nil
	}
	var remoteCalls []string
	failUpstream := true
	a.hooks.deleteTagRemote = func(_ context.Context, _ *gitService, _ RepoInfo, remote, name string) error {
		remoteCalls = append(remoteCalls, remote+"/"+name)
		if remote == "upstream" && failUpstream {
			failUpstream = false
			return errors.New("upstream denied")
		}
		return nil
	}
	open := func() {
		t.Helper()
		a.openTagDialog(live.Load().(Meta))
		waitTesterUntil(t, tt, "tag delete partial dialog", func() bool { return a.dialogs().tag.open.Peek() })
		if err := tt.Click("删除标签"); err != nil {
			t.Fatalf("switch to tag delete tab: %v", err)
		}
	}
	open()
	st := a.dialogs().tag
	// First selection also goes through the real Select + option controls.
	if err := tt.Click("需要移除的标签"); err != nil {
		t.Fatalf("open tag delete Select: %v", err)
	}
	var option ui.AccessInfo
	waitTesterUntil(t, tt, "tag delete option visible", func() bool {
		for _, info := range tt.AccessAll() {
			if info.Name == "v0.9" && info.Selectable && info.Bounds.W > 200 {
				option = info
				return true
			}
		}
		return false
	})
	tt.ClickAt(option.Bounds.Center())
	waitTesterUntil(t, tt, "tag delete name selected", func() bool { return st.deleteName.Peek() == "v0.9" })
	if err := tt.Click("从全部远端删除标签"); err != nil {
		t.Fatalf("check delete-all-remotes: %v", err)
	}
	waitTesterUntil(t, tt, "tag delete all remotes selected", func() bool { return st.deleteAllRemotes.Peek() })
	clickRoleButton(t, tt, "删除标签")
	waitTesterUntil(t, tt, "tag delete partial failure", func() bool {
		return st.deleteErr.Peek() != "" && a.busyCount.Peek() == 0
	})
	if !strings.Contains(st.deleteErr.Peek(), "upstream") || !st.open.Peek() || a.errorDialogOpen.Peek() {
		t.Fatalf("tag delete failure state err=%q open=%v errorDialog=%v",
			st.deleteErr.Peek(), st.open.Peek(), a.errorDialogOpen.Peek())
	}
	if !st.deleteLocalDone || !st.deleteDoneRemotes["origin"] || st.deleteDoneRemotes["upstream"] {
		t.Fatalf("tag delete partial progress local=%v remotes=%v", st.deleteLocalDone, st.deleteDoneRemotes)
	}
	if !tt.HasText("已从 origin 删除") {
		t.Fatalf("partial delete progress not visible: %q", tt.Texts())
	}
	if metaHasTag(st.meta, "v0.9") {
		t.Fatalf("refreshed partial meta still contains deleted local tag: %+v", st.meta.Refs)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close partial delete dialog: %v", err)
	}
	tt.Frame()
	fresh := live.Load().(Meta)
	if metaHasTag(fresh, "v0.9") {
		t.Fatalf("live meta used for reopen still contains v0.9: %+v", fresh.Refs)
	}
	// Reopen from refreshed meta with no v0.9 in the repository refs. The UI
	// itself must restore both the pending name and the all-remotes mode.
	open()
	st = a.dialogs().tag
	if st.deleteName.Peek() != "v0.9" || !st.deleteAllRemotes.Peek() {
		t.Fatalf("reopened partial defaults name=%q allRemotes=%v",
			st.deleteName.Peek(), st.deleteAllRemotes.Peek())
	}
	if anyDisabledButton(tt, "删除标签") {
		t.Fatalf("reopened partial delete is disabled without selecting again: %q", tt.Texts())
	}
	if tt.HasText("没有可删除的标签") {
		t.Fatalf("reopened partial falsely says there are no tags: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "删除标签")
	waitTesterUntil(t, tt, "tag delete retry succeeds", func() bool {
		return !st.open.Peek() && a.lastNotice.Peek() == "已删除标签 v0.9"
	})
	if localCalls != 1 {
		t.Fatalf("tag delete retry retried local deletion: localCalls=%d", localCalls)
	}
	if len(remoteCalls) != 3 || remoteCalls[0] != "origin/v0.9" || remoteCalls[1] != "upstream/v0.9" ||
		remoteCalls[2] != "upstream/v0.9" {
		t.Fatalf("tag delete retry remote calls = %v", remoteCalls)
	}
	// Remote deletion is allowed even when the local tag is already absent.
	noLocal := meta
	noLocal.Refs = nil
	for _, r := range meta.Refs {
		if !(r.Kind == RefTag && r.Name == "v0.9") {
			noLocal.Refs = append(noLocal.Refs, r)
		}
	}
	if reason := tagDialogDeleteBlockReason("v0.9", true, noLocal); reason != "" {
		t.Fatalf("remote-only tag delete blocked after local removal: %q", reason)
	}
}

func TestBranchStartTextFollowsTargetAndCreateErrorInline(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.verifyCommit = func(_ context.Context, _ *gitRunner, _ RepoInfo, rev string) error {
		if rev == "deadbeef" {
			return nil
		}
		return errors.New("no such commit")
	}
	var createErr error = errors.New("bad object")
	a.hooks.createBranchEx = func(context.Context, *gitService, RepoInfo, string, string, bool) error {
		return createErr
	}
	a.openBranchDialog("")
	waitTesterUntil(t, tt, "branch dialog opens for target text", func() bool {
		return a.dialogs().branch.open.Peek() && tt.HasText("起点：当前 HEAD · main (abc1234)")
	})
	b := a.dialogs().branch
	b.startKind.Set("commit")
	b.commitHash.Set("deadbeef")
	tt.Frame()
	if !tt.HasText("起点：指定的提交 deadbeef") || tt.HasText("起点：当前 HEAD · main (abc1234)") {
		t.Fatalf("branch start text did not follow specified commit: %q", tt.Texts())
	}
	waitTesterUntil(t, tt, "branch commit probe ok", func() bool { return b.probe.state.Peek() == "ok" })
	b.startKind.Set("working")
	tt.Frame()
	if !tt.HasText("起点：当前 HEAD · main (abc1234)") {
		t.Fatalf("branch start text did not return to working copy: %q", tt.Texts())
	}
	b.name.Set("feature/inline")
	b.startKind.Set("commit")
	b.commitHash.Set("deadbeef")
	waitTesterUntil(t, tt, "branch commit probe ok for create", func() bool { return b.probe.state.Peek() == "ok" })
	clickRoleButton(t, tt, "创建分支")
	waitTesterUntil(t, tt, "branch create inline error", func() bool {
		return b.err.Peek() != "" && a.busyCount.Peek() == 0
	})
	if !strings.Contains(b.err.Peek(), "bad object") || !b.open.Peek() || a.errorDialogOpen.Peek() {
		t.Fatalf("branch create failure state err=%q open=%v errorDialog=%v",
			b.err.Peek(), b.open.Peek(), a.errorDialogOpen.Peek())
	}
	if b.name.Peek() != "feature/inline" || b.commitHash.Peek() != "deadbeef" {
		t.Fatal("branch create failure lost fields for correction")
	}
	createErr = nil
	tt.Frame()
	clickRoleButton(t, tt, "创建分支")
	waitTesterUntil(t, tt, "branch create retry success", func() bool {
		return !b.open.Peek() && a.lastNotice.Peek() == "已创建分支 feature/inline"
	})
}

func TestPullEntryWithoutUpstreamAndDetached(t *testing.T) {
	meta := remoteDialogTestMeta()
	meta.Branch.Upstream = ""
	if !topActionState(meta, false, false).Pull.Enabled {
		t.Fatal("Pull toolbar should open without an upstream")
	}
	a, _, tt := dialogFixture(t, meta)
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		return map[string]string{"origin": "https://example.invalid/origin.git"}, nil
	}
	if err := tt.Click("拉取"); err != nil {
		t.Fatalf("click Pull without upstream: %v", err)
	}
	waitTesterUntil(t, tt, "pull opens without upstream", func() bool {
		p := a.dialogs().pull
		return p.open.Peek() && p.localBranch.Peek() == "main" && p.remoteBranch.Peek() == "main"
	})
	if anyDisabledButton(tt, "拉取") {
		t.Fatalf("valid no-upstream Pull was disabled: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel no-upstream pull: %v", err)
	}
	tt.Frame()

	detached := shellTestMeta()
	detached.Branch.Detached = true
	detached.Branch.Name = ""
	detached.Branch.Upstream = ""
	detached.Remotes = nil
	if !topActionState(detached, false, false).Pull.Enabled {
		t.Fatal("Pull toolbar should open on detached HEAD")
	}
	a2, _, tt2 := dialogFixture(t, detached)
	if err := tt2.Click("拉取"); err != nil {
		t.Fatalf("click Pull on detached HEAD: %v", err)
	}
	waitTesterUntil(t, tt2, "pull opens on detached HEAD", func() bool {
		return a2.dialogs().pull.open.Peek()
	})
	if !anyDisabledButton(tt2, "拉取") || !tt2.HasText("请选择要拉取的远程仓库") {
		t.Fatalf("detached/no-remote Pull should show the real dialog reason: %q", tt2.Texts())
	}
	if err := tt2.Click("取消"); err != nil {
		t.Fatalf("cancel detached pull: %v", err)
	}
	tt2.Frame()
}

func TestStashLateFailureAfterCloseDoesNotReopen(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.stashStagedSupported = func(context.Context, *gitRunner) (bool, error) { return true, nil }
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.stashPush = func(context.Context, *gitService, RepoInfo, StashOptions) error {
		started <- struct{}{}
		<-release
		return errors.New("stash boom")
	}
	a.openStashDialog(meta)
	st := a.dialogs().stash
	waitTesterUntil(t, tt, "stash busy test opens", func() bool {
		return st.open.Peek() && !anyDisabledButton(tt, "确定")
	})
	clickRoleButton(t, tt, "确定")
	recvTestChannel(t, tt, "stash write started", started)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close stash while busy: %v", err)
	}
	tt.Frame()
	close(release)
	waitTesterUntil(t, tt, "closed stash failure settles", func() bool {
		return a.busyCount.Peek() == 0 && strings.Contains(a.lastNotice.Peek(), "贮藏失败")
	})
	if st.open.Peek() || st.err.Peek() != "" {
		t.Fatalf("late stash failure reopened dialog: open=%v err=%q", st.open.Peek(), st.err.Peek())
	}
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if st.open.Peek() {
		t.Fatal("late stash failure reopened dialog after settling")
	}
}

func TestTagAddLateFailureAfterCloseDoesNotReopen(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.createTag = func(context.Context, *gitService, RepoInfo, TagOptions) error {
		started <- struct{}{}
		<-release
		return errors.New("tag local boom")
	}
	a.openTagDialog(meta)
	st := a.dialogs().tag
	waitTesterUntil(t, tt, "tag busy test opens", func() bool { return st.open.Peek() })
	st.name.Set("v8.0.0")
	st.advanced.Set(true)
	st.message.Set("local failure")
	tt.Frame()
	clickRoleButton(t, tt, "添加标签")
	recvTestChannel(t, tt, "tag add started", started)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close tag add while busy: %v", err)
	}
	tt.Frame()
	close(release)
	waitTesterUntil(t, tt, "closed tag failure settles", func() bool {
		return a.busyCount.Peek() == 0 && strings.Contains(a.lastNotice.Peek(), "创建标签失败")
	})
	if st.open.Peek() || st.err.Peek() != "" || st.addLocalName != "" {
		t.Fatalf("late tag failure reopened or marked partial: open=%v err=%q local=%q",
			st.open.Peek(), st.err.Peek(), st.addLocalName)
	}
}

func TestDiscardLateFailureAfterCloseDoesNotReopen(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.discard = func(context.Context, *gitService, RepoInfo, []string) error {
		started <- struct{}{}
		<-release
		return errors.New("discard boom")
	}
	a.openDiscardDialog(meta)
	st := a.dialogs().discardDlg
	waitTesterUntil(t, tt, "discard busy test opens", func() bool { return st.open.Peek() })
	st.rows[0].checked.Set(true)
	tt.Frame()
	clickRoleButton(t, tt, "丢弃更改")
	recvTestChannel(t, tt, "discard write started", started)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close discard while busy: %v", err)
	}
	tt.Frame()
	close(release)
	waitTesterUntil(t, tt, "closed discard failure settles", func() bool {
		return a.busyCount.Peek() == 0 && strings.Contains(a.lastNotice.Peek(), "丢弃更改失败")
	})
	if st.open.Peek() || st.err.Peek() != "" {
		t.Fatalf("late discard failure reopened dialog: open=%v err=%q", st.open.Peek(), st.err.Peek())
	}
}

func TestBranchCreateLateFailureAfterCloseDoesNotReopen(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.createBranchEx = func(context.Context, *gitService, RepoInfo, string, string, bool) error {
		started <- struct{}{}
		<-release
		return errors.New("branch create boom")
	}
	a.openBranchDialog("")
	b := a.dialogs().branch
	waitTesterUntil(t, tt, "branch busy test opens", func() bool { return b.open.Peek() })
	b.name.Set("feature/late")
	tt.Frame()
	clickRoleButton(t, tt, "创建分支")
	recvTestChannel(t, tt, "branch create started", started)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("close branch create while busy: %v", err)
	}
	tt.Frame()
	close(release)
	waitTesterUntil(t, tt, "closed branch failure settles", func() bool {
		return a.busyCount.Peek() == 0 && strings.Contains(a.lastNotice.Peek(), "创建分支失败")
	})
	if b.open.Peek() || b.err.Peek() != "" {
		t.Fatalf("late branch failure reopened dialog: open=%v err=%q", b.open.Peek(), b.err.Peek())
	}
}

func TestDiscardResetLateFailureAfterConfirmClosedDoesNotReopen(t *testing.T) {
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.resetCommit = func(context.Context, *gitService, RepoInfo, string, string) error {
		started <- struct{}{}
		<-release
		return errors.New("reset boom")
	}
	a.openDiscardDialog(meta)
	st := a.dialogs().discardDlg
	waitTesterUntil(t, tt, "discard reset dialog opens", func() bool { return st.open.Peek() })
	if err := tt.Click("重置所有"); err != nil {
		t.Fatalf("switch to reset tab: %v", err)
	}
	tt.Frame()
	clickRoleButton(t, tt, "重置所有")
	waitTesterUntil(t, tt, "reset confirm open", func() bool { return st.resetConfirm.Peek() })
	st.resetAck.Set(true)
	tt.Frame()
	clickRoleButton(t, tt, "确认重置所有")
	recvTestChannel(t, tt, "reset-all write started", started)
	// User closes the confirmation (top modal) while the local write runs.
	st.resetConfirm.Set(false)
	tt.Frame()
	close(release)
	waitTesterUntil(t, tt, "closed reset failure settles", func() bool {
		return a.busyCount.Peek() == 0 && strings.Contains(a.lastNotice.Peek(), "重置所有更改失败")
	})
	if st.resetConfirm.Peek() || !st.open.Peek() {
		t.Fatalf("late reset failure should not reopen confirmation: resetOpen=%v baseOpen=%v",
			st.resetConfirm.Peek(), st.open.Peek())
	}
}

func TestTagAddPushCancelInFlight(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.createTag = func(context.Context, *gitService, RepoInfo, TagOptions) error { return nil }
	started := make(chan struct{}, 1)
	stopped := make(chan error, 1)
	a.hooks.pushTag = func(ctx context.Context, _ *gitService, _ RepoInfo, remote, name string, force bool) error {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- ctx.Err()
		return ctx.Err()
	}
	a.openTagDialog(meta)
	st := a.dialogs().tag
	waitTesterUntil(t, tt, "tag push cancel dialog opens", func() bool { return st.open.Peek() })
	st.name.Set("v7.0.0")
	st.advanced.Set(true)
	st.message.Set("push cancel")
	st.push.Set(true)
	st.remote.Set("origin")
	tt.Frame()
	clickRoleButton(t, tt, "添加标签")
	recvTestChannel(t, tt, "tag push in flight", started)
	if a.busyCount.Peek() != 1 || !a.busyNetwork.Peek() {
		t.Fatalf("tag push busy state count=%d network=%v", a.busyCount.Peek(), a.busyNetwork.Peek())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel tag push in flight: %v", err)
	}
	waitTesterUntil(t, tt, "tag push canceled", func() bool {
		return a.busyCount.Peek() == 0 && !st.open.Peek()
	})
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("tag push context error = %v", err)
		}
	default:
		t.Fatal("tag push was not canceled by Cancel")
	}
	if a.lastNotice.Peek() != "已取消" || a.errorDialogOpen.Peek() {
		t.Fatalf("canceled tag push notice=%q errorDialog=%v", a.lastNotice.Peek(), a.errorDialogOpen.Peek())
	}
	if st.addLocalName != "v7.0.0" {
		t.Fatalf("canceled tag push lost local-success partial state: %q", st.addLocalName)
	}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if st.open.Peek() {
		t.Fatal("canceled tag push reopened after late result")
	}
}

func TestTagDeleteRemoteCancelInFlight(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	a.hooks.deleteTag = func(context.Context, *gitService, RepoInfo, string) error { return nil }
	started := make(chan struct{}, 1)
	stopped := make(chan error, 1)
	a.hooks.deleteTagRemote = func(ctx context.Context, _ *gitService, _ RepoInfo, remote, name string) error {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- ctx.Err()
		return ctx.Err()
	}
	a.openTagDialog(meta)
	st := a.dialogs().tag
	waitTesterUntil(t, tt, "tag delete cancel dialog opens", func() bool { return st.open.Peek() })
	if err := tt.Click("删除标签"); err != nil {
		t.Fatalf("switch tag delete tab: %v", err)
	}
	st.deleteName.Set("v0.9")
	st.deleteAllRemotes.Set(true)
	tt.Frame()
	clickRoleButton(t, tt, "删除标签")
	recvTestChannel(t, tt, "tag delete remote in flight", started)
	if !a.busyNetwork.Peek() {
		t.Fatal("tag delete all remotes was not a cancelable network write")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel tag delete in flight: %v", err)
	}
	waitTesterUntil(t, tt, "tag delete canceled", func() bool {
		return a.busyCount.Peek() == 0 && !st.open.Peek()
	})
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("tag delete context error = %v", err)
		}
	default:
		t.Fatal("tag delete remote was not canceled by Cancel")
	}
	if a.lastNotice.Peek() != "已取消" || a.errorDialogOpen.Peek() {
		t.Fatalf("canceled tag delete notice=%q errorDialog=%v", a.lastNotice.Peek(), a.errorDialogOpen.Peek())
	}
	if !st.deleteLocalDone {
		t.Fatal("canceled tag delete lost local-success progress")
	}
}

func TestBranchRemoteDeleteCancelInFlight(t *testing.T) {
	meta := remoteDialogTestMeta()
	a, _, tt := dialogFixture(t, meta)
	started := make(chan struct{}, 1)
	stopped := make(chan error, 1)
	a.hooks.deleteRemoteBranch = func(ctx context.Context, _ *gitService, _ RepoInfo, remote, branch string) error {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- ctx.Err()
		return ctx.Err()
	}
	a.openBranchDialog("")
	b := a.dialogs().branch
	waitTesterUntil(t, tt, "branch delete cancel dialog opens", func() bool { return b.open.Peek() })
	if err := tt.Click("删除分支"); err != nil {
		t.Fatalf("switch branch delete tab: %v", err)
	}
	selected := false
	for _, row := range b.deleteRows {
		if row.Kind == RefRemoteBranch && row.Name == "origin/main" {
			row.checked.Set(true)
			selected = true
		}
	}
	if !selected {
		t.Fatal("origin/main remote branch row missing")
	}
	tt.Frame()
	clickRoleButton(t, tt, "删除分支")
	recvTestChannel(t, tt, "branch remote delete in flight", started)
	if !a.busyNetwork.Peek() {
		t.Fatal("branch remote delete was not a cancelable network write")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel branch delete in flight: %v", err)
	}
	waitTesterUntil(t, tt, "branch delete canceled", func() bool {
		return a.busyCount.Peek() == 0 && !b.open.Peek()
	})
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("branch delete context error = %v", err)
		}
	default:
		t.Fatal("branch remote delete was not canceled by Cancel")
	}
	if a.lastNotice.Peek() != "已取消" || a.errorDialogOpen.Peek() {
		t.Fatalf("canceled branch delete notice=%q errorDialog=%v", a.lastNotice.Peek(), a.errorDialogOpen.Peek())
	}
}

func TestDiscardDialogTreeAndRightDiff(t *testing.T) {
	meta := shellTestMeta()
	meta.Changes = append([]Change(nil), meta.Changes...)
	meta.Changes = append(meta.Changes, Change{
		Group: GroupUnstaged, Status: 'M', Path: "dir/sub/notes.txt", Key: "u\x00dir/sub/notes.txt",
	})
	a, _, tt := dialogFixture(t, meta)
	diffRequests := make(chan DiffRequest, 16)
	var patchCalls atomic.Int32
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		diffRequests <- req
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old line\n", New: "new line\n"}, nil
	}
	a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		patchCalls.Add(1)
		return wcTestPatch(req), nil
	}
	a.openDiscardDialog(meta)
	st := a.dialogs().discardDlg
	waitTesterUntil(t, tt, "discard tree and right diff", func() bool {
		return st.open.Peek() && tt.HasText("dir") && tt.HasText("sub") &&
			tt.HasText("notes.txt") && tt.HasText("Old text")
	})
	var initialDiff string
	waitTesterUntil(t, tt, "discard right diff requested", func() bool {
		select {
		case req := <-diffRequests:
			initialDiff = req.Path
			return true
		default:
			return false
		}
	})
	if initialDiff != "main.go" {
		t.Fatalf("default discard right diff path = %q, want main.go", initialDiff)
	}
	// The confirmation's diff is a read-only preview: it must not offer the
	// working-copy hunk writes that would mutate global meta behind st.rows.
	for _, name := range []string{"暂存此块", "取消暂存此块", "丢弃此块"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); ok {
			t.Fatalf("discard right diff exposed hunk write %q: %q", name, tt.Texts())
		}
	}
	if tt.HasText("差异块 (1)") {
		t.Fatalf("discard read-only diff loaded an actionable hunk panel: %q", tt.Texts())
	}
	if got := patchCalls.Load(); got != 0 {
		t.Fatalf("discard read-only diff loaded patches %d times", got)
	}
	nestedLabel := "选择 dir/sub/notes.txt"
	if _, ok := tt.AccessByRole(ui.RoleCheckBox, nestedLabel); !ok {
		t.Fatalf("nested tree file has no checkbox: %q", tt.Texts())
	}
	// Folder collapse hides the nested file, proving these are tree rows.
	dirLabel := "dir"
	if err := tt.Click(dirLabel); err != nil {
		t.Fatalf("click tree folder %q: %v", dirLabel, err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleCheckBox, nestedLabel); ok {
		t.Fatalf("collapsing dir did not hide nested file: %q", tt.Texts())
	}
	if !st.collapsed[workFolderKey(GroupUnstaged, "dir")] {
		t.Fatalf("folder collapse state = %v", st.collapsed)
	}
	if err := tt.Click(dirLabel); err != nil {
		t.Fatalf("expand tree folder %q: %v", dirLabel, err)
	}
	tt.Frame()
	if err := tt.Click(nestedLabel); err != nil {
		t.Fatalf("select nested tree file: %v", err)
	}
	waitTesterUntil(t, tt, "nested file right diff", func() bool {
		select {
		case req := <-diffRequests:
			return req.Path == "dir/sub/notes.txt"
		default:
			return false
		}
	})
	if st.selectedKey.Peek() != "u\x00dir/sub/notes.txt" {
		t.Fatalf("selected diff key = %q", st.selectedKey.Peek())
	}
	for _, name := range []string{"暂存此块", "取消暂存此块", "丢弃此块"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); ok {
			t.Fatalf("nested file read-only diff exposed hunk write %q", name)
		}
	}
	if got := patchCalls.Load(); got != 0 {
		t.Fatalf("nested file read-only diff loaded patches %d times", got)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel tree diff discard: %v", err)
	}
	tt.Frame()
}

func TestDiscardDialogStagedOnlyDisabledRealGit(t *testing.T) {
	_, rr := dialogRepoMeta(t)
	writeTestFile(t, rr.Root, "seed.txt", "staged only\n")
	testGit(t, rr.Root, "add", "--", "seed.txt")
	loaded, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	idx := -1
	for i, c := range loaded.Changes {
		if c.Path == "seed.txt" {
			idx = i
			break
		}
	}
	if idx < 0 || loaded.Changes[idx].Group != GroupStaged {
		t.Fatalf("fixture did not produce staged-only seed.txt: %+v", loaded.Changes)
	}
	a, _, tt := dialogFixture(t, loaded)
	discards := make(chan []string, 4)
	a.hooks.discard = func(_ context.Context, _ *gitService, _ RepoInfo, paths []string) error {
		discards <- append([]string(nil), paths...)
		return nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		return wcTestPatch(req), nil
	}
	a.openDiscardDialog(loaded)
	st := a.dialogs().discardDlg
	waitTesterUntil(t, tt, "staged-only discard rows", func() bool { return st.open.Peek() && len(st.rows) > 0 })
	var seed *discardDialogRow
	for i := range st.rows {
		if st.rows[i].Path == "seed.txt" {
			seed = &st.rows[i]
		}
	}
	if seed == nil {
		t.Fatal("staged-only seed.txt row missing")
	}
	if seed.Actionable || !strings.Contains(seed.DisabledReason, "仅有已暂存改动") {
		t.Fatalf("staged-only row actionable=%v reason=%q", seed.Actionable, seed.DisabledReason)
	}
	box, ok := tt.AccessByRole(ui.RoleCheckBox, "选择 seed.txt")
	if !ok || !box.Disabled || box.Checked {
		t.Fatalf("staged-only checkbox = ok=%v info=%+v", ok, box)
	}
	// Even a programmatic tick cannot fake a successful restore of a file
	// whose worktree already equals the index.
	seed.checked.Set(true)
	a.submitDiscardDialog()
	tt.Frame()
	select {
	case paths := <-discards:
		t.Fatalf("staged-only discard called service: %v", paths)
	default:
	}
	if !st.open.Peek() || st.err.Peek() == "" {
		t.Fatalf("staged-only discard should stay open with a reason: open=%v err=%q", st.open.Peek(), st.err.Peek())
	}
	if _, err := os.Stat(filepath.Join(rr.Root, "seed.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestDiscardResetAllAbortsRealRebaseConflict(t *testing.T) {
	root, rr := rebaseConflictRepoForBanner(t)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	if err := svc.Rebase(ctx, rr, "main"); err == nil {
		t.Fatal("conflicting rebase succeeded")
	}
	if ops, err := detectOps(rr.GitDir); err != nil || !ops.Rebase {
		t.Fatalf("rebase conflict not present: ops=%+v err=%v", ops, err)
	}

	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 800)
	t.Cleanup(tt.Close)
	waitTesterReal(t, tt, "rebase conflict banner", func() bool { return tt.HasText("变基进行中") })
	a.openDiscardDialog(a.dialogs().lastMeta)
	st := a.dialogs().discardDlg
	waitTesterReal(t, tt, "discard dialog during rebase", func() bool { return st.open.Peek() })
	conflictRow := false
	for _, row := range st.rows {
		if row.Conflict && !row.Actionable && strings.Contains(row.DisabledReason, "冲突文件") {
			conflictRow = true
		}
	}
	if !conflictRow {
		t.Fatalf("conflict rows should be explicitly disabled: %+v", st.rows)
	}
	if err := tt.Click("重置所有"); err != nil {
		t.Fatalf("switch discard reset-all tab: %v", err)
	}
	waitTesterReal(t, tt, "reset-all explains active rebase", func() bool {
		return st.tab.Peek() == 1 && tt.HasText("rebase --abort")
	})
	clickRoleButton(t, tt, "重置所有")
	waitTesterReal(t, tt, "reset-all confirmation", func() bool { return st.resetConfirm.Peek() })
	if err := tt.Click("我了解所有未提交的更改和合并状态将丢失"); err != nil {
		t.Fatalf("ack reset-all: %v", err)
	}
	tt.Frame()
	clickRoleButton(t, tt, "确认重置所有")
	waitTesterReal(t, tt, "reset-all finishes", func() bool {
		return a.busyCount.Peek() == 0 && !st.resetConfirm.Peek() && !st.open.Peek()
	})
	if ops, err := detectOps(rr.GitDir); err != nil || ops.Rebase {
		t.Fatalf("rebase state remained after reset-all: ops=%+v err=%v", ops, err)
	}
	waitTesterReal(t, tt, "rebase banner cleared", func() bool { return !tt.HasText("变基进行中") })
	if status := strings.TrimSpace(testGit(t, root, "status", "--porcelain")); status != "" {
		t.Fatalf("reset-all left changes: %q", status)
	}
	if strings.Contains(testGit(t, root, "status", "--porcelain=v1"), "UU shared.txt") {
		t.Fatal("unmerged conflict entry remained")
	}
}

func TestDiscardResetAllDisabledForUnborn(t *testing.T) {
	meta := shellTestMeta()
	meta.Branch.HasHead = false
	a, _, tt := dialogFixture(t, meta)
	a.openDiscardDialog(meta)
	st := a.dialogs().discardDlg
	waitTesterUntil(t, tt, "unborn discard opens", func() bool { return st.open.Peek() })
	if err := tt.Click("重置所有"); err != nil {
		t.Fatalf("switch unborn discard tab: %v", err)
	}
	tt.Frame()
	if !anyDisabledButton(tt, "重置所有") || !tt.HasText("还没有首次提交，无法重置到 HEAD") {
		t.Fatalf("unborn reset-all should be disabled with reason: %q", tt.Texts())
	}
	a.openDiscardResetConfirm()
	tt.Frame()
	if st.resetConfirm.Peek() {
		t.Fatal("unborn reset-all opened a confirmation")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel unborn discard: %v", err)
	}
	tt.Frame()
}
