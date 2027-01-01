# M3 跟随系统无障碍偏好 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:subagent-driven-development（推荐）或 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 新增默认关闭的 `followSystemPreferences` 配置和设置页复选框；开启后根视图应用主题时使用 `ant.WithFollowSystem()`，叠加桌面的强调色、高对比度与文字缩放；默认行为不变。

**架构：** `Config` 新增 `FollowSystemPreferences bool`（json `followSystemPreferences`，默认 false，逐字段解码）；`themeToken(mode, systemDark, followSystem)` 在密度选项后追加 `ant.WithFollowSystem()`；`ui_shell.go` 根视图只传一次该配置。设置页新增 bool 信号，随既有表单一起校验/保存原子写配置，改后需重启生效。不新增自定义配色，不改变系统亮暗启动读取策略。

**技术栈：** Go 1.27.3；MyGo v1.0.0-beta.14；mygo-antdesign v2（固定伪版本）；`ui.NewTesterWith(..., ui.TesterOptions{Preferences: ...})` 做无窗口首帧验证。

**范围边界：** 只实现“显式开启后跟随系统强调色/高对比度/文字缩放”且启动时生效。`theme: system` 的亮暗读取规则不变，不轮询、不实时跟随；不新增独立的高对比度预设、不覆盖减少动态效果偏好、不做本地化。无障碍审查等其余 M3 项仍未完成，不勾整条 M3。

**文件：**
- 生产：`config.go`、`ui_theme.go`、`ui_shell.go`、`ui_settings.go`
- 测试：`config_test.go`、`ui_shell_test.go`、`ui_settings_test.go`
- 文档：`docs/persistence.md`、`docs/architecture.md`、`docs/interactions.md`、`docs/roadmap.md`、`CHANGELOG.md`、`docs/acceptance/m3/README.md`
- 截图：`docs/acceptance/m3/system-accessibility-{light,dark}.png`（1080×700，`ui.NewTesterWith`，非真机）
- 计划：`docs/superpowers/plans/2027-01-01-m3-system-accessibility-preferences.md`

---

### 任务 1：配置字段可加载/保存/默认 false

**文件：** 修改 `config.go`、`config_test.go`

- [x] **步骤 1：写配置失败测试**

在 `config_test.go` 新增（使用已有 `loadConfigAt`、`saveConfigAtomic`、`defaultConfig`）：

```go
func TestLoadConfigFollowSystemPreferences(t *testing.T) {
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, time.Local)
	write := func(body string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	got, notice := loadConfigAt(write(`{"followSystemPreferences":true}`), now)
	if notice != configNoticeNone || !got.FollowSystemPreferences {
		t.Fatalf("load followSystemPreferences: notice=%v value=%v", notice, got.FollowSystemPreferences)
	}
	got, _ = loadConfigAt(write(`{"followSystemPreferences":"yes"}`), now)
	if got.FollowSystemPreferences {
		t.Fatal("invalid followSystemPreferences was accepted")
	}
	got, _ = loadConfigAt(write(`{}`), now)
	if got.FollowSystemPreferences {
		t.Fatal("missing followSystemPreferences should default false")
	}
	p := filepath.Join(t.TempDir(), "roundtrip.json")
	cfg := defaultConfig()
	cfg.FollowSystemPreferences = true
	if err := saveConfigAtomic(p, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded, notice := loadConfigAt(p, now)
	if notice != configNoticeNone || !reloaded.FollowSystemPreferences {
		t.Fatalf("roundtrip followSystemPreferences: notice=%v value=%v", notice, reloaded.FollowSystemPreferences)
	}
}
```

运行 `go test -run '^TestLoadConfigFollowSystemPreferences$' -count=1 .`，预期因 `FollowSystemPreferences` 未定义而编译失败。

- [x] **步骤 2：实现字段与解码**

