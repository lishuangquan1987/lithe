package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests, as fast as a unit test.
func TestWelcomeView(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	tt := ui.NewTester(a.view, 720, 480)
	t.Cleanup(tt.Close)

	for _, want := range []string{"Lithe", "轻盈、原生、不卡顿的 Git 客户端", "打开仓库", "初始化仓库", "还没有打开过仓库"} {
		if !tt.HasText(want) {
			t.Errorf("welcome screen does not show %q, texts: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
	if eff := tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("effects that would never run again: %v", eff)
	}
}
