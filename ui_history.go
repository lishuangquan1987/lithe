package main

import (
	"fmt"
	"reflect"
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
	out := make([]Decoration, 0, 3)
	for _, d := range c.Decorations {
		if d.Kind == DecHead || d.Kind == DecOther {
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
	ui.Show(func() bool { return !meta.Get().Branch.HasHead }, func() {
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

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(6, 10), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				return "历史 · " + historyDisplayRef(meta.Get(), a.historyRef.Get(), a.historyAllBranches.Get())
			}).
				Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
			input := ui.TextInput(a.logQuery)
			input.Label("过滤提交").Placeholder("过滤提交…")
			input.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key == ui.KeyEscape && a.logQuery.Peek() != "" {
					a.logQuery.Set("")
					return true
				}
				return false
			})
			focusHistoryFilter = func(a *app) bool {
				if input.Valid() {
					input.Focus()
					return true
				}
				return false
			}
			ui.Box().Style(s.Grow(1)).Children(func() {})
			ui.Text(func() string {
				all := log.Get().Commits
				shown := rows.Get()
				if strings.TrimSpace(a.logQuery.Get()) == "" && strings.TrimSpace(a.historyAuthor.Get()) == "" {
					return fmt.Sprintf("已加载 %d", len(all))
				}
				return fmt.Sprintf("匹配 %d / 已加载 %d", len(shown), len(all))
			}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		})
		ui.Show(func() bool { return ui.IsPending(func() { log.Get() }) }, func() {
			ui.Row().Style(s.Gap(4), s.Padding(2, 10), s.Align(s.Center)).Children(func() {
				ant.Spinner()
				ui.Text("正在加载…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
		})
		ui.SplitVerticalPercent(a.historySplit, func() {
			historyList(a, meta, log, rows, t)
		}, func() {
			historyDetailPane(a, meta, log)
		}).Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
	})
}

func historyList(a *app, meta *ui.Async[Meta], log *ui.Async[LogModel], rows *ui.Memo[[]CommitRow], t *ui.Theme) {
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
		row.ContextMenu(func(m *ui.Menu) {
			busy := a.busyCount.Peek() > 0
			item := m.Item("检出此提交")
			item.Disabled(busy)
			item.OnClick(func() { a.doCheckoutCommit(meta.Peek(), r.Hash) })
			item = m.Item("从此提交创建分支…")
			item.Disabled(busy)
			item.OnClick(func() { a.openBranchDialogForCommit(r.Hash, r.Subject) })
			m.Item("复制哈希").OnClick(func() { a.copyText(r.Hash) })
			m.Item("复制提交信息").OnClick(func() { a.copyText(r.Subject + "\n\n" + r.Body) })
		})
	}
	row.Children(func() {
		width := graphWidth(log.Peek().MaxLanes)
		dark := t.Dark
		ui.Box().Style(s.Width(width), s.Height(28), s.Shrink(0)).Draw(func(p *ui.Painter, _ ui.Rect) {
			historyGraphDraw(p, r, log.Peek().MaxLanes, dark, t.Background)
		})
		decorations, more := visibleDecorations(r.Commit)
		for _, d := range decorations {
			switch d.Kind {
			case DecLocalBranch:
				if d.Current {
					ant.Tag(d.Name, ant.TagPrimary())
				} else {
					ant.Tag(d.Name, ant.TagCyan())
				}
			case DecRemoteBranch:
				ant.Tag(d.Name)
			case DecTag:
				ant.Tag(d.Name, ant.TagGold())
			default:
				ant.Tag(d.Name)
			}
		}
		if more > 0 {
			ant.Tag(fmt.Sprintf("+%d", more)).Tooltip(decorationsTooltip(r.Commit))
		}
		ui.Text(r.Subject).Style(s.FontSize(13), s.TextColor(t.Text), s.Grow(1), s.SingleLine(true)).Tooltip(r.Subject)
		if r.Uncommitted {
			ui.Text(fmt.Sprintf("%d 个文件", len(meta.Peek().Changes))).Style(
				s.FontSize(12), s.TextColor(t.TextMuted), s.Shrink(0),
			)
		}
		ui.Text(r.AuthorName).Style(s.Width(160), s.Shrink(0), s.FontSize(12), s.TextColor(t.TextMuted), s.SingleLine(true))
		ui.Text(historyRelativeTime(time.Now(), r.CommitTime)).Style(
			s.Width(110), s.Shrink(0), s.FontSize(12), s.TextColor(t.TextMuted),
		).Tooltip(r.CommitTime.In(time.Local).Format("2006-01-02 15:04"))
	})
}

