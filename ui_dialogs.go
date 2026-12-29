package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// Dialog state lives beside app because app's fields are owned by app.go. One
// controller exists per app; everything in it is touched on the UI thread.
var dialogControllers sync.Map // *app -> *dialogController

func (a *app) dialogs() *dialogController {
	if v, ok := dialogControllers.Load(a); ok {
		return v.(*dialogController)
	}
	d := newDialogController(a)
	actual, _ := dialogControllers.LoadOrStore(a, d)
	return actual.(*dialogController)
}

type dialogController struct {
	a *app
	// lastMeta is the latest snapshot the shell applied, used by the local
	// branch-name validation and the "current HEAD" start label without
	// running git on the UI thread.
	lastMeta Meta

	branch       *branchDialogState
	discard      *confirmDialogState
	untracked    *confirmDialogState
	deleteBranch *confirmDialogState
	forceDelete  *confirmDialogState
	dropStash    *confirmDialogState

	historyCheckout   *confirmDialogState
	historyMerge      *confirmDialogState
	historyRebase     *confirmDialogState
	historyCherryPick *confirmDialogState
	historyRevert     *confirmDialogState
	reset             *resetDialogState
	tag               *tagDialogState
}

type branchDialogState struct {
	open       *ui.Signal[bool]
	name       *ui.Signal[string]
	err        *ui.Signal[string]
	startLabel *ui.Signal[string]
	start      string
	// focusName lets a validation failure put the caret back in the field.
	focusName func()
}

type confirmKind uint8

const (
	kindDiscard confirmKind = iota
	kindDeleteUntracked
	kindDeleteBranch
	kindForceDeleteBranch
	kindStashDrop
	kindHistoryCheckout
	kindHistoryMerge
	kindHistoryRebase
	kindHistoryCherryPick
	kindHistoryRevert
)

type historyOpKind uint8

const (
	histOpCheckout historyOpKind = iota
	histOpMerge
	histOpRebase
	histOpCherryPick
	histOpRevert
)

type confirmDialogState struct {
	open  *ui.Signal[bool]
	title string
	ok    string
	kind  confirmKind

	intro *ui.Signal[string]
	lines *ui.Signal[[]string]

	// Snapshot of the request, set on open and read by the confirmation
	// handler on the UI thread.
	rr    RepoInfo
	name  string
	paths []string
	stash Stash
	// rev is the commit targeted by a history context action.
	rev       string
	dangerous bool
}

func newConfirmDialogState(kind confirmKind, title, ok string) *confirmDialogState {
	return &confirmDialogState{
		open:      ui.NewSignal(false),
		title:     title,
		ok:        ok,
		kind:      kind,
		intro:     ui.NewSignal(""),
		lines:     ui.NewSignalFunc([]string(nil), slices.Equal),
		dangerous: true,
	}
}

func newHistoryConfirmState(kind confirmKind, title, ok string) *confirmDialogState {
	st := newConfirmDialogState(kind, title, ok)
	st.dangerous = false
	return st
}

func newDialogController(a *app) *dialogController {
	return &dialogController{
		a: a,
		branch: &branchDialogState{
			open:       ui.NewSignal(false),
			name:       ui.NewSignal(""),
			err:        ui.NewSignal(""),
			startLabel: ui.NewSignal(""),
		},
		discard:      newConfirmDialogState(kindDiscard, "丢弃改动", "丢弃"),
		untracked:    newConfirmDialogState(kindDeleteUntracked, "删除文件", "删除"),
		deleteBranch: newConfirmDialogState(kindDeleteBranch, "删除分支", "删除"),
		forceDelete:  newConfirmDialogState(kindForceDeleteBranch, "强制删除分支", "强制删除"),
		dropStash:    newConfirmDialogState(kindStashDrop, "删除贮藏", "删除"),

		historyCheckout:   newHistoryConfirmState(kindHistoryCheckout, "检出此提交", "检出"),
		historyMerge:      newHistoryConfirmState(kindHistoryMerge, "合并到当前分支", "合并"),
		historyRebase:     newHistoryConfirmState(kindHistoryRebase, "将当前分支变基到所选提交", "变基"),
		historyCherryPick: newHistoryConfirmState(kindHistoryCherryPick, "拣选提交", "拣选"),
		historyRevert:     newHistoryConfirmState(kindHistoryRevert, "回退提交", "回退"),
		reset: &resetDialogState{
			open: ui.NewSignal(false),
			mode: ui.NewSignal("mixed"),
			ack:  ui.NewSignal(false),
		},
		tag: &tagDialogState{
			open:    ui.NewSignal(false),
			name:    ui.NewSignal(""),
			message: ui.NewSignal(""),
			err:     ui.NewSignal(""),
		},
	}
}

