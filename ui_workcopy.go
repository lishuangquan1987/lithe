package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

const (
	workcopyFilterAll      = "全部"
	workcopyFilterStaged   = "仅已暂存"
	workcopyFilterUnstaged = "仅未暂存"
	workcopyFilterConflict = "仅冲突"

	workcopySortPath   = "按路径"
	workcopySortStatus = "按状态"

	workcopyViewTree = "树"
	workcopyViewFlat = "平铺"
)

type workRowKind uint8

const (
	workHeading workRowKind = iota
	workFolder
	workFile
)

type workRow struct {
	Key       string // h:staged / h:unstaged / folder key / Change.Key
	Kind      workRowKind
	Title     string
	Count     int
	Change    Change
	Group     ChangeGroup
	Folder    string
	Depth     int
	Collapsed bool
}

const (
	workStagedHeading   = "h:staged"
	workUnstagedHeading = "h:unstaged"
)

func workPathLabel(c Change) string {
	if c.OrigPath != "" && c.OrigPath != c.Path {
		return c.OrigPath + " → " + c.Path
	}
	return c.Path
}

// filterChanges narrows the displayed files only. It never touches the model
// slice the caller passes.
func filterChanges(changes []Change, filter, query string) []Change {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Change, 0, len(changes))
	for _, c := range changes {
		switch filter {
		case workcopyFilterStaged:
			if c.Group != GroupStaged {
				continue
			}
		case workcopyFilterUnstaged:
			if c.Group != GroupUnstaged {
				continue
			}
		case workcopyFilterConflict:
			if !c.Conflict {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{
				c.Path, c.OrigPath, string(c.Status), changeStatusName(c.Status),
			}, "\n"))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// sortChanges is the ordering inside a section: path is the model's default,
// status sorts by the displayed status letter and then the path.
func sortChanges(changes []Change, order string) []Change {
	out := append([]Change(nil), changes...)
	if order == workcopySortStatus {
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Status != out[j].Status {
				return out[i].Status < out[j].Status
			}
			return out[i].Path < out[j].Path
		})
		return out
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func workFolderKey(group ChangeGroup, folder string) string {
	return fmt.Sprintf("d:%d:%s", group, folder)
}

// workTreeFileName is the label of a file inside the tree: its own name, or
// the full old → new label for a rename so the moved from path stays visible.
func workTreeFileName(c Change) string {
	if c.OrigPath != "" && c.OrigPath != c.Path {
		return workPathLabel(c)
	}
	name := c.Path
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return name
}

type fileTreeEntry struct {
	dir    *fileTreeNode
	change Change
}

type fileTreeNode struct {
	prefix  string
	name    string
	entries []*fileTreeEntry
}

// buildFileTreeRows turns one section's already filtered, sorted changes into
// foldable folder rows plus their files. Sibling order is the input order.
func buildFileTreeRows(changes []Change, group ChangeGroup, collapsed map[string]bool) []workRow {
	root := &fileTreeNode{}
	nodes := map[string]*fileTreeNode{"": root}
	for _, c := range changes {
		parts := strings.Split(c.Path, "/")
		node := root
		prefix := ""
		for i, part := range parts {
			if i == len(parts)-1 {
				node.entries = append(node.entries, &fileTreeEntry{change: c})
				continue
			}
			if prefix == "" {
				prefix = part
			} else {
				prefix += "/" + part
			}
			child := nodes[prefix]
			if child == nil {
				child = &fileTreeNode{prefix: prefix, name: part}
				nodes[prefix] = child
				node.entries = append(node.entries, &fileTreeEntry{dir: child})
			}
			node = child
		}
	}
	rows := make([]workRow, 0, len(changes))
	var walk func(n *fileTreeNode, depth int)
	walk = func(n *fileTreeNode, depth int) {
		for _, e := range n.entries {
			if e.dir != nil {
				collapsedNow := collapsed[workFolderKey(group, e.dir.prefix)]
				rows = append(rows, workRow{
					Key: workFolderKey(group, e.dir.prefix), Kind: workFolder,
					Title: e.dir.name, Group: group, Folder: e.dir.prefix,
					Depth: depth, Collapsed: collapsedNow,
				})
				if !collapsedNow {
					walk(e.dir, depth+1)
				}
				continue
			}
			c := e.change
			rows = append(rows, workRow{
				Key: c.Key, Kind: workFile, Title: workTreeFileName(c),
				Change: c, Group: group, Depth: depth,
			})
		}
	}
	walk(root, 0)
	return rows
}

func buildFlatWorkRows(changes []Change, group ChangeGroup) []workRow {
	rows := make([]workRow, 0, len(changes))
	for _, c := range changes {
		rows = append(rows, workRow{
			Key: c.Key, Kind: workFile, Title: workPathLabel(c), Change: c, Group: group,
		})
	}
	return rows
}

// buildWorkRows is the fixed rendering order: the staged section first, the
// unstaged section second. Both headings stay visible while any change
// exists; with no changes there are no rows at all (the view shows its empty
// state instead).
func buildWorkRows(changes []Change, filter, order, mode, query string, collapsed map[string]bool) []workRow {
	if len(changes) == 0 {
		return nil
	}
	visible := sortChanges(filterChanges(changes, filter, query), order)
	staged := make([]Change, 0, len(visible))
	unstaged := make([]Change, 0, len(visible))
	for _, c := range visible {
		if c.Group == GroupStaged {
			staged = append(staged, c)
		} else {
			unstaged = append(unstaged, c)
		}
	}
	rows := make([]workRow, 0, len(visible)+2)
	rows = append(rows, workRow{
		Key: workStagedHeading, Kind: workHeading, Title: "已暂存文件", Count: len(staged), Group: GroupStaged,
	})
	if mode == workcopyViewTree {
		rows = append(rows, buildFileTreeRows(staged, GroupStaged, collapsed)...)
	} else {
		rows = append(rows, buildFlatWorkRows(staged, GroupStaged)...)
	}
	rows = append(rows, workRow{
		Key: workUnstagedHeading, Kind: workHeading, Title: "未暂存文件", Count: len(unstaged), Group: GroupUnstaged,
	})
	if mode == workcopyViewTree {
		rows = append(rows, buildFileTreeRows(unstaged, GroupUnstaged, collapsed)...)
	} else {
		rows = append(rows, buildFlatWorkRows(unstaged, GroupUnstaged)...)
	}
	return rows
}

func changeByKey(changes []Change, key string) (Change, bool) {
	for _, c := range changes {
		if c.Key == key {
			return c, true
		}
	}
	return Change{}, false
}

func workGroupCounts(changes []Change) (staged, unstaged int) {
	for _, c := range changes {
		switch c.Group {
		case GroupStaged:
			staged++
		case GroupUnstaged:
			unstaged++
		}
	}
	return staged, unstaged
}

// canCommit is the pure availability table of the basic commit conditions.
// commitBlockReason below layers identity and conflict reasons on top.
func canCommit(hasHead bool, amend bool, staged, unstaged int, message string, busy bool) bool {
	if busy || strings.TrimSpace(message) == "" {
		return false
	}
	if amend {
		return hasHead
	}
	return staged > 0
}

// wcDiffRequest maps one working-copy change to the diff request loaded by
// loadFileDiff. The branch is part of the shared contract; the source itself
// carries everything the loader needs.
func wcDiffRequest(rr RepoInfo, c Change, branch BranchInfo) (DiffRequest, bool) {
	_ = branch
	if rr.Root == "" || c.Path == "" || c.Key == "" {
		return DiffRequest{}, false
	}
	req := DiffRequest{
		Repo:            rr,
		Path:            c.Path,
		OrigPath:        c.OrigPath,
		ExpectedDeleted: c.Status == 'D',
	}
	switch c.Group {
	case GroupStaged:
		req.Source = DiffStaged
	case GroupUnstaged:
		req.Source = DiffUnstaged
		req.Untracked = c.Status == '?'
	default:
		return DiffRequest{}, false
	}
	return req, true
}

// workMenuItem is the pure M1 working-copy context-menu table.
type workMenuItem struct {
	ID       string
	Label    string
	Disabled bool
	Reason   string
	Danger   bool
}

const (
	wcMenuUnstage  = "unstage"
	wcMenuDiscard  = "discard"
	wcMenuDelete   = "delete-untracked"
	wcMenuReveal   = "reveal"
	wcMenuCopyPath = "copy-path"
)

func workMenuItemList(c Change, busy, exists bool) []workMenuItem {
	busyReason := busyMenuReason(busy)
	switch c.Group {
	case GroupStaged:
		reveal := workMenuItem{ID: wcMenuReveal, Label: "在文件管理器中显示"}
		if !exists {
			reveal.Disabled, reveal.Reason = true, "已暂存文件可能不在工作区"
		}
		return []workMenuItem{
			{ID: wcMenuUnstage, Label: "取消暂存", Disabled: busy, Reason: busyReason},
			reveal,
			{ID: wcMenuCopyPath, Label: "复制路径"},
		}
	case GroupUnstaged:
		destructive := workMenuItem{ID: wcMenuDiscard, Label: "丢弃改动…", Danger: true}
		if c.Status == '?' {
			destructive = workMenuItem{ID: wcMenuDelete, Label: "删除文件…", Danger: true}
		}
		if busy {
			destructive.Disabled, destructive.Reason = true, busyReason
		}
		reveal := workMenuItem{ID: wcMenuReveal, Label: "在文件管理器中显示"}
		if !exists {
			reveal.Disabled, reveal.Reason = true, "工作区文件不存在"
		}
		return []workMenuItem{
			destructive,
			reveal,
			{ID: wcMenuCopyPath, Label: "复制路径"},
		}
	}
	return nil
}

// workFilePresent is the snapshot-only existence hint: only a deleted worktree
// path is known to be absent. The actual filesystem check happens in the
// background action before it opens the file manager.
func workFilePresent(c Change) bool {
	return c.Status != 'D'
}

// These two confirmations are installed by the dialog file; until they exist
// the destructive menu items do nothing, never delete anything directly.
var (
	confirmDiscardChanges  func(a *app, rr RepoInfo, paths []string)
	confirmDeleteUntracked func(a *app, rr RepoInfo, paths []string)
)

// workingCopyView is the File Status main area: the shared file list + diff
// region and the commit box below it.
func workingCopyView(a *app, meta *ui.Async[Meta]) {
	st := &workcopyState{}
	ui.Watch(func() bool {
		return a.amend.Get() && meta.Get().Branch.HasHead
	}, func(now, was bool) {
		a.onWorkcopyAmend(meta, st, now, was)
	})
	ui.Watch(func() bool {
		_, _, reason := immediatePushPlan(meta.Get())
		return reason == ""
	}, func(ok, _ bool) {
		if !ok && a.pushImmediately.Peek() {
			a.pushImmediately.Set(false)
		}
	})
	identity := a.newAuthorIdentityAsync()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
		a.workingCopyChanges(meta)
		a.commitPanel(meta, st, identity)
	})
}

