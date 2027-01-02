package main

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

func shellTestMeta() Meta {
	m := sidebarTestMeta()
	m.Repo = fakeRepo("/repo/lithe")
	return m
}

func newShellFixture(t *testing.T, meta Meta) (*app, *fakeSchedulerClock) {
	t.Helper()
	a, clock := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	return a, clock
}

func shellButton(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("button %q not found; texts=%q", name, tt.Texts())
	}
	return info
}

// stubParityDialogs makes the shell's toolbar actions available with inert
// callbacks. Each dialog's own behavior is tested in its task file.
func stubParityDialogs(t *testing.T) {
	t.Helper()
	oldDialogs, oldTerminal := parityDialogs, openTerminalRepo
	noop := func(*app, Meta) {}
	parityDialogs = parityDialogHooks{
		Pull: noop, Push: noop, Fetch: noop, Merge: noop, Stash: noop,
		Discard: noop, Tag: noop, Remote: noop, GitFlow: noop, Settings: noop, Clone: noop,
	}
	openTerminalRepo = func(*app, string) {}
	t.Cleanup(func() {
		parityDialogs, openTerminalRepo = oldDialogs, oldTerminal
	})
}

func TestThemeToken(t *testing.T) {
	light := themeToken("light", true, false)
	dark := themeToken("dark", false, false)
	if light.Density != ant.Compact || dark.Density != ant.Compact {
		t.Fatalf("density light=%v dark=%v, want compact", light.Density, dark.Density)
	}
	if light.Spacing != 3 || light.FontSize != 13 {
		t.Fatalf("compact token not applied: spacing=%v font=%v", light.Spacing, light.FontSize)
	}
	if light.BgLayout == dark.BgLayout {
		t.Fatal("light and dark tokens share the same layout background")
	}
	if themeToken("system", false, false).BgLayout != light.BgLayout {
		t.Fatal("system with a light appearance should use the light token")
	}
	if themeToken("system", true, false).BgLayout != dark.BgLayout {
		t.Fatal("system with a dark appearance should use the dark token")
	}
	if themeToken("system", true, false).Density != ant.Compact {
		t.Fatal("system token lost compact density")
	}
}

func TestThemeTokenFollowsSystemPreferences(t *testing.T) {
	prefs := ui.Preferences{HighContrast: true, TextScale: 1.5, Accent: s.Hex("#7c3aed")}
	rendered := func(t *testing.T, follow, dark bool) *ui.Theme {
		t.Helper()
		var got *ui.Theme
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			if dark {
				ant.Apply(themeToken("dark", true, follow))
			} else {
				ant.Apply(themeToken("light", false, follow))
			}
			got = c.Theme()
		}, 320, 200, ui.TesterOptions{Preferences: prefs})
		defer tt.Close()
		tt.Frame()
		if got == nil {
			t.Fatal("theme not rendered")
		}
		return got
	}
	plain := rendered(t, false, false)
	followed := rendered(t, true, false)
	if plain.FontSize != 13 {
		t.Fatalf("default theme should not follow text scale: %v", plain.FontSize)
	}
	if followed.FontSize <= plain.FontSize {
		t.Fatalf("followed FontSize=%v want > %v", followed.FontSize, plain.FontSize)
	}
	if followed.Border == plain.Border {
		t.Fatal("followed high contrast did not strengthen Border")
	}
	if followed.Accent != prefs.Accent {
		t.Fatalf("followed Accent=%v want %v", followed.Accent, prefs.Accent)
	}
	darkPlain := rendered(t, false, true)
	darkFollowed := rendered(t, true, true)
	if darkFollowed.FontSize <= darkPlain.FontSize || darkFollowed.Border == darkPlain.Border {
		t.Fatalf("dark theme did not follow text scale/high contrast: plain=%+v followed=%+v", darkPlain, darkFollowed)
	}
	if darkFollowed.Accent != prefs.Accent {
		t.Fatalf("dark followed Accent=%v want %v", darkFollowed.Accent, prefs.Accent)
	}
}

