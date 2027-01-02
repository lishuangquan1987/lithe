package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestLoadConfigValidatesEachField(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	data := `{"version":1,"theme":"neon","diffLayout":"unified",
	  "sidebarWidth":900,"historySplit":"bad","workcopySplit":0.1,
	  "watch":{"debounceMs":50,"maxWaitMs":100},
	  "recentRepos":[""," /a ","/a/","/b","/b","/c","/d","/e","/f","/g","/h","/i","/j"],
	  "unknown":"ignored"}`
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got, notice := loadConfigAt(p, time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local))
	if notice != configNoticeNone {
		t.Fatalf("notice = %v, want none", notice)
	}
	if got.Version != 1 || got.Theme != "system" || got.DiffLayout != "unified" ||
		got.SidebarWidth != 480 || got.HistorySplit != 0.45 ||
		got.WorkcopySplit != 0.3 || got.Watch.DebounceMs != 500 ||
		got.Watch.MaxWaitMs != 1000 {
		t.Fatalf("validated config = %+v", got)
	}
	if len(got.RecentRepos) != 10 ||
		got.RecentRepos[0] != filepath.Clean("/a") ||
		got.RecentRepos[9] != filepath.Clean("/j") {
		t.Fatalf("recent repos = %#v", got.RecentRepos)
	}
}

func TestLoadConfigFollowSystemPreferences(t *testing.T) {
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, time.Local)
	write := func(body string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	got, notice := loadConfigAt(write(`{"followSystemPreferences":true}`), now)
	if notice != configNoticeNone || !got.FollowSystemPreferences {
		t.Fatalf("load followSystemPreferences: notice=%v value=%v", notice, got.FollowSystemPreferences)
	}
	got, _ = loadConfigAt(write(`{"followSystemPreferences":"yes"}`), now)
	if got.FollowSystemPreferences {
		t.Fatal("invalid followSystemPreferences was accepted")
	}
	got, _ = loadConfigAt(write(`{}`), now)
	if got.FollowSystemPreferences {
		t.Fatal("missing followSystemPreferences should default false")
	}
	p := filepath.Join(t.TempDir(), "roundtrip.json")
	cfg := defaultConfig()
	cfg.FollowSystemPreferences = true
	if err := saveConfigAtomic(p, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded, notice := loadConfigAt(p, now)
	if notice != configNoticeNone || !reloaded.FollowSystemPreferences {
		t.Fatalf("roundtrip followSystemPreferences: notice=%v value=%v", notice, reloaded.FollowSystemPreferences)
	}
}

func TestLoadConfigBacksUpCorruptAndNewerFiles(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		name string
		body string
		want configNotice
	}{
		{"corrupt", "{not json", configNoticeRepaired},
		{"not object", `[]`, configNoticeRepaired},
		{"newer version", `{"version":2,"theme":"dark"}`, configNoticeNewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			got, notice := loadConfigAt(p, now)
			if notice != tc.want || got.Theme != "system" {
				t.Fatalf("notice=%v theme=%q, want %v/system", notice, got.Theme, tc.want)
			}
			backups, _ := filepath.Glob(p + ".bak-20261229-080000*")
			if len(backups) == 0 {
				t.Fatalf("no backup beside %s", p)
			}
			b, err := os.ReadFile(backups[0])
			if err != nil || string(b) != tc.body {
				t.Fatalf("backup content = %q, %v", b, err)
			}
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("original file still present: %v", err)
			}
		})
	}
}

func TestLoadConfigBackupsDoNotOverwriteEachOther(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local)
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	for i, body := range []string{"{one", "{two"} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, notice := loadConfigAt(p, now); notice != configNoticeRepaired {
			t.Fatalf("body %d notice = %v", i, notice)
		}
	}
	backups, _ := filepath.Glob(p + ".bak-20261229-080000*")
	if len(backups) != 2 {
		t.Fatalf("backups = %v, want two", backups)
	}
	seen := map[string]bool{}
	for _, name := range backups {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		seen[string(b)] = true
	}
	if !seen["{one"] || !seen["{two"] {
		t.Fatalf("backups lost content: %v", backups)
	}
}

