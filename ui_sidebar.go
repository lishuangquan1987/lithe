package main

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

type sidebarKind uint8

const (
	sideWorkspace sidebarKind = iota
	sideGroup
	sideLocalBranch
	sideRemoteBranch
	sideTag
	sideStash
	sideSubmodule
)

type sidebarRow struct {
	Key, Label, Ref string
	Kind            sidebarKind
	Section         string // workspace, branch, tag, remote, stash
	Parent          string // collapsible group key, when nested
	Level           int
	Badge           int
	Current         bool
	Stash           Stash
	Submodule       Submodule
}

const sidebarDenseThreshold = 300

func sidebarReferencesAreDense(m Meta, filter string) bool {
	return len(filterSidebarReferences(m, filter).Refs) > sidebarDenseThreshold
}

func initialSidebarCollapse(m Meta, filter string) map[string]bool {
	out := map[string]bool{}
	if sidebarReferencesAreDense(m, filter) {
		out["branch"], out["tag"], out["remote"] = true, true, true
	}
	if filter != "" {
		out["tag"], out["remote"] = true, true
	}
	for _, row := range buildSidebarRows(m) {
		if row.Kind == sideGroup && row.Section == "branch" {
			if _, expanded := out[row.Key]; !expanded {
				out[row.Key] = true
			}
		}
	}
	for _, ref := range m.Refs {
		if ref.Kind == RefLocalBranch && !m.Branch.Detached && ref.Name == m.Branch.Name {
			if slash := strings.IndexByte(ref.Name, '/'); slash > 0 {
				out["gb:"+ref.Name[:slash]] = false
			}
			break
		}
	}
	return out
}

// buildSidebarRows turns one immutable snapshot into the flat row model of the
// sidebar. WORKSPACE always comes first (file status, History, Search), then
// branches (grouped by their first path segment), tags, remotes grouped by
// remote name, stashes, then read-only submodule status rows.
func buildSidebarRows(m Meta) []sidebarRow {
	rows := make([]sidebarRow, 0, 3+len(m.Refs)*2+len(m.Stashes)+len(m.Submodules))
	rows = append(rows,
		sidebarRow{Key: "working", Label: "文件状态", Kind: sideWorkspace, Section: "workspace", Badge: len(m.Changes)},
		sidebarRow{Key: "history", Label: "History", Kind: sideWorkspace, Section: "workspace"},
		sidebarRow{Key: "search", Label: "Search", Kind: sideWorkspace, Section: "workspace"},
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
	sort.SliceStable(locals, func(i, j int) bool { return locals[i].Name < locals[j].Name })
	sort.SliceStable(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })

	localGroups := map[string]bool{}
	for _, ref := range locals {
		current := ref.Current || (!m.Branch.Detached && ref.Name == m.Branch.Name)
		label, parent, level := ref.Name, "", 0
		if slash := strings.IndexByte(ref.Name, '/'); slash > 0 {
			prefix := ref.Name[:slash]
			groupKey := "gb:" + prefix
			if !localGroups[groupKey] {
				localGroups[groupKey] = true
				rows = append(rows, sidebarRow{
					Key: groupKey, Label: prefix, Kind: sideGroup, Section: "branch",
				})
			}
			label, parent, level = ref.Name[slash+1:], groupKey, 1
		}
		rows = append(rows, sidebarRow{
			Key: "b:" + ref.FullName, Label: label, Ref: ref.Name,
			Kind: sideLocalBranch, Section: "branch", Parent: parent, Level: level, Current: current,
		})
	}

	for _, ref := range tags {
		rows = append(rows, sidebarRow{
			Key: "t:" + ref.FullName, Label: ref.Name, Ref: ref.Name, Kind: sideTag, Section: "tag",
		})
	}

	remoteNames := make([]string, 0, len(m.Remotes)+len(remotes))
	seenRemote := map[string]bool{}
	for _, name := range m.Remotes {
		name = strings.TrimSpace(name)
		if name != "" && !seenRemote[name] {
			seenRemote[name] = true
			remoteNames = append(remoteNames, name)
		}
	}
	for _, ref := range remotes {
		remote, _ := remoteBranchParts(ref, m.Remotes)
		if remote != "" && !seenRemote[remote] {
			seenRemote[remote] = true
			remoteNames = append(remoteNames, remote)
		}
	}
	sort.Strings(remoteNames)
	sort.SliceStable(remotes, func(i, j int) bool {
		ri, bi := remoteBranchParts(remotes[i], m.Remotes)
		rj, bj := remoteBranchParts(remotes[j], m.Remotes)
		if ri != rj {
			return ri < rj
		}
		return bi < bj
	})
	for _, remote := range remoteNames {
		groupKey := "gr:" + remote
		rows = append(rows, sidebarRow{Key: groupKey, Label: remote, Kind: sideGroup, Section: "remote"})
		for _, ref := range remotes {
			r, branchName := remoteBranchParts(ref, m.Remotes)
			if r != remote {
				continue
			}
			rows = append(rows, sidebarRow{
				Key: "r:" + ref.FullName, Label: branchName, Ref: ref.Name,
				Kind: sideRemoteBranch, Section: "remote", Parent: groupKey, Level: 1,
			})
		}
	}

	for _, stash := range m.Stashes {
		label := stash.Selector
		if msg := strings.TrimSpace(stash.Message); msg != "" {
			label += "  " + msg
		}
		rows = append(rows, sidebarRow{
			Key: "st:" + stash.Selector, Label: label, Ref: stash.Selector,
			Kind: sideStash, Section: "stash", Stash: stash,
		})
	}
	for _, sub := range m.Submodules {
		rows = append(rows, sidebarRow{
			Key: "sm:" + sub.Path, Label: submoduleRowLabel(sub), Ref: sub.Path,
			Kind: sideSubmodule, Section: "submodule", Submodule: sub,
		})
	}
	return rows
}

