package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWelcomeOpeningUnlistedRepoShowsWaitThenRestores(t *testing.T) {
	dir := filepath.Clean("/repo/not-in-recent")
	a, _ := newViewTestApp(appTestConfig())
	started, release := make(chan struct{}), make(chan struct{})
	a.hooks.chooseDir = func() (string, bool) { return dir, true }
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		close(started)
		<-release
		return RepoInfo{}, fmt.Errorf("模拟打开失败")
	}
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	clickRoleButton(t, tt, "打开仓库…")
	waitTesterUntil(t, tt, "new path opening", func() bool { return a.openBusy.Peek() && anyDisabledButton(tt, "打开仓库…") })
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	if a.repoPath.Peek() == "" && !tt.HasText("正在打开仓库…") {
		t.Fatalf("opening an unlisted path has no wait message; texts=%q", tt.Texts())
	}
	<-started
	close(release)
	waitTesterUntil(t, tt, "failed open", func() bool { return !a.openBusy.Peek() && tt.HasText("模拟打开失败") })
	if tt.HasText("正在打开仓库…") || anyDisabledButton(tt, "打开仓库…") {
		t.Fatalf("opening wait survived failure; texts=%q", tt.Texts())
	}
}

func TestIdentityReloadShowsWaitAndKeepsPreviousIdentity(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	started, release := make(chan struct{}), make(chan struct{})
	f.a.hooks.loadAuthorIdentity = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (AuthorIdentity, error) {
		close(started)
		select {
		case <-release:
			return AuthorIdentity{Name: "New Author", Email: "new@example.invalid"}, nil
		case <-ctx.Done():
			return AuthorIdentity{}, ctx.Err()
		}
	}
	f.a.reloadAuthorIdentity()
	<-started
	waitTesterUntil(t, f.tt, "identity pending", func() bool { return f.tt.HasText("正在刷新作者身份…") })
	if !f.tt.HasText("Lithe Test <lithe-test@example.invalid>") {
		t.Fatalf("pending identity hid the previous identity; texts=%q", f.tt.Texts())
	}
	if !anyDisabledButton(f.tt, "提交") {
		t.Fatalf("commit stayed enabled while identity was loading; texts=%q", f.tt.Texts())
	}
	close(release)
	waitTesterUntil(t, f.tt, "identity refreshed", func() bool { return f.tt.HasText("New Author <new@example.invalid>") })
	if f.tt.HasText("正在刷新作者身份…") {
		t.Fatalf("identity wait survived completion; texts=%q", f.tt.Texts())
	}
}
