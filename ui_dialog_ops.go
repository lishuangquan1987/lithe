package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// --- Stash ------------------------------------------------------------------

// reportDialogOpError keeps a local failure inline only while its dialog is
// still open. If the user closed the dialog (or canceled a network write)
// while the background write was in flight, a late error must not reopen it.
func (a *app) reportDialogOpError(open *ui.Signal[bool], errSignal *ui.Signal[string], action string, err error) {
	kind, _ := gitErrorKind(err)
	if errors.Is(err, context.Canceled) || kind == ErrCanceled {
		a.notifyInfo("已取消")
		return
	}
	msg := readableError(err)
	if !open.Peek() {
		a.notifyWarning(action + "失败：" + msg)
		return
	}
	errSignal.Set(msg)
	open.Set(true)
}

type stashDialogState struct {
	open             *ui.Signal[bool]
	message          *ui.Signal[string]
	stagedOnly       *ui.Signal[bool]
	keepIndex        *ui.Signal[bool]
	includeUntracked *ui.Signal[bool]
	allStash         *ui.Signal[bool]
	err              *ui.Signal[string]
	rev              *ui.Signal[int]
	meta             Meta
	rr               RepoInfo
	selectedPath     string
	stagedSupport    *ui.Signal[string] // idle | loading | ready | error
	stagedSupported  *ui.Signal[bool]
	stagedErr        *ui.Signal[string]
	supportSeq       int
}

func newStashDialogState() *stashDialogState {
	return &stashDialogState{
		open:             ui.NewSignal(false),
		message:          ui.NewSignal(""),
		stagedOnly:       ui.NewSignal(false),
		keepIndex:        ui.NewSignal(false),
		includeUntracked: ui.NewSignal(false),
		allStash:         ui.NewSignal(false),
		err:              ui.NewSignal(""),
		rev:              ui.NewSignal(0),
		stagedSupport:    ui.NewSignal("idle"),
		stagedSupported:  ui.NewSignal(true),
		stagedErr:        ui.NewSignal(""),
	}
}

// stashDialogOptions maps the four range options and the optional selected
// file to the service request. Selecting "staged / selected files" is one mode:
// with a selected work-copy file it passes that path (without --staged), so
// unstaged content in that file is stashed too; otherwise it uses --staged.
func stashDialogOptions(message string, stagedOnly, keepIndex, includeUntracked, allStash bool, selectedPath string, stagedSupported bool) (StashOptions, string) {
	message = strings.TrimSpace(message)
	if allStash && (includeUntracked || stagedOnly || keepIndex) {
		return StashOptions{}, "“所有”不能与未跟踪文件、已暂存/选中的文件或保留暂存的更改同时使用"
	}
	if keepIndex && includeUntracked {
		return StashOptions{}, "“保留暂存的更改”不能与未跟踪文件同时使用"
	}
	if stagedOnly {
		if keepIndex || includeUntracked {
			return StashOptions{}, "“已暂存文件 / 选中的文件”不能与保留暂存的更改或未跟踪文件同时使用"
		}
		if selectedPath != "" {
			return StashOptions{Message: message, Paths: []string{selectedPath}}, ""
		}
		if !stagedSupported {
			return StashOptions{}, "当前 Git 版本不支持只贮藏已暂存文件（需要 Git 2.35 或更新版本）"
		}
		return StashOptions{Message: message, StagedOnly: true}, ""
	}
	return StashOptions{
		Message: message, KeepIndex: keepIndex,
		IncludeUntracked: includeUntracked, AllStash: allStash,
	}, ""
}

func stashDialogBlockReason(changeCount int, message string, stagedOnly, keepIndex, includeUntracked, allStash bool, selectedPath string, stagedSupported bool) string {
	if changeCount == 0 {
		return "没有可贮藏的变更"
	}
	_, reason := stashDialogOptions(message, stagedOnly, keepIndex, includeUntracked, allStash, selectedPath, stagedSupported)
	return reason
}

func (a *app) openStashDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	st := a.dialogs().stash
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.meta, st.rr = m, rr
	st.message.Set("")
	st.stagedOnly.Set(false)
	st.keepIndex.Set(false)
	st.includeUntracked.Set(false)
	st.allStash.Set(false)
	st.err.Set("")
	st.selectedPath = ""
	if key := a.selectedWCFile.Peek(); key != "" {
		if change, ok := changeByKey(m.Changes, key); ok {
			st.selectedPath = change.Path
		}
	}
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
	a.refreshStashStagedSupport()
}