在 `config.go` 的 `Config` 中 `Theme` 字段后加：
`FollowSystemPreferences bool `json:"followSystemPreferences"``。
在 `loadConfigAt` 的 `decodeConfigField(fields, "theme", &cfg.Theme)` 附近加：
`decodeConfigField(fields, "followSystemPreferences", &cfg.FollowSystemPreferences)`。
`defaultConfig()` 的零值即 false，无需改默认；不必改 `normalizeConfig`（bool 无非法范围）。现有旧配置缺该字段仍是 false。

运行 `go test -run '^TestLoadConfigFollowSystemPreferences$' -count=1 .`，预期 PASS；再跑 `go test -run 'Config' -count=1 .` 预期 PASS。

---

### 任务 2：主题 Token 跟随系统偏好（默认不变）

**文件：** 修改 `ui_theme.go`、`ui_shell.go`、`ui_shell_test.go`

- [x] **步骤 3：写主题首帧测试并迁移旧调用**

`themeToken` 新签名是 `themeToken(mode string, systemDark bool, followSystem bool) *ant.AntToken`；把 `ui_shell_test.go` 中旧调用全部补第三参 `false`。新增：

```go
func TestThemeTokenFollowsSystemPreferences(t *testing.T) {
	prefs := ui.Preferences{HighContrast: true, TextScale: 1.5, Accent: s.Hex("#7c3aed")}
	rendered := func(t *testing.T, follow, dark bool) *ui.Theme {
		t.Helper()
		var got *ui.Theme
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			if dark {
				ant.Apply(themeToken("dark", true, follow))
			} else {
				ant.Apply(themeToken("light", false, follow))
			}
			got = c.Theme()
		}, 320, 200, ui.TesterOptions{Preferences: prefs})
		defer tt.Close()
		tt.Frame()
		if got == nil {
			t.Fatal("theme not rendered")
		}
		return got
	}
	plain := rendered(t, false, false)
	followed := rendered(t, true, false)
	if plain.FontSize != 13 {
		t.Fatalf("default theme should not follow text scale: %v", plain.FontSize)
	}
	if followed.FontSize <= plain.FontSize {
		t.Fatalf("followed FontSize=%v want > %v", followed.FontSize, plain.FontSize)
	}
	if followed.Border == plain.Border {
		t.Fatal("followed high contrast did not strengthen Border")
	}
	if followed.Accent != prefs.Accent {
		t.Fatalf("followed Accent=%v want %v", followed.Accent, prefs.Accent)
	}
	darkPlain := rendered(t, false, true)
	darkFollowed := rendered(t, true, true)
	if darkFollowed.FontSize <= darkPlain.FontSize || darkFollowed.Border == darkPlain.Border {
		t.Fatalf("dark theme did not follow text scale/high contrast: plain=%+v followed=%+v", darkPlain, darkFollowed)
	}
}
```

运行 `go test -run '^TestThemeToken' -count=1 .`，预期新测试因签名/行为失败。

- [x] **步骤 4：实现 `themeToken` 与根视图接线**

`ui_theme.go`：
```go
func themeToken(mode string, systemDark bool, followSystem bool) *ant.AntToken {
	dark := systemDark
	switch mode {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	opts := []ant.ThemeOption{ant.WithDensity(ant.Compact)}
	if followSystem {
		opts = append(opts, ant.WithFollowSystem())
	}
	if dark {
		return ant.Dark(opts...)
	}
	return ant.Light(opts...)
}
```
`ui_shell.go` 根视图：
`ant.Apply(themeToken(a.cfg.Theme, a.themeDark(), a.cfg.FollowSystemPreferences))`
不改亮暗解析，不新增定时器/轮询。`ant.WithFollowSystem()` 仅在显式开启时叠加桌面的强调色/高对比度/文字缩放；默认 false 的 token 与原先一致。

运行 `go test -run '^TestThemeToken' -count=1 .`，预期 PASS。

---

### 任务 3：设置页复选框与保存

**文件：** 修改 `ui_settings.go`、`ui_settings_test.go`

- [x] **步骤 5：写设置失败测试并更新签名调用**