// noteMeta records the latest snapshot the shell has applied. workspaceLoaded
// calls it inside a Watch apply; it never runs git itself.
func (d *dialogController) noteMeta(m Meta) {
	d.lastMeta = m
}

// --- create branch -----------------------------------------------------------

// openCreateBranchDialog is the hook the shell and sidebar call. start is ""
// for the current HEAD, or a branch/tag/remote name.
func openCreateBranchDialog(a *app, start string) {
	d := a.dialogs()
	m := d.lastMeta
	if m.Repo.Root == "" {
		m = Meta{Repo: a.repoInfo.Peek(), Branch: a.dialogs().lastMeta.Branch}
	}
	d.openBranch(start, branchDialogStartLabel(m, start))
}

func (d *dialogController) openBranch(start, label string) {
	b := d.branch
	b.start = start
	b.startLabel.Set(label)
	b.name.Set("")
	b.err.Set("")
	b.open.Set(true)
}

// branchDialogStartLabel is the read-only "起点" text of the create-branch
// dialog.
func branchDialogStartLabel(m Meta, start string) string {
	if start != "" {
		return start
	}
	name := m.Branch.Name
	if m.Branch.Detached || name == "" {
		name = "HEAD"
	}
	short := m.Branch.ShortOID
	if short == "" {
		short = "—"
	}
	return fmt.Sprintf("当前 HEAD · %s (%s)", name, short)
}

