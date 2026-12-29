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

// tagDialogState is the two-tab Tag dialog (docs/interactions.md §8.8). The
// add tab defaults to an annotated tag at the working copy's HEAD; the delete
// tab can also remove the tag from every configured remote.
type tagDialogState struct {
	open             *ui.Signal[bool]
	tab              *ui.Signal[int]
	revSig           *ui.Signal[int]
	name             *ui.Signal[string]
	message          *ui.Signal[string]
	targetKind       *ui.Signal[string]
	commitHash       *ui.Signal[string]
	push             *ui.Signal[bool]
	remote           *ui.Signal[string]
	advanced         *ui.Signal[bool]
	forceMove        *ui.Signal[bool]
	lightweight      *ui.Signal[bool]
	err              *ui.Signal[string]
	deleteName       *ui.Signal[string]
	deleteAllRemotes *ui.Signal[bool]
	deleteErr        *ui.Signal[string]

	rr        RepoInfo
	rev       string
	label     string
	meta      Meta
	focusName func()
	probe     commitObjectProbe

	addPartialRepo string
	addLocalName   string
	addLocalOpts   TagOptions

	deletePartialRepo string
	deleteKnownName   string
	deleteLocalDone   bool
	deleteDoneRemotes map[string]bool
	deletePartialAll  bool
}

func newTagDialogState() *tagDialogState {
	return &tagDialogState{
		open:              ui.NewSignal(false),
		tab:               ui.NewSignal(0),
		revSig:            ui.NewSignal(0),
		name:              ui.NewSignal(""),
		message:           ui.NewSignal(""),
		targetKind:        ui.NewSignal("working"),
		commitHash:        ui.NewSignal(""),
		push:              ui.NewSignal(false),
		remote:            ui.NewSignal(""),
		advanced:          ui.NewSignal(false),
		forceMove:         ui.NewSignal(false),
		lightweight:       ui.NewSignal(false),
		err:               ui.NewSignal(""),
		deleteName:        ui.NewSignal(""),
		deleteAllRemotes:  ui.NewSignal(false),
		deleteErr:         ui.NewSignal(""),
		deleteDoneRemotes: map[string]bool{},
		probe:             newCommitObjectProbe(),
	}
}

func tagRefNames(m Meta) []string {
	var names []string
	seen := map[string]bool{}
	for _, ref := range m.Refs {
		if ref.Kind == RefTag && ref.Name != "" && !seen[ref.Name] {
			seen[ref.Name] = true
			names = append(names, ref.Name)
		}
	}
	sort.Strings(names)
	return names
}

func metaHasTag(m Meta, name string) bool {
	for _, ref := range m.Refs {
		if ref.Kind == RefTag && ref.Name == name {
			return true
		}
	}
	return false
}

// tagDialogNameError keeps the single-argument form used by the first Tag
// tests and by the existing create path: it validates a new tag name without
// allowing an overwrite.
func tagDialogNameError(name string, m Meta) string {
	return tagDialogNameErrorMode(name, m, false)
}

func tagDialogNameErrorMode(name string, m Meta, forceMove bool) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "请输入标签名称"
	}
	if msg := tagNameError(name); msg != "" {
		return msg
	}
	exists := metaHasTag(m, name)
	if exists && !forceMove {
		return "标签已存在；如需覆盖，请展开高级选项并勾选“移动现有标签”"
	}
	if forceMove && !exists {
		return "标签不存在，无法移动现有标签；请取消勾选“移动现有标签”以新建标签"
	}
	return ""
}

func tagDialogTargetError(kind, hash string) string {
	if kind != "commit" {
		return ""
	}
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return "请输入指定的提交"
	}
	if _, err := checkedRevisionArg("tag", hash); err != nil {
		return "指定的提交无效：请输入提交哈希或引用"
	}
	return ""
}

func tagDialogMessageError(lightweight bool, message string) string {
	message = strings.TrimSpace(message)
	if lightweight && message != "" {
		return "轻量级标签不能带说明；请清空信息或取消勾选“轻量级标签（不推荐使用）”"
	}
	if !lightweight && message == "" {
		return "附注标签需要填写信息；或勾选“轻量级标签（不推荐使用）”"
	}
	return ""
}