// workingCopyChanges is the reusable file list + diff area. History's
// uncommitted row uses it without the commit box.
func (a *app) workingCopyChanges(meta *ui.Async[Meta]) {
	ui.Watch(func() bool {
		_, ok := changeByKey(meta.Get().Changes, a.selectedWCFile.Get())
		return ok
	}, func(ok, _ bool) {
		if !ok && a.selectedWCFile.Peek() != "" {
			a.selectedWCFile.Set("")
		}
	})
	a.mountHunkDiscardDialog()
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
		a.workcopyToolbar()
		ui.SplitPercent(a.workcopySplit,
			func() { a.workingCopyLeft(meta) },
			func() { a.workingCopyDiff(meta) },
		).LimitsFunc(func(room float32) ui.SplitLimits {
			return ui.SplitLimits{FirstMin: room * 0.30, FirstMax: room * 0.75}
		}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1))
	})
}

func workcopyViewIndex(mode string) int {
	if mode == workcopyViewFlat {
		return 1
	}
	return 0
}

func (a *app) workcopyToolbar() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(5, 10), s.Shrink(0)).Children(func() {
		ui.Text("状态筛选").Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ant.Select(a.workcopyFilter, []string{
			workcopyFilterAll, workcopyFilterStaged, workcopyFilterUnstaged, workcopyFilterConflict,
		}, ant.AriaLabel("状态筛选"))
		ui.Text("排序").Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ant.Select(a.workcopySort, []string{workcopySortPath, workcopySortStatus}, ant.AriaLabel("排序"))
		ui.Text("文件视图").Style(s.FontSize(12), s.TextColor(t.TextMuted))
		idx := ui.NewSignal(workcopyViewIndex(a.workcopyViewMode.Peek()))
		ui.Watch(func() string { return a.workcopyViewMode.Get() }, func(mode, _ string) {
			idx.Set(workcopyViewIndex(mode))
		})
		ant.Segmented(idx, []string{workcopyViewTree, workcopyViewFlat}, ant.AriaLabel("文件视图"), ant.OnChange(func() {
			if idx.Peek() == 1 {
				a.workcopyViewMode.Set(workcopyViewFlat)
			} else {
				a.workcopyViewMode.Set(workcopyViewTree)
			}
		}))
		ui.Box().Style(s.Grow(1)).Children(func() {})
		input := ui.TextInput(a.workcopyQuery)
		input.Placeholder("搜索文件…")
		input.Label("搜索文件")
		input.Style(s.Width(200))
	})
}

