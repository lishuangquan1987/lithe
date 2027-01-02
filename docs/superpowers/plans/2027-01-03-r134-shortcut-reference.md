# R134：快捷键表与菜单快捷键提示

- 日期：2027-01-03。状态：实现、验证与独立审核通过，等待提交/推送；本记录随实现提交一起进入正式 `main`。
- 目标：补齐 M2“快捷键表与菜单栏”中缺失的快捷键表与菜单快捷键提示，提升可发现性与键盘操作体验；不表示 M2 退出标准或完整 SourceTree parity 完成。

## 已交付范围

| 内容 | 实现位置 | 验收要点 |
| --- | --- | --- |
| 快捷键表对话框 | `ui_shortcuts.go`（`shortcutEntries`、`mountShortcutDialog`）、`ui_dialogs.go` | 只列真实注册的绑定：`Ctrl/Cmd+1/2/3`、`Ctrl/Cmd+R / F5`、`Ctrl/Cmd+F`、`Ctrl/Cmd+Enter`、`Ctrl/Cmd+O`、`Ctrl/Cmd+W`、`Ctrl/Cmd+,`、`Esc`；底部注明 `Ctrl+1/2/3` 对齐 SourceTree 3.4.30，`F5 / Ctrl+R` 等为 Lithe 常用绑定；Esc 与“关闭”均可关闭 |
| 入口 | `ui_shell.go` | 帮助菜单“快捷键表…”，工具栏“更多”菜单“快捷键表…”；无仓库时也可打开 |
| 菜单快捷键提示 | `ui_shell.go`（`menuShortcutItem`） | 文件（打开、关闭页签）、查看（文件状态、History、Search、刷新）、工具（设置）的启用项显示真实快捷键；禁用项只显示原因，不显示无法执行的快捷键 |
| 新快捷键 | `ui_dialogs.go` | `Ctrl/Cmd+O` 打开仓库（已有打开操作时不重复触发目录选择）；`Ctrl/Cmd+W` 关闭当前页签（所属页签写入进行中由 `closeRepo` 拒绝并提示）；`Ctrl/Cmd+,` 打开设置 |
| `Ctrl/Cmd+F` 补齐 Search | `ui_search.go`（`focusSearchInput`）、`ui_dialogs.go` | History 聚焦“过滤提交”，Search 聚焦“搜索内容”，文件状态/其它视图不处理，与快捷键表描述一致 |
| 截图 | `parity_screenshots_test.go`、`docs/acceptance/parity/shortcut-dialog-{light,dark}.png` | 亮/暗 × 紧凑密度，1080×700，`ui.NewTester` 进程内渲染，**不是真机截图** |

## 测试与验证（真实执行）

- 新增 `ui_shortcuts_test.go`（5 个 top-level 测试）：
  - `TestShortcutReferenceOpensFromHelpAndListsRealBindings`：帮助菜单入口、“更多”入口、10 行键位/动作文本、`Untracked()` 为空、Esc 与“关闭”关闭；
  - `TestViewMenuShowsShortcutHints`：查看菜单 4 条提示且点击后真实切换视图；
  - `TestShortcutOpenCloseAndSettings`：`Ctrl/Cmd+O` 正常与 `openBusy` 守卫、`Ctrl/Cmd+,` 调用设置钩子、`Ctrl/Cmd+W` 写入中不关闭且完成后关闭页签；
  - `TestCtrlFFocusesSearchInput`：Search 中移走焦点后按 `Ctrl/Cmd+F` 重新聚焦“搜索内容”；
  - `TestDisabledMenuItemsShowReasonWithoutShortcut`：无仓库时禁用菜单项显示原因且不显示快捷键提示。
- 基线（`9ebfce1`）：`go test -json -count=1 -timeout 30m ./...` 退出 0，**764 pass / 0 fail / 6 skip**，无 DATA RACE；证据 `%TEMP%\lithe-r133-evidence\baseline-full.json`。
- 最终实现（2027-01-03 00:20:43–00:27:40）：同一命令退出 0，**769 pass / 0 fail / 6 skip**，无 DATA RACE；新增 5 个测试均 PASS（0.04/0.03/0.04/0.02/0.01s）。证据 `%TEMP%\lithe-r133-evidence\shortcuts-full-final.json`。
- 定向：`go test -run 'TestShortcut|TestViewMenuShowsShortcutHints|TestCtrlFFocusesSearchInput|TestDisabledMenuItemsShowReasonWithoutShortcut|TestShell|TestShortcutRefreshViewsAndFilter|TestWorkspaceShortcutsCtrl1To3' -count=5 -timeout 300s .` PASS 4.722s；证据 `shortcuts-targeted-count5.txt`。
- `go tool mygo vet .` 退出 0；证据 `shortcuts-vet.txt`。
- 截图走查：`shortcut-dialog-light.png` / `shortcut-dialog-dark.png` 已人工查看，键位列、动作列、底部说明与按钮可读；生成器只新增这两个分支，运行后已还原既有 4 张落后 parity 图片（history/search），未纳入提交。

## 独立审核

- 首轮审核 `review-r133-shortcuts`（无实现上下文，仅获得目标/验收、文档、diff 与验证结果）发现 1 个中等问题：快捷键表把 Search 列为 `Ctrl/Cmd+F` 目标，但实际只有 History 支持；其余验收项无问题。
- 处理：采用“让 Search 也真实聚焦”的方案，新增 `focusSearchInput` 钩子、按 `sidebarPick` 分派，并补 `TestCtrlFFocusesSearchInput` 与“更多”入口/禁用项提示测试；同步更新 `docs/interactions.md` §2.2、§9。
- 复核：`review-r133-shortcuts` 第二次确认问题已修复、无新增阻断；独立复跑 7 个相关测试 `-count=5` PASS、`go tool mygo vet .` 退出 0，并复核全量运行中无失败；最终全量结果（769 pass / 0 fail / 6 skip、无 DATA RACE）作为提交前确认。
- 审核提出的“工具/文件菜单启用态提示仅静态审查”“History 聚焦由既有测试覆盖”列为非阻塞观察，不改变结论。

## 边界

- 快捷键表只列 Lithe 实际注册的绑定，不代表 SourceTree 3.4.30 的全部快捷键已被复刻；`Ctrl+1/2/3` 为现场核实的 SourceTree 绑定，`F5`/`Ctrl+R` 为 Lithe 兼容绑定。
- 本次未新增主题切换、语言切换、操作输出面板或文件图标；M2 其余项、M1 真机人工验收、性能预算与完整 SourceTree parity 仍未完成。
- 菜单项快捷键以括号文本显示，而非独立右对齐列；这是当前 ant `MenuItem` 能力下的呈现方式，不构成库缺陷。
- 相关文档提交 `aa4d7f9` 的 CI [run 53322964250](https://github.com/lishuangquan1987/lithe/actions/runs/53322964250) 已三端 success（Ubuntu 含 race、Windows、macOS）；本次实现提交的真实 CI 结果在后续文档提交记录。