func submoduleRowLabel(sub Submodule) string {
	state := "未知"
	switch sub.State {
	case SubmoduleClean:
		state = "已同步"
	case SubmoduleMismatch:
		state = "提交不一致"
	case SubmoduleUninitialized:
		state = "未初始化"
	case SubmoduleConflict:
		state = "合并冲突"
	}
	return sub.Path + " · " + state
}

func remoteBranchParts(ref Ref, remotes []string) (remote, branch string) {
	rest := strings.TrimPrefix(ref.FullName, "refs/remotes/")
	if rest == ref.FullName {
		rest = ref.Name
	}
	best := ""
	for _, name := range remotes {
		name = strings.TrimSpace(name)
		if name != "" && strings.HasPrefix(rest, name+"/") && len(name) > len(best) {
			best = name
		}
	}
	if best == "" {
		if slash := strings.IndexByte(rest, '/'); slash > 0 {
			best = rest[:slash]
		}
	}
	if best == "" {
		return "", rest
	}
	return best, strings.TrimPrefix(rest, best+"/")
}

// filterSidebarReferences limits side references to names matching filter.
// Workspace navigation and the current branch are never filtered out by data.
func filterSidebarReferences(m Meta, filter string) Meta {
	needle := strings.ToLower(strings.TrimSpace(filter))
	if needle == "" {
		return m
	}
	out := m
	out.Refs = nil
	for _, ref := range m.Refs {
		if strings.Contains(strings.ToLower(ref.Name), needle) {
			out.Refs = append(out.Refs, ref)
		}
	}
	out.Remotes = nil
	for _, name := range m.Remotes {
		if strings.Contains(strings.ToLower(name), needle) {
			out.Remotes = append(out.Remotes, name)
		}
	}
	out.Stashes = nil
	for _, stash := range m.Stashes {
		if strings.Contains(strings.ToLower(stash.Message+" "+stash.Selector), needle) {
			out.Stashes = append(out.Stashes, stash)
		}
	}
	out.Submodules = nil
	for _, sub := range m.Submodules {
		if strings.Contains(strings.ToLower(sub.Path), needle) {
			out.Submodules = append(out.Submodules, sub)
		}
	}
	return out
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
	menuCopyHash     = "copy-hash"
	menuDeleteBranch = "delete-branch"
	menuStashApply   = "stash-apply"
	menuStashPop     = "stash-pop"
	menuStashDrop    = "stash-drop"
)

func busyMenuReason(busy bool) string {
	if busy {
		return "正在执行其他写操作"
	}
	return ""
}

