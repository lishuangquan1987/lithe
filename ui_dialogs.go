package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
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

	branch    *branchDialogState
	untracked *confirmDialogState
	dropStash *confirmDialogState

	historyCheckout   *confirmDialogState
	historyRebase     *confirmDialogState
	historyCherryPick *confirmDialogState
	historyRevert     *confirmDialogState
	reset             *resetDialogState
	tag               *tagDialogState

	pull       *pullDialogState
	push       *pushDialogState
	fetch      *fetchDialogState
	merge      *mergeDialogState
	stash      *stashDialogState
	discardDlg *discardDialogState
	remote     *remoteManagerState
	settings   *settingsDialogState
	gitFlow    *gitFlowDialogState
	clone      *cloneDialogState
	submodule  *submoduleUpdateDialogState
	shortcuts  *shortcutDialogState
}

type branchDialogState struct {
	open        *ui.Signal[bool]
	tab         *ui.Signal[int]
	name        *ui.Signal[string]
	err         *ui.Signal[string]
	startLabel  *ui.Signal[string]
	startKind   *ui.Signal[string]
	commitHash  *ui.Signal[string]
	start       string
	checkout    *ui.Signal[bool]
	forceDelete *ui.Signal[bool]
	deleteErr   *ui.Signal[string]
	rev         *ui.Signal[int]
	deleteRows  []branchDeleteRow
	meta        Meta
	rr          RepoInfo
	probe       commitObjectProbe
	// focusName lets a validation failure put the caret back in the field.
	focusName func()
}

type confirmKind uint8

const (
	kindDeleteUntracked confirmKind = iota
	kindStashDrop
	kindHistoryCheckout
	kindHistoryRebase
	kindHistoryCherryPick
	kindHistoryRevert
)

type historyOpKind uint8

const (
	histOpCheckout historyOpKind = iota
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
		a:         a,
		branch:    newBranchDialogState(),
		untracked: newConfirmDialogState(kindDeleteUntracked, "删除文件", "删除"),
		dropStash: newConfirmDialogState(kindStashDrop, "删除贮藏", "删除"),

		historyCheckout:   newHistoryConfirmState(kindHistoryCheckout, "检出此提交", "检出"),
		historyRebase:     newHistoryConfirmState(kindHistoryRebase, "将当前分支变基到所选提交", "变基"),
		historyCherryPick: newHistoryConfirmState(kindHistoryCherryPick, "拣选提交", "拣选"),
		historyRevert:     newHistoryConfirmState(kindHistoryRevert, "回退提交", "回退"),
		reset: &resetDialogState{
			open: ui.NewSignal(false),
			mode: ui.NewSignal("mixed"),
			ack:  ui.NewSignal(false),
		},
		tag:        newTagDialogState(),
		pull:       newPullDialogState(),
		push:       newPushDialogState(),
		fetch:      newFetchDialogState(),
		merge:      newMergeDialogState(),
		stash:      newStashDialogState(),
		discardDlg: newDiscardDialogState(),
		remote:     newRemoteManagerState(),
		settings:   newSettingsDialogState(),
		gitFlow:    newGitFlowDialogState(),
		clone:      newCloneDialogState(),
		submodule:  newSubmoduleUpdateDialogState(),
		shortcuts:  newShortcutDialogState(),
	}
}

// noteMeta records the latest snapshot the shell has applied. workspaceLoaded
// calls it inside a Watch apply; it never runs git itself.
func (d *dialogController) noteMeta(m Meta) {
	d.lastMeta = m
}

// --- create branch -----------------------------------------------------------

func newBranchDialogState() *branchDialogState {
	return &branchDialogState{
		open:        ui.NewSignal(false),
		tab:         ui.NewSignal(0),
		name:        ui.NewSignal(""),
		err:         ui.NewSignal(""),
		startLabel:  ui.NewSignal(""),
		startKind:   ui.NewSignal("working"),
		commitHash:  ui.NewSignal(""),
		checkout:    ui.NewSignal(true),
		forceDelete: ui.NewSignal(false),
		deleteErr:   ui.NewSignal(""),
		rev:         ui.NewSignal(0),
		probe:       newCommitObjectProbe(),
	}
}

func prepareBranchDialog(d *dialogController, m Meta) {
	b := d.branch
	rr := m.Repo
	if rr.Root == "" {
		rr = d.a.repoInfo.Peek()
	}
	b.meta, b.rr = m, rr
	b.tab.Set(0)
	b.name.Set("")
	b.err.Set("")
	b.startLabel.Set(branchDialogStartLabel(m, ""))
	b.startKind.Set("working")
	b.commitHash.Set("")
	b.start = ""
	b.checkout.Set(true)
	b.forceDelete.Set(false)
	b.deleteErr.Set("")
	b.deleteRows = buildBranchDeleteRows(m)
	b.probe.clear()
	b.rev.Set(b.rev.Peek() + 1)
}

