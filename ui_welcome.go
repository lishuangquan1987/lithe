package main

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// middleEllipsis shortens a too long path in the middle so both its root hint
// and its name stay visible. Measured in runes.
func middleEllipsis(text string, max int) string {
	runes := []rune(text)
	if max <= 0 || len(runes) <= max {
		return text
	}
	if max == 1 {
		return "…"
	}
	keep := max - 1
	head := keep / 2
	tail := keep - head
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}

func welcomeView(a *app) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(
		s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(24), s.Gap(10),
	).Children(func() {
		ui.Text("Lithe").Style(s.FontSize(28), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Text("轻盈、原生、不卡顿的 Git 客户端").Style(s.FontSize(13), s.TextColor(t.TextMuted))
		ui.Show(func() bool {
			return a.openBusy.Get() && !slices.Contains(a.recentRepos.Get(), a.openTarget.Get())
		}, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ant.Spinner()
				ui.Text("正在打开仓库…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
		})

		ui.Column().Style(s.Width(560), s.MaxWidth(560), s.Gap(6)).Children(func() {
			ui.Text("最近仓库").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.TextMuted))
			ui.Show(func() bool { return len(a.recentRepos.Get()) == 0 },
				func() {
					ant.Empty(ant.EmptyDescription("还没有打开过仓库"))
				},
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(4), s.Background(t.Surface),
						s.Radius(t.Radius)).Children(func() {
						ui.For(a.recentRepos, func(path string) string { return path }, func(path string) {
							recentRepoRow(a, path)
						})
					})
				},
			)
		})

		ui.Row().Style(s.Gap(12), s.Justify(s.Center), s.Padding(10)).Children(func() {
			open := ant.Button("打开仓库…", ant.Primary(), ant.OnClick(a.chooseAndOpen))
			open.Disabled(func() bool { return a.openBusy.Get() })
			init := ant.Button("初始化仓库…", ant.OnClick(a.chooseAndInit))
			init.Disabled(func() bool { return a.openBusy.Get() })
			if parityDialogs.Clone == nil {
				ant.Tooltip("克隆对话框尚未接入", func() {
					clone := ant.Button("克隆仓库…", ant.Disabled(true))
					clone.Disabled(func() bool { return a.openBusy.Get() || parityDialogs.Clone == nil })
				})
			} else {
				clone := ant.Button("克隆仓库…", ant.OnClick(func() {
					if parityDialogs.Clone != nil {
						parityDialogs.Clone(a, Meta{})
					}
				}))
				clone.Disabled(func() bool { return a.openBusy.Get() })
			}
		})
	})
}

func recentRepoRow(a *app, path string) {
	t := ui.Untrack(ui.Current().Theme)
	row := ui.Row().Style(
		s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Gap(8),
		s.Padding(4, 8), s.Radius(t.Radius),
		s.Hover(s.Background(t.SurfaceHover)),
	).Disabled(func() bool { return a.openBusy.Get() })

	row.Children(func() {
		hit := ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Gap(8)).
			OnClick(func() { a.openRepo(path) })
		hit.Children(func() {
			ui.Text(func() string { return middleEllipsis(path, 72) }).
				Style(s.FontSize(13), s.TextColor(t.Text), s.Grow(1)).
				Tooltip(path)
			ui.Show(func() bool { return a.openBusy.Get() && a.openTarget.Get() == path }, func() {
				ant.Spinner().Label("正在打开仓库")
			})
		})
		pin := ant.Button("置顶", ant.ButtonText(), ant.AriaLabel("置顶最近仓库 "+path),
			ant.OnClick(func() { a.pinRecentRepo(path) }))
		pin.Disabled(func() bool {
			recent := a.recentRepos.Get()
			return a.openBusy.Get() || len(recent) == 0 || recent[0] == path
		})
		remove := ant.Button("移除", ant.ButtonText(), ant.OnClick(func() { a.forgetRecentRepo(path) }))
		remove.Disabled(func() bool { return a.openBusy.Get() })
	})
	row.ContextMenu(func(m *ui.Menu) {
		pinItem := m.Item("置顶")
		if recent := a.recentRepos.Peek(); a.openBusy.Peek() || (len(recent) > 0 && recent[0] == path) {
			pinItem.Disabled(true)
		}
		pinItem.OnClick(func() {
			if !a.openBusy.Peek() {
				a.pinRecentRepo(path)
			}
		})
		removeItem := m.Item("移除")
		if a.openBusy.Peek() {
			removeItem.Disabled(true)
		}
		removeItem.OnClick(func() {
			if !a.openBusy.Peek() {
				a.forgetRecentRepo(path)
			}
		})
	})
}
