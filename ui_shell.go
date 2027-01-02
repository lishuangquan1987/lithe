package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// view builds the root once. Only the theme is applied here, once; the
// repository part is a fresh component per repository generation so a switch
// starts in the Loading skeleton again.
func (a *app) view() {
	a.ctx = ui.Current()
	ant.Apply(themeToken(a.cfg.Theme, a.themeDark(), a.cfg.FollowSystemPreferences))

	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Selectable()
	root.Children(func() {
		ui.DynamicOn(func() int { return a.repoGen.Get() }, func(int) {
			meta := a.newMetaAsync()
			a.topBar(meta)
			ui.Show(func() bool { return a.repoPath.Get() == "" },
				func() { welcomeView(a) },
				func() { a.workspace(meta) },
			)
		})
	})
	ui.Watch(func() string { return selectedTextIn(root) }, func(now, _ string) {
		if now != "" {
			a.selectedText.Set(now)
		}
	})

	a.watchStartup()
	a.watchWindowVisibility()
	a.watchSplits()
	a.registerShortcuts()
	a.mountDialogs()
}

func (a *app) watchStartup() {
	ui.Watch(func() int { return a.repoGen.Get() }, func(_, _ int) {
		if !a.startupPending {
			return
		}
		a.startupPending = false
		switch a.configNotice {
		case configNoticeRepaired:
			a.notifyInfo("配置文件损坏，已重置（旧文件已备份）")
		case configNoticeNewer:
			a.notifyInfo("配置文件来自更新版本的 Lithe，已备份并重置")
		}
		if len(a.cfg.OpenRepos) > 0 {
			a.startRestoreTabs(a.cfg.OpenRepos, a.cfg.LastRepo)
		} else if a.cfg.LastRepo != "" {
			a.startupOpen(a.cfg.LastRepo)
		}
	})
}

// watchWindowVisibility aligns the scheduler with the window's visibility and
// focus. The first apply only aligns; it never re-arms a refresh that Switch
// just started.
func (a *app) watchWindowVisibility() {
	type visibility struct{ hidden, active bool }
	ui.Watch(func() visibility {
		c := ui.Current()
		return visibility{hidden: c.WindowHidden().Get(), active: c.WindowActive().Get()}
	}, func(v, prev visibility) {
		a.windowHidden, a.windowActive = v.hidden, v.active
		gen := a.repoGen.Peek()
		ready := gen != 0 && a.repoPath.Peek() != ""
		if !a.visInit {
			a.visInit = true
			if ready && v.hidden {
				a.scheduler.SetVisible(gen, false)
			}
			return
		}
		if !ready {
			return
		}
		if v.hidden != prev.hidden {
			if v.hidden {
				a.scheduler.SetVisible(gen, false)
			} else {
				a.scheduler.SetVisible(gen, true)
			}
			return
		}
		if !v.hidden && v.active && !prev.active {
			a.scheduler.Immediate(gen)
		}
	})
}

// watchSplits persists the three split signals 200 ms after the last change.
// Dragging changes the signals every frame and writes nothing until it stops.
func (a *app) watchSplits() {
	type splitValues struct {
		sidebar, history, workcopy float32
	}
	var timer schedulerTimer
	ui.Watch(func() splitValues {
		return splitValues{a.sidebarWidth.Get(), a.historySplit.Get(), a.workcopySplit.Get()}
	}, func(v, _ splitValues) {
		if !a.splitInit {
			a.splitInit = true
			return
		}
		if timer != nil {
			timer.Stop()
		}
		timer = a.clock.AfterFunc(200*time.Millisecond, func() {
			a.post(func() { a.saveSplitValues(v.sidebar, v.history, v.workcopy) })
		})
	})
}

func (a *app) saveSplitValues(sidebar, history, workcopy float32) {
	cfg := a.cfg
	cfg.SidebarWidth = clampConfigFloat(float64(sidebar), 260, 180, 480)
	cfg.HistorySplit = clampConfigFloat(float64(history), 45, 25, 80) / 100
	cfg.WorkcopySplit = clampConfigFloat(float64(workcopy), 48, 30, 75) / 100
	a.saveConfig(cfg)
}

// --- top bar ----------------------------------------------------------------

func (a *app) topBar(meta *ui.Async[Meta]) {
	a.menuBar(meta)
	a.repoTabBar(meta)
	a.toolbar(meta)
}

type actionAvail struct {
	Enabled bool
	Reason  string
}

type topActionsState struct {
	Fetch, Pull, Push, Branch, Refresh  actionAvail
	Commit, Merge, Stash, Discard, Tag  actionAvail
	GitFlow, Remote, Terminal, Explorer actionAvail
	Settings                            actionAvail
}

