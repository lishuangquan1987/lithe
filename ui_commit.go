package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// authorIdentityText words the three states of the identity row. Only the
// explicit sentinel returned by readAuthorIdentity may say "未配置".
func authorIdentityText(st authorIdentityState) string {
	switch {
	case st.Loading:
		return "正在加载作者身份…"
	case st.Failed != "":
		return "作者身份加载失败"
	case st.Unconfigured:
		return "未配置作者身份"
	default:
		return fmt.Sprintf("%s <%s>", st.Identity.Name, st.Identity.Email)
	}
}

// commitBlockReason is the one availability rule of the commit button. Empty
// means the commit may start. The returned text is the tooltip reason.
func commitBlockReason(m Meta, amend bool, message string, busy bool, id authorIdentityState) string {
	if busy {
		return "正在执行其他写操作"
	}
	if id.Loading {
		return "正在加载作者身份…"
	}
	if id.Failed != "" {
		return "作者身份加载失败，请重试"
	}
	if id.Unconfigured {
		return "未配置作者身份"
	}
	for _, c := range m.Changes {
		if c.Conflict {
			return "请先解决冲突"
		}
	}
	if strings.TrimSpace(message) == "" {
		return "请输入提交信息"
	}
	staged, _ := workGroupCounts(m.Changes)
	if amend {
		if !m.Branch.HasHead {
			return "当前仓库还没有提交，不能修改最后一次提交"
		}
		return ""
	}
	if staged == 0 {
		return "请先暂存文件"
	}
	return ""
}

// immediatePushPlan is the target of the "立即推送" checkbox. It returns the
// push request, the remote/branch label, and "" or the reason it is blocked.
func immediatePushPlan(m Meta) (PushRequest, string, string) {
	b := m.Branch
	if b.Detached || strings.TrimSpace(b.Name) == "" {
		return PushRequest{}, "", "分离 HEAD 时无法推送"
	}
	remote, remoteBranch := "", ""
	track := false
	if upstream := strings.TrimSpace(b.Upstream); upstream != "" {
		for _, candidate := range m.Remotes {
			candidate = strings.TrimSpace(candidate)
			if candidate == "" || len(candidate) <= len(remote) ||
				!strings.HasPrefix(upstream, candidate+"/") {
				continue
			}
			remote = candidate
			remoteBranch = strings.TrimPrefix(upstream, candidate+"/")
		}
		if remote == "" || remoteBranch == "" {
			return PushRequest{}, "", "当前分支的上游远程不存在或无法解析"
		}
	} else {
		switch {
		case slices.Contains(m.Remotes, "origin"):
			remote = "origin"
		case len(m.Remotes) == 1:
			remote = m.Remotes[0]
		case len(m.Remotes) == 0:
			return PushRequest{}, "", "没有配置远程仓库"
		default:
			return PushRequest{}, "", "存在多个远程仓库，请先设置当前分支的上游"
		}
		remoteBranch = b.Name
		track = true
	}
	req := PushRequest{Remote: remote, Branches: []PushBranchPlan{{
		Local: b.Name, RemoteBranch: remoteBranch, Track: track,
	}}}
	return req, remote + "/" + remoteBranch, ""
}

// applyAmendCheck is the pure rule of the 修改最后一次提交 checkbox: checking
// an empty box (or one still holding the previous HEAD message) fills the HEAD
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

// workcopyState holds the two view-local amend facts: the HEAD message the
// checkbox remembered, and the sequence guard of its independent read.
type workcopyState struct {
	amendBaseline string
	amendSeq      int
}

// workcopyWrite is the one write entry of this view; tests replace it to
// observe which serialised operation a click asked for.
var workcopyWrite = func(a *app, op, label string, network bool, onSuccess func(), fn func(context.Context) error) {
	a.runWrite(op, label, network, onSuccess, fn)
}

// workcopyCommit is the real commit behind both the ordinary and the
// immediate-push path. Tests may replace it to hold or fail the commit phase.
var workcopyCommit = func(ctx context.Context, a *app, rr RepoInfo, message string, amend bool) error {
	return a.svc.Commit(ctx, rr, message, amend)
}

func (a *app) recordCommitMessage(message string) {
	a.setRecentCommitMessages(rememberCommitMessage(a.recentCommitMessages.Peek(), message))
}

func (a *app) clearRecentCommitMessages() {
	a.setRecentCommitMessages([]string{})
}

