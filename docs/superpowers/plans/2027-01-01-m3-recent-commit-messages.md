# M3 最近提交信息历史 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:subagent-driven-development（推荐）或 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 实现 M3 的提交信息历史第一段：成功提交后记住最近 8 条不同提交信息，在“提交选项…”中可选回填当前草稿，并跨应用重启保留。

**架构：** `Config.RecentCommitMessages` 保存 MRU 字符串列表；`config.go` 负责清理、去重、截断与深拷贝。`app` 持有一个镜像配置的信号；提交闭包仅在 `workcopyCommit` 成功后经 `a.post` 更新信号并持久化，使普通提交、提交后推送及切换标签后才完成的提交都记录，而失败不记录。`ui_commit.go` 把列表加入现有提交选项菜单，菜单只改当前草稿或清空历史，不触碰每标签草稿隔离。

**技术栈：** Go、MyGo v1.0.0-beta.14、mygo-antdesign v2、真实 git/测试夹具与 `ui.NewTester`。

**范围边界：** 只做提交信息历史（最近 8 条、成功提交记录、菜单回填、清除、持久化）。不做提交模板读取、签名状态、跨实例合并；不把整个 M3 或 roadmap 条目勾完成。历史不含文件内容，配置只存本机。

**文件：**
- 修改：`config.go`、`app.go`、`ui_commit.go`
- 修改测试：`config_test.go`
- 创建测试：`commit_history_test.go`
- 修改文档：`docs/persistence.md`、`docs/interactions.md`、`docs/roadmap.md`、`CHANGELOG.md`
- 本计划：`docs/superpowers/plans/2027-01-01-m3-recent-commit-messages.md`

---

### 任务 1：配置字段、清理与记录纯函数

**文件：** `config.go`、`config_test.go`

- [x] **步骤 1：先写失败的配置测试**

在 `config_test.go` 增加 `TestRecentCommitMessagesConfigRoundTripAndClean`：
真实 `saveConfigAtomic` → `loadConfigAt` 读回含换行的两条 `recentCommitMessages`；再用
`normalizeConfig` 断言空白丢弃、每条 `TrimSpace`、重复只留首个、最多 8 条（顺序保持）。
断言默认/空配置得到非 nil 空切片。增加 `TestRememberCommitMessage` 断言：
`rememberCommitMessage(["feat: old","fix: one"], "  feat: old  ")` → `["feat: old","fix: one"]`
（移动最前）；新消息 → 最前 + 旧列表；纯空白不改变列表；超过 8 条丢弃最旧；
入参切片不变并保留消息内部换行。

运行：
```powershell
go test -run '^(TestRecentCommitMessagesConfigRoundTripAndClean|TestRememberCommitMessage)$' .
```
预期：编译失败（`RecentCommitMessages`/`rememberCommitMessage` 尚未定义）。

- [x] **步骤 2：最小实现配置字段与纯函数**

`Config` 加：
```go
RecentCommitMessages []string `json:"recentCommitMessages"`
```
`defaultConfig()` 加 `RecentCommitMessages: []string{}`；`loadConfigAt` 加
`decodeConfigField(fields, "recentCommitMessages", &cfg.RecentCommitMessages)`；
`normalizeConfig` 末尾调用 `cleanRecentCommitMessages`；`cloneConfig` 复制该切片。
新增：
```go
const maxRecentCommitMessages = 8

func cleanRecentCommitMessages(messages []string) []string {
	out := make([]string, 0, min(len(messages), maxRecentCommitMessages))
	seen := make(map[string]bool, len(messages))
	for _, message := range messages {
		message = strings.TrimSpace(message)
		if message == "" || seen[message] {
			continue
		}
		seen[message] = true
		out = append(out, message)
		if len(out) == maxRecentCommitMessages {
			break
		}
	}
	return out
}

func rememberCommitMessage(history []string, message string) []string {
	message = strings.TrimSpace(message)
	if message == "" {
		return cleanRecentCommitMessages(history)
	}
	next := append([]string{message}, history...)
	return cleanRecentCommitMessages(next)
}
```

- [x] **步骤 3：运行测试确认通过**

```powershell
go test -run '^(TestRecentCommitMessagesConfigRoundTripAndClean|TestRememberCommitMessage)$' .
go test -run '^TestLoadConfig' .
```
预期：全部 PASS（旧配置字段缺失仍取默认、`DeepEqual` 默认值不被破坏）。