// topActionState is the pure availability table of docs/interactions.md §2.2.
func topActionState(m Meta, busy, openBusy bool) topActionsState {
	hasRepo := m.Repo.Root != "" || m.Repo.Name != ""
	if !hasRepo {
		none := actionAvail{Enabled: false, Reason: "请先打开仓库"}
		st := topActionsState{Fetch: none, Pull: none, Push: none, Branch: none, Refresh: none,
			Commit: none, Merge: none, Stash: none, Discard: none, Tag: none,
			GitFlow: none, Remote: none, Terminal: none, Explorer: none,
			Settings: actionAvail{Enabled: true}}
		return st
	}
	st := topActionsState{}
	busyReason := ""
	if openBusy {
		busyReason = "正在打开仓库…"
	} else if busy {
		busyReason = "正在执行其他写操作"
	}
	idle := busyReason == ""
	set := func(target *actionAvail, enabled bool, reason string) {
		if enabled {
			*target = actionAvail{Enabled: true}
		} else {
			*target = actionAvail{Enabled: false, Reason: reason}
		}
	}
	set(&st.Fetch, idle, busyReason)
	switch {
	case !idle:
		set(&st.Pull, false, busyReason)
	case !m.Branch.HasHead:
		set(&st.Pull, false, "先完成首次提交")
	default:
		set(&st.Pull, true, "")
	}
	switch {
	case !idle:
		set(&st.Push, false, busyReason)
	case !m.Branch.HasHead:
		set(&st.Push, false, "先完成首次提交")
	case m.Branch.Detached:
		set(&st.Push, false, "分离 HEAD 时无法推送")
	default:
		set(&st.Push, true, "")
	}
	switch {
	case !idle:
		set(&st.Branch, false, busyReason)
	case !m.Branch.HasHead:
		set(&st.Branch, false, "先完成首次提交")
	default:
		set(&st.Branch, true, "")
	}
	set(&st.Refresh, true, "")
	set(&st.Commit, true, "")
	set(&st.Settings, true, "")
	if !idle {
		set(&st.Merge, false, busyReason)
		set(&st.Stash, false, busyReason)
		set(&st.Discard, false, busyReason)
		set(&st.Tag, false, busyReason)
		set(&st.GitFlow, false, busyReason)
		set(&st.Remote, true, "")
		set(&st.Terminal, true, "")
		set(&st.Explorer, true, "")
		return st
	}
	if m.Branch.HasHead {
		set(&st.Merge, true, "")
		set(&st.Stash, true, "")
		set(&st.Tag, true, "")
		set(&st.GitFlow, true, "")
	} else {
		set(&st.Merge, false, "先完成首次提交")
		set(&st.Stash, false, "先完成首次提交")
		set(&st.Tag, false, "先完成首次提交")
		set(&st.GitFlow, false, "先完成首次提交")
	}
	set(&st.Discard, len(m.Changes) > 0, "没有可丢弃的更改")
	set(&st.Remote, true, "")
	set(&st.Terminal, true, "")
	set(&st.Explorer, true, "")
	return st
}

func shortcutWord() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl"
}

type parityDialogHooks struct {
	Pull, Push, Fetch          func(*app, Meta)
	Merge, Stash, Discard, Tag func(*app, Meta)
	Remote, GitFlow, Settings  func(*app, Meta)
	Clone                      func(*app, Meta)
}

var parityDialogs parityDialogHooks

// openTerminalRepo is installed by the platform work in task 10. Until then
// the toolbar action is disabled with a reason instead of pretending.
var openTerminalRepo func(a *app, root string)

type toolbarHooksReady struct {
	Pull, Push, Fetch          bool
	Merge, Stash, Discard, Tag bool
	Remote, GitFlow, Settings  bool
	Terminal                   bool
}

func (a *app) toolbarReady() toolbarHooksReady {
	return toolbarHooksReady{
		Pull: parityDialogs.Pull != nil, Push: parityDialogs.Push != nil,
		Fetch: parityDialogs.Fetch != nil,
		Merge: parityDialogs.Merge != nil, Stash: parityDialogs.Stash != nil,
		Discard: parityDialogs.Discard != nil, Tag: parityDialogs.Tag != nil,
		Remote: parityDialogs.Remote != nil, GitFlow: parityDialogs.GitFlow != nil,
		Settings: parityDialogs.Settings != nil, Terminal: openTerminalRepo != nil,
	}
}

func needToolbarHook(st actionAvail, ready bool, reason string) actionAvail {
	if st.Enabled && !ready {
		return actionAvail{Enabled: false, Reason: reason}
	}
	return st
}

func applyToolbarHooks(st topActionsState, r toolbarHooksReady) topActionsState {
	st.Pull = needToolbarHook(st.Pull, r.Pull, "拉取对话框尚未接入")
	st.Push = needToolbarHook(st.Push, r.Push, "推送对话框尚未接入")
	st.Fetch = needToolbarHook(st.Fetch, r.Fetch, "获取对话框尚未接入")
	st.Merge = needToolbarHook(st.Merge, r.Merge, "合并对话框尚未接入")
	st.Stash = needToolbarHook(st.Stash, r.Stash, "贮藏对话框尚未接入")
	st.Discard = needToolbarHook(st.Discard, r.Discard, "丢弃对话框尚未接入")
	st.Tag = needToolbarHook(st.Tag, r.Tag, "标签对话框尚未接入")
	st.GitFlow = needToolbarHook(st.GitFlow, r.GitFlow, "Git Flow 尚未接入")
	st.Remote = needToolbarHook(st.Remote, r.Remote, "远端管理尚未接入")
	st.Settings = needToolbarHook(st.Settings, r.Settings, "设置对话框尚未接入")
	st.Terminal = needToolbarHook(st.Terminal, r.Terminal, "命令行模式尚未接入")
	return st
}