// shortSubject limits a commit subject to max runes, including the ellipsis.
func shortSubject(subject string, max int) string {
	subject = strings.TrimSpace(subject)
	runes := []rune(subject)
	if max <= 0 || len(runes) <= max {
		return subject
	}
	if max == 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

// openBranchFromCommit is the history view's "从此提交创建分支…" entry: it
// keeps the commit hash as the git start and shows its short hash and subject.
func openBranchFromCommit(a *app, hash, subject string) {
	d := a.dialogs()
	label := "提交 " + shortHashLabel(hash)
	if s := shortSubject(subject, 40); s != "" {
		label += " · " + s
	}
	d.openBranch(hash, label)
}

// openBranchDialogForCommit is the method form for views that have an app.
func (a *app) openBranchDialogForCommit(hash, subject string) {
	openBranchFromCommit(a, hash, subject)
}

func shortHashLabel(hash string) string {
	hash = strings.TrimSpace(hash)
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// branchDialogNameError is the local validation of docs/interactions.md §8.1.
// It runs on the UI thread and never runs git.
func branchDialogNameError(name string, m Meta) string {
	if msg := branchNameError(name); msg != "" {
		return msg
	}
	for _, ref := range m.Refs {
		if ref.Kind != RefLocalBranch {
			continue
		}
		full := strings.TrimPrefix(ref.FullName, "refs/heads/")
		if ref.Name == name || full == name {
			return "本地分支已存在"
		}
	}
	return ""
}

// submitCreateBranch validates the field and runs the write. A local
// validation failure keeps the modal open; a service failure also keeps the
// name so the user can correct it after closing the error dialog.
func (a *app) submitCreateBranch() {
	d := a.dialogs()
	b := d.branch
	if a.busyCount.Peek() > 0 {
		b.open.Set(true)
		return
	}
	name := strings.TrimSpace(b.name.Peek())
	m := d.lastMeta
	if msg := branchDialogNameError(name, m); msg != "" {
		b.err.Set(msg)
		b.open.Set(true)
		if b.focusName != nil {
			b.focusName()
		}
		return
	}
	b.err.Set("")
	// The Modal's OK handler already closed open; keep it open while the
	// write runs so the confirm button is visibly disabled and input stays.
	b.open.Set(true)

	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	start := b.start
	a.runWrite("create-branch", "创建分支中…", false, func() {
		b.name.Set("")
		b.err.Set("")
		b.start = ""
		b.startLabel.Set("")
		b.open.Set(false)
		a.notifySuccess("已创建分支 " + name)
	}, func(ctx context.Context) error {
		return a.svc.CreateBranch(ctx, rr, name, start)
	})
}

func (a *app) resetBranchDialog() {
	b := a.dialogs().branch
	b.name.Set("")
	b.err.Set("")
	b.start = ""
	b.startLabel.Set("")
}

// dialogWidthUnits converts a DIP width to ant.ModalWidth's theme units. The
// compact density has Spacing 3, so 110 units would not be 440 DIP.
func dialogWidthUnits(dip float32) float32 {
	t := ui.Untrack(ui.Current().Theme)
	spacing := t.Spacing
	if spacing <= 0 {
		spacing = 4
	}
	return dip / spacing
}

func (a *app) mountBranchDialog() {
	b := a.dialogs().branch
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(b.open.Get, func(now, was bool) {
		if !now && was {
			a.resetBranchDialog()
		}
	})
	a.dialogBase(b.open, "创建分支", 440, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text("分支名称").Style(s.FontSize(13), s.TextColor(t.Text))
			// ant.TextInput's outer frame is not focusable and the library
			// does not expose its inner field; use MyGo's primitive field for
			// the one field that must autofocus and keep the caret on an error.
			input := ui.TextInput(b.name).OnSubmit(func() { a.submitCreateBranch() })
			input.Label("分支名称").Placeholder("例如 feature/login").Style(s.Width(s.Fill))
			input.AutoFocus()
			b.focusName = func() { input.Focus() }
			ui.Show(func() bool { return b.err.Get() != "" }, func() {
				ui.Text(func() string { return b.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
			ui.Text(func() string { return "起点：" + b.startLabel.Get() }).
				Style(s.FontSize(12), s.TextColor(t.TextMuted))
		})
	},
		modalAction{label: "取消", onClick: func() { b.open.Set(false) }},
		modalAction{label: "创建", primary: true, onClick: func() { a.submitCreateBranch() },
			disabled: func() bool { return a.busyCount.Get() > 0 }},
	)
}

// --- confirmations ------------------------------------------------------------

func (a *app) mountConfirmDialog(st *confirmDialogState) {
	t := ui.Untrack(ui.Current().Theme)
	a.dialogBase(st.open, st.title, 440, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(func() string { return st.intro.Get() }).Style(s.FontSize(13), s.TextColor(t.Text))
			ui.Show(func() bool { return len(st.lines.Get()) > 0 }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(0, 4)).Children(func() {
					ui.For(st.lines, func(line string) string { return line }, func(line string) {
						ui.Text(line).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(t.Text))
					})
				})
			})
		})
	},
		modalAction{label: "取消", autoFocus: true, onClick: func() { st.open.Set(false) }},
		modalAction{label: st.ok, primary: true, danger: st.dangerous, onClick: func() { a.acceptConfirm(st) },
			disabled: func() bool { return a.busyCount.Get() > 0 }},
	)
}

// modalAction is one footer button of dialogBase. ant.Modal has no option to
// disable its built-in footer buttons, so the confirmations (and the create
// branch dialog, which must disable its confirm while writing) use the
// underlying MyGo DialogBase with ant buttons, where Disabled is available.
type modalAction struct {
	label     string
	primary   bool
	danger    bool
	disabled  func() bool
	onClick   func()
	autoFocus bool
}

func (a *app) dialogBase(open *ui.Signal[bool], title string, widthDIP float32, body func(), actions ...modalAction) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(
			s.Background(s.RGBA(0, 0, 0, 0.45)),
			s.Padding(t.Space(6)),
			s.Align(s.Center), s.Justify(s.Center),
		)
		panel.Style(
			s.Width(widthDIP), s.MaxWidth(s.Percent(96)),
			s.MaxHeight(func() float32 { return c.Size().Get().Height * 0.7 }),
			s.Shrink(1), s.Background(t.Surface), s.Radius(t.Radius),
			s.Padding(t.Space(5)), s.Gap(t.Space(3)),
		)
		panel.Children(func() {
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text), s.Width(s.Fill))
			scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Shrink(1))
			scroll.Children(body)
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(t.Space(2))).Children(func() {
				for _, act := range actions {
					opts := []ant.ControlOption{ant.OnClick(act.onClick)}
					if act.primary {
						opts = append(opts, ant.Primary())
					}
					if act.danger {
						opts = append(opts, ant.Danger())
					}
					btn := ant.Button(act.label, opts...)
					if act.disabled != nil {
						btn.Disabled(act.disabled)
					}
					if act.autoFocus {
						btn.AutoFocus()
					}
				}
			})
		})
	})
}

