package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

func filterCommits(rows []CommitRow, query string) []CommitRow {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return rows
	}
	out := make([]CommitRow, 0, len(rows))
	for _, r := range rows {
		hay := strings.ToLower(r.Subject + "\n" + r.Body + "\n" +
			r.AuthorName + "\n" + r.AuthorEmail + "\n" + r.Hash + "\n" + r.ShortHash)
		if strings.Contains(hay, q) {
			out = append(out, r)
		}
	}
	return out
}

func visibleDecorations(c Commit) ([]Decoration, int) {
	return visibleDecorationsFor(c, true)
}

func visibleDecorationsFor(c Commit, showRemote bool) ([]Decoration, int) {
	out := make([]Decoration, 0, 3)
	for _, d := range c.Decorations {
		if d.Kind == DecHead || d.Kind == DecOther {
			continue
		}
		if d.Kind == DecRemoteBranch && !showRemote {
			continue
		}
		out = append(out, d)
	}
	if len(out) <= 3 {
		return out, 0
	}
	return out[:3], len(out) - 3
}

func historyKeyRows(rows []CommitRow) []string {
	out := make([]string, len(rows))
	for i := range rows {
		out[i] = rows[i].Hash
	}
	return out
}

func historyCommitFallback(rows []CommitRow, selected string) string {
	for _, r := range rows {
		if r.Hash == selected {
			return selected
		}
	}
	for _, r := range rows {
		if r.Uncommitted {
			continue
		}
		return r.Hash
	}
	if len(rows) > 0 {
		return rows[0].Hash
	}
	return ""
}

// historyUncommittedHash is the synthetic key of the "未提交的更改" row. It is
// not a hash, so it can never collide with a real commit.
const historyUncommittedHash = "uncommitted"

func historyUncommittedRow(m Meta, now time.Time) CommitRow {
	return CommitRow{
		Commit:      Commit{Hash: historyUncommittedHash, Subject: "未提交的更改", CommitTime: now},
		Uncommitted: true,
	}
}

func historyFileFallback(files []FileChange, selected string) string {
	for _, f := range files {
		if f.Path == selected {
			return selected
		}
	}
	if len(files) > 0 {
		return files[0].Path
	}
	return ""
}

func historyRelativeTime(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d/(24*time.Hour)))
	default:
		return t.In(time.Local).Format("2006-01-02")
	}
}

func historyDisplayRef(m Meta, historyRef string, allBranches bool) string {
	if allBranches {
		return "所有分支"
	}
	if historyRef != "" {
		return historyRef
	}
	if m.Branch.Detached {
		return "detached @ " + m.Branch.ShortOID
	}
	if m.Branch.Name != "" {
		return m.Branch.Name
	}
	return "HEAD"
}

func historyView(a *app, meta *ui.Async[Meta]) {
	ui.Show(func() bool {
		m := meta.Get()
		return !m.Branch.HasHead && len(m.Changes) == 0
	}, func() {
		historyEmpty("还没有提交", "提交第一个改动后，提交历史会显示在这里")
	}, func() {
		historyLoadLog(a, meta)
	})
}

func historyEmpty(title, detail string) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(8)).Children(func() {
		ant.Empty(ant.EmptyDescription(title), ant.EmptyFooter(func() {
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		}))
	})
}

func historySkeleton() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8)).Label("历史加载中").Children(func() {
		ant.Skeleton(ant.SkeletonRows(6), ant.SkeletonTitle(false))
	})
}

func historyError(a *app, err error) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Padding(24), s.Gap(8)).Children(func() {
		ui.Text("加载历史失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ant.Button("重试", ant.Primary(), ant.OnClick(func() { a.refreshNow() }))
	})
}

func historyLoadLog(a *app, meta *ui.Async[Meta]) {
	log := a.newLogAsync(meta)
	ui.Errored(func(err error, _ func()) { historyError(a, err) }, func() {
		ui.Loading(historySkeleton, func() { historyLoadedView(a, meta, log) })
	})
}

type historySelection struct {
	Selected, Next string
}

const (
	historyScopeAllLabel      = "所有分支"
	historyScopeCurrentLabel  = "当前分支"
	historyOrderDateLabel     = "按日期排序"
	historyOrderAncestorLabel = "按祖先排序"
)

func historyScopeOptions(ref string) []string {
	opts := []string{historyScopeAllLabel, historyScopeCurrentLabel}
	if ref != "" {
		opts = append(opts, ref)
	}
	return opts
}

func historyScopeLabel(allBranches bool, ref string) string {
	if allBranches {
		return historyScopeAllLabel
	}
	if ref != "" {
		return ref
	}
	return historyScopeCurrentLabel
}

func historyOrderLabel(order HistoryOrder) string {
	if order == HistoryAncestorOrder {
		return historyOrderAncestorLabel
	}
	return historyOrderDateLabel
}