func TestLoadConfigDefaultsAndEdges(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local)
	dir := t.TempDir()
	wantDefaults := defaultConfig()
	if wantDefaults.Version != 1 || wantDefaults.Theme != "system" ||
		wantDefaults.DiffLayout != "split" || wantDefaults.SidebarWidth != 260 ||
		wantDefaults.HistorySplit != 0.45 || wantDefaults.WorkcopySplit != 0.48 ||
		wantDefaults.Watch.DebounceMs != 3000 || wantDefaults.Watch.MaxWaitMs != 15000 {
		t.Fatalf("unexpected defaults: %+v", wantDefaults)
	}

	missing := filepath.Join(dir, "missing.json")
	got, notice := loadConfigAt(missing, now)
	if notice != configNoticeNone || !reflect.DeepEqual(got, wantDefaults) {
		t.Fatalf("missing file: notice=%v got=%+v", notice, got)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("missing file was created: %v", err)
	}

	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := write("empty-object.json", `{}`)
	got, notice = loadConfigAt(p, now)
	if notice != configNoticeNone || !reflect.DeepEqual(got, wantDefaults) {
		t.Fatalf("empty object: notice=%v got=%+v", notice, got)
	}

	p = write("zero-version.json",
		`{"version":0,"recentRepos":[],"watch":{"debounceMs":0,"maxWaitMs":12345}}`)
	got, notice = loadConfigAt(p, now)
	if notice != configNoticeNone || got.Version != 1 {
		t.Fatalf("zero version: notice=%v version=%d", notice, got.Version)
	}
	if got.Watch.DebounceMs != 0 || got.Watch.MaxWaitMs != 12345 {
		t.Fatalf("debounce=0 should leave maxWait alone: %+v", got.Watch)
	}
	if got.RecentRepos == nil || len(got.RecentRepos) != 0 {
		t.Fatalf("empty recent repos = %#v", got.RecentRepos)
	}

	p = write("watch-partial.json", `{"watch":{"debounceMs":600,"maxWaitMs":"bad"}}`)
	got, _ = loadConfigAt(p, now)
	if got.Watch.DebounceMs != 600 || got.Watch.MaxWaitMs != 15000 {
		t.Fatalf("partial watch = %+v", got.Watch)
	}

	p = write("negative-watch.json", `{"watch":{"debounceMs":-3,"maxWaitMs":-9}}`)
	got, _ = loadConfigAt(p, now)
	if got.Watch.DebounceMs != 500 || got.Watch.MaxWaitMs != 1000 {
		t.Fatalf("negative watch = %+v", got.Watch)
	}

	p = write("field-types.json", `{"sidebarWidth":"wide","theme":"dark","recentRepos":"/a"}`)
	got, _ = loadConfigAt(p, now)
	if got.SidebarWidth != 260 || got.Theme != "dark" || len(got.RecentRepos) != 0 {
		t.Fatalf("field types = %+v", got)
	}

	p = write("null-fields.json", `{"theme":null,"sidebarWidth":null,"watch":null}`)
	got, _ = loadConfigAt(p, now)
	if got.Theme != "system" || got.SidebarWidth != 260 ||
		got.Watch.DebounceMs != 3000 || got.Watch.MaxWaitMs != 15000 {
		t.Fatalf("null fields = %+v", got)
	}

	p = write("nan.json", `{"sidebarWidth":NaN}`)
	got, notice = loadConfigAt(p, now)
	if notice != configNoticeRepaired || got.SidebarWidth != 260 {
		t.Fatalf("NaN JSON: notice=%v got=%+v", notice, got)
	}
	backups, _ := filepath.Glob(p + ".bak-20261229-080000*")
	if len(backups) == 0 {
		t.Fatal("NaN JSON was not backed up")
	}

	p = write("version-float.json", `{"version":1.5}`)
	got, notice = loadConfigAt(p, now)
	if notice != configNoticeNone || got.Version != 1 {
		t.Fatalf("float version: notice=%v version=%d", notice, got.Version)
	}
}