// acceptConfirm runs the confirmed destructive write. The dialog stays open
// while the write runs (its confirm button disabled by busyCount) and closes
// on success; any error closes the dialog and goes to runWrite's error dialog.
func (a *app) acceptConfirm(st *confirmDialogState) {
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	st.open.Set(true)
	rr := st.rr
	switch st.kind {
	case kindDiscard:
		paths := append([]string(nil), st.paths...)
		a.runWrite("discard", "丢弃改动中…", false, func() {
			st.open.Set(false)
			st.paths = nil
			a.notifySuccess("已丢弃改动")
		}, func(ctx context.Context) error {
			err := a.svc.Discard(ctx, rr, paths)
			if err != nil {
				a.post(func() { st.open.Set(false) })
			}
			return err
		})
	case kindDeleteUntracked:
		paths := append([]string(nil), st.paths...)
		a.runWrite("delete-untracked", "删除中…", false, func() {
			st.open.Set(false)
			st.paths = nil
			a.notifySuccess("已删除文件")
		}, func(ctx context.Context) error {
			err := a.svc.DeleteUntracked(ctx, rr, paths)
			if err != nil {
				a.post(func() { st.open.Set(false) })
			}
			return err
		})
	case kindDeleteBranch:
		a.deleteBranchWrite(st, false)
	case kindForceDeleteBranch:
		a.deleteBranchWrite(st, true)
	case kindStashDrop:
		selector := st.stash.Selector
		a.runWrite("stash-drop", "正在删除贮藏…", false, func() {
			st.open.Set(false)
			st.stash = Stash{}
			a.notifySuccess("已删除贮藏 " + selector)
		}, func(ctx context.Context) error {
			err := a.svc.StashDrop(ctx, rr, selector)
			if err != nil {
				a.post(func() { st.open.Set(false) })
			}
			return err
		})
	case kindHistoryCheckout:
		rev := st.rev
		a.historyConfirmWrite(st, "checkout", "检出中…", "已检出提交 "+shortHashLabel(rev),
			func(ctx context.Context, rr RepoInfo, rev string) error {
				return a.svc.CheckoutCommit(ctx, rr, rev)
			})
	case kindHistoryMerge:
		rev := st.rev
		a.historyConfirmWrite(st, "merge", "合并中…", "已合并 "+shortHashLabel(rev),
			func(ctx context.Context, rr RepoInfo, rev string) error {
				return a.svc.Merge(ctx, rr, rev, MergeOptions{})
			})
	case kindHistoryRebase:
		rev := st.rev
		a.historyConfirmWrite(st, "rebase", "变基中…", "已变基到 "+shortHashLabel(rev),
			func(ctx context.Context, rr RepoInfo, rev string) error {
				return a.svc.Rebase(ctx, rr, rev)
			})
	case kindHistoryCherryPick:
		rev := st.rev
		a.historyConfirmWrite(st, "cherry-pick", "拣选中…", "已拣选 "+shortHashLabel(rev),
			func(ctx context.Context, rr RepoInfo, rev string) error {
				return a.svc.CherryPick(ctx, rr, rev)
			})
	case kindHistoryRevert:
		rev := st.rev
		a.historyConfirmWrite(st, "revert", "回退中…", "已回退 "+shortHashLabel(rev),
			func(ctx context.Context, rr RepoInfo, rev string) error {
				return a.svc.Revert(ctx, rr, rev)
			})
	}
}

// historyConfirmWrite is the one runWrite wrapper of the history context
// actions. The dialog stays open while the write runs and closes when the
// service returns (success or failure); runWrite performs the single refresh
// and reports the error.
func (a *app) historyConfirmWrite(st *confirmDialogState, op, label, success string,
	fn func(context.Context, RepoInfo, string) error) {
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	rev, rr := st.rev, st.rr
	st.open.Set(true)
	a.runWrite(op, label, false, func() {
		st.open.Set(false)
		st.rev = ""
		st.intro.Set("")
		st.lines.Set(nil)
		a.notifySuccess(success)
	}, func(ctx context.Context) error {
		if err := fn(ctx, rr, rev); err != nil {
			a.post(func() { st.open.Set(false) })
			return err
		}
		return nil
	})
}