func (a *app) toolbarState(m Meta) topActionsState {
	st := topActionState(m, a.busyCount.Get() > 0, a.openBusy.Get())
	return applyToolbarHooks(st, a.toolbarReady())
}

func (a *app) dialogAction(hook func(*app, Meta), m Meta) func() {
	if hook == nil {
		return func() {}
	}
	return func() { hook(a, m) }
}

// openWorkingWorkspace switches to File Status and asks the commit box to put
// the keyboard focus in its message field. commitFocusSeq is what the rebuilt
// view watches, so this works even when the view does not exist yet.
func (a *app) openWorkingWorkspace() {
	a.sidebarPick.Set("working")
	a.commitFocusSeq.Set(a.commitFocusSeq.Peek() + 1)
}

func selectedTextIn(root ui.Element) string {
	var b strings.Builder
	for _, selection := range root.SelectedTexts() {
		runes := []rune(selection.Text)
		start, end := selection.Start, selection.End
		if start < 0 {
			start = 0
		}
		if end > len(runes) {
			end = len(runes)
		}
		if start >= end {
			continue
		}
		b.WriteString(string(runes[start:end]))
	}
	return b.String()
}

func (a *app) menuBar(meta *ui.Async[Meta]) {
	ui.Errored(func(error, func()) {
		ui.Dynamic(func() { a.menuBarRows(Meta{}) })
	}, func() {
		ui.Dynamic(func() {
			m := meta.Get()
			a.menuBarRows(m)
		})
	})
}

func menuStateItem(label string, st actionAvail, onSelect func()) ant.MenuItem {
	if !st.Enabled && st.Reason != "" {
		label += "（" + st.Reason + "）"
	}
	return ant.MenuItem{Label: label, Disabled: !st.Enabled, OnSelect: onSelect}
}

// menuShortcutItem adds the shortcut hint when the action is enabled; a
// disabled item already carries its reason and has no action to advertise.
func menuShortcutItem(label, keys string, st actionAvail, onSelect func()) ant.MenuItem {
	item := menuStateItem(label, st, onSelect)
	if st.Enabled && keys != "" {
		item.Label = shortcutHint(label, keys)
	}
	return item
}