func branchCommitProbeReason(b *branchDialogState) string {
	if b.startKind.Get() != "commit" {
		return ""
	}
	hash := strings.TrimSpace(b.commitHash.Get())
	if _, err := checkedRevisionArg("create-branch", hash); err != nil {
		return ""
	}
	return commitProbeReason(&b.probe, hash, b.rr.Root)
}

// openCreateBranchDialog is the hook the shell and sidebar call. start is ""
// for the current HEAD, or a branch/tag/remote name.
func openCreateBranchDialog(a *app, start string) {
	d := a.dialogs()
	m := d.lastMeta
	if m.Repo.Root == "" {
		m = Meta{Repo: a.repoInfo.Peek(), Branch: d.lastMeta.Branch}
	}
	prepareBranchDialog(d, m)
	b := d.branch
	b.startLabel.Set(branchDialogStartLabel(m, start))
	if start != "" {
		b.startKind.Set("commit")
		b.commitHash.Set(start)
		b.start = start
	}
	b.open.Set(true)
}

// branchDialogCreatePlan maps the radio choice to the service arguments. The
// default working-copy choice passes an empty start (git uses HEAD).
func branchDialogCreatePlan(name, startKind, commitHash string, checkout bool, m Meta) (branchName, start string, checkOut bool, reason string) {
	branchName = strings.TrimSpace(name)
	if msg := branchDialogNameError(branchName, m); msg != "" {
		return "", "", false, msg
	}
	if startKind == "commit" {
		hash := strings.TrimSpace(commitHash)
		if hash == "" {
			return "", "", false, "请输入指定的提交"
		}
		if _, err := checkedRevisionArg("create-branch", hash); err != nil {
			return "", "", false, "指定的提交无效：请输入提交哈希或引用"
		}
		start = hash
	}
	return branchName, start, checkout, ""
}

func branchDialogCreateBlockReason(name, startKind, commitHash string, m Meta) string {
	_, _, _, reason := branchDialogCreatePlan(name, startKind, commitHash, true, m)
	return reason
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
	prepareBranchDialog(d, d.lastMeta)
	label := "提交 " + shortHashLabel(hash)
	if s := shortSubject(subject, 40); s != "" {
		label += " · " + s
	}
	b := d.branch
	b.startLabel.Set(label)
	b.startKind.Set("commit")
	b.commitHash.Set(hash)
	b.start = hash
	b.open.Set(true)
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
	b := a.dialogs().branch
	if a.busyCount.Peek() > 0 {
		b.open.Set(true)
		return
	}
	name, start, checkout, reason := branchDialogCreatePlan(b.name.Peek(), b.startKind.Peek(),
		b.commitHash.Peek(), b.checkout.Peek(), b.meta)
	if reason != "" {
		b.err.Set(reason)
		b.open.Set(true)
		if b.focusName != nil && strings.TrimSpace(b.name.Peek()) == "" {
			b.focusName()
		}
		return
	}
	if branchCommitProbeReason(b) != "" {
		// The probe owns this temporary reason. Keeping it out of b.err means
		// its result (loading → ok/error) always shows the current truth.
		b.open.Set(true)
		return
	}
	b.err.Set("")
	b.open.Set(true)
	rr := b.rr
	a.runWriteResult("create-branch", "创建分支中…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("create-branch", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(b.open, b.err, "创建分支", err)
			return
		}
		b.name.Set("")
		b.err.Set("")
		b.startLabel.Set("")
		b.commitHash.Set("")
		b.open.Set(false)
		a.notifySuccess("已创建分支 " + name)
	}, func(ctx context.Context) error {
		return a.hooks.createBranchEx(ctx, a.svc, rr, name, start, checkout)
	})
}

