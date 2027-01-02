package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// branchDeleteRow is one real ref shown by the Branch dialog's delete tab.
// Current branch rows stay visible but cannot be selected or deleted.
type branchDeleteRow struct {
	Name    string
	Kind    RefKind
	Remote  string
	Branch  string
	Current bool
	checked *ui.Signal[bool]
}

func buildBranchDeleteRows(m Meta) []branchDeleteRow {
	var local, remote []branchDeleteRow
	for _, ref := range m.Refs {
		current := ref.Current || (ref.Kind == RefLocalBranch && !m.Branch.Detached && ref.Name == m.Branch.Name)
		switch ref.Kind {
		case RefLocalBranch:
			local = append(local, branchDeleteRow{
				Name: ref.Name, Kind: RefLocalBranch, Branch: ref.Name,
				Current: current, checked: ui.NewSignal(false),
			})
		case RefRemoteBranch:
			rem, branch, ok := dialogRemoteBranchParts(ref, m.Remotes)
			if !ok {
				continue
			}
			remote = append(remote, branchDeleteRow{
				Name: rem + "/" + branch, Kind: RefRemoteBranch, Remote: rem, Branch: branch,
				Current: current, checked: ui.NewSignal(false),
			})
		}
	}
	sort.SliceStable(local, func(i, j int) bool { return local[i].Name < local[j].Name })
	sort.SliceStable(remote, func(i, j int) bool { return remote[i].Name < remote[j].Name })
	return append(local, remote...)
}

func selectedBranchDeleteRows(rows []branchDeleteRow) []branchDeleteRow {
	var out []branchDeleteRow
	for _, row := range rows {
		if !row.Current && row.checked.Get() {
			out = append(out, row)
		}
	}
	return out
}

func branchDeleteBlockReason(selected int) string {
	if selected == 0 {
		return "请选择至少一个要删除的分支"
	}
	return ""
}

// openDeleteBranchDialog is the sidebar "删除分支…" entry. It opens the same
// two-tab Branch dialog on its delete tab with the clicked local branch
// checked, rather than keeping a separate one-off confirmation path.
func openDeleteBranchDialog(a *app, name string) {
	if a.busyCount.Peek() > 0 || strings.TrimSpace(name) == "" {
		return
	}
	d := a.dialogs()
	m := d.lastMeta
	if m.Repo.Root == "" {
		m = Meta{Repo: a.repoInfo.Peek(), Branch: d.lastMeta.Branch}
	}
	prepareBranchDialog(d, m)
	b := d.branch
	b.tab.Set(1)
	for _, row := range b.deleteRows {
		if row.Kind == RefLocalBranch && (row.Name == name || row.Branch == name) {
			row.checked.Set(true)
		}
		if row.Kind == RefRemoteBranch && row.Name == name {
			row.checked.Set(true)
		}
	}
	b.open.Set(true)
}

func (a *app) submitDeleteBranchDialog() {
	b := a.dialogs().branch
	if a.busyCount.Peek() > 0 {
		b.open.Set(true)
		return
	}
	rows := selectedBranchDeleteRows(b.deleteRows)
	if reason := branchDeleteBlockReason(len(rows)); reason != "" {
		b.deleteErr.Set(reason)
		b.open.Set(true)
		return
	}
	b.deleteErr.Set("")
	b.open.Set(true)
	rr := b.rr
	force := b.forceDelete.Peek()
	hasRemote := false
	for _, row := range rows {
		if row.Kind == RefRemoteBranch {
			hasRemote = true
		}
	}
	a.runWriteResult("delete-branch", "删除分支中…", hasRemote, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("delete-branch", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(b.open, b.deleteErr, "删除分支", err)
			return
		}
		b.open.Set(false)
		b.deleteErr.Set("")
		if len(rows) == 1 {
			if rows[0].Kind == RefRemoteBranch {
				a.notifySuccess("已删除远端分支 " + rows[0].Name)
			} else {
				a.notifySuccess("已删除分支 " + rows[0].Name)
			}
		} else {
			a.notifySuccess(fmt.Sprintf("已删除所选的 %d 个分支", len(rows)))
		}
	}, func(ctx context.Context) error {
		for _, row := range rows {
			if row.Kind == RefLocalBranch {
				err := a.hooks.deleteBranch(ctx, a.svc, rr, row.Branch, force)
				if err != nil {
					if kind, _ := gitErrorKind(err); kind == ErrBranchUnmerged {
						return fmt.Errorf("分支 %s 尚未合并到当前分支，勾选“忽略合并状态强行删除”后再试", row.Branch)
					}
					return fmt.Errorf("删除分支 %s 失败：%w", row.Branch, err)
				}
				continue
			}
			if err := a.hooks.deleteRemoteBranch(ctx, a.svc, rr, row.Remote, row.Branch); err != nil {
				return fmt.Errorf("删除远端分支 %s 失败：%w", row.Name, err)
			}
		}
		return nil
	})
}