// confirmHistoryOp opens the minimal, real confirmation for a commit action.
// Task 9 replaces the merge/option surface with the full SourceTree dialogs;
// this entry already runs the corresponding task-5 service method.
func (a *app) confirmHistoryOp(m Meta, kind historyOpKind, row CommitRow) {
	if a.busyCount.Peek() > 0 || row.Hash == "" {
		return
	}
	d := a.dialogs()
	var st *confirmDialogState
	switch kind {
	case histOpCheckout:
		st = d.historyCheckout
	case histOpMerge:
		st = d.historyMerge
	case histOpRebase:
		st = d.historyRebase
	case histOpCherryPick:
		st = d.historyCherryPick
	case histOpRevert:
		st = d.historyRevert
	default:
		return
	}
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.rr = rr
	st.rev = row.Hash
	st.name = ""
	st.paths = nil
	st.intro.Set(historyOpIntro(m, kind, row))
	st.lines.Set([]string{shortHashLabel(row.Hash) + " " + row.Subject})
	st.open.Set(true)
}

func historyOpIntro(m Meta, kind historyOpKind, row CommitRow) string {
	branch := m.Branch.Name
	if branch == "" {
		branch = "HEAD"
	}
	short := shortHashLabel(row.Hash)
	switch kind {
	case histOpCheckout:
		return "检出提交 " + short + " 会进入分离 HEAD 状态；若工作区改动会被覆盖，Git 将拒绝检出。"
	case histOpMerge:
		return "将提交 " + short + " 合并到当前分支 " + branch + "。"
	case histOpRebase:
		return "将当前分支 " + branch + " 变基到提交 " + short + "。"
	case histOpCherryPick:
		return "将提交 " + short + " 的改动拣选到当前分支 " + branch + "。"
	case histOpRevert:
		return "将为提交 " + short + " 生成一个反向提交。"
	default:
		return ""
	}
}

// deleteBranchWrite runs `git branch -d` (or -D) through runWrite. The
// ordinary failure ErrBranchUnmerged is a workflow outcome, not an error: the
// wrapper returns nil for it and the success callback opens the second
// confirmation modal. The service's ErrBranchUnmerged carries no UI-parsed
// stderr; all the decision uses is the classified kind.
func (a *app) deleteBranchWrite(st *confirmDialogState, force bool) {
	name, rr := st.name, st.rr
	label := "删除分支中…"
	if !force {
		var unmerged atomic.Bool
		a.runWrite("delete-branch", label, false, func() {
			st.open.Set(false)
			if unmerged.Load() {
				a.openForceDeleteBranch(rr, name)
				return
			}
			a.notifySuccess("已删除分支 " + name)
		}, func(ctx context.Context) error {
			err := a.svc.DeleteBranch(ctx, rr, name, false)
			if err == nil {
				return nil
			}
			if kind, _ := gitErrorKind(err); kind == ErrBranchUnmerged {
				unmerged.Store(true)
				return nil
			}
			a.post(func() { st.open.Set(false) })
			return err
		})
		return
	}
	a.runWrite("delete-branch", label, false, func() {
		st.open.Set(false)
		a.notifySuccess("已删除分支 " + name)
	}, func(ctx context.Context) error {
		err := a.svc.DeleteBranch(ctx, rr, name, true)
		if err != nil {
			a.post(func() { st.open.Set(false) })
		}
		return err
	})
}

func confirmDeleteBranchDialog(a *app, name string) {
	if a.busyCount.Peek() > 0 || strings.TrimSpace(name) == "" {
		return
	}
	d := a.dialogs()
	rr := d.lastMeta.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st := d.deleteBranch
	st.rr = rr
	st.name = name
	st.paths = nil
	st.intro.Set("确定删除分支 " + name + "？")
	st.lines.Set(nil)
	st.open.Set(true)
}

func (a *app) openForceDeleteBranch(rr RepoInfo, name string) {
	d := a.dialogs()
	st := d.forceDelete
	st.rr = rr
	st.name = name
	st.paths = nil
	st.intro.Set("分支 " + name + " 尚未合并到当前分支。强制删除后，它独有的提交将不再被任何分支引用（只能通过 reflog 找回，且不保证永久保留）。")
	st.lines.Set(nil)
	st.open.Set(true)
}

