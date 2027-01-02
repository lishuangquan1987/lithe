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

// remoteURLsKey gates RemoteURLs on the dialog being open and refreshes it
// after the repository changes.
type remoteURLsKey struct {
	RepoGen, Rev int
	Enabled      bool
	Repo         RepoInfo
}

func (a *app) newRemoteURLsAsync(enabled func() bool) *ui.Async[map[string]string] {
	return ui.NewAsync(
		func() remoteURLsKey {
			return remoteURLsKey{RepoGen: a.repoGen.Get(), Rev: a.refreshRev.Get(), Enabled: enabled(), Repo: a.repoInfo.Get()}
		},
		func(ctx context.Context, key remoteURLsKey) (map[string]string, error) {
			if !key.Enabled || key.Repo.Root == "" {
				return map[string]string{}, nil
			}
			return a.hooks.remoteURLs(ctx, a.runner, key.Repo)
		},
	)
}

func remoteURLsView(urls *ui.Async[map[string]string], remote *ui.Signal[string]) {
	ui.Errored(func(err error, reset func()) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("无法读取远端 URL："+readableError(err)).Style(s.FontSize(12), s.Grow(1))
			ant.Button("重试", ant.Primary(), ant.OnClick(func() {
				if reset != nil {
					reset()
				}
			}))
		})
	}, func() {
		ui.Loading(func() {
			ui.Text("正在读取远端 URL…").Style(s.FontSize(12))
		}, func() {
			ui.Text(func() string {
				remoteName := remote.Get()
				if remoteName == "" {
					return ""
				}
				url := urls.Get()[remoteName]
				if url == "" {
					return "远程仓库 " + remoteName + "：没有配置 URL"
				}
				return "远程仓库 " + remoteName + "：" + url
			})
		})
	})
}

type dialogRefreshState struct {
	busy *ui.Signal[bool]
	err  *ui.Signal[string]
	seq  int
}

func newDialogRefreshState() dialogRefreshState {
	return dialogRefreshState{busy: ui.NewSignal(false), err: ui.NewSignal("")}
}

func (r *dialogRefreshState) invalidate() {
	r.seq++
	r.busy.Set(false)
	r.err.Set("")
}

// refreshDialogMeta reloads a fresh Meta snapshot for Pull/Push while the
// dialog is open. apply runs on the UI thread only for the dialog's current
// open revision and repository generation.
func (a *app) refreshDialogMeta(refresh *dialogRefreshState, open *ui.Signal[bool], rev *ui.Signal[int],
	rr RepoInfo, apply func(Meta)) {
	if refresh.busy.Peek() {
		return
	}
	refresh.seq++
	seq := refresh.seq
	atRev := rev.Peek()
	gen := a.repoGen.Peek()
	refresh.err.Set("")
	refresh.busy.Set(true)
	go func() {
		m, err := a.hooks.loadMeta(a.backgroundCtx, a.runner, rr)
		a.post(func() {
			if seq != refresh.seq || atRev != rev.Peek() || gen != a.repoGen.Peek() {
				return
			}
			refresh.busy.Set(false)
			if !open.Peek() {
				return
			}
			if err != nil {
				refresh.err.Set("刷新分支失败：" + readableError(err))
				return
			}
			refresh.err.Set("")
			apply(m)
		})
	}()
}

// cancelDialogNetwork is the Cancel action of Pull/Push/Fetch. While a
// network write from the dialog is in flight it cancels that write and closes
// the dialog so its late result is discarded; before the write it just closes.
func (a *app) cancelDialogNetwork(open *ui.Signal[bool]) {
	if a.busyCount.Peek() > 0 {
		if a.busyNetwork.Peek() {
			a.cancelActiveWrite()
		}
		open.Set(false)
		return
	}
	open.Set(false)
}

func (a *app) networkDialogCancelDisabled() bool {
	return a.busyCount.Get() > 0 && !a.busyNetwork.Get()
}

func localBranchNames(m Meta) []string {
	out := make([]string, 0, len(m.Refs))
	for _, r := range m.Refs {
		if r.Kind == RefLocalBranch {
			out = append(out, r.Name)
		}
	}
	if m.Branch.Name != "" && !slices.Contains(out, m.Branch.Name) {
		out = append(out, m.Branch.Name)
	}
	sort.Strings(out)
	return out
}

