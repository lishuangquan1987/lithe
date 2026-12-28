package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests, as fast as a unit test.
func TestWelcomeView(t *testing.T) {
	tt := ui.NewTester(view, 720, 480)
	if !tt.HasText("Lithe") {
		t.Fatalf("welcome screen does not show the app name, texts: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}
