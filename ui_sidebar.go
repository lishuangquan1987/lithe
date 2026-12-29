package main

import (
	"slices"
	"sort"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

type sidebarKind uint8

const (
	sideWorkspace sidebarKind = iota
	sideLocalBranch
	sideRemoteBranch
	sideTag
)

type sidebarRow struct {
	Key, Label, Ref string
	Kind            sidebarKind
	Badge           int
	Current         bool
}

// buildSidebarRows turns one immutable snapshot into the flat row model of the
// sidebar. The order is fixed: the two workspace rows, local branches (current
// first, then by name), remote branches by name, then tags by name. Empty
// local/remote/tag groups simply have no rows; stashes are not in the M1
// sidebar.
func buildSidebarRows(m Meta) []sidebarRow {
	rows := make([]sidebarRow, 0, 2+len(m.Refs))
	rows = append(rows,
		sidebarRow{Key: "history", Label: "历史", Kind: sideWorkspace},
		sidebarRow{Key: "working", Label: "工作区", Kind: sideWorkspace, Badge: len(m.Changes)},
	)

	locals := make([]Ref, 0)
	remotes := make([]Ref, 0)
	tags := make([]Ref, 0)
	for _, ref := range m.Refs {
		switch ref.Kind {
		case RefLocalBranch:
			locals = append(locals, ref)
		case RefRemoteBranch:
			remotes = append(remotes, ref)
		case RefTag:
			tags = append(tags, ref)
		}
	}
	sort.SliceStable(locals, func(i, j int) bool {
		ci := locals[i].Current || (!m.Branch.Detached && locals[i].Name == m.Branch.Name)
		cj := locals[j].Current || (!m.Branch.Detached && locals[j].Name == m.Branch.Name)
		if ci != cj {
			return ci
		}
		return locals[i].Name < locals[j].Name
	})
	sort.SliceStable(remotes, func(i, j int) bool { return remotes[i].Name < remotes[j].Name })
	sort.SliceStable(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })

	for _, ref := range locals {
		current := ref.Current || (!m.Branch.Detached && ref.Name == m.Branch.Name)
		rows = append(rows, sidebarRow{
			Key: "b:" + ref.FullName, Label: ref.Name, Ref: ref.Name,
			Kind: sideLocalBranch, Current: current,
		})
	}
	for _, ref := range remotes {
		rows = append(rows, sidebarRow{
			Key: "r:" + ref.FullName, Label: ref.Name, Ref: ref.Name, Kind: sideRemoteBranch,
		})
	}
	for _, ref := range tags {
		rows = append(rows, sidebarRow{
			Key: "t:" + ref.FullName, Label: ref.Name, Ref: ref.Name, Kind: sideTag,
		})
	}
	return rows
}

// sidebarRowsForPick is the row index of pick, or -1 when it is gone.
func sidebarRowsForPick(rows []sidebarRow, pick string) int {
	for i := range rows {
		if rows[i].Key == pick {
			return i
		}
	}
	return -1
}

// splitsFromConfig converts persisted config units into the signal units:
// sidebar DIP, history and workcopy percentages (0..100).
func splitsFromConfig(c Config) (sidebar, historyPercent, workcopyPercent float32) {
	cfg := normalizeConfig(c)
	return float32(cfg.SidebarWidth), float32(cfg.HistorySplit * 100), float32(cfg.WorkcopySplit * 100)
}

// sidebarHistoryLabel is the history row's title with the current branch shown
// as secondary text, e.g. 历史 · main.
func sidebarHistoryLabel(b BranchInfo) string {
	return "历史 · " + branchDisplay(b)
}

type sidebarMenuItem struct {
	ID       string
	Label    string
	Disabled bool
	Reason   string
	Danger   bool
}

const (
	menuCheckout     = "checkout"
	menuCreateBranch = "create-branch"
	menuCopyName     = "copy-name"
	menuDeleteBranch = "delete-branch"
)

func busyMenuReason(busy bool) string {
	if busy {
		return "正在执行其他写操作"
	}
	return ""
}

