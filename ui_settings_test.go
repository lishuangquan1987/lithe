package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func clickScrollingRoleButton(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for i := 0; i < 30; i++ {
		tt.Frame()
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == name && info.Bounds.W > 0 && info.Bounds.H > 0 {
				tt.ClickAt(ui.Point{
					X: float32(info.Bounds.X + info.Bounds.W/2),
					Y: float32(info.Bounds.Y + info.Bounds.H/2),
				})
				tt.Frame()
				return
			}
		}
		tt.Scroll(ui.Point{X: 480, Y: 350}, 0, 160)
	}
	t.Fatalf("no visible button named %q after scrolling; texts=%q", name, tt.Texts())
}

func TestSettingsConfigFromInputsValidation(t *testing.T) {
	base := defaultConfig()
	base.Theme = "system"
	base.DiffLayout = "split"
	base.Watch = WatchConfig{DebounceMs: 3000, MaxWaitMs: 15000}

	cfg, msg := settingsConfigFromInputs(base, "dark", "unified", "0", "2000", true)
	if msg != "" {
		t.Fatalf("valid inputs rejected: %s", msg)
	}
	if cfg.Theme != "dark" || cfg.DiffLayout != "unified" ||
		cfg.Watch.DebounceMs != 0 || cfg.Watch.MaxWaitMs != 2000 ||
		!cfg.FollowSystemPreferences {
		t.Fatalf("saved config = %#v", cfg)
	}

	invalid := []struct{ name, theme, layout, debounce, maxWait string }{
		{"theme", "blue", "split", "3000", "15000"},
		{"layout", "dark", "sideways", "3000", "15000"},
		{"debounce text", "dark", "split", "abc", "15000"},
		{"debounce empty", "dark", "split", "", "15000"},
		{"debounce low", "dark", "split", "499", "15000"},
		{"debounce negative", "dark", "split", "-1", "15000"},
		{"debounce high", "dark", "split", "30001", "15000"},
		{"max text", "dark", "split", "3000", "soon"},
		{"max low", "dark", "split", "3000", "999"},
		{"max high", "dark", "split", "3000", "120001"},
		{"max below debounce", "dark", "split", "3000", "2000"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			got, msg := settingsConfigFromInputs(base, tc.theme, tc.layout, tc.debounce, tc.maxWait, !base.FollowSystemPreferences)
			if msg == "" {
				t.Fatal("invalid inputs accepted")
			}
			if got.Theme != base.Theme || got.DiffLayout != base.DiffLayout ||
				got.Watch.DebounceMs != base.Watch.DebounceMs ||
				got.Watch.MaxWaitMs != base.Watch.MaxWaitMs ||
				got.FollowSystemPreferences != base.FollowSystemPreferences {
				t.Fatalf("invalid save changed config: %#v", got)
			}
		})
	}
}

func TestSettingsMoveRecentToFrontKeepsLastRepo(t *testing.T) {
	dir := t.TempDir()
	r1 := filepath.Join(dir, "one")
	r2 := filepath.Join(dir, "two")
	r3 := filepath.Join(dir, "three")
	cfg := defaultConfig()
	cfg.RecentRepos = []string{r1, r2, r3, r1}
	cfg.LastRepo = r1
	got := moveRecentRepoToFront(cfg, r2)
	if len(got.RecentRepos) != 3 || got.RecentRepos[0] != r2 || got.RecentRepos[1] != r1 || got.RecentRepos[2] != r3 {
		t.Fatalf("pinned recents = %v", got.RecentRepos)
	}
	if got.LastRepo != r1 {
		t.Fatalf("pinning changed LastRepo: %q", got.LastRepo)
	}
	if again := moveRecentRepoToFront(cfg, filepath.Join(dir, "missing")); len(again.RecentRepos) != len(cfg.RecentRepos) || again.RecentRepos[0] != r1 {
		t.Fatalf("missing repo pinned into list: %v", again.RecentRepos)
	}
}