func historyOrderConfig(order HistoryOrder) string {
	if order == HistoryAncestorOrder {
		return "ancestor"
	}
	return "date"
}

type historyJumpState struct {
	open     *ui.Signal[bool]
	query    *ui.Signal[string]
	message  *ui.Signal[string]
	scrollTo *ui.Signal[string]
}

func newHistoryJumpState() *historyJumpState {
	return &historyJumpState{
		open:     ui.NewSignal(false),
		query:    ui.NewSignal(""),
		message:  ui.NewSignal(""),
		scrollTo: ui.NewSignal(""),
	}
}

// historyJumpMatches is the literal, case-insensitive search behind the
// "跳转到" panel. It only searches commits already loaded by the current log
// query; a hash that is not in that window is not invented here.
func historyJumpMatches(rows []CommitRow, query string) []CommitRow {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []CommitRow
	for _, r := range rows {
		if r.Uncommitted {
			continue
		}
		hay := strings.ToLower(r.Hash + "\n" + r.ShortHash + "\n" + r.Subject + "\n" +
			r.AuthorName + "\n" + r.AuthorEmail)
		matched := strings.Contains(hay, q)
		if !matched {
			for _, d := range r.Decorations {
				if strings.Contains(strings.ToLower(d.Name), q) {
					matched = true
					break
				}
			}
		}
		if matched {
			out = append(out, r)
		}
	}
	return out
}

func historyLoadedView(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel]) {
	t := ui.Untrack(ui.Current().Theme)
	rows := ui.NewMemoFunc(func() []CommitRow {
		byAuthor := filterHistoryByAuthor(log.Get().Commits, a.historyAuthor.Get())
		visible := filterCommits(byAuthor, a.logQuery.Get())
		if m := meta.Get(); len(m.Changes) > 0 {
			next := make([]CommitRow, 0, len(visible)+1)
			next = append(next, historyUncommittedRow(m, time.Now()))
			next = append(next, visible...)
			return next
		}
		return visible
	}, func(a, b []CommitRow) bool { return reflect.DeepEqual(a, b) })
	ui.Watch(func() historySelection {
		rs := rows.Get()
		sel := a.selectedCommit.Get()
		return historySelection{Selected: sel, Next: historyCommitFallback(rs, sel)}
	}, func(cur, _ historySelection) {
		if cur.Next != cur.Selected {
			a.selectedCommit.Set(cur.Next)
			a.selectedDetFile.Set("")
		}
	})
	jump := newHistoryJumpState()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
		historyControls(a, meta, log, jump)
		ui.Show(func() bool { return ui.IsPending(func() { log.Get() }) }, func() {
			ui.Row().Style(s.Gap(4), s.Padding(2, 10), s.Align(s.Center)).Children(func() {
				ant.Spinner()
				ui.Text("正在加载…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
		})
		ui.SplitVerticalPercent(a.historySplit, func() {
			historyList(a, meta, log, rows, t, jump)
		}, func() {
			historyDetailPane(a, meta, log)
		}).Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
	})
}

func (a *app) applyHistoryScopeChoice(v string) {
	switch v {
	case historyScopeAllLabel:
		a.setHistoryScope(true)
	case historyScopeCurrentLabel:
		a.setHistoryScope(false)
	default:
		ref := strings.TrimSpace(v)
		if ref == "" {
			return
		}
		a.historyAllBranches.Set(false)
		a.historyRef.Set(ref)
		a.sidebarPick.Set("history")
		a.selectedCommit.Set("")
		a.selectedDetFile.Set("")
		a.logLimit.Set(400)
	}
}

func historyControls(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel], jump *historyJumpState) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Padding(4, 10), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				return "历史 · " + historyDisplayRef(meta.Get(), a.historyRef.Get(), a.historyAllBranches.Get())
			}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text), s.Shrink(0))

			scopeSel := ui.NewSignal(historyScopeLabel(a.historyAllBranches.Peek(), a.historyRef.Peek()))
			ui.Watch(func() string {
				return historyScopeLabel(a.historyAllBranches.Get(), a.historyRef.Get())
			}, func(now, _ string) {
				if scopeSel.Peek() != now {
					scopeSel.Set(now)
				}
			})
			ui.DynamicOn(func() string { return a.historyRef.Get() }, func(ref string) {
				sel := ant.Select(scopeSel, historyScopeOptions(ref), ant.AriaLabel("分支范围"), ant.OnChange(func() {
					a.applyHistoryScopeChoice(scopeSel.Peek())
				}))
				sel.Style(s.Width(110), s.Shrink(0))
			})

			ant.Checkbox(a.historyShowRemote, "显示远程分支", ant.OnChange(func() {
				cfg := a.cfg
				cfg.HistoryShowRemote = a.historyShowRemote.Peek()
				a.saveConfig(cfg)
			})).Style(s.Shrink(0))

			orderSel := ui.NewSignal(historyOrderLabel(a.historyOrder.Peek()))
			ui.Watch(func() HistoryOrder { return a.historyOrder.Get() }, func(now, _ HistoryOrder) {
				if got := historyOrderLabel(now); orderSel.Peek() != got {
					orderSel.Set(got)
				}
			})
			order := ant.Select(orderSel, []string{historyOrderDateLabel, historyOrderAncestorLabel},
				ant.AriaLabel("排序"), ant.OnChange(func() {
					next := HistoryDateOrder
					if orderSel.Peek() == historyOrderAncestorLabel {
						next = HistoryAncestorOrder
					}
					if next == a.historyOrder.Peek() {
						return
					}
					a.historyOrder.Set(next)
					cfg := a.cfg
					cfg.HistoryOrder = historyOrderConfig(next)
					a.saveConfig(cfg)
				}))
			order.Style(s.Width(110), s.Shrink(0))

			author := ui.TextInput(a.historyAuthor)
			author.Label("作者")
			author.Placeholder("Author Name")
			author.Style(s.Width(100), s.Shrink(0))

			ant.Button("跳转到…", ant.Size(ant.Small), ant.ButtonText(), ant.OnClick(func() {
				if !jump.open.Peek() {
					jump.message.Set("")
				}
				jump.open.Set(!jump.open.Peek())
			})).Tooltip("在当前已加载的提交中跳转")

			input := ui.TextInput(a.logQuery)
			input.Label("过滤提交").Placeholder("过滤提交…")
			input.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key == ui.KeyEscape && a.logQuery.Peek() != "" {
					a.logQuery.Set("")
					return true
				}
				return false
			})
			input.Style(s.Width(110), s.Shrink(0))
			focusHistoryFilter = func(a *app) bool {
				if input.Valid() {
					input.Focus()
					return true
				}
				return false
			}

			ui.Box().Style(s.Grow(1)).Children(func() {})
		})
		historyJumpPanel(a, meta, log, jump)
	})
}

