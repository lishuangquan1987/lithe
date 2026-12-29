package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWelcomeEmptyState(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)

	for _, want := range []string{
		"Lithe",
		"轻盈、原生、不卡顿的 Git 客户端",
		"打开仓库",
		"初始化仓库",
		"还没有打开过仓库",
	} {
		if !tt.HasText(want) {
			t.Errorf("welcome does not show %q; texts=%q", want, tt.Texts())
		}
	}
	if tt.HasText("历史") || tt.HasText("工作区") {
		t.Errorf("welcome shows the workspace/history views: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestWelcomeMiddleEllipsis(t *testing.T) {
	if got := middleEllipsis("/a/b/c", 10); got != "/a/b/c" {
		t.Fatalf("short path changed: %q", got)
	}
	got := middleEllipsis("/very/long/path/that/keeps/going/name.txt", 20)
	if !strings.Contains(got, "…") || len([]rune(got)) > 20 {
		t.Fatalf("long path = %q", got)
	}
	if !strings.HasPrefix(got, "/very") || !strings.HasSuffix(got, "name.txt") {
		t.Fatalf("middle ellipsis lost an end: %q", got)
	}
}

func TestWelcomeRecentClick(t *testing.T) {
	pa, pb := filepath.Clean("/repo/a"), filepath.Clean("/repo/b")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{pa, pb}
	a, _ := newViewTestApp(cfg)
	release := make(chan struct{})
	var opens atomic.Int32
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		opens.Add(1)
		<-release
		return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "not a repository"}
	}
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)

	if err := tt.Click(pa); err != nil {
		t.Fatalf("click recent row: %v; texts=%q", err, tt.Texts())
	}
	waitTesterUntil(t, tt, "open busy", func() bool { return a.openBusy.Peek() && opens.Load() == 1 })
	if opens.Load() != 1 {
		t.Fatalf("open preflight calls = %d", opens.Load())
	}
	if !a.openBusy.Peek() || a.openTarget.Peek() != pa {
		t.Fatalf("open state busy=%v target=%q", a.openBusy.Peek(), a.openTarget.Peek())
	}
	if !tt.HasText("正在打开仓库") {
		t.Errorf("row has no inline spinner label; texts=%q", tt.Texts())
	}
	if info, ok := tt.AccessByRole(ui.RoleButton, "移除"); !ok || !info.Disabled {
		t.Errorf("remove button should be disabled while opening: %+v ok=%v", info, ok)
	}

	// A second click on the same (disabled) row must not start another
	// preflight.
	_ = tt.Click(pa)
	tt.Frame()
	if opens.Load() != 1 {
		t.Fatalf("second click started preflight: %d calls", opens.Load())
	}

	close(release)
	waitTesterUntil(t, tt, "open fails", func() bool { return !a.openBusy.Peek() })
	if a.repoPath.Peek() != "" {
		t.Fatal("failed open left the welcome page")
	}
	if a.lastNotice.Peek() == "" {
		t.Fatal("failed open did not tell the user")
	}
	if !tt.HasText(pa) || !tt.HasText("打开仓库") {
		t.Errorf("welcome page vanished after failure: %q", tt.Texts())
	}
}

func TestWelcomeRemoveDoesNotOpen(t *testing.T) {
	pa, pb := filepath.Clean("/repo/a"), filepath.Clean("/repo/b")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{pa, pb}
	cfg.LastRepo = pa
	a, _ := newViewTestApp(cfg)
	var opens atomic.Int32
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		opens.Add(1)
		return RepoInfo{}, nil
	}
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)

	if err := tt.Click("移除"); err != nil {
		t.Fatalf("click remove: %v", err)
	}
	waitTesterUntil(t, tt, "recent removal", func() bool { return len(a.recentRepos.Peek()) == 1 })
	if opens.Load() != 0 {
		t.Fatalf("remove triggered an open preflight: %d", opens.Load())
	}
	if a.cfg.LastRepo != "" {
		t.Fatalf("removed lastRepo was not cleared: %q", a.cfg.LastRepo)
	}
	if a.scheduler.gen != 0 || a.repoPath.Peek() != "" {
		t.Fatal("remove opened a repository")
	}
}

func TestWelcomeConfigNoticeOnce(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	a.configNotice = configNoticeRepaired
	a.start()
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)

	want := "配置文件损坏，已重置（旧文件已备份）"
	waitTesterUntil(t, tt, "config notice", func() bool { return a.lastNotice.Peek() == want })
	for i := 0; i < 20; i++ {
		tt.Frame()
	}
	if a.lastNotice.Peek() != want {
		t.Fatalf("notice changed after the first frame: %q", a.lastNotice.Peek())
	}
	if tt.Untracked() != nil && len(tt.Untracked()) > 0 {
		t.Errorf("untracked reads: %v", tt.Untracked())
	}
}