func branchDialogStartText(b *branchDialogState) string {
	if b.startKind.Get() == "commit" {
		hash := strings.TrimSpace(b.commitHash.Get())
		if hash == "" {
			return "指定的提交（未输入）"
		}
		stored := b.startLabel.Get()
		if stored != "" && strings.Contains(stored, shortHashLabel(hash)) {
			return stored
		}
		return "指定的提交 " + hash
	}
	return branchDialogStartLabel(b.meta, "")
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
	ui.Watch(func() commitProbeKey {
		return commitProbeKey{Open: b.open.Get(), RepoRoot: b.rr.Root,
			Kind: b.startKind.Get(), Rev: strings.TrimSpace(b.commitHash.Get())}
	}, func(now, _ commitProbeKey) {
		if !now.Open || now.Kind != "commit" || now.Rev == "" {
			b.probe.clear()
			return
		}
		a.refreshCommitObjectProbe(&b.probe, b.rr, now.Rev)
	})
	blockedCreate := func() bool {
		return a.busyCount.Get() > 0 ||
			branchDialogCreateBlockReason(b.name.Get(), b.startKind.Get(), b.commitHash.Get(), b.meta) != "" ||
			branchCommitProbeReason(b) != ""
	}
	blockedDelete := func() bool {
		return a.busyCount.Get() > 0 || len(selectedBranchDeleteRows(b.deleteRows)) == 0
	}
	createReason := func() string {
		if b.err.Get() != "" {
			return b.err.Get()
		}
		if reason := branchDialogCreateBlockReason(b.name.Get(), b.startKind.Get(), b.commitHash.Get(), b.meta); reason != "" {
			return reason
		}
		return branchCommitProbeReason(b)
	}
	deleteReason := func() string {
		if b.deleteErr.Get() != "" {
			return b.deleteErr.Get()
		}
		return branchDeleteBlockReason(len(selectedBranchDeleteRows(b.deleteRows)))
	}
	a.dialogBase(b.open, "分支", 680, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ant.Tabs(b.tab, []ant.TabItem{ant.Tab("新分支"), ant.Tab("删除分支")},
				ant.TabsOnChange(func(int) { b.err.Set(""); b.deleteErr.Set("") }))
			ui.DynamicOn(func() int { _ = b.rev.Get(); return b.tab.Get() }, func(tab int) {
				if tab == 1 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text("分支名").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(420))
							ui.Text("类型").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(80))
						})
						ui.DynamicOn(func() int { return b.rev.Get() }, func(int) {
							ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
								for _, row := range b.deleteRows {
									row := row
									ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
										box := ant.Checkbox(row.checked, "", ant.AriaLabel("选择分支 "+row.Name))
										box.Disabled(func() bool { return a.busyCount.Get() > 0 || row.Current })
										ui.Text(row.Name).Style(s.Font("monospace"), s.FontSize(12),
											s.TextColor(t.Text), s.Width(420), s.SingleLine(true)).Tooltip(row.Name)
										ui.Text(func() string {
											if row.Current {
												return "本地（当前）"
											}
											if row.Kind == RefRemoteBranch {
												return "远端"
											}
											return "本地"
										}).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(80))
									})
								}
								if len(b.deleteRows) == 0 {
									ui.Text("没有可删除的分支").Style(s.FontSize(12), s.TextColor(t.TextMuted))
								}
							})
						})
						ant.Checkbox(b.forceDelete, "忽略合并状态强行删除")
						ui.Text("当前分支不能删除。删除未合并的本地分支会先被拒绝；勾选“忽略合并状态强行删除”会永久丢失该分支独有的提交。远端分支删除使用真实的 push --delete。").
							Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
						ui.Show(func() bool { return deleteReason() != "" }, func() {
							ui.Text(deleteReason).Style(s.FontSize(12), s.TextColor(t.Danger))
						})
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(func() string {
						name := b.meta.Branch.Name
						if name == "" {
							name = "HEAD"
						}
						return "当前分支：" + name
					}).Style(s.FontSize(13), s.TextColor(t.Text))
					ui.Text("新分支：").Style(s.FontSize(13), s.TextColor(t.Text))
					// MyGo's primitive field is the one that can autofocus and
					// reclaim the caret after a validation failure.
					input := ui.TextInput(b.name).OnSubmit(func() { a.submitCreateBranch() })
					input.Label("新分支").Placeholder("例如 feature/login").Style(s.Width(s.Fill))
					input.AutoFocus()
					b.focusName = func() { input.Focus() }
					ui.Text(func() string {
						name := strings.TrimSpace(b.name.Get())
						if name == "" {
							name = "<新分支>"
						}
						target := "当前分支 " + b.meta.Branch.Name + " 的提交 " + shortHashLabel(b.meta.Branch.OID)
						if b.startKind.Get() == "commit" {
							target = "指定的提交 " + b.commitHash.Get()
						}
						return "Preview：基于 " + target + " 创建新分支 " + name
					}).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
					ui.Text("提交").Style(s.FontSize(13), s.TextColor(t.Text))
					ant.Radio(b.startKind, "working", "工作副本原本")
					ant.Radio(b.startKind, "commit", "指定的提交：")
					ui.Show(func() bool { return b.startKind.Get() == "commit" }, func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							hash := ui.TextInput(b.commitHash)
							hash.Label("指定的提交").Placeholder("输入提交哈希或引用")
							hash.Style(s.Width(s.Fill))
							browse := ant.Button("…", ant.OnClick(func() {
								if h := strings.TrimSpace(a.selectedCommit.Peek()); h != "" {
									b.commitHash.Set(h)
									return
								}
								b.err.Set("请先在 History 中选择一个提交，再回来点击“…”")
							}))
							browse.Label("浏览提交")
						})
					})
					ant.Checkbox(b.checkout, "检出新分支")
					ui.Text(func() string { return "起点：" + branchDialogStartText(b) }).
						Style(s.FontSize(12), s.TextColor(t.TextMuted))
					ui.Show(func() bool { return createReason() != "" }, func() {
						ui.Text(createReason).Style(s.FontSize(12), s.TextColor(t.Danger))
					})
					ui.Show(func() bool {
						return b.startKind.Get() == "commit" && b.probe.state.Get() == "error"
					}, func() {
						ant.Button("重试", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
							a.refreshCommitObjectProbe(&b.probe, b.rr, strings.TrimSpace(b.commitHash.Get()))
						}))
					})
				})
			})
		})
	},
		modalAction{label: "取消", onClick: func() { a.cancelDialogNetwork(b.open) }},
		modalAction{label: "创建分支", primary: true, onClick: func() { a.submitCreateBranch() },
			disabled: blockedCreate, visible: func() bool { return b.tab.Get() == 0 }},
		modalAction{label: "删除分支", primary: true, danger: true, onClick: func() { a.submitDeleteBranchDialog() },
			disabled: blockedDelete, visible: func() bool { return b.tab.Get() == 1 }},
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
	visible   func() bool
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
					act := act
					build := func() {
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
					if act.visible != nil {
						ui.Show(act.visible, build)
					} else {
						build()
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

// focusSearchInput is installed by the Search view so Ctrl/Cmd+F can put the
// caret in its content field. Nil until that view is built.
var focusSearchInput func(a *app) bool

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
		switch pick {
		case "history":
			if focusHistoryFilter != nil {
				focusHistoryFilter(a)
			}
		case "search":
			if focusSearchInput != nil {
				focusSearchInput(a)
			}
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyO, func() {
		if a.openBusy.Peek() {
			return
		}
		a.chooseAndOpen()
	})
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if a.repoPath.Peek() == "" {
			return
		}
		a.closeRepo(a.repoPath.Peek())
	})
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		if parityDialogs.Settings != nil {
			parityDialogs.Settings(a, Meta{})
		}
	})
}