func TestViewAppliesFollowSystemPreferencesFromConfig(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	a.cfg.Theme = "light"
	a.cfg.FollowSystemPreferences = true
	prefs := ui.Preferences{HighContrast: true, TextScale: 1.5, Accent: s.Hex("#7c3aed")}
	var got *ui.Theme
	tt := ui.NewTesterWith(func() {
		a.view()
		got = ui.Current().Theme()
	}, 1080, 700, ui.TesterOptions{Preferences: prefs})
	defer tt.Close()
	waitTesterUntil(t, tt, "configured follow-system view", func() bool {
		return got != nil && a.sidebarPick.Peek() != ""
	})
	if got.FontSize <= 13 || got.Accent != prefs.Accent {
		t.Fatalf("view config follow-system theme: FontSize=%v Accent=%v want >13/%v", got.FontSize, got.Accent, prefs.Accent)
	}
}

func TestGraphPalette(t *testing.T) {
	light, dark := graphPalette(false), graphPalette(true)
	if light[0] != s.Hex("#1677ff") || dark[0] != s.Hex("#3c89e8") {
		t.Fatalf("brand colours differ: %+v %+v", light[0], dark[0])
	}
	if light[1] != dark[1] || light[2] != dark[2] || light[3] != dark[3] {
		t.Fatal("shared palette colours differ between light and dark")
	}
	if light[4] == dark[4] || light[5] == dark[5] || light[6] == dark[6] || light[7] == dark[7] {
		t.Fatal("dark-specific palette colours did not change")
	}
}

func TestTopActionState(t *testing.T) {
	repo := RepoInfo{Root: "r", Name: "r"}
	head := Meta{Repo: repo, Branch: BranchInfo{Name: "main", HasHead: true, Upstream: "origin/main"}}

	if s := topActionState(Meta{}, false, false); s.Fetch.Enabled || s.Pull.Enabled || s.Push.Enabled || s.Branch.Enabled || s.Refresh.Enabled {
		t.Fatalf("no repository should disable every action: %+v", s)
	}
	s := topActionState(head, false, false)
	if !s.Fetch.Enabled || !s.Pull.Enabled || !s.Push.Enabled || !s.Branch.Enabled || !s.Refresh.Enabled {
		t.Fatalf("idle head repo action state = %+v", s)
	}
	s = topActionState(head, true, false)
	if s.Fetch.Enabled || s.Pull.Enabled || s.Push.Enabled || s.Branch.Enabled {
		t.Fatalf("busy should disable write actions: %+v", s)
	}
	if !s.Refresh.Enabled {
		t.Fatal("refresh must stay enabled while a write runs")
	}
	if s.Fetch.Reason == "" || s.Pull.Reason == "" || s.Push.Reason == "" || s.Branch.Reason == "" {
		t.Fatal("disabled actions need a tooltip reason")
	}
	if s := topActionState(head, false, true); s.Fetch.Enabled || !s.Refresh.Enabled {
		t.Fatalf("openBusy should disable writes: %+v", s)
	}

	noUpstream := head
	noUpstream.Branch.Upstream = ""
	if s := topActionState(noUpstream, false, false); !s.Pull.Enabled || !s.Push.Enabled || !s.Fetch.Enabled {
		t.Fatalf("no upstream state = %+v", s)
	}
	detached := head
	detached.Branch.Detached = true
	detached.Branch.Name = ""
	detached.Branch.ShortOID = "abc1234"
	if s := topActionState(detached, false, false); !s.Pull.Enabled || s.Push.Enabled || !s.Branch.Enabled || !s.Fetch.Enabled {
		t.Fatalf("detached state = %+v", s)
	}
	unborn := Meta{Repo: repo, Branch: BranchInfo{Name: "main", HasHead: false}}
	if s := topActionState(unborn, false, false); s.Pull.Enabled || s.Push.Enabled || s.Branch.Enabled || !s.Fetch.Enabled || !s.Refresh.Enabled {
		t.Fatalf("unborn state = %+v", s)
	}
	if s := topActionState(unborn, false, false); s.Branch.Reason != "先完成首次提交" {
		t.Fatalf("unborn branch reason = %q", s.Branch.Reason)
	}
}

