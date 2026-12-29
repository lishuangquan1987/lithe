package main

import (
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// mergeDialogState holds the Merge dialog (docs/interactions.md §8.5). The
// commit panel reuses the same History request type and loader as the History
// view; only the chosen commit and the merge options affect the write.
type mergeDialogState struct {
	open            *ui.Signal[bool]
	commitMerge     *ui.Signal[bool]
	includeMessages *ui.Signal[bool]
	noFastForward   *ui.Signal[bool]
	rebase          *ui.Signal[bool]
	detectRenames   *ui.Signal[bool]
	renameThreshold *ui.Signal[string]
	scope           *ui.Signal[string]
	showRemote      *ui.Signal[bool]
	order           *ui.Signal[string]
	author          *ui.Signal[string]
	selectedHash    *ui.Signal[string]
	selectedLabel   *ui.Signal[string]
	limit           *ui.Signal[int]
	rev             *ui.Signal[int]
	err             *ui.Signal[string]
	meta            Meta
	rr              RepoInfo
}

func newMergeDialogState() *mergeDialogState {
	return &mergeDialogState{
		open:            ui.NewSignal(false),
		commitMerge:     ui.NewSignal(true),
		includeMessages: ui.NewSignal(false),
		noFastForward:   ui.NewSignal(false),
		rebase:          ui.NewSignal(false),
		detectRenames:   ui.NewSignal(false),
		renameThreshold: ui.NewSignal("90"),
		scope:           ui.NewSignal(historyScopeAllLabel),
		showRemote:      ui.NewSignal(false),
		order:           ui.NewSignal(historyOrderDateLabel),
		author:          ui.NewSignal(""),
		selectedHash:    ui.NewSignal(""),
		selectedLabel:   ui.NewSignal(""),
		limit:           ui.NewSignal(400),
		rev:             ui.NewSignal(0),
		err:             ui.NewSignal(""),
	}
}

// mergeDialogOptions maps the visible controls to the service request and
// rejects combinations mergeArgs would reject (so the UI never builds an
// invalid command line). An empty reason means valid.
func mergeDialogOptions(commitMerge, include, noff, rebase, detect bool, threshold string) (MergeOptions, string) {
	var o MergeOptions
	o.NoCommit = !commitMerge
	o.IncludeMessages = include
	o.NoFastForward = noff
	o.Rebase = rebase
	if rebase && (!commitMerge || include || noff || detect) {
		return MergeOptions{}, "用变基代替合并时不能同时使用提交合并、被合并提交信息、禁止快进或重命名检测选项"
	}
	if include && !commitMerge {
		return MergeOptions{}, "取消立即提交时不能包含被合并提交的信息内容"
	}
	if detect {
		text := strings.TrimSpace(threshold)
		if text == "" {
			return MergeOptions{}, "请输入重命名检测阈值（1–100）"
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > 100 {
			return MergeOptions{}, "重命名检测阈值必须是 1–100 之间的整数"
		}
		o.RenameThreshold = n
	}
	return o, ""
}

func mergeDialogBlockReason(hash string, commitMerge, include, noff, rebase, detect bool, threshold string) string {
	if strings.TrimSpace(hash) == "" {
		return "请选择要合并的提交"
	}
	_, reason := mergeDialogOptions(commitMerge, include, noff, rebase, detect, threshold)
	return reason
}

func mergeScopeQuery(m Meta, scope string, showRemote bool, order string) HistoryQuery {
	q := HistoryQuery{Order: historyOrderFromConfig(mergeOrderConfig(order))}
	if scope == historyScopeAllLabel {
		q.Scope = HistoryAllBranches
		q.ShowRemote = showRemote
		return q
	}
	if scope != "" && scope != historyScopeCurrentLabel {
		q.Scope = HistoryRef
		q.Ref = scope
		return q
	}
	q.Scope = HistoryCurrentBranch
	if m.Branch.Detached || m.Branch.Name == "" {
		q.Ref = "HEAD"
	} else {
		q.Ref = m.Branch.Name
	}
	return q
}

func mergeOrderConfig(label string) string {
	if label == historyOrderAncestorLabel {
		return "ancestor"
	}
	return "date"
}

type mergeLogKey struct {
	RepoGen, Rev int
	Enabled      bool
	Query        HistoryQuery
	Limit        int
	Repo         RepoInfo
	HasHead      bool
}

func (a *app) openMergeDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	st := a.dialogs().merge
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.meta, st.rr = m, rr
	st.commitMerge.Set(true)
	st.includeMessages.Set(false)
	st.noFastForward.Set(false)
	st.rebase.Set(false)
	st.detectRenames.Set(false)
	st.renameThreshold.Set("90")
	st.scope.Set(historyScopeLabel(a.historyAllBranches.Peek(), a.historyRef.Peek()))
	st.showRemote.Set(a.historyShowRemote.Peek())
	st.order.Set(historyOrderLabel(a.historyOrder.Peek()))
	st.author.Set("")
	st.selectedHash.Set("")
	st.selectedLabel.Set("")
	st.limit.Set(400)
	st.err.Set("")
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func openMergeDialog(a *app, m Meta) { a.openMergeDialog(m) }

// openMergeDialogForCommit is the History context-menu entry: the clicked
// commit is selected up front, and the same dialog and hook handle the merge.
func (a *app) openMergeDialogForCommit(m Meta, row CommitRow) {
	if row.Hash == "" {
		return
	}
	a.openMergeDialog(m)
	st := a.dialogs().merge
	st.selectedHash.Set(row.Hash)
	label := shortHashLabel(row.Hash)
	if sub := shortSubject(row.Subject, 60); sub != "" {
		label += " · " + sub
	}
	st.selectedLabel.Set(label)
}

func (a *app) submitMergeDialog() {
	st := a.dialogs().merge
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	hash := strings.TrimSpace(st.selectedHash.Peek())
	reason := mergeDialogBlockReason(hash,
		st.commitMerge.Peek(), st.includeMessages.Peek(), st.noFastForward.Peek(),
		st.rebase.Peek(), st.detectRenames.Peek(), st.renameThreshold.Peek())
	if reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	o, _ := mergeDialogOptions(st.commitMerge.Peek(), st.includeMessages.Peek(),
		st.noFastForward.Peek(), st.rebase.Peek(), st.detectRenames.Peek(), st.renameThreshold.Peek())
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	op := "merge"
	if o.Rebase {
		op = "rebase"
	}
	a.runWriteResult(op, "合并中…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite(op, rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, writeActionName(op), err)
			return
		}
		st.open.Set(false)
		st.err.Set("")
		a.notifySuccess("已合并到当前分支")
	}, func(ctx context.Context) error {
		return a.hooks.mergeWithOptions(ctx, a.svc, rr, hash, o)
	})
}

