package main

import (
	"context"
	"errors"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (st *submoduleUpdateDialogState) appendError(reason string) {
	st.errors.Set(append(st.errors.Peek(), reason))
}

type submoduleUpdateDialogState struct {
	open     *ui.Signal[bool]
	path     *ui.Signal[string]
	err      *ui.Signal[string]
	errors   *ui.Signal[[]string]
	repoInfo RepoInfo
	subPath  string
}

func newSubmoduleUpdateDialogState() *submoduleUpdateDialogState {
	return &submoduleUpdateDialogState{
		open:   ui.NewSignal(false),
		path:   ui.NewSignal(""),
		err:    ui.NewSignal(""),
		errors: ui.NewSignalFunc([]string(nil), nil),
	}
}

func validateSubmoduleUpdate(row Submodule, known []Submodule, busy, readOnly bool) string {
	if busy {
		return "正在执行其他写操作"
	}
	if readOnly {
		return "分离 HEAD 时无法更新子模块，请先检出分支"
	}
	for _, sub := range known {
		if sub.Path == row.Path {
			return ""
		}
	}
	return "子模块已不在当前仓库，请刷新后重试"
}

func (a *app) openSubmoduleUpdate(rr RepoInfo, subPath string) {
	if a.busyCount.Peek() > 0 {
		a.notifyWarning(busyMenuReason(true))
		return
	}
	path, err := submoduleUpdateTarget("update-submodule", subPath, []Submodule{{Path: subPath}})
	if err != nil {
		a.showErrorDialog("更新子模块", err)
		return
	}
	a.writeSubmoduleUpdate(submoduleUpdateRequest{repo: rr, path: path}, false, func() {
		st := a.dialogs().submodule
		st.repoInfo, st.subPath = rr, path
		st.path.Set(path)
		st.open.Set(true)
	})
}

func (a *app) openSubmoduleUpdateError(st *submoduleUpdateDialogState, reason string) {
	st.errors.Set(append(st.errors.Peek(), reason))
	st.open.Set(true)
}

func updateSubmoduleError(err error) string {
	spec := explainGitError("更新子模块", err, "")
	if spec.Summary != "" {
		return spec.Summary
	}
	return err.Error()
}

func (a *app) writeSubmoduleUpdate(request submoduleUpdateRequest, open bool, before func()) {
	if a.busyCount.Peek() > 0 {
		a.notifyWarning(busyMenuReason(true))
		return
	}
	d := a.dialogs().submodule
	d.err.Set("")
	d.errors.Set([]string{})
	if before != nil {
		before()
	}
	d.open.Set(true)
	a.runWriteResult("update-submodule", "更新子模块中…", false, func(err error, same bool) {
		if !same {
			if err != nil {
				a.notifyWarning("更新子模块失败（" + firstLine(request.repo.Name) + "）：" + readableError(err))
			}
			return
		}
		if err != nil {
			if errors.Is(err, context.Canceled) {
				a.notifyInfo("已取消")
				return
			}
			d.appendError(updateSubmoduleError(err))
			return
		}
		d.open.Set(false)
		a.notifySuccess("已更新子模块 " + request.path)
	}, func(ctx context.Context) error {
		return a.hooks.updateSubmodule(ctx, a.svc, request.repo, request.path)
	})
	if open {
		d.open.Set(true)
	}
}

type submoduleUpdateRequest struct {
	repo RepoInfo
	path string
}

func (a *app) mountSubmoduleUpdateDialog() {
	st := a.dialogs().submodule
	t := ui.Untrack(ui.Current().Theme)
	a.dialogBase(st.open, "更新子模块", 560, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text(st.path).Style(s.Font("monospace"), s.TextColor(t.Text), s.Width(s.Fill))
			ui.Text("检出父仓库记录的提交。不会升级子模块中的额外提交，也不会提交父仓库的变更。开始时检查状态；若子模块有本地更改，Git 可能拒绝并保留错误。").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ui.Show(func() bool { return len(st.errors.Get()) > 0 }, func() {
				ui.For(st.errors, func(line string) string { return line }, func(line string) {
					ui.Text(line).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
				})
			})
		})
	}, modalAction{label: "取消", autoFocus: true, onClick: func() {
		if a.busyCount.Peek() == 0 {
			st.open.Set(false)
		}
	}},
		modalAction{label: "更新子模块", primary: true, onClick: func() {
			request := submoduleUpdateRequest{repo: st.repoInfo, path: st.subPath}
			a.writeSubmoduleUpdate(request, true, nil)
		}, autoFocus: true, disabled: func() bool { return a.busyCount.Get() > 0 }})
}

func (a *app) confirmSubmoduleUpdate(rr RepoInfo, subPath string) {
	st := a.dialogs().submodule
	if a.busyCount.Peek() > 0 {
		a.openSubmoduleUpdateError(st, busyMenuReason(true))
		return
	}
	request := submoduleUpdateRequest{repo: rr, path: subPath}
	st.repoInfo, st.subPath = rr, subPath
	a.writeSubmoduleUpdate(request, false, func() {
		st.path.Set(subPath)
		st.open.Set(true)
	})
}