---

### 任务 2：app 状态、提交成功记录与持久化

**文件：** `app.go`、`ui_commit.go`、`commit_history_test.go`

- [x] **步骤 4：先写失败的应用/菜单测试**

在 `commit_history_test.go` 新增：

1. `TestRecentCommitMessagesLoadedIntoNewApp`：`appTestConfig()` 放入
   `[]string{"  feat: kept  ", "feat: kept", ""}` → `newAppTestEnv` 后
   `a.recentCommitMessages.Peek()` 是清理后的 `[]string{"feat: kept"}`。
2. `TestCommitRecordsRecentMessageAndReusesItFromOptions`：`newWCFixture(t, wcTestMeta())`；
   保存并替换 `workcopyCommit` 返回 nil；设置 `a.persist` 捕获配置。填
   `commitMessage="feat: remember\n\nbody"` 后点击“提交”，等待提交成功清空草稿且
   `a.recentCommitMessages.Peek()` 为该条；断言最后捕获的配置字段相同。
   再 `tt.Click("提交选项…")` → 等菜单项出现 → 断言 `RoleMenuItem` 精确存在
   `commitMessageMenuLabel(message)` → 点击它 → 等待 `a.commitMessage.Peek()==message`；
   菜单还须有“清除最近提交信息”。断言 `Data` 非空时清除不改变草稿，只清空历史与配置字段。
   全过程只经真实 `submitWorkcopy`/`workcopyWrite`/`runWrite` 路径（只把最终 git 提交换成成功 stub）。
3. `TestCommitFailureDoesNotRecordRecentMessage`：新夹具，`workcopyCommit` 返回
   `errors.New("simulated commit failure")`；填 `"feat: not saved"` 点提交，等待
   `a.errorDialogOpen.Peek()`，断言草稿还在且 `recentCommitMessages`/配置仍为空。

运行：
```powershell
go test -run '^(TestRecentCommitMessagesLoadedIntoNewApp|TestCommitRecordsRecentMessageAndReusesItFromOptions|TestCommitFailureDoesNotRecordRecentMessage)$' .
```
预期：编译失败（`recentCommitMessages` 字段等未定义）。

- [x] **步骤 5：实现 app 状态与成功提交记录**

`app` 加 `recentCommitMessages *ui.Signal[[]string]`，`newApp` 中初始化：
```go
a.recentCommitMessages = ui.NewSignalFunc(append([]string{}, cfg.RecentCommitMessages...), slices.Equal)
```
`ui_commit.go` 加：
```go
func (a *app) recordCommitMessage(message string) {
	history := rememberCommitMessage(a.recentCommitMessages.Peek(), message)
	a.setRecentCommitMessages(history)
}

func (a *app) clearRecentCommitMessages() {
	a.setRecentCommitMessages([]string{})
}

func (a *app) setRecentCommitMessages(history []string) {
	a.recentCommitMessages.Set(append([]string{}, history...))
	cfg := a.cfg
	cfg.RecentCommitMessages = append([]string{}, history...)
	a.saveConfig(cfg)
}
```
`submitWorkcopy` 两条路径共用成功包装闭包：调用 `workcopyCommit(...)` 返回 nil 后，
```go
a.post(func() { a.recordCommitMessage(message) })
```
再返回 nil；普通路径与“立即推送”路径都用这个闭包。失败直接返回，不记录。

- [x] **步骤 6：实现提交选项菜单回填与清除**

在 `ui_commit.go` 加标签纯函数（压平换行/空白、60 runes 后加 `…`、前缀 `最近：`）；
`commitOptions` 现有两项后追加分隔线、每条最近消息的菜单项（`Disabled: busy`，选中只
`a.commitMessage.Set(message)`），末尾“清除最近提交信息”（`Disabled: busy`，调用
`a.clearRecentCommitMessages`）。列表来自 `a.recentCommitMessages.Peek()`，保持在
`ui.Dynamic` 的依赖内；无历史时不显示这些项。不把 `commitMessage` 写回任何配置字段。

- [x] **步骤 7：运行单测、竞态与 vet**