func decorationsTooltip(c Commit) string {
	all, _ := visibleDecorations(Commit{Decorations: c.Decorations})
	var names []string
	for _, d := range c.Decorations {
		if d.Kind == DecHead || d.Kind == DecOther {
			continue
		}
		names = append(names, d.Name)
	}
	if len(all) == len(names) {
		return strings.Join(names, ", ")
	}
	return strings.Join(names, ", ")
}

func historyGraphDraw(p *ui.Painter, row CommitRow, maxLanes int, dark bool, background s.Color) {
	colors := graphPalette(dark)
	x := func(col int) float32 {
		if col > GraphDisplayLanes-1 {
			col = GraphDisplayLanes - 1
		}
		if col < 0 {
			col = 0
		}
		return float32(col*LaneWidth + LaneWidth/2)
	}
	line := func(x1, y1, x2, y2 float32, col int) {
		if col < 0 {
			return
		}
		p.StrokePolyline([][2]float32{{x1, y1}, {x2, y2}}, 1.5, colors[col%len(colors)])
	}
	if row.Uncommitted {
		path := &ui.Path{}
		path.Circle(x(row.Lane), 14, 4)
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
			line(x(i), 0, x(i), 28, i)
		}
	}
	for i := range row.In {
		if row.In[i].Hash == row.Hash && i != row.Lane {
			line(x(i), 0, x(row.Lane), 14, i)
		}
	}
	for _, e := range row.Edges {
		switch e.Kind {
		case EdgeNodeIn:
			if e.FromCol != row.Lane {
				line(x(e.FromCol), 0, x(e.ToCol), 14, e.FromCol)
			}
		case EdgeNodeOut:
			line(x(e.FromCol), 14, x(e.ToCol), 28, e.FromCol)
		}
	}
	c := colors[row.Lane%len(colors)]
	path := &ui.Path{}
	path.Circle(x(row.Lane), 14, 4)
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
		ui.Errored(func(err error, _ func()) { historyError(a, err) }, func() {
			ui.Loading(func() {
				ant.Skeleton(ant.SkeletonRows(8), ant.SkeletonTitle(false))
			}, func() {
				historyDetailLoaded(a, log, row, detail)
			})
		})
	})
}

type historyFileSelection struct{ Selected, Next string }

func historyDetailLoaded(a *app, log *ui.Async[LogModel], row CommitRow, detail *ui.Async[CommitDetail]) {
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
	ui.SplitPercent(a.historySplit, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8), s.Gap(6)).Children(func() {
			ui.ScrollView().Style(s.MaxHeight(140), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(row.Subject).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.Text))
					if row.Body != "" {
						ui.Text(row.Body).Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill))
					}
				})
			})
			ui.Text(fmt.Sprintf("作者 %s · %s", row.AuthorName, historyRelativeTime(time.Now(), row.AuthorTime))).
				Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(row.Hash).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(t.Text))
				ant.Button("复制哈希", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() { a.copyText(row.Hash) }))
			})
			if len(row.Parents) > 0 {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text("父提交 ").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					for _, p := range row.Parents {
						ant.Button(shortHashLabel(p), ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
							for _, cr := range log.Peek().Commits {
								if cr.Hash == p {
									a.logQuery.Set("")
									a.selectedCommit.Set(p)
									return
								}
							}
							a.notifyInfo("父提交未加载")
						}))
					}
				})
			}
			if len(row.Parents) > 1 {
				ui.Text("合并提交 · 以下差异相对第一父提交").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			}
			ui.Text(func() string { return fmt.Sprintf("变更文件 (%d)", len(detail.Get().Files)) }).
				Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Show(func() bool { return len(detail.Get().Files) == 0 }, func() {
				ant.Empty(ant.EmptyDescription("该提交没有文件变更"))
			}, func() {
				list := ui.List(func() []FileChange { return detail.Get().Files },
					func(f FileChange) string { return f.Path },
					func(f FileChange, _ ui.ListRow) {
						ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(string(f.Status)).Style(s.Font("monospace"), s.FontSize(13),
								s.TextColor(changeStatusTone(t, f.Status)))
							name := f.Path
							if f.OrigPath != "" && f.OrigPath != f.Path {
								name = f.OrigPath + " → " + f.Path
							}
							ui.Text(name).Style(s.Font("monospace"), s.FontSize(13), s.TextColor(t.Text),
								s.SingleLine(true), s.Grow(1)).Tooltip(name)
						})
					})
				list.Select(a.selectedDetFile).RowHeight(28).Label("提交变更文件")
				list.Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
				list.SelectionColor(t.SurfacePressed).SelectionTextColor(t.Text)
			})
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