func historyJumpPanel(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel], jump *historyJumpState) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Show(func() bool { return jump.open.Get() }, func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Padding(4, 10), s.Gap(4), s.Background(t.Background),
		).Children(func() {
			input := ui.TextInput(jump.query)
			input.Label("跳转目标")
			input.Placeholder("提交哈希、标题或分支/标签名")
			input.Style(s.Width(280))
			input.OnKey(func(ev ui.KeyEvent) bool {
				switch ev.Key {
				case ui.KeyEnter:
					historyJumpConfirm(a, meta, log, jump)
					return true
				case ui.KeyEscape:
					jump.open.Set(false)
					return true
				}
				return false
			})
			ui.Show(func() bool { return jump.message.Get() != "" }, func() {
				ui.Text(func() string { return jump.message.Get() }).
					Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
		})
	})
}

func historyJumpConfirm(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel], jump *historyJumpState) {
	q := strings.TrimSpace(jump.query.Peek())
	if q == "" {
		jump.message.Set("请输入要跳转的提交哈希、标题或引用名")
		return
	}
	matches := historyJumpMatches(log.Peek().Commits, q)
	if len(matches) > 0 {
		target := matches[0].Hash
		jump.message.Set("")
		jump.open.Set(false)
		jump.query.Set("")
		a.logQuery.Set("")
		a.historyAuthor.Set("")
		a.selectedCommit.Set(target)
		jump.scrollTo.Set(target)
		return
	}
	lm := log.Peek()
	if lm.HasMore {
		lim := a.logLimit.Peek()
		if lm.Limit == lim {
			a.logLimit.Set(lim + 400)
		}
		jump.message.Set("当前已加载的提交中没有匹配项，正在加载更多，请稍后再次跳转")
		return
	}
	jump.message.Set("没有找到匹配的提交")
}

func historyList(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel], rows *ui.Memo[[]CommitRow], t *ui.Theme, jump *historyJumpState) {
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Show(func() bool {
			return strings.TrimSpace(a.logQuery.Get()) != "" || strings.TrimSpace(a.historyAuthor.Get()) != ""
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ant.Empty(ant.EmptyDescription("没有匹配的提交"))
				ant.Button("清除过滤", ant.OnClick(func() {
					a.logQuery.Set("")
					a.historyAuthor.Set("")
				}))
			})
		}, func() {
			historyEmpty("还没有提交", "提交第一个改动后，提交历史会显示在这里")
		})
	}, func() {
		list := ui.List(rows, func(r CommitRow) string { return r.Hash }, func(r CommitRow, lr ui.ListRow) {
			historyRow(a, meta, log, r)
		})
		list.Select(a.selectedCommit)
		list.RowHeight(28)
		list.NearEnd(50).EndReached(func(int) {
			lm := log.Peek()
			lim := a.logLimit.Peek()
			if !lm.HasMore || lm.Limit != lim {
				return
			}
			if lim < 400 {
				lim = 400
			}
			a.logLimit.Set(lim + 400)
		})
		list.Label("提交列表")
		list.SelectionColor(t.SurfacePressed).SelectionTextColor(t.Text)
		list.RowStyle(s.Of(s.Direction(s.Horizontal), s.Padding(0, 10), s.Hover(s.Background(t.SurfaceHover))))
		list.Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
		ui.Watch(func() string { return jump.scrollTo.Get() }, func(hash, _ string) {
			if hash == "" {
				return
			}
			for i, r := range rows.Peek() {
				if r.Hash == hash {
					list.ScrollTo(i, s.Center)
					break
				}
			}
			jump.scrollTo.Set("")
		})
	})
}