func (a *app) applyCommitTemplate(meta *ui.Async[Meta]) {
	if strings.TrimSpace(a.commitMessage.Peek()) != "" {
		a.notifyInfo("提交信息已有内容；请先清空草稿再套用提交模板")
		return
	}
	rr := meta.Peek().Repo
	gen := a.repoGen.Peek()
	a.commitTemplateSeq++
	seq := a.commitTemplateSeq
	ctx := a.repoCtx
	if ctx == nil {
		ctx = a.backgroundCtx
	}
	a.notifyInfo("正在读取提交模板…")
	go func() {
		text, err := a.hooks.loadCommitTemplate(ctx, a.runner, rr)
		a.post(func() {
			if seq != a.commitTemplateSeq || gen != a.repoGen.Peek() {
				return
			}
			if err != nil {
				a.notifyWarning("读取提交模板失败：" + firstLine(err.Error()))
				return
			}
			if text == "" {
				a.notifyInfo("未配置提交模板，或模板内容为空")
				return
			}
			if strings.TrimSpace(a.commitMessage.Peek()) != "" {
				a.notifyInfo("提交信息已有内容；未覆盖草稿")
				return
			}
			a.commitMessage.Set(text)
			a.notifySuccess("已套用提交模板")
		})
	}()
}

func (a *app) setRecentCommitMessages(history []string) {
	a.recentCommitMessages.Set(append([]string{}, history...))
	cfg := a.cfg
	cfg.RecentCommitMessages = append([]string{}, history...)
	a.saveConfig(cfg)
}

// commitMessageMenuLabel keeps a menu row readable: commit bodies may span
// many lines, while the chosen menu item still fills the whole message.
func commitMessageMenuLabel(message string) string {
	flat := strings.Join(strings.Fields(message), " ")
	runes := []rune(flat)
	if len(runes) > 60 {
		flat = string(runes[:60]) + "…"
	}
	return "最近：" + flat
}

// commitPanel is the bottom box spanning the main area. Identity loading gets
// its own skeleton wording while the rest of the form stays usable.
func (a *app) commitPanel(meta *ui.Async[Meta], st *workcopyState, identity *ui.Async[authorIdentityState]) {
	ui.Loading(func() {
		a.commitPanelView(meta, st, identity, authorIdentityState{Loading: true})
	}, func() {
		ui.DynamicOn(func() authorIdentityState { return identity.Get() }, func(id authorIdentityState) {
			a.commitPanelView(meta, st, identity, id)
		})
	})
}

func (a *app) commitPanelView(meta *ui.Async[Meta], st *workcopyState, identity *ui.Async[authorIdentityState], id authorIdentityState) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(
		s.Width(s.Fill), s.Shrink(0), s.Gap(6), s.Padding(6, 10),
		s.Background(t.Surface),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			if id.Failed != "" {
				ui.Text("作者身份加载失败").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Danger))
				ui.Text(id.Failed).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.SingleLine(true), s.Grow(1)).TruncateMiddle().Tooltip(id.Failed)
				ant.Button("重试", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
					ui.Refresh(identity)
				}))
			} else {
				ui.Show(func() bool { return ui.IsPending(func() { _ = identity.Get() }) }, func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Grow(1)).Children(func() {
						ant.Spinner()
						ui.Text("正在刷新作者身份…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
				})
				ui.Text(authorIdentityText(id)).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1))
			}
			a.commitOptions(meta)
		})
		// The native multiline field keeps the element handle so the toolbar
		// 提交 entry can put the caret in it; ant.TextArea wraps a row around
		// the field and would give us no focusable handle.
		area := ui.TextArea(a.commitMessage)
		area.Placeholder("提交信息（Ctrl+Enter 提交）")
		area.Label("提交信息")
		area.OnSubmit(func() { a.submitWorkcopy(meta, st, id) })
		area.Style(s.Width(s.Fill))
		area.Style(s.Width(s.Fill))
		if !id.Loading {
			// Only the real panel takes the pending focus: the loading
			// fallback is removed as soon as the identity lands, so focusing
			// it would lose the caret again.
			ui.Watch(func() int { return a.commitFocusSeq.Get() }, func(v, _ int) {
				if v <= a.commitFocusSeen {
					return
				}
				a.commitFocusSeen = v
				// The content may still be hidden behind Loading's fallback
				// while its watch first runs; take the focus after the frame
				// laid the visible field out.
				a.post(func() {
					if area.Valid() {
						area.Focus()
					}
				})
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			a.immediatePushControl(meta)
			amend := ant.Checkbox(a.amend, "修改最后一次提交")
			amend.Disabled(func() bool {
				return !meta.Get().Branch.HasHead || a.busyCount.Get() > 0
			})
			ui.Box().Style(s.Grow(1)).Children(func() {})
			a.workcopyCommitButton(meta, st, id)
		})
	})
}

