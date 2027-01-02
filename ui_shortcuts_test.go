package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The reference dialog has to describe only keys Lithe really registers, and
// it has to be reachable from the Help menu.
func TestShortcutReferenceOpensFromHelpAndListsRealBindings(t *testing.T) {
	stubParityDialogs(t)
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)

	if err := tt.Click("帮助(H)"); err != nil {
		t.Fatalf("open help menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("快捷键表…") {
		t.Fatalf("help menu does not show 快捷键表…; texts=%q", tt.Texts())
	}
	if err := tt.Click("快捷键表…"); err != nil {
		t.Fatalf("choose 快捷键表…: %v", err)
	}
	if !a.dialogs().shortcuts.open.Peek() {
		t.Fatal("shortcut dialog did not open from the Help menu")
	}
	mod := shortcutWord()
	for _, want := range []string{
		"快捷键表",
		mod + "+1", "文件状态",
		mod + "+2", "History",
		mod + "+3", "Search",
		mod + "+R / F5", "刷新当前仓库",
		mod + "+F", "聚焦 History / Search 的过滤框",
		mod + "+Enter", "在提交信息框中提交",
		mod + "+O", "打开仓库…",
		mod + "+W", "关闭当前页签",
		mod + "+,", "设置…",
		"Esc", "关闭当前对话框或菜单",
	} {
		if !tt.HasText(want) {
			t.Errorf("shortcut reference does not show %q; texts=%q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("shortcut dialog has untracked reads: %v", u)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.dialogs().shortcuts.open.Peek() {
		t.Fatal("Escape did not close the shortcut dialog")
	}
	// The toolbar's "更多" menu is the other entry.
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open 更多 menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("快捷键表…") {
		t.Fatalf("更多 menu does not show 快捷键表…; texts=%q", tt.Texts())
	}
	if err := tt.Click("快捷键表…"); err != nil {
		t.Fatalf("choose 快捷键表… from 更多: %v", err)
	}
	if !a.dialogs().shortcuts.open.Peek() {
		t.Fatal("shortcut dialog did not open from the 更多 menu")
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("close shortcut dialog: %v", err)
	}
	tt.Frame()
	if a.dialogs().shortcuts.open.Peek() {
		t.Fatal("关闭 did not close the shortcut dialog")
	}
}

// View menu entries carry their real shortcut so users can learn the keys
// without opening the reference dialog.
func TestViewMenuShowsShortcutHints(t *testing.T) {
	stubParityDialogs(t)
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.sidebarPick.Peek() != "history" {
		t.Fatalf("setup: pick = %q, want history", a.sidebarPick.Peek())
	}
	if err := tt.Click("查看(V)"); err != nil {
		t.Fatalf("open view menu: %v", err)
	}
	tt.Frame()
	want := shortcutHint("文件状态", shortcutWord()+"+1")
	for _, label := range []string{
		want,
		shortcutHint("History", shortcutWord()+"+2"),
		shortcutHint("Search", shortcutWord()+"+3"),
		shortcutHint("刷新", "F5 / "+shortcutWord()+"+R"),
	} {
		if !tt.HasText(label) {
			t.Errorf("view menu does not show %q; texts=%q", label, tt.Texts())
		}
	}
	// The hint text must not replace the action: the item still switches view.
	if err := tt.Click(want); err != nil {
		t.Fatalf("choose %q: %v", want, err)
	}
	tt.Frame()
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("view menu item did not switch to working: pick = %q", a.sidebarPick.Peek())
	}
}

func TestShortcutOpenCloseAndSettings(t *testing.T) {
	rrA := fakeRepo(t.TempDir())
	a, _ := newViewTestApp(appTestConfig())
	a.hooks.loadMeta = func(_ context.Context, _ *gitRunner, rr RepoInfo) (Meta, error) {
		if rr.Root == "" {
			return Meta{}, nil
		}
		m := fakeMeta(rr)
		m.Refs = []Ref{{Kind: RefLocalBranch, Name: "main", FullName: "refs/heads/main", Current: true}}
		return m, nil
	}
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit}, nil
	}
	a.acceptRepo(rrA)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repo loaded", func() bool {
		return a.repoPath.Peek() == rrA.Root && a.sidebarPick.Peek() != "" && tt.HasText("main")
	})

	opened := 0
	a.hooks.chooseDir = func() (string, bool) {
		opened++
		return "", false
	}
	tt.Key(ui.Cmd, ui.KeyO)
	if opened != 1 {
		t.Fatalf("Ctrl/Cmd+O chooseDir calls = %d, want 1", opened)
	}
	a.openBusy.Set(true)
	tt.Key(ui.Cmd, ui.KeyO)
	if opened != 1 {
		t.Fatalf("Ctrl/Cmd+O opened a chooser while another open was running: calls=%d", opened)
	}
	a.openBusy.Set(false)
	a.openTarget.Set("")
	tt.Frame()

	// Ctrl/Cmd+, opens the real Settings dialog hook.
	settingsOpened := 0
	oldSettings := parityDialogs.Settings
	parityDialogs.Settings = func(*app, Meta) { settingsOpened++ }
	t.Cleanup(func() { parityDialogs.Settings = oldSettings })
	tt.Key(ui.Cmd, ui.KeyComma)
	if settingsOpened != 1 {
		t.Fatalf("Ctrl/Cmd+, settings calls = %d, want 1", settingsOpened)
	}

	// Ctrl/Cmd+W closes the active tab, but not while that tab is writing.
	release := make(chan struct{})
	started := make(chan struct{})
	a.runWrite("fetch", "获取中…", true, nil, func(ctx context.Context) error {
		close(started)
		<-release
		return nil
	})
	<-started
	tt.Key(ui.Cmd, ui.KeyW)
	if a.repoPath.Peek() == "" {
		t.Fatal("Ctrl/Cmd+W closed the tab while its write was running")
	}
	close(release)
	waitTesterUntil(t, tt, "write finished", func() bool { return a.busyCount.Peek() == 0 })
	tt.Key(ui.Cmd, ui.KeyW)
	if a.repoPath.Peek() != "" || len(a.openRepos.Peek()) != 0 {
		t.Fatalf("Ctrl/Cmd+W did not close the active tab: repo=%q tabs=%v", a.repoPath.Peek(), a.openRepos.Peek())
	}
}