func (a *app) menuBarRows(m Meta) {
	t := ui.Untrack(ui.Current().Theme)
	st := a.toolbarState(m)
	hasRepo := a.repoPath.Get() != ""
	busy := a.busyCount.Get() > 0
	opening := a.openBusy.Get()
	ownerBusy := busy && a.writeOwnerPath == repoTabKey(a.repoPath.Get())

	cloneState := actionAvail{Enabled: parityDialogs.Clone != nil && !opening,
		Reason: "克隆对话框尚未接入"}
	if opening {
		cloneState = actionAvail{Reason: "正在打开仓库…"}
	}
	closeState := actionAvail{Enabled: hasRepo && !ownerBusy}
	if !hasRepo {
		closeState.Reason = "没有打开的页签"
	} else if ownerBusy {
		closeState.Reason = "写操作进行中，完成后才能关闭"
	}
	fileItems := []ant.MenuItem{
		menuStateItem("克隆 / 新建…", cloneState, a.dialogAction(parityDialogs.Clone, m)),
		menuShortcutItem("打开(O)…", shortcutWord()+"+O", actionAvail{Enabled: !opening, Reason: "正在打开仓库…"}, a.chooseAndOpen),
		menuShortcutItem("关闭页签", shortcutWord()+"+W", closeState, func() { a.closeRepo(a.repoPath.Peek()) }),
		{Separator: true},
		{Label: "退出 Lithe", OnSelect: func() {
			if a.hooks.quitApp != nil {
				a.hooks.quitApp()
			}
		}},
	}
	selected := a.selectedText.Get()
	editItems := []ant.MenuItem{
		menuStateItem("复制", actionAvail{Enabled: selected != "", Reason: "没有选中的文本"}, func() {
			a.copyText(selected)
			a.selectedText.Set("")
		}),
		{Label: "全选（请在输入框内按 Ctrl+A）", Disabled: true},
	}
	noRepo := actionAvail{Enabled: hasRepo, Reason: "请先打开仓库"}
	viewItems := []ant.MenuItem{
		menuShortcutItem("文件状态", shortcutWord()+"+1", noRepo, a.openWorkingWorkspace),
		menuShortcutItem("History", shortcutWord()+"+2", noRepo, a.openHistoryWorkspace),
		menuShortcutItem("Search", shortcutWord()+"+3", noRepo, func() { a.sidebarPick.Set("search") }),
		{Separator: true},
		menuShortcutItem("刷新", "F5 / "+shortcutWord()+"+R", st.Refresh, a.refreshNow),
	}
	repoItems := []ant.MenuItem{
		menuStateItem("创建/删除分支…", st.Branch, func() { a.openBranchDialog("") }),
		menuStateItem("合并…", st.Merge, a.dialogAction(parityDialogs.Merge, m)),
		menuStateItem("贮藏…", st.Stash, a.dialogAction(parityDialogs.Stash, m)),
		menuStateItem("丢弃更改…", st.Discard, a.dialogAction(parityDialogs.Discard, m)),
		menuStateItem("标签…", st.Tag, a.dialogAction(parityDialogs.Tag, m)),
		menuStateItem("远端…", st.Remote, a.dialogAction(parityDialogs.Remote, m)),
		menuStateItem("Git工作流…", st.GitFlow, a.dialogAction(parityDialogs.GitFlow, m)),
	}
	opItems := []ant.MenuItem{
		menuStateItem("获取…", st.Fetch, a.dialogAction(parityDialogs.Fetch, m)),
		menuStateItem("拉取…", st.Pull, a.dialogAction(parityDialogs.Pull, m)),
		menuStateItem("推送…", st.Push, a.dialogAction(parityDialogs.Push, m)),
	}
	toolItems := []ant.MenuItem{
		menuShortcutItem("设置…", shortcutWord()+"+,", st.Settings, a.dialogAction(parityDialogs.Settings, m)),
		menuStateItem("命令行模式", st.Terminal, func() {
			if openTerminalRepo != nil && m.Repo.Root != "" {
				openTerminalRepo(a, m.Repo.Root)
			}
		}),
		menuStateItem("资源管理器", st.Explorer, func() { a.openExplorerRepo(m) }),
	}
	helpItems := []ant.MenuItem{
		{Label: "快捷键表…", OnSelect: a.openShortcutDialog},
		{Separator: true},
		{Label: "关于 Lithe", OnSelect: func() { a.notifyInfo("Lithe · 原生 Git 客户端") }},
	}

	ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Align(s.Center),
		s.Padding(0, 6), s.Gap(2), s.Background(t.Surface), s.Shrink(0)).Children(func() {
		for _, entry := range []struct {
			label string
			items []ant.MenuItem
		}{
			{"文件(F)", fileItems}, {"编辑(E)", editItems}, {"查看(V)", viewItems},
			{"仓库(R)", repoItems}, {"操作(A)", opItems}, {"工具(T)", toolItems},
			{"帮助(H)", helpItems},
		} {
			ant.Dropdown(entry.label, entry.items, ant.DropdownTrigger(ant.TriggerClick), ant.DropdownButtonStyle(ant.ButtonText()))
		}
	})
}