func TestNormalizeConfigBoundsAndCleanup(t *testing.T) {
	cfg := defaultConfig()
	cfg.Version = 0
	cfg.Theme = "neon"
	cfg.DiffLayout = "stacked"
	cfg.SidebarWidth = 999
	cfg.HistorySplit = -1
	cfg.WorkcopySplit = 9
	cfg.Watch.DebounceMs = 40000
	cfg.Watch.MaxWaitMs = 1
	cfg.RecentRepos = []string{"", "  ", " /a ", "/a/", "/b", "/b", "/c", "/d", "/e", "/f", "/g", "/h", "/i", "/j", "/k"}
	cfg.LastRepo = " /a/ "
	got := normalizeConfig(cfg)
	if got.Version != 1 || got.Theme != "system" || got.DiffLayout != "split" ||
		got.SidebarWidth != 480 || got.HistorySplit != 0.25 ||
		got.WorkcopySplit != 0.75 || got.Watch.DebounceMs != 30000 ||
		got.Watch.MaxWaitMs != 30000 {
		t.Fatalf("normalized = %+v", got)
	}
	if len(got.RecentRepos) != 10 ||
		got.RecentRepos[0] != filepath.Clean("/a") ||
		got.RecentRepos[9] != filepath.Clean("/j") {
		t.Fatalf("recent repos = %#v", got.RecentRepos)
	}
	if got.LastRepo != filepath.Clean(" /a/ ") {
		t.Fatalf("last repo = %q", got.LastRepo)
	}
	if empty := normalizeConfig(Config{}); empty.RecentRepos == nil || len(empty.RecentRepos) != 0 {
		t.Fatalf("nil recent repos normalized to %#v", empty.RecentRepos)
	}

	cfg = defaultConfig()
	cfg.SidebarWidth = math.NaN()
	cfg.HistorySplit = math.Inf(1)
	cfg.WorkcopySplit = math.Inf(-1)
	got = normalizeConfig(cfg)
	if got.SidebarWidth != 260 || got.HistorySplit != 0.45 || got.WorkcopySplit != 0.48 {
		t.Fatalf("non-finite values = %+v", got)
	}
}

func TestNormalizeConfigKeepsZeroDebounceUnbounded(t *testing.T) {
	cfg := defaultConfig()
	cfg.Watch.DebounceMs = 0
	cfg.Watch.MaxWaitMs = -5
	if got := normalizeConfig(cfg); got.Watch.DebounceMs != 0 || got.Watch.MaxWaitMs != -5 {
		t.Fatalf("watch = %+v", got.Watch)
	}
	cfg.Watch.MaxWaitMs = 999999
	if got := normalizeConfig(cfg); got.Watch.MaxWaitMs != 999999 {
		t.Fatalf("watch = %+v", got.Watch)
	}
}

func TestSaveConfigAtomicLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	want := defaultConfig()
	want.Theme = "dark"
	want.RecentRepos = []string{"/x"}
	if err := saveConfigAtomic(p, want); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var got Config
	if err := json.Unmarshal(b, &got); err != nil || got.Theme != "dark" {
		t.Fatalf("written config = %q, %v", b, err)
	}
	if got.RecentRepos == nil || len(got.RecentRepos) != 1 || got.RecentRepos[0] != "/x" {
		t.Fatalf("written recent repos = %#v", got.RecentRepos)
	}
	if len(b) == 0 || b[len(b)-1] != '\n' {
		t.Fatalf("written config does not end in newline: %q", b)
	}
	temps, _ := filepath.Glob(filepath.Join(dir, "config.json.tmp-*"))
	if len(temps) != 0 {
		t.Fatalf("leftover temp files: %v", temps)
	}
}