func historyRow(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel], r CommitRow) {
	t := ui.Untrack(ui.Current().Theme)
	row := ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Gap(8))
	row.OnClick(func() { a.selectedCommit.Set(r.Hash) })
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 1 {
			a.selectedCommit.Set(r.Hash)
		}
	})
	if !r.Uncommitted {
		// A drawn menu is readable to assistive technology and keeps the
		// theme; the texts in the row are unselectable so their own
		// Copy / Select All menu cannot take this right-click.
		row.PopoverMenu(func(m *ui.Menu) {
			// Selecting in the menu builder makes the right-clicked row the
			// active one even when the pointer went to a text child.
			if a.selectedCommit.Peek() != r.Hash {
				a.selectedCommit.Set(r.Hash)
				a.selectedDetFile.Set("")
			}
			a.buildHistoryMenu(meta, r, m)
		})
	}
	row.Children(func() {
		width := graphWidth(log.Peek().MaxLanes)
		dark := t.Dark
		ui.Box().Style(s.Width(width), s.Height(28), s.Shrink(0)).Draw(func(p *ui.Painter, rect ui.Rect) {
			historyGraphDraw(p, rect, r, log.Peek().MaxLanes, dark, t.Background)
		})
		ui.Dynamic(func() { historyBadges(r.Commit, a.historyShowRemote.Get()) })
		ui.Text(r.Subject).Style(s.FontSize(13), s.TextColor(t.Text), s.Grow(1), s.SingleLine(true)).Tooltip(r.Subject).Unselectable()
		if r.Uncommitted {
			ui.Text(fmt.Sprintf("%d 个文件", len(meta.Peek().Changes))).Style(
				s.FontSize(12), s.TextColor(t.TextMuted), s.Shrink(0),
			).Unselectable()
		}
		ui.Text(historyRelativeTime(time.Now(), r.CommitTime)).Style(
			s.Width(110), s.Shrink(0), s.FontSize(12), s.TextColor(t.TextMuted),
		).Tooltip(r.CommitTime.In(time.Local).Format("2006-01-02 15:04")).Unselectable()
		ui.Text(r.AuthorName).Style(s.Width(150), s.Shrink(0), s.FontSize(12), s.TextColor(t.TextMuted), s.SingleLine(true)).Unselectable()
		if !r.Uncommitted {
			ui.Text(r.ShortHash).Style(s.Width(80), s.Shrink(0), s.Font("monospace"), s.FontSize(12),
				s.TextColor(t.TextMuted)).Tooltip(r.Hash).Unselectable()
		}
	})
}

func historyBadges(c Commit, showRemote bool) {
	decorations, more := visibleDecorationsFor(c, showRemote)
	for _, d := range decorations {
		switch d.Kind {
		case DecLocalBranch:
			if d.Current {
				ant.Tag(d.Name, ant.TagPrimary()).Unselectable()
			} else {
				ant.Tag(d.Name, ant.TagCyan()).Unselectable()
			}
		case DecRemoteBranch:
			ant.Tag(d.Name).Unselectable()
		case DecTag:
			ant.Tag(d.Name, ant.TagGold()).Unselectable()
		default:
			ant.Tag(d.Name).Unselectable()
		}
	}
	if more > 0 {
		ant.Tag(fmt.Sprintf("+%d", more)).Tooltip(decorationsTooltip(c, showRemote)).Unselectable()
	}
}

func decorationsTooltip(c Commit, showRemote bool) string {
	var names []string
	for _, d := range c.Decorations {
		if d.Kind == DecHead || d.Kind == DecOther || (d.Kind == DecRemoteBranch && !showRemote) {
			continue
		}
		names = append(names, d.Name)
	}
	return strings.Join(names, ", ")
}