func (a *app) workingCopyLeft(meta *ui.Async[Meta]) {
	t := ui.Untrack(ui.Current().Theme)
	rows := ui.NewMemoFunc(func() []workRow {
		return buildWorkRows(
			meta.Get().Changes, a.workcopyFilter.Get(), a.workcopySort.Get(),
			a.workcopyViewMode.Get(), a.workcopyQuery.Get(), a.workcopyCollapsed.Get(),
		)
	}, func(a, b []workRow) bool { return slices.Equal(a, b) })
	hasVisible := ui.NewMemo(func() bool {
		return len(filterChanges(meta.Get().Changes, a.workcopyFilter.Get(), a.workcopyQuery.Get())) > 0
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
		ui.Show(func() bool { return ui.IsPending(func() { meta.Get() }) }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(4, 10)).Children(func() {
				ant.Spinner()
				ui.Text("正在刷新…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
		})
		ui.Show(func() bool { return len(meta.Get().Changes) == 0 }, func() {
			ui.Box().Style(
				s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(12),
			).Children(func() {
				ant.Empty(
					ant.EmptyDescription("工作区干净"),
					ant.EmptyFooter(func() {
						ui.Text("没有需要提交的改动").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					}),
				)
			})
		}, func() {
			ui.Show(func() bool { return !hasVisible.Get() }, func() {
				ui.Box().Style(
					s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(12),
				).Children(func() {
					ui.Column().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ant.Empty(ant.EmptyDescription("没有匹配的文件"))
						ant.Button("清除筛选", ant.OnClick(func() {
							a.workcopyFilter.Set(workcopyFilterAll)
							a.workcopyQuery.Set("")
						}))
					})
				})
			}, func() {
				a.workingCopyList(meta, rows)
			})
		})
	})
}