func TestSaveConfigAtomicCreatesParentAndCleansTempOnRenameFailure(t *testing.T) {
	base := t.TempDir()
	p := filepath.Join(base, "nested", "config.json")
	if err := saveConfigAtomic(p, defaultConfig()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}

	blockedDir := filepath.Join(base, "blocked")
	if err := os.MkdirAll(filepath.Join(blockedDir, "config.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := saveConfigAtomic(filepath.Join(blockedDir, "config.json"), defaultConfig()); err == nil {
		t.Fatal("saving over a directory should fail")
	}
	temps, _ := filepath.Glob(filepath.Join(blockedDir, "config.json.tmp-*"))
	if len(temps) != 0 {
		t.Fatalf("leftover temp files after failure: %v", temps)
	}
}

func TestDefaultConfigDirHonorsOverride(t *testing.T) {
	override := filepath.Join(t.TempDir(), "lithe-test")
	t.Setenv("LITHE_CONFIG_DIR", override)
	got, err := defaultConfigDir()
	if err != nil || got != override {
		t.Fatalf("dir=%q err=%v, want %q", got, err, override)
	}
	if path := configPathFrom(got); path != filepath.Join(override, "config.json") {
		t.Fatalf("configPathFrom = %q", path)
	}
}

func TestDefaultConfigDirFallsBackToUserConfigDir(t *testing.T) {
	t.Setenv("LITHE_CONFIG_DIR", "")
	got, err := defaultConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, "lithe"); got != want {
		t.Fatalf("dir = %q, want %q", got, want)
	}
}

func TestConfigSaverCoalescesAndFlushes(t *testing.T) {
	writes := make(chan Config, 8)
	write := func(_ string, c Config) error { writes <- c; return nil }
	s := newConfigSaver("ignored", defaultConfig(), 20*time.Millisecond, write)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := s.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	c1 := defaultConfig()
	c1.Theme = "light"
	c2 := defaultConfig()
	c2.Theme = "dark"
	s.Set(c1)
	s.Set(c2)
	select {
	case got := <-writes:
		if got.Theme != "dark" {
			t.Fatalf("first write theme=%q", got.Theme)
		}
	case <-time.After(time.Second):
		t.Fatal("no write after coalescing window")
	}
	select {
	case got := <-writes:
		t.Fatalf("unexpected second write in window: %+v", got)
	case <-time.After(35 * time.Millisecond):
	}
	c3 := defaultConfig()
	c3.DiffLayout = "unified"
	s.Set(c3)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-writes:
		if got.DiffLayout != "unified" {
			t.Fatalf("flush wrote %+v", got)
		}
	default:
		t.Fatal("Flush returned without writing the pending snapshot")
	}
}

func TestConfigSaverCloseFlushesAndRejectsAfterClose(t *testing.T) {
	writes := make(chan Config, 8)
	s := newConfigSaver("ignored", defaultConfig(), time.Hour, func(_ string, c Config) error {
		writes <- c
		return nil
	})
	want := defaultConfig()
	want.Theme = "dark"
	s.Set(want)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-writes:
		if got.Theme != "dark" {
			t.Fatalf("close wrote %+v", got)
		}
	default:
		t.Fatal("Close returned without writing pending snapshot")
	}
	select {
	case <-s.done:
	default:
		t.Fatal("Close returned while saver goroutine is still running")
	}

	after := defaultConfig()
	after.Theme = "light"
	s.Set(after)
	if err := s.Flush(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Flush after close = %v, want context.Canceled", err)
	}
	if err := s.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("second Close = %v, want context.Canceled", err)
	}
	select {
	case got := <-writes:
		t.Fatalf("Set after Close wrote %+v", got)
	default:
	}
}

func TestConfigSaverFlushHonorsContext(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	write := func(_ string, _ Config) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	}
	s := newConfigSaver("ignored", defaultConfig(), time.Millisecond, write)
	s.Set(defaultConfig())
	select {
	case <-started:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("write never started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := s.Flush(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Flush with expired context = %v, want deadline exceeded", err)
	}
	close(release)
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	if err := s.Close(ctx2); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.done:
	default:
		t.Fatal("saver goroutine not stopped after Close")
	}
}

