package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDiffBinaryHintAppearsInFirstFrame(t *testing.T) {
	rr := testRepoInfo(t)
	const size = 20 << 20
	if err := os.WriteFile(filepath.Join(rr.Root, "big.bin"), bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		t.Fatal(err)
	}
	req := DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "big.bin", Untracked: true}
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.hooks.loadFileDiff = func(context.Context, *gitRunner, RepoInfo, DiffRequest, int, int, *diffCache) (FileDiff, error) {
		started <- struct{}{}
		<-release
		return FileDiff{Key: diffKeyFor(req), Kind: DiffBinary, SizeNew: size}, nil
	}
	selected := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Show(func() bool { return selected.Get() }, func() { diffPane(a, req, '?') })
	}, 900, 600)
	t.Cleanup(tt.Close)
	tt.Frame()
	if tt.HasText("二进制文件不可预览") {
		t.Fatal("binary hint shown before selecting the file")
	}
	selected.Set(true)
	// Exactly one Frame after the selection state changes: the loading fallback
	// must already show the hint before the async size result has landed.
	tt.Frame()
	if !tt.HasText("二进制文件不可预览") {
		t.Fatalf("first frame after selecting big.bin has no binary hint: %q", tt.Texts())
	}
	if tt.HasText("20.0 MB") {
		t.Fatalf("the async size landed in the first frame: %q", tt.Texts())
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the diff loader did not start after selecting big.bin")
	}
	close(release)
	waitTesterUntil(t, tt, "20 MiB binary final", func() bool {
		return tt.HasText("二进制文件不可预览 · 20.0 MB")
	})
	if tt.HasText("Old text") {
		t.Fatal("a binary diff mounted DiffView")
	}
}

func TestDiffBinary20MiBBinClassifiedByExtensionWithoutContentRead(t *testing.T) {
	rr := testRepoInfo(t)
	const size = 20 << 20
	// A non-NUL payload would be DiffTooLarge through content inspection;
	// DiffBinary with a tiny allocation can only come from the extension check.
	if !isBinaryExtension("big.bin") {
		t.Fatal(".bin is not in the obvious-binary extension list")
	}
	if err := os.WriteFile(filepath.Join(rr.Root, "big.bin"), bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		t.Fatal(err)
	}
	req := DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "big.bin", Untracked: true}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got, err := loadFileDiff(context.Background(), newGitRunner(), rr, req, 1, 0, nil)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != DiffBinary || got.SizeNew != size || got.SizeOld != 0 ||
		got.Key != diffKeyFor(req) || got.Old != "" || got.New != "" {
		t.Fatalf("20 MiB .bin diff = %+v", got)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("20 MiB .bin classification allocated %d bytes (file size %d)", allocated, size)
	if allocated > 16<<10 {
		t.Fatalf("classifying a 20 MiB non-NUL .bin allocated %d bytes, want under 16 KiB", allocated)
	}
}