// Ctrl/Cmd+F is advertised for History and Search; it must really move the
// caret in both views.
func TestCtrlFFocusesSearchInput(t *testing.T) {
	stubParityDialogs(t)
	meta := shellTestMeta()
	a, _, tt := dialogFixture(t, meta)
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if a.sidebarPick.Peek() != "search" {
		t.Fatalf("setup: pick = %q, want search", a.sidebarPick.Peek())
	}
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索内容") })
	if err := tt.Click("搜索全部历史"); err != nil {
		t.Fatalf("move focus away from search input: %v", err)
	}
	tt.Frame()
	if tt.Focused("搜索内容") {
		t.Fatal("setup: search input is still focused after clicking the checkbox")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused("搜索内容") {
		t.Fatal("Ctrl/Cmd+F did not focus the Search input")
	}
}

// A disabled menu item shows its reason instead of advertising a shortcut it
// cannot run.
func TestDisabledMenuItemsShowReasonWithoutShortcut(t *testing.T) {
	stubParityDialogs(t)
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "welcome shell", func() bool { return tt.HasText("打开仓库…") || tt.HasText("文件(F)") })

	if err := tt.Click("查看(V)"); err != nil {
		t.Fatalf("open view menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("文件状态（请先打开仓库）") {
		t.Errorf("disabled view item lost its reason; texts=%q", tt.Texts())
	}
	if tt.HasText(shortcutHint("文件状态", shortcutWord()+"+1")) {
		t.Error("disabled view item still shows its shortcut hint")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	if err := tt.Click("文件(F)"); err != nil {
		t.Fatalf("open file menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("关闭页签（没有打开的页签）") {
		t.Errorf("disabled close-tab item lost its reason; texts=%q", tt.Texts())
	}
	if tt.HasText(shortcutHint("关闭页签", shortcutWord()+"+W")) {
		t.Error("disabled close-tab item still shows its shortcut hint")
	}
}
