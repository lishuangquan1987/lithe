package main

import (
	"context"
	"fmt"
	"math"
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
	for _, one := range []struct {
		name string
		tt   *ui.Tester
		want ui.Rect
	}{{"light", lightTT, lr}, {"dark", darkTT, dr}} {
		for frame := 0; frame < 12; frame++ {
			one.tt.Frame()
			got, ok := one.tt.Find("WORKSPACE")
			if !ok || got.X != one.want.X || got.Y != one.want.Y ||
				got.W != one.want.W || got.H != one.want.H {
				t.Fatalf("%s startup frame %d moved WORKSPACE: got=%+v want=%+v ok=%v",
					one.name, frame, got, one.want, ok)
			}
		}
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

// TestDiffViewReflowsAcrossIntermediateSizesWithoutJitter measures the stable
// layout after each intermediate Resize. Tester.Resize draws a frame, and the
// explicit Frame below draws a second stable frame; it does not sample the
// first frame or each intermediate paint. It looks for negative sizes, text
// fields outside the window or overlapping, and a width or height that does
// not move in the resizing direction.
func TestDiffViewReflowsAcrossIntermediateSizesWithoutJitter(t *testing.T) {
	req := DiffRequest{Source: DiffUnstaged, Path: "main.go", Repo: fakeRepo("/repo/resize-steps")}
	longOld := strings.Repeat("old line\n", 80)
	longNew := strings.Repeat("new line\n", 80)
	f := newDiffFixture(t, req, 'M', func(_ context.Context, _ int32, r DiffRequest) (FileDiff, error) {
		return FileDiff{Key: diffKeyFor(r), Kind: DiffText, Old: longOld, New: longNew}, nil
	})
	waitTesterUntil(t, f.tt, "diff loaded", func() bool { return f.tt.HasText("Old text") })
	callsBefore := f.calls.Load()
	remakesBefore := len(f.tt.Remakes())
	measured := func(label string, width, height float32) (ui.AccessInfo, ui.AccessInfo) {
		t.Helper()
		oldInfo, oldOK := f.tt.AccessByRole(ui.RoleTextField, "Old text")
		newInfo, newOK := f.tt.AccessByRole(ui.RoleTextField, "New text")
		if !oldOK || !newOK || oldInfo.Bounds.W <= 0 || newInfo.Bounds.W <= 0 ||
			oldInfo.Bounds.H <= 0 || newInfo.Bounds.H <= 0 {
			t.Fatalf("%s: diff text rect invalid old=%+v new=%+v ok=%v/%v",
				label, oldInfo.Bounds, newInfo.Bounds, oldOK, newOK)
		}
		for what, r := range map[string]ui.Rect{"old": oldInfo.Bounds, "new": newInfo.Bounds} {
			if r.W < 0 || r.H < 0 || r.X < -0.01 || r.Y < -0.01 ||
				r.X+r.W > width+0.5 || r.Y+r.H > height+0.5 {
				t.Fatalf("%s: %s text rect outside %gx%g or negative: %+v",
					label, what, width, height, r)
			}
		}
		overlapW := math.Min(float64(oldInfo.Bounds.X+oldInfo.Bounds.W),
			float64(newInfo.Bounds.X+newInfo.Bounds.W)) -
			math.Max(float64(oldInfo.Bounds.X), float64(newInfo.Bounds.X))
		overlapH := math.Min(float64(oldInfo.Bounds.Y+oldInfo.Bounds.H),
			float64(newInfo.Bounds.Y+newInfo.Bounds.H)) -
			math.Max(float64(oldInfo.Bounds.Y), float64(newInfo.Bounds.Y))
		if overlapW > 0.5 && overlapH > 0.5 {
			t.Fatalf("%s: Old/New text rects overlap: old=%+v new=%+v",
				label, oldInfo.Bounds, newInfo.Bounds)
		}
		for _, a := range f.tt.AccessAll() {
			if a.Bounds.W < 0 || a.Bounds.H < 0 {
				t.Fatalf("%s: negative access rect role=%v name=%q bounds=%+v",
					label, a.Role, a.Name, a.Bounds)
			}
		}
		if !strings.Contains(oldInfo.Value, "old line") || !strings.Contains(newInfo.Value, "new line") {
			t.Fatalf("%s: diff text lost old=%q new=%q", label, oldInfo.Value, newInfo.Value)
		}
		if f.calls.Load() != callsBefore {
			t.Fatalf("%s: resize reloaded the diff: calls %d -> %d", label, callsBefore, f.calls.Load())
		}
		t.Logf("%s: old=%+v new=%+v", label, oldInfo.Bounds, newInfo.Bounds)
		return oldInfo, newInfo
	}

	old, new := measured("900x600", 900, 600)
	baseOldW, baseNewW := old.Bounds.W, new.Bounds.W
	baseOldY, baseOldH := old.Bounds.Y, old.Bounds.H
	baseNewY, baseNewH := new.Bounds.Y, new.Bounds.H
	prevOldW, prevNewW := baseOldW, baseNewW
	widths := []float32{900, 860, 820, 780, 740, 700}
	for _, width := range widths[1:] {
		f.tt.Resize(width, 600)
		f.tt.Frame()
		label := fmt.Sprintf("shrink %gx600", width)
		old, new = measured(label, width, 600)
		if old.Bounds.W >= prevOldW-0.01 || new.Bounds.W >= prevNewW-0.01 {
			t.Fatalf("%s: DiffView width did not strictly shrink: old %.1f→%.1f new %.1f→%.1f",
				label, prevOldW, old.Bounds.W, prevNewW, new.Bounds.W)
		}
		if math.Abs(float64(old.Bounds.Y-baseOldY)) > 0.5 ||
			math.Abs(float64(old.Bounds.H-baseOldH)) > 0.5 ||
			math.Abs(float64(new.Bounds.Y-baseNewY)) > 0.5 ||
			math.Abs(float64(new.Bounds.H-baseNewH)) > 0.5 {
			t.Fatalf("%s: vertical DiffView geometry moved during width-only shrink: old=%+v new=%+v",
				label, old.Bounds, new.Bounds)
		}
		prevOldW, prevNewW = old.Bounds.W, new.Bounds.W
	}
	for _, width := range []float32{740, 780, 820, 860, 900} {
		f.tt.Resize(width, 600)
		f.tt.Frame()
		label := fmt.Sprintf("grow %gx600", width)
		old, new = measured(label, width, 600)
		if old.Bounds.W <= prevOldW+0.01 || new.Bounds.W <= prevNewW+0.01 {
			t.Fatalf("%s: DiffView width did not strictly grow: old %.1f→%.1f new %.1f→%.1f",
				label, prevOldW, old.Bounds.W, prevNewW, new.Bounds.W)
		}
		if math.Abs(float64(old.Bounds.Y-baseOldY)) > 0.5 ||
			math.Abs(float64(old.Bounds.H-baseOldH)) > 0.5 ||
			math.Abs(float64(new.Bounds.Y-baseNewY)) > 0.5 ||
			math.Abs(float64(new.Bounds.H-baseNewH)) > 0.5 {
			t.Fatalf("%s: vertical DiffView geometry moved during width-only growth: old=%+v new=%+v",
				label, old.Bounds, new.Bounds)
		}
		prevOldW, prevNewW = old.Bounds.W, new.Bounds.W
	}
	if math.Abs(float64(old.Bounds.W-baseOldW)) > 0.5 ||
		math.Abs(float64(new.Bounds.W-baseNewW)) > 0.5 {
		t.Fatalf("width sweep did not restore: old %.1f→%.1f new %.1f→%.1f",
			baseOldW, old.Bounds.W, baseNewW, new.Bounds.W)
	}

	f.tt.Resize(700, 600)
	f.tt.Frame()
	old, new = measured("700x600 before height sweep", 700, 600)
	heightOldW, heightNewW := old.Bounds.W, new.Bounds.W
	heightOldX, heightNewX := old.Bounds.X, new.Bounds.X
	heightOldY, heightNewY := old.Bounds.Y, new.Bounds.Y
	prevOldH, prevNewH := old.Bounds.H, new.Bounds.H
	for _, height := range []float32{570, 540, 510, 480} {
		f.tt.Resize(700, height)
		f.tt.Frame()
		label := fmt.Sprintf("shrink 700x%g", height)
		old, new = measured(label, 700, height)
		if old.Bounds.H >= prevOldH-0.01 || new.Bounds.H >= prevNewH-0.01 {
			t.Fatalf("%s: DiffView height did not strictly shrink: old %.1f→%.1f new %.1f→%.1f",
				label, prevOldH, old.Bounds.H, prevNewH, new.Bounds.H)
		}
		if math.Abs(float64(old.Bounds.W-heightOldW)) > 0.5 ||
			math.Abs(float64(new.Bounds.W-heightNewW)) > 0.5 {
			t.Fatalf("%s: DiffView width changed during height-only shrink: old=%.1f new=%.1f",
				label, old.Bounds.W, new.Bounds.W)
		}
		if math.Abs(float64(old.Bounds.X-heightOldX)) > 0.5 ||
			math.Abs(float64(new.Bounds.X-heightNewX)) > 0.5 ||
			math.Abs(float64(old.Bounds.Y-heightOldY)) > 0.5 ||
			math.Abs(float64(new.Bounds.Y-heightNewY)) > 0.5 {
			t.Fatalf("%s: DiffView X/Y moved during height-only shrink: old=%+v new=%+v",
				label, old.Bounds, new.Bounds)
		}
		prevOldH, prevNewH = old.Bounds.H, new.Bounds.H
	}
	for _, height := range []float32{510, 540, 570, 600} {
		f.tt.Resize(700, height)
		f.tt.Frame()
		label := fmt.Sprintf("grow 700x%g", height)
		old, new = measured(label, 700, height)
		if old.Bounds.H <= prevOldH+0.01 || new.Bounds.H <= prevNewH+0.01 {
			t.Fatalf("%s: DiffView height did not strictly grow: old %.1f→%.1f new %.1f→%.1f",
				label, prevOldH, old.Bounds.H, prevNewH, new.Bounds.H)
		}
		if math.Abs(float64(old.Bounds.W-heightOldW)) > 0.5 ||
			math.Abs(float64(new.Bounds.W-heightNewW)) > 0.5 {
			t.Fatalf("%s: DiffView width changed during height-only growth: old=%.1f new=%.1f",
				label, old.Bounds.W, new.Bounds.W)
		}
		if math.Abs(float64(old.Bounds.X-heightOldX)) > 0.5 ||
			math.Abs(float64(new.Bounds.X-heightNewX)) > 0.5 ||
			math.Abs(float64(old.Bounds.Y-heightOldY)) > 0.5 ||
			math.Abs(float64(new.Bounds.Y-heightNewY)) > 0.5 {
			t.Fatalf("%s: DiffView X/Y moved during height-only growth: old=%+v new=%+v",
				label, old.Bounds, new.Bounds)
		}
		prevOldH, prevNewH = old.Bounds.H, new.Bounds.H
	}
	f.tt.Resize(900, 600)
	f.tt.Frame()
	old, new = measured("restore 900x600", 900, 600)
	if math.Abs(float64(old.Bounds.W-baseOldW)) > 0.5 ||
		math.Abs(float64(new.Bounds.W-baseNewW)) > 0.5 {
		t.Fatalf("final width did not restore: old %.1f→%.1f new %.1f→%.1f",
			baseOldW, old.Bounds.W, baseNewW, new.Bounds.W)
	}
	if math.Abs(float64(old.Bounds.H-baseOldH)) > 0.5 ||
		math.Abs(float64(new.Bounds.H-baseNewH)) > 0.5 {
		t.Fatalf("final height did not restore: old %.1f→%.1f new %.1f→%.1f",
			baseOldH, old.Bounds.H, baseNewH, new.Bounds.H)
	}
	remades := 0
	for _, r := range f.tt.Remakes()[remakesBefore:] {
		if r.Remade() {
			remades++
		}
	}
	if remades != 0 {
		t.Fatalf("incremental resize remounted dynamic content: remades=%d", remades)
	}
}