func confirmDiscardDialog(a *app, rr RepoInfo, paths []string) {
	if len(paths) == 0 {
		return
	}
	d := a.dialogs()
	st := d.discard
	st.rr = rr
	st.name = ""
	st.paths = append([]string(nil), paths...)
	st.intro.Set("将丢弃以下文件中尚未暂存的内容，且无法恢复：")
	st.lines.Set(confirmListLines(paths))
	st.open.Set(true)
}

func confirmDeleteUntrackedDialog(a *app, rr RepoInfo, paths []string) {
	if len(paths) == 0 {
		return
	}
	d := a.dialogs()
	st := d.untracked
	st.rr = rr
	st.name = ""
	st.paths = append([]string(nil), paths...)
	st.intro.Set("以下未跟踪文件将被永久删除，且无法恢复：")
	st.lines.Set(confirmListLines(paths))
	st.open.Set(true)
}

func confirmDropStashDialog(a *app, st Stash) {
	if a.busyCount.Peek() > 0 || st.Selector == "" {
		return
	}
	d := a.dialogs()
	rr := d.lastMeta.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	state := d.dropStash
	state.rr = rr
	state.stash = st
	state.intro.Set("确定删除贮藏 " + st.Selector + "？该贮藏将从列表中移除且无法恢复。")
	if strings.TrimSpace(st.Message) == "" {
		state.lines.Set(nil)
	} else {
		state.lines.Set([]string{st.Message})
	}
	state.open.Set(true)
}

// --- history reset and tag dialogs -------------------------------------------

type resetDialogState struct {
	open    *ui.Signal[bool]
	mode    *ui.Signal[string]
	ack     *ui.Signal[bool]
	rr      RepoInfo
	rev     string
	subject string
	branch  string
}

func (a *app) openHistoryReset(m Meta, row CommitRow) {
	if a.busyCount.Peek() > 0 || row.Hash == "" {
		return
	}
	st := a.dialogs().reset
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.rr = rr
	st.rev = row.Hash
	st.subject = row.Subject
	st.branch = m.Branch.Name
	if st.branch == "" {
		st.branch = "HEAD"
	}
	st.mode.Set("mixed")
	st.ack.Set(false)
	st.open.Set(true)
}

func (a *app) mountHistoryResetDialog() {
	st := a.dialogs().reset
	t := ui.Untrack(ui.Current().Theme)
	a.dialogBase(st.open, "重置到该提交", 480, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(func() string {
				return "将当前分支 " + st.branch + " 重置到提交 " + shortHashLabel(st.rev)
			}).Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill))
			ui.Text(func() string { return st.subject }).
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ant.RadioGroup(func() {
				ant.Radio(st.mode, "soft", "Soft")
				ant.Radio(st.mode, "mixed", "Mixed")
				ant.Radio(st.mode, "hard", "Hard")
			})
			ui.Text(func() string {
				switch st.mode.Get() {
				case "soft":
					return "Soft：只移动当前分支的 HEAD，暂存区和工作区保持不变。"
				case "hard":
					return "Hard：移动 HEAD，重置暂存区和工作区；未提交的更改会丢失且无法恢复。"
				default:
					return "Mixed：移动 HEAD 并重置暂存区，工作区改动保留。"
				}
			}).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ui.Show(func() bool { return st.mode.Get() == "hard" }, func() {
				alert := ant.Alert("Hard 会丢弃未提交的更改，且无法恢复。", ant.AlertType(ant.StatusWarning),
					ant.AlertShowIcon(true))
				alert.Style(s.Shrink(0))
				ant.Checkbox(st.ack, "我了解 Hard 会丢失未提交的更改")
			})
		})
	},
		modalAction{label: "取消", autoFocus: true, onClick: func() { st.open.Set(false) }},
		modalAction{label: "重置", primary: true, danger: true, onClick: func() { a.acceptHistoryReset() },
			disabled: func() bool {
				return a.busyCount.Get() > 0 || (st.mode.Get() == "hard" && !st.ack.Get())
			}},
	)
}

func (a *app) acceptHistoryReset() {
	st := a.dialogs().reset
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	mode := st.mode.Peek()
	if mode != "soft" && mode != "mixed" && mode != "hard" {
		return
	}
	if mode == "hard" && !st.ack.Peek() {
		st.open.Set(true)
		return
	}
	rev, rr := st.rev, st.rr
	st.open.Set(true)
	a.runWrite("reset", "重置中…", false, func() {
		st.open.Set(false)
		st.ack.Set(false)
		a.notifySuccess("已重置到 " + shortHashLabel(rev))
	}, func(ctx context.Context) error {
		if err := a.hooks.resetCommit(ctx, a.svc, rr, rev, mode); err != nil {
			a.post(func() { st.open.Set(false) })
			return err
		}
		return nil
	})
}

