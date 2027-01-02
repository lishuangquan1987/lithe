package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Regression guard for MyGo #5029/#5030, fixed in v1.0.0-beta.20: laying out
// only what changed in a box may mount a list's rows and grow the node table.
// If the box's layout bits are then cleared in the old table, later changes
// stop at it and content below the list never moves.
func TestUILayoutAfterRowsGrowNodes(t *testing.T) {
	numbers := make([]int, 60)
	for i := range numbers {
		numbers[i] = i
	}
	key := func(i int) int { return i }
	on, count := ui.NewSignal(false), ui.NewSignal(1)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(300), s.Height(500)).Children(func() {
			ui.Column().Style(s.Height(500), s.Overflow(s.Scroll)).Children(func() {
				ui.Column().Style(s.Height(300), s.Overflow(s.Scroll)).Children(func() {
					ui.Show(on.Get, func() {
						ui.List(func() []int { return numbers }, key, func(int, ui.ListRow) {
							for range 100 {
								ui.Text("x")
							}
						}).Style(s.Height(200))
					})
				})
				ui.Show(func() bool { return !on.Get() }, func() { ui.Text("a bar") })
				ui.List(func() []int { return numbers[:count.Get()] }, key, func(int, ui.ListRow) {
					ui.Box().Style(s.Height(20))
				})
				ui.Text("below")
			})
		})
	}, 300, 500)
	defer tt.Close()
	tt.Frame()
	on.Set(true)
	tt.Frame()
	for _, n := range []int{1, 4} {
		count.Set(n)
		tt.Frame()
		if r, ok := tt.Find("below"); !ok || r.Y != 300+float32(n)*20 {
			t.Errorf("under a list of %d rows: %+v, want y %d", n, r, 300+n*20)
		}
	}
}