// sidebarMenuItems is the M1 context menu table of docs/interactions.md §4.
func sidebarMenuItems(row sidebarRow, busy bool) []sidebarMenuItem {
	busyReason := busyMenuReason(busy)
	switch row.Kind {
	case sideLocalBranch:
		checkout := sidebarMenuItem{ID: menuCheckout, Label: "检出"}
		if row.Current {
			checkout.Disabled, checkout.Reason = true, "已经是当前分支"
		} else if busy {
			checkout.Disabled, checkout.Reason = true, busyReason
		}
		create := sidebarMenuItem{ID: menuCreateBranch, Label: "从此分支创建分支…"}
		if busy {
			create.Disabled, create.Reason = true, busyReason
		}
		del := sidebarMenuItem{ID: menuDeleteBranch, Label: "删除分支…", Danger: true}
		if row.Current {
			del.Disabled, del.Reason = true, "当前分支不能删除"
		} else if busy {
			del.Disabled, del.Reason = true, busyReason
		}
		return []sidebarMenuItem{
			checkout,
			create,
			{ID: menuCopyName, Label: "复制分支名"},
			del,
		}
	case sideRemoteBranch:
		return []sidebarMenuItem{
			{ID: menuCheckout, Label: "检出", Disabled: busy, Reason: busyReason},
			{ID: menuCreateBranch, Label: "从此创建本地分支…", Disabled: busy, Reason: busyReason},
			{ID: menuCopyName, Label: "复制分支名"},
		}
	case sideTag:
		return []sidebarMenuItem{
			{ID: menuCopyName, Label: "复制标签名"},
		}
	default:
		return nil
	}
}

func (a *app) sidebarIsCollapsed(key string) bool {
	return a.sidebarCollapsed.Peek()[key]
}

func (a *app) toggleSidebarGroup(key string) {
	old := a.sidebarCollapsed.Peek()
	next := make(map[string]bool, len(old)+1)
	for k, v := range old {
		next[k] = v
	}
	next[key] = !next[key]
	a.sidebarCollapsed.Set(next)
}

func (a *app) copyText(text string) {
	if a.ctx != nil {
		a.ctx.WriteClipboard(text)
	}
	a.notifySuccess("已复制")
}

// confirmDeleteBranch is installed by the dialog code (task 20); the sidebar
// only supplies the selected branch it was asked to delete.
var confirmDeleteBranch func(a *app, name string)

func (a *app) runSidebarMenuItem(meta *ui.Async[Meta], row sidebarRow, id string) {
	m := meta.Peek()
	switch id {
	case menuCheckout:
		switch row.Kind {
		case sideLocalBranch:
			a.doCheckoutBranch(m, row.Ref)
		case sideRemoteBranch:
			a.doCheckoutRemote(m, row.Ref)
		}
	case menuCreateBranch:
		a.openBranchDialog(branchStartForRef(row))
	case menuCopyName:
		a.copyText(row.Ref)
	case menuDeleteBranch:
		if confirmDeleteBranch != nil {
			confirmDeleteBranch(a, row.Ref)
		}
	}
}

func (a *app) sidebarDoubleClick(m Meta, row sidebarRow) {
	switch row.Kind {
	case sideWorkspace:
		a.setSidebarPick(m, row)
	case sideLocalBranch:
		if row.Current {
			return
		}
		a.doCheckoutBranch(m, row.Ref)
	case sideRemoteBranch:
		a.doCheckoutRemote(m, row.Ref)
	case sideTag:
		a.setSidebarPick(m, row)
	}
}

// sidebarView is the ScrollView of groups. Rows are kept by their key through
// ui.For, so a refresh with the same refs does not rebuild them.
func sidebarView(a *app, meta *ui.Async[Meta], pick *ui.Memo[string]) {
	t := ui.Untrack(ui.Current().Theme)
	ui.ScrollView().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(t.Surface), s.Shrink(0),
	).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(2)).Children(func() {
			a.sidebarGroup(meta, pick, "工作区", "workspace", sideWorkspace, true)
			a.sidebarGroup(meta, pick, "本地分支", "local", sideLocalBranch, false)
			a.sidebarGroup(meta, pick, "远程分支", "remote", sideRemoteBranch, false)
			a.sidebarGroup(meta, pick, "标签", "tag", sideTag, false)
		})
	})
}

