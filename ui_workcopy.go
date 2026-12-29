package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

type workRowKind uint8

const (
	workHeading workRowKind = iota
	workFile
)

type workRow struct {
	Key    string // h:staged / h:unstaged / Change.Key
	Kind   workRowKind
	Title  string
	Count  int
	Change Change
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

// buildWorkRows is the fixed row order of the working-copy list: the staged
// section (by Path), then the unstaged section (by Path). Empty sections
// contribute no heading.
func buildWorkRows(changes []Change) []workRow {
	staged := make([]Change, 0, len(changes))
	unstaged := make([]Change, 0, len(changes))
	for _, c := range changes {
		switch c.Group {
		case GroupStaged:
			staged = append(staged, c)
		case GroupUnstaged:
			unstaged = append(unstaged, c)
		}
	}
	sort.SliceStable(staged, func(i, j int) bool { return staged[i].Path < staged[j].Path })
	sort.SliceStable(unstaged, func(i, j int) bool { return unstaged[i].Path < unstaged[j].Path })

	rows := make([]workRow, 0, len(changes)+2)
	if len(staged) > 0 {
		rows = append(rows, workRow{
			Key: workStagedHeading, Kind: workHeading, Title: "已暂存", Count: len(staged),
		})
		for _, c := range staged {
			rows = append(rows, workRow{Key: c.Key, Kind: workFile, Title: workPathLabel(c), Change: c})
		}
	}
	if len(unstaged) > 0 {
		rows = append(rows, workRow{
			Key: workUnstagedHeading, Kind: workHeading, Title: "未暂存", Count: len(unstaged),
		})
		for _, c := range unstaged {
			rows = append(rows, workRow{Key: c.Key, Kind: workFile, Title: workPathLabel(c), Change: c})
		}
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

func canCommit(hasHead bool, amend bool, staged, unstaged int, message string, busy bool) bool {
	if busy || strings.TrimSpace(message) == "" {
		return false
	}
	if amend {
		return hasHead
	}
	return staged > 0
}

func commitBlockReason(hasHead bool, amend bool, staged, unstaged int, message string, busy bool) string {
	if canCommit(hasHead, amend, staged, unstaged, message, busy) {
		return ""
	}
	switch {
	case busy:
		return "正在执行其他写操作"
	case strings.TrimSpace(message) == "":
		return "请输入提交信息"
	case amend && !hasHead:
		return "当前仓库还没有提交，不能修订上次提交"
	default:
		return "请先暂存文件"
	}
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

// applyAmendCheck is the pure rule of the 修订上次提交 checkbox: checking an
// empty box (or one still holding the previous HEAD message) fills the HEAD
// message; unchecking clears only a box still equal to it. baseline is the
// HEAD message the caller remembers for the next uncheck.
func applyAmendCheck(was, now bool, message, headMessage string) (newMessage, baseline string) {
	if now {
		if strings.TrimSpace(message) == "" || message == headMessage {
			message = headMessage
		}
		return message, headMessage
	}
	if was && message == headMessage {
		return "", ""
	}
	return message, ""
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

// workFilePresent is the snapshot-only existence hint. Deleted and untracked
// paths are handled separately; the actual filesystem check happens in the
// background action before it opens the file manager.
func workFilePresent(c Change) bool {
	return c.Status != 'D' && c.Status != '?'
}

// The task 20 dialog file installs these two confirmations; until then the
// destructive menu items do nothing, never delete anything directly.
var (
	confirmDiscardChanges  func(a *app, rr RepoInfo, paths []string)
	confirmDeleteUntracked func(a *app, rr RepoInfo, paths []string)
)

// HeadMessage is read off the write queue. Tests replace the reader.
var fetchWorkcopyHeadMessage = func(ctx context.Context, a *app, rr RepoInfo) (string, error) {
	return a.svc.HeadMessage(ctx, rr)
}

type workcopyState struct {
	amendBaseline string
	amendSeq      int
}

// workcopyWrite is the one write entry of this view; tests replace it to
// observe which serialised operation a click asked for.
var workcopyWrite = func(a *app, op, label string, network bool, onSuccess func(), fn func(context.Context) error) {
	a.runWrite(op, label, network, onSuccess, fn)
}

// workingCopyView is the left file list and commit form plus the right diff
// pane. It is built only after the first Meta landed (the shell owns the
// loading and error boundary of the snapshot).
func workingCopyView(a *app, meta *ui.Async[Meta]) {
	st := &workcopyState{}

	ui.Watch(func() bool {
		_, ok := changeByKey(meta.Get().Changes, a.selectedWCFile.Get())
		return ok
	}, func(ok, _ bool) {
		if !ok && a.selectedWCFile.Peek() != "" {
			a.selectedWCFile.Set("")
		}
	})
	ui.Watch(func() bool {
		return a.amend.Get() && meta.Get().Branch.HasHead
	}, func(now, was bool) {
		a.onWorkcopyAmend(meta, st, now, was)
	})

	ui.SplitPercent(a.workcopySplit,
		func() { a.workingCopyLeft(meta, st) },
		func() { a.workingCopyDiff(meta) },
	).LimitsFunc(func(room float32) ui.SplitLimits {
		return ui.SplitLimits{FirstMin: room * 0.30, FirstMax: room * 0.75}
	}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1))
}

func (a *app) workingCopyLeft(meta *ui.Async[Meta], st *workcopyState) {
	t := ui.Untrack(ui.Current().Theme)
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
			a.workingCopyList(meta)
		})
		a.workingCopyCommit(meta, st)
	})
}