type tagDialogState struct {
	open      *ui.Signal[bool]
	name      *ui.Signal[string]
	message   *ui.Signal[string]
	err       *ui.Signal[string]
	rr        RepoInfo
	rev       string
	label     string
	meta      Meta
	focusName func()
}

func tagDialogNameError(name string, m Meta) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "请输入标签名称"
	}
	if msg := tagNameError(name); msg != "" {
		return msg
	}
	for _, ref := range m.Refs {
		if ref.Kind == RefTag && ref.Name == name {
			return "标签已存在"
		}
	}
	return ""
}

func (a *app) openTagDialogForCommit(m Meta, row CommitRow) {
	if a.busyCount.Peek() > 0 || row.Hash == "" {
		return
	}
	d := a.dialogs()
	st := d.tag
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.rr = rr
	st.rev = row.Hash
	st.meta = m
	st.label = "提交 " + shortHashLabel(row.Hash)
	if sub := shortSubject(row.Subject, 40); sub != "" {
		st.label += " · " + sub
	}
	st.name.Set("")
	st.message.Set("")
	st.err.Set("")
	st.open.Set(true)
}

func (a *app) mountTagDialog() {
	st := a.dialogs().tag
	t := ui.Untrack(ui.Current().Theme)
	a.dialogBase(st.open, "标签", 440, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(func() string { return "目标：" + st.label }).
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ui.Text("标签名称").Style(s.FontSize(13), s.TextColor(t.Text))
			name := ui.TextInput(st.name).OnSubmit(func() { a.submitTagDialog() })
			name.Label("标签名称").Placeholder("例如 v1.0.0").Style(s.Width(s.Fill))
			name.AutoFocus()
			st.focusName = func() { name.Focus() }
			ui.Show(func() bool { return st.err.Get() != "" }, func() {
				ui.Text(func() string { return st.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
			ui.Text("标签说明（留空为轻量标签）").Style(s.FontSize(13), s.TextColor(t.Text))
			area := ui.TextArea(st.message)
			area.Label("标签说明（留空为轻量标签）")
			area.Placeholder("附注标签的说明")
			area.Style(s.Width(s.Fill))
		})
	},
		modalAction{label: "取消", onClick: func() {
			st.open.Set(false)
			st.name.Set("")
			st.message.Set("")
			st.err.Set("")
		}},
		modalAction{label: "添加标签", primary: true, onClick: func() { a.submitTagDialog() },
			disabled: func() bool {
				return a.busyCount.Get() > 0 || strings.TrimSpace(st.name.Get()) == ""
			}},
	)
}

func (a *app) submitTagDialog() {
	st := a.dialogs().tag
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	name := strings.TrimSpace(st.name.Peek())
	if msg := tagDialogNameError(name, st.meta); msg != "" {
		st.err.Set(msg)
		st.open.Set(true)
		if st.focusName != nil {
			st.focusName()
		}
		return
	}
	st.err.Set("")
	st.open.Set(true)
	message := strings.TrimSpace(st.message.Peek())
	opts := TagOptions{Name: name, Target: st.rev, Message: message, Lightweight: message == ""}
	rr := st.rr
	a.runWrite("tag", "正在创建标签…", false, func() {
		st.open.Set(false)
		st.name.Set("")
		st.message.Set("")
		st.err.Set("")
		a.notifySuccess("已创建标签 " + name)
	}, func(ctx context.Context) error {
		return a.hooks.createTag(ctx, a.svc, rr, opts)
	})
}

// --- error details modal ------------------------------------------------------

func (a *app) mountErrorDialog() {
	ui.DynamicOn(func() dialogSpec { return a.errorDialog.Get() }, func(spec dialogSpec) {
		if spec.Title == "" {
			return
		}
		t := ui.Untrack(ui.Current().Theme)
		ant.Modal(a.errorDialogOpen, spec.Title, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				if spec.Summary != "" {
					ui.Text(spec.Summary).Style(s.FontSize(13), s.TextColor(t.Text))
				}
				if spec.Next != "" {
					ui.Text(spec.Next).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				}
				if spec.Raw != "" {
					lineHeight := t.FontSize * 1.5
					lines := strings.Count(spec.Raw, "\n") + 1
					if lines > 10 {
						lines = 10
					}
					if lines < 1 {
						lines = 1
					}
					raw := ui.ScrollView().Style(
						s.Width(s.Fill), s.Height(float32(lines)*lineHeight+t.Space(2)),
						s.Background(t.Background), s.Radius(t.Radius), s.Padding(t.Space(1)),
					)
					raw.Children(func() {
						ui.Text(spec.Raw).Style(
							s.Font("monospace"), s.FontSize(12), s.TextColor(t.Text), s.Width(s.Fill),
						).Selectable()
					})
				}
			})
		},
			ant.ModalWidth(dialogWidthUnits(560)),
			ant.ModalOkText("复制详情"),
			ant.ModalCancelText("关闭"),
			ant.ModalOnOk(func() { a.copyErrorDetails() }),
		)
	})
}

