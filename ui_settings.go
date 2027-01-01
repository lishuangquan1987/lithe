package main

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

type settingsDialogState struct {
	open         *ui.Signal[bool]
	theme        *ui.Signal[string]
	followSystem *ui.Signal[bool]
	layout       *ui.Signal[string]
	debounce     *ui.Signal[string]
	maxWait      *ui.Signal[string]
	err          *ui.Signal[string]
}

func newSettingsDialogState() *settingsDialogState {
	return &settingsDialogState{
		open:         ui.NewSignal(false),
		theme:        ui.NewSignal("system"),
		followSystem: ui.NewSignal(false),
		layout:       ui.NewSignal("split"),
		debounce:     ui.NewSignal("3000"),
		maxWait:      ui.NewSignal("15000"),
		err:          ui.NewSignal(""),
	}
}

// settingsConfigFromInputs validates the editable fields as one unit so a
// rejected save never writes half of the form.
func settingsConfigFromInputs(base Config, theme, layout, debounceText, maxWaitText string, followSystem bool) (Config, string) {
	switch theme {
	case "system", "light", "dark":
	default:
		return base, "请选择有效的主题：system、light 或 dark"
	}
	switch layout {
	case "split", "unified":
	default:
		return base, "请选择有效的差异布局：split 或 unified"
	}
	parse := func(label, raw string) (int, string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return 0, label + "不能为空"
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0, label + "必须是整数"
		}
		return n, ""
	}
	debounce, msg := parse("去抖毫秒", debounceText)
	if msg != "" {
		return base, msg
	}
	if debounce != 0 && (debounce < 500 || debounce > 30000) {
		return base, "去抖毫秒必须是 0（关闭监听）或 500–30000 的整数"
	}
	maxWait, msg := parse("最大等待毫秒", maxWaitText)
	if msg != "" {
		return base, msg
	}
	if maxWait < 1000 || maxWait > 120000 {
		return base, "最大等待毫秒必须是 1000–120000 的整数"
	}
	if maxWait < debounce {
		return base, "最大等待毫秒不能小于去抖毫秒"
	}
	cfg := base
	cfg.Theme = theme
	cfg.FollowSystemPreferences = followSystem
	cfg.DiffLayout = layout
	cfg.Watch.DebounceMs = debounce
	cfg.Watch.MaxWaitMs = maxWait
	return cfg, ""
}

func openSettingsDialog(a *app, m Meta) {
	st := a.dialogs().settings
	cfg := a.cfg
	st.theme.Set(cfg.Theme)
	st.followSystem.Set(cfg.FollowSystemPreferences)
	st.layout.Set(cfg.DiffLayout)
	st.debounce.Set(strconv.Itoa(cfg.Watch.DebounceMs))
	st.maxWait.Set(strconv.Itoa(cfg.Watch.MaxWaitMs))
	st.err.Set("")
	st.open.Set(true)
}

func (a *app) saveSettingsDialog() {
	st := a.dialogs().settings
	cfg, msg := settingsConfigFromInputs(a.cfg, st.theme.Peek(), st.layout.Peek(),
		st.debounce.Peek(), st.maxWait.Peek(), st.followSystem.Peek())
	if msg != "" {
		st.err.Set(msg)
		st.open.Set(true)
		return
	}
	oldWatch := a.cfg.Watch
	a.saveConfig(cfg)
	a.diffLayout.Set(cfg.DiffLayout)
	a.applyWatchSettings(oldWatch, cfg.Watch)
	st.err.Set("")
	st.open.Set(false)
	a.notifySuccess("设置已保存")
}

// applyWatchSettings updates the scheduler immediately and starts/stops the
// repository watcher when the listener is switched on or off.
func (a *app) applyWatchSettings(oldWatch, newWatch WatchConfig) {
	if oldWatch == newWatch {
		return
	}
	a.scheduler.SetTiming(
		time.Duration(newWatch.DebounceMs)*time.Millisecond,
		time.Duration(newWatch.MaxWaitMs)*time.Millisecond)
	oldOn := oldWatch.DebounceMs > 0
	newOn := newWatch.DebounceMs > 0
	if oldOn && !newOn {
		a.stopWatcher()
	}
	if !oldOn && newOn && a.repoPath.Peek() != "" && a.repoCtx != nil {
		seq := a.beginWatcherStart()
		go a.startWatcher(a.repoCtx, a.repoGen.Peek(), a.repoInfo.Peek(), seq)
	}
}

func (a *app) mountSettingsDialog() {
	st := a.dialogs().settings
	t := ui.Untrack(ui.Current().Theme)
	recentReason := func(path string) string {
		return path
	}
	a.dialogBase(st.open, "设置", 640, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text("外观").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Text("主题").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ant.RadioGroup(func() {
				ant.Radio(st.theme, "system", "跟随系统")
				ant.Radio(st.theme, "light", "浅色")
				ant.Radio(st.theme, "dark", "深色")
			})
			ui.Text("主题（system 跟随系统 / light 浅色 / dark 深色）保存在配置中，重启 Lithe 后生效；system 在启动时读取系统亮暗，不实时轮询。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ant.Checkbox(st.followSystem, "跟随系统无障碍偏好")
			ui.Text("开启后启用 ant.WithFollowSystem()：叠加系统强调色、高对比度和文字缩放；不跟随系统亮暗，保存后重启 Lithe 生效。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ui.Text("差异布局（split 并排 / unified 统一）").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ant.RadioGroup(func() {
				ant.Radio(st.layout, "split", "并排")
				ant.Radio(st.layout, "unified", "统一")
			})

			ui.Text("文件监听").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.End)).Children(func() {
				deb := ui.TextInput(st.debounce)
				deb.Label("去抖毫秒")
				deb.Style(s.Width(180))
				max := ui.TextInput(st.maxWait)
				max.Label("最大等待毫秒")
				max.Style(s.Width(180))
			})
			ui.Text("去抖 0 关闭文件监听；否则为 500–30000 毫秒。最大等待 1000–120000 毫秒且不小于去抖时间。保存后立即应用到后续文件变化。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))

			ui.Text("最近仓库").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Show(func() bool { return len(a.recentRepos.Get()) == 0 }, func() {
				ant.Empty(ant.EmptyDescription("还没有打开过仓库"))
			}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					ui.For(a.recentRepos, func(path string) string { return path }, func(path string) {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Padding(2, 0)).Children(func() {
							ui.Text(func() string { return middleEllipsis(path, 54) }).
								Style(s.FontSize(12), s.TextColor(t.Text), s.Grow(1)).
								Tooltip(recentReason(path))
							pin := ant.Button("置顶", ant.ButtonText(), ant.AriaLabel("置顶最近仓库 "+path),
								ant.OnClick(func() { a.pinRecentRepo(path) }))
							pin.Disabled(func() bool { return len(a.recentRepos.Get()) == 0 || a.recentRepos.Get()[0] == path })
							rm := ant.Button("移除", ant.ButtonText(), ant.AriaLabel("移除最近仓库 "+path),
								ant.OnClick(func() { a.forgetRecentRepo(path) }))
							rm.Disabled(func() bool { return a.openBusy.Get() })
						})
					})
				})
			})
			ui.Show(func() bool { return st.err.Get() != "" }, func() {
				ui.Text(st.err).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
			})
		})
	}, modalAction{label: "取消", autoFocus: true, onClick: func() { st.open.Set(false) }},
		modalAction{label: "保存", primary: true, onClick: func() { a.saveSettingsDialog() }})
}