func dialogRemoteBranchParts(r Ref, remotes []string) (remote, branch string, ok bool) {
	if r.Kind != RefRemoteBranch {
		return "", "", false
	}
	remote, branch = remoteBranchParts(r, remotes)
	if remote != "" && branch != "" {
		return remote, branch, true
	}
	return "", "", false
}

func remoteBranchNames(m Meta, remote string) []string {
	if remote == "" {
		return nil
	}
	var out []string
	for _, r := range m.Refs {
		rem, branch, ok := dialogRemoteBranchParts(r, m.Remotes)
		if ok && rem == remote && branch != "" && branch != "HEAD" {
			out = append(out, branch)
		}
	}
	sort.Strings(out)
	return out
}

// defaultRemoteName picks the upstream's remote when the current branch has
// one, else origin, else the first configured remote.
func defaultRemoteName(m Meta) string {
	if m.Branch.Upstream != "" {
		for _, r := range m.Remotes {
			if strings.HasPrefix(m.Branch.Upstream, r+"/") {
				return r
			}
		}
	}
	if slices.Contains(m.Remotes, "origin") {
		return "origin"
	}
	if len(m.Remotes) > 0 {
		return m.Remotes[0]
	}
	return ""
}

func defaultRemoteBranch(m Meta, remote string) string {
	branches := remoteBranchNames(m, remote)
	if m.Branch.Upstream != "" && strings.HasPrefix(m.Branch.Upstream, remote+"/") {
		up := strings.TrimPrefix(m.Branch.Upstream, remote+"/")
		if slices.Contains(branches, up) {
			return up
		}
	}
	if m.Branch.Name != "" && slices.Contains(branches, m.Branch.Name) {
		return m.Branch.Name
	}
	if len(branches) > 0 {
		return branches[0]
	}
	return ""
}

// --- Pull -------------------------------------------------------------------

type pullDialogState struct {
	open          *ui.Signal[bool]
	meta          Meta
	rev           *ui.Signal[int]
	rr            RepoInfo
	remote        *ui.Signal[string]
	remoteBranch  *ui.Signal[string]
	localBranch   *ui.Signal[string]
	commitMerge   *ui.Signal[bool]
	include       *ui.Signal[bool]
	noFastForward *ui.Signal[bool]
	rebase        *ui.Signal[bool]
	err           *ui.Signal[string]
	refresh       dialogRefreshState
}

func newPullDialogState() *pullDialogState {
	return &pullDialogState{
		open:          ui.NewSignal(false),
		rev:           ui.NewSignal(0),
		remote:        ui.NewSignal(""),
		remoteBranch:  ui.NewSignal(""),
		localBranch:   ui.NewSignal(""),
		commitMerge:   ui.NewSignal(true),
		include:       ui.NewSignal(false),
		noFastForward: ui.NewSignal(false),
		rebase:        ui.NewSignal(false),
		err:           ui.NewSignal(""),
		refresh:       newDialogRefreshState(),
	}
}

func pullDialogRequest(remote, remoteBranch, local string, commitMerge, include, noFF, rebase bool) PullRequest {
	return PullRequest{
		Remote: remote, RemoteBranch: remoteBranch, LocalBranch: local,
		CommitMerge: commitMerge, IncludeMessages: include, NoFastForward: noFF, Rebase: rebase,
	}
}

// pullDialogBlockReason is the live enablement rule of the Pull button.
func pullDialogBlockReason(req PullRequest) string {
	if strings.TrimSpace(req.Remote) == "" {
		return "请选择要拉取的远程仓库"
	}
	if strings.TrimSpace(req.RemoteBranch) == "" {
		return "请选择要拉取的远端分支"
	}
	if strings.TrimSpace(req.LocalBranch) == "" {
		return "请选择拉取到本地的分支"
	}
	if req.Rebase && (req.NoFastForward || req.IncludeMessages || !req.CommitMerge) {
		return "用变基代替合并时，不能同时使用快进相关选项或取消立即提交"
	}
	if req.IncludeMessages && !req.CommitMerge {
		return "取消立即提交时不能包含被合并提交的信息"
	}
	return ""
}

func (p *pullDialogState) request() PullRequest {
	return pullDialogRequest(p.remote.Get(), p.remoteBranch.Get(), p.localBranch.Get(),
		p.commitMerge.Get(), p.include.Get(), p.noFastForward.Get(), p.rebase.Get())
}

