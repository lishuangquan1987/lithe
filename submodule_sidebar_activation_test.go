package main

import (
	"context"
	"strings"
	"testing"
)

func TestSubmoduleSidebarDoubleClickIsReadOnly(t *testing.T) {
	m := sidebarTestMeta()
	m.Submodules = []Submodule{{Path: "vendor/lib"}}
	a, _, q := newAppTestEnv(t, appTestConfig())
	a.hooks.updateSubmodule = func(context.Context, *gitService, RepoInfo, string) error {
		t.Error("readonly submodule double-click started an update")
		return nil
	}
	defer func() {
		q.waitFor(t, "submodule update check", func() bool { return !a.activeWrite })
		if t.Failed() {
			q.drain()
		}
	}()
	rows := buildSidebarRows(m)
	a.sidebarDoubleClick(m, rows[sidebarRowsForPick(rows, "sm:vendor/lib")])
	q.drain()
	if a.dialogs().submodule.open.Peek() || strings.Contains(a.lastNotice.Peek(), "已更新子模块") {
		t.Fatal("readonly submodule double-click opened the update dialog")
	}
	if a.busyCount.Peek() != 0 || a.activeWrite || a.sidebarPick.Peek() != "" {
		t.Fatalf("readonly submodule double-click changed busy/pick: busy=%d active=%v pick=%q", a.busyCount.Peek(), a.activeWrite, a.sidebarPick.Peek())
	}
}