func (a *app) workingCopyList(meta *ui.Async[Meta], rows *ui.Memo[[]workRow]) {
	t := ui.Untrack(ui.Current().Theme)
	listPick := ui.NewSignal(a.selectedWCFile.Peek())
	list := ui.List(
		func() []workRow { return rows.Get() },
		func(r workRow) string { return r.Key },
		func(r workRow, lr ui.ListRow) { a.workingCopyRow(meta, r, lr) },
	)
	list.Select(listPick)
	list.RowHeight(28)
	list.Header(func(r workRow) bool { return r.Kind == workHeading })
	list.RowLabel(func(r workRow) string {
		switch r.Kind {
		case workHeading:
			return fmt.Sprintf("%s (%d 文件)", r.Title, r.Count)
		case workFolder:
			return r.Title
		default:
			return string(r.Change.Status) + " " + workPathLabel(r.Change)
		}
	})
	list.Label("工作区文件")
	list.SelectionColor(t.SurfacePressed).SelectionTextColor(t.Text)
	list.RowStyle(s.Of(
		s.Direction(s.Horizontal), s.Padding(0, 10),
		s.Hover(s.Background(t.SurfaceHover)),
	))
	list.Style(s.Width(s.Fill), s.Grow(1))
	ui.Watch(func() string { return a.selectedWCFile.Get() }, func(now, _ string) {
		if listPick.Peek() != now {
			listPick.Set(now)
		}
	})
	ui.Watch(func() string { return listPick.Get() }, func(now, _ string) {
		if now == "" {
			return
		}
		if _, ok := changeByKey(meta.Peek().Changes, now); !ok {
			// Folder rows toggle without becoming the selected file. Headers
			// are skipped by List itself, but a folder row is still a normal
			// row so restore the previously selected change.
			if previous := a.selectedWCFile.Peek(); listPick.Peek() != previous {
				listPick.Set(previous)
			}
			return
		}
		a.selectedWCFile.Set(now)
	})
	list.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyDown, ui.KeyUp, ui.KeyHome, ui.KeyEnd, ui.KeyPageDown, ui.KeyPageUp:
		default:
			return false
		}
		all := rows.Get()
		files := make([]string, 0, len(all))
		for _, row := range all {
			if row.Kind == workFile {
				files = append(files, row.Key)
			}
		}
		if len(files) == 0 {
			return false
		}
		cur := slices.Index(files, listPick.Peek())
		next := cur
		switch k.Key {
		case ui.KeyDown:
			if cur < 0 {
				next = 0
			} else if cur < len(files)-1 {
				next = cur + 1
			} else {
				return true
			}
		case ui.KeyUp:
			if cur < 0 {
				next = len(files) - 1
			} else if cur > 0 {
				next = cur - 1
			} else {
				return true
			}
		case ui.KeyHome:
			next = 0
		case ui.KeyEnd:
			next = len(files) - 1
		case ui.KeyPageDown:
			next = min(len(files)-1, max(cur, 0)+8)
		case ui.KeyPageUp:
			next = max(0, cur-8)
		}
		target := files[next]
		listPick.Set(target)
		a.selectedWCFile.Set(target)
		return true
	})
}