func (a *app) openPullDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	p := a.dialogs().pull
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	p.meta, p.rr = m, rr
	p.refresh.invalidate()
	remote := defaultRemoteName(m)
	p.remote.Set(remote)
	p.remoteBranch.Set(defaultRemoteBranch(m, remote))
	locals := localBranchNames(m)
	local := m.Branch.Name
	if local == "" && len(locals) > 0 {
		local = locals[0]
	}
	p.localBranch.Set(local)
	p.commitMerge.Set(true)
	p.include.Set(false)
	p.noFastForward.Set(false)
	p.rebase.Set(false)
	p.err.Set("")
	p.rev.Set(p.rev.Peek() + 1)
	p.open.Set(true)
}

func openPullDialog(a *app, m Meta) { a.openPullDialog(m) }

func (a *app) pullRemoteChanged() {
	p := a.dialogs().pull
	remote := p.remote.Peek()
	branches := remoteBranchNames(p.meta, remote)
	p.remoteBranch.Set(defaultRemoteBranch(p.meta, remote))
	if p.remoteBranch.Peek() == "" && len(branches) == 0 {
		// Keep the selection empty; the button reason names the missing branch.
	}
}

func (p *pullDialogState) applyRefreshedMeta(m Meta) {
	p.meta = m
	remote := p.remote.Peek()
	if !slices.Contains(m.Remotes, remote) {
		remote = defaultRemoteName(m)
		p.remote.Set(remote)
	}
	branches := remoteBranchNames(m, remote)
	if !slices.Contains(branches, p.remoteBranch.Peek()) {
		p.remoteBranch.Set(defaultRemoteBranch(m, remote))
	}
	locals := localBranchNames(m)
	if !slices.Contains(locals, p.localBranch.Peek()) {
		local := m.Branch.Name
		if local == "" && len(locals) > 0 {
			local = locals[0]
		}
		p.localBranch.Set(local)
	}
	p.rev.Set(p.rev.Peek() + 1)
}

func (a *app) refreshPullDialog() {
	p := a.dialogs().pull
	a.refreshDialogMeta(&p.refresh, p.open, p.rev, p.rr, p.applyRefreshedMeta)
}

func (a *app) submitPullDialog() {
	p := a.dialogs().pull
	if a.busyCount.Peek() > 0 {
		p.open.Set(true)
		return
	}
	req := p.request()
	if msg := pullDialogBlockReason(req); msg != "" {
		p.err.Set(msg)
		p.open.Set(true)
		return
	}
	if _, err := pullArgs(req); err != nil {
		p.err.Set(readableError(err))
		p.open.Set(true)
		return
	}
	p.err.Set("")
	p.open.Set(true)
	rr := p.rr
	a.runWrite("pull", "拉取中…", true, func() {
		p.open.Set(false)
		p.err.Set("")
		a.notifySuccess("已拉取 " + req.Remote + "/" + req.RemoteBranch)
	}, func(ctx context.Context) error {
		err := a.hooks.pullWithOptions(ctx, a.svc, rr, req)
		if err != nil {
			a.post(func() { p.err.Set(readableError(err)) })
		}
		return err
	})
}