func (a *app) repoTabBar(meta *ui.Async[Meta]) {
	ui.Dynamic(func() {
		paths := a.openRepos.Get()
		if len(paths) == 0 {
			return
		}
		active := a.repoPath.Get()
		busy := a.busyCount.Get() > 0
		opening := a.openBusy.Get()
		recent := a.recentRepos.Get()
		t := ui.Untrack(ui.Current().Theme)
		ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Align(s.Center),
			s.Padding(0, 6), s.Gap(4), s.Background(t.Surface), s.Shrink(0)).Children(func() {
			ui.Dynamic(func() {
				if a.repoTabScroll.MaxX() <= 0.5 {
					return
				}
				ant.Button("左", ant.ButtonText(), ant.Size(ant.Small), ant.ButtonIcon(ant.Left),
					ant.AriaLabel("向左滚动页签"), ant.Disabled(a.repoTabScroll.X() <= 0.5),
					ant.OnClick(func() { a.repoTabScroll.ScrollTo(max(0, a.repoTabScroll.X()-180), 0) }))
			})
			ui.Box().TrackScroll(a.repoTabScroll).Style(
				s.Grow(1), s.Shrink(1), s.MinWidth(1), s.Height(28), s.Overflow(s.ScrollX),
			).Children(func() {
				ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(4)).Children(func() {
					for _, path := range paths {
						p := path
						name := a.tabName(p)
						chipBusy := busy && a.writeOwnerPath == p
						chip := ui.Row().Style(s.Height(26), s.Align(s.Center), s.Gap(4), s.Padding(0, 4),
							s.Radius(t.Radius),
							s.When(func() bool { return active == p }, s.Background(t.SurfacePressed)),
							s.When(func() bool { return active != p }, s.Background(t.Surface)),
						).Selected(active == p)
						chip.Children(func() {
							tip := p
							if chipBusy {
								tip += "\n写入进行中，完成后可以关闭"
							}
							ui.Text(middleEllipsis(name, 26)).Style(s.FontSize(13),
								s.TextColor(t.Text), s.Padding(4, 4)).Tooltip(tip).
								OnClick(func() { a.activateTab(p) })
							btn := func() {
								ant.Button("×", ant.ButtonText(), ant.Size(ant.Small),
									ant.AriaLabel("关闭页签 "+name),
									ant.Disabled(chipBusy),
									ant.OnClick(func() { a.closeRepo(p) }))
							}
							if chipBusy {
								ant.Tooltip("此页签的写操作仍在进行，完成后才能关闭", btn)
							} else {
								btn()
							}
						})
					}
				})
			})
			ui.Dynamic(func() {
				maxX := a.repoTabScroll.MaxX()
				if maxX <= 0.5 {
					return
				}
				ant.Button("右", ant.ButtonText(), ant.Size(ant.Small), ant.ButtonIcon(ant.Right),
					ant.AriaLabel("向右滚动页签"), ant.Disabled(a.repoTabScroll.X() >= maxX-0.5),
					ant.OnClick(func() {
						a.repoTabScroll.ScrollTo(min(a.repoTabScroll.MaxX(), a.repoTabScroll.X()+180), 0)
					}))
			})
			ant.Button("+", ant.ButtonText(), ant.Size(ant.Small), ant.Disabled(opening),
				ant.OnClick(a.chooseAndOpen)).Tooltip("打开另一个仓库…")
			tabItems := make([]ant.MenuItem, 0, len(paths)+len(recent)+4)
			for _, path := range paths {
				p := path
				label := a.tabName(p)
				if p == active {
					label = "✓ " + label
				}
				tabItems = append(tabItems, ant.MenuItem{Label: label, OnSelect: func() { a.activateTab(p) }})
			}
			tabItems = append(tabItems, ant.MenuItem{Separator: true},
				ant.MenuItem{Label: "打开仓库…", Disabled: opening, OnSelect: a.chooseAndOpen})
			if len(recent) > 0 {
				tabItems = append(tabItems,
					ant.MenuItem{Separator: true},
					ant.MenuItem{Label: "最近仓库", Disabled: true})
				for _, repoPath := range recent {
					r := repoPath
					label := r
					if _, open := a.tabs[r]; open {
						label = "已打开 · " + r
					}
					tabItems = append(tabItems, ant.MenuItem{Label: label, Disabled: opening || r == active,
						OnSelect: func() { a.openRepo(r) }})
				}
			}
			ant.Dropdown("▾", tabItems, ant.DropdownTrigger(ant.TriggerClick)).
				Tooltip("页签列表")
			hamburgerItems := []ant.MenuItem{
				{Label: "关闭当前页签", Disabled: active == "" || (busy && a.writeOwnerPath == active),
					OnSelect: func() { a.closeRepo(a.repoPath.Peek()) }},
				{Label: "打开仓库…", Disabled: opening, OnSelect: a.chooseAndOpen},
				{Separator: true},
				{Label: "文件状态", OnSelect: a.openWorkingWorkspace},
				{Label: "History", OnSelect: a.openHistoryWorkspace},
				{Label: "Search", OnSelect: func() { a.sidebarPick.Set("search") }},
				{Label: "刷新", OnSelect: a.refreshNow},
			}
			ant.Dropdown("≡", hamburgerItems, ant.DropdownTrigger(ant.TriggerClick)).
				Tooltip("页签菜单")
		})
	})
}