func (a *app) workingCopyList(meta *ui.Async[Meta]) {
	t := ui.Untrack(ui.Current().Theme)
	list := ui.List(
		func() []workRow { return buildWorkRows(meta.Get().Changes) },
		func(r workRow) string { return r.Key },
		func(r workRow, lr ui.ListRow) { a.workingCopyRow(meta, r, lr) },
	)
	list.Select(a.selectedWCFile)
	list.RowHeight(28)
	list.Header(func(r workRow) bool { return r.Kind == workHeading })
	list.RowLabel(func(r workRow) string {
		if r.Kind == workHeading {
			return fmt.Sprintf("%s (%d)", r.Title, r.Count)
		}
		return string(r.Change.Status) + " " + workPathLabel(r.Change)
	})
	list.Label("工作区文件")
	list.SelectionColor(t.SurfacePressed).SelectionTextColor(t.Text)
	list.RowStyle(s.Of(
		s.Direction(s.Horizontal), s.Padding(0, 10),
		s.Hover(s.Background(t.SurfaceHover)),
	))
	list.Style(s.Width(s.Fill), s.Grow(1))
}

func (a *app) workingCopyRow(meta *ui.Async[Meta], row workRow, lr ui.ListRow) {
	t := ui.Untrack(ui.Current().Theme)
	line := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(8))
	if row.Kind == workHeading {
		label := "全部暂存"
		if row.Key == workStagedHeading {
			label = "全部取消暂存"
		}
		headingKey := row.Key
		line.Children(func() {
			ui.Text(fmt.Sprintf("%s (%d)", row.Title, row.Count)).Style(
				s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text),
			)
			ui.Box().Style(s.Grow(1)).Children(func() {})
			btn := ant.Button(label, ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
				a.clickWorkHeading(meta.Peek(), headingKey)
			}))
			btn.Disabled(func() bool { return a.busyCount.Get() > 0 })
		})
		return
	}

	c := row.Change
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
		ui.Text(workPathLabel(c)).Style(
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

func (a *app) workingCopyCommit(meta *ui.Async[Meta], st *workcopyState) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6), s.Shrink(0)).Children(func() {
		ui.Text("提交信息").Style(s.FontSize(12), s.TextColor(t.TextMuted))
		area := ant.TextArea(
			a.commitMessage,
			ant.TextAreaRows(4),
			ant.Placeholder("提交信息（Ctrl/Cmd+Enter 提交）"),
			ant.AriaLabel("提交信息"),
			ant.OnSubmit(func() { a.submitWorkcopy(meta, st) }),
		)
		area.Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			amend := ant.Checkbox(a.amend, "修订上次提交")
			amend.Disabled(func() bool {
				return !meta.Get().Branch.HasHead || a.busyCount.Get() > 0
			})
			ui.Box().Style(s.Grow(1)).Children(func() {})
			a.workcopyCommitButton(meta, st)
		})
	})
}