func (a *app) mountPullDialog() {
	p := a.dialogs().pull
	urls := a.newRemoteURLsAsync(func() bool { return p.open.Get() })
	t := ui.Untrack(ui.Current().Theme)
	blocked := func() bool {
		return a.busyCount.Get() > 0 || pullDialogBlockReason(p.request()) != ""
	}
	a.dialogBase(p.open, "拉取", 560, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.DynamicOn(func() int { return p.rev.Get() }, func(int) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("从远端拉取").Style(s.FontSize(13), s.TextColor(t.Text))
					sel := ant.Select(p.remote, slices.Clone(p.meta.Remotes), ant.AriaLabel("远端"),
						ant.OnChange(func() { a.pullRemoteChanged() }))
					sel.Style(s.Width(s.Fill))
					remoteURLsView(urls, p.remote)
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text("要拉取的远端分支：").Style(s.FontSize(13), s.TextColor(t.Text))
						ant.Button("刷新远程分支", ant.OnClick(func() { a.refreshPullDialog() })).
							Disabled(func() bool { return p.refresh.busy.Get() || a.busyCount.Get() > 0 })
					})
					ui.DynamicOn(func() string { return p.remote.Get() }, func(remote string) {
						branches := remoteBranchNames(p.meta, remote)
						opts := append([]string(nil), branches...)
						branchSel := ant.Select(p.remoteBranch, opts, ant.AriaLabel("要拉取的远端分支"))
						branchSel.Style(s.Width(s.Fill))
					})
					ui.Show(func() bool { return p.refresh.busy.Get() }, func() {
						ui.Text("正在刷新远程分支…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
					ui.Show(func() bool { return p.refresh.err.Get() != "" }, func() {
						ui.Text(func() string { return p.refresh.err.Get() + "；点击“刷新远程分支”重试" }).
							Style(s.FontSize(12), s.TextColor(t.Danger))
					})
					ui.Text("拉取到本地的分支：").Style(s.FontSize(13), s.TextColor(t.Text))
					locals := localBranchNames(p.meta)
					localSel := ant.Select(p.localBranch, locals, ant.AriaLabel("拉取到本地的分支"))
					localSel.Style(s.Width(s.Fill))
				})
			})
			ant.Checkbox(p.commitMerge, "立即提交合并的改动", ant.OnChange(func() {
				if !p.commitMerge.Peek() {
					p.include.Set(false)
				}
			})).Disabled(func() bool { return p.rebase.Get() })
			include := ant.Checkbox(p.include, "包括被合并提交的信息内容")
			include.Disabled(func() bool { return p.rebase.Get() || !p.commitMerge.Get() })
			noff := ant.Checkbox(p.noFastForward, "无论快进更新是否可以被执行都创建一个新的提交")
			noff.Disabled(func() bool { return p.rebase.Get() })
			ant.Checkbox(p.rebase, "用变基代替合并（警告：请确保您还没有推送您的变更）", ant.OnChange(func() {
				if p.rebase.Peek() {
					p.commitMerge.Set(true)
					p.include.Set(false)
					p.noFastForward.Set(false)
				}
			}))
			ui.Show(func() bool { return p.rebase.Get() }, func() {
				ui.Text("变基模式不能同时使用快进相关选项或取消立即提交。").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Text(func() string { return pullDialogBlockReason(p.request()) }).
				Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Show(func() bool { return p.err.Get() != "" }, func() {
				ui.Text(func() string { return p.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
		})
	},
		modalAction{label: "取消", onClick: func() { a.cancelDialogNetwork(p.open) },
			disabled: func() bool { return a.networkDialogCancelDisabled() }},
		modalAction{label: "拉取", primary: true, onClick: func() { a.submitPullDialog() }, disabled: blocked},
	)
}

// --- Push -------------------------------------------------------------------

type pushDialogRow struct {
	local        string
	checked      *ui.Signal[bool]
	remoteBranch *ui.Signal[string]
	track        *ui.Signal[bool]
}

type pushDialogState struct {
	open         *ui.Signal[bool]
	meta         Meta
	rev          *ui.Signal[int]
	rr           RepoInfo
	remote       *ui.Signal[string]
	rows         []*pushDialogRow
	allTags      *ui.Signal[bool]
	force        *ui.Signal[bool]
	err          *ui.Signal[string]
	forceConfirm *ui.Signal[bool]
	refresh      dialogRefreshState
}

func newPushDialogState() *pushDialogState {
	return &pushDialogState{
		open:         ui.NewSignal(false),
		rev:          ui.NewSignal(0),
		remote:       ui.NewSignal(""),
		allTags:      ui.NewSignal(false),
		force:        ui.NewSignal(false),
		err:          ui.NewSignal(""),
		forceConfirm: ui.NewSignal(false),
		refresh:      newDialogRefreshState(),
	}
}

func (p *pushDialogState) selectedPlans(force bool) []PushBranchPlan {
	var out []PushBranchPlan
	for _, row := range p.rows {
		if !row.checked.Get() {
			continue
		}
		remoteBranch := strings.TrimSpace(row.remoteBranch.Get())
		if remoteBranch == "" {
			remoteBranch = row.local
		}
		out = append(out, PushBranchPlan{Local: row.local, RemoteBranch: remoteBranch, Track: row.track.Get(), Force: force})
	}
	return out
}

func (p *pushDialogState) request() PushRequest {
	return PushRequest{Remote: p.remote.Get(), Branches: p.selectedPlans(p.force.Get()), AllTags: p.allTags.Get()}
}

func pushDialogBlockReason(remote string, plans []PushBranchPlan, allTags bool, hasTags bool) string {
	if strings.TrimSpace(remote) == "" {
		return "请选择要推送到的远程仓库"
	}
	if len(plans) == 0 && !allTags {
		return "请选择至少一个要推送的分支"
	}
	for _, plan := range plans {
		if msg := branchNameError(strings.TrimSpace(plan.RemoteBranch)); msg != "" {
			return "远程分支名称无效：" + msg
		}
	}
	if allTags && !hasTags {
		return "没有可推送的标签"
	}
	return ""
}

func metaHasTags(m Meta) bool {
	for _, r := range m.Refs {
		if r.Kind == RefTag {
			return true
		}
	}
	return false
}

func (a *app) openPushDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	p := a.dialogs().push
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	p.meta, p.rr = m, rr
	p.refresh.invalidate()
	p.remote.Set(defaultRemoteName(m))
	p.allTags.Set(false)
	p.force.Set(false)
	p.err.Set("")
	p.rebuildRows(m, false)
	p.rev.Set(p.rev.Peek() + 1)
	p.open.Set(true)
}