func TestConfigSaverWriteFailureDoesNotRetryUntilNextSet(t *testing.T) {
	attempts := make(chan struct{}, 8)
	writes := make(chan Config, 8)
	var mu sync.Mutex
	n := 0
	write := func(_ string, c Config) error {
		mu.Lock()
		n++
		attempt := n
		mu.Unlock()
		attempts <- struct{}{}
		if attempt == 1 {
			return errors.New("disk full")
		}
		writes <- c
		return nil
	}
	s := newConfigSaver("ignored", defaultConfig(), 5*time.Millisecond, write)
	s.Set(defaultConfig())
	select {
	case <-attempts:
	case <-time.After(time.Second):
		t.Fatal("first write attempt did not happen")
	}
	select {
	case <-attempts:
		t.Fatal("failed write was retried without a new Set")
	case <-time.After(30 * time.Millisecond):
	}
	next := defaultConfig()
	next.Theme = "dark"
	s.Set(next)
	select {
	case got := <-writes:
		if got.Theme != "dark" {
			t.Fatalf("retry wrote %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("next Set was not written")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRecentCommitMessagesConfigRoundTripAndClean(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := []string{"feat: newest\n\nbody", "fix: older"}
	cfg := defaultConfig()
	cfg.RecentCommitMessages = want
	if err := saveConfigAtomic(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, notice := loadConfigAt(path, time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local))
	if notice != configNoticeNone {
		t.Fatalf("notice = %v, want none", notice)
	}
	if !slices.Equal(got.RecentCommitMessages, want) {
		t.Fatalf("recent commit messages = %#v, want %#v", got.RecentCommitMessages, want)
	}

	cfg.RecentCommitMessages = []string{" ", " a ", "b", "a", "", "\n c \n"}
	got = normalizeConfig(cfg)
	if !slices.Equal(got.RecentCommitMessages, []string{"a", "b", "c"}) {
		t.Fatalf("cleaned recent commit messages = %#v", got.RecentCommitMessages)
	}

	cfg.RecentCommitMessages = []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8", "m9"}
	got = normalizeConfig(cfg)
	if !slices.Equal(got.RecentCommitMessages, []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8"}) {
		t.Fatalf("capped recent commit messages = %#v", got.RecentCommitMessages)
	}
	if empty := normalizeConfig(Config{}); empty.RecentCommitMessages == nil || len(empty.RecentCommitMessages) != 0 {
		t.Fatalf("nil recent commit messages normalized to %#v", empty.RecentCommitMessages)
	}

	before := append([]string(nil), cfg.RecentCommitMessages...)
	cloned := cloneConfig(cfg)
	cloned.RecentCommitMessages[0] = "mutated"
	if !slices.Equal(cfg.RecentCommitMessages, before) {
		t.Fatalf("cloneConfig shared recent commit messages: %#v", cfg.RecentCommitMessages)
	}
}

func TestRememberCommitMessage(t *testing.T) {
	history := []string{"feat: old", "fix: one", "feat: body\n\nline"}
	got := rememberCommitMessage(history, "  feat: old  ")
	if want := []string{"feat: old", "fix: one", "feat: body\n\nline"}; !slices.Equal(got, want) {
		t.Fatalf("remember existing message = %#v, want %#v", got, want)
	}
	if history[0] != "feat: old" || history[2] != "feat: body\n\nline" {
		t.Fatalf("remember mutated its input: %#v", history)
	}

	got = rememberCommitMessage(got, "feat: latest\n\ndetail")
	want := []string{"feat: latest\n\ndetail", "feat: old", "fix: one", "feat: body\n\nline"}
	if !slices.Equal(got, want) {
		t.Fatalf("remember new message = %#v, want %#v", got, want)
	}

	snapshot := append([]string(nil), got...)
	if blank := rememberCommitMessage(got, " \n\t "); !slices.Equal(blank, got) || !slices.Equal(got, snapshot) {
		t.Fatalf("blank message changed recent history: %#v", got)
	}

	many := []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8"}
	got = rememberCommitMessage(many, "m9")
	if want := []string{"m9", "m1", "m2", "m3", "m4", "m5", "m6", "m7"}; !slices.Equal(got, want) {
		t.Fatalf("capped remember = %#v, want %#v", got, want)
	}
}