设置保存函数签名扩为
`settingsConfigFromInputs(base Config, theme, layout, debounceText, maxWaitText string, followSystem bool) (Config, string)`。
把 `ui_settings_test.go` 的调用补 bool：合法样例传 `true` 并断言 `cfg.FollowSystemPreferences`；invalid 表传 `!base.FollowSystemPreferences`（true），断言失败时 `FollowSystemPreferences` 仍保持 base 的 false（非法表单不落半份配置）。
在 `TestSettingsDialogSavesAndAppliesConfig`：
- `openSettingsDialog` 后断言 `st.followSystem.Peek()==false`；
- 在保存前 `tt.Click("跟随系统无障碍偏好")` 并 `tt.Frame()`，断言该信号 true；
- 保存后断言 `saved.FollowSystemPreferences && a.cfg.FollowSystemPreferences`。
先运行 `go test -run '^TestSettings' -count=1 .` 预期编译/断言失败。

- [x] **步骤 6：实现状态、表单和说明**

`ui_settings.go`：
- `settingsDialogState` 加 `followSystem *ui.Signal[bool]`；`newSettingsDialogState` 加 `followSystem: ui.NewSignal(false)`。
- `settingsConfigFromInputs` 加参数 `followSystem bool` 并写 `cfg.FollowSystemPreferences = followSystem`。
- `openSettingsDialog` 加 `st.followSystem.Set(cfg.FollowSystemPreferences)`。
- `saveSettingsDialog` 调用传入 `st.followSystem.Peek()`。
- 在主题说明下面加：
```go
ant.Checkbox(st.followSystem, "跟随系统无障碍偏好")
ui.Text("开启后启用 ant.WithFollowSystem()：叠加系统强调色、高对比度和文字缩放；不跟随系统亮暗，保存后重启 Lithe 生效。").
	Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
```
位置在“差异布局”之前，标签为可见文本、可点击/键盘焦点。不要新增确认框；保存沿用主存储和原子写；取消不改配置。
新增两行使设置弹窗在 MaxHeight 70% 的 ScrollView 内需要滚动；用 `clickScrollingRoleButton` 将
`TestSettingsRecentRemoveAndPin` 滚动到按钮再点击（业务断言不变），并确认无障碍树 CheckBox
`Checked=true`。

运行 `go test -run '^TestSettings' -count=1 .`，预期 PASS。

---

### 任务 4：文档、截图与证据

**文件：** 更新 `docs/persistence.md`、`docs/architecture.md`、`docs/interactions.md`、`docs/roadmap.md`、`CHANGELOG.md`、`docs/acceptance/m3/README.md`

- [x] **步骤 7：同步文档**

- `docs/persistence.md`：JSON 示例加 `"followSystemPreferences": false,`；字段表加一行（bool、默认 false、启动根视图时 `ant.WithFollowSystem()` 叠加系统强调色/高对比度/文字缩放；改后需重启；不跟随系统亮暗、不轮询）。读取规则补充该项缺失/类型错误默认 false；旧配置无需迁移。
- `docs/architecture.md` 主题段：把“默认关闭，需显式开启”落实为 `followSystemPreferences` 设置，说明仅启动时叠加偏好，不提供亮暗变化通知。
- `docs/interactions.md` 设置段：列出“跟随系统无障碍偏好”复选框、说明和重启生效。
- `docs/roadmap.md` 2027-01-01 进展：加该小项已实现；注明交互式变基、打包、无障碍审查/减少动态效果、本地化等仍未完成，不勾整条 M3。
- `CHANGELOG.md` 顶部新增第50轮 bullet：字段/主题/设置/测试/截图/保留失败；不得改动旧 bullet 原文。
- `docs/acceptance/m3/README.md`：新增截图节，说明 Tester 进程内、非真机、1080×700、配置开启+系统偏好注入（HighContrast、TextScale、Accent）、设置弹窗可见复选框/说明。

- [x] **步骤 8：生成并查看浅/深色截图**