```powershell
gofmt -w config.go app.go ui_commit.go config_test.go commit_history_test.go
go test -run '^(TestRecentCommitMessagesConfigRoundTripAndClean|TestRememberCommitMessage|TestRecentCommitMessagesLoadedIntoNewApp|TestCommitRecordsRecentMessageAndReusesItFromOptions|TestCommitFailureDoesNotRecordRecentMessage)$' -v -count=1 .
go test -run '^(TestWorkingCopyCommitForm|TestCommitCtrlEnterUsesSameAvailability|TestRecentCommitMessages.*|TestCommit.*RecentMessage.*)$' -v -count=1 .
go test -race -run '^(TestRecentCommitMessages.*|TestCommit.*RecentMessage.*)$' -count=1 .
go tool mygo vet .
```
预期：定向 PASS、race 无 WARNING、vet exit0。若既有提交/标签页测试受新持久化调用影响，
按事实修复并重跑相关组；不得把真实失败当噪声。

---

### 任务 3：文档同步、全量验证与交付

**文件：** `docs/persistence.md`、`docs/interactions.md`、`docs/roadmap.md`、`CHANGELOG.md`、本计划

- [x] **步骤 8：同步规格/进度**

`persistence.md` 的 JSON 示例与字段表加 `recentCommitMessages`（[]string，默认 []，
MRU 最近成功提交信息，TrimSpace+去重+最多8条）；写触发时机（成功提交后仅在 UI 线程
更新快照并发保存器；失败不写）与 `cloneConfig` 深拷贝；编辑旧行为说明中“不存提交信息
草稿”仍成立，历史信息是已提交内容而非草稿。`interactions.md` §4.3 写清提交选项菜单
真实最近消息选择回填当前草稿、清除项只删历史不清草稿、不打破每标签草稿。`roadmap.md`
M3 段只加“最近提交信息历史已实现（范围见计划）”，不勾整条 M3（提交模板等仍未做）。
`CHANGELOG.md` 顶部新增本轮条目（改动、测试数字、边界、full结果、CI）。本计划步骤
完成后勾 `[x]` 并在末尾追加实施与验证结果。

- [x] **步骤 9：全量验证**

运行完整 `go test -json -count=1 -timeout 30m ./...`（日志 `%TEMP%\lithe-full-round46.json`），
记录起止、包耗时、pass/fail/skip、失败测试与是否 R6016/race；另运行 `go tool mygo vet .`、
`gofmt -l`、`git diff --check`。若失败按实际记录并隔离复现；不抹去历史 R6016 记录。
核对工作树只含本次文件、无 Lithe/APPDATA 残留。

- [x] **步骤 10：独立审核、修复、提交、推送、CI**

把未提交 diff、测试/日志结果、边界与新文档发给独立审核者；逐条核实处理，确认无阻断
后 `git add` 全部本次文件（含新测试）并提交（如
`feat(commit): remember recent commit messages across sessions`），尝试 push 并检查
新 CI 的三平台结果。记录实际 HEAD=origin、工作树干净；不把 M3 整项标完成，目标保持
active 以继续后续阶段。

### 实施与验证结果（2027-01-01，第46轮）

- **生产**：`config.go` 新增 `RecentCommitMessages`、默认/加载/归一化/深拷贝与
  `cleanRecentCommitMessages`/`rememberCommitMessage`（TrimSpace、去空、按整串
  去重、保序最多 8）；`app.go` 新增 `recentCommitMessages` 信号；`ui_commit.go`
  在 `submitWorkcopy` 普通/立即推送两路径共用成功闭包，成功后 `a.post` 记录并
  持久化；`提交选项…` 新增加压平截断标签的最近消息菜单项与“清除最近提交信息”
  （选中回填保存的完整多行信息，只清历史不清草稿；busy 禁用）。
- **测试（修前首版）**：`config_test.go` 新 2 测试；新 `commit_history_test.go` 4 测试；既有
  `TestImmediatePushSurvivesTabSwitch` 加切标签仍记录断言。定向 13 测试 PASS
  包9.594s；新相关 count10 全 PASS 包1.094s；race PASS3.438s 无 WARNING；
  gofmt/diffcheck/vet exit0。日志 `%TEMP%\lithe-r46-evidence\targeted-commit-push-tab.txt`、
  `recent-commit-count10.txt`、`recent-commit-race.txt`。