func openPushDialog(a *app, m Meta) { a.openPushDialog(m) }

func (p *pushDialogState) rebuildRows(m Meta, preserve bool) {
	old := map[string]*pushDialogRow{}
	if preserve {
		for _, row := range p.rows {
			old[row.local] = row
		}
	}
	current := m.Branch.Name
	rows := make([]*pushDialogRow, 0)
	for _, local := range localBranchNames(m) {
		if row := old[local]; row != nil {
			rows = append(rows, row)
			continue
		}
		rows = append(rows, &pushDialogRow{
			local:        local,
			checked:      ui.NewSignal(local == current),
			remoteBranch: ui.NewSignal(local),
			track:        ui.NewSignal(local == current && m.Branch.Upstream == ""),
		})
	}
	p.rows = rows
}

func (p *pushDialogState) applyRefreshedMeta(m Meta) {
	p.meta = m
	if !slices.Contains(m.Remotes, p.remote.Peek()) {
		p.remote.Set(defaultRemoteName(m))
	}
	p.rebuildRows(m, true)
	p.rev.Set(p.rev.Peek() + 1)
}

func (a *app) refreshPushDialog() {
	p := a.dialogs().push
	a.refreshDialogMeta(&p.refresh, p.open, p.rev, p.rr, p.applyRefreshedMeta)
}

func (a *app) submitPushDialog() {
	p := a.dialogs().push
	if a.busyCount.Peek() > 0 {
		p.open.Set(true)
		return
	}
	if p.force.Peek() && len(p.selectedPlans(false)) == 0 {
		p.force.Set(false)
	}
	plans := p.selectedPlans(p.force.Peek())
	hasTags := false
	for _, r := range p.meta.Refs {
		if r.Kind == RefTag {
			hasTags = true
			break
		}
	}
	if msg := pushDialogBlockReason(p.remote.Peek(), plans, p.allTags.Peek(), hasTags); msg != "" {
		p.err.Set(msg)
		p.open.Set(true)
		return
	}
	p.err.Set("")
	p.open.Set(true)
	if p.force.Peek() {
		p.forceConfirm.Set(true)
		return
	}
	a.doPushDialogWrite()
}

func (a *app) doPushDialogWrite() {
	p := a.dialogs().push
	if a.busyCount.Peek() > 0 {
		p.open.Set(true)
		return
	}
	req := p.request()
	rr := p.rr
	a.runWrite("push", "推送中…", true, func() {
		p.open.Set(false)
		p.forceConfirm.Set(false)
		p.err.Set("")
		a.notifySuccess("已推送 " + req.Remote)
	}, func(ctx context.Context) error {
		err := a.hooks.pushWithOptions(ctx, a.svc, rr, req)
		if err != nil {
			a.post(func() { p.err.Set(readableError(err)) })
		}
		return err
	})
}