func historyGraphDraw(p *ui.Painter, rect ui.Rect, row CommitRow, maxLanes int, dark bool, background s.Color) {
	colors := graphPalette(dark)
	mid := rect.Y + rect.H/2
	bottom := rect.Y + rect.H
	x := func(col int) float32 {
		if col > GraphDisplayLanes-1 {
			col = GraphDisplayLanes - 1
		}
		if col < 0 {
			col = 0
		}
		return rect.X + float32(col*LaneWidth+LaneWidth/2)
	}
	line := func(x1, y1, x2, y2 float32, col int) {
		if col < 0 {
			return
		}
		p.StrokePolyline([][2]float32{{x1, y1}, {x2, y2}}, 1.5, colors[col%len(colors)])
	}
	if row.Uncommitted {
		path := &ui.Path{}
		path.Circle(x(row.Lane), mid, 4)
		p.FillPath(path, background)
		p.StrokePath(path, 1.5, colors[0])
		return
	}
	for i, in := range row.In {
		var out LaneSlot
		if i < len(row.Out) {
			out = row.Out[i]
		}
		if in.Hash != "" && in.Hash != row.Hash && out.Hash == in.Hash {
			line(x(i), rect.Y, x(i), bottom, i)
		}
	}
	for i := range row.In {
		if row.In[i].Hash == row.Hash && i != row.Lane {
			line(x(i), rect.Y, x(row.Lane), mid, i)
		}
	}
	for _, e := range row.Edges {
		switch e.Kind {
		case EdgeNodeIn:
			if e.FromCol != row.Lane {
				line(x(e.FromCol), rect.Y, x(e.ToCol), mid, e.FromCol)
			}
		case EdgeNodeOut:
			line(x(e.FromCol), mid, x(e.ToCol), bottom, e.FromCol)
		}
	}
	c := colors[row.Lane%len(colors)]
	path := &ui.Path{}
	path.Circle(x(row.Lane), mid, 4)
	if row.IsMerge {
		p.FillPath(path, background)
		p.StrokePath(path, 2, c)
	} else {
		p.FillPath(path, c)
	}
}

func historyDetailPane(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel]) {
	ui.DynamicOn(func() string { return a.selectedCommit.Get() }, func(hash string) {
		if hash == "" {
			diffPane(a, DiffRequest{}, 0)
			return
		}
		if hash == historyUncommittedHash {
			a.workingCopyChanges(meta)
			return
		}
		var row CommitRow
		ok := false
		for _, r := range log.Peek().Commits {
			if r.Hash == hash {
				row, ok = r, true
				break
			}
		}
		if !ok {
			diffPane(a, DiffRequest{}, 0)
			return
		}
		detail := a.newCommitDetailAsync(row.Commit)
		ui.Errored(func(err error, reset func()) { historyDetailError(a, err, reset) }, func() {
			ui.Loading(func() {
				ant.Skeleton(ant.SkeletonRows(8), ant.SkeletonTitle(false))
			}, func() {
				historyDetailLoaded(a, row, detail, func(parent string) bool {
					for _, cr := range log.Peek().Commits {
						if cr.Hash == parent {
							a.logQuery.Set("")
							a.historyAuthor.Set("")
							a.selectedCommit.Set(parent)
							return true
						}
					}
					return false
				})
			})
		})
	})
}

func historyDetailError(a *app, err error, reset func()) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Padding(24), s.Gap(8)).Children(func() {
		ui.Text("加载提交详情失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ant.Button("重试", ant.Primary(), ant.OnClick(func() {
			if reset != nil {
				reset()
			}
		}))
	})
}

func signatureStatusLabel(status SignatureStatus) string {
	switch status {
	case SignatureGood:
		return "签名有效"
	case SignatureBad:
		return "签名无效"
	case SignatureUntrusted:
		return "签名有效，但签名者未受信任"
	case SignatureCheckFailed:
		return "无法检查签名"
	case SignatureExpired:
		return "签名已过期"
	case SignatureKeyExpired:
		return "签名者密钥已过期"
	case SignatureRevoked:
		return "签名者密钥已吊销"
	case SignatureUnverified:
		return "已签名，但无法验证（请检查 Git 签名校验配置）"
	case SignatureUnknown:
		return "未知签名状态"
	default:
		return "未签名"
	}
}

func signatureSummary(sig CommitSignature) string {
	text := "签名： " + signatureStatusLabel(sig.Status)
	if sig.Status == SignatureNone {
		return text
	}
	if sig.Signer != "" {
		text += " · 签名者：" + sig.Signer
	}
	if sig.Fingerprint != "" {
		text += " · 密钥指纹：" + sig.Fingerprint
	}
	return text
}

func signatureStatusTone(t *ui.Theme, status SignatureStatus) s.Color {
	switch status {
	case SignatureGood:
		return t.Success
	case SignatureBad, SignatureRevoked:
		return t.Danger
	case SignatureNone:
		return t.TextMuted
	default:
		return t.Warning
	}
}

type historyFileSelection struct{ Selected, Next string }