func tagDialogPushError(push bool, remote string, m Meta) string {
	if !push {
		return ""
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return "请选择要推送到的远程仓库"
	}
	found := false
	for _, r := range m.Remotes {
		if r == remote {
			found = true
			break
		}
	}
	if !found {
		return "选择的远程仓库不存在：" + remote
	}
	return ""
}

// tagDialogResumeOptions validates everything except "does this local tag
// already exist". It is used when a previous attempt created the local tag
// but the remote push failed, so the retry must skip local creation.
func tagDialogResumeOptions(name, message, targetKind, commitHash string, lightweight, forceMove, push bool, remote string, m Meta) (TagOptions, string) {
	name = strings.TrimSpace(name)
	if msg := tagNameError(name); msg != "" {
		return TagOptions{}, msg
	}
	if msg := tagDialogTargetError(targetKind, commitHash); msg != "" {
		return TagOptions{}, msg
	}
	if msg := tagDialogMessageError(lightweight, message); msg != "" {
		return TagOptions{}, msg
	}
	if msg := tagDialogPushError(push, remote, m); msg != "" {
		return TagOptions{}, msg
	}
	target := "HEAD"
	if targetKind == "commit" {
		target = strings.TrimSpace(commitHash)
	}
	o := TagOptions{
		Name: name, Target: target, Message: strings.TrimSpace(message),
		Lightweight: lightweight, ForceMove: forceMove,
	}
	if push {
		o.PushRemote = strings.TrimSpace(remote)
	}
	return o, ""
}

func tagDialogAddOptions(name, message, targetKind, commitHash string, lightweight, forceMove, push bool, remote string, m Meta) (TagOptions, string) {
	if msg := tagDialogNameErrorMode(strings.TrimSpace(name), m, forceMove); msg != "" {
		return TagOptions{}, msg
	}
	return tagDialogResumeOptions(name, message, targetKind, commitHash, lightweight, forceMove, push, remote, m)
}

func (st *tagDialogState) localAddOpts(opts TagOptions) TagOptions {
	opts.PushRemote = ""
	return opts
}

// addOptionsNow gives the button's live reason. If the previous attempt only
// failed at the push step, the same fields are allowed to resume: the local
// tag already exists, so the normal "标签已存在" rule must not disable Retry.
func (st *tagDialogState) addOptionsNow() (TagOptions, string) {
	_ = st.revSig.Get()
	raw, reason := tagDialogResumeOptions(st.name.Get(), st.message.Get(), st.targetKind.Get(),
		st.commitHash.Get(), st.lightweight.Get(), st.forceMove.Get(), st.push.Get(), st.remote.Get(), st.meta)
	if reason == "" {
		local := st.localAddOpts(raw)
		if st.addLocalName != "" && st.addPartialRepo == st.rr.Root && st.addLocalName == raw.Name && st.addLocalOpts == local {
			return raw, ""
		}
	}
	return tagDialogAddOptions(st.name.Get(), st.message.Get(), st.targetKind.Get(),
		st.commitHash.Get(), st.lightweight.Get(), st.forceMove.Get(), st.push.Get(), st.remote.Get(), st.meta)
}

func tagDialogAddBlockReason(name, message, targetKind, commitHash string, lightweight, forceMove, push bool, remote string, m Meta) string {
	_, reason := tagDialogAddOptions(name, message, targetKind, commitHash, lightweight, forceMove, push, remote, m)
	return reason
}

func tagDialogCommitProbeReason(st *tagDialogState) string {
	if st.targetKind.Get() != "commit" {
		return ""
	}
	hash := strings.TrimSpace(st.commitHash.Get())
	if _, err := checkedRevisionArg("tag", hash); err != nil {
		return ""
	}
	return commitProbeReason(&st.probe, hash, st.rr.Root)
}

func tagDialogDeleteBlockReason(name string, allRemotes bool, m Meta) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "请选择要删除的标签"
	}
	if allRemotes && len(m.Remotes) == 0 {
		return "没有配置远程仓库"
	}
	if !allRemotes && !metaHasTag(m, name) {
		return "标签不存在：" + name
	}
	return ""
}