func TestOpsBannerText(t *testing.T) {
	if text, ok := opsBannerText(OpsState{}); ok || text != "" {
		t.Fatalf("empty ops banner = %q %v", text, ok)
	}
	text, ok := opsBannerText(OpsState{Merge: true, Rebase: true, CherryPick: true, Revert: true})
	if !ok {
		t.Fatal("ops not reported")
	}
	want := "合并进行中、变基进行中、拣选进行中、回退进行中：解决冲突并暂存后可以继续或中止本次操作。"
	if text != want {
		t.Fatalf("banner = %q", text)
	}
	if strings.Contains(text, "终端") || strings.Contains(text, "M2") {
		t.Fatalf("old M2 banner wording remains: %q", text)
	}
	if text, ok := opsBannerText(OpsState{CherryPick: true}); !ok || text[:len("拣选进行中")] != "拣选进行中" {
		t.Fatalf("single ops banner = %q %v", text, ok)
	}
	if c := opsBannerControlsFor(OpsState{}, false, false); c.Visible {
		t.Fatalf("empty ops controls = %+v", c)
	}
	if c := opsBannerControlsFor(OpsState{Merge: true, Rebase: false}, false, false); c.Op != "merge" || c.ShowSkip {
		t.Fatalf("merge controls = %+v", c)
	}
	if c := opsBannerControlsFor(OpsState{Rebase: true}, false, false); c.Op != "rebase" || !c.ShowSkip || c.ContinueDisabled {
		t.Fatalf("rebase controls = %+v", c)
	}
}

func TestSplitUnits(t *testing.T) {
	cfg := defaultConfig()
	sidebar, history, workcopy := splitsFromConfig(cfg)
	if sidebar != 260 || history != 45 || workcopy != 48 {
		t.Fatalf("default splits = %v %v %v", sidebar, history, workcopy)
	}
	cfg.SidebarWidth = 300
	cfg.HistorySplit = 0.6
	cfg.WorkcopySplit = 0.5
	sidebar, history, workcopy = splitsFromConfig(cfg)
	if sidebar != 300 || history != 60 || workcopy != 50 {
		t.Fatalf("custom splits = %v %v %v", sidebar, history, workcopy)
	}
	// Config's units convert once: sidebar DIP stays DIP, the other two are
	// 0..100 percentages.
	a, _ := newViewTestApp(cfg)
	if a.sidebarWidth.Peek() != 300 || a.historySplit.Peek() != 60 || a.workcopySplit.Peek() != 50 {
		t.Fatalf("signal units = %v %v %v", a.sidebarWidth.Peek(), a.historySplit.Peek(), a.workcopySplit.Peek())
	}
}