func (a *app) mountPushDialog() {
	p := a.dialogs().push
	urls := a.newRemoteURLsAsync(func() bool { return p.open.Get() })
	t := ui.Untrack(ui.Current().Theme)
	blocked := func() bool {
		_ = p.rev.Get()
		return a.busyCount.Get() > 0 ||
			pushDialogBlockReason(p.remote.Get(), p.selectedPlans(p.force.Get()), p.allTags.Get(), metaHasTags(p.meta)) != ""
	}
	a.dialogBase(p.open, "推送", 620, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.DynamicOn(func() int { return p.rev.Get() }, func(int) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(func() string { return "推送：" + p.meta.Branch.Name }).
						Style(s.FontSize(13), s.TextColor(t.Text))
					ui.Text("推送到仓库：").Style(s.FontSize(13), s.TextColor(t.Text))
					sel := ant.Select(p.remote, slices.Clone(p.meta.Remotes), ant.AriaLabel("推送到仓库"))
					sel.Style(s.Width(s.Fill))
					remoteURLsView(urls, p.remote)
					ant.Button("刷新分支列表", ant.OnClick(func() { a.refreshPushDialog() })).
						Disabled(func() bool { return p.refresh.busy.Get() || a.busyCount.Get() > 0 })
					ui.Show(func() bool { return p.refresh.busy.Get() }, func() {
						ui.Text("正在刷新分支…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
					ui.Show(func() bool { return p.refresh.err.Get() != "" }, func() {
						ui.Text(func() string { return p.refresh.err.Get() + "；点击“刷新分支列表”重试" }).
							Style(s.FontSize(12), s.TextColor(t.Danger))
					})
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("是否推送？").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(70))
				ui.Text("本地分支").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(130))
				ui.Text("远程分支").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(150))
				ui.Text("跟踪？").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.DynamicOn(func() int { return p.rev.Get() }, func(int) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for _, row := range p.rows {
						r := row
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							ant.Checkbox(r.checked, "", ant.AriaLabel("推送 "+r.local), ant.OnChange(func() {
								if len(p.selectedPlans(false)) == 0 {
									p.force.Set(false)
								}
							})).
								Style(s.Width(70))
							ui.Text(r.local).Style(s.Font("monospace"), s.FontSize(13), s.TextColor(t.Text), s.Width(130))
							rb := ant.TextInput(r.remoteBranch, ant.AriaLabel("远程分支 "+r.local), ant.Placeholder("远程分支"))
							rb.Style(s.Width(150))
							ant.Checkbox(r.track, "", ant.AriaLabel("跟踪 "+r.local))
						})
					}
				})
			})
			tagsBox := ant.Checkbox(p.allTags, "推送所有标签")
			tagsBox.Disabled(func() bool {
				_ = p.rev.Get()
				return !metaHasTags(p.meta)
			})
			ui.Show(func() bool {
				_ = p.rev.Get()
				return !metaHasTags(p.meta)
			}, func() {
				ui.Text("没有可推送的标签").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			force := ant.Checkbox(p.force, "强制推送（使用 --force-with-lease）")
			force.Disabled(func() bool {
				_ = p.rev.Get()
				return a.busyCount.Get() > 0 || len(p.selectedPlans(false)) == 0
			})
			ui.Show(func() bool { return p.force.Get() }, func() {
				ui.Text("强制推送仅使用 --force-with-lease 安全前缀策略（绝不使用裸 --force）：仅当远端分支仍与上次已知值一致时覆盖，并且需要二次确认。").
					Style(s.FontSize(12), s.TextColor(t.Warning))
			})
			ui.Text(func() string {
				plans := p.selectedPlans(p.force.Get())
				if len(plans) == 0 && !p.allTags.Get() {
					return "请选择至少一个要推送的分支"
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Show(func() bool { return p.err.Get() != "" }, func() {
				ui.Text(func() string { return p.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
		})
	},
		modalAction{label: "取消", onClick: func() { a.cancelDialogNetwork(p.open) },
			disabled: func() bool { return a.networkDialogCancelDisabled() }},
		modalAction{label: "推送", primary: true, onClick: func() { a.submitPushDialog() }, disabled: blocked},
	)
	// The force confirmation is a real second modal; the first Push click
	// never runs a network write when force is checked.
	a.dialogBase(p.forceConfirm, "确认强制推送", 460, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text("将仅使用 --force-with-lease 安全前缀策略推送所选分支（不使用裸 --force）；如果远端已被他人更新，推送会被拒绝。").
				Style(s.FontSize(13), s.TextColor(t.Text))
		})
	},
		modalAction{label: "取消", onClick: func() { p.forceConfirm.Set(false) }},
		modalAction{label: "确认强制推送", primary: true, danger: true, onClick: func() {
			p.forceConfirm.Set(false)
			a.doPushDialogWrite()
		}, disabled: func() bool { return a.busyCount.Get() > 0 }},
	)
}

// --- Fetch ------------------------------------------------------------------

type fetchDialogState struct {
	open       *ui.Signal[bool]
	rr         RepoInfo
	meta       Meta
	rev        *ui.Signal[int]
	allRemotes *ui.Signal[bool]
	prune      *ui.Signal[bool]
	tags       *ui.Signal[bool]
	err        *ui.Signal[string]
}

func newFetchDialogState() *fetchDialogState {
	return &fetchDialogState{
		open:       ui.NewSignal(false),
		rev:        ui.NewSignal(0),
		allRemotes: ui.NewSignal(true),
		prune:      ui.NewSignal(false),
		tags:       ui.NewSignal(false),
		err:        ui.NewSignal(""),
	}
}

func fetchDialogOptions(allRemotes, prune, tags bool) FetchOptions {
	return FetchOptions{AllRemotes: allRemotes, Prune: prune, Tags: tags}
}

func fetchDialogBlockReason(m Meta) string {
	if len(m.Remotes) == 0 {
		return "没有配置远程仓库"
	}
	return ""
}

func (a *app) openFetchDialog(m Meta) {
	if a.busyCount.Peek() > 0 {
		return
	}
	f := a.dialogs().fetch
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	f.meta, f.rr = m, rr
	f.allRemotes.Set(true)
	f.prune.Set(false)
	f.tags.Set(false)
	f.err.Set("")
	f.rev.Set(f.rev.Peek() + 1)
	f.open.Set(true)
}

func openFetchDialog(a *app, m Meta) { a.openFetchDialog(m) }

func (a *app) submitFetchDialog() {
	f := a.dialogs().fetch
	if a.busyCount.Peek() > 0 {
		f.open.Set(true)
		return
	}
	if msg := fetchDialogBlockReason(f.meta); msg != "" {
		f.err.Set(msg)
		f.open.Set(true)
		return
	}
	o := fetchDialogOptions(f.allRemotes.Peek(), f.prune.Peek(), f.tags.Peek())
	f.err.Set("")
	f.open.Set(true)
	rr := f.rr
	a.runWrite("fetch", "获取中…", true, func() {
		f.open.Set(false)
		f.err.Set("")
		a.notifySuccess("已获取远程更新")
	}, func(ctx context.Context) error {
		err := a.hooks.fetchWithOptions(ctx, a.svc, rr, o)
		if err != nil {
			a.post(func() { f.err.Set(readableError(err)) })
		}
		return err
	})
}

func (a *app) mountFetchDialog() {
	f := a.dialogs().fetch
	t := ui.Untrack(ui.Current().Theme)
	blocked := func() bool {
		_ = f.rev.Get()
		return a.busyCount.Get() > 0 || fetchDialogBlockReason(f.meta) != ""
	}
	a.dialogBase(f.open, "获取", 460, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ant.Checkbox(f.allRemotes, "从全部远端获取更新")
			ant.Checkbox(f.prune, "删掉所有远端现已不存在的跟踪分支")
			ant.Checkbox(f.tags, "获取所有标签")
			ui.DynamicOn(func() int { return f.rev.Get() }, func(int) {
				ui.Text(func() string {
					if len(f.meta.Remotes) == 0 {
						return "没有配置远程仓库"
					}
					return fmt.Sprintf("远程仓库：%s", strings.Join(f.meta.Remotes, "、"))
				}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			ui.Show(func() bool { return f.err.Get() != "" }, func() {
				ui.Text(func() string { return f.err.Get() }).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
		})
	},
		modalAction{label: "取消", onClick: func() { a.cancelDialogNetwork(f.open) },
			disabled: func() bool { return a.networkDialogCancelDisabled() }},
		modalAction{label: "确定", primary: true, onClick: func() { a.submitFetchDialog() }, disabled: blocked},
	)
}
