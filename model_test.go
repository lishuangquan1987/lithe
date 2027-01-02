package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHistoryQueryZeroDefaults(t *testing.T) {
	q := HistoryQuery{}
	if q.Scope != HistoryAllBranches || q.Order != HistoryDateOrder {
		t.Fatalf("zero query = %#v", q)
	}
}

func TestParityConfigDefaultsAndFields(t *testing.T) {
	cfg := defaultConfig()
	if !cfg.HistoryShowRemote || cfg.HistoryOrder != "date" || cfg.OpenRepos == nil {
		t.Fatalf("parity defaults = %#v", cfg)
	}
	p := filepath.Join(t.TempDir(), "config.json")
	data := `{"version":1,"openRepos":[""," /b ","/a/","/a","/b"],
	  "historyShowRemote":false,"historyOrder":"ancestor"}`
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got, notice := loadConfigAt(p, defaultConfigNowForTest())
	if notice != configNoticeNone {
		t.Fatalf("notice = %v", notice)
	}
	if got.HistoryShowRemote || got.HistoryOrder != "ancestor" {
		t.Fatalf("history fields = %t %q", got.HistoryShowRemote, got.HistoryOrder)
	}
	want := []string{filepath.Clean("/b"), filepath.Clean("/a")}
	if !reflect.DeepEqual(got.OpenRepos, want) {
		t.Fatalf("openRepos = %#v, want %#v", got.OpenRepos, want)
	}

	// Missing fields in an old config keep the parity defaults.
	p2 := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p2, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldConfig, _ := loadConfigAt(p2, defaultConfigNowForTest())
	if !oldConfig.HistoryShowRemote || oldConfig.HistoryOrder != "date" {
		t.Fatalf("old config defaults = %#v", oldConfig)
	}

	// Unknown history order falls back; OpenRepos is bounded at 20.
	open := make([]string, 30)
	for i := range open {
		open[i] = filepath.Join("/r", strings.Repeat("x", i+1))
	}
	cfg = normalizeConfig(Config{HistoryOrder: "sideways", OpenRepos: open})
	if cfg.HistoryOrder != "date" || len(cfg.OpenRepos) != 20 {
		t.Fatalf("normalized order=%q openRepos=%d", cfg.HistoryOrder, len(cfg.OpenRepos))
	}
}

func TestCloneConfigCopiesOpenRepos(t *testing.T) {
	cfg := defaultConfig()
	cfg.RecentRepos = []string{"/recent"}
	cfg.OpenRepos = []string{"/open"}
	cloned := cloneConfig(cfg)
	cloned.OpenRepos[0] = "/changed-open"
	cloned.RecentRepos[0] = "/changed-recent"
	if cfg.OpenRepos[0] != "/open" || cfg.RecentRepos[0] != "/recent" {
		t.Fatalf("clone shares slices: %#v %#v", cfg.OpenRepos, cfg.RecentRepos)
	}
}

func TestParityConfigRoundTrip(t *testing.T) {
	cfg := defaultConfig()
	cfg.OpenRepos = []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")}
	cfg.HistoryShowRemote = false
	cfg.HistoryOrder = "ancestor"
	p := filepath.Join(t.TempDir(), "config.json")
	if err := saveConfigAtomic(p, cfg); err != nil {
		t.Fatal(err)
	}
	got, notice := loadConfigAt(p, defaultConfigNowForTest())
	if notice != configNoticeNone {
		t.Fatalf("notice = %v", notice)
	}
	if got.HistoryShowRemote != cfg.HistoryShowRemote ||
		got.HistoryOrder != cfg.HistoryOrder ||
		!reflect.DeepEqual(got.OpenRepos, cfg.OpenRepos) {
		t.Fatalf("round trip mismatch: got %#v, want %#v", got, cfg)
	}
}

func defaultConfigNowForTest() time.Time {
	return time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local)
}

func TestReadAuthorIdentity(t *testing.T) {
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := readAuthorIdentity(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if id.Name != "Lithe Test" || id.Email != "lithe-test@example.invalid" {
		t.Fatalf("identity = %#v", id)
	}
}

func TestReadAuthorIdentityUnconfigured(t *testing.T) {
	root := newTestRepo(t)
	for _, key := range []string{"user.name", "user.email"} {
		testGit(t, root, "config", "--unset", key)
	}
	empty := filepath.Join(t.TempDir(), "empty.gitconfig")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("EMAIL", "")
	t.Setenv("GIT_AUTHOR_NAME", "")
	t.Setenv("GIT_AUTHOR_EMAIL", "")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := readAuthorIdentity(context.Background(), newGitRunner(), rr)
	if !errors.Is(err, errAuthorIdentityUnconfigured) || id != (AuthorIdentity{}) {
		t.Fatalf("identity=%#v err=%v, want unconfigured sentinel", id, err)
	}
}

func TestReadAuthorIdentityCanceledIsNotUnconfigured(t *testing.T) {
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readAuthorIdentity(ctx, newGitRunner(), rr); err == nil ||
		errors.Is(err, errAuthorIdentityUnconfigured) {
		t.Fatalf("canceled read returned err=%v", err)
	}
}

func TestAuthorIdentityErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&GitError{Kind: ErrGit, Stderr: "fatal: Author identity unknown\n\n*** Please tell me who you are."}, true},
		{&GitError{Kind: ErrGit, Stderr: "empty ident name (for <x@y>) not allowed"}, true},
		{&GitError{Kind: ErrGit, Stderr: "unable to auto-detect email address"}, true},
		{&GitError{Kind: ErrGit, Stderr: "fatal: unable to access repository"}, false},
		{&GitError{Kind: ErrTimeout, Stderr: "Author identity unknown"}, false},
		{errors.New("author identity unknown"), false},
		{nil, false},
	} {
		if got := isAuthorIdentityUnconfigured(tc.err); got != tc.want {
			t.Errorf("isAuthorIdentityUnconfigured(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
	if _, err := readAuthorIdentity(context.Background(), newGitRunner(), RepoInfo{}); err == nil ||
		errors.Is(err, errAuthorIdentityUnconfigured) {
		t.Fatalf("missing root error = %v, want non-sentinel error", err)
	}
}

func TestParseAuthorIdentityMalformed(t *testing.T) {
	for _, raw := range []string{"", "no brackets", "<x@y>", "Name <>", "Name <x@y"} {
		if _, err := parseAuthorIdentity([]byte(raw)); err == nil {
			t.Errorf("parseAuthorIdentity(%q) unexpectedly succeeded", raw)
		}
	}
	id, err := parseAuthorIdentity([]byte("Ada Lovelace <ada@example.invalid> 1700000000 +0000\n"))
	if err != nil || id.Name != "Ada Lovelace" || id.Email != "ada@example.invalid" {
		t.Fatalf("id=%#v err=%v", id, err)
	}
}