func openStashDialog(a *app, m Meta) { a.openStashDialog(m) }

func (a *app) refreshStashStagedSupport() {
	st := a.dialogs().stash
	st.supportSeq++
	seq := st.supportSeq
	gen := a.repoGen.Peek()
	st.stagedSupport.Set("loading")
	st.stagedErr.Set("")
	go func() {
		supported, err := a.hooks.stashStagedSupported(a.backgroundCtx, a.runner)
		a.post(func() {
			if seq != st.supportSeq || gen != a.repoGen.Peek() || !st.open.Peek() {
				return
			}
			if err != nil {
				st.stagedErr.Set(readableError(err))
				st.stagedSupport.Set("error")
				return
			}
			st.stagedSupported.Set(supported)
			st.stagedSupport.Set("ready")
		})
	}()
}

func stashStagedSupportBlockReason(st *stashDialogState) string {
	if !st.stagedOnly.Get() || st.selectedPath != "" {
		return ""
	}
	switch st.stagedSupport.Get() {
	case "idle", "loading":
		return "正在检查 Git 版本…"
	case "error":
		if msg := st.stagedErr.Get(); msg != "" {
			return "检查 Git 版本失败：" + msg
		}
		return "检查 Git 版本失败"
	}
	if !st.stagedSupported.Get() {
		return "当前 Git 版本不支持只贮藏已暂存文件（需要 Git 2.35 或更新版本）"
	}
	return ""
}

func (a *app) submitStashDialog() {
	st := a.dialogs().stash
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	if msg := stashStagedSupportBlockReason(st); msg != "" {
		st.err.Set(msg)
		st.open.Set(true)
		return
	}
	supported := st.stagedSupported.Peek()
	if reason := stashDialogBlockReason(len(st.meta.Changes), st.message.Peek(),
		st.stagedOnly.Peek(), st.keepIndex.Peek(), st.includeUntracked.Peek(), st.allStash.Peek(),
		st.selectedPath, supported); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	o, _ := stashDialogOptions(st.message.Peek(), st.stagedOnly.Peek(), st.keepIndex.Peek(),
		st.includeUntracked.Peek(), st.allStash.Peek(), st.selectedPath, supported)
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("stash", "贮藏变更中…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("stash", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "贮藏", err)
			return
		}
		st.open.Set(false)
		st.err.Set("")
		a.notifySuccess("已贮藏更改")
	}, func(ctx context.Context) error {
		return a.hooks.stashPush(ctx, a.svc, rr, o)
	})
}