func TestInitExistingRepoOpensWithoutInit(t *testing.T) {
	dir := t.TempDir()
	a, _ := newViewTestApp(appTestConfig())
	var inits, opens atomic.Int32
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		opens.Add(1)
		return fakeRepo(dir), nil
	}
	a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
		inits.Add(1)
		return nil
	}
	a.hooks.chooseDir = func() (string, bool) { return dir, true }
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	if err := tt.Click("初始化仓库…"); err != nil {
		t.Fatalf("click init: %v", err)
	}
	waitTesterUntil(t, tt, "existing repo open", func() bool { return a.repoPath.Peek() == dir })
	if opens.Load() != 1 || inits.Load() != 0 {
		t.Fatalf("opens=%d inits=%d", opens.Load(), inits.Load())
	}
	if a.lastNotice.Peek() != "这是一个已有仓库，已直接打开" {
		t.Fatalf("notice = %q", a.lastNotice.Peek())
	}
}

func TestInitNewRepo(t *testing.T) {
	dir := t.TempDir()
	a, _ := newViewTestApp(appTestConfig())
	var opens, inits atomic.Int32
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		if opens.Add(1) == 1 {
			return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "not a repository"}
		}
		return fakeRepo(dir), nil
	}
	a.hooks.initRepo = func(context.Context, *gitRunner, string) error {
		inits.Add(1)
		return nil
	}
	a.hooks.chooseDir = func() (string, bool) { return dir, true }
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	if err := tt.Click("初始化仓库…"); err != nil {
		t.Fatalf("click init: %v", err)
	}
	waitTesterUntil(t, tt, "new repo open", func() bool { return a.repoPath.Peek() == dir })
	if opens.Load() != 2 || inits.Load() != 1 {
		t.Fatalf("opens=%d inits=%d", opens.Load(), inits.Load())
	}
	if a.cfg.LastRepo != dir {
		t.Fatalf("lastRepo = %q", a.cfg.LastRepo)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestWelcomeChooseCancelIsNoOp(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	var calls atomic.Int32
	a.hooks.chooseDir = func() (string, bool) { return "", false }
	a.hooks.openRepo = func(context.Context, *gitRunner, string) (RepoInfo, error) {
		calls.Add(1)
		return RepoInfo{}, nil
	}
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	if err := tt.Click("打开仓库…"); err != nil {
		t.Fatalf("click open: %v", err)
	}
	tt.Frame()
	if calls.Load() != 0 || a.openBusy.Peek() {
		t.Fatal("cancelled directory chooser started an open")
	}
}

func TestWelcomeRecentPinMovesToFrontWithoutChangingLastRepo(t *testing.T) {
	dir := t.TempDir()
	pa := filepath.Join(dir, "a")
	pb := filepath.Join(dir, "b")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{pa, pb}
	cfg.LastRepo = pa
	a, _ := newViewTestApp(cfg)
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)

	clickRoleButton(t, tt, "置顶最近仓库 "+pb)
	waitTesterUntil(t, tt, "recent pinned", func() bool {
		recent := a.recentRepos.Peek()
		return len(recent) == 2 && recent[0] == pb && recent[1] == pa
	})
	if a.cfg.LastRepo != pa {
		t.Fatalf("welcome pin changed LastRepo for next launch: %q", a.cfg.LastRepo)
	}
	if a.repoPath.Peek() != "" || a.openBusy.Peek() {
		t.Fatal("pinning a recent repo opened it")
	}
	if !anyDisabledButton(tt, "置顶最近仓库 "+pb) {
		t.Fatal("already-first recent repo should not be pinnable again")
	}
}

func TestWelcomeCloneEntryOpensRealDialog(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "welcome", func() bool { return tt.HasText("克隆仓库…") })
	if parityDialogs.Clone == nil {
		t.Fatal("clone dialog hook not wired at startup")
	}
	info, ok := tt.AccessByRole(ui.RoleButton, "克隆仓库…")
	if !ok || info.Disabled {
		t.Fatalf("welcome clone entry is unavailable: ok=%v info=%+v", ok, info)
	}
	if err := tt.Click("克隆仓库…"); err != nil {
		t.Fatalf("click welcome clone: %v", err)
	}
	waitTesterUntil(t, tt, "clone dialog", func() bool {
		return a.dialogs().clone.open.Peek() && tt.HasText("来源 URL")
	})
}

func TestWelcomeRecentContextMenuPin(t *testing.T) {
	dir := t.TempDir()
	pa := filepath.Join(dir, "a")
	pb := filepath.Join(dir, "b")
	cfg := appTestConfig()
	cfg.RecentRepos = []string{pa, pb}
	a, _ := newViewTestApp(cfg)
	tt := ui.NewTester(a.view, 900, 600)
	t.Cleanup(tt.Close)
	if err := tt.RightClick(middleEllipsis(pb, 72)); err != nil {
		t.Fatalf("right-click recent row: %v", err)
	}
	labels := tt.Menu()
	if !slices.Contains(labels, "置顶") || !slices.Contains(labels, "移除") {
		t.Fatalf("recent context menu labels = %v", labels)
	}
	if err := tt.ChooseMenuItem("置顶"); err != nil {
		t.Fatalf("click context pin: %v", err)
	}
	waitTesterUntil(t, tt, "recent pinned from context menu", func() bool {
		recent := a.recentRepos.Peek()
		return len(recent) == 2 && recent[0] == pb
	})
}