func TestSettingsDialogSavesAndAppliesConfig(t *testing.T) {
	a, _, tt := dialogFixture(t, shellTestMeta())
	a.cfg.Theme = "light"
	a.cfg.DiffLayout = "split"
	a.cfg.Watch = WatchConfig{DebounceMs: 3000, MaxWaitMs: 15000}
	a.diffLayout.Set("split")

	var persisted []Config
	a.persist = func(cfg Config) { persisted = append(persisted, cfg) }
	openSettingsDialog(a, Meta{})
	waitDialogUntil(t, tt, "settings dialog", func() bool { return tt.HasText("并排") && tt.HasText("跟随系统") })
	st := a.dialogs().settings
	if st.theme.Peek() != "light" || st.layout.Peek() != "split" ||
		st.debounce.Peek() != "3000" || st.maxWait.Peek() != "15000" {
		t.Fatalf("settings seeded from wrong config: %+v", st)
	}
	if st.followSystem.Peek() {
		t.Fatal("follow system preference seeded true from default config")
	}
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "跟随系统无障碍偏好"); !ok || info.Checked {
		t.Fatalf("follow system preference checkbox should start unchecked: ok=%v info=%+v", ok, info)
	}
	if err := tt.Click("跟随系统无障碍偏好"); err != nil {
		t.Fatalf("toggle follow system preference: %v", err)
	}
	tt.Frame()
	if !st.followSystem.Peek() {
		t.Fatal("follow system preference checkbox did not set its signal")
	}
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "跟随系统无障碍偏好"); !ok || !info.Checked {
		t.Fatalf("follow system preference checkbox is not exposed as checked: ok=%v info=%+v", ok, info)
	}
	if err := tt.Click("深色"); err != nil {
		t.Fatalf("select dark theme: %v", err)
	}
	if err := tt.Click("统一"); err != nil {
		t.Fatalf("select unified layout: %v", err)
	}
	tt.Frame()
	// Invalid input must remain inline and never persist a half config.
	st.debounce.Set("abc")
	tt.Frame()
	tt.Click("保存")
	tt.Frame()
	if st.open.Peek() == false {
		t.Fatal("invalid settings dialog closed")
	}
	if st.err.Peek() == "" || !tt.HasText("去抖毫秒必须是整数") {
		t.Fatalf("invalid debounce lacks inline feedback: err=%q texts=%q", st.err.Peek(), tt.Texts())
	}
	if len(persisted) != 0 || a.cfg.Watch.DebounceMs != 3000 {
		t.Fatalf("invalid settings wrote config: persisted=%v cfg=%+v", persisted, a.cfg.Watch)
	}

	st.debounce.Set("0")
	st.maxWait.Set("2000")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("click save: %v", err)
	}
	waitDialogUntil(t, tt, "settings saved and closed", func() bool { return !st.open.Peek() })
	if len(persisted) != 1 {
		t.Fatalf("saveConfig persisted %d times, want 1", len(persisted))
	}
	saved := persisted[0]
	if saved.Theme != "dark" || saved.DiffLayout != "unified" ||
		saved.Watch.DebounceMs != 0 || saved.Watch.MaxWaitMs != 2000 ||
		!saved.FollowSystemPreferences {
		t.Fatalf("persisted config = %#v", saved)
	}
	if a.cfg.Theme != "dark" || a.diffLayout.Peek() != "unified" || !a.cfg.FollowSystemPreferences {
		t.Fatalf("settings not applied in memory: cfg.Theme=%q layout=%q followSystem=%v", a.cfg.Theme, a.diffLayout.Peek(), a.cfg.FollowSystemPreferences)
	}
	if a.scheduler.debounce != 0 || a.scheduler.maxWait.Seconds() != 2 {
		t.Fatalf("watch scheduler not applied: debounce=%v maxWait=%v", a.scheduler.debounce, a.scheduler.maxWait)
	}
	openSettingsDialog(a, Meta{})
	waitDialogUntil(t, tt, "follow system seeded from saved config", func() bool {
		info, ok := tt.AccessByRole(ui.RoleCheckBox, "跟随系统无障碍偏好")
		return ok && info.Checked
	})
}

func TestSettingsRecentRemoveAndPin(t *testing.T) {
	dir := t.TempDir()
	r1 := filepath.Join(dir, "one")
	r2 := filepath.Join(dir, "two")
	r3 := filepath.Join(dir, "three")
	a, _, tt := dialogFixture(t, shellTestMeta())
	a.cfg.RecentRepos = []string{r1, r2, r3}
	a.cfg.LastRepo = r1
	a.recentRepos.Set([]string{r1, r2, r3})
	openSettingsDialog(a, Meta{})
	waitDialogUntil(t, tt, "settings recent list", func() bool { return tt.HasText("置顶最近仓库 " + r3) })
	// The middle entry is the first that is not already first.
	clickScrollingRoleButton(t, tt, "置顶最近仓库 "+r2)
	waitDialogUntil(t, tt, "recent pinned", func() bool {
		rs := a.recentRepos.Peek()
		return len(rs) == 3 && rs[0] == r2
	})
	if a.cfg.LastRepo != r1 {
		t.Fatalf("settings pin changed LastRepo: %q", a.cfg.LastRepo)
	}
	clickScrollingRoleButton(t, tt, "移除最近仓库 "+r3)
	waitDialogUntil(t, tt, "recent removed", func() bool {
		rs := a.recentRepos.Peek()
		return len(rs) == 2 && rs[0] == r2 && rs[1] == r1
	})
	if strings.Contains(strings.Join(a.cfg.RecentRepos, "\n"), r3) {
		t.Fatalf("removed repo still in config: %v", a.cfg.RecentRepos)
	}
}