func historyDetailLoaded(a *app, row CommitRow, detail *ui.Async[CommitDetail], selectParent func(string) bool) {
	ui.Watch(func() historyFileSelection {
		d := detail.Get()
		sel := a.selectedDetFile.Get()
		return historyFileSelection{Selected: sel, Next: historyFileFallback(d.Files, sel)}
	}, func(cur, _ historyFileSelection) {
		if cur.Next != cur.Selected {
			a.selectedDetFile.Set(cur.Next)
		}
	})
	t := ui.Untrack(ui.Current().Theme)
	fc := newHistoryFileControls()
	ui.SplitPercent(ui.NewSignal[float32](45), func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8), s.Gap(6)).Children(func() {
			ui.ScrollView().Style(s.MaxHeight(220), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(3)).Children(func() {
					meta := metadataLineStyle(t)
					ui.Text("提交： "+row.Hash+" ["+row.ShortHash+"]").
						Style(meta, s.Font("monospace")).Selectable()
					if len(row.Parents) == 0 {
						ui.Text("父级： —").Style(meta)
					} else {
						ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							ui.Text("父级：").Style(meta)
							for _, p := range row.Parents {
								parent := p
								ant.Button(shortHashLabel(parent), ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
									if selectParent != nil && selectParent(parent) {
										return
									}
									a.notifyInfo("父提交未加载")
								}))
							}
						})
					}
					ui.Text(fmt.Sprintf("作者： %s <%s>", row.AuthorName, row.AuthorEmail)).Style(meta)
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("日期： "+row.AuthorTime.In(time.Local).Format("2006-01-02 15:04")).
							Style(s.FontSize(12), s.TextColor(t.Text), s.Grow(1), s.Shrink(1), s.SingleLine(true))
						ui.Text(func() string { return "签名： " + signatureStatusLabel(detail.Get().Signature.Status) }).
							Style(s.FontSize(12), s.TextColor(func() s.Color {
								return signatureStatusTone(t, detail.Get().Signature.Status)
							}), s.Shrink(1), s.SingleLine(true)).
							Tooltip(func() string { return signatureSummary(detail.Get().Signature) })
					})
					ui.Text(fmt.Sprintf("提交者： %s <%s>", row.CommitterName, row.CommitterEmail)).Style(meta)
					ui.Text(row.Subject).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.Text))
					if row.Body != "" {
						ui.Text(row.Body).Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill)).Selectable()
					}
					if len(row.Parents) > 1 {
						ui.Text("合并提交 · 以下差异相对第一父提交").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					}
				})
			})
			a.historyFilesPane(func() []FileChange { return detail.Get().Files }, a.selectedDetFile, fc, "该提交没有文件变更")
		})
	}, func() {
		ui.DynamicOn(func() string { return a.selectedDetFile.Get() }, func(path string) {
			d := detail.Peek()
			for _, f := range d.Files {
				if f.Path == path {
					diffPane(a, commitDiffRequest(row.Commit, f), f.Status)
					return
				}
			}
			diffPane(a, DiffRequest{}, 0)
		})
	}).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func metadataLineStyle(t *ui.Theme) s.Attr {
	return s.Of(s.FontSize(12), s.TextColor(t.Text), s.Width(s.Fill))
}

// --- shared file pane for commit details and stash details -----------------

type historyFileControls struct {
	Query     *ui.Signal[string]
	Order     *ui.Signal[string]
	Mode      *ui.Signal[string]
	Collapsed *ui.Signal[map[string]bool]
}

func newHistoryFileControls() *historyFileControls {
	return &historyFileControls{
		Query:     ui.NewSignal(""),
		Order:     ui.NewSignal(workcopySortPath),
		Mode:      ui.NewSignal(workcopyViewTree),
		Collapsed: ui.NewSignalFunc(map[string]bool{}, mapsEqual),
	}
}

func historyFileChanges(files []FileChange) []Change {
	changes := make([]Change, len(files))
	for i, f := range files {
		changes[i] = Change{Group: GroupUnstaged, Status: f.Status, Path: f.Path, OrigPath: f.OrigPath, Key: f.Path}
	}
	return changes
}

func historyFileRows(files []FileChange, query, order, mode string, collapsed map[string]bool) []workRow {
	changes := sortChanges(filterChanges(historyFileChanges(files), "", query), order)
	if mode == workcopyViewFlat {
		return buildFlatWorkRows(changes, GroupUnstaged)
	}
	return buildFileTreeRows(changes, GroupUnstaged, collapsed)
}

func historyFilePresent(files []FileChange, path string) bool {
	for _, f := range files {
		if f.Path == path {
			return true
		}
	}
	return false
}