func (a *app) mountDialogs() {
	a.mountErrorDialog()
	a.mountBranchDialog()
	d := a.dialogs()
	a.mountConfirmDialog(d.untracked)
	a.mountConfirmDialog(d.dropStash)
	a.mountConfirmDialog(d.historyCheckout)
	a.mountConfirmDialog(d.historyRebase)
	a.mountConfirmDialog(d.historyCherryPick)
	a.mountConfirmDialog(d.historyRevert)
	a.mountHistoryResetDialog()
	a.mountTagDialog()
	a.mountPullDialog()
	a.mountPushDialog()
	a.mountFetchDialog()
	a.mountMergeDialog()
	a.mountStashDialog()
	a.mountDiscardDialog()
	a.mountRemoteManager()
	a.mountSettingsDialog()
	a.mountGitFlowDialog()
	a.mountCloneDialog()
	a.mountSubmoduleUpdateDialog()
	a.mountShortcutDialog()
}

func init() {
	// The sidebar and workcopy files declare these hook variables; this file
	// supplies the implementations task 20 owns.
	openBranchDialog = openCreateBranchDialog
	confirmDeleteBranch = openDeleteBranchDialog
	confirmDiscardChanges = openDiscardDialogForPaths
	confirmDeleteUntracked = confirmDeleteUntrackedDialog
	confirmStashDrop = confirmDropStashDialog

	// The diff pane's two local file actions. The platform-specific files
	// keep the command shape out of UI handlers; tests may still replace the
	// hook variables after init.
	openPathFunc = platformOpenPath
	revealPathFunc = platformRevealPath
	openTerminalFunc = platformOpenTerminal
	openExplorerFunc = platformOpenExplorer

	parityDialogs.Pull = openPullDialog
	parityDialogs.Push = openPushDialog
	parityDialogs.Fetch = openFetchDialog
	parityDialogs.Merge = openMergeDialog
	parityDialogs.Stash = openStashDialog
	parityDialogs.Discard = openDiscardDialog
	parityDialogs.Tag = openTagDialog
	parityDialogs.Remote = openRemoteManager
	parityDialogs.Settings = openSettingsDialog
	parityDialogs.GitFlow = openGitFlowDialog
	parityDialogs.Clone = openCloneDialog
	openTerminalRepo = func(a *app, root string) { a.openTerminalAtRepo(root) }
}