func (a *app) openTagDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	st := a.dialogs().tag
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	if st.addPartialRepo != rr.Root {
		st.addPartialRepo, st.addLocalName, st.addLocalOpts = "", "", TagOptions{}
	}
	deletePartial := st.deleteKnownName != "" && st.deletePartialRepo == rr.Root
	if st.deletePartialRepo != rr.Root {
		st.deletePartialRepo, st.deleteKnownName = "", ""
		st.deleteLocalDone = false
		st.deleteDoneRemotes = map[string]bool{}
		st.deletePartialAll = false
	}
	st.probe.clear()
	st.meta, st.rr = m, rr
	st.tab.Set(0)
	st.name.Set("")
	st.message.Set("")
	st.targetKind.Set("working")
	st.commitHash.Set("")
	st.rev = ""
	st.label = ""
	st.push.Set(false)
	st.remote.Set(defaultRemoteName(m))
	st.advanced.Set(false)
	st.forceMove.Set(false)
	st.lightweight.Set(false)
	st.err.Set("")
	st.deleteName.Set("")
	st.deleteAllRemotes.Set(false)
	if deletePartial {
		st.deleteName.Set(st.deleteKnownName)
		st.deleteAllRemotes.Set(st.deletePartialAll)
	}
	st.deleteErr.Set("")
	st.revSig.Set(st.revSig.Peek() + 1)
	st.open.Set(true)
}

func openTagDialog(a *app, m Meta) { a.openTagDialog(m) }

func (a *app) openTagDialogForCommit(m Meta, row CommitRow) {
	if a.busyCount.Peek() > 0 || row.Hash == "" {
		return
	}
	a.openTagDialog(m)
	st := a.dialogs().tag
	st.targetKind.Set("commit")
	st.commitHash.Set(row.Hash)
	st.rev = row.Hash
	st.label = "提交 " + shortHashLabel(row.Hash)
	if sub := shortSubject(row.Subject, 40); sub != "" {
		st.label += " · " + sub
	}
}

func (a *app) submitTagDialog() {
	st := a.dialogs().tag
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	opts, reason := st.addOptionsNow()
	if reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		if st.focusName != nil && strings.TrimSpace(st.name.Peek()) == "" {
			st.focusName()
		}
		return
	}
	if tagDialogCommitProbeReason(st) != "" {
		// The probe owns this temporary reason. Writing it into st.err would
		// mask the later probe result and keep a stale red line on screen.
		st.open.Set(true)
		return
	}
	localOpts := st.localAddOpts(opts)
	resume := st.addLocalName != "" && st.addPartialRepo == st.rr.Root &&
		st.addLocalName == opts.Name && st.addLocalOpts == localOpts
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	var localCreated bool
	var freshMeta *Meta
	a.runWriteResult("tag", "正在创建标签…", opts.PushRemote != "", func(err error, sameActivation bool) {
		if sameActivation && freshMeta != nil {
			st.meta = *freshMeta
		}
		if err != nil {
			if localCreated {
				st.addPartialRepo = rr.Root
				st.addLocalName = opts.Name
				st.addLocalOpts = localOpts
				st.revSig.Set(st.revSig.Peek() + 1)
			}
			if !sameActivation {
				a.notifyStaleWrite("tag", rr.Root, err)
				return
			}
			a.reportDialogOpError(st.open, st.err, "创建标签", err)
			return
		}
		st.addPartialRepo, st.addLocalName, st.addLocalOpts = "", "", TagOptions{}
		if !sameActivation {
			a.notifyStaleWrite("tag", rr.Root, nil)
			return
		}
		st.open.Set(false)
		st.err.Set("")
		a.notifySuccess("已创建标签 " + opts.Name)
	}, func(ctx context.Context) error {
		if !resume {
			if err := a.hooks.createTag(ctx, a.svc, rr, localOpts); err != nil {
				return fmt.Errorf("创建本地标签 %s 失败：%w", opts.Name, err)
			}
		}
		localCreated = true
		if m, err := a.hooks.loadMeta(ctx, a.runner, rr); err == nil {
			freshMeta = &m
		}
		if opts.PushRemote != "" {
			if err := a.hooks.pushTag(ctx, a.svc, rr, opts.PushRemote, opts.Name, opts.ForceMove); err != nil {
				return fmt.Errorf("本地标签 %s 已创建，但推送到 %s 失败：%w", opts.Name, opts.PushRemote, err)
			}
		}
		return nil
	})
}

