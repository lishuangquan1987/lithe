package main

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func saveAcceptanceImage(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join("docs", "acceptance", "m1"), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join("docs", "acceptance", "m1", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tt.Image()); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func screenshotShellFixture(t *testing.T, meta Meta, theme string) (*app, *ui.Tester) {
	t.Helper()
	cfg := appTestConfig()
	cfg.Theme = theme
	a, _ := newViewTestApp(cfg)
	a.themeDark = func() bool { return theme == "dark" }
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	raw := []Commit{
		{Hash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ShortHash: "aaaaaaa",
			Subject: "Add M1 workspace", AuthorName: "Ada Lovelace",
			Decorations: []Decoration{{Kind: DecLocalBranch, Name: "main", Current: true}},
			Parents:     []string{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
		{Hash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ShortHash: "bbbbbbb",
			Subject: "Document the first milestone", AuthorName: "Grace Hopper"},
	}
	rows, maxLanes := layoutGraph(raw)
	logs := LogModel{RepoGen: 1, Ref: "main", Limit: 400, MaxLanes: maxLanes, Commits: rows}
	a.hooks.loadHistory = func(context.Context, *gitRunner, RepoInfo, HistoryQuery, int, int) (LogModel, error) {
		return logs, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash, Files: []FileChange{{Status: 'M', Path: "main.go"}}}, nil
	}
	a.hooks.loadFileDiff = func(_ context.Context, _ *gitRunner, _ RepoInfo, _ DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		return FileDiff{Key: "\x03commit\x00main.go", Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "screenshot shell", func() bool { return a.sidebarPick.Peek() != "" })
	return a, tt
}

func TestWriteAcceptanceScreenshots(t *testing.T) {
	if os.Getenv("LITHE_WRITE_ACCEPTANCE_SCREENSHOTS") != "1" {
		t.Skip("set LITHE_WRITE_ACCEPTANCE_SCREENSHOTS=1 to regenerate docs/acceptance/m1 PNGs")
	}
	for _, mode := range []string{"light", "dark"} {
		cfg := appTestConfig()
		cfg.Theme = mode
		a, _ := newViewTestApp(cfg)
		a.themeDark = func() bool { return mode == "dark" }
		tt := ui.NewTester(a.view, 1080, 700)
		tt.Frame()
		saveAcceptanceImage(t, tt, "welcome-"+mode+".png")
		tt.Close()
	}
	for _, mode := range []string{"light", "dark"} {
		meta := wcTestMeta()
		a, tt := screenshotShellFixture(t, meta, mode)
		a.sidebarPick.Set("working")
		tt.Frame()
		saveAcceptanceImage(t, tt, "workcopy-"+mode+".png")
	}
	for _, mode := range []string{"light", "dark"} {
		meta := shellTestMeta()
		a, tt := screenshotShellFixture(t, meta, mode)
		a.sidebarPick.Set("history")
		tt.Frame()
		waitTesterUntil(t, tt, "history screenshot", func() bool {
			return tt.HasText("过滤提交") && tt.HasText("变更文件")
		})
		saveAcceptanceImage(t, tt, "history-"+mode+".png")
	}
}
