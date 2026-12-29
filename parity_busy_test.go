package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestParityDialogBusyDisablesControlsAndSubmits covers the SourceTree parity
// dialogs added in task 10. It first proves the UI disables their write
// controls while busy and that precondition validation would accept the input.
// It then checks the dialog submit handlers leave their prior error state
// untouched; without their early busy returns, valid input would clear that
// state before the shared runWrite busy guard silently returned.
func TestParityDialogBusyDisablesControlsAndSubmits(t *testing.T) {
	t.Run("clone", func(t *testing.T) {
		a, _ := newViewTestApp(appTestConfig())
		tt := ui.NewTester(a.view, 900, 600)
		t.Cleanup(tt.Close)
		waitTesterUntil(t, tt, "welcome", func() bool { return tt.HasText("克隆仓库…") })
		openCloneDialog(a, Meta{})
		st := a.dialogs().clone
		st.url.Set("https://example.invalid/org/repo.git")
		st.parent.Set(t.TempDir())
		st.dirName.Set("repo")
		tt.Frame()
		waitTesterUntil(t, tt, "valid clone", func() bool {
			info, ok := tt.AccessByRole(ui.RoleButton, "克隆")
			return ok && !info.Disabled
		})
		calls := 0
		a.hooks.cloneRepo = func(context.Context, *gitRunner, CloneRequest, func(string)) (RepoInfo, error) {
			calls++
			return RepoInfo{}, nil
		}
		a.busyCount.Set(1)
		tt.Frame()
		for _, label := range []string{"克隆", "选择…", "验证来源"} {
			info, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || !info.Disabled {
				t.Fatalf("clone %q control while busy: ok=%v disabled=%v", label, ok, info.Disabled)
			}
		}
		const sentinel = "busy - clone"
		st.err.Set(sentinel)
		a.submitClone()
		if calls != 0 || st.err.Peek() != sentinel {
			t.Fatalf("busy clone submit: calls=%d err=%q, want calls=0 err=%q", calls, st.err.Peek(), sentinel)
		}
	})

	t.Run("remote", func(t *testing.T) {
		meta := shellTestMeta()
		meta.Remotes = []string{"origin"}
		a, _, tt := dialogFixture(t, meta)
		a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
			return map[string]string{"origin": "https://example.invalid/origin.git"}, nil
		}
		a.openRemoteManager(a.dialogs().lastMeta)
		waitDialogUntil(t, tt, "remote manager", func() bool { return tt.HasText("删除远端 origin") })
		st := a.dialogs().remote
		st.name.Set("backup")
		st.url.Set("https://example.invalid/backup.git")
		tt.Frame()
		waitTesterUntil(t, tt, "valid remote add", func() bool {
			info, ok := tt.AccessByRole(ui.RoleButton, "添加远端")
			return ok && !info.Disabled
		})
		calls := 0
		a.hooks.addRemote = func(context.Context, *gitService, RepoInfo, string, string) error {
			calls++
			return nil
		}
		a.hooks.removeRemote = func(context.Context, *gitService, RepoInfo, string) error {
			calls++
			return nil
		}
		a.busyCount.Set(1)
		tt.Frame()
		for _, label := range []string{"添加远端", "删除远端 origin"} {
			info, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || !info.Disabled {
				t.Fatalf("remote %q control while busy: ok=%v disabled=%v", label, ok, info.Disabled)
			}
		}
		const sentinel = "busy - remote"
		st.err.Set(sentinel)
		a.submitAddRemote()
		if st.err.Peek() != sentinel {
			t.Fatalf("busy remote add cleared error state: %q", st.err.Peek())
		}
		a.submitRemoveRemote("origin")
		if calls != 0 || st.err.Peek() != sentinel {
			t.Fatalf("busy remote write: calls=%d err=%q, want calls=0 err=%q", calls, st.err.Peek(), sentinel)
		}
	})

	t.Run("git flow", func(t *testing.T) {
		meta := shellTestMeta()
		for _, name := range []string{"master", "develop", "feature/done"} {
			meta.Refs = append(meta.Refs, Ref{Kind: RefLocalBranch, Name: name, FullName: "refs/heads/" + name})
		}
		a, _, tt := dialogFixture(t, meta)
		cfg := gitFlowTestConfig()
		cfg.Initialized = true
		a.hooks.loadGitFlowConfig = func(context.Context, *gitRunner, RepoInfo) (GitFlowConfig, error) {
			return cfg, nil
		}
		clickRoleButton(t, tt, "Git工作流")
		st := a.dialogs().gitFlow
		waitDialogUntil(t, tt, "valid Git Flow loaded", func() bool {
			return st.open.Peek() && st.loadedRev == st.rev.Peek() && st.cfg.Initialized &&
				tt.HasText("开始分支") && tt.HasText("完成分支")
		})
		st.suffix.Set("next")
		st.finishBranch.Set("feature/done")
		tt.Frame()
		tt.Frame()
		initCfg := gitFlowConfigFromInputs(st.master.Peek(), st.develop.Peek(),
			st.featurePrefix.Peek(), st.releasePrefix.Peek(), st.hotfixPrefix.Peek(), st.versionTagPrefix.Peek())
		if reason := gitFlowInitReason(initCfg, st.meta); reason != "" {
			t.Fatalf("test fixture init precondition: %s", reason)
		}
		if reason := gitFlowStartReason(st.cfg, st.meta, GitFlowFeature, st.suffix.Peek()); reason != "" {
			t.Fatalf("test fixture start precondition: %s", reason)
		}
		if reason := gitFlowFinishReason(st.cfg, st.meta, GitFlowFeature, st.finishBranch.Peek()); reason != "" {
			t.Fatalf("test fixture finish precondition: %s", reason)
		}
		for _, label := range []string{"开始分支", "完成分支"} {
			info, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || info.Disabled {
				t.Fatalf("Git Flow %q should start enabled: ok=%v disabled=%v", label, ok, info.Disabled)
			}
		}
		calls := 0
		a.hooks.initGitFlow = func(context.Context, *gitService, RepoInfo, GitFlowConfig) error {
			calls++
			return nil
		}
		a.hooks.startGitFlow = func(context.Context, *gitService, RepoInfo, GitFlowConfig, GitFlowKind, string) error {
			calls++
			return nil
		}
		a.hooks.finishGitFlow = func(context.Context, *gitService, RepoInfo, GitFlowConfig, GitFlowKind, string) error {
			calls++
			return nil
		}
		a.busyCount.Set(1)
		tt.Frame()
		for _, label := range []string{"开始分支", "完成分支"} {
			info, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || !info.Disabled {
				t.Fatalf("Git Flow %q should be disabled while busy: ok=%v disabled=%v", label, ok, info.Disabled)
			}
		}
		const sentinel = "busy - gitflow"
		for _, submit := range []func(){a.submitGitFlowInit, a.submitGitFlowStart, a.submitGitFlowFinish} {
			st.err.Set(sentinel)
			submit()
			if st.err.Peek() != sentinel {
				t.Fatalf("Git Flow submit cleared error state while busy: %q", st.err.Peek())
			}
		}
		if calls != 0 {
			t.Fatalf("busy Git Flow started %d write hook(s)", calls)
		}
	})
}

// The hunk buttons have their own busy-disabled bindings; keep them visible
// and disabled even when no central write is already in flight.
func TestParityHunkButtonsDisabledWhileBusy(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	if err := f.tt.Click("main.go"); err != nil {
		t.Fatalf("click file: %v", err)
	}
	waitTesterUntil(t, f.tt, "hunk loaded", func() bool { return f.tt.HasText("差异块 (1)") })
	for _, label := range []string{"暂存此块", "丢弃此块"} {
		info, ok := f.tt.AccessByRole(ui.RoleButton, label)
		if !ok || info.Disabled {
			t.Fatalf("hunk %q should start enabled: ok=%v disabled=%v", label, ok, info.Disabled)
		}
	}
	f.a.busyCount.Set(1)
	f.tt.Frame()
	for _, label := range []string{"暂存此块", "丢弃此块"} {
		info, ok := f.tt.AccessByRole(ui.RoleButton, label)
		if !ok || !info.Disabled {
			t.Fatalf("hunk %q should be disabled while busy: ok=%v disabled=%v", label, ok, info.Disabled)
		}
	}
}