func (a *app) submitDeleteTagDialog() {
	st := a.dialogs().tag
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	name := strings.TrimSpace(st.deleteName.Peek())
	allRemotes := st.deleteAllRemotes.Peek()
	if st.deleteKnownName != name || st.deletePartialRepo != st.rr.Root {
		st.deleteKnownName, st.deletePartialRepo = "", ""
		st.deleteLocalDone = false
		st.deleteDoneRemotes = map[string]bool{}
		st.deletePartialAll = false
	}
	if reason := tagDialogDeleteBlockReason(name, allRemotes, st.meta); reason != "" {
		st.deleteErr.Set(reason)
		st.open.Set(true)
		return
	}
	st.deleteKnownName = name
	st.deletePartialRepo = st.rr.Root
	st.deletePartialAll = allRemotes
	st.deleteErr.Set("")
	st.open.Set(true)
	rr := st.rr
	remotes := append([]string(nil), st.meta.Remotes...)
	localDone := st.deleteLocalDone
	doneRemotes := map[string]bool{}
	for done := range st.deleteDoneRemotes {
		doneRemotes[done] = true
	}
	localExists := metaHasTag(st.meta, name)
	var freshMeta *Meta
	a.runWriteResult("tag-delete", "正在删除标签…", allRemotes, func(err error, sameActivation bool) {
		if sameActivation && freshMeta != nil {
			st.meta = *freshMeta
		}
		if err != nil {
			st.deleteKnownName = name
			st.deletePartialRepo = rr.Root
			st.deleteLocalDone = localDone
			st.deleteDoneRemotes = doneRemotes
			st.deletePartialAll = allRemotes
			st.revSig.Set(st.revSig.Peek() + 1)
			if !sameActivation {
				a.notifyStaleWrite("tag-delete", rr.Root, err)
				return
			}
			a.reportDialogOpError(st.open, st.deleteErr, "删除标签", err)
			return
		}
		st.deleteKnownName, st.deletePartialRepo = "", ""
		st.deleteLocalDone = false
		st.deleteDoneRemotes = map[string]bool{}
		st.deletePartialAll = false
		st.revSig.Set(st.revSig.Peek() + 1)
		if !sameActivation {
			a.notifyStaleWrite("tag-delete", rr.Root, nil)
			return
		}
		st.open.Set(false)
		st.deleteErr.Set("")
		st.deleteName.Set("")
		st.deleteAllRemotes.Set(false)
		a.notifySuccess("已删除标签 " + name)
	}, func(ctx context.Context) error {
		if !localDone && localExists {
			if err := a.hooks.deleteTag(ctx, a.svc, rr, name); err != nil {
				if m, err := a.hooks.loadMeta(ctx, a.runner, rr); err == nil {
					freshMeta = &m
				}
				return fmt.Errorf("删除本地标签 %s 失败：%w", name, err)
			}
			localDone = true
		} else {
			localDone = true
		}
		if !allRemotes {
			return nil
		}
		for _, remote := range remotes {
			if doneRemotes[remote] {
				continue
			}
			if err := a.hooks.deleteTagRemote(ctx, a.svc, rr, remote, name); err != nil {
				if m, err := a.hooks.loadMeta(ctx, a.runner, rr); err == nil {
					freshMeta = &m
				}
				return fmt.Errorf("从远端 %s 删除标签 %s 失败：%w", remote, name, err)
			}
			doneRemotes[remote] = true
		}
		if m, err := a.hooks.loadMeta(ctx, a.runner, rr); err == nil {
			freshMeta = &m
		}
		return nil
	})
}