func (a *app) toolbar(meta *ui.Async[Meta]) {
	ui.Errored(func(error, func()) {}, func() {
		ui.Dynamic(func() {
			m := meta.Get()
			st := a.toolbarState(m)
			t := ui.Untrack(ui.Current().Theme)
			ui.Row().Style(s.Width(s.Fill), s.Height(72), s.Align(s.Center),
				s.Padding(6, 10), s.Gap(5), s.Background(t.Surface), s.Shrink(0)).
				Children(func() {
					if len(m.Changes) > 0 {
						ant.Badge(len(m.Changes), func() {
							a.actionButton("提交", "切换到文件状态并填写提交信息", st.Commit,
								a.openWorkingWorkspace, ant.Edit)
						})
					} else {
						a.actionButton("提交", "切换到文件状态并填写提交信息", st.Commit,
							a.openWorkingWorkspace, ant.Edit)
					}
					a.toolbarSeparator()
					a.actionButton("拉取", "拉取远程分支…", st.Pull,
						a.dialogAction(parityDialogs.Pull, m), ant.Download)
					a.actionButton("推送", "推送本地分支…", st.Push,
						a.dialogAction(parityDialogs.Push, m), ant.IconUpload)
					a.actionButton("获取", "获取远程更新…", st.Fetch,
						a.dialogAction(parityDialogs.Fetch, m), ant.Cloud)
					a.toolbarSeparator()
					a.actionButton("分支", "创建分支…", st.Branch, func() { a.openBranchDialog("") }, ant.Filter)
					a.actionButton("合并", "合并提交…", st.Merge,
						a.dialogAction(parityDialogs.Merge, m), ant.Import)
					a.toolbarSeparator()
					a.actionButton("贮藏", "贮藏更改…", st.Stash,
						a.dialogAction(parityDialogs.Stash, m), ant.Save)
					a.toolbarSeparator()
					a.actionButton("丢弃", "丢弃更改…", st.Discard,
						a.dialogAction(parityDialogs.Discard, m), ant.IconDelete)
					a.actionButton("标签", "添加标签…", st.Tag,
						a.dialogAction(parityDialogs.Tag, m), ant.Star)
					ant.Dropdown("更多", []ant.MenuItem{
						{Label: "刷新", OnSelect: a.refreshNow},
						{Label: "文件状态", OnSelect: a.openWorkingWorkspace},
						{Label: "History", OnSelect: a.openHistoryWorkspace},
						{Separator: true},
						{Label: "快捷键表…", OnSelect: a.openShortcutDialog},
					}, ant.DropdownTrigger(ant.TriggerClick)).Tooltip("更多工具")
					ui.Box().Style(s.Grow(1)).Children(func() {})
					a.actionButton("Git工作流", "Git Flow…", st.GitFlow,
						a.dialogAction(parityDialogs.GitFlow, m), ant.Appstore)
					a.actionButton("远端", "管理远端仓库…", st.Remote,
						a.dialogAction(parityDialogs.Remote, m), ant.Cloud)
					a.actionButton("命令行模式", "在仓库根目录打开命令行", st.Terminal,
						func() {
							if openTerminalRepo != nil {
								openTerminalRepo(a, m.Repo.Root)
							}
						}, ant.PlayCircle)
					a.actionButton("资源管理器", "在资源管理器中打开仓库", st.Explorer,
						func() { a.openExplorerRepo(m) }, ant.Folder)
					a.actionButton("设置", "设置…", st.Settings,
						a.dialogAction(parityDialogs.Settings, m), ant.Setting)
					a.busyArea()
				})
		})
	})
}

func (a *app) toolbarSeparator() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Box().Style(s.Width(1), s.Height(28), s.Background(t.SurfacePressed), s.Shrink(0)).Children(func() {})
}

func (a *app) openExplorerRepo(m Meta) {
	if m.Repo.Root == "" {
		return
	}
	if err := openExplorerFunc(m.Repo.Root); err != nil {
		a.notifyInfo("无法打开资源管理器：" + firstLine(err.Error()))
	}
}

func (a *app) openTerminalAtRepo(root string) {
	if root == "" {
		return
	}
	if err := openTerminalFunc(root); err != nil {
		a.notifyInfo("无法打开终端：" + firstLine(err.Error()))
	}
}

// actionButton makes one top bar ant button with a dynamic enabled state and
// a tooltip reason; the surrounding Dynamic rebuilds it when state changes.
func (a *app) actionButton(label, hint string, st actionAvail, fn func(), icons ...string) ui.Element {
	icon := ""
	if len(icons) > 0 {
		icon = icons[0]
	}
	build := func() {
		opts := []ant.ControlOption{ant.OnClick(fn), ant.Disabled(!st.Enabled)}
		if icon != "" {
			opts = append(opts, ant.ButtonIcon(icon))
		}
		btn := ant.Button(label, opts...)
		if label == "↻" {
			btn.Label("刷新")
		}
	}
	tip := hint
	if !st.Enabled {
		tip = st.Reason
	}
	if tip == "" {
		opts := []ant.ControlOption{ant.OnClick(fn), ant.Disabled(!st.Enabled)}
		if icon != "" {
			opts = append(opts, ant.ButtonIcon(icon))
		}
		return ant.Button(label, opts...)
	}
	wrapper := ant.Tooltip(tip, build)
	if label == "↻" {
		wrapper.Label("刷新")
	}
	return wrapper
}

// busyArea is the only global spinner. It appears only after the 150 ms delay
// while a write is running, and offers 取消 for network writes only.
func (a *app) busyArea() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Show(func() bool { return a.busyVisible.Get() && a.busyCount.Get() > 0 }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Shrink(0)).Children(func() {
			ant.Spinner()
			ui.Text(a.busyLabel).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Show(func() bool { return a.busyNetwork.Get() }, func() {
				cancel := ant.Button("取消", ant.ButtonText(), ant.OnClick(a.cancelActiveWrite))
				cancel.Disabled(func() bool { return a.busyCanceling.Get() })
			})
		})
	})
}

// --- workspace body ---------------------------------------------------------

func opsActiveNames(ops OpsState) []string {
	var parts []string
	if ops.Merge {
		parts = append(parts, "合并进行中")
	}
	if ops.Rebase {
		parts = append(parts, "变基进行中")
	}
	if ops.CherryPick {
		parts = append(parts, "拣选进行中")
	}
	if ops.Revert {
		parts = append(parts, "回退进行中")
	}
	return parts
}