- **修前首版 full 第1次未clean**：`%TEMP%\lithe-full-round46.json`，00:22:03→00:42:01
  **1197.864s exit1**，**653 test pass/1 fail/5 skip**（另benchrepo package skip），
  无 DATA RACE/挂起；唯一 fail `TestGitFlowInitStartFinishRealGit` 为 R6016
  （ui_gitflow_test.go:80），隔离 PASS28.53s（包28.891s，log
  `isolated-gitflow-r46.txt`）。6 个新测试在 full 中全 PASS（0.04/0/0/0.18/
  0.11/0.03s），`TestImmediatePushSurvivesTabSwitch`0.38s；相对 R45 仅新增这 6
  个 pass、`TestCheckoutRemoteUsesDWIM` fail→pass、`TestGitFlowInitStartFinishRealGit`
  pass→fail，5 skip 名称不变、无测试丢失；不归因环境噪声、不称根因已解/全绿。
- **边界**：只做 M3 的最近提交信息历史第一段，不做提交模板/签名；历史只存本机
  配置，不跨实例合并；显示标签会压平/截断但回填保存的完整多行文本（首尾空白
  已清理），不自动提交；不把整条 M3/roadmap 勾完成。
- **界面截图**：`docs/acceptance/m3/commit-options-recent-{light,dark}.png`
  （1080×700，`ui.NewTester` 进程内渲染，非真机/CUA；两主题均 `ant.Compact`
  紧凑密度）。在构造 app 前预置三条历史后打开“提交选项…”菜单；人工查看两图
  可见原有切换项、三条最近消息（首条压平截断）与“清除最近提交信息”。只是菜单
  视觉证据，选择回填/清除/记录/持久化由自动化测试覆盖；临时 env-gated 生成
  测试已删除，不进入默认套件。边界见 `docs/acceptance/m3/README.md`。
- **审核修正（阻断，已修）**：审核发现 `ui_commit.go::commitOptions` 在
  `ui.Dynamic` 内用 `a.recentCommitMessages.Peek()` 不订阅（`ui.Dynamic` 只跟踪
  `Get()`）：清除后重开菜单仍显旧项；无 busy 变化时 idle 记录后新项不刷新。
  改为 `.Get()`。增强 `commit_history_test.go`：清除后必须打开菜单且无旧项/清除项；
  关闭菜单→无 busy 变化直接 `recordCommitMessage(idle)`→重开须见新项；加 open/close
  重试 helper 稳定等待 UI 重建。临时改回 `Peek()` 实测 FAIL（`reactive-peek-helper-red.txt`），
  恢复 `Get()` 后单测 count10 10/10 PASS；最终定向 13 测试 PASS包 **11.590s**、
  新相关 count10 全PASS包 **1.926s**、race PASS **4.593s** 无WARNING、gofmt/diffcheck/vet exit0。
  先前 `lithe-full-round46.json` 是**修前版本**。**修后 full clean**：
  `%TEMP%\lithe-full-round46-retry.json`，01:06:46→01:25:21 **1115.517s exit0**，
  **654 pass/0 fail/5 skip**（另benchrepo package skip；545,124B）、无 DATA RACE/
  R6016/挂起；6 新测试均 PASS（0.04/0/0/0.07/0.04/0.07s；
  `TestImmediatePushSurvivesTabSwitch`0.3s）。相对 R45：647 个旧 pass 全部保留
  （`TestCheckoutRemoteUsesDWIM` fail→pass）、+6 新 pass=654；5 skip 名称不变，
  无测试丢失。仅记修后最终代码本轮 clean，不抹去修前 full 第 1 次 R6016 失败。
- **提交/push/CI 闭环**：提交 `5bce504`（14文件）。GitHub `github.com:443` 自 01:41
  起多次 push 失败（连接超时，累计13次），于 2027-01-01 02:24 成功 push（HEAD=origin）。
  CI **run72** (`5bce504`)：attempt1 Ubuntu/Windows success、macOS queued约15分钟
  后 cancelled（非测试失败）；经 GitHub API rerun-failed-jobs 触发 attempt2：
  macOS 18:43:02Z→18:45:59Z **success**，Ubuntu/Windows 保留 attempt1 success；
  run72 最终 **completed/success**（三平台）；此前“R46 未推送”的暂态记录已由
  本次成功推送/CI 结果替代。
