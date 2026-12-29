package main

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
)

// commitObjectProbe is the shared asynchronous existence check for the
// Branch and Tag dialogs' "specified commit" input. A report carries a
// sequence number and the exact (repo, rev) pair it checked, so a late
// result can never overwrite a newer edit, a reopened dialog or another tab.
type commitObjectProbe struct {
	state    *ui.Signal[string] // idle | loading | ok | error
	detail   *ui.Signal[string]
	seq      int
	rev      string
	repoRoot string
}

type commitProbeKey struct {
	Open     bool
	RepoRoot string
	Kind     string
	Rev      string
}

func newCommitObjectProbe() commitObjectProbe {
	return commitObjectProbe{
		state:  ui.NewSignal("idle"),
		detail: ui.NewSignal(""),
	}
}

func (p *commitObjectProbe) clear() {
	p.seq++
	p.rev, p.repoRoot = "", ""
	p.state.Set("idle")
	p.detail.Set("")
}

// reason is empty only when rev is empty (the syntax validator owns that
// message) or the current repo+rev has a successful probe.
func commitProbeReason(p *commitObjectProbe, rev, repoRoot string) string {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return ""
	}
	if p.rev != rev || p.repoRoot != repoRoot {
		return "正在校验指定的提交…"
	}
	switch p.state.Get() {
	case "ok":
		return ""
	case "error":
		if msg := p.detail.Get(); msg != "" {
			return msg
		}
		return "指定的提交不存在或不是提交对象：" + rev
	default:
		return "正在校验指定的提交…"
	}
}

func commitProbeFailureMessage(rev string, err error) string {
	kind, isGitError := gitErrorKind(err)
	if kind == ErrCanceled || errors.Is(err, context.Canceled) {
		return "校验指定提交已取消，请重试"
	}
	if isGitError && kind == ErrGit {
		return "指定的提交不存在或不是提交对象：" + rev
	}
	return "校验指定提交失败：" + readableError(err)
}

func (a *app) refreshCommitObjectProbe(p *commitObjectProbe, rr RepoInfo, rev string) {
	rev = strings.TrimSpace(rev)
	p.seq++
	seq := p.seq
	p.rev, p.repoRoot = rev, rr.Root
	if _, err := checkedRevisionArg("verify-commit", rev); err != nil {
		p.detail.Set("指定的提交无效：请输入提交哈希或引用")
		p.state.Set("error")
		return
	}
	gen := a.repoGen.Peek()
	p.detail.Set("")
	p.state.Set("loading")
	go func() {
		err := a.hooks.verifyCommit(a.backgroundCtx, a.runner, rr, rev)
		a.post(func() {
			if seq != p.seq || p.rev != rev || p.repoRoot != rr.Root || gen != a.repoGen.Peek() {
				return
			}
			if err != nil {
				p.detail.Set(commitProbeFailureMessage(rev, err))
				p.state.Set("error")
				return
			}
			p.state.Set("ok")
			p.detail.Set("")
		})
	}()
}