// opsBannerText is the banner heading of the operation state in docs/
// interactions.md §5.4. An empty OpsState hides the banner entirely.
func opsBannerText(ops OpsState) (string, bool) {
	parts := opsActiveNames(ops)
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "、") + "：解决冲突并暂存后可以继续或中止本次操作。", true
}

// opsOnly returns the single in-progress operation, or "" when Ops has none
// or more than one bit set. Real repositories only ever set one marker
// family; multiple bits are treated as ambiguous instead of guessing.
func opsOnly(ops OpsState) string {
	var names []string
	if ops.Merge {
		names = append(names, "merge")
	}
	if ops.Rebase {
		names = append(names, "rebase")
	}
	if ops.CherryPick {
		names = append(names, "cherry-pick")
	}
	if ops.Revert {
		names = append(names, "revert")
	}
	if len(names) != 1 {
		return ""
	}
	return names[0]
}

type opsBannerControls struct {
	Text     string
	Visible  bool
	Op       string
	ShowSkip bool

	ContinueDisabled bool
	ContinueReason   string
	AbortDisabled    bool
	SkipDisabled     bool
}

// opsBannerControls decides what the banner offers for the operation state.
// Starting or continuing a write while another one runs is never allowed.
// Continue waits until the unresolved conflict markers are gone (the user
// resolved and staged them); abort and skip stay available for the running
// operation.
func opsBannerControlsFor(ops OpsState, busy, unresolved bool) opsBannerControls {
	text, ok := opsBannerText(ops)
	if !ok {
		return opsBannerControls{}
	}
	c := opsBannerControls{Text: text, Visible: true, Op: opsOnly(ops)}
	if c.Op == "" {
		c.ContinueDisabled, c.AbortDisabled, c.SkipDisabled = true, true, true
		c.ContinueReason = "检测到多个进行中的操作，无法自动选择"
		return c
	}
	c.ShowSkip = c.Op != "merge"
	if busy {
		c.ContinueDisabled, c.AbortDisabled, c.SkipDisabled = true, true, true
		c.ContinueReason = "正在执行其他写操作"
		return c
	}
	if unresolved {
		c.ContinueDisabled = true
		c.ContinueReason = "请先解决并暂存冲突文件"
	}
	return c
}

func metaHasUnresolvedConflicts(m Meta) bool {
	for _, c := range m.Changes {
		if c.Conflict {
			return true
		}
	}
	return false
}

func readableError(err error) string {
	if err == nil {
		return ""
	}
	spec := describeAppError("加载", err, "")
	if spec.Summary != "" {
		return spec.Summary
	}
	return firstLine(err.Error())
}

func (a *app) workspace(meta *ui.Async[Meta]) {
	ui.Errored(func(err error, reset func()) {
		a.workspaceError(err)
	}, func() {
		ui.Loading(func() { a.workspaceSkeleton() }, func() {
			a.workspaceLoaded(meta)
		})
	})
}

func (a *app) sidebarSkeleton() {
	ui.Column().Style(s.Width(a.sidebarWidth.Peek()), s.Shrink(0), s.Padding(12), s.Gap(8)).
		Label("侧栏加载中").Children(func() {
		ant.Skeleton(ant.SkeletonRows(3), ant.SkeletonTitle(false))
	})
}

func (a *app) workspaceSkeleton() {
	ui.Row().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		a.sidebarSkeleton()
		ui.Column().Style(s.Grow(1), s.Padding(16)).Label("加载工作区状态").Children(func() {
			ant.Skeleton(ant.SkeletonRows(6), ant.SkeletonTitle(false))
		})
	})
}

func (a *app) workspaceError(err error) {
	ui.Row().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		a.sidebarSkeleton()
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
			ui.Text("加载工作区状态失败").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(readableError(err)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ant.Button("重试", ant.Primary(), ant.OnClick(func() {
				gen := a.repoGen.Peek()
				if gen != 0 {
					a.scheduler.Immediate(gen)
				}
			}))
		})
	})
}

func (a *app) workspaceLoaded(meta *ui.Async[Meta]) {
	type metaDigest struct {
		Root, GitDir, CommonDir string
		Branch                  BranchInfo
		Refs, Remotes, Changes  int
	}
	ui.Watch(func() metaDigest {
		m := meta.Get()
		return metaDigest{
			Root: m.Repo.Root, GitDir: m.Repo.GitDir, CommonDir: m.Repo.CommonDir,
			Branch: m.Branch, Refs: len(m.Refs), Remotes: len(m.Remotes), Changes: len(m.Changes),
		}
	}, func(_, _ metaDigest) {
		a.dialogs().noteMeta(meta.Peek())
	})
	pick := ui.NewMemo(func() string {
		if p := a.sidebarPick.Get(); p != "" {
			return p
		}
		m := meta.Get()
		if len(m.Changes) > 0 {
			return "working"
		}
		return "history"
	})
	ui.Watch(func() string { return metaSidebarSignature(meta.Get()) }, func(_, _ string) {
		a.applyMetaDefaults(meta.Peek())
	})
	ui.Column().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		a.opsBanner(meta)
		ui.Split(a.sidebarWidth,
			func() { a.sidebarView(meta, pick) },
			func() { a.mainPane(meta, pick) },
		).Limits(ui.SplitLimits{FirstMin: 180, FirstMax: 480}).
			Style(s.Width(s.Fill), s.Grow(1))
	})
}

