package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStartupLightAndDarkThemeRenderDifferently(t *testing.T) {
	lightA, lightTT := screenshotShellFixture(t, shellTestMeta(), "light")
	darkA, darkTT := screenshotShellFixture(t, shellTestMeta(), "dark")
	if lightA.cfg.Theme != "light" || darkA.cfg.Theme != "dark" {
		t.Fatalf("startup themes = %q/%q", lightA.cfg.Theme, darkA.cfg.Theme)
	}
	lr, lok := lightTT.Find("WORKSPACE")
	dr, dok := darkTT.Find("WORKSPACE")
	if !lok || !dok {
		t.Fatalf("WORKSPACE missing: light=%v dark=%v", lok, dok)
	}
	if lr.X != dr.X || lr.Y != dr.Y || lr.W != dr.W || lr.H != dr.H {
		t.Fatalf("startup layout jitter: light=%+v dark=%+v", lr, dr)
	}
	li, di := lightTT.Image(), darkTT.Image()
	if li.Bounds() != di.Bounds() {
		t.Fatalf("image bounds: %v vs %v", li.Bounds(), di.Bounds())
	}
	diff := 0
	for y := 0; y < li.Bounds().Dy(); y += 8 {
		for x := 0; x < li.Bounds().Dx(); x += 8 {
			if li.RGBAAt(x, y) != di.RGBAAt(x, y) {
				diff++
			}
		}
	}
	if diff < 100 {
		t.Fatalf("light and dark startup images differ in only %d sampled pixels", diff)
	}
	t.Logf("startup theme pixels differ in %d sampled cells; WORKSPACE rect=%+v", diff, lr)
}

func TestDiffViewReflowsOnWindowResizeWithoutRemount(t *testing.T) {
	req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: fakeRepo("/repo/resize")}
	longOld := strings.Repeat("old line\n", 80)
	longNew := strings.Repeat("new line\n", 80)
	f := newDiffFixture(t, req, 'M', func(_ context.Context, _ int32, r DiffRequest) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(r), Kind: DiffText, Old: longOld, New: longNew}, nil
	})
	waitTesterUntil(t, f.tt, "diff loaded", func() bool { return f.tt.HasText("Old text") })
	oldBefore, ok := f.tt.AccessByRole(ui.RoleTextField, "Old text")
	if !ok || oldBefore.Bounds.W <= 0 {
		t.Fatalf("Old text before resize: ok=%v %+v", ok, oldBefore)
	}
	newBefore, ok := f.tt.AccessByRole(ui.RoleTextField, "New text")
	if !ok || newBefore.Bounds.W <= 0 {
		t.Fatalf("New text before resize: ok=%v %+v", ok, newBefore)
	}
	callsBefore := f.calls.Load()
	remakesBefore := len(f.tt.Remakes())
	madeBefore := f.tt.Stats().Made

	f.tt.Resize(700, 480)
	f.tt.Frame()
	oldAfter, ok := f.tt.AccessByRole(ui.RoleTextField, "Old text")
	if !ok || oldAfter.Bounds.W <= 0 || oldAfter.Bounds.W >= oldBefore.Bounds.W {
		t.Fatalf("Old text did not shrink on resize: before=%+v after=%+v", oldBefore, oldAfter)
	}
	newAfter, ok := f.tt.AccessByRole(ui.RoleTextField, "New text")
	if !ok || newAfter.Bounds.W <= 0 || newAfter.Bounds.W >= newBefore.Bounds.W {
		t.Fatalf("New text did not shrink on resize: before=%+v after=%+v", newBefore, newAfter)
	}
	if f.calls.Load() != callsBefore {
		t.Fatalf("resize reloaded the diff: calls %d -> %d", callsBefore, f.calls.Load())
	}
	if !strings.Contains(oldAfter.Value, "old line") || !strings.Contains(newAfter.Value, "new line") {
		t.Fatalf("diff text lost after shrink: old=%q new=%q", oldAfter.Value, newAfter.Value)
	}
	remade := 0
	for _, r := range f.tt.Remakes()[remakesBefore:] {
		if r.Remade() {
			remade++
		}
	}
	madeDelta := f.tt.Stats().Made - madeBefore
	if remade != 0 || madeDelta != 0 {
		t.Fatalf("resize remounted dynamic content: remades=%d madeDelta=%d", remade, madeDelta)
	}
	t.Logf("resize to 700x480: oldW %.1f→%.1f newW %.1f→%.1f remades=%d madeDelta=%d",
		oldBefore.Bounds.W, oldAfter.Bounds.W, newBefore.Bounds.W, newAfter.Bounds.W,
		remade, madeDelta)

	remakesBefore = len(f.tt.Remakes())
	madeBefore = f.tt.Stats().Made
	f.tt.Resize(900, 600)
	f.tt.Frame()
	oldBack, ok := f.tt.AccessByRole(ui.RoleTextField, "Old text")
	if !ok || oldBack.Bounds.W <= 0 {
		t.Fatalf("Old text missing after resizing back: ok=%v %+v", ok, oldBack)
	}
	if d := oldBack.Bounds.W - oldBefore.Bounds.W; d < -0.5 || d > 0.5 {
		t.Fatalf("Old text width did not restore: before=%.1f after=%+v", oldBefore.Bounds.W, oldBack)
	}
	if oldBack.Bounds.W < oldAfter.Bounds.W {
		t.Fatalf("Old text did not reflow back: after=%+v back=%+v", oldAfter, oldBack)
	}
	remade = 0
	for _, r := range f.tt.Remakes()[remakesBefore:] {
		if r.Remade() {
			remade++
		}
	}
	backMadeDelta := f.tt.Stats().Made - madeBefore
	if remade != 0 {
		t.Fatalf("resizing back remounted content: remades=%d", remade)
	}
	t.Logf("resize back to 900x600: oldW %.1f remades=%d madeDelta=%d",
		oldBack.Bounds.W, remade, backMadeDelta)
	if f.calls.Load() != callsBefore {
		t.Fatalf("resizing back reloaded the diff: %d -> %d", callsBefore, f.calls.Load())
	}
	if !strings.Contains(oldBack.Value, "old line") {
		t.Fatalf("old diff text lost after resizing back: %q", oldBack.Value)
	}
}
