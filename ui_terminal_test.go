package main

import (
	"errors"
	"strings"
	"testing"
)

func TestTerminalAndExplorerUseRepoRootViaInjectedHooks(t *testing.T) {
	a, _, tt := dialogFixture(t, shellTestMeta())
	meta := a.dialogs().lastMeta
	if meta.Repo.Root == "" {
		t.Fatal("fixture has no repository root")
	}

	var terminalDir, explorerDir string
	oldTerminal, oldExplorer := openTerminalFunc, openExplorerFunc
	openTerminalFunc = func(dir string) error { terminalDir = dir; return nil }
	openExplorerFunc = func(dir string) error { explorerDir = dir; return nil }
	t.Cleanup(func() { openTerminalFunc, openExplorerFunc = oldTerminal, oldExplorer })

	// Toolbar/menu availability is controlled by the installed hook variable.
	if openTerminalRepo == nil {
		t.Fatal("production terminal hook was not installed")
	}
	oldRepoHook := openTerminalRepo
	openTerminalRepo = func(a *app, root string) { a.openTerminalAtRepo(root) }
	t.Cleanup(func() { openTerminalRepo = oldRepoHook })

	if err := tt.Click("工具(T)"); err != nil {
		t.Fatalf("open tools menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("命令行模式"); err != nil {
		t.Fatalf("click menu terminal: %v", err)
	}
	tt.Frame()
	if terminalDir != meta.Repo.Root {
		t.Fatalf("terminal dir = %q, want repo root %q", terminalDir, meta.Repo.Root)
	}

	a.openExplorerRepo(meta)
	if explorerDir != meta.Repo.Root {
		t.Fatalf("explorer dir = %q, want repo root %q", explorerDir, meta.Repo.Root)
	}
}

func TestTerminalAndExplorerEmptyRootAndErrors(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	oldTerminal, oldExplorer := openTerminalFunc, openExplorerFunc
	calls := 0
	fail := false
	openTerminalFunc = func(dir string) error {
		calls++
		if fail {
			return errors.New("simulated no terminal")
		}
		return nil
	}
	openExplorerFunc = func(dir string) error {
		if fail {
			return errors.New("simulated no explorer")
		}
		return nil
	}
	t.Cleanup(func() { openTerminalFunc, openExplorerFunc = oldTerminal, oldExplorer })

	a.openTerminalAtRepo("")
	if calls != 0 {
		t.Fatalf("empty root launched terminal: calls=%d", calls)
	}
	fail = true
	a.openTerminalAtRepo("C:/repo")
	if !strings.Contains(a.lastNotice.Peek(), "无法打开终端") {
		t.Fatalf("terminal failure notice = %q", a.lastNotice.Peek())
	}
	a.openExplorerRepo(Meta{Repo: fakeRepo("C:/repo")})
	if !strings.Contains(a.lastNotice.Peek(), "无法打开资源管理器") {
		t.Fatalf("explorer failure notice = %q", a.lastNotice.Peek())
	}
}
