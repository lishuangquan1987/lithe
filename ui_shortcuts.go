package main

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type shortcutDialogState struct {
	open *ui.Signal[bool]
}

func newShortcutDialogState() *shortcutDialogState {
	return &shortcutDialogState{open: ui.NewSignal(false)}
}

// shortcutEntry is one row of the shortcut reference.
type shortcutEntry struct {
	Keys   string
	Action string
}

// shortcutEntries lists only the bindings Lithe really registers. Ctrl+1/2/3
// follow SourceTree 3.4.30; F5 / Ctrl+R and the other rows are Lithe's own
// common bindings.
func shortcutEntries(goos string) []shortcutEntry {
	mod := "Ctrl"
	if goos == "darwin" {
		mod = "⌘"
	}
	return []shortcutEntry{
		{mod + "+1", "文件状态"},
		{mod + "+2", "History"},
		{mod + "+3", "Search"},
		{mod + "+R / F5", "刷新当前仓库"},
		{mod + "+F", "聚焦 History / Search 的过滤框"},
		{mod + "+Enter", "在提交信息框中提交"},
		{mod + "+O", "打开仓库…"},
		{mod + "+W", "关闭当前页签"},
		{mod + "+,", "设置…"},
		{"Esc", "关闭当前对话框或菜单"},
	}
}

// shortcutHint turns an action label into its menu-row label with the keys
// that trigger it. Dropdown items have no separate shortcut column.
func shortcutHint(label, keys string) string {
	return label + " (" + keys + ")"
}

func (a *app) openShortcutDialog() {
	a.dialogs().shortcuts.open.Set(true)
}

func (a *app) mountShortcutDialog() {
	st := a.dialogs().shortcuts
	t := ui.Untrack(ui.Current().Theme)
	a.dialogBase(st.open, "快捷键表", 560, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			for _, entry := range shortcutEntries(runtime.GOOS) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(2, 4)).Children(func() {
					ui.Text(entry.Keys).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(t.Text), s.Width(150), s.Shrink(0))
					ui.Text(entry.Action).Style(s.FontSize(13), s.TextColor(t.Text), s.Grow(1))
				})
			}
			ui.Text(shortcutWord()+"+1 / "+shortcutWord()+"+2 / "+shortcutWord()+"+3 与 SourceTree 3.4.30 对齐；F5 / "+shortcutWord()+"+R 刷新与其余快捷键为 Lithe 常用绑定。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill), s.PaddingTop(6))
		})
	}, modalAction{label: "关闭", primary: true, autoFocus: true, onClick: func() { st.open.Set(false) }})
}