func (a *app) workingCopyRow(meta *ui.Async[Meta], row workRow, lr ui.ListRow) {
	t := ui.Untrack(ui.Current().Theme)
	if row.Kind == workHeading {
		a.workcopyHeadingRow(meta, row)
		return
	}
	if row.Kind == workFolder {
		line := ui.Row().Style(
			s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(6),
			s.Padding(0, float32(row.Depth*14)),
		)
		line.OnClick(func() { a.toggleWorkcopyFolder(row.Group, row.Folder) })
		line.Children(func() {
			chevron := "▾"
			if row.Collapsed {
				chevron = "▸"
			}
			ui.Text(chevron).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.Shrink(0))
			ui.Text(row.Title).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text), s.SingleLine(true), s.Grow(1))
		})
		return
	}

	c := row.Change
	line := ui.Row().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(8),
		s.Padding(0, float32(row.Depth*14)),
	)
	line.Children(func() {
		checked := ui.NewSignal(c.Group == GroupStaged)
		checkbox := ant.Checkbox(checked, "", ant.AriaLabel("暂存 "+workPathLabel(c)), ant.OnChange(func() {
			checked.Set(c.Group == GroupStaged)
			a.toggleWorkChange(meta.Peek(), c)
		}))
		checkbox.Disabled(func() bool { return a.busyCount.Get() > 0 })
		ui.Text(string(c.Status)).Style(
			s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(changeStatusTone(t, c.Status)),
		)
		ui.Text(row.Title).Style(
			s.Font("monospace"), s.SingleLine(true), s.Grow(1), s.TextColor(t.Text),
		).TruncateMiddle().Tooltip(workPathLabel(c))
	})

	lr.Element().OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 1 {
			a.selectedWCFile.Set(c.Key)
		}
	})
	lr.Element().ContextMenu(func(m *ui.Menu) { a.buildWorkcopyMenu(meta, c, m) })
}

func (a *app) workcopyHeadingRow(meta *ui.Async[Meta], row workRow) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(fmt.Sprintf("%s (%d 文件)", row.Title, row.Count)).Style(
			s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text), s.Shrink(0),
		)
		ui.Box().Style(s.Grow(1)).Children(func() {})
		if row.Key == workStagedHeading {
			all := ant.Button("取消所有暂存", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
				a.clickWorkHeading(meta.Peek(), workStagedHeading)
			}))
			all.Disabled(func() bool {
				staged, _ := workGroupCounts(meta.Get().Changes)
				return a.busyCount.Get() > 0 || staged == 0
			})
			sel := ant.Button("取消选定暂存", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
				a.unstageSelected(meta.Peek())
			}))
			sel.Disabled(func() bool {
				c, ok := changeByKey(meta.Get().Changes, a.selectedWCFile.Get())
				return a.busyCount.Get() > 0 || !ok || c.Group != GroupStaged
			})
		} else {
			all := ant.Button("暂存所有", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
				a.clickWorkHeading(meta.Peek(), workUnstagedHeading)
			}))
			all.Disabled(func() bool {
				_, unstaged := workGroupCounts(meta.Get().Changes)
				return a.busyCount.Get() > 0 || unstaged == 0
			})
			sel := ant.Button("暂存所选", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
				a.stageSelected(meta.Peek())
			}))
			sel.Disabled(func() bool {
				c, ok := changeByKey(meta.Get().Changes, a.selectedWCFile.Get())
				return a.busyCount.Get() > 0 || !ok || c.Group != GroupUnstaged
			})
		}
	})
}