// sidebarMenuItems is the context menu table of docs/interactions.md §3.2.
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
	case sideStash:
		return []sidebarMenuItem{
			{ID: menuStashApply, Label: "应用", Disabled: busy, Reason: busyReason},
			{ID: menuStashPop, Label: "弹出", Disabled: busy, Reason: busyReason},
			{ID: menuStashDrop, Label: "删除", Disabled: busy, Reason: busyReason, Danger: true},
			{ID: menuCopyHash, Label: "复制哈希"},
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

// confirmDeleteBranch is installed by the dialog code; the sidebar only
// supplies the selected branch it was asked to delete.
var confirmDeleteBranch func(a *app, name string)

// confirmStashDrop is installed by the dialog code. Stash application and
// population are undoable by the stash itself; dropping it is not.
var confirmStashDrop func(a *app, st Stash)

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
	case menuCopyHash:
		a.copyText(row.Stash.Hash)
	case menuStashApply:
		a.doStashApply(row.Stash, false)
	case menuStashPop:
		a.doStashApply(row.Stash, true)
	case menuStashDrop:
		if confirmStashDrop != nil {
			confirmStashDrop(a, row.Stash)
		}
	case menuDeleteBranch:
		if confirmDeleteBranch != nil {
			confirmDeleteBranch(a, row.Ref)
		}
	}
}

func (a *app) updateSubmoduleDialogRequest(m Meta, row sidebarRow) {
	if row.Kind != sideSubmodule {
		return
	}
	if reason := validateSubmoduleUpdate(row.Submodule, m.Submodules, a.busyCount.Peek() > 0, !m.Branch.HasHead); reason != "" {
		a.notifyWarning(reason)
		return
	}
	a.confirmSubmoduleUpdate(m.Repo, row.Submodule.Path)
}

func (a *app) sidebarDoubleClick(m Meta, row sidebarRow) {
	switch row.Kind {
	case sideWorkspace, sideStash:
		a.setSidebarPick(m, row)
	case sideSubmodule:
		return
	case sideLocalBranch:
		if row.Current {
			return
		}
		if a.busyCount.Peek() > 0 {
			a.notifyWarning(busyMenuReason(true))
			return
		}
		a.doCheckoutBranch(m, row.Ref)
	case sideRemoteBranch:
		if a.busyCount.Peek() > 0 {
			a.notifyWarning(busyMenuReason(true))
			return
		}
		a.doCheckoutRemote(m, row.Ref)
	case sideTag:
		a.setSidebarPick(m, row)
	}
}

func (a *app) doStashApply(st Stash, pop bool) {
	rr := a.repoInfo.Peek()
	if rr.Root == "" {
		return
	}
	op, label, verb := "stash-apply", "正在应用贮藏…", "已应用贮藏 "
	if pop {
		op, label, verb = "stash-pop", "正在弹出贮藏…", "已弹出贮藏 "
	}
	selector := st.Selector
	a.runWrite(op, label, false, func() {
		a.notifySuccess(verb + selector)
	}, func(ctx context.Context) error {
		return a.svc.StashApply(ctx, rr, selector, pop)
	})
}

func (a *app) doStashDrop(st Stash) {
	rr := a.repoInfo.Peek()
	if rr.Root == "" {
		return
	}
	selector := st.Selector
	a.runWrite("stash-drop", "正在删除贮藏…", false, func() {
		a.notifySuccess("已删除贮藏 " + selector)
	}, func(ctx context.Context) error {
		return a.svc.StashDrop(ctx, rr, selector)
	})
}

func (a *app) sidebarView(meta *ui.Async[Meta], pick *ui.Memo[string]) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(func() bool {
		return len(meta.Get().Refs) > sidebarDenseThreshold
	}, func(enough, prev bool) {
		if !enough || prev {
			return
		}
		if len(a.sidebarCollapsed.Peek()) == 0 {
			a.sidebarCollapsed.Set(initialSidebarCollapse(meta.Peek(), a.sidebarFilter.Peek()))
		}
	})
	ui.ScrollView().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(t.Surface), s.Shrink(0),
	).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(2)).Children(func() {
			ui.Text("WORKSPACE").Style(s.FontSize(11), s.FontWeight(s.Bold),
				s.TextColor(t.TextMuted), s.Padding(4, 6))
			workspaceRows := ui.NewMemoFunc(func() []sidebarRow {
				all := buildSidebarRows(meta.Get())
				out := make([]sidebarRow, 0, 3)
				for _, row := range all {
					if row.Section == "workspace" {
						out = append(out, row)
					}
				}
				return out
			}, slices.Equal)
			ui.For(workspaceRows, func(row sidebarRow) string { return row.Key }, func(row sidebarRow) {
				a.sidebarRow(meta, pick, row)
			})
			ant.TextInput(a.sidebarFilter, ant.Placeholder("搜索"), ant.AriaLabel("筛选引用")).
				Style(s.Width(s.Fill))
			for _, sec := range []struct {
				title, id, section, empty string
			}{
				{"分支", "branch", "branch", "没有分支"},
				{"标签", "tag", "tag", "没有标签"},
				{"远程", "remote", "remote", "没有远程分支"},
				{"贮藏", "stash", "stash", "没有贮藏"},
			} {
				sec := sec
				a.sidebarSection(meta, pick, sec.title, sec.id, sec.section, sec.empty)
			}
			ui.Show(func() bool { return len(meta.Get().Submodules) > 0 }, func() {
				a.sidebarSection(meta, pick, "子模块", "submodule", "submodule", "没有子模块")
			})
		})
	})
}