func TestSettingsDisableWatcherStopsLateStartFromPreviousGeneration(t *testing.T) {
	cfg := appTestConfig()
	cfg.Watch = WatchConfig{DebounceMs: 3000, MaxWaitMs: 15000}
	a, _, q := newAppTestEnv(t, cfg)
	dir := t.TempDir()
	a.repoInfo.Set(fakeRepo(dir))
	a.repoPath.Set(dir)
	a.repoGen.Set(1)
	ctx, cancel := context.WithCancel(a.backgroundCtx)
	t.Cleanup(cancel)
	a.repoCtx = ctx

	started := make(chan struct{})
	posted := make(chan struct{}, 1)
	stopped := make(chan struct{}, 1)
	a.hooks.startWatcher = func(context.Context, RepoInfo, int, func(), func(error)) (<-chan struct{}, func(), error) {
		close(started)
		return nil, func() {
			select {
			case stopped <- struct{}{}:
			default:
			}
		}, nil
	}
	oldPost := a.postFn
	a.postFn = func(fn func()) {
		oldPost(fn)
		posted <- struct{}{}
	}
	seq := a.beginWatcherStart()
	go a.startWatcher(ctx, 1, a.repoInfo.Peek(), seq)
	<-started
	<-posted // the install callback is queued, not yet run
	if a.watchStop != nil {
		t.Fatal("watcher installed before its post ran")
	}
	oldWatch := a.cfg.Watch
	newWatch := WatchConfig{DebounceMs: 0, MaxWaitMs: 15000}
	a.cfg.Watch = newWatch
	a.applyWatchSettings(oldWatch, newWatch)
	q.drain()
	select {
	case <-stopped:
	default:
		t.Fatal("late watcher start was not stopped after debounce was disabled")
	}
	if a.watchStop != nil {
		t.Fatal("disabled watcher left an installed stop handle")
	}
}

func TestWatcherUnavailableIgnoresReplacedOrCanceledGeneration(t *testing.T) {
	cfg := appTestConfig()
	cfg.Watch = WatchConfig{DebounceMs: 3000, MaxWaitMs: 15000}
	a, _, q := newAppTestEnv(t, cfg)
	dir := t.TempDir()
	a.repoInfo.Set(fakeRepo(dir))
	a.repoPath.Set(dir)
	a.repoGen.Set(1)
	ctx, cancel := context.WithCancel(a.backgroundCtx)
	t.Cleanup(cancel)
	a.repoCtx = ctx

	callbacks := make(chan func(error), 4)
	a.hooks.startWatcher = func(_ context.Context, _ RepoInfo, _ int, _ func(), onUnavailable func(error)) (<-chan struct{}, func(), error) {
		callbacks <- onUnavailable
		return nil, func() {}, nil
	}
	start := func(runCtx context.Context) func(error) {
		seq := a.beginWatcherStart()
		go a.startWatcher(runCtx, 1, a.repoInfo.Peek(), seq)
		return <-callbacks
	}

	oldCallback := start(ctx)
	a.stopWatcher()
	oldCallback(errors.New("old watcher failed"))
	q.drain()
	if a.lastNotice.Peek() != "" {
		t.Fatalf("replaced watcher error still notified: %q", a.lastNotice.Peek())
	}

	newCallback := start(ctx)
	newCallback(errors.New("current watcher failed"))
	q.drain()
	const unavailableNotice = "文件监听不可用，请在改动后手动刷新"
	if a.lastNotice.Peek() != unavailableNotice {
		t.Fatalf("current watcher error notice = %q", a.lastNotice.Peek())
	}
	a.lastNotice.Set("")
	newCallback(errors.New("second error from same watcher"))
	q.drain()
	if a.lastNotice.Peek() != "" {
		t.Fatalf("same watcher notified twice: %q", a.lastNotice.Peek())
	}

	ctx2, cancel2 := context.WithCancel(a.backgroundCtx)
	a.repoCtx = ctx2
	canceledCallback := start(ctx2)
	cancel2()
	canceledCallback(errors.New("canceled watcher failed"))
	q.drain()
	if a.lastNotice.Peek() != "" {
		t.Fatalf("canceled watcher error still notified: %q", a.lastNotice.Peek())
	}
}