func (a *app) sidebarGroup(meta *ui.Async[Meta], pick *ui.Memo[string], title, id string, kind sidebarKind, always bool) {
	t := ui.Untrack(ui.Current().Theme)
	rows := ui.NewMemoFunc(func() []sidebarRow {
		all := buildSidebarRows(meta.Get())
		out := make([]sidebarRow, 0, len(all))
		for _, row := range all {
			if row.Kind == kind {
				out = append(out, row)
			}
		}
		return out
	}, slices.Equal)
	visible := ui.NewMemo(func() bool { return always || len(rows.Get()) > 0 })

	ui.Show(visible, func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Gap(4), s.Padding(4, 6),
		).Children(func() {
			ui.Text(func() string {
				if a.sidebarCollapsed.Get()[id] {
					return "▸"
				}
				return "▾"
			}).Style(s.FontSize(11), s.TextColor(t.TextMuted)).
				OnClick(func() { a.toggleSidebarGroup(id) })
			ui.Text(title).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1))
		})
		ui.Show(func() bool { return !a.sidebarCollapsed.Get()[id] }, func() {
			ui.For(rows, func(row sidebarRow) string { return row.Key }, func(row sidebarRow) {
				a.sidebarRow(meta, pick, row)
			})
		})
	})
}

func (a *app) sidebarRow(meta *ui.Async[Meta], pick *ui.Memo[string], row sidebarRow) {
	t := ui.Untrack(ui.Current().Theme)
	el := ui.Row().Style(
		s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Gap(6),
		s.Padding(4, 8), s.Radius(t.Radius),
		s.Hover(s.Background(t.SurfaceHover)),
		s.When(func() bool { return pick.Get() == row.Key }, s.Background(t.SurfacePressed)),
	).Selected(func() bool { return pick.Get() == row.Key })

	el.OnClick(func() { a.setSidebarPick(meta.Peek(), row) })
	el.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress {
			return
		}
		if ev.Button == 1 {
			a.setSidebarPick(meta.Peek(), row)
			return
		}
		if ev.Button == 0 && ev.Clicks == 2 {
			a.sidebarDoubleClick(meta.Peek(), row)
		}
	})
	if row.Kind != sideWorkspace {
		el.ContextMenu(func(m *ui.Menu) { a.buildSidebarMenu(meta, row, m) })
	}
	el.Children(func() {
		if row.Kind == sideLocalBranch && row.Current {
			ui.Text("●").Style(s.FontSize(11), s.TextColor(t.Accent))
			ui.Text(row.Label).Style(s.FontWeight(s.Bold), s.TextColor(t.Text), s.Grow(1))
		} else if row.Kind == sideWorkspace && row.Key == "history" {
			ui.Text(func() string { return sidebarHistoryLabel(meta.Get().Branch) }).
				Style(s.TextColor(t.Text), s.Grow(1))
		} else {
			ui.Text(row.Label).Style(s.TextColor(t.Text), s.Grow(1))
		}
		if row.Badge > 0 {
			ant.Tag(strconv.Itoa(row.Badge), ant.TagPrimary())
		}
	})
}

func (a *app) buildSidebarMenu(meta *ui.Async[Meta], row sidebarRow, m *ui.Menu) {
	items := sidebarMenuItems(row, a.busyCount.Peek() > 0)
	for _, it := range items {
		item := m.Item(it.Label)
		if it.Danger {
			item.Danger()
		}
		if it.Disabled {
			item.Disabled(true)
			if it.Reason != "" {
				item.Tooltip(it.Reason)
			}
		}
		id := it.ID
		item.OnClick(func() { a.runSidebarMenuItem(meta, row, id) })
	}
}