新增临时 env-gated `zz_m3_system_accessibility_screenshot_test.go`：用 `newShellFixture` 后（未建 tester 前）设 `a.cfg.Theme=mode`、`a.cfg.FollowSystemPreferences=true`（默认最近仓库为空），`ui.NewTesterWith(a.view, 1080, 700, ui.TesterOptions{Preferences: ui.Preferences{HighContrast:true, TextScale:1.25, Accent:s.Hex("#7c3aed")}})`，等待加载后 `openSettingsDialog(a, Meta{})`，等 `AccessByRole(ui.RoleCheckBox, "跟随系统无障碍偏好")` 的 `Checked=true`，保存 `docs/acceptance/m3/system-accessibility-{light,dark}.png`。查看两图应看到**已勾选**的复选框、完整说明、受系统文字缩放/高对比度渲染的主题（实际 1.25 可完整显示，未调整比例）；PNG 为 1080×700（71800/71153B）。生成后删除临时文件，核对无 `zz_*`、无 Lithe/APPDATA 残留。

运行：
`$env:LITHE_WRITE_M3_ACCESSIBILITY_SCREENSHOTS='1'; go test -run '^TestWriteM3SystemAccessibilityScreenshots$' -v -count=1 .`
预期 PASS、两 PNG 生成；删除临时生成器后用 `Get-ChildItem docs/acceptance/m3/system-accessibility-*.png` 核对尺寸/大小并人工看图。

---

### 任务 5：验证、独立审核与交付

- [x] **步骤 9：确定性验证**