func (a *app) mountStashDialog() {
	st := a.dialogs().stash
	t := ui.Untrack(ui.Current().Theme)
	selectedHint := func() string {
		if st.selectedPath == "" {
			return ""
		}
		return "当前选中文件：" + st.selectedPath + "（勾选后只贮藏该文件）"
	}
	selectedMode := func() bool {
		_ = st.rev.Get()
		return st.selectedPath != "" && st.stagedOnly.Get()
	}
	stagedUnavailable := func() bool {
		if selectedMode() {
			return false
		}
		switch st.stagedSupport.Get() {
		case "ready":
			return !st.stagedSupported.Get()
		default:
			return true
		}
	}
	reason := func() string {
		switch {
		case st.allStash.Get():
			return "已选择“所有”；取消它之后才能选择其他范围。"
		case st.keepIndex.Get():
			return "已选择“保留暂存的更改”；取消它之后才能选择其他范围。"
		case st.includeUntracked.Get():
			return "已选择“未跟踪的文件”；取消它之后才能选择其他范围。"
		case st.stagedOnly.Get():
			return "已选择“已暂存文件 / 选中的文件”；取消它之后才能选择其他范围。"
		default:
			return ""
		}
	}
	blocked := func() bool {
		_ = st.rev.Get()
		if a.busyCount.Get() > 0 {
			return true
		}
		if msg := stashStagedSupportBlockReason(st); msg != "" {
			return true
		}
		return stashDialogBlockReason(len(st.meta.Changes), st.message.Get(), st.stagedOnly.Get(),
			st.keepIndex.Get(), st.includeUntracked.Get(), st.allStash.Get(), st.selectedPath, st.stagedSupported.Get()) != ""
	}
	a.dialogBase(st.open, "是否贮藏变更？", 520, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(func() string {
				_ = st.rev.Get()
				if st.selectedPath != "" {
					return "当前选中文件：" + st.selectedPath + "。可以只贮藏该文件，或取消勾选以贮藏全部已跟踪的改动。"
				}
				return "这会贮藏你目前所有的改变并返回到一个干净的工作拷贝状态。你可以输入一条信息来描述这次暂存:"
			}).Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill))
			message := ui.TextInput(st.message)
			message.Label("贮藏消息").Placeholder("输入一条信息来描述这次暂存")
			message.Style(s.Width(s.Fill))

			clearOthers := func(self string) {
				if self == "staged" && st.stagedOnly.Peek() {
					st.keepIndex.Set(false)
					st.includeUntracked.Set(false)
					st.allStash.Set(false)
				}
				if self == "keep" && st.keepIndex.Peek() {
					st.stagedOnly.Set(false)
					st.includeUntracked.Set(false)
					st.allStash.Set(false)
				}
				if self == "untracked" && st.includeUntracked.Peek() {
					st.stagedOnly.Set(false)
					st.keepIndex.Set(false)
					st.allStash.Set(false)
				}
				if self == "all" && st.allStash.Peek() {
					st.stagedOnly.Set(false)
					st.keepIndex.Set(false)
					st.includeUntracked.Set(false)
				}
			}
			staged := ant.Checkbox(st.stagedOnly, "已暂存文件 / 选中的文件", ant.OnChange(func() { clearOthers("staged") }))
			staged.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.keepIndex.Get() || st.includeUntracked.Get() || st.allStash.Get() ||
					stagedUnavailable()
			})
			staged.Tooltip(func() string {
				if stagedUnavailable() {
					return stashStagedSupportBlockReason(st)
				}
				return ""
			})
			ui.Show(func() bool {
				_ = st.rev.Get()
				return st.selectedPath != ""
			}, func() {
				ui.Text(selectedHint).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Show(func() bool {
				_ = st.rev.Get()
				return st.selectedPath == ""
			}, func() {
				ui.Text("未选中文件时，此模式只贮藏已暂存的文件（--staged，需要 Git 2.35+）。").
					Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Show(func() bool {
				return !selectedMode() && st.stagedSupport.Get() == "loading"
			}, func() {
				ui.Text("正在检查 Git 版本…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Show(func() bool {
				return !selectedMode() && st.stagedSupport.Get() == "error"
			}, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(func() string { return "检查 Git 版本失败：" + st.stagedErr.Get() }).
						Style(s.FontSize(12), s.TextColor(t.Danger), s.Grow(1))
					ant.Button("重试", ant.OnClick(func() { a.refreshStashStagedSupport() }))
				})
			})
			ui.Show(func() bool {
				return !selectedMode() && st.stagedSupport.Get() == "ready" && !st.stagedSupported.Get()
			}, func() {
				ui.Text("当前 Git 版本不支持只贮藏已暂存文件；请升级到 Git 2.35 或更新版本。").
					Style(s.FontSize(12), s.TextColor(t.Warning))
			})
			keep := ant.Checkbox(st.keepIndex, "保留暂存的更改", ant.OnChange(func() { clearOthers("keep") }))
			keep.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.stagedOnly.Get() || st.includeUntracked.Get() || st.allStash.Get()
			})
			untracked := ant.Checkbox(st.includeUntracked, "未跟踪的文件", ant.OnChange(func() { clearOthers("untracked") }))
			untracked.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.stagedOnly.Get() || st.keepIndex.Get() || st.allStash.Get()
			})
			all := ant.Checkbox(st.allStash, "所有", ant.OnChange(func() { clearOthers("all") }))
			all.Disabled(func() bool {
				return a.busyCount.Get() > 0 || st.stagedOnly.Get() || st.keepIndex.Get() || st.includeUntracked.Get()
			})
			ui.Show(func() bool { return reason() != "" }, func() {
				ui.Text(reason).Style(s.FontSize(12), s.TextColor(t.Warning))
			})
			ui.Show(func() bool {
				_ = st.rev.Get()
				return len(st.meta.Changes) == 0
			}, func() {
				ui.Text("没有可贮藏的变更").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Show(func() bool { return st.err.Get() != "" }, func() {
				ui.Text(func() string { return st.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
		})
	},
		modalAction{label: "取消", onClick: func() { st.open.Set(false) }},
		modalAction{label: "确定", primary: true, onClick: func() { a.submitStashDialog() }, disabled: blocked},
	)
}

// --- Discard -----------------------------------------------------------------

type discardDialogRow struct {
	Path           string
	Status         ChangeStatus
	Group          ChangeGroup
	Conflict       bool
	Untracked      bool
	DisabledReason string
	Actionable     bool
	Change         Change
	checked        *ui.Signal[bool]
}

type discardDialogState struct {
	open        *ui.Signal[bool]
	tab         *ui.Signal[int]
	filter      *ui.Signal[string]
	order       *ui.Signal[string]
	rev         *ui.Signal[int]
	err         *ui.Signal[string]
	rows        []discardDialogRow
	meta        Meta
	rr          RepoInfo
	selectedKey *ui.Signal[string]
	collapsed   map[string]bool

	hunkMode        bool
	hunkReq         DiffRequest
	hunkFingerprint string
	hunkHeader      string

	resetConfirm *ui.Signal[bool]
	resetAck     *ui.Signal[bool]
	resetErr     *ui.Signal[string]
}

func newDiscardDialogState() *discardDialogState {
	return &discardDialogState{
		open:         ui.NewSignal(false),
		tab:          ui.NewSignal(0),
		filter:       ui.NewSignal(""),
		order:        ui.NewSignal("路径"),
		rev:          ui.NewSignal(0),
		err:          ui.NewSignal(""),
		resetConfirm: ui.NewSignal(false),
		resetAck:     ui.NewSignal(false),
		resetErr:     ui.NewSignal(""),
		selectedKey:  ui.NewSignal(""),
	}
}

func buildDiscardRows(changes []Change) []discardDialogRow {
	rows := make([]discardDialogRow, 0, len(changes))
	type accumulated struct {
		staged, unstaged    *Change
		untracked, conflict bool
	}
	byPath := map[string]int{}
	accs := make([]accumulated, 0, len(changes))
	for i := range changes {
		c := changes[i]
		if _, ok := byPath[c.Path]; !ok {
			byPath[c.Path] = len(accs)
			accs = append(accs, accumulated{})
		}
		a := &accs[byPath[c.Path]]
		if c.Status == '?' {
			a.untracked = true
		}
		if c.Conflict {
			a.conflict = true
		}
		if c.Group == GroupStaged {
			a.staged = &c
		} else {
			a.unstaged = &c
		}
	}
	for _, a := range accs {
		var preferred *Change
		switch {
		case a.unstaged != nil:
			preferred = a.unstaged
		case a.staged != nil:
			preferred = a.staged
		}
		if preferred == nil {
			continue
		}
		row := discardDialogRow{
			Path: preferred.Path, Status: preferred.Status, Group: preferred.Group,
			Conflict: a.conflict, Untracked: a.untracked, Change: *preferred,
			checked: ui.NewSignal(false),
		}
		switch {
		case row.Untracked:
			row.Actionable = true
		case row.Conflict:
			row.DisabledReason = "冲突文件不能直接恢复工作区；请先解决冲突或使用“重置所有”"
		case a.unstaged == nil:
			row.DisabledReason = "仅有已暂存改动；请先在“文件状态”取消暂存，或使用“重置所有”"
		default:
			row.Actionable = true
		}
		rows = append(rows, row)
	}
	return rows
}

func filterDiscardRows(rows []discardDialogRow, filter, order string) []discardDialogRow {
	filter = strings.ToLower(strings.TrimSpace(filter))
	out := make([]discardDialogRow, 0, len(rows))
	for _, r := range rows {
		if filter == "" || strings.Contains(strings.ToLower(r.Path), filter) ||
			strings.Contains(strings.ToLower(changeStatusLabel(r.Status)), filter) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if order == "状态" {
			if out[i].Status != out[j].Status {
				return out[i].Status < out[j].Status
			}
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func changeStatusLabel(status ChangeStatus) string {
	switch status {
	case '?':
		return "未跟踪"
	case 'M':
		return "已修改"
	case 'A':
		return "新增"
	case 'D':
		return "已删除"
	case 'R':
		return "重命名"
	default:
		return string([]byte{byte(status)})
	}
}

func (a *app) openDiscardDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	st := a.dialogs().discardDlg
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.meta, st.rr = m, rr
	st.tab.Set(0)
	st.filter.Set("")
	st.order.Set("路径")
	st.err.Set("")
	st.resetConfirm.Set(false)
	st.resetAck.Set(false)
	st.resetErr.Set("")
	st.hunkMode = false
	st.hunkReq = DiffRequest{}
	st.hunkFingerprint, st.hunkHeader = "", ""
	st.collapsed = map[string]bool{}
	st.rows = buildDiscardRows(m.Changes)
	selected := ""
	for _, row := range st.rows {
		if row.Actionable && row.Change.Key != "" {
			selected = row.Change.Key
			break
		}
	}
	st.selectedKey.Set(selected)
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func openDiscardDialog(a *app, m Meta) { a.openDiscardDialog(m) }

// openDiscardDialogForPaths is the working-copy context-menu entry: the
// clicked path is checked up front in the same Discard dialog.
func openDiscardDialogForPaths(a *app, rr RepoInfo, paths []string) {
	if a.busyCount.Peek() > 0 || len(paths) == 0 {
		return
	}
	st := a.dialogs().discardDlg
	m := a.dialogs().lastMeta
	if rr.Root != "" && m.Repo.Root == "" {
		m.Repo = rr
	}
	a.openDiscardDialog(m)
	if rr.Root != "" {
		st.rr = rr
	}
	want := map[string]bool{}
	for _, p := range paths {
		want[p] = true
	}
	have := map[string]bool{}
	for _, r := range st.rows {
		have[r.Path] = true
		if want[r.Path] && r.Actionable {
			r.checked.Set(true)
			st.selectedKey.Set(r.Change.Key)
		} else if want[r.Path] && r.DisabledReason != "" {
			st.err.Set(r.DisabledReason)
		}
	}
	for _, p := range paths {
		if have[p] {
			continue
		}
		row := discardDialogRow{
			Path: p, Status: 'M', Group: GroupUnstaged,
			Change:     Change{Group: GroupUnstaged, Status: 'M', Path: p, Key: "u\x00" + p},
			Actionable: true, checked: ui.NewSignal(true),
		}
		st.rows = append(st.rows, row)
		st.selectedKey.Set(row.Change.Key)
	}
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func discardDialogBlockReason(selected, untracked int) string {
	if selected == 0 {
		return "请选择要丢弃的文件"
	}
	if untracked > 0 && selected != untracked {
		return "选中的未跟踪文件需明确删除；请取消未跟踪文件后仅丢弃已跟踪文件，或单独使用“删除文件…”流程"
	}
	return ""
}

func (a *app) selectedDiscardRows() (tracked, untracked []string) {
	st := a.dialogs().discardDlg
	for _, r := range st.rows {
		if !r.checked.Peek() {
			continue
		}
		if r.DisabledReason != "" {
			continue
		}
		if r.Untracked {
			untracked = append(untracked, r.Path)
		} else {
			tracked = append(tracked, r.Path)
		}
	}
	return tracked, untracked
}

// openDiscardHunkDialog is the shared destructive confirmation for "丢弃此块":
// the Diff view's button opens the same Discard dialog, in a hunk-specific
// mode that executes ApplyHunk(HunkDiscard) only after this dialog's confirm.
func (a *app) openDiscardHunkDialog(req DiffRequest, fingerprint, header string) {
	if a.busyCount.Peek() > 0 {
		return
	}
	m := a.dialogs().lastMeta
	if m.Repo.Root == "" {
		m.Repo = a.repoInfo.Peek()
	}
	a.openDiscardDialog(m)
	st := a.dialogs().discardDlg
	st.hunkMode = true
	st.hunkReq, st.hunkFingerprint, st.hunkHeader = req, fingerprint, header
	st.err.Set("")
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func (a *app) submitDiscardDialog() {
	st := a.dialogs().discardDlg
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	if st.hunkMode {
		req, fp := st.hunkReq, st.hunkFingerprint
		if fp == "" || req.Path == "" {
			st.err.Set("所选差异块已失效，请关闭对话框并刷新后重试")
			st.open.Set(true)
			return
		}
		st.open.Set(false)
		st.hunkMode = false
		st.hunkReq = DiffRequest{}
		st.hunkFingerprint, st.hunkHeader = "", ""
		a.applyHunk(req, fp, HunkDiscard)
		return
	}
	tracked, untracked := a.selectedDiscardRows()
	if reason := discardDialogBlockReason(len(tracked)+len(untracked), len(untracked)); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	if len(untracked) > 0 {
		st.err.Set("")
		st.open.Set(false)
		confirmDeleteUntrackedDialog(a, st.rr, untracked)
		return
	}
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("discard", "丢弃改动中…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("discard", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "丢弃更改", err)
			return
		}
		st.open.Set(false)
		a.notifySuccess("已丢弃改动")
	}, func(ctx context.Context) error {
		return a.hooks.discard(ctx, a.svc, rr, tracked)
	})
}

func (a *app) openDiscardResetConfirm() {
	st := a.dialogs().discardDlg
	if a.busyCount.Peek() > 0 {
		return
	}
	if reason := discardResetBlockReason(st.meta); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	st.resetAck.Set(false)
	st.resetErr.Set("")
	st.resetConfirm.Set(true)
}

func discardResetBlockReason(m Meta) string {
	if !m.Branch.HasHead {
		return "还没有首次提交，无法重置到 HEAD"
	}
	return ""
}

func discardActiveOps(m Meta) []string {
	var ops []string
	if m.Ops.Merge {
		ops = append(ops, "merge")
	}
	if m.Ops.Rebase {
		ops = append(ops, "rebase")
	}
	if m.Ops.CherryPick {
		ops = append(ops, "cherry-pick")
	}
	if m.Ops.Revert {
		ops = append(ops, "revert")
	}
	sort.Strings(ops)
	return ops
}

func (a *app) resetAllDiscard(ctx context.Context, rr RepoInfo, ops []string) error {
	for _, op := range ops {
		if err := a.hooks.abortOp(ctx, a.svc, rr, op); err != nil {
			return fmt.Errorf("中止 %s 失败：%w", op, err)
		}
	}
	return a.hooks.resetCommit(ctx, a.svc, rr, "HEAD", "hard")
}

func (a *app) submitDiscardResetConfirm() {
	st := a.dialogs().discardDlg
	if a.busyCount.Peek() > 0 {
		st.resetConfirm.Set(true)
		return
	}
	if !st.resetAck.Peek() {
		st.resetErr.Set("请先勾选确认以继续重置所有更改")
		st.resetConfirm.Set(true)
		return
	}
	if reason := discardResetBlockReason(st.meta); reason != "" {
		st.resetErr.Set(reason)
		st.resetConfirm.Set(false)
		st.open.Set(true)
		return
	}
	st.resetErr.Set("")
	st.resetConfirm.Set(true)
	rr := st.rr
	ops := discardActiveOps(st.meta)
	label := "重置所有更改中…"
	if len(ops) > 0 {
		label = "中止操作并重置所有更改中…"
	}
	a.runWriteResult("reset", label, false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("reset", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.resetConfirm, st.resetErr, "重置所有更改", err)
			return
		}
		st.resetConfirm.Set(false)
		st.resetAck.Set(false)
		st.open.Set(false)
		a.notifySuccess("已重置所有更改")
	}, func(ctx context.Context) error {
		return a.resetAllDiscard(ctx, rr, ops)
	})
}

func (a *app) mountDiscardDialog() {
	st := a.dialogs().discardDlg
	t := ui.Untrack(ui.Current().Theme)
	selectedCounts := func() (int, int) {
		_ = st.rev.Get()
		tracked, untracked := 0, 0
		for _, r := range st.rows {
			if r.checked.Get() && r.DisabledReason == "" {
				if r.Untracked {
					untracked++
				} else {
					tracked++
				}
			}
		}
		return tracked, untracked
	}
	blocked := func() bool {
		_ = st.rev.Get()
		if a.busyCount.Get() > 0 {
			return true
		}
		if st.hunkMode {
			return st.hunkFingerprint == "" || st.hunkReq.Path == ""
		}
		tracked, untracked := selectedCounts()
		return discardDialogBlockReason(tracked+untracked, untracked) != ""
	}
	blockReason := func() string {
		if st.err.Get() != "" {
			return st.err.Get()
		}
		tracked, untracked := selectedCounts()
		return discardDialogBlockReason(tracked+untracked, untracked)
	}
	resetReason := func() string {
		_ = st.rev.Get()
		return discardResetBlockReason(st.meta)
	}
	a.dialogBase(st.open, "丢弃更改", 780, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Show(func() bool { _ = st.rev.Get(); return !st.hunkMode }, func() {
				ant.Tabs(st.tab, []ant.TabItem{
					ant.Tab("恢复文件改动"), ant.Tab("重置所有"),
				}, ant.TabsOnChange(func(int) { st.err.Set("") }))
				ui.DynamicOn(func() int { _ = st.rev.Get(); return st.tab.Get() }, func(tab int) {
					if tab == 1 {
						ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							ui.Text("点击“重置所有”来取消所有的本地变更，包括所有的文件变更和合并状态元数据。").
								Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill))
							ui.Text("这等同于将当前分支 hard reset 到 HEAD；未提交的更改会丢失且无法恢复。未跟踪文件不会被清理。").
								Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
							ui.Show(func() bool {
								_ = st.rev.Get()
								return len(discardActiveOps(st.meta)) > 0
							}, func() {
								ui.Text(func() string {
									return "当前有进行中的操作；会先真实中止它（" +
										strings.Join(discardActiveOps(st.meta), "、") +
										" --abort），再 hard reset 到 HEAD。"
								}).Style(s.FontSize(12), s.TextColor(t.Warning), s.Width(s.Fill))
							})
							ui.Show(func() bool { return resetReason() != "" }, func() {
								ui.Text(resetReason).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
							})
							ui.Show(func() bool { return st.err.Get() != "" }, func() {
								ui.Text(func() string { return st.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
							})
						})
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						filter := ui.TextInput(st.filter)
						filter.Label("过滤文件").Placeholder("过滤路径或状态")
						filter.Style(s.Width(220))
						orderSel := ant.Select(st.order, []string{"路径", "状态"}, ant.AriaLabel("丢弃文件排序"))
						orderSel.Style(s.Width(120))
						ui.Row().Style(s.Width(s.Fill), s.Height(320), s.Gap(8)).Children(func() {
							ui.ScrollView().Style(s.Width(350), s.Height(s.Fill), s.Shrink(0)).Children(func() {
								ui.Dynamic(func() {
									_ = st.rev.Get()
									visible := filterDiscardRows(st.rows, st.filter.Get(), st.order.Get())
									if len(visible) == 0 {
										ui.Text("没有匹配的更改").Style(s.FontSize(12), s.TextColor(t.TextMuted))
										return
									}
									byPath := map[string]*discardDialogRow{}
									changes := make([]Change, 0, len(visible))
									for i := range visible {
										r := &visible[i]
										byPath[r.Path] = r
										ch := r.Change
										ch.Path = r.Path
										ch.Status = r.Status
										if ch.Key == "" {
											ch.Key = "u\x00" + r.Path
										}
										changes = append(changes, ch)
									}
									treeRows := buildFileTreeRows(changes, GroupUnstaged, st.collapsed)
									ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
										for _, treeRow := range treeRows {
											wr := treeRow
											if wr.Kind == workFolder {
												marker := "▾"
												if wr.Collapsed {
													marker = "▸"
												}
												row := ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Padding(2, 0)).
													Selected(func() bool { return false })
												row.OnClick(func() {
													st.collapsed[wr.Key] = !st.collapsed[wr.Key]
													st.rev.Set(st.rev.Peek() + 1)
												})
												row.Children(func() {
													ui.Text(marker).Style(s.FontSize(12), s.TextColor(t.TextMuted))
													ui.Text(wr.Title).Style(s.FontSize(12), s.TextColor(t.Text), s.Grow(1))
												})
												continue
											}
											r := byPath[wr.Change.Path]
											if r == nil {
												continue
											}
											label := "选择 " + r.Path
											if r.Untracked {
												label = "选择未跟踪文件 " + r.Path
											}
											row := ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Padding(2, 0))
											row.OnClick(func() {
												if r.Change.Key != "" {
													st.selectedKey.Set(r.Change.Key)
												}
											})
											row.Children(func() {
												ui.Box().Style(s.Width(float32(wr.Depth) * 14)).Children(func() {})
												ant.Checkbox(r.checked, "", ant.AriaLabel(label), ant.OnChange(func() {
													st.selectedKey.Set(r.Change.Key)
												})).Disabled(func() bool {
													return a.busyCount.Get() > 0 || r.DisabledReason != ""
												})
												ui.Text(wr.Title).Style(s.Font("monospace"), s.FontSize(12),
													s.TextColor(t.Text), s.Grow(1), s.SingleLine(true)).Tooltip(r.Path)
												statusLabel := changeStatusLabel(r.Status)
												if r.Conflict {
													statusLabel += " / 冲突"
												}
												ui.Text(statusLabel).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(70))
											})
											if r.DisabledReason != "" {
												ui.Text(r.DisabledReason).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.Width(s.Fill))
											}
										}
									})
								})
							})
							ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Shrink(1)).Children(func() {
								ui.DynamicOn(func() string { return st.selectedKey.Get() }, func(key string) {
									var selected *discardDialogRow
									for i := range st.rows {
										if st.rows[i].Change.Key == key {
											selected = &st.rows[i]
											break
										}
									}
									if selected == nil {
										ant.Empty(ant.EmptyDescription("选择文件查看差异"))
										return
									}
									req, ok := wcDiffRequest(st.rr, selected.Change, st.meta.Branch)
									if !ok {
										ui.Text("该文件没有可显示的差异").Style(s.FontSize(12), s.TextColor(t.TextMuted))
										return
									}
									diffPaneReadOnly(a, req, selected.Status)
								})
							})
						})
						ui.Text("只丢弃所选文件在工作区的改动；未暂存的改动会丢失，无法恢复。未跟踪文件不会在此恢复，需明确的“删除文件…”流程。仅已暂存或冲突的文件不可直接恢复。").
							Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
						ui.Show(func() bool { return blockReason() != "" }, func() {
							ui.Text(blockReason).Style(s.FontSize(12), s.TextColor(t.Danger))
						})
					})
				})
			})
			ui.Show(func() bool { _ = st.rev.Get(); return st.hunkMode }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("将丢弃以下差异块，且无法恢复：").
						Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill))
					ui.Text(st.hunkHeader).Style(s.Font("monospace"), s.FontSize(12),
						s.TextColor(t.TextMuted), s.Width(s.Fill)).Selectable()
					ui.Text("该操作会按当前差异指纹校验；若差异已变化，Git 将拒绝执行。").
						Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
					ui.Show(func() bool { return st.err.Get() != "" }, func() {
						ui.Text(func() string { return st.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
					})
				})
			})
		})
	},
		modalAction{label: "取消", onClick: func() {
			st.resetConfirm.Set(false)
			if st.hunkMode {
				st.hunkMode = false
				st.hunkReq = DiffRequest{}
				st.hunkFingerprint, st.hunkHeader = "", ""
			}
			st.open.Set(false)
		}},
		modalAction{label: "丢弃更改", primary: true, danger: true, onClick: func() { a.submitDiscardDialog() },
			disabled: blocked, visible: func() bool {
				_ = st.rev.Get()
				return st.hunkMode || st.tab.Get() == 0
			}},
		modalAction{label: "重置所有", primary: true, danger: true, onClick: func() { a.openDiscardResetConfirm() },
			disabled: func() bool { return a.busyCount.Get() > 0 || resetReason() != "" },
			visible:  func() bool { _ = st.rev.Get(); return !st.hunkMode && st.tab.Get() == 1 }},
	)
	a.dialogBase(st.resetConfirm, "确认重置所有", 480, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text("将把当前分支 hard reset 到 HEAD，并重置暂存区与工作区。所有本地文件更改和合并状态元数据都会丢失；未跟踪文件不会删除。").
				Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill))
			ui.Show(func() bool {
				_ = st.rev.Get()
				return len(discardActiveOps(st.meta)) > 0
			}, func() {
				ui.Text(func() string {
					return "会先中止进行中的 " + strings.Join(discardActiveOps(st.meta), "、") + " 操作，再执行 hard reset。"
				}).Style(s.FontSize(12), s.TextColor(t.Warning), s.Width(s.Fill))
			})
			ant.Checkbox(st.resetAck, "我了解所有未提交的更改和合并状态将丢失")
			ui.Show(func() bool { return !st.resetAck.Get() && st.resetErr.Get() == "" }, func() {
				ui.Text("请先勾选确认以继续重置所有更改").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Show(func() bool { return st.resetErr.Get() != "" }, func() {
				ui.Text(func() string { return st.resetErr.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
		})
	},
		modalAction{label: "取消", onClick: func() { st.resetConfirm.Set(false) }},
		modalAction{label: "确认重置所有", primary: true, danger: true, onClick: func() { a.submitDiscardResetConfirm() },
			disabled: func() bool { return a.busyCount.Get() > 0 || !st.resetAck.Get() }},
	)
}
