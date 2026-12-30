package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRemoteValidation(t *testing.T) {
	for _, good := range []string{"origin", "upstream", "remote_1"} {
		if msg := remoteNameError(good); msg != "" {
			t.Fatalf("remote name %q rejected: %s", good, msg)
		}
	}
	for _, bad := range []string{"", "bad name", "-oops", "a..b", "x:y"} {
		if msg := remoteNameError(bad); msg == "" {
			t.Fatalf("remote name %q accepted", bad)
		}
	}
	for _, good := range []string{"https://example.invalid/org/repo.git", "ssh://git@example.invalid/repo", "git@host:org/repo.git", "C:\\repos\\mirror.git", "./mirror.git"} {
		if msg := remoteURLError(good); msg != "" {
			t.Fatalf("URL %q rejected: %s", good, msg)
		}
	}
	for _, bad := range []string{"", "just-a-word", "https:///no-host", "--upload-pack=evil", "https://x.test/a b", "javascript:alert(1)"} {
		if msg := remoteURLError(bad); msg == "" {
			t.Fatalf("URL %q accepted", bad)
		}
	}
	if msg := remoteManagerAddReason("origin", "https://example.invalid/x", Meta{Remotes: []string{"origin"}}); !strings.Contains(msg, "已存在") {
		t.Fatalf("duplicate remote reason = %q", msg)
	}
}

func TestRemoteAddRemoveRealGit(t *testing.T) {
	root := newTestRepo(t)
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	branchesBefore := testGit(t, root, "branch", "--format=%(refname:short)")

	if err := svc.AddRemote(ctx, rr, "backup", "https://bob:s3cr3t@example.invalid/lithe.git"); err != nil {
		t.Fatalf("AddRemote: %v", err)
	}
	if got := testGit(t, root, "remote"); got != "backup" {
		t.Fatalf("remote list after add = %q", got)
	}
	urls, err := svc.RemoteURLs(ctx, rr)
	if err != nil {
		t.Fatalf("RemoteURLs: %v", err)
	}
	if strings.Contains(urls["backup"], "s3cr3t") || strings.Contains(urls["backup"], "bob:") {
		t.Fatalf("RemoteURLs leaked credentials: %q", urls["backup"])
	}
	if !strings.Contains(urls["backup"], "example.invalid") {
		t.Fatalf("RemoteURLs lost destination: %q", urls["backup"])
	}
	if err := svc.AddRemote(ctx, rr, "bad name", "https://example.invalid/x.git"); err == nil {
		t.Fatal("invalid remote name accepted")
	}
	if err := svc.AddRemote(ctx, rr, "backup", "not-a-url"); err == nil {
		t.Fatal("invalid remote URL accepted")
	}
	if got := testGit(t, root, "remote"); got != "backup" {
		t.Fatalf("failed adds changed remotes: %q", got)
	}
	if err := svc.RemoveRemote(ctx, rr, "backup"); err != nil {
		t.Fatalf("RemoveRemote: %v", err)
	}
	if got := testGit(t, root, "remote"); got != "" {
		t.Fatalf("remote list after remove = %q", got)
	}
	if got := testGit(t, root, "branch", "--format=%(refname:short)"); got != branchesBefore {
		t.Fatalf("local branches changed after remote remove: %q, want %q", got, branchesBefore)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Fatalf("current branch changed: %q", got)
	}
}