// commitOptions is a real menu: every item toggles the same signals as the
// checkboxes, so it never presents a placeholder action.
func (a *app) commitOptions(meta *ui.Async[Meta]) {
	ui.Dynamic(func() {
		m := meta.Get()
		busy := a.busyCount.Get() > 0
		_, _, pushReason := immediatePushPlan(m)
		amendLabel := "修改最后一次提交"
		if a.amend.Get() {
			amendLabel = "✓ " + amendLabel
		}
		pushLabel := "立即推送变更"
		if a.pushImmediately.Get() {
			pushLabel = "✓ " + pushLabel
		}
		items := []ant.MenuItem{
			{Label: amendLabel, Disabled: busy || !m.Branch.HasHead, OnSelect: func() {
				a.amend.Set(!a.amend.Peek())
			}},
			{Label: pushLabel, Disabled: busy || pushReason != "", OnSelect: func() {
				a.pushImmediately.Set(!a.pushImmediately.Peek())
			}},
		}
		items = append(items, ant.MenuItem{Label: "套用提交模板…", Disabled: busy, OnSelect: func() {
			a.applyCommitTemplate(meta)
		}})
		if history := a.recentCommitMessages.Get(); len(history) > 0 {
			items = append(items, ant.MenuItem{Separator: true})
			for _, recent := range history {
				message := recent
				items = append(items, ant.MenuItem{
					Label: commitMessageMenuLabel(message), Disabled: busy,
					OnSelect: func() { a.commitMessage.Set(message) },
				})
			}
			items = append(items, ant.MenuItem{Label: "清除最近提交信息", Disabled: busy, OnSelect: func() {
				a.clearRecentCommitMessages()
			}})
		}
		ant.Dropdown("提交选项…", items, ant.DropdownTrigger(ant.TriggerClick))
	})
}

func (a *app) immediatePushControl(meta *ui.Async[Meta]) {
	ui.Dynamic(func() {
		_, target, reason := immediatePushPlan(meta.Get())
		label := "立即推送变更"
		if target != "" {
			label = "立即推送变更到 " + target
		}
		box := ant.Checkbox(a.pushImmediately, label)
		box.Disabled(func() bool { return a.busyCount.Get() > 0 || reason != "" })
		if reason != "" {
			box.Tooltip(reason)
		}
	})
}

func (a *app) workcopyCommitButton(meta *ui.Async[Meta], st *workcopyState, id authorIdentityState) {
	reason := ui.NewMemo(func() string {
		return commitBlockReason(
			meta.Get(), a.amend.Get(), a.commitMessage.Get(), a.busyCount.Get() > 0, id,
		)
	})
	ui.Dynamic(func() {
		r := reason.Get()
		build := func() {
			btn := ant.Button("提交", ant.Primary(), ant.OnClick(func() { a.submitWorkcopy(meta, st, id) }))
			btn.Disabled(func() bool {
				return commitBlockReason(
					meta.Get(), a.amend.Get(), a.commitMessage.Get(), a.busyCount.Get() > 0, id,
				) != ""
			})
		}
		if r == "" {
			build()
		} else {
			ant.Tooltip(r, build)
		}
	})
}

func (a *app) submitWorkcopy(meta *ui.Async[Meta], st *workcopyState, id authorIdentityState) {
	m := meta.Peek()
	if commitBlockReason(m, a.amend.Peek(), a.commitMessage.Peek(), a.busyCount.Peek() > 0, id) != "" {
		return
	}
	message, amend, rr := a.commitMessage.Peek(), a.amend.Peek(), m.Repo
	clear := func() {
		a.commitMessage.Set("")
		a.amend.Set(false)
		st.amendBaseline = ""
		a.notifySuccess("已提交")
	}
	commit := func(ctx context.Context) error {
		if err := workcopyCommit(ctx, a, rr, message, amend); err != nil {
			return err
		}
		a.post(func() { a.recordCommitMessage(message) })
		return nil
	}
	if a.pushImmediately.Peek() {
		req, _, reason := immediatePushPlan(m)
		if reason == "" {
			a.runCommitThenPush(commit, req, clear)
			return
		}
		a.pushImmediately.Set(false)
	}
	workcopyWrite(a, "commit", "提交中…", false, clear, commit)
}

// onWorkcopyAmend is the Watch apply of the amend checkbox. Checking starts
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
			head, err := a.hooks.headMessage(ctx, a.svc, rr)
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
