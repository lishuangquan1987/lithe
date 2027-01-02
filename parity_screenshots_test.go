package main

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func saveParityScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("docs", "acceptance", "parity")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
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

// settleParityScreenshot removes any hover state inherited from the tester's
// default pointer position before encoding the image.
func settleParityScreenshot(tt *ui.Tester) {
	tt.MoveTo(ui.Point{X: 1076, Y: 696})
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
}

// TestHistoryViewDrawsGraphWithinRow guards the custom Painter coordinates:
// historyGraphDraw must offset the node into its row box rather than drawing
// at window coordinates where the row clip hides it.
func TestHistoryViewDrawsGraphWithinRow(t *testing.T) {
	a, tt := screenshotShellFixture(t, shellTestMeta(), "light")
	a.sidebarPick.Set("history")
	tt.Frame()
	waitTesterUntil(t, tt, "history graph", func() bool {
		return tt.HasText("过滤提交") && tt.HasText("Document the first milestone")
	})
	settleParityScreenshot(tt)
	rect, ok := tt.Find("Document the first milestone")
	if !ok {
		t.Fatal("history row subject was not laid out")
	}
	img := tt.Image()
	lightPalette := [][3]byte{{22, 119, 255}, {19, 194, 194}, {82, 196, 26}, {250, 173, 20},
		{114, 46, 209}, {235, 47, 150}, {250, 84, 28}, {47, 84, 235}}
	painted := 0
	for y := int(rect.Y) - 6; y <= int(rect.Y+rect.H)+6; y++ {
		for x := int(rect.X) - 40; x < int(rect.X)-3; x++ {
			off := img.PixOffset(x, y)
			pixel := [3]byte{img.Pix[off], img.Pix[off+1], img.Pix[off+2]}
			for _, c := range lightPalette {
				if pixel == c {
					painted++
					break
				}
			}
		}
	}
	if painted == 0 {
		t.Fatal("history row reserved the graph column but drew no graph palette pixels inside it")
	}
}

// TestWriteParityScreenshots renders representative M1 parity views with the
// in-process tester. They are not screenshots of a real desktop window.
func TestWriteParityScreenshots(t *testing.T) {
	if os.Getenv("LITHE_WRITE_PARITY_SCREENSHOTS") != "1" {
		t.Skip("set LITHE_WRITE_PARITY_SCREENSHOTS=1 to regenerate docs/acceptance/parity PNGs")
	}
	for _, mode := range []string{"light", "dark"} {
		cfg := appTestConfig()
		cfg.Theme = mode
		a, _ := newViewTestApp(cfg)
		a.themeDark = func() bool { return mode == "dark" }
		tt := ui.NewTester(a.view, 1080, 700)
		tt.Frame()
		settleParityScreenshot(tt)
		saveParityScreenshot(t, tt, "welcome-"+mode+".png")
		tt.Close()
	}
	for _, mode := range []string{"light", "dark"} {
		meta := wcTestMeta()
		a, tt := screenshotShellFixture(t, meta, mode)
		a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
			return wcTestPatch(req), nil
		}
		a.sidebarPick.Set("working")
		a.selectedWCFile.Set("u\x00main.go")
		tt.Frame()
		waitTesterUntil(t, tt, "workcopy screenshot diff", func() bool { return tt.HasText("暂存此块") })
		settleParityScreenshot(tt)
		saveParityScreenshot(t, tt, "workcopy-"+mode+".png")
	}
	for _, mode := range []string{"light", "dark"} {
		meta := shellTestMeta()
		a, tt := screenshotShellFixture(t, meta, mode)
		a.sidebarPick.Set("history")
		tt.Frame()
		waitTesterUntil(t, tt, "history screenshot", func() bool {
			return tt.HasText("过滤提交") && tt.HasText("变更文件")
		})
		settleParityScreenshot(tt)
		saveParityScreenshot(t, tt, "history-"+mode+".png")
	}
	for _, mode := range []string{"light", "dark"} {
		meta := shellTestMeta()
		a, tt := screenshotShellFixture(t, meta, mode)
		a.sidebarPick.Set("search")
		tt.Frame()
		waitTesterUntil(t, tt, "search screenshot controls", func() bool {
			return tt.HasText("输入搜索内容开始查找") && tt.HasText("搜索全部历史")
		})
		a.search.text.Set("milestone")
		tt.Frame()
		waitTesterUntil(t, tt, "search screenshot hit", func() bool {
			return tt.HasText("命中 1 条") && tt.HasText("Document the first milestone")
		})
		for i := 0; i < 4; i++ {
			tt.Frame()
		}
		settleParityScreenshot(tt)
		saveParityScreenshot(t, tt, "search-"+mode+".png")
	}
	for _, mode := range []string{"light", "dark"} {
		cfg := appTestConfig()
		cfg.Theme = mode
		a, _ := newViewTestApp(cfg)
		a.themeDark = func() bool { return mode == "dark" }
		tt := ui.NewTester(a.view, 1080, 700)
		t.Cleanup(tt.Close)
		tt.Frame()
		parityDialogs.Clone(a, Meta{})
		tt.Frame()
		st := a.dialogs().clone
		st.url.Set("https://example.invalid/org/lithe.git")
		st.parent.Set(`C:\Work\repos`)
		st.dirName.Set("lithe")
		tt.Frame()
		waitTesterUntil(t, tt, "clone dialog screenshot", func() bool {
			return tt.HasText("来源 URL") && tt.HasText("目标目录") && tt.HasText("克隆")
		})
		settleParityScreenshot(tt)
		saveParityScreenshot(t, tt, "clone-dialog-"+mode+".png")
	}
	for _, mode := range []string{"light", "dark"} {
		a, tt := screenshotShellFixture(t, shellTestMeta(), mode)
		a.openShortcutDialog()
		tt.Frame()
		waitTesterUntil(t, tt, "shortcut dialog screenshot", func() bool {
			return tt.HasText("快捷键表") && tt.HasText("关闭当前对话框或菜单")
		})
		settleParityScreenshot(tt)
		saveParityScreenshot(t, tt, "shortcut-dialog-"+mode+".png")
	}
}