func TestShell(t *testing.T) {
	stubParityDialogs(t)
	meta := shellTestMeta()
	a, _ := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "meta loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })

	for _, want := range []string{"文件(F)", "编辑(E)", "查看(V)", "仓库(R)", "操作(A)", "工具(T)", "帮助(H)",
		"提交", "获取", "拉取", "推送", "分支", "合并", "贮藏", "丢弃", "标签",
		"Git工作流", "远端", "命令行模式", "资源管理器", "设置",
		"WORKSPACE", "文件状态", "History", "Search", "feature", "x", "main"} {
		if !tt.HasText(want) {
			t.Errorf("shell does not show %q; texts=%q", want, tt.Texts())
		}
	}
	if tt.HasExactText("Lithe") {
		t.Errorf("the old Lithe title bar is still present: %q", tt.Texts())
	}
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("default view = %q, want working (changes exist)", a.sidebarPick.Peek())
	}
	for _, name := range []string{"提交", "获取", "拉取", "推送", "分支", "合并", "贮藏", "丢弃", "标签",
		"Git工作流", "远端", "命令行模式", "资源管理器", "设置"} {
		if info := shellButton(t, tt, name); info.Disabled {
			t.Errorf("idle action %q is disabled", name)
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestShellBusyDisablesWritesButNotRefresh(t *testing.T) {
	stubParityDialogs(t)
	meta := shellTestMeta()
	a, _ := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "meta loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	waitTesterUntil(t, tt, "buttons", func() bool { _, ok := tt.AccessByRole(ui.RoleButton, "获取"); return ok })

	release := make(chan struct{})
	started := make(chan struct{})
	before := a.refreshRev.Peek()
	// A real runWrite, held open by a stub function that never touches git.
	a.runWrite("fetch", "获取中…", true, nil, func(ctx context.Context) error {
		close(started)
		<-release
		return nil
	})
	tt.Frame()
	if a.busyCount.Peek() != 1 || a.busyVisible.Peek() {
		t.Fatalf("busy immediate state count=%d visible=%v", a.busyCount.Peek(), a.busyVisible.Peek())
	}
	for _, name := range []string{"获取", "拉取", "推送", "分支", "合并", "贮藏", "丢弃", "标签"} {
		if info := shellButton(t, tt, name); !info.Disabled {
			t.Errorf("%q is not disabled while busy", name)
		}
	}
	if st := topActionState(meta, true, false); !st.Refresh.Enabled {
		t.Error("refresh is disabled while busy")
	}
	<-started
	close(release)
	waitTesterUntil(t, tt, "write finished", func() bool { return a.busyCount.Peek() == 0 })
	if a.refreshRev.Peek() != before+1 {
		t.Fatalf("refreshRev = %d, want %d (one refresh from the write)", a.refreshRev.Peek(), before+1)
	}
	tt.Frame()
	if info := shellButton(t, tt, "获取"); info.Disabled {
		t.Error("action stayed disabled after the write")
	}

	// A stale delayed busy timer must not bring the spinner back.
	if a.busyVisible.Peek() {
		t.Error("spinner visible after the write finished")
	}
	tt.Advance(300 * time.Millisecond)
	if a.busyVisible.Peek() {
		t.Error("a stale delayed timer made the spinner appear after idle")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestShellLoadingSkeleton(t *testing.T) {
	meta := shellTestMeta()
	meta.Changes = nil
	a, _ := newShellFixture(t, meta)

	release := make(chan struct{})
	var calls atomic.Int32
	a.hooks.loadMeta = func(ctx context.Context, _ *gitRunner, rr RepoInfo) (Meta, error) {
		if calls.Add(1) == 1 {
			<-release
		}
		return meta, nil
	}
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("加载工作区状态") {
		t.Fatalf("first load does not show the skeleton label; texts=%q", tt.Texts())
	}
	if tt.HasText("WORKSPACE") {
		t.Fatalf("old content visible while first meta is loading: %q", tt.Texts())
	}
	close(release)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" })
	if !tt.HasText("WORKSPACE") || !tt.HasText("文件状态") {
		t.Fatalf("loaded content missing: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestShellSwitchShowsSkeleton(t *testing.T) {
	meta := shellTestMeta()
	a, _ := newShellFixture(t, meta)
	release := make(chan struct{})
	var calls atomic.Int32
	a.hooks.loadMeta = func(ctx context.Context, _ *gitRunner, rr RepoInfo) (Meta, error) {
		if calls.Add(1) == 1 {
			return meta, nil
		}
		select {
		case <-release:
		case <-ctx.Done():
			return Meta{}, ctx.Err()
		}
		m := meta
		m.Repo = rr
		return m, nil
	}
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repo A loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	if !tt.HasText("WORKSPACE") {
		t.Fatalf("repo A not shown: %q", tt.Texts())
	}

	newRepo := fakeRepo("/repo/other")
	a.repoInfo.Set(newRepo)
	a.repoPath.Set(newRepo.Root)
	a.repoGen.Set(2)
	a.sidebarPick.Set("")
	a.scheduler.Switch(2)
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if !tt.HasText("加载工作区状态") {
		t.Fatalf("switch did not show the skeleton; texts=%q", tt.Texts())
	}
	if tt.HasText("WORKSPACE") {
		t.Fatalf("old repo content still shown during switch: %q", tt.Texts())
	}
	if a.sidebarPick.Peek() != "" {
		t.Fatalf("sidebarPick not cleared on switch: %q", a.sidebarPick.Peek())
	}
	close(release)
	waitTesterUntil(t, tt, "repo B loaded", func() bool { return a.sidebarPick.Peek() != "" && tt.HasText("WORKSPACE") })
	if !tt.HasText("WORKSPACE") || a.repoInfo.Peek().Root != newRepo.Root {
		t.Fatalf("repo B not shown: %q", tt.Texts())
	}
}

func TestShellMetaErrorAndRetry(t *testing.T) {
	meta := shellTestMeta()
	meta.Changes = nil
	a, _ := newShellFixture(t, meta)
	var failing atomic.Bool
	failing.Store(true)
	var calls atomic.Int32
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) {
		calls.Add(1)
		if failing.Load() {
			return Meta{}, fmt.Errorf("boom")
		}
		return meta, nil
	}
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "error shown", func() bool { return tt.HasText("加载工作区状态失败") })
	if !tt.HasText("boom") || !tt.HasText("重试") {
		t.Fatalf("error state texts = %q", tt.Texts())
	}
	before := calls.Load()
	failing.Store(false)
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	waitTesterUntil(t, tt, "retry loaded", func() bool { return !tt.HasText("加载工作区状态失败") && tt.HasText("WORKSPACE") })
	if calls.Load() <= before {
		t.Fatalf("retry did not ask again: calls %d -> %d", before, calls.Load())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestShellOpsBanner(t *testing.T) {
	meta := shellTestMeta()
	meta.Ops = OpsState{Rebase: true}
	a, _ := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "ops banner", func() bool { return tt.HasText("变基进行中") })
	want := "变基进行中：解决冲突并暂存后可以继续或中止本次操作。"
	if !tt.HasText(want) {
		t.Fatalf("banner text missing; texts=%q", tt.Texts())
	}
	for _, name := range []string{"继续", "中止", "跳过"} {
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || info.Disabled {
			t.Fatalf("rebase banner button %q missing or disabled: ok=%v info=%+v", name, ok, info)
		}
	}
	if tt.HasText("终端") || tt.HasText("M2") {
		t.Fatalf("old M2 text still shown: %q", tt.Texts())
	}
}

func TestShellOpsBannerHidden(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" })
	if tt.HasText("合并进行中") || tt.HasText("变基进行中") {
		t.Fatalf("clean repo shows the ops banner: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "中止"); ok {
		t.Fatalf("clean repo shows an abort button: %q", tt.Texts())
	}
}

func TestOpsBannerContinuesAndAborts(t *testing.T) {
	type call struct{ control, op string }
	cases := []struct {
		name string
		ops  OpsState
		op   string
		skip bool
	}{
		{"merge", OpsState{Merge: true}, "merge", false},
		{"rebase", OpsState{Rebase: true}, "rebase", true},
		{"cherry-pick", OpsState{CherryPick: true}, "cherry-pick", true},
		{"revert", OpsState{Revert: true}, "revert", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := shellTestMeta()
			meta.Ops = tc.ops
			a, _ := newShellFixture(t, meta)
			calls := make(chan call, 8)
			record := func(control string) func(context.Context, *gitService, RepoInfo, string) error {
				return func(_ context.Context, _ *gitService, _ RepoInfo, op string) error {
					calls <- call{control, op}
					return nil
				}
			}
			a.hooks.continueOp = record("continue")
			a.hooks.abortOp = record("abort")
			a.hooks.skipOp = record("skip")
			tt := ui.NewTester(a.view, 1080, 700)
			t.Cleanup(tt.Close)
			waitTesterUntil(t, tt, "ops banner", func() bool { return a.sidebarPick.Peek() != "" })
			waitTesterUntil(t, tt, "ops buttons", func() bool {
				_, ok := tt.AccessByRole(ui.RoleButton, "继续")
				return ok
			})
			if _, ok := tt.AccessByRole(ui.RoleButton, "跳过"); ok != tc.skip {
				t.Fatalf("skip button presence = %v, want %v", ok, tc.skip)
			}
			waitCall := func(control, notice string) {
				t.Helper()
				var got call
				waitTesterUntil(t, tt, "hook "+control, func() bool {
					for {
						select {
						case got = <-calls:
							if got.control == control {
								return true
							}
						default:
							return false
						}
					}
				})
				if got.op != tc.op {
					t.Fatalf("%s hook op = %q, want %q", control, got.op, tc.op)
				}
				waitTesterUntil(t, tt, "write finished "+control, func() bool {
					return a.busyCount.Peek() == 0 && a.lastNotice.Peek() == notice
				})
			}
			if err := tt.Click("继续"); err != nil {
				t.Fatalf("click continue: %v", err)
			}
			waitCall("continue", "已继续操作")
			if err := tt.Click("中止"); err != nil {
				t.Fatalf("click abort: %v", err)
			}
			waitCall("abort", "已中止操作")
			if tc.skip {
				if err := tt.Click("跳过"); err != nil {
					t.Fatalf("click skip: %v", err)
				}
				waitCall("skip", "已跳过当前提交")
			}
		})
	}

	// Unresolved conflicts disable Continue with a visible reason while
	// Abort and Skip remain usable for the running operation.
	conflictMeta := shellTestMeta()
	conflictMeta.Ops = OpsState{Rebase: true}
	conflictMeta.Changes = append(conflictMeta.Changes, Change{
		Group: GroupUnstaged, Status: 'U', Path: "shared.txt", Key: "u\x00shared.txt", Conflict: true,
	})
	a, _ := newShellFixture(t, conflictMeta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "conflict banner", func() bool { return tt.HasText("变基进行中") })
	if info, ok := tt.AccessByRole(ui.RoleButton, "继续"); !ok || !info.Disabled {
		t.Fatalf("continue should be disabled with conflicts: ok=%v info=%+v", ok, info)
	}
	if !tt.HasText("请先解决并暂存冲突文件") {
		t.Fatalf("missing conflict reason: %q", tt.Texts())
	}
	for _, name := range []string{"中止", "跳过"} {
		if info, ok := tt.AccessByRole(ui.RoleButton, name); !ok || info.Disabled {
			t.Fatalf("%s should stay enabled with conflicts: ok=%v info=%+v", name, ok, info)
		}
	}
	_ = tt.Click("继续")
	tt.Frame()
	if a.busyCount.Peek() != 0 {
		t.Fatal("clicking disabled Continue started a write")
	}
	if c := opsBannerControlsFor(conflictMeta.Ops, true, false); !c.ContinueDisabled || !c.AbortDisabled ||
		!c.SkipDisabled || c.ContinueReason != "正在执行其他写操作" {
		t.Fatalf("busy controls = %+v", c)
	}
	a.busyCount.Set(1)
	tt.Frame()
	for _, name := range []string{"继续", "中止", "跳过"} {
		if info, ok := tt.AccessByRole(ui.RoleButton, name); !ok || !info.Disabled {
			t.Fatalf("busy banner button %q should be disabled: ok=%v info=%+v", name, ok, info)
		}
	}
	a.busyCount.Set(0)
	tt.Frame()
}

func TestShellWindowVisibilityRefreshesWhenShown(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" })
	before := a.refreshRev.Peek()
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.SetWindowHidden(false)
	tt.Frame()
	waitTesterUntil(t, tt, "visible immediate refresh", func() bool { return a.refreshRev.Peek() > before })
	if a.refreshRev.Peek() != before+1 {
		t.Fatalf("becoming visible refreshed %d times, want one", a.refreshRev.Peek()-before)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestSplitPersistence(t *testing.T) {
	meta := shellTestMeta()
	a, clock := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "loaded", func() bool { return a.sidebarPick.Peek() != "" })

	var saved []Config
	a.persist = func(cfg Config) { saved = append(saved, cfg) }

	set := func(side float32) {
		a.sidebarWidth.Set(side)
		tt.Frame()
	}
	set(280)
	clock.Advance(100 * time.Millisecond)
	set(290)
	clock.Advance(100 * time.Millisecond)
	set(300)
	tt.Frame()
	clock.Advance(199 * time.Millisecond)
	tt.Frame()
	if len(saved) != 0 {
		t.Fatalf("split was persisted before the 200 ms quiet window: %+v", saved)
	}
	clock.Advance(1 * time.Millisecond)
	tt.Frame()
	if len(saved) != 1 {
		t.Fatalf("saved %d times, want one coalesced write: %+v", len(saved), saved)
	}
	got := saved[0]
	if got.SidebarWidth != 300 || got.HistorySplit != 0.45 || got.WorkcopySplit != 0.48 {
		t.Fatalf("saved split config = %+v", got)
	}
	if a.cfg.SidebarWidth != 300 {
		t.Fatalf("in-memory config = %+v", a.cfg)
	}

	// Percent splits come back in their own units.
	saved = nil
	a.historySplit.Set(60)
	a.workcopySplit.Set(50)
	tt.Frame()
	clock.Advance(200 * time.Millisecond)
	tt.Frame()
	if len(saved) != 1 || saved[0].HistorySplit != 0.6 || saved[0].WorkcopySplit != 0.5 {
		t.Fatalf("percent split saved = %+v", saved)
	}
}

func newBusyTestApp(t *testing.T) (*app, *fakeSchedulerClock, *testPostQueue) {
	t.Helper()
	a, clock, q := newAppTestEnv(t, appTestConfig())
	rr := fakeRepo("/repo/busy")
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	return a, clock, q
}

func TestBusyIndicatorDelayedVisibility(t *testing.T) {
	a, clock, q := newBusyTestApp(t)
	before := a.refreshRev.Peek()
	release := make(chan struct{})
	a.runWrite("fetch", "获取中…", true, nil, func(ctx context.Context) error {
		<-release
		return nil
	})
	if a.busyCount.Peek() != 1 || a.busyLabel.Peek() != "获取中…" || a.busyVisible.Peek() {
		t.Fatalf("immediate busy state count=%d label=%q visible=%v", a.busyCount.Peek(), a.busyLabel.Peek(), a.busyVisible.Peek())
	}
	clock.Advance(149 * time.Millisecond)
	q.drain()
	if a.busyVisible.Peek() {
		t.Fatal("spinner visible before 150 ms")
	}
	clock.Advance(time.Millisecond)
	q.drain()
	if !a.busyVisible.Peek() {
		t.Fatal("spinner not visible at 150 ms")
	}
	close(release)
	q.waitFor(t, "write to finish", func() bool { return a.busyCount.Peek() == 0 })
	if a.busyVisible.Peek() || a.busyLabel.Peek() != "" || a.busyNetwork.Peek() || a.busyCanceling.Peek() {
		t.Fatalf("busy state not cleared: visible=%v label=%q network=%v canceling=%v",
			a.busyVisible.Peek(), a.busyLabel.Peek(), a.busyNetwork.Peek(), a.busyCanceling.Peek())
	}
	if a.cancelNetwork != nil {
		t.Fatal("cancel handle left after the write finished")
	}
	if a.refreshRev.Peek() != before+1 {
		t.Fatalf("refreshRev = %d, want %d", a.refreshRev.Peek(), before+1)
	}
	clock.Advance(time.Second)
	q.drain()
	if a.busyVisible.Peek() {
		t.Fatal("stale delayed timer showed the spinner after idle")
	}
}

func TestBusyIndicatorCancel(t *testing.T) {
	a, clock, q := newBusyTestApp(t)
	started := make(chan struct{})
	a.runWrite("fetch", "获取中…", true, nil, func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	<-started
	clock.Advance(150 * time.Millisecond)
	q.drain()
	if !a.busyVisible.Peek() {
		t.Fatal("spinner not shown before cancelling")
	}
	before := a.refreshRev.Peek()
	a.cancelActiveWrite()
	if !a.busyCanceling.Peek() || a.busyLabel.Peek() != "正在取消…" {
		t.Fatalf("cancel state canceling=%v label=%q", a.busyCanceling.Peek(), a.busyLabel.Peek())
	}
	a.cancelActiveWrite() // repeated clicks do nothing
	q.waitFor(t, "cancelled write to finish", func() bool { return a.busyCount.Peek() == 0 })
	if a.errorDialogOpen.Peek() {
		t.Fatal("a cancelled write opened the error dialog")
	}
	if a.lastNotice.Peek() != "已取消" {
		t.Fatalf("cancel notice = %q", a.lastNotice.Peek())
	}
	if a.refreshRev.Peek() != before+1 {
		t.Fatalf("cancel did not trigger exactly one refresh: %d -> %d", before, a.refreshRev.Peek())
	}
}

func TestBusyIndicatorLocalHasNoCancel(t *testing.T) {
	a, _, q := newBusyTestApp(t)
	release := make(chan struct{})
	a.runWrite("commit", "提交中…", false, nil, func(ctx context.Context) error {
		<-release
		return nil
	})
	if a.busyNetwork.Peek() || a.cancelNetwork != nil {
		t.Fatal("local write exposed a cancel handle")
	}
	// A second write while busy is ignored, leaving the first writer intact.
	second := make(chan struct{})
	a.runWrite("pull", "拉取中…", true, nil, func(ctx context.Context) error {
		close(second)
		return nil
	})
	if a.busyLabel.Peek() != "提交中…" {
		t.Fatalf("second write changed busy label to %q", a.busyLabel.Peek())
	}
	close(release)
	q.waitFor(t, "local write to finish", func() bool { return a.busyCount.Peek() == 0 })
	select {
	case <-second:
		t.Fatal("second write ran while the first was busy")
	default:
	}
}

func TestBusyIndicatorErrorsAndNotices(t *testing.T) {
	t.Run("error dialog", func(t *testing.T) {
		a, _, q := newBusyTestApp(t)
		before := a.refreshRev.Peek()
		a.runWrite("commit", "提交中…", false, nil, func(ctx context.Context) error {
			return &GitError{Kind: ErrGit, Op: "commit", ExitCode: 1, Stderr: "fatal: boom"}
		})
		q.waitFor(t, "failed write to finish", func() bool { return a.busyCount.Peek() == 0 })
		if !a.errorDialogOpen.Peek() || a.errorDialog.Peek().Title != "提交失败" {
			t.Fatalf("error dialog = %+v open=%v", a.errorDialog.Peek(), a.errorDialogOpen.Peek())
		}
		if a.refreshRev.Peek() != before+1 {
			t.Fatalf("failed write did not refresh exactly once")
		}
		if a.busyVisible.Peek() || a.busyLabel.Peek() != "" {
			t.Fatal("busy state stuck after an error")
		}
	})
	t.Run("conflict", func(t *testing.T) {
		a, _, q := newBusyTestApp(t)
		a.runWrite("pull", "拉取中…", true, nil, func(ctx context.Context) error {
			return &GitError{Kind: ErrConflict, Op: "pull", ExitCode: 1, Stderr: "CONFLICT"}
		})
		q.waitFor(t, "conflict to finish", func() bool { return a.busyCount.Peek() == 0 })
		if a.errorDialogOpen.Peek() {
			t.Fatal("conflict opened the error dialog")
		}
		if a.lastNotice.Peek() != "已产生冲突，请解决后提交或中止" {
			t.Fatalf("conflict notice = %q", a.lastNotice.Peek())
		}
	})
	t.Run("nothing to do", func(t *testing.T) {
		a, _, q := newBusyTestApp(t)
		a.runWrite("commit", "提交中…", false, nil, func(ctx context.Context) error {
			return &GitError{Kind: ErrNothingToDo, Op: "commit", ExitCode: 1, Stderr: "nothing to commit"}
		})
		q.waitFor(t, "nothing-to-do to finish", func() bool { return a.busyCount.Peek() == 0 })
		if a.errorDialogOpen.Peek() || a.lastNotice.Peek() != "没有可提交的改动" {
			t.Fatalf("nothing-to-do notice = %q dialog=%v", a.lastNotice.Peek(), a.errorDialogOpen.Peek())
		}
	})
	t.Run("onSuccess only on success", func(t *testing.T) {
		a, _, q := newBusyTestApp(t)
		called := false
		a.runWrite("commit", "提交中…", false, func() { called = true }, func(ctx context.Context) error {
			return &GitError{Kind: ErrGit, Op: "commit", ExitCode: 1, Stderr: "fatal: no"}
		})
		q.waitFor(t, "failed write", func() bool { return a.busyCount.Peek() == 0 })
		if called {
			t.Fatal("onSuccess ran for a failed write")
		}
		a.scheduler.Complete(1)
		a.runWrite("commit", "提交中…", false, func() { called = true }, func(ctx context.Context) error { return nil })
		q.waitFor(t, "successful write", func() bool { return a.busyCount.Peek() == 0 && called })
	})
}

func TestToolbarCommitFocusesMessageAfterViewSwitch(t *testing.T) {
	meta := shellTestMeta()
	a, _ := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "shell loaded", func() bool {
		return a.sidebarPick.Peek() == "working" && tt.HasText("提交信息")
	})

	// Go to History, then use the toolbar's 提交 entry. The rebuilt commit
	// box must take the keyboard because its view did not exist at click time.
	a.openHistoryWorkspace()
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if tt.Focused("提交信息") {
		t.Fatal("history showed the file-status commit box")
	}
	if err := tt.Click("提交"); err != nil {
		t.Fatalf("click toolbar commit: %v", err)
	}
	waitTesterUntil(t, tt, "working view after toolbar commit", func() bool {
		return a.sidebarPick.Peek() == "working" && tt.HasText("提交信息")
	})
	focused := false
	for i := 0; i < 400; i++ {
		tt.Frame()
		if tt.Focused("提交信息") {
			focused = true
			break
		}
	}
	if !focused {
		t.Fatalf("commit message not focused; seen=%d seq=%d", a.commitFocusSeen, a.commitFocusSeq.Peek())
	}
	if a.commitFocusSeq.Peek() == 0 {
		t.Fatal("toolbar commit did not request the message focus")
	}
	// The same entry while already on File Status focuses the field again.
	a.commitFocusSeen = 0
	a.openWorkingWorkspace()
	waitTesterUntil(t, tt, "commit message refocused", func() bool {
		return tt.Focused("提交信息")
	})
}