// metaSidebarSignature is the comparable value the sidebar-defaults watch
// follows: everything that decides whether the current pick is still valid,
// and what the default would be for a fresh repository.
func metaSidebarSignature(m Meta) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\x00%s\x00%t\x00%d\x00%d\x00", m.Repo.Root, m.Branch.Name, m.Branch.Detached, len(m.Changes), len(m.Refs))
	for _, ref := range m.Refs {
		fmt.Fprintf(&b, "%d:%s:%t;", ref.Kind, ref.FullName, ref.Current)
	}
	for _, stash := range m.Stashes {
		fmt.Fprintf(&b, "st:%s:%s:%s;", stash.Selector, stash.Hash, stash.Message)
	}
	return b.String()
}

func (a *app) opsBanner(meta *ui.Async[Meta]) {
	ui.Dynamic(func() {
		m := meta.Get()
		c := opsBannerControlsFor(m.Ops, a.busyCount.Get() > 0, metaHasUnresolvedConflicts(m))
		if !c.Visible {
			return
		}
		t := ui.Untrack(ui.Current().Theme)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(4, 8)).Children(func() {
			alert := ant.Alert(c.Text, ant.AlertType(ant.StatusInfo), ant.AlertShowIcon(true), ant.AlertBanner())
			alert.Style(s.Padding(4, 8), s.Grow(1))
			if c.Op == "" {
				return
			}
			btn := func(label string, disabled bool, reason string, fn func()) {
				build := func() {
					ant.Button(label, ant.Size(ant.Small), ant.Disabled(disabled), ant.OnClick(fn))
				}
				if disabled && reason != "" {
					ant.Tooltip(reason, build)
					return
				}
				build()
			}
			btn("继续", c.ContinueDisabled, c.ContinueReason, func() {
				a.runOpsBannerControl(c.Op, "continue", m.Repo)
			})
			btn("中止", c.AbortDisabled, "正在执行其他写操作", func() {
				a.runOpsBannerControl(c.Op, "abort", m.Repo)
			})
			if c.ShowSkip {
				btn("跳过", c.SkipDisabled, "正在执行其他写操作", func() {
					a.runOpsBannerControl(c.Op, "skip", m.Repo)
				})
			}
			if c.ContinueDisabled && c.ContinueReason != "" {
				ui.Text(c.ContinueReason).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Shrink(0))
			}
		})
	})
}

func (a *app) runOpsBannerControl(op, control string, rr RepoInfo) {
	if a.busyCount.Peek() > 0 {
		return
	}
	var fn func(context.Context) error
	var label, success string
	switch control {
	case "continue":
		fn = func(ctx context.Context) error { return a.hooks.continueOp(ctx, a.svc, rr, op) }
		label, success = "正在继续…", "已继续操作"
	case "abort":
		fn = func(ctx context.Context) error { return a.hooks.abortOp(ctx, a.svc, rr, op) }
		label, success = "正在中止…", "已中止操作"
	case "skip":
		fn = func(ctx context.Context) error { return a.hooks.skipOp(ctx, a.svc, rr, op) }
		label, success = "正在跳过…", "已跳过当前提交"
	default:
		return
	}
	a.runWrite(op, label, false, func() { a.notifySuccess(success) }, fn)
}

func (a *app) mainPane(meta *ui.Async[Meta], pick *ui.Memo[string]) {
	ui.Show(func() bool { return pick.Get() == "working" }, func() {
		workingCopyView(a, meta)
	}, func() {
		ui.Show(func() bool { return pick.Get() == "search" }, func() {
			searchView(a, meta)
		}, func() {
			ui.Show(func() bool { return strings.HasPrefix(pick.Get(), "st:") }, func() {
				ui.DynamicOn(func() string { return stashViewKey(meta.Get(), pick.Get()) }, func(key string) {
					a.stashDetailView(meta, key)
				})
			}, func() {
				historyView(a, meta)
			})
		})
	})
}

// openBranchDialog is the create-branch dialog entry. Task 20 installs the
// dialog; the shell only supplies the action and its starting point.
var openBranchDialog func(a *app, start string)

func (a *app) openBranchDialog(start string) {
	if openBranchDialog != nil {
		openBranchDialog(a, start)
	}
}

// branchStartForRef is the starting point of a branch created from a sidebar
// row: "" for the current HEAD, else the selected branch, remote branch or tag
// name.
func branchStartForRef(row sidebarRow) string {
	switch row.Kind {
	case sideLocalBranch, sideRemoteBranch, sideTag:
		return row.Ref
	}
	return ""
}
