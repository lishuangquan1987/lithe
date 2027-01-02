package main

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func gitFlowRefreshFixture(t *testing.T, initial GitFlowConfig) (*app, *ui.Tester, *atomic.Int32) {
	t.Helper()
	meta := shellTestMeta()
	meta.Branch.Name = "develop"
	a, _, tt := dialogFixture(t, meta)
	reads := &atomic.Int32{}
	a.hooks.loadGitFlowConfig = func(context.Context, *gitRunner, RepoInfo) (GitFlowConfig, error) {
		return initial, nil
	}
	return a, tt, reads
}

func gitFlowRefreshConfig() GitFlowConfig {
	return GitFlowConfig{Initialized: true, Master: "master", Develop: "develop",
		FeaturePrefix: "feature/", ReleasePrefix: "release/", HotfixPrefix: "hotfix/"}
}

func TestGitFlowAutomaticRefreshKeepsFormAndShowsPending(t *testing.T) {
	a, tt, reads := gitFlowRefreshFixture(t, gitFlowRefreshConfig())
	started, release := make(chan struct{}), make(chan struct{})
	a.hooks.loadGitFlowConfig = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (GitFlowConfig, error) {
		if reads.Add(1) == 1 {
			return gitFlowRefreshConfig(), nil
		}
		close(started)
		select {
		case <-release:
			return gitFlowRefreshConfig(), nil
		case <-ctx.Done():
			return GitFlowConfig{}, ctx.Err()
		}
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow loaded", func() bool { return tt.HasText("开始分支") })
	a.refreshNow()
	<-started
	waitTesterUntil(t, tt, "Git Flow refresh pending", func() bool { return tt.HasText("正在刷新 Git Flow 配置…") })
	if !tt.HasText("开始分支") || !tt.HasText("Git Flow 已初始化") {
		t.Fatalf("Git Flow refresh hid existing form; texts=%q", tt.Texts())
	}
	close(release)
	waitTesterUntil(t, tt, "Git Flow refresh settled", func() bool { return !tt.HasText("正在刷新 Git Flow 配置…") })
	if !tt.HasText("开始分支") {
		t.Fatalf("Git Flow form went missing after refresh; texts=%q", tt.Texts())
	}
}

func TestGitFlowStaleRefreshDoesNotReplaceNewerResult(t *testing.T) {
	a, tt, reads := gitFlowRefreshFixture(t, gitFlowRefreshConfig())
	olderStarted, olderRelease := make(chan struct{}), make(chan struct{})
	a.hooks.loadGitFlowConfig = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (GitFlowConfig, error) {
		switch reads.Add(1) {
		case 1:
			return gitFlowRefreshConfig(), nil
		case 2:
			close(olderStarted)
			<-olderRelease
			return gitFlowRefreshConfig(), nil
		default:
			next := gitFlowRefreshConfig()
			next.HotfixPrefix = "urgent/"
			return next, nil
		}
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow loaded", func() bool { return tt.HasText("开始分支") })
	a.refreshNow()
	<-olderStarted
	waitTesterUntil(t, tt, "first refresh pending", func() bool { return tt.HasText("正在刷新 Git Flow 配置…") })
	a.refreshNow()
	waitTesterUntil(t, tt, "new refresh rendered", func() bool { return tt.HasText("hotfix：urgent/") })
	close(olderRelease)
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	if !tt.HasText("hotfix：urgent/") || tt.HasText("正在刷新 Git Flow 配置…") {
		t.Fatalf("late stale refresh overwrote latest config or kept pending; texts=%q", tt.Texts())
	}
}

func TestGitFlowPendingRefreshFailureKeepsActionableRetry(t *testing.T) {
	a, tt, reads := gitFlowRefreshFixture(t, gitFlowRefreshConfig())
	started, release := make(chan struct{}), make(chan struct{})
	a.hooks.loadGitFlowConfig = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (GitFlowConfig, error) {
		switch reads.Add(1) {
		case 1:
			return gitFlowRefreshConfig(), nil
		case 2:
			close(started)
			<-release
			return GitFlowConfig{}, fmt.Errorf("配置读取失败")
		default:
			next := gitFlowRefreshConfig()
			next.HotfixPrefix = "urgent/"
			return next, nil
		}
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow loaded", func() bool { return tt.HasText("开始分支") })
	a.refreshNow()
	<-started
	waitTesterUntil(t, tt, "refresh pending", func() bool { return tt.HasText("正在刷新 Git Flow 配置…") })
	close(release)
	waitTesterUntil(t, tt, "retry after failed refresh", func() bool {
		return tt.HasText("配置读取失败") && tt.HasText("重试") && !tt.HasText("正在刷新 Git Flow 配置…")
	})
	later, ok := tt.Find("重试")
	if !ok || later.Y <= 0 {
		t.Fatalf("failure retry is not painted inside the dialog; bounds=%+v ok=%v", later, ok)
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("refresh failure lost retry: %v", err)
	}
	waitTesterUntil(t, tt, "recovered form", func() bool {
		return reads.Load() >= 3 && tt.HasText("hotfix：urgent/") && !tt.HasText("配置读取失败") && !tt.HasText("正在刷新 Git Flow 配置…")
	})
}

func TestGitFlowRefreshedConfigPersistsAcrossDialogClose(t *testing.T) {
	a, tt, reads := gitFlowRefreshFixture(t, gitFlowRefreshConfig())
	a.hooks.loadGitFlowConfig = func(context.Context, *gitRunner, RepoInfo) (GitFlowConfig, error) {
		next := gitFlowRefreshConfig()
		if reads.Add(1) > 1 {
			next.FeaturePrefix = "work/"
		}
		return next, nil
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow loaded", func() bool { return tt.HasText("开始分支") })
	a.refreshNow()
	waitTesterUntil(t, tt, "refresh rendered", func() bool { return tt.HasText("feature：work/") })
	if tt.HasText("正在刷新 Git Flow 配置…") {
		t.Fatal("completed refresh left a pending message")
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	waitTesterUntil(t, tt, "closed", func() bool { return !a.dialogs().gitFlow.open.Peek() })
	clickRoleButton(t, tt, "Git工作流")
	waitTesterUntil(t, tt, "reopened", func() bool {
		return a.dialogs().gitFlow.open.Peek() && tt.HasText("feature：work/") && !tt.HasText("正在刷新 Git Flow 配置…")
	})
}

func TestGitFlowRefreshClearsPendingOnClose(t *testing.T) {
	a, tt, reads := gitFlowRefreshFixture(t, gitFlowRefreshConfig())
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	a.hooks.loadGitFlowConfig = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (GitFlowConfig, error) {
		if reads.Add(1) == 1 {
			return gitFlowRefreshConfig(), nil
		}
		close(started)
		select {
		case <-release:
			return gitFlowRefreshConfig(), nil
		case <-ctx.Done():
			return GitFlowConfig{}, ctx.Err()
		}
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow loaded", func() bool { return tt.HasText("开始分支") })
	a.refreshNow()
	<-started
	waitTesterUntil(t, tt, "pending", func() bool { return tt.HasText("正在刷新 Git Flow 配置…") })
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	waitTesterUntil(t, tt, "closed without pending toast", func() bool {
		return !a.dialogs().gitFlow.open.Peek() && !tt.HasText("正在刷新 Git Flow 配置…")
	})
}

func TestGitFlowSupersededRefreshDoesNotClearCurrentPending(t *testing.T) {
	a, tt, reads := gitFlowRefreshFixture(t, gitFlowRefreshConfig())
	oldReturned, oldRelease, newStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var oldOnce sync.Once
	a.hooks.loadGitFlowConfig = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (GitFlowConfig, error) {
		switch reads.Add(1) {
		case 1:
			return gitFlowRefreshConfig(), nil
		case 2:
			oldOnce.Do(func() { close(newStarted) })
			<-oldRelease
			return gitFlowRefreshConfig(), nil
		default:
			<-ctx.Done()
			oldOnce.Do(func() { close(oldReturned) })
			return GitFlowConfig{}, ctx.Err()
		}
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow loaded", func() bool { return tt.HasText("开始分支") })
	a.refreshNow()
	waitTesterUntil(t, tt, "first request started", func() bool {
		select {
		case <-newStarted:
			return true
		default:
			return false
		}
	})
	a.refreshNow()
	waitTesterUntil(t, tt, "current refresh pending", func() bool { return reads.Load() >= 3 && tt.HasText("正在刷新 Git Flow 配置…") })
	close(oldRelease)
	for i := 0; i < 30; i++ {
		tt.Frame()
		if reads.Load() >= 3 {
			break
		}
	}
	if reads.Load() < 3 {
		t.Fatalf("newer request not started; reads=%d", reads.Load())
	}
	for i := 0; i < 12; i++ {
		tt.Frame()
	}
	if !tt.HasText("正在刷新 Git Flow 配置…") {
		t.Fatalf("superseded first refresh ended the newer pending cue; texts=%q", tt.Texts())
	}
}