func (a *app) mountTagDialog() {
	st := a.dialogs().tag
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(func() commitProbeKey {
		return commitProbeKey{Open: st.open.Get(), RepoRoot: st.rr.Root,
			Kind: st.targetKind.Get(), Rev: strings.TrimSpace(st.commitHash.Get())}
	}, func(now, _ commitProbeKey) {
		if !now.Open || now.Kind != "commit" || now.Rev == "" {
			st.probe.clear()
			return
		}
		a.refreshCommitObjectProbe(&st.probe, st.rr, now.Rev)
	})
	names := func() []string {
		names := append([]string{""}, tagRefNames(st.meta)...)
		if st.deleteKnownName != "" && st.deletePartialRepo == st.rr.Root {
			found := false
			for _, name := range names {
				if name == st.deleteKnownName {
					found = true
					break
				}
			}
			if !found {
				names = append(names, st.deleteKnownName)
			}
		}
		return names
	}
	addBlocked := func() bool {
		_, reason := st.addOptionsNow()
		return a.busyCount.Get() > 0 || reason != "" || tagDialogCommitProbeReason(st) != ""
	}
	deleteBlocked := func() bool {
		return a.busyCount.Get() > 0 || tagDialogDeleteBlockReason(st.deleteName.Get(),
			st.deleteAllRemotes.Get(), st.meta) != ""
	}
	addReason := func() string {
		if st.err.Get() != "" {
			return st.err.Get()
		}
		_, reason := st.addOptionsNow()
		return reason
	}
	deleteReason := func() string {
		if st.deleteErr.Get() != "" {
			return st.deleteErr.Get()
		}
		return tagDialogDeleteBlockReason(st.deleteName.Get(), st.deleteAllRemotes.Get(), st.meta)
	}
	a.dialogBase(st.open, "标签", 560, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ant.Tabs(st.tab, []ant.TabItem{ant.Tab("添加标签"), ant.Tab("删除标签")},
				ant.TabsOnChange(func(int) { st.err.Set(""); st.deleteErr.Set("") }))
			ui.DynamicOn(func() int { _ = st.revSig.Get(); return st.tab.Get() }, func(tab int) {
				if tab == 1 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Text("需要移除的标签:").Style(s.FontSize(13), s.TextColor(t.Text))
						sel := ant.Select(st.deleteName, names(), ant.AriaLabel("需要移除的标签"))
						sel.Style(s.Width(s.Fill))
						ui.Show(func() bool { return len(names()) <= 1 }, func() {
							ui.Text("没有可删除的标签").Style(s.FontSize(12), s.TextColor(t.TextMuted))
						})
						ant.Checkbox(st.deleteAllRemotes, "从全部远端删除标签")
						ui.Text(func() string {
							if len(st.meta.Remotes) == 0 {
								return "没有配置远程仓库；只能删除本地标签。"
							}
							return "将依次从这些远端删除标签：" + strings.Join(st.meta.Remotes, "、")
						}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
						ui.Show(func() bool { return deleteReason() != "" }, func() {
							ui.Text(deleteReason).Style(s.FontSize(12), s.TextColor(t.Danger))
						})
						ui.Show(func() bool {
							_ = st.revSig.Get()
							return st.deleteKnownName != "" && st.deletePartialRepo == st.rr.Root
						}, func() {
							ui.Text(func() string {
								done := make([]string, 0, len(st.deleteDoneRemotes))
								for remote, ok := range st.deleteDoneRemotes {
									if ok {
										done = append(done, remote)
									}
								}
								sort.Strings(done)
								text := "上次删除未完成：标签 " + st.deleteKnownName
								if st.deleteLocalDone {
									text += " 的本地标签已删除"
								}
								if len(done) > 0 {
									text += "，已从 " + strings.Join(done, "、") + " 删除"
								}
								return text + "。再次点击“删除标签”会跳过已完成项，只重试剩余步骤。"
							}).Style(s.FontSize(12), s.TextColor(t.Warning))
						})
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("标签名称").Style(s.FontSize(13), s.TextColor(t.Text))
					name := ui.TextInput(st.name).OnSubmit(func() { a.submitTagDialog() })
					name.Label("标签名称").Placeholder("例如 v1.0.0").Style(s.Width(s.Fill))
					name.AutoFocus()
					st.focusName = func() { name.Focus() }
					ui.Text("目标提交").Style(s.FontSize(13), s.TextColor(t.Text))
					ant.Radio(st.targetKind, "working", "工作副本原本")
					ant.Radio(st.targetKind, "commit", "指定的提交：")
					ui.DynamicOn(func() string { return st.targetKind.Get() }, func(kind string) {
						if kind != "commit" {
							return
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							hash := ui.TextInput(st.commitHash)
							hash.Label("指定的提交").Placeholder("输入提交哈希或引用")
							hash.Style(s.Width(s.Fill))
							browse := ant.Button("…", ant.OnClick(func() {
								if h := strings.TrimSpace(a.selectedCommit.Peek()); h != "" {
									st.commitHash.Set(h)
									return
								}
								st.err.Set("请先在 History 中选择一个提交，再回来点击“…”")
							}))
							browse.Label("浏览提交")
						})
					})
					ui.Show(func() bool { return st.label != "" }, func() {
						ui.Text(func() string { return "目标：" + st.label }).
							Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
					ui.Text(func() string {
						if st.targetKind.Get() == "commit" {
							return "Preview：在指定的提交 " + shortHashLabel(st.commitHash.Get()) + " 创建标签"
						}
						return "Preview：在工作副本原本（HEAD）创建标签"
					}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
					ui.Show(func() bool {
						return st.targetKind.Get() == "commit" && tagDialogCommitProbeReason(st) != ""
					}, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							ui.Text(func() string { return tagDialogCommitProbeReason(st) }).
								Style(s.FontSize(12), s.TextColor(t.Danger))
							ui.Show(func() bool { return st.probe.state.Get() == "error" }, func() {
								ant.Button("重试", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
									a.refreshCommitObjectProbe(&st.probe, st.rr, strings.TrimSpace(st.commitHash.Get()))
								}))
							})
						})
					})

					push := ant.Checkbox(st.push, "推送标签", ant.OnChange(func() {
						if st.push.Peek() && st.remote.Peek() == "" {
							st.remote.Set(defaultRemoteName(st.meta))
						}
					}))
					push.Disabled(func() bool { return a.busyCount.Get() > 0 || len(st.meta.Remotes) == 0 })
					ui.Show(func() bool { return st.push.Get() }, func() {
						remoteSel := ant.Select(st.remote, append([]string(nil), st.meta.Remotes...), ant.AriaLabel("推送标签的远程仓库"))
						remoteSel.Style(s.Width(s.Fill))
					})
					ui.Show(func() bool { return len(st.meta.Remotes) == 0 }, func() {
						ui.Text("没有配置远程仓库，无法推送标签。").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})

					ant.Checkbox(st.advanced, "高级选项")
					ui.Show(func() bool { return st.advanced.Get() }, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							force := ant.Checkbox(st.forceMove, "移动现有标签")
							force.Disabled(func() bool { return a.busyCount.Get() > 0 })
							light := ant.Checkbox(st.lightweight, "轻量级标签（不推荐使用）", ant.OnChange(func() {
								if st.lightweight.Peek() {
									st.message.Set("")
								}
							}))
							light.Disabled(func() bool { return a.busyCount.Get() > 0 })
							ui.Show(func() bool { return st.forceMove.Get() }, func() {
								ui.Text("将使用 git tag -f 覆盖同名标签；已有标签会被移动到所选的提交。").
									Style(s.FontSize(12), s.TextColor(t.Warning))
							})
							ui.Show(func() bool { return st.forceMove.Get() && st.push.Get() }, func() {
								ui.Text("推送移动后的标签时只使用 --force-with-lease（以刚读取的远端标签值为基准）；远端若在此期间被更新，推送会被拒绝。").
									Style(s.FontSize(12), s.TextColor(t.Warning))
							})
							ui.Text("信息:").Style(s.FontSize(13), s.TextColor(t.Text))
							area := ui.TextArea(st.message)
							area.Label("信息")
							area.Placeholder("附注标签的说明（必填）")
							area.Style(s.Width(s.Fill))
							area.Disabled(func() bool { return a.busyCount.Get() > 0 || st.lightweight.Get() })
						})
					})
					ui.Show(func() bool { return addReason() != "" }, func() {
						ui.Text(addReason).Style(s.FontSize(12), s.TextColor(t.Danger))
					})
					ui.Show(func() bool {
						_ = st.revSig.Get()
						return st.addLocalName != "" && st.addPartialRepo == st.rr.Root
					}, func() {
						ui.Text(func() string {
							return "上次创建只完成了本地标签 " + st.addLocalName + "，远端推送尚未完成。保持相同名称与选项并再次点击“添加标签”会跳过本地创建，只重试推送。"
						}).Style(s.FontSize(12), s.TextColor(t.Warning))
					})
				})
			})
		})
	},
		modalAction{label: "取消", onClick: func() { a.cancelDialogNetwork(st.open) }},
		modalAction{label: "添加标签", primary: true, onClick: func() { a.submitTagDialog() },
			disabled: addBlocked, visible: func() bool { return st.tab.Get() == 0 }},
		modalAction{label: "删除标签", primary: true, danger: true, onClick: func() { a.submitDeleteTagDialog() },
			disabled: deleteBlocked, visible: func() bool { return st.tab.Get() == 1 }},
	)
}