func (a *app) mountMergeDialog() {
	st := a.dialogs().merge
	log := ui.NewAsync(
		func() mergeLogKey {
			_ = st.rev.Get()
			return mergeLogKey{
				RepoGen: a.repoGen.Get(), Rev: a.refreshRev.Get(), Enabled: st.open.Get(),
				Query:   mergeScopeQuery(st.meta, st.scope.Get(), st.showRemote.Get(), st.order.Get()),
				Limit:   st.limit.Get(),
				Repo:    a.repoInfo.Get(),
				HasHead: st.meta.Branch.HasHead,
			}
		},
		func(ctx context.Context, key mergeLogKey) (LogModel, error) {
			if !key.Enabled || key.Repo.Root == "" || !key.HasHead {
				return LogModel{}, nil
			}
			return a.hooks.loadHistory(ctx, a.runner, key.Repo, key.Query, key.Limit, key.RepoGen)
		},
	)
	t := ui.Untrack(ui.Current().Theme)
	liveReason := func() string {
		return mergeDialogBlockReason(st.selectedHash.Get(),
			st.commitMerge.Get(), st.includeMessages.Get(), st.noFastForward.Get(),
			st.rebase.Get(), st.detectRenames.Get(), st.renameThreshold.Get())
	}
	blocked := func() bool { return a.busyCount.Get() > 0 || liveReason() != "" }
	a.dialogBase(st.open, "选择一个提交合并到当前的分支", 720, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.DynamicOn(func() int { return st.rev.Get() }, func(int) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(func() string {
						name := st.meta.Branch.Name
						if name == "" {
							name = "HEAD"
						}
						return "当前分支：" + name
					}).Style(s.FontSize(13), s.TextColor(t.Text))
					scopeSel := ant.Select(st.scope, historyScopeOptions(a.historyRef.Peek()), ant.AriaLabel("合并范围"))
					scopeSel.Style(s.Width(180))
					ant.Checkbox(st.showRemote, "显示远程分支")
					orderSel := ant.Select(st.order, []string{historyOrderDateLabel, historyOrderAncestorLabel}, ant.AriaLabel("合并排序"))
					orderSel.Style(s.Width(180))
					authorInput := ui.TextInput(st.author)
					authorInput.Label("作者").Placeholder("过滤提交作者")
					authorInput.Style(s.Width(220))
				})
			})
			ui.Errored(func(err error, retry func()) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text("加载提交失败："+readableError(err)).
						Style(s.FontSize(12), s.TextColor(t.Danger), s.Grow(1))
					ant.Button("重试", ant.Primary(), ant.OnClick(func() {
						if retry != nil {
							retry()
						}
					}))
				})
			}, func() {
				ui.Loading(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ant.Spinner()
						ui.Text("正在加载提交…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
				}, func() {
					ui.Dynamic(func() {
						lm := log.Get()
						rows := filterHistoryByAuthor(lm.Commits, st.author.Get())
						if len(rows) > 0 {
							ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
								for _, c := range rows {
									c := c
									label := shortHashLabel(c.Hash)
									if c.Subject != "" {
										label += " · " + shortSubject(c.Subject, 70)
									}
									ant.Radio(st.selectedHash, c.Hash, label, ant.OnChange(func() {
										st.selectedLabel.Set(label)
									}))
								}
							})
						} else {
							ui.Text("没有匹配的提交").Style(s.FontSize(12), s.TextColor(t.TextMuted))
						}
						if lm.HasMore {
							ant.Button("加载更多", ant.OnClick(func() {
								st.limit.Set(st.limit.Peek() + 400)
							}))
						}
					})
				})
			})
			ui.Text(func() string {
				if label := st.selectedLabel.Get(); label != "" {
					return "已选择提交：" + label
				}
				return "尚未选择提交"
			}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ant.Checkbox(st.commitMerge, "立即提交合并（如果没有冲突）", ant.OnChange(func() {
				if !st.commitMerge.Peek() {
					st.includeMessages.Set(false)
					st.detectRenames.Set(false)
				}
			})).Disabled(func() bool { return a.busyCount.Get() > 0 || st.rebase.Get() })
			include := ant.Checkbox(st.includeMessages, "包括被合并提交的信息内容", ant.OnChange(func() {
				if st.includeMessages.Peek() && !st.commitMerge.Peek() {
					st.includeMessages.Set(false)
				}
			}))
			include.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.rebase.Get() || !st.commitMerge.Get()
			})
			noff := ant.Checkbox(st.noFastForward, "无论快进更新是否可以被执行都创建一个新的提交")
			noff.Disabled(func() bool { return a.busyCount.Get() > 0 || st.rebase.Get() })
			rebase := ant.Checkbox(st.rebase, "用变基代替合并（警告：请确保您还没有推送您的变更）",
				ant.OnChange(func() {
					if st.rebase.Peek() {
						st.commitMerge.Set(true)
						st.includeMessages.Set(false)
						st.noFastForward.Set(false)
						st.detectRenames.Set(false)
					}
				}))
			rebase.Disabled(func() bool { return a.busyCount.Get() > 0 || !st.commitMerge.Get() })
			ui.Show(func() bool { return st.rebase.Get() }, func() {
				ui.Text("变基模式不使用立即提交、被合并提交信息、禁止快进或重命名检测；这些冲突选项已禁用。").
					Style(s.FontSize(12), s.TextColor(t.Warning))
			})
			ui.Show(func() bool { return !st.commitMerge.Get() && !st.rebase.Get() }, func() {
				ui.Text("取消立即提交后不能使用变基；包含被合并提交信息和重命名检测已禁用并清空。").
					Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			detect := ant.Checkbox(st.detectRenames, "检测相似的重命名", ant.OnChange(func() {
				if st.detectRenames.Peek() && st.renameThreshold.Peek() == "" {
					st.renameThreshold.Set("90")
				}
			}))
			detect.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.rebase.Get() || !st.commitMerge.Get()
			})
			threshold := ui.TextInput(st.renameThreshold)
			threshold.Label("重命名阈值（百分比）").Placeholder("1–100")
			threshold.Style(s.Width(120))
			threshold.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.rebase.Get() || !st.detectRenames.Get()
			})
			ui.Text("阈值范围 1–100，默认 90%（仅在勾选“检测相似的重命名”时生效）。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Show(func() bool { return liveReason() != "" }, func() {
				ui.Text(liveReason).Style(s.FontSize(12), s.TextColor(t.Warning))
			})
			ui.Show(func() bool { return st.err.Get() != "" }, func() {
				ui.Text(func() string { return st.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
		})
	},
		modalAction{label: "取消", onClick: func() { st.open.Set(false) }},
		modalAction{label: "确定", primary: true, onClick: func() { a.submitMergeDialog() }, disabled: blocked},
	)
}