func toggleHistoryFolder(collapsed *ui.Signal[map[string]bool], key string) {
	old := collapsed.Peek()
	next := make(map[string]bool, len(old)+1)
	for k, v := range old {
		next[k] = v
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	collapsed.Set(next)
}

func (a *app) historyFilesPane(files func() []FileChange, sel *ui.Signal[string], fc *historyFileControls, emptyText string) {
	t := ui.Untrack(ui.Current().Theme)
	rows := ui.NewMemoFunc(func() []workRow {
		return historyFileRows(files(), fc.Query.Get(), fc.Order.Get(), fc.Mode.Get(), fc.Collapsed.Get())
	}, slices.Equal)
	visibleFiles := ui.NewMemoFunc(func() int {
		return len(filterChanges(historyFileChanges(files()), "", fc.Query.Get()))
	}, func(old, next int) bool { return old == next })
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.Gap(4)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Shrink(0)).Children(func() {
				ui.Text("变更文件").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text), s.Shrink(0))
				ui.Text(func() string { return fmt.Sprintf("(%d 文件)", visibleFiles.Get()) }).
					Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Shrink(0))
				ui.Box().Style(s.Grow(1)).Children(func() {})
				search := ui.TextInput(fc.Query)
				search.Label("搜索文件")
				search.Placeholder("搜索…")
				search.Style(s.Width(110), s.Shrink(0))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Shrink(0)).Children(func() {
				ui.Text("排序").Style(s.FontSize(12), s.TextColor(t.TextMuted))
				ant.Select(fc.Order, []string{workcopySortPath, workcopySortStatus}, ant.AriaLabel("文件排序")).
					Style(s.Width(100), s.Shrink(0))
				ui.Text("文件视图").Style(s.FontSize(12), s.TextColor(t.TextMuted))
				idx := ui.NewSignal(workcopyViewIndex(fc.Mode.Peek()))
				ui.Watch(func() string { return fc.Mode.Get() }, func(mode, _ string) {
					idx.Set(workcopyViewIndex(mode))
				})
				ant.Segmented(idx, []string{workcopyViewTree, workcopyViewFlat}, ant.AriaLabel("文件视图"),
					ant.OnChange(func() {
						if idx.Peek() == 1 {
							fc.Mode.Set(workcopyViewFlat)
						} else {
							fc.Mode.Set(workcopyViewTree)
						}
					}))
			})
		})
		ui.Show(func() bool { return len(files()) == 0 }, func() {
			ant.Empty(ant.EmptyDescription(emptyText))
		}, func() {
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(8)).Children(func() {
					ant.Empty(ant.EmptyDescription("没有匹配的文件"))
					ant.Button("清除筛选", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
						fc.Query.Set("")
					}))
				})
			}, func() {
				listPick := ui.NewSignal(sel.Peek())
				list := ui.List(rows, func(r workRow) string { return r.Key }, func(r workRow, _ ui.ListRow) {
					historyFileRow(a, r, fc)
				})
				list.Select(listPick)
				list.RowHeight(28)
				list.Label("变更文件")
				list.SelectionColor(t.SurfacePressed).SelectionTextColor(t.Text)
				list.RowStyle(s.Of(s.Direction(s.Horizontal), s.Padding(0, 10),
					s.Hover(s.Background(t.SurfaceHover))))
				list.Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
				ui.Watch(func() string { return sel.Get() }, func(now, _ string) {
					if listPick.Peek() != now {
						listPick.Set(now)
					}
				})
				ui.Watch(func() string { return listPick.Get() }, func(now, _ string) {
					if now == "" {
						return
					}
					if !historyFilePresent(files(), now) {
						if previous := sel.Peek(); listPick.Peek() != previous {
							listPick.Set(previous)
						}
						return
					}
					if now != sel.Peek() {
						sel.Set(now)
					}
				})
			})
		})
	})
}

func historyFileRow(a *app, r workRow, fc *historyFileControls) {
	t := ui.Untrack(ui.Current().Theme)
	if r.Kind == workFolder {
		line := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(6),
			s.Padding(0, float32(r.Depth*14)))
		line.OnClick(func() { toggleHistoryFolder(fc.Collapsed, workFolderKey(GroupUnstaged, r.Folder)) })
		line.Children(func() {
			chevron := "▾"
			if r.Collapsed {
				chevron = "▸"
			}
			ui.Text(chevron).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.Shrink(0))
			ui.Text(r.Title).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text),
				s.SingleLine(true), s.Grow(1))
		})
		return
	}
	c := r.Change
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(8),
		s.Padding(0, float32(r.Depth*14))).Children(func() {
		ui.Text(string(c.Status)).Style(s.FontSize(13), s.Font("monospace"),
			s.TextColor(changeStatusTone(t, c.Status)), s.Shrink(0))
		name := r.Title
		if name == "" {
			name = workPathLabel(c)
		}
		ui.Text(name).Style(s.Font("monospace"), s.FontSize(13), s.TextColor(t.Text),
			s.SingleLine(true), s.Grow(1)).TruncateMiddle().Tooltip(workPathLabel(c))
	})
}

// --- history context menu --------------------------------------------------

const (
	histMenuCheckout     = "checkout"
	histMenuCreateBranch = "create-branch"
	histMenuTag          = "tag"
	histMenuMerge        = "merge"
	histMenuRebase       = "rebase"
	histMenuCherryPick   = "cherry-pick"
	histMenuRevert       = "revert"
	histMenuReset        = "reset"
	histMenuCopyHash     = "copy-hash"
	histMenuCopyMessage  = "copy-message"
)

type historyMenuItem struct {
	ID        string
	Label     string
	Disabled  bool
	Reason    string
	Danger    bool
	Separator bool
}