func (a *app) copyErrorDetails() {
	spec := a.errorDialog.Peek()
	if spec.Title == "" {
		return
	}
	text := dialogDetailText(spec)
	if a.ctx != nil {
		a.ctx.WriteClipboard(text)
	}
	a.lastNotice.Set("已复制")
	ctx := a.ctx
	a.post(func() {
		if ctx == nil || a.ctx == nil {
			return
		}
		ant.Message("已复制", ant.MessageType(ant.StatusSuccess), ant.MessageDuration(2*time.Second))
	})
	// ModalOnOk sets open false before calling us: put it back so copying
	// keeps the details on screen and "关闭" stays the only way out.
	a.errorDialogOpen.Set(true)
}

// --- shortcuts and wiring ----------------------------------------------------

// focusHistoryFilter is installed by the history view so Ctrl/Cmd+F can put
// the caret in its filter field. Nil until that view is built.
var focusHistoryFilter func(a *app) bool

func (a *app) registerShortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyR, func() {
		if a.repoPath.Peek() != "" {
			a.refreshNow()
		}
	})
	ui.Shortcut(0, ui.KeyF5, func() {
		if a.repoPath.Peek() != "" {
			a.refreshNow()
		}
	})
	ui.Shortcut(ui.Cmd, ui.Key1, func() {
		if a.repoPath.Peek() == "" {
			return
		}
		a.sidebarPick.Set("working")
	})
	ui.Shortcut(ui.Cmd, ui.Key2, func() {
		if a.repoPath.Peek() == "" {
			return
		}
		a.openHistoryWorkspace()
	})
	ui.Shortcut(ui.Cmd, ui.Key3, func() {
		if a.repoPath.Peek() == "" {
			return
		}
		a.sidebarPick.Set("search")
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if a.repoPath.Peek() == "" {
			return
		}
		pick := a.sidebarPick.Peek()
		if pick == "" || pick == "working" {
			return
		}
		if focusHistoryFilter != nil {
			focusHistoryFilter(a)
		}
	})
}

func (a *app) mountDialogs() {
	a.mountErrorDialog()
	a.mountBranchDialog()
	d := a.dialogs()
	a.mountConfirmDialog(d.discard)
	a.mountConfirmDialog(d.untracked)
	a.mountConfirmDialog(d.deleteBranch)
	a.mountConfirmDialog(d.forceDelete)
	a.mountConfirmDialog(d.dropStash)
	a.mountConfirmDialog(d.historyCheckout)
	a.mountConfirmDialog(d.historyMerge)
	a.mountConfirmDialog(d.historyRebase)
	a.mountConfirmDialog(d.historyCherryPick)
	a.mountConfirmDialog(d.historyRevert)
	a.mountHistoryResetDialog()
	a.mountTagDialog()
}

func init() {
	// The sidebar and workcopy files declare these hook variables; this file
	// supplies the implementations task 20 owns.
	openBranchDialog = openCreateBranchDialog
	confirmDeleteBranch = confirmDeleteBranchDialog
	confirmDiscardChanges = confirmDiscardDialog
	confirmDeleteUntracked = confirmDeleteUntrackedDialog
	confirmStashDrop = confirmDropStashDialog

	// The diff pane's two local file actions. The platform-specific files
	// keep the command shape out of UI handlers; tests may still replace the
	// hook variables after init.
	openPathFunc = platformOpenPath
	revealPathFunc = platformRevealPath
}