func (a *app) workcopyCommitButton(meta *ui.Async[Meta], st *workcopyState) {
	reason := ui.NewMemo(func() string {
		m := meta.Get()
		staged, unstaged := workGroupCounts(m.Changes)
		return commitBlockReason(
			m.Branch.HasHead, a.amend.Get(), staged, unstaged,
			a.commitMessage.Get(), a.busyCount.Get() > 0,
		)
	})
	build := func(reason string) {
		btn := ant.Button("提交", ant.Primary(), ant.OnClick(func() { a.submitWorkcopy(meta, st) }))
		btn.Disabled(func() bool {
			m := meta.Get()
			staged, unstaged := workGroupCounts(m.Changes)
			return !canCommit(
				m.Branch.HasHead, a.amend.Get(), staged, unstaged,
				a.commitMessage.Get(), a.busyCount.Get() > 0,
			)
		})
		_ = reason
	}
	ui.Dynamic(func() {
		r := reason.Get()
		if r == "" {
			build("")
			return
		}
		ant.Tooltip(r, func() { build(r) })
	})
}

func (a *app) submitWorkcopy(meta *ui.Async[Meta], st *workcopyState) {
	m := meta.Peek()
	staged, unstaged := workGroupCounts(m.Changes)
	if !canCommit(
		m.Branch.HasHead, a.amend.Get(), staged, unstaged,
		a.commitMessage.Get(), a.busyCount.Get() > 0,
	) {
		return
	}
	message, amend, rr := a.commitMessage.Peek(), a.amend.Peek(), m.Repo
	workcopyWrite(a, "commit", "提交中…", false, func() {
		a.commitMessage.Set("")
		a.amend.Set(false)
		st.amendBaseline = ""
		a.notifySuccess("已提交")
	}, func(ctx context.Context) error {
		return a.svc.Commit(ctx, rr, message, amend)
	})
}

// onWorkcopyAmend is the Watch apply for the amend checkbox. Checking starts
// one independent HEAD-message read (not on the write queue); its answer is
// written back only if the same repository is still showing and amend is still
// checked. Unchecking keeps any user-edited text.
func (a *app) onWorkcopyAmend(meta *ui.Async[Meta], st *workcopyState, now, was bool) {
	if now {
		st.amendSeq++
		seq := st.amendSeq
		gen := a.repoGen.Peek()
		rr := meta.Peek().Repo
		ctx := a.repoCtx
		if ctx == nil {
			ctx = a.backgroundCtx
		}
		go func() {
			head, err := fetchWorkcopyHeadMessage(ctx, a, rr)
			if err != nil {
				return
			}
			a.post(func() {
				if seq != st.amendSeq || gen != a.repoGen.Peek() || !a.amend.Peek() {
					return
				}
				msg := a.commitMessage.Peek()
				next, base := applyAmendCheck(false, true, msg, head)
				st.amendBaseline = base
				if next != msg {
					a.commitMessage.Set(next)
				}
			})
		}()
		return
	}
	if !was {
		return
	}
	st.amendSeq++
	msg := a.commitMessage.Peek()
	next, base := applyAmendCheck(true, false, msg, st.amendBaseline)
	st.amendBaseline = base
	if next != msg {
		a.commitMessage.Set(next)
	}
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