`gofmt -l`（根 Go 文件全部）、行尾空白、`git diff --check`、`go tool mygo vet .`；
`go test -run '^(TestLoadConfigFollowSystemPreferences|TestSettings|TestThemeToken)' -count=1 -v .`（并拆出新增主题/设置主题，记录 top/sub 通过数与包耗时）；relevant `-count=10`、`-race`（MinGW CC 路径按往轮）。确认默认关闭时 `TestThemeToken` 原断言仍 PASS、无 warning。把日志写在 `%TEMP%\lithe-r50-evidence\`。
**结果**：110 根 Go 文件 gofmt 无输出、无行尾空白、`git diff --check` 0、`go tool mygo vet .` exit0。定向
`-run '^(TestLoadConfigFollowSystemPreferences|TestThemeToken.*|TestSettings.*)$'` count1
**8 top+11 子测 PASS，0 fail，包1.777s**（`%TEMP%` 的 `lithe-r50-evidence/targeted-count1.txt`）；
同组 `-count=10` **80 top+110 子测 PASS，0 fail，包1.757s**（`targeted-count10.txt`）；
`-race` PASS包 **4.942s**，无 DATA RACE/WARNING（`targeted-race.txt`）。默认关闭时
`TestThemeToken` 原断言仍 PASS；设置复选框点击、`RoleCheckBox Checked=true`、invalid 不落半份
配置、最近仓库滚动点击均 PASS。截图生成 PASS（`screenshot-gen.txt`），两图 1080×700、
71800/71153B，临时生成器已删（`zz=0`）、无 Lithe 残留。

- [x] **步骤 10：全量验证与独立审核**

运行 `go test -json -count=1 -timeout 30m ./...` 至 `%TEMP%\lithe-full-round50.json`，解析起止、pass/fail/skip、新增 actions、DATA RACE/R6016/挂起。失败保留原文并隔离，不称全绿/根因已解。把 diff、验证日志、文档与截图发给**没有实现上下文的新独立审核子代理**（仅目标/规格/改动/验证），逐条核实修复并重跑受影响验证。如既有间歇阻断按前轮先例如实记录，需审核确认后才提交。旧轮失败记录不动。
**全量结果（clean）**：`go test -json -count=1 -timeout 30m ./...` exit0；08:11:33→08:31:08，
包 **1174.669s**，`%TEMP%\lithe-full-round50.json` 580,014B，**697 pass / 0 fail / 5 skip**
（另 benchrepo package skip）；无 DATA RACE/R6016/挂起/Git 启动异常标记。与 R49 full
集合比对：old_total700→new702，**added 2 个新测试全 PASS**
（`TestLoadConfigFollowSystemPreferences`、`TestThemeTokenFollowsSystemPreferences`）、
**missing 0**；R49 的两条 fail（`TestLoadCommitDetail`、
`TestDialogsDeleteBranchConfirmAndForce`）本轮均 PASS，5 skip 相同。R49 修前 full
未clean记录保留；本轮 clean 如实记录，不宣称解决任何既有间歇根因。**首轮独立审核（无实现上下文子代理 reviewer-round20-sysprefs）无阻断**，独立复查配置/主题接线/设置保存、无障碍 `Checked`、滚动测试、文档与证据。非阻断建议处理：补暗色 Accent 断言、补 app 级根视图接线测试 `TestViewAppliesFollowSystemPreferencesFromConfig`（真实 `a.view()` + 配置 true + Tester Preferences 首帧）、补点击前 CheckBox `Checked=false` 断言；清理 architecture/development 旧口径并在 acceptance README 补“改值需重启”；固定点滚动 helper 保留简单实现（小维护风险、非阻断）。**审核建议后定向重跑**：count1 **9 top+11 子测 PASS包1.241s**、count10 **90 top+110 子测 PASS包1.822s**、`-race` PASS包**3.264s** 无 WARNING；完整归档先放 `%TEMP%` 的 `lithe-r50-evidence`。审核前首轮 clean full 存 `full-round50-before-review-tests.json`（697/0/5、702 actions）；**审核后最终 full（clean）**：08:45:15→09:02:01 **1005.236s exit0**，
`%TEMP%\lithe-full-round50-final.json` 580,835B，**698 pass / 0 fail / 5 skip**
（另 benchrepo package skip）；无 DATA RACE/R6016/挂起/Git 启动异常标记。与 R49
old_total700→new703：**added 3 个新测试全 PASS**（`TestLoadConfigFollowSystemPreferences`、
`TestThemeTokenFollowsSystemPreferences`、`TestViewAppliesFollowSystemPreferencesFromConfig`）、
**missing 0**；较首轮 clean full 702→703 仅新增 app 级接线测试 PASS，5 skip 相同；
R49 两条旧 fail 本轮转 PASS。**修后复核（reviewer-round20-sysprefs）无阻断**：确认暗色 Accent、app 级接线测试、初始 Checked=false、文档口径修正均有效，可 commit/push；并指出 `docs/product.md` 仍有一处旧口径，已 docs-only 改为默认品牌蓝/opt-in 时桌面强调色替换，并说明 `WithFollowSystem` 的 opt-in 条件（未改代码/测试，未再跑 full）。**提交/CI结果见步骤11**。

- [x] **步骤 11：提交、push、CI 闭环**

`git add` 本轮全部文件，`git diff --cached --check`，提交（如 `feat(settings): optionally follow system accessibility preferences`），push 并查新 CI run 三平台实际结果。失败/重试记录保留；成功后 docs-only 回填计划/CHANGELOG（提交 hash、CI run、结果），push，查该 docs 提交 CI。最终确认 `HEAD=origin`、工作树干净、无残留；只更新该 M3 小项进展，不勾整条 M3，目标保持 active。
**提交/CI结果**：`git add` 18 项、`git diff --cached --check` 0；实现提交 **8c01b99**
（2027-01-01 09:08:24+08:00，`feat(settings): optionally follow system accessibility preferences`，
18 files，495 insertions(+), 54 deletions(-)）。push 首次 `Recv failure: Connection was aborted`，
随后 4 次及 15 秒间隔前 2 次均为 443 连接失败（共 7 次失败），第 8 次成功
（`dfb39b2..8c01b99`，HEAD=origin）。CI **run 53067441203**（head `8c01b99`，attempt1）
**completed/success**：run started 01:12:39Z、updated 01:18:38Z；Ubuntu
01:12:42Z→01:14:58Z、macOS 01:12:43Z→01:15:17Z、Windows 01:12:42Z→01:18:37Z，
三平台 success。随后 docs-only 回填提交（本文件+CHANGELOG）并查其 CI；不勾整条 M3，
目标保持 active。