func (a *app) toggleWorkcopyFolder(group ChangeGroup, folder string) {
	key := workFolderKey(group, folder)
	next := map[string]bool{}
	for k, v := range a.workcopyCollapsed.Peek() {
		next[k] = v
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	a.workcopyCollapsed.Set(next)
}

func (a *app) buildWorkcopyMenu(meta *ui.Async[Meta], c Change, m *ui.Menu) {
	items := workMenuItemList(c, a.busyCount.Peek() > 0, workFilePresent(c))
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
		item.OnClick(func() { a.runWorkcopyMenuItem(meta.Peek(), c, id) })
	}
}

func (a *app) runWorkcopyMenuItem(m Meta, c Change, id string) {
	switch id {
	case wcMenuUnstage:
		a.unstagePaths(m, unstagePathList(c))
	case wcMenuDiscard:
		if confirmDiscardChanges != nil {
			confirmDiscardChanges(a, m.Repo, []string{c.Path})
		}
	case wcMenuDelete:
		if confirmDeleteUntracked != nil {
			confirmDeleteUntracked(a, m.Repo, []string{c.Path})
		}
	case wcMenuReveal:
		a.revealWorktreeFile(c.Path)
	case wcMenuCopyPath:
		a.copyText(c.Path)
	}
}

func (a *app) clickWorkHeading(m Meta, key string) {
	if a.busyCount.Peek() > 0 {
		return
	}
	var paths []string
	switch key {
	case workStagedHeading:
		for _, c := range m.Changes {
			if c.Group == GroupStaged {
				paths = append(paths, unstagePathList(c)...)
			}
		}
		a.unstagePaths(m, paths)
	case workUnstagedHeading:
		for _, c := range m.Changes {
			if c.Group == GroupUnstaged {
				paths = append(paths, c.Path)
			}
		}
		a.stagePaths(m, paths)
	}
}

func (a *app) stageSelected(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	c, ok := changeByKey(m.Changes, a.selectedWCFile.Peek())
	if !ok || c.Group != GroupUnstaged {
		return
	}
	a.stagePaths(m, []string{c.Path})
}

func (a *app) unstageSelected(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	c, ok := changeByKey(m.Changes, a.selectedWCFile.Peek())
	if !ok || c.Group != GroupStaged {
		return
	}
	a.unstagePaths(m, unstagePathList(c))
}

func (a *app) toggleWorkChange(m Meta, c Change) {
	if a.busyCount.Peek() > 0 {
		return
	}
	if c.Group == GroupStaged {
		a.unstagePaths(m, unstagePathList(c))
		return
	}
	a.stagePaths(m, []string{c.Path})
}

func (a *app) stagePaths(m Meta, paths []string) {
	if len(paths) == 0 {
		return
	}
	rr := m.Repo
	workcopyWrite(a, "stage", "暂存中…", false, func() {
		a.notifySuccess("已暂存")
	}, func(ctx context.Context) error {
		cleaned, err := cleanGitPaths(paths)
		if err != nil {
			return err
		}
		return a.svc.Stage(ctx, rr, cleaned)
	})
}

func (a *app) unstagePaths(m Meta, paths []string) {
	if len(paths) == 0 {
		return
	}
	rr, hasHead := m.Repo, m.Branch.HasHead
	workcopyWrite(a, "unstage", "取消暂存中…", false, func() {
		a.notifySuccess("已取消暂存")
	}, func(ctx context.Context) error {
		cleaned, err := cleanGitPaths(paths)
		if err != nil {
			return err
		}
		return a.svc.Unstage(ctx, rr, cleaned, hasHead)
	})
}

func unstagePathList(c Change) []string {
	if c.Group == GroupStaged && c.OrigPath != "" && c.OrigPath != c.Path {
		return []string{c.OrigPath, c.Path}
	}
	return []string{c.Path}
}

// workDiffSelection is the comparable key of the right-hand diff area. It
// changes only when the selected Change (or its request) changes.
type workDiffSelection struct {
	Request DiffRequest
	Status  ChangeStatus
	Present bool
}

func (a *app) workingCopyDiff(meta *ui.Async[Meta]) {
	ui.DynamicOn(func() workDiffSelection {
		m := meta.Get()
		c, ok := changeByKey(m.Changes, a.selectedWCFile.Get())
		if !ok {
			return workDiffSelection{}
		}
		req, ok := wcDiffRequest(m.Repo, c, m.Branch)
		if !ok {
			return workDiffSelection{}
		}
		return workDiffSelection{Request: req, Status: c.Status, Present: true}
	}, func(sel workDiffSelection) {
		if !sel.Present {
			diffPane(a, DiffRequest{}, 0)
			return
		}
		diffPane(a, sel.Request, sel.Status)
	})
}