func (a *app) sidebarSection(meta *ui.Async[Meta], pick *ui.Memo[string], title, id, section, empty string) {
	t := ui.Untrack(ui.Current().Theme)
	rows := ui.NewMemoFunc(func() []sidebarRow {
		filtered := filterSidebarReferences(meta.Get(), a.sidebarFilter.Get())
		all := buildSidebarRows(filtered)
		out := make([]sidebarRow, 0, len(all))
		for _, row := range all {
			if row.Section == section {
				out = append(out, row)
			}
		}
		return out
	}, slices.Equal)

	ui.Row().Style(
		s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Gap(4), s.Padding(4, 6),
	).Children(func() {
		ui.Text(func() string { return a.sidebarCaret(id, id, section) }).Style(s.FontSize(11), s.TextColor(t.TextMuted)).
			OnClick(func() {
				if !a.sidebarClosedGroup(id, id, section) {
					a.toggleSidebarGroup(id)
				}
			})
		ui.Text(title).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1))
	})
	ui.Show(func() bool { return !a.sidebarCollapsed.Get()[id] }, func() {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text(empty).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(2, 18))
		})
		ui.For(rows, func(row sidebarRow) string { return row.Key }, func(row sidebarRow) {
			ui.Show(func() bool {
				return row.Parent == "" || !a.sidebarCollapsed.Get()[row.Parent] ||
					row.Kind == sideGroup && !a.sidebarCollapsed.Get()[row.Key]
			}, func() {
				a.sidebarRow(meta, pick, row)
			})
		})
	})
}

func (a *app) sidebarClosedGroup(rowKey, parentKey, section string) bool {
	return parentKey != rowKey && a.sidebarCollapsed.Get()[parentKey] || section != "branch" && a.sidebarCollapsed.Get()[section]
}

func (a *app) sidebarCaret(rowKey, parentKey, section string) string {
	if a.sidebarClosedGroup(rowKey, parentKey, section) || a.sidebarCollapsed.Get()[rowKey] {
		return "▸"
	}
	return "▾"
}

func (a *app) sidebarRow(meta *ui.Async[Meta], pick *ui.Memo[string], row sidebarRow) {
	t := ui.Untrack(ui.Current().Theme)
	el := ui.Row().Style(
		s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Gap(6),
		s.Padding(4, float32(8+row.Level*14)), s.Radius(t.Radius),
		s.Hover(s.Background(t.SurfaceHover)),
		s.When(func() bool { return pick.Get() == row.Key }, s.Background(t.SurfacePressed)),
	).Selected(func() bool { return pick.Get() == row.Key })

	if row.Kind == sideGroup {
		el.OnClick(func() { a.toggleSidebarGroup(row.Key) })
	} else if row.Kind != sideSubmodule {
		el.OnClick(func() { a.setSidebarPick(meta.Peek(), row) })
	}
	el.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress {
			return
		}
		if ev.Button == 1 {
			if row.Kind != sideGroup && row.Kind != sideSubmodule {
				a.setSidebarPick(meta.Peek(), row)
			}
			return
		}
		if ev.Button == 0 && ev.Clicks == 2 {
			a.sidebarDoubleClick(meta.Peek(), row)
		}
	})
	if row.Kind != sideWorkspace && row.Kind != sideGroup && row.Kind != sideSubmodule {
		el.ContextMenu(func(m *ui.Menu) { a.buildSidebarMenu(meta, row, m) })
	}
	el.Children(func() {
		if row.Kind == sideGroup {
			ui.Text(func() string { return a.sidebarCaret(row.Key, row.Parent, row.Section) }).Style(s.FontSize(11), s.TextColor(t.TextMuted))
		}
		if row.Kind == sideLocalBranch && row.Current {
			ui.Text("●").Style(s.FontSize(11), s.TextColor(t.Accent))
			ui.Text(row.Label).Style(s.FontWeight(s.Bold), s.TextColor(t.Text), s.Grow(1))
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