func TestRemoteManagerDialogListsRedactedAndAddsRemoves(t *testing.T) {
	meta := remoteDialogTestMeta()
	meta.Remotes = []string{"origin"}
	a, _, tt := dialogFixture(t, meta)
	manager := a.dialogs().remote
	m := a.dialogs().lastMeta
	m.Remotes = []string{"origin"}
	urls := map[string]string{
		"origin": "https://user:verysecret@example.invalid/lithe.git",
	}
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		out := make(map[string]string, len(urls))
		for k, v := range urls {
			out[k] = v
		}
		return out, nil
	}
	var added []string
	var removed []string
	a.hooks.addRemote = func(_ context.Context, _ *gitService, _ RepoInfo, name, url string) error {
		added = append(added, name+"|"+url)
		urls[name] = url
		return nil
	}
	a.hooks.removeRemote = func(_ context.Context, _ *gitService, _ RepoInfo, name string) error {
		removed = append(removed, name)
		delete(urls, name)
		return nil
	}
	a.openRemoteManager(m)
	waitDialogUntil(t, tt, "remote manager list", func() bool { return tt.HasText("删除远端 origin") })
	if tt.HasText("verysecret") || strings.Contains(strings.Join(tt.Texts(), " "), "verysecret") {
		t.Fatalf("remote manager displayed a credential: %q", tt.Texts())
	}
	allTexts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(allTexts, "https://") || !strings.Contains(allTexts, "example.invalid") {
		t.Fatalf("redacted URL was not rendered: %q", tt.Texts())
	}

	manager.name.Set("bad name")
	manager.url.Set("https://example.invalid/ok.git")
	tt.Frame()
	if !tt.HasText("远端名称包含无效字符") {
		t.Fatalf("inline invalid name reason missing: %q", tt.Texts())
	}
	manager.name.Set("backup")
	manager.url.Set("https://example.invalid/backup.git")
	tt.Frame()
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "添加远端"); !ok || info.Disabled {
		t.Fatalf("add remote button not enabled: ok=%v info=%+v", ok, info)
	}
	clickRoleButton(t, tt, "添加远端")
	waitDialogUntil(t, tt, "remote added", func() bool { return len(added) == 1 })
	if added[0] != "backup|https://example.invalid/backup.git" {
		t.Fatalf("addRemote request = %q", added[0])
	}
	if manager.name.Peek() != "" || manager.url.Peek() != "" {
		t.Fatalf("add form not cleared: %q %q", manager.name.Peek(), manager.url.Peek())
	}
	buttonVisible := func(name string) bool {
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		return ok && info.Bounds.W > 0 && info.Bounds.H > 0
	}
	// The success toast also says "backup"; wait for the reloaded row's button
	// rather than for that text, which can be present before urls.Get() resolves.
	waitDialogUntil(t, tt, "added remote listed", func() bool { return buttonVisible("删除远端 backup") })
	clickRoleButton(t, tt, "删除远端 backup")
	waitDialogUntil(t, tt, "remote removed", func() bool { return len(removed) == 1 })
	if removed[0] != "backup" {
		t.Fatalf("removeRemote request = %q", removed[0])
	}
	waitDialogUntil(t, tt, "backup removed from list", func() bool { return !buttonVisible("删除远端 backup") })
	clickRoleButton(t, tt, "删除远端 origin")
	waitDialogUntil(t, tt, "origin removed", func() bool { return len(removed) == 2 })
	if removed[1] != "origin" {
		t.Fatalf("second removeRemote request = %q", removed[1])
	}
	waitDialogUntil(t, tt, "empty remote state", func() bool { return tt.HasText("没有配置远程仓库") })
}

func TestRemoteManagerEmptyLoadingAndRetry(t *testing.T) {
	meta := shellTestMeta()
	meta.Remotes = nil
	a, _, tt := dialogFixture(t, meta)

	calls := 0
	a.hooks.remoteURLs = func(context.Context, *gitRunner, RepoInfo) (map[string]string, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("simulated remote read failure")
		}
		return nil, nil
	}
	a.openRemoteManager(a.dialogs().lastMeta)
	waitDialogUntil(t, tt, "remote read error", func() bool { return tt.HasText("读取远端失败") })
	if !tt.HasText("simulated remote read failure") {
		t.Fatalf("remote error detail missing: %q", tt.Texts())
	}
	// Retrying resets the failed Async; the second hook call yields an empty
	// map, which must show the real empty state, not the error.
	clickRoleButton(t, tt, "重试")
	waitDialogUntil(t, tt, "remoteURLs retried", func() bool { return calls >= 2 })
	waitDialogUntil(t, tt, "remote empty state", func() bool { return tt.HasText("没有配置远程仓库") })
}
