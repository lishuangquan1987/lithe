package main

import (
	"fmt"
	"path/filepath"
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
	ant.Apply(themeToken(a.cfg.Theme, a.themeDark()))

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(func() int { return a.repoGen.Get() }, func(int) {
			meta := a.newMetaAsync()
			a.topBar(meta)
			ui.Show(func() bool { return a.repoPath.Get() == "" },
				func() { welcomeView(a) },
				func() { a.workspace(meta) },
			)
		})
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
		if a.cfg.LastRepo != "" {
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
	t := ui.Untrack(ui.Current().Theme)
	ui.Row().Style(
		s.Width(s.Fill), s.Height(44), s.Align(s.Center), s.Padding(0, 12),
		s.Gap(12), s.Background(t.Surface), s.Shrink(0),
	).Children(func() {
		a.repoHeader(meta)
		ui.Box().Style(s.Grow(1)).Children(func() {})
		a.topActions(meta)
		a.busyArea()
	})
}

func (a *app) repoHeader(meta *ui.Async[Meta]) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Text("Lithe").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(t.Text))
	ui.Show(func() bool { return a.repoPath.Get() != "" }, func() {
		a.repoDropdown()
		ui.Text("▸").Style(s.FontSize(12), s.TextColor(t.TextMuted))
		// The top bar is outside the workspace's error boundary, so the one
		// binding that reads meta gets its own empty fallback: a failed
		// snapshot shows the inline error below, not a panic here.
		ui.Errored(func(error, func()) {}, func() {
			ui.Text(func() string { return branchDisplay(meta.Get().Branch) }).
				Style(s.FontSize(13), s.TextColor(t.Text))
		})
	})
}

func branchDisplay(b BranchInfo) string {
	if b.Detached {
		return "detached @ " + b.ShortOID
	}
	if b.Name == "" {
		return "HEAD"
	}
	return b.Name
}

// repoDropdown rebuilds only this small trigger when recent repos, busy state
// or the current repository change.
func (a *app) repoDropdown() {
	ui.Dynamic(func() {
		path := a.repoPath.Get()
		if path == "" {
			return
		}
		recent := a.recentRepos.Get()
		busy := a.busyCount.Get() > 0
		opening := a.openBusy.Get()
		disabled := busy || opening
		name := a.repoInfo.Get().Name
		if name == "" {
			name = filepath.Base(path)
		}
		items := make([]ant.MenuItem, 0, len(recent)+2)
		for _, repo := range recent {
			p := repo
			label := p
			if filepath.Clean(p) == filepath.Clean(path) {
				label = "✓ " + p
			}
			items = append(items, ant.MenuItem{Label: label, OnSelect: func() { a.openRepo(p) }})
		}
		items = append(items, ant.MenuItem{Separator: true})
		items = append(items, ant.MenuItem{Label: "打开仓库…", OnSelect: a.chooseAndOpen})

		opts := []ant.DropdownOption{ant.DropdownTrigger(ant.TriggerClick)}
		if disabled {
			opts = append(opts, ant.DropdownDisabled())
		}
		build := func() {
			ant.Dropdown(name, items, opts...).Tooltip(name + "\n" + path)
		}
		if disabled {
			reason := "正在执行其他写操作"
			if opening {
				reason = "正在打开仓库…"
			}
			ant.Tooltip(reason, build)
			return
		}
		build()
	})
}

type actionAvail struct {
	Enabled bool
	Reason  string
}

type topActionsState struct {
	Fetch, Pull, Push, Branch, Refresh actionAvail
}

// topActionState is the pure availability table of docs/interactions.md §2.2.
func topActionState(m Meta, busy, openBusy bool) topActionsState {
	hasRepo := m.Repo.Root != "" || m.Repo.Name != ""
	if !hasRepo {
		none := actionAvail{Enabled: false, Reason: "请先打开仓库"}
		return topActionsState{none, none, none, none, none}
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
	case m.Branch.Detached:
		set(&st.Pull, false, "分离 HEAD 时无法拉取")
	case m.Branch.Upstream == "":
		set(&st.Pull, false, "当前分支没有上游")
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
	return st
}

func shortcutWord() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl"
}

func (a *app) topActions(meta *ui.Async[Meta]) {
	ui.Errored(func(error, func()) {}, func() {
		ui.Show(func() bool { return a.repoPath.Get() != "" }, func() {
			ui.Dynamic(func() {
				m := meta.Get()
				st := topActionState(m, a.busyCount.Get() > 0, a.openBusy.Get())
				a.actionButton("获取", "获取远程更新", st.Fetch, func() { a.doFetch(meta.Peek()) })
				a.actionButton("拉取", "拉取当前分支", st.Pull, func() { a.doPull(meta.Peek()) })
				a.actionButton("推送", "推送当前分支", st.Push, func() { a.doPush(meta.Peek()) })
				a.actionButton("分支", "创建分支…", st.Branch, func() { a.openBranchDialog("") })
				a.actionButton("↻", "刷新 ("+shortcutWord()+"+R)", st.Refresh, a.refreshNow)
			})
		})
	})
}

// actionButton makes one top bar ant button with a dynamic enabled state and
// a tooltip reason; the surrounding Dynamic rebuilds it when state changes.
func (a *app) actionButton(label, hint string, st actionAvail, fn func()) ui.Element {
	build := func() {
		btn := ant.Button(label, ant.OnClick(fn), ant.Disabled(!st.Enabled))
		if label == "↻" {
			btn.Label("刷新")
		}
	}
	tip := hint
	if !st.Enabled {
		tip = st.Reason
	}
	if tip == "" {
		return ant.Button(label, ant.OnClick(fn), ant.Disabled(!st.Enabled))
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

func opsBannerText(ops OpsState) (string, bool) {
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
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "、") + "：请在终端完成或中止，或等待 Lithe M2 提供图形化操作。", true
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
			func() { sidebarView(a, meta, pick) },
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
	return b.String()
}

func (a *app) opsBanner(meta *ui.Async[Meta]) {
	ui.Dynamic(func() {
		text, ok := opsBannerText(meta.Get().Ops)
		if !ok {
			return
		}
		alert := ant.Alert(text, ant.AlertType(ant.StatusInfo), ant.AlertShowIcon(true), ant.AlertBanner())
		alert.Style(s.Padding(4, 8))
	})
}

func (a *app) mainPane(meta *ui.Async[Meta], pick *ui.Memo[string]) {
	ui.Show(func() bool { return pick.Get() == "working" }, func() {
		workingCopyView(a, meta)
	}, func() {
		ui.Show(func() bool { return pick.Get() == "history" }, func() {
			historyView(a, meta)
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