// historyMenuItems is the pure context-menu table of docs/interactions.md
// §5.3 for a selected commit. Write actions share the busy/conflict gate;
// copy actions stay available. The menu never offers stash-from-commit
// because that capability is not implemented.
func historyMenuItems(r CommitRow, m Meta, busy bool) []historyMenuItem {
	if r.Uncommitted {
		return nil
	}
	writeReason := ""
	if busy {
		writeReason = busyMenuReason(true)
	} else if m.Ops != (OpsState{}) {
		writeReason = "已有进行中的操作，请先继续或中止"
	} else if metaHasUnresolvedConflicts(m) {
		writeReason = "工作区还有未解决的冲突"
	}
	blocked := func(extra string) (bool, string) {
		if writeReason != "" {
			return true, writeReason
		}
		if extra != "" {
			return true, extra
		}
		return false, ""
	}
	items := make([]historyMenuItem, 0, 13)
	sameHead := r.Hash == m.Branch.OID
	addWrite := func(id, label, extra, reason string, danger bool) {
		disabled, why := blocked(extra)
		if reason != "" && !disabled {
			disabled, why = true, reason
		}
		items = append(items, historyMenuItem{ID: id, Label: label, Disabled: disabled, Reason: why, Danger: danger})
	}
	addWrite(histMenuCheckout, "检出此提交", "", boolReason(sameHead, "已经是当前提交"), false)
	addWrite(histMenuCreateBranch, "从此提交创建分支…", "", "", false)
	addWrite(histMenuTag, "为此提交创建标签…", "", "", false)
	items = append(items, historyMenuItem{Separator: true})
	addWrite(histMenuMerge, "合并到当前分支…", "", boolReason(m.Branch.Detached, "分离 HEAD 时无法合并到当前分支"), false)
	addWrite(histMenuRebase, "将当前分支变基到所选提交…", "", boolReason(m.Branch.Detached, "分离 HEAD 时无法变基当前分支"), false)
	addWrite(histMenuCherryPick, "拣选提交…", "", "", false)
	addWrite(histMenuRevert, "回退提交…", "", boolReason(r.IsMerge || len(r.Parents) > 1, "暂不支持直接回退合并提交"), false)
	addWrite(histMenuReset, "重置到该提交…", "", "", true)
	items = append(items, historyMenuItem{Separator: true})
	items = append(items,
		historyMenuItem{ID: histMenuCopyHash, Label: "复制哈希"},
		historyMenuItem{ID: histMenuCopyMessage, Label: "复制提交信息"},
	)
	return items
}

func boolReason(cond bool, reason string) string {
	if cond {
		return reason
	}
	return ""
}

func (a *app) buildHistoryMenu(meta *ui.Async[Meta], row CommitRow, m *ui.Menu) {
	items := historyMenuItems(row, meta.Peek(), a.busyCount.Peek() > 0)
	for _, it := range items {
		if it.Separator {
			m.Separator()
			continue
		}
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
		item.OnClick(func() { a.runHistoryMenuItem(meta, row, id) })
	}
}

func historyMenuCopyText(r CommitRow, id string) string {
	switch id {
	case histMenuCopyHash:
		return r.Hash
	case histMenuCopyMessage:
		if strings.TrimSpace(r.Body) == "" {
			return r.Subject
		}
		return r.Subject + "\n\n" + r.Body
	}
	return ""
}

func findHistoryMenuItem(items []historyMenuItem, id string) (historyMenuItem, bool) {
	for _, it := range items {
		if !it.Separator && it.ID == id {
			return it, true
		}
	}
	return historyMenuItem{}, false
}

func (a *app) runHistoryMenuItem(meta *ui.Async[Meta], row CommitRow, id string) {
	m := meta.Peek()
	// The menu was built from an earlier snapshot. Check the action against
	// the current busy/ops/conflict state before opening a dialog or writing.
	item, ok := findHistoryMenuItem(historyMenuItems(row, m, a.busyCount.Peek() > 0), id)
	if !ok || item.Disabled {
		return
	}
	switch id {
	case histMenuCopyHash, histMenuCopyMessage:
		a.copyText(historyMenuCopyText(row, id))
	case histMenuCheckout:
		a.confirmHistoryOp(m, histOpCheckout, row)
	case histMenuCreateBranch:
		a.openBranchDialogForCommit(row.Hash, row.Subject)
	case histMenuTag:
		a.openTagDialogForCommit(m, row)
	case histMenuMerge:
		a.openMergeDialogForCommit(m, row)
	case histMenuRebase:
		a.confirmHistoryOp(m, histOpRebase, row)
	case histMenuCherryPick:
		a.confirmHistoryOp(m, histOpCherryPick, row)
	case histMenuRevert:
		a.confirmHistoryOp(m, histOpRevert, row)
	case histMenuReset:
		a.openHistoryReset(m, row)
	}
}
