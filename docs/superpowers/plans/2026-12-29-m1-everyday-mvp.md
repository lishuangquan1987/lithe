# Lithe M1「日常可用」实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 `executing-plans` 逐任务实现此计划，或使用 `subagent-driven-development` 为每个任务派发新的子智能体并做任务间审查。步骤使用复选框（`- [ ]`）语法跟踪进度。开始前必须读取 `AGENTS.md`；每个功能都要完成其中的“实现 → 自我审查 → 独立审核 → 核实 → 提交并尝试推送”闭环。

**目标：** 交付路线图中的 M1：在一个真实仓库中完成“看状态 → 看逐文件 diff → 暂存 → 提交 → 看提交历史与图 → 切分支 → 获取 / 拉取 / 推送”，同时保持界面可交互、刷新不闪烁、错误可理解、危险操作有确认。

**架构：** 保持单进程、单二进制和四个职责边界：纯数据与解析（不导入 `ui`）、系统 `git` 执行层、带写入队列和刷新调度的服务层、由信号驱动的 MyGo 界面。仓库快照来自整份不可变 `Meta`，提交历史来自 `LogModel`；所有写操作串行，完成后统一递增 `refreshRev`，读结果由带代际的 `ui.NewAsync` 丢弃过期响应。

**技术栈：** Go 1.27.3；MyGo `v1.0.0-beta.14`；`mygo-antdesign/v2/ant` `v2.0.1-0.20261228133457-27204d15a4ac`；`fsnotify` `v1.10.1`；系统 `git` ≥ 2.30；`git` 真实临时仓库测试与 `ui.NewTester` 无窗口视图测试。

---

## 1. 范围、退出标准和使用方式

本计划只交付 **M1**。M2 的贮藏界面、标签管理、合并/变基/拣选/回退/重置、冲突解决动作、克隆、英文界面、标签页和完整菜单栏都不实现。M1 仍会解析 `git stash list`、检测进行中的 Git 操作并显示只读横幅，因为 `Meta` 的完整性影响状态正确性。

M1 的硬性退出条件来自 `docs/roadmap.md`：

- 真实仓库中完成“看状态 → diff → 暂存 → 提交 → 看历史 → 切分支 → fetch/pull/push”全流程。
- 任何一次 git、读文件、删除文件、配置落盘都不在 UI 线程执行；点击写操作同帧进入禁用态，超过 150 ms 显示顶栏任务名，网络操作可取消。
- 同一时刻只监听当前仓库；默认 3 s 尾部去抖、15 s 最大等待；刷新在途时补一次，不并发第二轮；切换仓库立即刷新新仓库并丢弃旧事件。
- 2 MiB 文本上限、二进制/特殊条目降级、400 条日志分页、8 列显示上限均落地；10k 提交基准与 20 MB 二进制场景有实测记录。
- `go test ./...`、`CGO_ENABLED=0 go test ./...`、`go tool mygo vet .` 全绿；界面测试的 `Untracked()`、`StaticEffects()` 为空。
- 文档的 M1 范围、验收数字和新增行为在实现 PR 内同步更新，不把差异留到以后解释。

实施顺序固定为五个阶段，前一个检查点通过后再进入下一阶段：

| 检查点 | 包含任务 | 通过条件 |
|---|---|---|
| C1 基础层 | 任务 1–5 | 配置读写、Git 执行、仓库打开可独立测试；跨平台 CI 可构建 |
| C2 纯读模型 | 任务 6–10 | 状态、引用、日志、图布局、差异读取在真实仓库和黄金样例上通过 |
| C3 写与服务 | 任务 11–15 | 写队列、全部 M1 写命令、刷新调度、监听通过集成/假时钟测试 |
| C4 界面闭环 | 任务 16–21 | 欢迎页、外壳、侧栏、工作区、历史、对话框和快捷键可无窗口测试；真实 git 下走通 M1 用户旅程 |
| C5 交付 | 任务 22–23 | 基线数据、三端构建检查、文档同步和最终独立审核完成 |

每个任务结束都执行该任务列出的测试命令并提交一次；每个任务的 `git commit` 之后立即执行 `git push`。提交前按 `AGENTS.md` 完成自我审查和独立审核；审核材料只包含目标、相关文档、差异、测试结果，不带实现过程。推送失败记录原因，不阻塞下一个任务，最终汇报列出未推送提交。

---

## 2. 先定案：文档缺口与实现选择

以下决定消除了文档中的冲突或无法用当前公开 API 实现的要求。**实现该决定时在同一提交里修改对应文档段落和 `CHANGELOG.md` 的 `[Unreleased]`**，不要留到 C5 统一补。

| 编号 | 定案 | 文档落点 |
|---|---|---|
| D1 | 所有写操作无论成功失败都只递增一次 `refreshRev`；失败也可能改变工作区（冲突、hooks、部分执行的 checkout），整份快照仍是唯一真相。删除“失败不刷新”的表述。 | `docs/architecture.md` §5.4；`docs/performance.md` 3.5 |
| D2 | 64 KiB 是**诊断 stderr** 的上限，不是机器输出的上限。结构化 `status`/`log` 成功输出上限统一为 16 MiB；diff/blob 每侧 2 MiB；超结构化上限以 `ErrGit` 显式失败，绝不截断后继续解析。 | `docs/architecture.md` §5.1、§5.5 |
| D3 | `git log` 用 `-z` 和 NUL 分字段，按每条提交固定 12 个字段分组；Subject/Body 原样放最后，不推导、不把可出现在提交消息里的 `0x1e` 当记录分隔。用 `--decorate=full` 保留引用类型，不能按“含 `/` 即远程分支”猜类型。 | `docs/architecture.md` §5.2；`docs/data-model.md` §5 |
| D4 | 工作区文件监听使用 `fsnotify v1.10.1`：Windows 用 ReadDirectoryChangesW，Linux 用 inotify，macOS 用 kqueue（不是 FSEvents）；三种平台都显式递归添加目录并共用 10,000 目录上限。把“均天然递归”改为“显式递归；达到上限或监听失败降级”。 | `docs/architecture.md` §4.5；`docs/performance.md` 3.9 |
| D5 | `RepoInfo` 增加 `CommonDir`。链接 worktree 的 `GitDir` 是 `<主仓>/.git/worktrees/<name>`，引用与对象实际位于 `CommonDir`；监听需要同时监听 `GitDir` 根（HEAD/index/进行中标记）和 `CommonDir/refs`。进行中标记仍只查 `GitDir`。 | `docs/data-model.md` §2；`docs/architecture.md` §4.5、§5.1、§5.2 |
| D6 | 所有 git 调用设置 `GIT_LITERAL_PATHSPECS=1`；命令参数隔离选项后，路径仍不能被 `:(magic)` 或通配符解释。`GitError.Kind` 增加 `ErrBranchUnmerged`，供 UI 在 `git branch -d` 失败后弹强制删除确认，UI 不解析 stderr；`GitError` 同时增加可选 `LockPath`/`Version`，由分类/预检一次性提取，避免 UI 解析 stderr。 | `docs/architecture.md` §5.1、§5.4；`docs/data-model.md` §8 |
| D7 | `FileDiff.Key` 仍是文件身份（§7 的三个定义，不含 `rev`）；差异缓存键另用 `{RepoGen, Rev, FileDiff.Key}`。刷新会重新读取，但选中文件的身份不变，避免无谓清空选中。选中的 `Change.Key` 仍会因暂存状态改变而变化。 | `docs/architecture.md` §4.2、§5.5 |
| D8 | **主题降级由上游能力决定。** MyGo `v1.0.0-beta.14` 不暴露系统外观变化通知，`ant.Apply` 又用 `SetTheme` 锁定主题，所以 M1 无法在运行中精确跟随系统亮暗。M1 的 `theme: system` 表示“启动时读取当前系统亮暗并应用”，`light`/`dark` 表示固定值；切换需重启。不得用定时轮询。C5 前输出并提交 MyGo Issue 草稿；实时跟随移到 M2，待上游提供外观信号后实现。 | `docs/persistence.md` §2、§3；`docs/interactions.md` §1；`docs/product.md` §8；`docs/roadmap.md` M1/M2 |
| D9 | `mygo-antdesign` 与 `fsnotify` 在任务 1 才加入 `go.mod`，使用 §技术栈的固定版本；不手改模块缓存。`go mod tidy` 后核对 `go.sum`。 | `docs/development.md` §6.1、§2 |
| D10 | `Meta` 增加 `Remotes []string`，由 `git remote` 读取远程名称。不能从远程跟踪引用推断“有没有远程”：刚添加远程、尚未 Fetch 时没有任何 `refs/remotes/*`，首次 Push 仍要选择 `origin` 或唯一远程。`Remotes` 按字节序排序；`Refs` 仍是展示用跟踪引用。 | `docs/data-model.md` §3；`docs/architecture.md` §5.2 |
| D11 | `ui.Split` 使用 `*ui.Signal[float32]`：侧栏是 DIP，History/Working Copy 的 `SplitVerticalPercent`/`SplitPercent` 是 0–100。应用状态用 `float32`，只在写配置时转换到 `Config` 的 `float64` 并除以/乘 100；不要直接把 0.45 当百分比传给 Split。 | `docs/interactions.md` §2.1、§5、§6；`docs/architecture.md` §4.3 |

**M1 不交付实时系统主题切换**是唯一有意缩小的可见范围。它不阻塞其他 M1 功能，原因已写入 D8。若用户不接受该降级，应先停下并请用户选择：等待 MyGo 上游补 API，或明确批准在 M2 增加平台外观监听；不要用轮询或改库源码绕过。

### 2.1 本计划固定的模块边界

所有生产代码仍放在根包 `package main`，与 `docs/architecture.md` §7 一致；测试为同包 `_test.go`。纯逻辑文件不得导入 `ui` 或 `ant`。新增文件及其职责：

| 文件 | 职责 |
|---|---|
| `config.go` / `config_test.go` | 配置默认值、逐字段校验、备份恢复、原子写、配置保存器 |
| `gitx.go` / `gitx_test.go` | `gitRunner`、命令构造、环境、超时、限额、错误分类/脱敏、版本检查 |
| `gitx_process_windows.go` / `gitx_process_other.go` | 子进程隐藏窗口与无操作平台实现 |
| `gitrepo.go` / `gitrepo_test.go` | 打开仓库、`RepoInfo`、进行中操作标记 |
| `gitstatus.go` / `gitstatus_test.go` | porcelain v2 解析、`Change` 分组/排序、`Meta` 组装 |
| `gitrefs.go` / `gitrefs_test.go` | 引用、上游、stash、分支排序 |
| `gitlog.go` / `gitlog_test.go` | 日志、装饰、提交详情与变更文件解析 |
| `gitgraph.go` / `gitgraph_test.go` | 纯函数泳道布局与行模型 |
| `gitdiff.go` / `gitdiff_test.go` | 两侧文本读取、二进制/大小/特殊判断、LRU 文本缓存 |
| `gitops.go` / `gitops_test.go` | 写队列、写操作命令、路径/分支名校验、推送目标选择 |
| `watch.go` / `watch_test.go` | 与 UI 无关的去抖/最大等待/在途补刷调度器 |
| `watchfs.go` / `watchfs_test.go` | `fsnotify` 目录遍历、监听生命周期、目录上限与降级 |
| `app.go` / `app_test.go` | 会话信号、打开流程、写动作封装、窗口状态接入、应用生命周期 |
| `ui_theme.go` | ant 主题装配、启动时系统外观解析、图色调色板 |
| `ui_shell.go` | 根布局、顶栏、侧栏、视图切换、仓库切换菜单 |
| `ui_welcome.go` / `ui_workcopy.go` / `ui_history.go` / `ui_diff.go` / `ui_dialogs.go` | 对应界面；只做布局、绑定和事件分发 |
| `ui_text.go` | 界面中文文案、错误解释、时间/大小格式化；不解析 stderr |
| `testrepo_test.go` | 真实 git 临时仓库夹具；只被测试使用 |
| `ui_*_test.go` | `ui.NewTester` 视图与交互测试 |
| `.github/workflows/ci.yml` | 三端构建/测试，Linux 的 `-race` 与 `CGO_ENABLED=0` |

`gitRunner` 用全局缓冲 channel 将**所有** git 子进程限制为 4 个。写操作另由 `writeQueue` 保证同一时刻一个；只读命令在写执行时仍可并发。只读调用设置 `GIT_OPTIONAL_LOCKS=0`；写和只读都替代而非重复继承同名环境变量。不要把 `ui.Signal`、`ui.Element` 或 `*Async` 放入纯模型文件。

---

## 3. 阶段 A：基础层（检查点 C1）

### 任务 1：固定依赖、CI 与文档定案

**文件：**
- 修改：`go.mod`、`go.sum`、`.github/workflows/ci.yml`
- 修改：`docs/architecture.md` §4.5、§5.1、§5.2、§5.4、§5.5
- 修改：`docs/data-model.md` §2、§5、§8；`docs/persistence.md` §2、§3
- 修改：`docs/interactions.md` §1；`docs/product.md` §8；`docs/performance.md` §3；`docs/roadmap.md` M1/M2；`docs/development.md` §6.1；`CHANGELOG.md` `[Unreleased]`

- [ ] **步骤 1：固定依赖**

运行：

```sh
go get github.com/lishuangquan1987/mygo-antdesign/v2@v2.0.1-0.20261228133457-27204d15a4ac
go get github.com/fsnotify/fsnotify@v1.10.1
go mod tidy
```

预期：`go.mod` 含上述两条直接依赖，MyGo 仍为 `v1.0.0-beta.14`；`go list -m` 能解析两个模块。不要使用不可拉取的 `v2.0.0` tag。

- [ ] **步骤 2：加入三端 CI**

创建 `.github/workflows/ci.yml`：

```yaml
name: CI
on: [push, pull_request]
permissions:
  contents: read
jobs:
  test:
    strategy:
      fail-fast: false
      matrix:
        include:
          - os: ubuntu-latest
            linux: true
          - os: macos-latest
          - os: windows-latest
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
          cache: true
      - run: go mod download
      - if: matrix.linux == true
        run: |
          sudo apt-get update
          sudo apt-get install -y libgtk-3-dev
      - run: go test ./...
      - run: go tool mygo vet .
      - run: CGO_ENABLED=0 go test ./...
      - if: matrix.linux == true
        run: go test -race ./...
```

- [ ] **步骤 3：运行依赖与 CI 配置检查**

运行：

```sh
go test ./...
go tool mygo vet .
CGO_ENABLED=0 go test ./...
```

预期：全部通过；若只在下载或 toolchain 启动阶段失败，先解决环境，不把失败提交成基线。检查 `go.mod` 没有间接导致 MyGo 升级。

- [ ] **步骤 4：写入 D1–D11 并同步 D6 的 GitError 字段**

按第 2 节表格逐条改文档：D1 改刷新规则；D2 写清“诊断 64 KiB / 结构化 16 MiB / 文本 2 MiB”；D3 写 NUL 字段 + 固定 12 字段 + `--decorate=full`；D4 写 `fsnotify` 后端与显式递归；D5 在 `RepoInfo` 增加 `CommonDir string`，说明它与 worktree 专用 `GitDir` 的区别；D6 写 `GIT_LITERAL_PATHSPECS=1` 和 `ErrBranchUnmerged`；D7 区分 `FileDiff.Key` 与缓存键；D8 把“M1 实时跟随系统”改为“启动时解析，实时跟随依赖上游信号，M2 交付”；D10 增加 `Meta.Remotes`；D11 把分栏信号类型写为 `float32` 并注明百分比单位。在 `CHANGELOG.md` 写一条 `Changed: M1 implementation decisions` 并在 `docs/development.md` 更新固定依赖表。

验收搜索：

```sh
rg -n 'FSEvents|失败不改变 `refreshRev`|均天然递归|实时跟随|0x1e' docs
```

预期：只剩明确标注为历史/被 D3/D4/D8 取代的说明；不留下互相矛盾的有效行为说明。

- [ ] **步骤 5：Commit 与推送**

```sh
git add go.mod go.sum .github/workflows/ci.yml docs CHANGELOG.md
git commit -m "build: pin M1 dependencies and lock implementation decisions"
git push
```

推送失败时记录原因，继续任务 2。

---

### 任务 2：配置默认值、校验、恢复与原子写

**文件：**
- 创建：`config.go`
- 测试：`config_test.go`

本任务只实现配置模型和单次读写；300 ms 合并保存器放到任务 3。`configDir` 在 `LITHE_CONFIG_DIR` 非空时直接使用它，否则使用 `os.UserConfigDir()` 下的 `lithe`。

- [ ] **步骤 1：写配置读取的失败测试**

创建 `config_test.go`，先放以下表驱动测试和恢复测试：

```go
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadConfigValidatesEachField(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	data := `{"version":1,"theme":"neon","diffLayout":"unified",
	  "sidebarWidth":900,"historySplit":"bad","workcopySplit":0.1,
	  "watch":{"debounceMs":50,"maxWaitMs":100},
	  "recentRepos":[""," /a ","/a/","/b","/b","/c","/d","/e","/f","/g","/h","/i"],
	  "unknown":"ignored"}`
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got, notice := loadConfigAt(p, time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local))
	if notice != configNoticeNone {
		t.Fatalf("notice = %v, want none", notice)
	}
	if got.Theme != "system" || got.DiffLayout != "unified" ||
		got.SidebarWidth != 480 || got.HistorySplit != 0.45 ||
		got.WorkcopySplit != 0.3 || got.Watch.DebounceMs != 500 ||
		got.Watch.MaxWaitMs != 1000 {
		t.Fatalf("validated config = %+v", got)
	}
	if len(got.RecentRepos) != 10 || got.RecentRepos[0] != "/a" {
		t.Fatalf("recent repos = %#v", got.RecentRepos)
	}
}

func TestLoadConfigBacksUpCorruptAndNewerFiles(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		name  string
		body  string
		want  configNotice
	}{
		{"corrupt", "{not json", configNoticeRepaired},
		{"not object", `[]`, configNoticeRepaired},
		{"newer version", `{"version":2,"theme":"dark"}`, configNoticeNewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			got, notice := loadConfigAt(p, now)
			if notice != tc.want || got.Theme != "system" {
				t.Fatalf("notice=%v theme=%q, want %v/system", notice, got.Theme, tc.want)
			}
			backups, _ := filepath.Glob(p + ".bak-20261229-080000*")
			if len(backups) == 0 {
				t.Fatalf("no backup beside %s", p)
			}
			b, err := os.ReadFile(backups[0])
			if err != nil || string(b) != tc.body {
				t.Fatalf("backup content = %q, %v", b, err)
			}
		})
	}
}

func TestSaveConfigAtomicLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	want := defaultConfig()
	want.Theme = "dark"
	want.RecentRepos = []string{"/x"}
	if err := saveConfigAtomic(p, want); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var got Config
	if err := json.Unmarshal(b, &got); err != nil || got.Theme != "dark" {
		t.Fatalf("written config = %q, %v", b, err)
	}
	temps, _ := filepath.Glob(filepath.Join(dir, "config.json.tmp-*"))
	if len(temps) != 0 {
		t.Fatalf("leftover temp files: %v", temps)
	}
}
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestLoadConfig|TestSaveConfig' -v ./...`

预期：编译失败或 FAIL，报 `loadConfigAt`、`configNoticeNone`、`defaultConfig`、`saveConfigAtomic` 未定义。

- [ ] **步骤 3：实现配置模型与逐字段读取**

在 `config.go` 定义以下公开形状（JSON 字段名固定小驼峰）：

```go
type WatchConfig struct {
	DebounceMs int `json:"debounceMs"`
	MaxWaitMs  int `json:"maxWaitMs"`
}
type Config struct {
	Version       int          `json:"version"`
	RecentRepos   []string     `json:"recentRepos"`
	LastRepo      string       `json:"lastRepo"`
	Theme         string       `json:"theme"`
	DiffLayout    string       `json:"diffLayout"`
	SidebarWidth  float64      `json:"sidebarWidth"`
	HistorySplit  float64      `json:"historySplit"`
	WorkcopySplit float64      `json:"workcopySplit"`
	Watch         WatchConfig  `json:"watch"`
}
type configNotice uint8
const (
	configNoticeNone configNotice = iota
	configNoticeRepaired
	configNoticeNewer
)
func defaultConfig() Config
func normalizeConfig(Config) Config
func configPathFrom(dir string) string
func defaultConfigDir() (string, error)
func loadConfigAt(path string, now time.Time) (Config, configNotice)
func saveConfigAtomic(path string, cfg Config) error
```

`loadConfigAt` 用 `json.Unmarshal` 到 `map[string]json.RawMessage`，再逐字段解码到已经填好默认值的 `Config`。顶层不是对象、语法错误，或 `version > 1` 时调用备份并返回所有默认值；缺失字段保留默认值；单字段 JSON 类型不符或枚举非法时只保留该字段默认值；未知字段忽略。`version < 1` 按 1 处理。`normalizeConfig` 夹取：

- `sidebarWidth` `[180,480]`，`historySplit` `[0.25,0.8]`，`workcopySplit` `[0.3,0.75]`。
- `debounceMs==0` 合法；其余夹到 `[500,30000]`。`debounceMs=0` 时忽略 `maxWaitMs` 的上下限；否则 `maxWaitMs` 夹到 `[1000,120000]` 且不小于 `debounceMs`。
- `recentRepos` 去掉空白串，`filepath.Clean` 后去重，保序截到 10；`lastRepo` 只做 `filepath.Clean`，空串保持空。

示例（不是省略实现）：合法数值夹取可直接写成：

```go
func clampF(v, lo, hi float64) float64 {
	if v < lo { return lo }
	if v > hi { return hi }
	return v
}
func clampMs(v, lo, hi int) int {
	if v < lo { return lo }
	if v > hi { return hi }
	return v
}
```

备份名用 `config.json.bak-YYYYMMDD-HHMMSS`（`now.Format("20060102-150405")`）；同名存在时追加 `-2`、`-3`，用 `os.Rename`。备份失败不回传错误，继续用默认值；读取“不存在”不算损坏且不创建文件。`saveConfigAtomic` 用同目录 `os.CreateTemp(dir, "config.json.tmp-*")`，写入 `MarshalIndent(cfg, "", "  ")` 加换行，`Sync`、`Close` 后 `os.Rename`，任一步失败关闭并删除临时文件，保留旧文件。不要把窗口几何写入配置。

- [ ] **步骤 4：补齐纯函数边界测试并运行**

再加一个用例覆盖：缺失字段用默认值、空仓库列表、`debounceMs=0` 不改变 `maxWaitMs`、`version=0` 当 1、`sidebarWidth=NaN` 无法以 JSON 表示时不接受。写入测试后运行：

```sh
go test -run TestLoadConfig -v ./...
go test -run TestSaveConfigAtomicLeavesNoTemp -v ./...
```

预期：全部 PASS。

- [ ] **步骤 5：Commit**

```sh
git add config.go config_test.go
git commit -m "feat(config): load, validate, recover, and atomically save settings"
```

---

### 任务 3：300 ms 合并保存器

**文件：**
- 修改：`config.go`
- 测试：`config_test.go`

- [ ] **步骤 1：写合并与及时刷新测试**

在 `config_test.go` 增加一个注入写函数的测试；写函数把收到的配置发到一个缓冲 channel，不实际动磁盘：

```go
func TestConfigSaverCoalescesAndFlushes(t *testing.T) {
	writes := make(chan Config, 8)
	write := func(_ string, c Config) error { writes <- c; return nil }
	s := newConfigSaver("ignored", defaultConfig(), 20*time.Millisecond, write)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := s.Close(ctx); err != nil { t.Error(err) }
	}()
	c1 := defaultConfig(); c1.Theme = "light"
	c2 := defaultConfig(); c2.Theme = "dark"
	s.Set(c1); s.Set(c2)
	select {
	case got := <-writes:
		if got.Theme != "dark" { t.Fatalf("first write theme=%q", got.Theme) }
	case <-time.After(time.Second):
		t.Fatal("no write after coalescing window")
	}
	select {
	case got := <-writes:
		t.Fatalf("unexpected second write in window: %+v", got)
	case <-time.After(35 * time.Millisecond):
	}
	c3 := defaultConfig(); c3.DiffLayout = "unified"
	s.Set(c3)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Flush(ctx); err != nil { t.Fatal(err) }
	select {
	case got := <-writes:
		if got.DiffLayout != "unified" { t.Fatalf("flush wrote %+v", got) }
	default:
		t.Fatal("Flush returned without writing the pending snapshot")
	}
}
```

同时导入 `context`，并在测试文件加：

```go
func TestDefaultConfigDirHonorsOverride(t *testing.T) {
	t.Setenv("LITHE_CONFIG_DIR", filepath.Join(t.TempDir(), "lithe-test"))
	got, err := defaultConfigDir()
	if err != nil || got != os.Getenv("LITHE_CONFIG_DIR") { t.Fatalf("dir=%q err=%v", got, err) }
}
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestConfigSaver|TestDefaultConfigDir' -v ./...`

预期：`newConfigSaver`、`Flush`、`Close`、`defaultConfigDir` 未定义或测试失败。

- [ ] **步骤 3：实现单后台 goroutine 的保存器**

固定 API：

```go
type configSaver struct { /* 互斥保护的 latest+dirty；wake、flush、close、done */ }
func newConfigSaver(path string, initial Config, delay time.Duration,
	write func(string, Config) error) *configSaver
func (s *configSaver) Set(cfg Config)       // 只改内存和唤醒，不做磁盘 I/O
func (s *configSaver) Flush(ctx context.Context) error
func (s *configSaver) Close(ctx context.Context) error
```

生产调用 `newConfigSaver(path, cfg, 300*time.Millisecond, saveConfigAtomic)`。`Set` 在互斥锁内覆盖最新快照并标 dirty，向容量 1 的 `wake` 非阻塞发送；后台循环第一次唤醒时启动一个不从后续更新续期的 `time.Timer`（300 ms 是合并窗口，不是每次更新都重置的尾部去抖）。到期只写最新快照。`Flush` 停掉计时器、同步写当前待写快照并等完成；`Close` 先完成待写，再关闭 goroutine 和 `done`。`Flush`/`Close` 最多等调用方 context 的期限，禁止无限等待。写失败只向 `os.Stderr` 输出一次、清掉 dirty，不弹 UI、不重试；下次 `Set` 产生新的待写快照。`Set` 不在 UI 线程获取磁盘锁。

实现时用一个 `take()` 在锁内取出并清 dirty，`writeLatest()` 在锁外调用注入的写函数；`Close` 后不接受 `Set` 或 `Flush`，直接返回 `context.Canceled`。不要用 `time.AfterFunc` 直接写文件或更新信号。

- [ ] **步骤 4：运行配置与竞态测试**

运行：

```sh
go test -run 'TestConfig' -v ./...
go test -race -run 'TestConfigSaver' ./...
```

预期：通过；无 goroutine 泄漏，测试结束时 `Close` 返回。

- [ ] **步骤 5：Commit**

```sh
git add config.go config_test.go
git commit -m "feat(config): coalesce settings writes on a background saver"
```

---

### 任务 4：Git 执行器、错误分类与脱敏

**文件：**
- 创建：`gitx.go`、`gitx_process_windows.go`、`gitx_process_other.go`
- 测试：`gitx_test.go`

- [ ] **步骤 1：写错误分类、版本门槛与脱敏的失败测试**

在 `gitx_test.go` 加入：

```go
func TestClassifyGitError(t *testing.T) {
	cases := []struct {
		name, op, stderr string
		ctxErr           error
		want             ErrorKind
	}{
		{"cancel", "fetch", "", context.Canceled, ErrCanceled},
		{"timeout", "log", "", context.DeadlineExceeded, ErrTimeout},
		{"safe dir", "status", "fatal: detected dubious ownership in repository", nil, ErrUnsafeRepo},
		{"lock", "add", "fatal: Unable to create '/x/.git/index.lock': File exists.", nil, ErrLocked},
		{"auth", "fetch", "fatal: could not read Username for 'https://example.com': terminal prompts disabled", nil, ErrAuth},
		{"network", "fetch", "fatal: unable to access 'https://example.com/a.git': Could not resolve host", nil, ErrNetwork},
		{"non-ff", "push", "! [rejected] main -> main (non-fast-forward)\nerror: failed to push some refs", nil, ErrNonFastForward},
		{"dirty", "switch", "error: Your local changes to the following files would be overwritten by checkout", nil, ErrDirtyOverwrite},
		{"nothing", "commit", "nothing to commit, working tree clean", nil, ErrNothingToDo},
		{"conflict", "merge", "CONFLICT (content): Merge conflict in a.txt", nil, ErrConflict},
		{"unmerged", "branch -d", "error: The branch 'x' is not fully merged.", nil, ErrBranchUnmerged},
		{"fallback", "status", "fatal: something else", nil, ErrGit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyGitError(tc.op, tc.stderr, 1, tc.ctxErr)
			if got.Kind != tc.want {
				t.Fatalf("kind=%v want=%v (%v)", got.Kind, tc.want, got)
			}
		})
	}
}

func TestRedactDiagnostics(t *testing.T) {
	in := "fatal: unable to access 'https://alice:s3cret@example.com/repo.git'\nAuthorization: Basic ABC\npassword=hunter2\nTOKEN=tok\n"
	got := redactSecrets(in)
	for _, leak := range []string{"s3cret", "ABC", "hunter2", "tok"} {
		if strings.Contains(got, leak) { t.Fatalf("leaked %q in %q", leak, got) }
	}
	if !strings.Contains(got, "https://***@example.com/repo.git") {
		t.Fatalf("userinfo was not masked: %q", got)
	}
}

func TestParseGitVersion(t *testing.T) {
	for in, wantOK := range map[string]bool{
		"git version 2.30.0": true,
		"git version 2.29.9.windows.1": false,
		"git version 2.43.0.windows.1": true,
		"git version 3.0.0": true,
	} {
	_, _, gotOK, err := parseGitVersion(in)
		if gotOK != wantOK || (wantOK && err != nil) { t.Fatalf("%q: ok=%v err=%v", in, gotOK, err) }
	}
}
```

再写版本检查的缓存行为测试：用可注入的 runner 计数，第一次成功读版本后第二次不再执行 `git --version`；第一次失败后第二次仍会重试。注入点用 `gitRunner.exe`（见步骤 3），不要为测试改生产行为。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestClassifyGitError|TestRedact|TestParseGitVersion' -v ./...`

预期：新函数/常量未定义，编译失败。

- [ ] **步骤 3：实现 runner 与分类**

核心契约固定为：

```go
type commandKind uint8
const (
	kindRead commandKind = iota
	kindLocalWrite
	kindNetwork
)
const (
	readTimeout       = 10 * time.Second
	localWriteTimeout = 300 * time.Second
	networkTimeout    = 120 * time.Second
	maxDiagnostic      = 64 << 10
	maxStructuredOut   = 16 << 20
)
type gitRequest struct {
	Dir           string
	Op            string
	Kind          commandKind
	Args          []string
	Stdin         []byte
	OutputLimit   int
	Timeout       time.Duration // 0 时按 Kind 取上表；git init 用 60 s，git version 用 10 s
}
type gitOutput struct { Data []byte; Truncated bool }
type gitRunner struct {
	exe     string
	sem     chan struct{} // 容量 4，覆盖所有子进程
	mu      sync.Mutex
	verOK   bool
	version string
}
func newGitRunner() *gitRunner
func (g *gitRunner) run(ctx context.Context, req gitRequest) (gitOutput, error)
func (g *gitRunner) read(ctx context.Context, dir, op string, limit int, args ...string) ([]byte, error)
func (g *gitRunner) readAllowTruncated(ctx context.Context, dir, op string, limit int, args ...string) (gitOutput, error)
func (g *gitRunner) localWrite(ctx context.Context, dir, op string, stdin []byte, args ...string) error
func (g *gitRunner) networkWrite(ctx context.Context, dir, op string, args ...string) error
func classifyGitError(op, stderr string, exit int, ctxErr error) *GitError
func redactSecrets(string) string
func parseGitVersion(text string) (major, minor int, ok bool, err error)
func ensureGit(ctx context.Context, g *gitRunner) error
```

实现规则：

1. `run` 先以调用方 ctx 等全局 4 槽信号量，再给实际命令当前超时；`exec.CommandContext(ctx, g.exe, args...)`，绝不传字符串给 shell。默认 `exe="git"`；公共前缀为 `--no-pager -c core.quotepath=false -c color.ui=false -c core.fsmonitor=false`，`diff`/`show` 的调用方另加 `--no-ext-diff --no-textconv`。stdout 用 `limit+1` 有界缓冲，stderr 用 64 KiB+1；保留实际字节数和 `Truncated`。不要把 64 KiB 用在 `status`/`log` 的成功输出上。
2. 环境构造先删除同名键（含大小写变体），再添加：`GIT_TERMINAL_PROMPT=0`、`GIT_MERGE_AUTOEDIT=no`、`GIT_EDITOR=true`、`GIT_SEQUENCE_EDITOR=true`、`GIT_PAGER=cat`、`LC_ALL=C`、`LANG=C`、`GIT_LITERAL_PATHSPECS=1`；仅 `kindRead` 加 `GIT_OPTIONAL_LOCKS=0`。保留 `PATH`、`HOME`、SSH/凭据助手所须环境，不读取或记录其值。写操作可以触发 hooks，不能加 `--no-verify`。
3. 进程返回非零时构造 `GitError{Op, Args: 已脱敏的完整参数, ExitCode: 实际退出码, Stderr: 截断后 stderr}`。`GitError` 增加可选 `LockPath`（锁分类时从已匹配的 stderr 提取）和 `Version`（`ensureGit` 的旧版本信息），UI 不再解析 stderr。context 取消/超时用 `ctx.Err()` 判断；超时先于通用错误；取消为 `ErrCanceled`。`exec.ErrNotFound` 为 `ErrGitMissing`。分类按取消/超时 → safe.directory → 锁 → 认证 → 网络 → non-fast-forward → dirty → unmerged → nothing → conflict → 兜底 `ErrGit`；匹配不区分大小写，`ErrConflict` 仅在 `merge/rebase/cherry-pick/revert/pull` 的非零结果归类，后续刷新看到冲突路径归 `ErrConflict` 时由服务层统一映射。`truncated` 的 stderr 在尾端附“输出已截断（上限 64 KiB）”。
4. 结构化读取超过 16 MiB 或输出有 `Truncated` 时 `read` 返回 `*GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "git 输出超过 16 MiB"}`；`readAllowTruncated` 给 diff/text 读取使用，返回原文供任务 10 判定 `DiffTooLarge`。
5. `redactSecrets` 用正则对 URL 的 `[scheme://userinfo@]`、`Authorization` 行和 `password|token` 的 `=`/`:` 值替换为 `***`；对每个 `Args` 元素也执行同一函数。不要改路径参数，不要把原始 stderr 放日志。
6. `ensureGit` 成功缓存版本字符串，失败不缓存；`git --version` 用 `readTimeout`、1 KiB 限额。版本主版本 >2 或 2.30+ 为可用；不足返回 `ErrGitOld`，缺失返回 `ErrGitMissing`。`gitRunner` 的互斥锁只保护版本缓存，不保护文件系统。
7. 平台文件提供 `func hideGitWindow(cmd *exec.Cmd)`：Windows 设置 `SysProcAttr.HideWindow=true`，其他平台为空函数；构建标签为 `//go:build windows` / `//go:build !windows`。不要在非 Windows 文件里导入 `golang.org/x/sys/windows`。

测试用的临时帮助进程只通过 `exe` 注入，不污染实际 PATH。至少验证：成功后 `stdout` 完整；超过结构化上限会失败；错误路径可被分类且远程凭据不泄漏；等待信号量的 goroutine 可随 context 取消。

- [ ] **步骤 4：运行测试并检查跨平台编译**

```sh
go test -run 'TestGit|TestClassify|TestRedact|TestParseGitVersion' -v ./...
GOOS=windows GOARCH=amd64 go test -run '^$' ./...
GOOS=darwin GOARCH=arm64 go test -run '^$' ./...
GOOS=linux GOARCH=amd64 go test -run '^$' ./...
```

预期：当前平台测试 PASS；三条交叉编译无错误。若 `-run '^$'` 仍编译测试文件依赖，只说明编译成功，不执行窗口。

- [ ] **步骤 5：Commit**

```sh
git add gitx.go gitx_process_windows.go gitx_process_other.go gitx_test.go
git commit -m "feat(git): run git safely with bounded output and classified errors"
```

---

### 任务 5：仓库打开、工作树与进行中操作

**文件：**
- 创建：`gitrepo.go`、`gitrepo_test.go`
- 复用并修改数据模型：`gitstatus.go` 中的 `RepoInfo`
- 修改：`docs/data-model.md` §2（`CommonDir`）

- [ ] **步骤 1：写仓库打开与 worktree 失败测试**

在 `gitrepo_test.go` 使用真实 git：

```go
func TestOpenRepoResolvesRootAndGitDirs(t *testing.T) {
	root := newTestRepo(t)
	sub := filepath.Join(root, "sub", "dir")
	if err := os.MkdirAll(sub, 0o755); err != nil { t.Fatal(err) }
	got, err := openRepo(context.Background(), newGitRunner(), sub)
	if err != nil { t.Fatal(err) }
	if filepath.Clean(got.Root) != filepath.Clean(root) {
		t.Fatalf("root=%q want %q", got.Root, root)
	}
	if !filepath.IsAbs(got.GitDir) || !filepath.IsAbs(got.CommonDir) {
		t.Fatalf("non-absolute dirs: %+v", got)
	}
}
```

再写以下三个用例：裸库与普通非仓库返回 `ErrNotRepo` 且不能打开；`git worktree add` 创建的链接 worktree 中 `GitDir != CommonDir` 且 `CommonDir` 指向主仓 git 目录；在合并冲突或 rebase 冲突期间 `detectOps` 只看到对应布尔值为真。测试在 `t.TempDir()` 创建并清理，不访问网络。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestOpenRepo|TestWorktree|TestDetectOps' -v ./...`

预期：`openRepo`、`RepoInfo.CommonDir`、`detectOps` 不存在。

- [ ] **步骤 3：实现打开与状态**

在 `gitrepo.go` 固定：

```go
type RepoInfo struct {
	Root      string
	GitDir    string
	CommonDir string
	Name      string
}
func openRepo(ctx context.Context, g *gitRunner, dir string) (RepoInfo, error)
func detectOps(gitDir string) (OpsState, error)
```

实现顺序：

1. `openRepo` 在后台调用方 goroutine 中先 `ensureGit`，再检查 `dir` 是存在的目录；路径不存在返回包装的 `os.ErrNotExist`（UI 用 `errors.Is` 区分），存在但不是目录返回 `ErrNotRepo`。
2. 在 `dir` 执行 `git rev-parse --show-toplevel --is-inside-work-tree --absolute-git-dir`，按行取三个值；第三行用 `filepath.Clean`。`--is-inside-work-tree` 不是 `true` 或命令报错都归 `ErrNotRepo`。然后在根执行 `git rev-parse --git-common-dir`，相对结果相对根解析，最终 `filepath.Abs`/`Clean`；`GitDir` 与 `CommonDir` 均可为 worktree 专用目录。不要读 `.git` 内部文件。
3. `detectOps` 只对 `MERGE_HEAD`、`rebase-merge`、`rebase-apply`、`CHERRY_PICK_HEAD`、`REVERT_HEAD` 做 `os.Stat` 存在性判断，不读内容；`GitDir` 是链接 worktree 的 admin 目录，所以这里不用 `CommonDir`。任一 `os.IsNotExist` 视为 false，其他错误向上返回。把 `detectOps` 放进 `Meta` 组装时不要忽略这个错误。
4. 在 `gitstatus.go` 补 `RepoInfo` 的文档字段说明，并同步 `architecture.md` 的监听段落。

不要用 `filepath.EvalSymlinks` 改写仓库路径；`Root` 保留 `git rev-parse` 给出的值并按 `filepath.Clean` 归一。

- [ ] **步骤 4：建立真实 git 测试夹具**

创建 `testrepo_test.go`，后续所有真实仓库测试只通过它建库，不在测试中访问网络：

```go
func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil { t.Fatalf("git %v: %v\n%s", args, err, out) }
	return strings.TrimSpace(string(out))
}

func newTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testGit(t, dir, "init", "-q", "-b", "main")
	testGit(t, dir, "config", "user.name", "Lithe Test")
	testGit(t, dir, "config", "user.email", "lithe-test@example.invalid")
	if err := os.WriteFile(filepath.Join(dir, "seed.txt"), []byte("seed\n"), 0o644); err != nil { t.Fatal(err) }
	testGit(t, dir, "add", "--", "seed.txt")
	testGit(t, dir, "commit", "-qm", "seed")
	return dir
}

func testRepoInfo(t *testing.T) RepoInfo {
	t.Helper()
	rr, err := openRepo(context.Background(), newGitRunner(), newTestRepo(t))
	if err != nil { t.Fatal(err) }
	return rr
}
```

需要空仓库的用例自己 `git init -q -b main`，不要靠删掉 `seed` 提交来伪造。`newRemoteFixture` 在任务 12 增加，但它同样只创建 `t.TempDir()` 下的裸库/工作副本；测试数据不提交到仓库。

- [ ] **步骤 5：运行 C1 检查点**

```sh
go test -run 'TestOpenRepo|TestWorktree|TestDetectOps' -v ./...
go test ./...
go tool mygo vet .
CGO_ENABLED=0 go test ./...
```

预期：所有 C1 测试通过，旧欢迎页测试仍通过；无未跟踪读/静态 effect。

- [ ] **步骤 6：Commit**

```sh
git add gitrepo.go gitrepo_test.go gitstatus.go docs/data-model.md docs/architecture.md
git commit -m "feat(repo): resolve worktree roots and detect in-progress operations"
```

---

## 4. 阶段 B：纯读模型（检查点 C2）

### 任务 6：porcelain v2 `-z` 状态解析

**文件：**
- 创建：`gitstatus.go`、`gitstatus_test.go`
- 复用：任务 2 的 `ChangeGroup` / `Change` / `BranchInfo` / `Meta` 形状

不要把解析写成“按换行拆行”。`-z` 的每条记录以 NUL 结尾，路径可以含空格、中文、引号和（非 Windows 平台上的）换行；记录 `2` 的重命名原路径是**下一条 NUL 字段**，不是同一条记录里的末尾文本。

- [ ] **步骤 1：写纯解析失败测试**

在 `gitstatus_test.go` 加入合成字节测试，至少覆盖：

```go
func TestParseStatusGroupsAndSpecialPaths(t *testing.T) {
	in := []byte("# branch.oid 1111111111111111111111111111111111111111\x00" +
		"# branch.head main\x00" +
		"# branch.upstream origin/main\x00" +
		"# branch.ab +2 -1\x00" +
		"1 M. N... 100644 100644 100644 aaa bbb src/空格 名字.go\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb quote\"name.txt\x00" +
		"2 RM ... R100 new name.txt\x00old name.txt\x00" +
		"? notes\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.go\x00")
	got, err := parseStatus(in)
	if err != nil { t.Fatal(err) }
	if !got.Branch.HasHead || got.Branch.Name != "main" ||
		got.Branch.Upstream != "origin/main" || got.Branch.Ahead != 2 || got.Branch.Behind != 1 {
		t.Fatalf("branch=%+v", got.Branch)
	}
	if len(got.Changes) != 6 { t.Fatalf("changes=%#v", got.Changes) }
	if got.Changes[0].Key != "s\x00new name.txt" || got.Changes[0].OrigPath != "old name.txt" {
		t.Fatalf("rename staged=%+v", got.Changes[0])
	}
	var conflict, untracked bool
	for _, c := range got.Changes {
		conflict = conflict || (c.Key == "u\x00conflict.go" && c.Conflict && c.Status == 'U')
		untracked = untracked || (c.Key == "u\x00notes" && c.Status == '?')
	}
	if !conflict || !untracked { t.Fatalf("missing derived entries: %#v", got.Changes) }
}
```

再加入这些表驱动用例：

| 输入 | 断言 |
|---|---|
| 空仓库 `branch.oid (initial)`、`branch.head main` | `HasHead=false`、`Name=main`、无 `Changes` |
| `branch.head (detached)` 加 `branch.oid <完整哈希>` | `Detached=true`、`Name==""` |
| `1 A.`、`1 .D`、`1 T.`、`2 C.`、`2 .R` | 各正确进入一组，`OrigPath` 仅 R/C 有值 |
| 同一路径 `1 MM` | 产生 staged 与 unstaged 两条，Key 分别以 `s\x00`、`u\x00` 开头 |
| 未知记录类型 `x ...`、截断的记录 `1 M.`、非法 `branch.ab` | 返回错误，不静默跳过 |

真实 git 测试 `TestParseStatusFromRealRepo`：用 `newTestRepo` 建仓库，写可移植的特殊名（空格、中文、前导 `-`），制造未跟踪、部分暂存、重命名、删除与冲突；用 `git status --porcelain=v2 --branch -z --untracked-files=all` 的输出直接调用解析器，再对比预期分组。引号/换行只放合成测试，Windows 上不创建这些文件名。另用 `git init --object-format=sha256` 创建仓库，若 git 不支持该选项则 `t.Skip`；断言 OID 按完整字符串保存，未假定 40 位。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run TestParseStatus -v ./...`

预期：`parseStatus`、`statusSnapshot` 未定义。

- [ ] **步骤 3：实现解析与派生分组**

固定 API：

```go
type statusSnapshot struct {
	Branch  BranchInfo
	Changes []Change
}
func parseStatus(data []byte) (statusSnapshot, error)
func (c Change) isStaged() bool // Group == GroupStaged
func groupChanges(changes []Change) (staged, unstaged []Change)
```

`parseStatus` 按 NUL 切片（最后一个空分片忽略），维护索引；读 `1` 用 `bytes.SplitN(rec, " ", 9)`，读 `2` 用 `SplitN(..., 10)` 并消费紧随其后的旧路径分片，读 `u` 用 `SplitN(..., 11)`，读 `?` 用 `bytes.TrimPrefix(rec, "? ")`。`# branch.*` 只解析文档列出的四种头；`branch.ab` 的 `+N -N` 用 `strconv.Atoi` 校验。`branch.oid` 的 `(initial)` 设定 `HasHead=false`；其他完整对象名原样保存。`branch.head` 为 `(detached)` 时 `Detached=true`，否则 `Name` 保存它。无 upstream 头时不出现 `Upstream` 数据（零值），有 `branch.ab` 而无 upstream 视为损坏并报错。

把 `1`/`2` 记录按 X/Y 展开成至多两项：`X != '.'` 加 staged，`Y != '.'` 加 unstaged；Status 取对应字符；R/C 的 `OrigPath` 给两项都填写；`u` 只加 unstaged，Status=`U`、`Conflict=true`、保留原始 `X,Y`；`?` 只加 unstaged，`Status='?'`、`X='?'`、`Y='?'`。`Key` 必须由分组与 `Path` 生成为 `s\x00<path>` 或 `u\x00<path>`；Git 路径对象不能含 NUL，因此据此切分是安全的。

排序固定为：**staged 全在 unstaged 前；组内按 `Path` 的 Go 字节序 `<` 升序**。不要依赖 map 迭代，也不要按 Group 枚举值排序（枚举的数值顺序恰好是 unstaged=0、staged=1）。

并发读取函数放在本文件：

```go
func readStatus(ctx context.Context, g *gitRunner, repo RepoInfo) (statusSnapshot, error)
```

它调用 `g.read(ctx, repo.Root, "status", maxStructuredOut, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")`，不自行运行 git。`ShortOID` 由任务 7 的 `loadMeta` 在 `HasHead` 为真时用 `git rev-parse --short HEAD` 获得；解析器不得在此处切完整哈希。

- [ ] **步骤 4：运行真实仓库测试**

```sh
go test -run TestParseStatus -v ./...
go test -run TestParseStatusFromRealRepo -v ./...
```

预期：PASS；不要因 git 版本或 Windows 字符限制把失败静默改成跳过（只有明确的可选特性才允许 `t.Skip`）。

- [ ] **步骤 5：Commit**

```sh
git add gitstatus.go gitstatus_test.go
git commit -m "feat(status): parse porcelain v2 NUL streams into changed entries"
```

---

### 任务 7：引用、上游、stash 与完整 `Meta`

**文件：**
- 创建：`gitrefs.go`、`gitrefs_test.go`
- 修改：`gitstatus.go`（`Meta` 组装函数）、`gitrepo.go`（`detectOps` 错误返回值）

`Meta` 是一次刷新的整份快照；它不依赖 UI，不包含 `ui.Signal`。`loadMeta` 必须在同一个后台 fetch 内串行完成所需命令，不能为每个分支再起进程。

- [ ] **步骤 1：写引用与 Meta 集成失败测试**

在 `gitrefs_test.go` 加入真实仓库测试：

```go
func TestLoadMetaSortsRefsAndStashes(t *testing.T) {
	root := newTestRepo(t)
	// 夹具在 main 上有提交，创建 zeta、feature/x、标签 v0.1.0，并保存一条含空格说明的 stash。
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil { t.Fatal(err) }
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil { t.Fatal(err) }
	if got.Repo.Root == "" || !got.Branch.HasHead || got.Branch.ShortOID == "" {
		t.Fatalf("incomplete meta: %+v", got)
	}
	// 断言当前分支在本地分支数组首个；其余按 Name 字节序。
	// 断言 origin/HEAD 不进入 Refs；stash@{0} 的 Selector/Hash/Message/Time 完整。
}
```

不要固定未在文档约定的函数签名；本任务把打开接口固定为：

```go
func loadMeta(ctx context.Context, g *gitRunner, rr RepoInfo) (Meta, error)
```

上述测试先写这个调用并让它失败。`loadMeta` 只接受已经由 `openRepo` 验证过的 `RepoInfo`；应用把同一份 `RepoInfo` 传给 `loadMeta`，不会重复预检；`rr.Root == ""` 属于调用错误，返回明确错误而不是偷偷打开另一个仓库。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestLoadMeta|TestParseRefs|TestParseStashes' -v ./...`

预期：未定义类型或函数导致失败。

- [ ] **步骤 3：实现引用与 stash 解析**

固定核心 API：

```go
func parseRefs(data []byte) ([]Ref, error)
func parseStashes(data []byte, loc *time.Location) ([]Stash, error)
func readRefs(ctx context.Context, g *gitRunner, rr RepoInfo) ([]Ref, error)
func readStashes(ctx context.Context, g *gitRunner, rr RepoInfo) ([]Stash, error)
```

`readRefs` 命令固定为：

```sh
git for-each-ref "--format=%(refname)%1f%(objectname:short)%1f%(upstream:short)%1f%(upstream:track)%1f%(HEAD)%1f%(committerdate:unix)" refs/heads refs/remotes refs/tags
```

逐行用 `\x1f` 拆 6 个字段（refname/控制字符在合法 ref 中不允许）；忽略 `refs/remotes/<remote>/HEAD`；从 `refname` 前缀判 kind；本地分支的 `%(HEAD)` 为 `*` 则当前；`%(upstream:track)` 解析 `[ahead N]`、`[behind N]`、`[ahead N, behind M]`、`[gone]`，空为 0；`%(committerdate:unix)` 用秒值转 `time.Unix(sec,0).In(time.Local)`。只以完整字段校验，异常就报错。

`readStashes` 必须使用 `-z` 和消息在最后的字段顺序：

```sh
git stash list -z "--format=%H%x1f%gd%x1f%ci%x1f%gs"
```

记录之间由 NUL 分开、字段由 `\x1f` 分开，消息允许含换行；`Selector` 必须是 `stash@{N}`，用其解析 `Index`。`Message` 去掉 `WIP on ...: <hash> ` 前缀（只移除第一个 `WIP on ` 到 `: ` 后的 7/40/64 位哈希与空格），保留用户说明原文。`%ci` 按本地时区解析为 `time.Time`；解析失败显式报错。

排序：本地当前分支置顶，其他本地按 `Name<`；远程与标签按 `Name<`；stash 按 `Index` 升序。当前分支判断来自 `Ref.Current` 或 `BranchInfo.Name`，二者不一致时只由 git 的当前引用为准。不要把 stash 放进 M1 侧栏（M2 才展示），但 `Meta.Stashes` 必须有值。

`loadMeta` 的执行顺序固定，避免启动太多进程：

1. 使用传入的 `rr`，直接运行一次 `status` 得到 `statusSnapshot`。
2. 若 `HasHead`，执行 `git rev-parse --short HEAD`（10 s、1 KiB 限额）填 `Branch.ShortOID`；空仓库留空。`OID` 取 `statusSnapshot.Branch.OID`，不再猜长度。
3. 运行 `readRefs`、`readStashes`、`git remote`（每行一个远程名，按字节序排序为 `Remotes`），读取 `detectOps(rr.GitDir)` 的结构化结果。
4. 组装不可变 `Meta{Repo, Branch, Refs, Remotes, Stashes, Changes, Ops}`；排序已在解析器完成。整个第一次 fetch 内命令串行，异常向上返回，不能拿部分 Changed 列表冒充完整快照。

`Meta.Changes` 的长度与 Working Copy 徽标一致（同一路径双分组计 2），`Meta.Branch.Upstream/Ahead/Behind` 来自 status 的 `branch.*` 头，不用 refs 的本地上游覆盖它。`loadMeta` 只调用 `g.read`/`g.readAllowTruncated` 和纯函数，不直接 `exec.Command`，不读取 `.git` 内容（除 `detectOps` 存在性）。

- [ ] **步骤 4：运行 Meta 与先前解析测试**

```sh
go test -run 'TestLoadMeta|TestParseRefs|TestParseStashes|TestDetectOps' -v ./...
go test ./...
go tool mygo vet .
```

预期：PASS；`Meta` 在空仓库、分离 HEAD、无远程、多个远程、链接 worktree 下都可构造。多远程 fixture 至少包含 `origin` 和另一个远程，用于任务 12 的推送选择。另断言一个只有 `git remote add origin <bare>`、从未 Fetch 的仓库得到 `Remotes=["origin"]` 而远程跟踪引用为空，防止把跟踪引用误当作远程配置。

- [ ] **步骤 5：Commit**

```sh
git add gitrefs.go gitrefs_test.go gitstatus.go gitrepo.go
git commit -m "feat(refs): load refs, stash summaries, and immutable repo snapshots"
```

---

### 任务 8：提交日志、完整装饰与提交详情

**文件：**
- 创建：`gitlog.go`、`gitlog_test.go`

日志解析使用 NUL 作为字段分隔而不是外观上的 `\x1f`/`\x1e`：提交消息可以包含这些控制字节，不能包含 NUL。命令带 `-z`，每条 commit 恰好输出 12 个字段；顺序和格式固定为：

```text
%H NUL %h NUL %P NUL %an NUL %ae NUL %aI NUL
%cn NUL %ce NUL %cI NUL %D NUL %s NUL %b
```

- [ ] **步骤 1：写日志与装饰失败测试**

在 `gitlog_test.go` 创建可读出的 12 字段 fixture，并测试：

```go
func TestParseLogKeepsControlCharactersInMessage(t *testing.T) {
	mk := func(h, subject, body string) []byte {
		return []byte(h+"\x00h\x00\x00A U\x00a@x\x002026-12-29T08:00:00+08:00" +
			"\x00A U\x00a@x\x002026-12-29T08:00:00+08:00\x00HEAD -> refs/heads/main\x00" +
			subject + "\x00" + body + "\x00")
	}
	data := append(mk("aaaa", "subject \x1e stays", "body\x1fstays\nnext"), mk("bbbb", "two", "")...)
	got, err := parseLog(data)
	if err != nil { t.Fatal(err) }
	if len(got) != 2 || got[0].Subject != "subject \x1e stays" || got[0].Body != "body\x1fstays\nnext" {
		t.Fatalf("parsed = %#v", got)
	}
}
```

装饰测试至少包括：`HEAD -> refs/heads/main` 产生 `DecHead` 与当前 `DecLocalBranch{Name:"main",Current:true}`；`refs/heads/feature/x` 是本地不是远程；`refs/remotes/origin/main` 是远程；`tag: refs/tags/v1` 是标签；`refs/stash` 是 `DecOther`；`HEAD` 单独出现是 `DecHead`；`refs/remotes/origin/HEAD -> refs/remotes/origin/main` 跳过。多徽标顺序保留 git 顺序，界面只显示前三项。测试时间保持原时区，父哈希数量不限。

真实 git 测试 `TestLoadLogUsesFullDecorations`：在临时仓库创建名字含 `/` 的**本地**分支、远程分支、标签和八爪鱼提交；调用 `loadLog(ctx,g,rr,"HEAD",400,7)`，断言 `RepoGen=7`、`Ref`/`Limit` 原样、短哈希取 git `%h`、`HasMore` 当返回数等于 400 时为真。用提交消息包含 `\x1e` 与 `\x1f` 的提交再次验证。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestParseLog|TestLoadLog|TestParseDecorations' -v ./...`

预期：日志类型/解析器未定义。

- [ ] **步骤 3：实现日志与装饰**

固定 API：

```go
func parseLog(data []byte) ([]Commit, error)
func parseDecorations(field string) []Decoration
func loadLog(ctx context.Context, g *gitRunner, rr RepoInfo, ref string, limit, repoGen int) (LogModel, error)
```

`parseLog` 把输出用 NUL 切分后丢掉最后一个空尾元素；长度必须是 12 的倍数，否则返回带记录号的错误。每 12 个字段构造 `Commit`：`Hash`/`ShortHash` 原样，`Parents` 按空白拆，`AuthorName` 等按字段，三处时间用 `time.Parse(time.RFC3339, value)`；`Subject` 与 `Body` 最后两字段原样保留（不要 TrimSpace/TrimSuffix）。`parseDecorations` 按 `, ` 切项，全部使用 `refs/heads/`、`refs/remotes/`、`refs/tags/` 完整前缀判断；`HEAD ->` 生成 Head+Local，`Current=true`；单独 `HEAD` 为 Head；`tag: refs/tags/x` 为 Tag；`refs/stash`/未知为 Other。显示名去掉上述前缀；远程的 `HEAD` 符号项跳过。不要把本地 `feature/x` 误判为远程。

`loadLog` 只运行一条命令（`limit` 必须为正且为 400 的倍数，否则调用错误）：

```sh
git log --topo-order -n <limit> --decorate=full -z \
  --format=%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%D%x00%s%x00%b <ref> --
```

不要把 `ref` 放到 `--` 之后；`<ref>` 只能是已加载引用名、`HEAD` 或任务 8 中的完整哈希，不接受用户输入。输出交给 `parseLog`，再调用任务 9 的 `layoutGraph`，组成 `LogModel{RepoGen, Ref, Limit, Commits, HasMore: len(commits)==limit, MaxLanes}`。排序由 git `--topo-order` 保证，不在客户端重排。`HasMore` 的等于语义允许只多请求一次，不要为猜总数再执行 `rev-list --count`。

- [ ] **步骤 4：运行日志测试**

```sh
go test -run 'TestParseLog|TestLoadLog|TestParseDecorations' -v ./...
```

预期：PASS，`git log` 只执行一次；控制字符不破坏字段位置。

- [ ] **步骤 5：Commit**

```sh
git add gitlog.go gitlog_test.go
git commit -m "feat(history): parse ordered logs with full ref decorations"
```

---

### 任务 9：提交详情与提交图布局

**文件：**
- 创建：`gitgraph.go`、`gitgraph_test.go`
- 修改：`gitlog.go`（`parseNameStatus`、`loadCommitDetail`）

- [ ] **步骤 1：写布局黄金样例与详情解析失败测试**

在 `gitgraph_test.go` 构造辅助函数 `c(hash string, parents ...string) Commit`，用便于断言的短哈希构造 DAG。第一组黄金样例是：

```go
func TestLayoutGraphForkAndMerge(t *testing.T) {
	cs := []Commit{
		c("h1", "h2"),
		c("h2", "h3", "h4"),
		c("h3", "h4"),
		c("h4"),
	}
	rows, max := layoutGraph(cs)
	if len(rows) != 4 || max != 2 { t.Fatalf("rows=%d max=%d", len(rows), max) }
	wantLanes := []int{0, 0, 0, 1}
	for i := range rows {
		if rows[i].Lane != wantLanes[i] { t.Fatalf("row %d lane=%d", i, rows[i].Lane) }
	}
	if len(rows[1].Out) != 2 || rows[1].Out[0].Hash != "h3" || rows[1].Out[1].Hash != "h4" {
		t.Fatalf("merge out=%#v", rows[1].Out)
	}
	if len(rows[2].Out) != 2 || rows[2].Out[0].Hash != "" || rows[2].Out[1].Hash != "h4" {
		t.Fatalf("converge out=%#v", rows[2].Out)
	}
}
```

同一测试文件还要有黄金样例断言：

- 线性根到尖端、根提交清空全部槽；
- 同一父被两个分支汇入时产生 `EdgeNodeIn`（多个槽等待同一 H）；
- 4 父八爪鱼为每个父生成一条出边，重复父只处理一次；
- `In`/`Out` 保留中间的空槽，只裁尾部空槽；`MaxLanes` 是真实最大列；
- 构造 9 条同时存在的水道，第 9 列的行 `Overflow=true`，但 `MaxLanes=9`；绘制宽度只取 `min(MaxLanes,8)*14+8`；
- 浅克隆父缺失停在末尾不报错；
- 输入切片和 `Commit.Parents` 不被修改（先复制一份比较）。

详情测试 `TestParseNameStatus` 覆盖 `A\0new\0`、`M\0中 文\0`、`D\0old\0`、`R100\0old\0new\0`、`C75\0old\0new\0`、`T\0x\0` 和空输入；真实 git 测试 `TestLoadCommitDetail` 分别用根提交、普通提交、合并提交验证：根提交全为 A，合并提交的父参数取第一父，文件按 Path 字节序排序，R/C 保存 OrigPath，空提交 Files 为空但 `IsMerge` 正确。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestLayoutGraph|TestParseNameStatus|TestLoadCommitDetail' -v ./...`

预期：`layoutGraph`、`parseNameStatus`、`loadCommitDetail` 未定义。

- [ ] **步骤 3：实现布局算法**

固定签名与常量：

```go
const (
	GraphRowHeight     = 28
	LaneWidth          = 14
	GraphDisplayLanes  = 8
)
func layoutGraph(commits []Commit) ([]CommitRow, int)
func parseNameStatus(data []byte) ([]FileChange, error)
func loadCommitDetail(ctx context.Context, g *gitRunner, rr RepoInfo, commit Commit) (CommitDetail, error)
```

`layoutGraph` 逐行维持 `lanes []string`（长度至少覆盖当前真实最大列，不提前裁掉中间空槽）；对每条提交：

1. `col` 取第一个 `lanes[i]==Hash`；没有则取第一个空槽；都没有则追加空槽并取新下标。
2. 保存行顶 `In`（槽位 `i` 的 `LaneSlot{Hash, Color:uint8(i%8)}`）；清空所有等于 Hash 的槽，`i != col` 的每个槽记 `EdgeNodeIn{FromCol:i,ToCol:col}`。
3. 去重有序的 `Parents`。逐父：已有 `lanes[j]==p` 时记 `EdgeNodeOut{col,j}`；否则第一父写回 `lanes[col]=p` 并记 `{col,col}`，其余父放第一个空槽或追加，并记 `{col,j}`。不要先清空后漏掉第一父已复用的槽判断。
4. 复制 `Out`，裁所有尾部空槽（中间空槽不变），行 `Lane=col`、`IsMerge=len(uniqueParents)>1`、`Overflow=col>=8 || 任一非空 In/Out/Edge 列>=8`；用两行真实最大列更新 `maxLanes`。
5. 根提交无父，清空后不写回。`In`/`Out` 槽长度等于未裁时实际最大列+1；`Edges` 仅存非竖直连接，入边包含所有额外的 `i→col`，出边包含每个父一次。不要修改输入的 `Commit` 或其 `Parents`。

`parseNameStatus` 按 NUL 字段流读 `status\0path\0`（R/C 后再读旧、新两个路径）：状态只取第一个字节并验证属于 A/M/D/R/C/T，忽略 R100 等数字；`OrigPath` 仅 R/C 设置；未知状态报错。空输入返回空切片。

`loadCommitDetail` 不启动自己的 git：有父用 `git diff --name-status -z -M <parent1> <hash> --`，根用 `git diff-tree --root --no-commit-id -r -z --name-status -M <hash>`；`commit.Parents[0]` 是旧侧，`commit.IsMerge` 只是界面标注。结果 `CommitDetail{Hash, Files, IsMerge}`，文件排序由 `parseNameStatus` 完成。任务 10 读取 diff 时会用 `OrigPath`/`Path`，不要丢掉它们。

- [ ] **步骤 4：运行图与详情测试**

```sh
go test -run 'TestLayoutGraph|TestParseNameStatus|TestLoadCommitDetail' -v ./...
```

预期：所有黄金样例 PASS；布局对 10k 合成提交的基准输出稳定（可在后续性能任务加 `BenchmarkLayoutGraph10k`，不影响本步回归）。

- [ ] **步骤 5：Commit**

```sh
git add gitgraph.go gitgraph_test.go gitlog.go
git commit -m "feat(graph): lay out commit lanes and load first-parent details"
```

---

### 任务 10：文件差异的两侧读取、降级与缓存

**文件：**
- 创建：`gitdiff.go`、`gitdiff_test.go`

本任务只产出 `FileDiff`，不创建 `ui.DiffView`。大小上限与二进制判断在此完成；界面只按 `Kind` 选择展示。

- [ ] **步骤 1：写读取与降级失败测试**

固定请求形状，启动测试：

```go
type DiffRequest struct {
	Repo       RepoInfo
	Source     DiffSource
	Path       string
	OrigPath   string
	Hash       string // DiffCommit 用
	ParentHash string // DiffCommit 用
	Untracked  bool   // DiffUnstaged 且 ? 行
	ExpectedDeleted bool // 当前分组状态为 D；新侧允许为空
}
func TestDiffBinaryAndMissing(t *testing.T) {
	rr := testRepoInfo(t) // 任务 5 的夹具
	g := newGitRunner()
	// 在 RR 中创建改写、删除、未跟踪、NUL 字节文件、png 扩展名文件和 2 MiB+1 的文本。
	got, err := loadFileDiff(context.Background(), g, rr, DiffRequest{
		Repo: rr, Source: DiffUnstaged, Path: "binary.png",
	}, 0, 0, nil)
	if err != nil { t.Fatal(err) }
	if got.Kind != DiffBinary { t.Fatalf("kind=%v", got.Kind) }
	// 分别断言 Text、DiffTooLarge 的 OldTruncated/NewTruncated、DiffMissing、
	// 特殊符号链接（无权限平台跳过）和未跟踪文件的空旧侧。
}
```

调用固定为：

```go
func loadFileDiff(ctx context.Context, g *gitRunner, rr RepoInfo,
	req DiffRequest, repoGen, rev int, cache *diffCache) (FileDiff, error)
```

`cache` 可以为 nil（测试直接读）。需要测：未暂存修改、未跟踪新文件、已暂存新增、删除、重命名且修改、根提交新增、合并提交第一父 diff；已暂存与未暂存的 old/new 方向正确；R 旧侧使用 `OrigPath`；每侧超过 2 MiB 时只保留前 2 MiB 且设置对应 `Truncated`；二进制扩展名在读内容前判定；前 8000 字节出现 NUL 判为 Binary；symlink（120000）或子模块（160000）是 Special 并带 Note；工作区文件外部消失且非预期删除为 Missing。Git 读对象用 `git cat-file -s` 和 `git cat-file blob`，读工作区用先 `Lstat`/有界打开，绝不用无界 `os.ReadFile` 或先读完整再截断。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestDiff|TestParseStatusEntry' -v ./...`

预期：`loadFileDiff`、`DiffRequest`、`DiffKind` 相关函数未定义。

- [ ] **步骤 3：实现四类来源的旧/新侧选择**

严格按 `docs/architecture.md` §5.5 与 `docs/data-model.md` §7：

- `DiffStaged`：旧侧是 `HEAD:origPath`（无 HEAD 为空白），新侧是 index stage 0 的 `path`；对 R/C 用旧路径。用 `git ls-tree -z <rev> -- <path>` 与 `git ls-files --stage -z -- <path>` 先取得 mode/type/oid，再按 OID 读 blob；不要把这些命令的输出当行文本解析。
- `DiffUnstaged`：旧侧取 index 的 `:0:`（冲突先取 `:2:`，再 `:0:`，不存在则空白）对应 `OrigPath`（无则 `Path`），新侧是工作区 `Path`。`Untracked` 旧侧空白。`ExpectedDeleted` 为真时新侧允许不存在并返回空白，不返回 `DiffMissing`；不是预期删除的读取失败返回 Missing。
- `DiffCommit`：旧侧是 `ParentHash:origPath`（根提交空白），新侧是 `Hash:path`。父哈希来自 `Commit.Parents[0]`，不要用 `HEAD`。

用 `os.Lstat(filepath.Join(rr.Root, filepath.FromSlash(path)))` 判断工作区：symlink 是 Special（`Note="符号链接 → <readlink 目标>"`），目录或 gitlink 是 Special（`Note="子模块 160000（不预览）"`），普通文件在经 `filepath.Rel(rr.Root, full)` 确认不逃出根后打开。Git 条目 mode 120000/160000 同样进入 Special；不要跟随 symlink。路径都是 git 输出中的 `/` 形式，只有访问文件系统时 `filepath.FromSlash`。

每侧文本加载器返回 `{text []byte, size int64, truncated bool, kind DiffKind, note string}`：扩展名白名单命中直接 Binary；否则读前最多 8,000 字节，含 NUL 就 Binary；纯文本超过 2 MiB 读/保留前 2 MiB 并标 `DiffTooLarge` + `Truncated`。`git cat-file -s` 和 `git cat-file blob` 使用 2 MiB+1 输出上限捕获，超限丢弃余量并保持进程能正常结束；不要因缓冲截断把命令判成失败。`DiffTooLarge` 的 `Old,New` 仍有截断文本，`DiffBinary/Special/Missing` 时为空。

`FileDiff.Key` 固定按数据模型：未暂存/未跟踪 `\x01+path`，已暂存 `\x02+path`，提交 `\x03+hash+"\x00"+path`；不把 rev 放进去（D7）。

- [ ] **步骤 4：实现有界 LRU 与竞态测试**

固定：

```go
type diffCacheKey struct { RepoGen, Rev int; Key string }
type diffCache struct { /* mutex; map; list; bytes, maxItems, maxBytes */ }
func newDiffCache() *diffCache
func (c *diffCache) get(k diffCacheKey) (FileDiff, bool)
func (c *diffCache) put(k diffCacheKey, d FileDiff)
```

只缓存 `DiffText`/`DiffTooLarge`（有界文本）；不缓存 Binary/Special/Missing/读取错误。按最近使用淘汰到最多 8 个、两侧文本合计不超过 16 MiB；单条超过 16 MiB 不放入。缓存键必须包含 `RepoGen` 与 `Rev`，所以刷新不命中旧文本，但 UI 的 `FileDiff.Key` 选中身份不变。加 `TestDiffCacheLRU` 和 `go test -race -run TestDiffCache`。

运行：

```sh
go test -run 'TestDiff|TestParseStatusEntry' -v ./...
go test -race -run TestDiffCache ./...
```

预期：PASS，之后把任务 5 的 C1 与任务 6–9 的测试统一重跑，确认 C2 完成。

- [ ] **步骤 5：Commit**

```sh
git add gitdiff.go gitdiff_test.go
git commit -m "feat(diff): load bounded two-sided file text with safe fallbacks"
```

---

## 5. 阶段 C：写操作、调度与服务接线（检查点 C3）

### 任务 11：串行写队列与工作区写操作

**文件：**
- 创建：`gitops.go`、`gitops_test.go`

- [ ] **步骤 1：写队列与工作区写命令的失败测试**

把公共服务形状固定为：

```go
type gitService struct {
	g     *gitRunner
	writes *writeQueue
	cache  *diffCache
}
func newGitService(g *gitRunner) *gitService
type writeQueue struct { /* 一个容量 1 的 turn channel */ }
func newWriteQueue() *writeQueue
func (q *writeQueue) Do(ctx context.Context, op string, fn func(context.Context) error) error
```

在 `gitops_test.go` 测试 `TestWriteQueueSerializes`：让两个 goroutine 调 `Do`，各自进入 `fn` 时向通道发“开始”、睡片刻后发“结束”；断言不会出现 A 开始、B 开始交错，并断言第三个调用排在后面。取消等待中的调用得到 `*GitError{Kind:ErrCanceled}`，不开始执行它。

工作区测试全部用真实 git，至少覆盖：

- 空仓库（无 HEAD、无提交）有未跟踪文件：`Stage` 后 staged，`Unstage` 后回 untracked；
- 普通仓库：部分暂存、`Stage` 多个路径一次执行（用 `cmd` 包装计数不是必需，但至少验证一次调用能完成多个路径）；`Unstage` 无论有 HEAD 与否都正确；
- `Discard` 只恢复 working tree，保留 index 内容；`DeleteUntracked` 删除普通文件和 symlink，但拒绝目录、绝对路径、含 `..` 逃逸的路径；
- `Commit` 使用多行消息（含引号、`-m` 形式文本、前导 `-`、空行），提交对象记录的完整消息与输入相同；`amend=true` 只改上次提交并保留 authored-by 信息（断言 author email/时间相同）；
- 文件名 `-dash.txt`、`中 文.txt`、`:(top)literal.txt` 都能暂存/取消，证明 `GIT_LITERAL_PATHSPECS=1` 与 `--` 生效。

`Commit` 和 `Stage` 的调用签名固定为：

```go
func (s *gitService) Stage(ctx context.Context, rr RepoInfo, paths []string) error
func (s *gitService) Unstage(ctx context.Context, rr RepoInfo, paths []string, hasHead bool) error
func (s *gitService) Discard(ctx context.Context, rr RepoInfo, paths []string) error
func (s *gitService) DeleteUntracked(ctx context.Context, rr RepoInfo, paths []string) error
func (s *gitService) Commit(ctx context.Context, rr RepoInfo, message string, amend bool) error
func (s *gitService) HeadMessage(ctx context.Context, rr RepoInfo) (string, error)
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestWriteQueue|TestStage|TestUnstage|TestDiscard|TestDeleteUntracked|TestCommit' -v ./...`

预期：相关类型/方法未定义或队列未串行。

- [ ] **步骤 3：实现队列和本地写操作**

`writeQueue.Do` 用阻塞发送到初始装满一个 token 的 `turn` channel 来获取执行权，`defer` 放回；若等待时 ctx 已取消，返回 `&GitError{Kind:ErrCanceled, Op:op, ExitCode:-1}` 且不调用 fn。这个 channel 保证阻塞发送者 FIFO；不要用“先检查 busy 再启动 goroutine”的竞态写法。执行中的本地写不提供界面取消，只允许应用退出时取消。

所有写入调用 `w.localWrite(...)` 或 `w.networkWrite(...)`，绝不在方法里自己 `exec.Command`。参数：

- `Stage`: `git add -A -- <paths...>`，一次调用全部路径；空切片直接返回错误，不启动进程。
- `Unstage`: `hasHead` 为真时 `git restore --staged -- <paths...>`；无 HEAD 时 `git rm --cached -q -- <paths...>`。`hasHead` 来自本次 click 时 `Meta.Branch.HasHead`，若状态在点击前已变化，由 git 报错并随后刷新。
- `Discard`: `git restore --worktree -- <paths...>`；只允许 unstaged 组传入。不要使用 `git checkout --` 或清 index。
- `DeleteUntracked`: 在写队列内对每个路径调用安全路径校验，再 `os.Lstat`；只接受普通文件或 symlink，目录直接报错，不调用 `os.RemoveAll`；`os.Remove` 单个路径，错误向上。路径在写队列内重新验证根内关系，不依赖 UI 传来的布尔。
- `Commit`: `git commit -F - [--amend]`，message 原样作为 stdin；不要 `strings.TrimSpace` 后丢掉用户有意保留的正文尾换行。空 message 或空暂存导致的 git 失败分类为 `ErrNothingToDo`；UI 只有在已满足可用条件才发命令，但服务仍让 git 校验状态。保留 hooks。
- `HeadMessage`: 读取 `git log -1 --format=%B HEAD --`，这是 10 s 读命令，不占写队列；空仓库由调用方先判断 `HasHead`。

路径校验共用：

```go
func cleanGitPaths(paths []string) ([]string, error)
func worktreePath(root, gitPath string) (string, error)
```

`cleanGitPaths` 拒绝空、NUL、绝对路径、`filepath.Clean` 后为 `.` / `..` 或逃出根的结果；保留 Git 的 `/` 形式给 git。`worktreePath` 先 `filepath.Join(root, filepath.FromSlash(gitPath))`，再用 `filepath.Rel(root, full)` 确认不以 `..` 开头；最终路径用于 `Lstat`/`Open`/`Remove`，不把 `..` 字符串直接交给 `os.Remove`。所有路径在写队列内校验，UI 校验只改善提示。

- [ ] **步骤 4：运行真实 git 写测试和竞态测试**

```sh
go test -run 'TestWriteQueue|TestStage|TestUnstage|TestDiscard|TestDeleteUntracked|TestCommit' -v ./...
go test -race -run TestWriteQueue ./...
```

预期：PASS；对空仓库和部分暂存路径的结果由后续 `git status` 而不是内存推测验证。不要为测试跳过用户 hooks。

- [ ] **步骤 5：Commit**

```sh
git add gitops.go gitops_test.go
git commit -m "feat(workcopy): serialize writes and implement local change operations"
```

---

### 任务 12：分支与远程写操作

**文件：**
- 修改：`gitops.go`、`gitops_test.go`、`gitlog.go` 或 `gitrefs.go`（若是读取 remote 列表的辅助）
- 修改：`docs/data-model.md` §2/§8（若上一步的文档决定仍需落字）

- [ ] **步骤 1：写分支、首次推送与远程失败路径测试**

用本地裸库作为远端，不连网。工具夹具 `newRemoteFixture(t)` 创建：

- 一个 `bare` 仓库（`git init --bare`）和两个 `clone` 工作副本；
- 每个 clone 配置本地 `user.name`/`user.email`；
- 远端默认分支为 `main`，可推动一个种子提交并建立跟踪关系；
- 所有远程 URL 是 `t.TempDir()` 下的裸库路径。

先写测试，固定服务调用：

```go
func (s *gitService) Fetch(ctx context.Context, rr RepoInfo) error
func (s *gitService) Pull(ctx context.Context, rr RepoInfo) error
func (s *gitService) Push(ctx context.Context, rr RepoInfo, branch BranchInfo, remotes []string) error
func (s *gitService) CheckoutBranch(ctx context.Context, rr RepoInfo, name string) error
func (s *gitService) CheckoutCommit(ctx context.Context, rr RepoInfo, hash string) error
func (s *gitService) CheckoutRemote(ctx context.Context, rr RepoInfo, name string) error
func (s *gitService) CreateBranch(ctx context.Context, rr RepoInfo, name, start string) error
func (s *gitService) DeleteBranch(ctx context.Context, rr RepoInfo, name string, force bool) error
func branchNameError(name string) string
func pushArgsFor(branch BranchInfo, remotes []string) (args []string, blocked string)
```

测试要求：

- `CreateBranch` 创建后当前分支仍是原来的；起点可为另一个本地分支或哈希。
- `CheckoutBranch`、`CheckoutCommit`（detached）、`CheckoutRemote` 成功；被 dirty worktree 阻止时返回 `ErrDirtyOverwrite`。实测 Git 的 `switch` 不做 `origin/feature` DWIM，因此 `CheckoutRemote` 在队列内用 `git remote` 找远程名，把 `origin/feature` 解析为本地短名 `feature` 后 `git switch -- feature`（创建/切到现有跟踪分支由 Git 自己完成）。
- `DeleteBranch` 未合并先返回 `ErrBranchUnmerged`，`force=true` 后删除；当前分支的删除由 UI 禁用，服务不自动改当前分支。
- 无上游、有 `origin` 的首次 Push 使用 `push -u origin <branch>` 并在成功后建立上游；无 `origin` 且只有一个远程时用唯一远程；多个远程且无 `origin` 时不调用 git，`blocked` 返回中文原因；无远程、 detached、无 HEAD 的禁用由 UI 判断，纯函数 `pushArgsFor` 也返回 blocked。
- Fetch 更新远程 refs 并 prune（先删除裸库远端某分支再 Fetch）；Pull 快进快进；Push 遇到另一 clone 的新提交返回 `ErrNonFastForward`；Pull 产生冲突返回 `ErrConflict`，随后 `loadMeta` 能看到冲突 entry；取消 Fetch 后进程结束且 `ctx` 错误映射 `ErrCanceled`（测试用立刻取消的 context 或短超时控制，不等待 120 s）。

把 `pushArgsFor` 的 blocked 文案固定为以下三类，界面直接展示：

- 无远程：`没有配置远程仓库`
- 多个远程且无 `origin`：`存在多个远程，请先在终端设置上游（M2 提供选择）`
- 分离 HEAD / 无 HEAD：`当前不在可推送的分支上`

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestBranch|TestCheckout|TestPush|TestFetch|TestPull|TestDeleteBranch' -v ./...`

预期：服务方法或纯选择函数未定义。

- [ ] **步骤 3：实现全部 M1 写命令与前置判断**

严格使用以下命令（参数数组，`--` 隔离名称；所有经过 `writeQueue.Do`）：

| 方法 | 命令 |
|---|---|
| `CheckoutBranch` | `git switch -- <name>` |
| `CheckoutCommit` | `git switch --detach <hash>` |
| `CheckoutRemote` | 队列内解析 `origin/feature` → 本地短名 `feature`，再 `git switch -- <短名>`（不直接依赖 Git 的 DWIM） |
| `CreateBranch` | `git branch -- <name> [start]` |
| `DeleteBranch` | `git branch -d -- <name>`；未合并后经确认 `git branch -D -- <name>` |
| `Fetch` | `git fetch --all --prune`，走网络超时 |
| `Pull` | `git pull --no-edit`，走网络超时 |
| `Push` | 有 upstream：`git push`；无 upstream：`git push -u <remote> <branch>`，走网络超时 |

`branchNameError(name)` 逐条实现 `docs/interactions.md` §8.1：先 TrimSpace；空、前导 `-`、空白/控制字符/`~ ^ : ? * [ \`、子串 `..` 或 `@{`、等于 `@`、以 `.` 或 `/` 开头/结尾、含 `//` 或以 `.lock` 结尾分别返回对应中文。与已加载本地分支的重名检查由 UI 使用 `Meta.Refs` 完成，服务仍依赖 git 的最终拒绝。

`pushArgsFor` 只做选择，不运行 git：有 `BranchInfo.Upstream` 时 `[]string{"push"}`；无 upstream 时按 `origin` → 唯一远程选远程，返回 `{"push","-u",remote,branch.Name}`；多远程无 origin/无远程/无 head/detached 返回 blocked。App 只有在 `blocked==""` 时经队列执行 Push。Fetch 在无远程时直接不调用 git，并显示 `没有配置远程仓库`；Pull 无上游时显示 `当前分支没有上游，先推送一次或设置上游`。

`Fetch/Pull/Push` 使用任务 4 的 `networkTimeout` 和可取消 context；本地写用 300 s。取消后 App 不弹 Modal，但要触发一次刷新，因为远程操作被中断前可能已更新本地 refs。任何写方法不要自行改信号或 `refreshRev`；由应用层在调用返回后统一处理（D1）。

- [ ] **步骤 4：运行远程集成测试**

```sh
go test -run 'TestBranch|TestCheckout|TestPush|TestFetch|TestPull|TestDeleteBranch|TestPushPlan' -v ./...
```

预期：PASS；所有 “remote” 都是本地裸库，不依赖 network。检查每个命令没有把 `--` 放在 `<ref>` 后导致它成为路径。

- [ ] **步骤 5：Commit**

```sh
git add gitops.go gitops_test.go gitrefs.go gitlog.go docs/data-model.md
git commit -m "feat(branch): implement checkout, branch, fetch, pull, and push operations"
```

---

### 任务 13：去抖、最大等待与在途补刷调度器

**文件：**
- 创建：`watch.go`、`watch_test.go`

调度器不导入 `ui`、不启动 goroutine、不读文件。它用可注入的时钟和 `post` 函数把结果交给主线程。应用传入 `post = func(fn func()) { ui.Current().Post(fn) }`；测试传同步队列。

- [ ] **步骤 1：写假时钟调度测试**

固定 API：

```go
type refreshReason uint8
const (
	reasonSwitch refreshReason = iota
	reasonImmediate
	reasonWatch
)
type schedulerTimer interface { Stop() bool }
type schedulerClock interface {
	AfterFunc(time.Duration, func()) schedulerTimer
}
type refreshScheduler struct { /* 见步骤 3 状态 */ }
func newRefreshScheduler(clock schedulerClock, debounce, maxWait time.Duration,
	post func(func()), onRefresh func(refreshReason)) *refreshScheduler
func (s *refreshScheduler) Switch(gen int)
func (s *refreshScheduler) Event(gen int)
func (s *refreshScheduler) Complete(gen int)
func (s *refreshScheduler) Immediate(gen int)
func (s *refreshScheduler) SetVisible(gen int, visible bool)
```

测试的 `fakeSchedulerClock` 用当前虚拟时间、到期时间与回调切片实现 `AfterFunc`/`Stop`；`Advance(d)` 按到期时间依次执行回调，并让回调中的 `post` 立即执行。测试用 `refreshes []refreshReason` 记录 `onRefresh`；每次触发后调用 `Complete(gen)` 模拟 `loadMeta` 结束（失败也算结束）。

至少写这六组行为：

1. 默认 3 s 尾部去抖：连续 3 次 `Event(1)` 在 2 s 内发生，2 s 前刷新数为 0，最后一次后满 3 s 恰为 1；中途 `Advance` 不产生额外刷新。
2. 最大等待：从 t=0 起每 2 s `Event(1)` 持续 15 s，虽然去抖不断被重置，仍在 t=15 s 触发 1 次（不是 0 次，也不是每次）。
3. 在途补刷：`Switch(1)` 触发后保持 inFlight；期间 `Event(1)` 只 dirty；`Complete(1)` 后 3 s 触发 1 次尾刷且总数不超过 2。
4. 切换代际：`Event(1)` 后 `Switch(2)` 立即刷新新仓库，旧时钟到期不触发；迟到的 `Complete(1)` 被忽略。
5. 隐藏窗口：`SetVisible(1,false)` 后事件不刷新、不排计时器；恢复可见时立即刷新一次；`debounce=0` 时事件永不排计时器，但手动 `Immediate` 仍刷新。
6. `Immediate` 在刷新在途时只记一次 pending，完成后合并为一次立即刷新，不并发两次 `onRefresh`；计时器触发和手动请求重叠时也只补一次。

同时写一个不依赖真实时间的回放断言：所有 `onRefresh` 发生时 `inFlight` 为真一次；在生成下一次 `onRefresh` 前必须先有对应的 `Complete`。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run TestRefreshScheduler -v ./...`

预期：调度器/回调未执行或未定义。

- [ ] **步骤 3：实现调度器状态机**

字段至少包含当前 `gen`、`visible`、`dirty`、`inFlight`、`pendingImmediate`、去抖/最大等待两个 timer 及其 token。所有方法只在主线程（或测试的同步 post）调用，**不要加互斥锁**假装线程安全。`after` 回调只 `post(func(){ s.timerFired(token) })`，不在 timer goroutine 调 `onRefresh`。

实现顺序：

1. `Switch(gen)`：停止两计时器并作废旧 token；设置 gen、清理 dirty/inFlight/pending；`start(reasonSwitch)`。不要调用旧仓库的 `Complete` 能再进入旧逻辑。
2. `Event(gen)`：只接受当前 gen；设 dirty。`debounce==0`、隐藏或 inFlight 时直接返回，不设计时器。否则调用 `arm()`：重置尾部去抖计时；最大等待只在本次事件窗口尚未启动时启动（从首个事件起，后续事件不重置）。
3. `timerFired(token)`：token 不匹配当前状态就忽略；清空相应 timer；停止另一 timer 并作废 token；设置 dirty=false；inFlight 时只置 `pendingImmediate=true`，否则 `start(reasonWatch)`。注意不要在一次事件里触发两次 `onRefresh`。
4. `Immediate(gen)`（手动刷新、聚焦、写完成、可见性恢复共用）：停止两计时器、清 dirty；若 inFlight 只置 `pendingImmediate`，否则 `start(reasonImmediate)`。不要让调用者直接递增 `refreshRev` 后还让调度器再触发一次。
5. `Complete(gen)`：只有当前 gen 且 inFlight 时生效；inFlight=false。若 `pendingImmediate && visible` 则 `start(reasonImmediate)`；否则若 `dirty && visible && debounce>0` 调 `arm()`；隐藏时保留 dirty 不刷新。
6. `SetVisible(gen,visible)`：只接受当前 gen。隐藏时停两计时器、保留 dirty、清 pendingImmediate；由隐藏转可见时调 `Immediate(gen)`（一次即可）。
7. `start(reason)` 设置 `inFlight=true`、dirty=false、pending=false、停/作废计时器，然后 `onRefresh(reason)`。回调只负责把 `refreshRev` 递增并启动异步读取；加载无论成功失败都要在 fetch 的 defer 中把 `Complete(gen)` post 回主线程。若加载 fetch 没机会启动（如参数错误），也必须在 return 前调用 `Complete`。

不要增加“每秒轮询”或“立即刷新后延迟再刷新”；这些都是本状态机之外的错误方案。

- [ ] **步骤 4：运行调度器测试**

```sh
go test -run TestRefreshScheduler -v ./...
go test -race -run TestRefreshScheduler ./...
```

预期：PASS；测试不依赖 `time.Sleep`，用虚拟时间推进所有计时。

- [ ] **步骤 5：Commit**

```sh
git add watch.go watch_test.go
git commit -m "feat(watch): schedule debounced whole-snapshot refreshes"
```

---

### 任务 14：当前仓库的递归文件监听与降级

**文件：**
- 创建：`watchfs.go`、`watchfs_test.go`
- 修改：`docs/architecture.md` §4.5（确认 D4/D5 的 macOS 与 CommonDir 说明）

本任务实现 `fsnotify` 后端，不实现刷新调度；每个相关事件只调用一次 `onChange`，由任务 13 合并。

- [ ] **步骤 1：写路径过滤与真实临时目录失败测试**

固定 API：

```go
type repoWatcher struct { /* fsnotify.Watcher、已添加目录集合、stop/once */ }
func startRepoWatcher(ctx context.Context, rr RepoInfo, maxDirs int,
	onChange func(), onUnavailable func(error)) (ready <-chan struct{}, stop func(), err error)
func gitIgnoredWatchPath(gitDir, path string) bool
```

写 `TestGitIgnoredWatchPaths`：`.git/objects/aa/x`、`.git/logs/HEAD`、`.git/hooks/pre-commit`、`.git/lost-found/x`、`.git/worktrees/w/x` 返回 true；`.git/HEAD`、`.git/refs/heads/main`、`.git/packed-refs` 返回 false。再写 `TestStartRepoWatcher`：在 `t.TempDir` 建仓库并打开，启动 `maxDirs=100` 监听，等就绪后写工作区文件，2 s 内至少收到一次 onChange；写 `.git/objects` 下的新文件不产生事件（目录不在监听集合内，无需读内容）；在仓库内新建子目录后写文件能收到事件；`maxDirs=1` 或目录结构超过上限时返回非 nil 错误且不阻塞调用方；`stop()` 后不再收到事件。

为避免竞态，测试先等 `startRepoWatcher` 返回的 `ready <-chan struct{}` 关闭，再用文件事件和超时等结果；不要用固定 2 s sleep 证明启动成功。目录全部添加完成后关闭 `ready`；添加失败返回非 nil 错误且不关闭它。因此签名固定为：

```go
func startRepoWatcher(ctx context.Context, rr RepoInfo, maxDirs int,
	onChange func(), onUnavailable func(error)) (ready <-chan struct{}, stop func(), err error)
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestGitIgnoredWatchPaths|TestStartRepoWatcher' -v ./...`

预期：监听未实现或新文件事件没到。

- [ ] **步骤 3：实现目录集合与事件循环**

使用 `github.com/fsnotify/fsnotify` 创建 watcher。添加目录的职责如下：

1. 从 `rr.Root` 递归 `filepath.WalkDir`，跳过与 `rr.GitDir` 或 `rr.CommonDir` 相同的目录及其中子孙；不要跟随 symlink。每个目录 `watcher.Add` 并记入 `watched` 集合；总目录数超过 `maxDirs`（默认 10000）立即关闭并返回 `errWatchLimit`。单独添加 `rr.GitDir` 根层和 `rr.CommonDir` 根层（得到 HEAD、index、packed-refs 等根层变化），再添加 `rr.CommonDir/refs` 递归（如果存在）与 `rr.GitDir/refs`（如果存在）。不要递归进 `objects/logs/hooks/lost-found/worktrees`。`rr.GitDir` 的 HEAD/index 与 `rr.CommonDir` 的引用都覆盖，才能支持链接 worktree。
2. 用 `watched` 集合判断事件路径是否来自相关目录；`gitIgnoredWatchPath` 再排在排除目录前。根层目录事件的 `Name` 是相对 `Dir` 的；事件只作为“有变化”提示，不读取内容、不做增量更新。`fsnotify` 的 Chmod 也触发一次提示，除非平台没有此事件（不要依赖它）。
3. 事件循环单 goroutine 消费 `Events` 与 `Errors`。收到 `Create` 且 `Lstat` 是目录、路径不在排除集：递归添加它及子目录；超过上限、Add 失败、fsnotify 报错或通道异常关闭时只调用一次 `onUnavailable(err)`，清理 watcher，之后不再触发刷新。正常 `stop()` 用 `sync.Once` 幂等关闭 watcher 并取消内部 goroutine；不要把用户主动 stop 当降级提示。
4. `ctx` 取消与外部 `stop` 都能关闭循环；禁止在停止后调用 `onChange`。监听启动失败由 App 通过 `Message` 一次性提示“文件监听不可用，请在改动后手动刷新”，不清掉仓库或写错误 Modal。`maxDirs<=0` 仅测试使用并返回错误。

如果 `fsnotify.Watcher.Add` 对新目录返回“已不存在”，重新检查后忽略该竞态；其他错误按降级处理。监控循环不得调用阻塞的 git 或磁盘内容读取；`WalkDir` 的启动开销发生在打开仓库的后台 goroutine，不发生在 UI 线程。

- [ ] **步骤 4：运行跨平台编译与本地监听测试**

```sh
go test -run 'TestGitIgnoredWatchPaths|TestStartRepoWatcher' -v ./...
GOOS=windows GOARCH=amd64 go test -run '^$' ./...
GOOS=darwin GOARCH=arm64 go test -run '^$' ./...
```

预期：当前平台真实事件测试 PASS；两条交叉编译只编译不执行。不要用 macOS FSEvents 的前提条件写测试。

- [ ] **步骤 5：Commit**

```sh
git add watchfs.go watchfs_test.go docs/architecture.md
git commit -m "feat(watch): watch the active repo through fsnotify and degrade safely"
```

---

### 任务 15：应用模型、打开流程和异步加载器

**文件：**
- 创建：`app.go`、`ui_theme.go`、`app_test.go`
- 修改：`main.go`（启动时读配置、创建窗口、退出保存）、`main_test.go`（旧欢迎页测试随新根视图更新）

- [ ] **步骤 1：先写状态与打开流程失败测试**

状态信号由根视图创建，绑定只写信号/在 `ui.Watch` apply 中写。可用如下字段作为接口约定（字段名供实现与后续 UI 共用）：

```go
type app struct {
	cfg       Config
	saver     *configSaver
	runner    *gitRunner
	svc       *gitService
	diffCache *diffCache
	scheduler *refreshScheduler
	clock     schedulerClock
	themeDark func() bool // 启动时解析当前主题；注入测试
	backgroundCtx context.Context
	cancelBackground context.CancelFunc
	repoCtx context.Context // 当前仓库的读/写上下文；切换成功后取消旧值
	cancelRepo context.CancelFunc

	repoPath      *ui.Signal[string]
	repoInfo      *ui.Signal[RepoInfo]
	repoGen       *ui.Signal[int]
	refreshRev    *ui.Signal[int]
	openBusy      *ui.Signal[bool]
	busyCount     *ui.Signal[int]
	busyLabel     *ui.Signal[string]
	busyVisible   *ui.Signal[bool]
	recentRepos   *ui.Signal[[]string]
	cancelNetwork context.CancelFunc // 非信号；仅主线程读写
	sidebarPick   *ui.Signal[string]
	logQuery      *ui.Signal[string]
	historyRef    *ui.Signal[string] // 空串表示当前分支；切换仓库清空
	logLimit      *ui.Signal[int]    // 400 的倍数；切换 ref 重置 400
	selectedCommit *ui.Signal[string]
	selectedWCFile *ui.Signal[string]
	selectedDetFile *ui.Signal[string]
	diffLayout     *ui.Signal[string]
	sidebarWidth   *ui.Signal[float32] // DIP
	historySplit   *ui.Signal[float32] // 0..100，History 上方占比
	workcopySplit  *ui.Signal[float32] // 0..100，Working Copy 左侧占比
	commitMessage  *ui.Signal[string]
	amend           *ui.Signal[bool]
	errorDialogOpen *ui.Signal[bool]
	errorDialog     *ui.Signal[dialogSpec]
	lastNotice      *ui.Signal[string]
	watchStop       func() // 当前仓库监听停止句柄；主线程拥有
	openSeq         int
	activeWrite     bool
}
```

`dialogSpec`（任务 20 定义，字段都是字符串）至少包含标题、说明、下一步、原始命令/输出；若以后加入切片则一并改用 `ui.NewSignalFunc` 和相等函数。测试可以通过一个 `appHooks` 结构注入假的 `openRepo`、`loadMeta`/`loadLog` 和时钟，不要在业务代码里加 `if testing` 分支。先固定 `newApp(cfg, saver, runner, svc, clock) *app` 在根视图函数内创建信号（`ui.NewSignal` 只运行一次；`recentRepos` 等切片信号用 `ui.NewSignalFunc(..., slices.Equal)`）。

打开流程测试通过 fake 预检和 fake loader 做，不需要窗口：

- 初始 `repoPath==""` 同时 `lastRepo` 非空：欢迎页先可见，后台打开成功后切到主视图并立即刷新。预检失败留在原处；路径不存在/`ErrNotRepo` 会从最近仓库移除并清 `lastRepo`；`ErrUnsafeRepo/ErrGitMissing/ErrGitOld` 不清理可修复记录。
- 从已有仓库切换到另一个仓库：预检失败时 `repoPath`、`repoGen`、旧监听和旧状态都不变；成功时新 `repoGen` 自增、旧监听先停、旧计时器/在途读的 `Complete` 被忽略、`sidebarPick` 初始为空，Meta 首次到达后按“有变更选 working，否则 history”设默认；同一仓库重复打开被去重为同一路径。
- 成功打开/切换写入 `lastRepo` 与最近仓库 MRU（最多 10），但预检失败不写。
- 打开流程进行时 `openBusy` 为真，重复入口不再启动第二次预检；`openSeq` 使取消/迟到结果不会改变已成功的新仓库。
- 关闭上下文取消监听、后台读和网络操作；不调用 UI 方法在非主线程写信号，所有后台结果经 `ui.Current().Post`。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestAppOpen|TestAppPreferences' -v ./...`

预期：app 类型、状态和打开流程未定义或断言失败。

- [ ] **步骤 3：实现根视图、打开流程与统一刷新入口**

在 `main.go`：进入 `mygo.App.WhenReady` **之前**同步 `defaultConfigDir`/`loadConfigAt`，得到配置和一次性的 `configNotice`；构建 `configSaver`、`gitRunner` 和 `gitService`；窗口创建时 `Content: ui.View(func(){ a := newApp(...); a.start(); a.view() })`，保存 `a` 到包级/闭包以在 `mygo.App.Run()` 返回后调用 `saver.Close`（500 ms 上限）。不能在 `WhenReady` 回调里同步读配置文件。原有最小 `view()`/`TestWelcomeView` 改成真实欢迎页测试。

`app.view()` 的根结构固定为：

```text
ant.Apply(themeToken(cfg.Theme, a.themeDark())) // 只这一次；M1 不做运行中切换
ui.Column(
  ui.Row(  // 顶栏 44 DIP：Lithe · 仓库名下拉 · 当前分支 · 获取/拉取/推送/分支/刷新 · 忙碌区
     a.repoHeader(),
     a.topActions(),
     a.busyArea(),
  ),
  ui.Show(noRepo, ui.Welcome, ui.Workspace), // 二选一互斥
)
```

`view` 的“只创建一次”由 MyGo 保障：不要根据当前仓库用普通 `if` 直接切换，使用 `ui.Show`/`DynamicOn` 包住变化结构；不要存元素。根视图创建每个信号时不要把 `ui.NewSignal` 放到绑定或事件重跑路径。

`a.refreshNow(reason)` 是唯一刷新入口：调度器回调里只把 `refreshRev` 加一，然后让 `metaAsync`/`logAsync` 的 source 读到新 key。监听事件只 `a.scheduler.Event(gen)`；打开切换只 `a.scheduler.Switch(newGen)`；用户/写操作/聚焦调用 `a.scheduler.Immediate(gen)`。不要在各子视图自行递增 `refreshRev`。

打开流程是 `func (a *app) openRepo(path string)`：在后台 goroutine 调 `openRepo`（任务 5）并 `ensureGit`，成功结果 `Post` 到主线程；主线程先停掉旧 `watchStop`、取消旧仓库上下文、`repoGen++`、写入 `repoPath`/`repoInfo`、更新配置 MRU，再在 `cfg.Watch.DebounceMs > 0` 时启动 `startRepoWatcher(newCtx, rr, 10000, onChange, onUnavailable)`，最后 `scheduler.Switch(newGen)`。`debounceMs=0` 时不创建监听，只保留手动/聚焦刷新。监听启动错误上报给 `onUnavailable`，仅 Message 提示，不撤销打开。打开尝试期间保留旧仓库状态直到新预检成功，失败不停止旧监听。打开成功后 `watchStop` 只对应新仓库；所有 watcher 回调闭包捕获 `gen`，回调先与当前 gen 比较。

窗口状态接入在根视图用 `ui.Watch`：读取 `hidden := ui.Current().WindowHidden()`、`active := ui.Current().WindowActive()`；当 hidden 从 false 变 true 调 `SetVisible(false)`，从 true 变 false 且该仓库已就绪时调 `SetVisible(true)`/`Immediate`；active 从 false 变 true 调 `Immediate`。初始状态只做对齐，不在刚 `Switch` 后重复排一轮；若发生重复也只能由调度器合并。`WindowHidden`/`WindowActive` 的读取必须在 Watch 内。

`ui.Watch` 也负责：当 Meta 从 loading 首次到达时，如果 `sidebarPick` 为空，选 working（有 Changes）或 history；当 `sidebarPick` 指向被删除的分支/远程/标签时回落到 history；`historyRef` 为空时按当前分支或 `"HEAD"`。这些写操作都在 `Watch` apply 中。Meta/Log 的错误显示由子视图的 `ui.Errored` 负责，不让 `loadMeta` 结果覆盖 `refreshRev`。

主题：`systemDark` 通过注入函数在根视图构建前读当前窗口外观；`themeToken` 返回 `ant.Dark(ant.WithDensity(ant.Compact))` 或 `ant.Light(...)`。不要调用 `ant.WithFollowSystem()` 来冒充亮暗跟随（它只叠加强调色/高对比/字号偏好，ADR 0002 明确说明不提供亮暗通知）。M1 保留 `theme` 字段；实时系统外观变化不做，文档 D8 已写。不要加定时器轮询。

异步 source 的 key 结构固定：

```go
type metaKey struct { RepoGen, Rev int }
type logKey struct { RepoGen, Ref string; Limit, Rev int }
type detailKey struct { RepoGen int; Hash string } // 提交对象不可变
type diffKey struct { RepoGen, Rev int; Request DiffRequest }
```

`loadMeta` 的 fetch 用 `ctx` 调任务 7 的 `loadMeta(ctx, a.runner, rr)`，并在 `defer` 里 `a.scheduler.Complete(key.RepoGen)`，无论返回成功还是错误；key 已经过时的完成不触发。`loadLog` 的 fetch 调任务 8 的 `loadLog(ctx, a.runner, rr, ref, limit, key.RepoGen)`；`loadCommitDetail` 调 `loadCommitDetail(ctx, a.runner, rr, commit)`；`loadFileDiff` 调任务 10 的 `loadFileDiff(ctx, a.runner, rr, req, repoGen, rev, a.diffCache)`。App 持有 `diffCache`；UI 只传 `DiffRequest`，不直接拼 git 参数。`logLimit` 的续载只改 400 倍数；`logKey.Ref` 为当前分支/HEAD/选中引用，`historyRef` 空串在 source 内部解析成 `HEAD` 或当前分支名。

**已加载集合的默认选中**在 UI 任务中实现：Meta 首次到达选默认侧栏；日志非空选第一提交；有变更文件选第一文件；过滤后仍按 Hash/Path 保留，不存在再回落。不要由 loader 直接写选中信号（它会跨 goroutine）。

- [ ] **步骤 4：运行应用与基础加载测试并完成 C3 检查**

```sh
go test -run 'TestApp|TestRefreshScheduler|TestWriteQueue' -v ./...
go test ./...
go tool mygo vet .
CGO_ENABLED=0 go test ./...
```

预期：所有 C1–C3 测试 PASS；`main_test.go` 不再只测占位文案。若复选框写权限被 `WindowHidden` 初始 true 挡住，只调整初始可见性对齐，不取消“事件只置 dirty”的规则。

- [ ] **步骤 5：Commit**

```sh
git add app.go ui_theme.go app_test.go main.go main_test.go
git commit -m "feat(app): wire repository opening, async snapshots, and refresh scheduling"
```

---

## 6. 阶段 D：界面闭环（检查点 C4）

### 任务 16：主题装配、顶栏、侧栏和写操作外壳

**文件：**
- 创建：`ui_shell.go`、`ui_sidebar.go`、`ui_theme.go`、`ui_shell_test.go`、`ui_sidebar_test.go`
- 修改：`app.go`（增加最近仓库、忙碌和写动作辅助状态）、`config_test.go` / `app_test.go`

本任务负责所有界面的公共外壳，不实现各视图内容。

- [ ] **步骤 1：写纯行模型、分隔单位和忙碌时序测试**

先写以下纯函数与测试，避免把几百行布局直接塞进一个无测试的函数：

```go
type sidebarKind uint8
const (
	sideWorkspace sidebarKind = iota
	sideLocalBranch
	sideRemoteBranch
	sideTag
)
type sidebarRow struct {
	Key, Label, Ref string
	Kind            sidebarKind
	Badge           int
	Current         bool
}
func buildSidebarRows(m Meta) []sidebarRow
func sidebarRowsForPick(rows []sidebarRow, pick string) int // 找不到返回 -1
func splitsFromConfig(c Config) (sidebar, historyPercent, workcopyPercent float32)
```

`TestBuildSidebarRows` 覆盖：固定先工作区（历史、工作区）、本地当前分支在组首、其余组按 Name、空本地/远程/标签组整组隐藏、徽标只在 `len(Changes)>0` 时非零、贮藏不上侧栏。`TestSidebarSelectionFallsBack` 对已不存在分支的 pick 回落到 history，不非法写原键。

`TestSplitUnits` 断言 `sidebarWidth` 为 DIP，`historySplit=cfg.HistorySplit*100`、`workcopySplit=cfg.WorkcopySplit*100`（0–100），`ui.Split` 用 DIP、`ui.SplitVerticalPercent`/`ui.SplitPercent` 用百分比。拖拽结束后的持久化：用 `ui.Watch` 观察分割信号，200 ms 尾部静默后再 `saver.Set(cfg)`（把百分比除 100 回写）；拖动中每帧不落盘。测试用假时钟断言 100 ms 内多次变化只产生最后一次 Set。

忙碌显示测试用任务 13 的 `schedulerClock`：`runWrite` 一调用 `busyCount` 立即非零、写按钮立即禁用；149 ms 时 `busyVisible` 仍 false，150 ms 后 true；成功、失败、取消都在主线程清回 0 并取消延迟计时器（不许迟到的 spinner 在空闲后出现）。网络操作存唯一 `cancelNetwork`，本地写不暴露取消按钮；`busyLabel` 在本地写为“暂存中…”等、网络为“获取中…/拉取中…/推送中…”，取消后文案为“正在取消…”。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestBuildSidebarRows|TestSidebarSelection|TestSplitUnits|TestBusyIndicator' -v ./...`

预期：新模型/函数或状态行为未定义。

- [ ] **步骤 3：实现外壳和侧栏**

`ui_theme.go` 固定：

```go
func themeToken(mode string, systemDark bool) *ant.AntToken
func graphPalette(dark bool) [8]style.Color
```

`themeToken` 只在 `system/light/dark` 三选一；`ant.WithDensity(ant.Compact)` 对所有模式生效。图调色板按数据模型表中亮/暗值构造，颜色集中此文件，别处不写十六进制。主题的应用只发生在根视图一次；没有 `themeRev`，也没有定时器。任务 22 写 MyGo Issue 草稿的生产版本。

外壳顺序及尺寸严格照 `docs/interactions.md` §2.1–2.2：

1. 根 `ui.Column` 的顶栏高 44 DIP；左侧 `Lithe`、仓库名 Dropdown（当前项检查、最近仓库、分隔线、`打开仓库…`）、当前分支或 `detached @ <ShortOID>` 或空仓库未出生分支名。Dropdown 由 `repoPath`、`recentRepos`、`openBusy`、`busyCount` 的绑定决定禁用；写/打开中禁用并给出 Tooltip 原因。点击打开/最近项只调任务 15 的 `openRepo` 并设置 `openBusy`；**不能**在 UI 线程调 git。
2. 右侧按顺序 `获取`、`拉取`、`推送`、`分支`、`↻`。可用性严格按 §2.2：获取需仓库且写队列空闲；拉取还需 `HasHead && !Detached && Upstream != ""`；推送还需 `HasHead && !Detached`（无远程/多远程时由 handler 给 Message）；分支需 `HasHead`；刷新不需等写完成。纯函数 `topActionState(meta, busy, openBusy)` 返回每项 enabled 与 tooltip 原因，再写表驱动测试。
3. 忙碌区是顶栏最右一个位置：`busyVisible && busyCount>0` 时显示旋转指示 + 文案；只有本轮是网络操作才显示 `取消`，点击把 `cancelNetwork` 设为“正在取消…”并禁用自身。不要多个 spinner shadow。
4. 主区域用同一个 `ui.Split`：`sidebarWidth` 信号 `*ui.Signal[float32]`，限 `180..480` DIP，默认 260；右侧内容由 `sidebarPick`/`historyRef` 选择工作区或历史。不能把 Split 的点击/拖动写盘。侧栏为 `ui.ScrollView`，分组可折叠（只存当前会话的折叠状态，M1 不写配置）；用 ant 的结构化组件，不要把每行做成重型子组件。
5. `ui_sidebar.go` 的行由 `buildSidebarRows(meta)` 生成。单击历史把 `sidebarPick=history`、`historyRef=""`（当前分支/HEAD）；工作区 `sidebarPick=working`；本地/远程/标签设置 `sidebarPick` 为数据模型 key 并把 `historyRef=Ref.Name`。双击当前本地分支禁用；双击其它本地分支/远程分支/标签按 `docs/interactions.md` §4 调写命令，标签双击只查看历史。右键菜单严格按表：删除当前分支禁用、写忙所有写项禁用、复制始终可用；右键前把该行设为选中（不改主视图，除非该项单击规则要求）。

首次打开/切换仓库时，根内容立即显示主布局骨架（侧栏 3 行、内容 6 行 `ant.Skeleton`，无选中行）；`Meta` 首次到达且 `sidebarPick` 为空才按变更数选默认视图，之后刷新绝不清空骨架/选中。`ui.Errored` 捕获 Meta/Log 的首次失败，在主内容区给出内联“加载工作区状态失败”/“加载历史失败”+可读原因+“重试”；重试只走 `scheduler.Immediate`，其它已显示区域保留。当日志或差异已有旧值，`ui.IsPending` 只显示轻量 pending，不回到全屏骨架。这里不要使用 `newApp` 的普通 `if` 重写结构，按任务 15 的 `ui.Show`/`DynamicOn(repoGen)` 分离组件生命周期。

主内容顶部在顶栏下、视图之上用 `ui.Show` 显示只读操作横幅：`Meta.Ops` 任一为真时，按 `合并进行中` / `变基进行中` / `拣选进行中` / `回退进行中` 用 `、` 连接，后接“：请在终端完成或中止，或等待 Lithe M2 提供图形化操作。”，用 ant `Alert` 信息级。M1 不提供继续/中止按钮；`Ops` 为全假时隐藏在视图构建时绑定的空元素，不占高度。用纯函数 `opsBannerText(OpsState) (string,bool)`，并用 `ui.NewTester` 断言文字及不出现按钮。
6. `runWrite` 固定为 UI 线程 helper（文件内，不导入到纯服务）：

```go
func (a *app) runWrite(op, label string, network bool,
	onSuccess func(), fn func(context.Context) error)
```

`runWrite` 在 UI 线程检查 `busyCount>0`，立即置 busy 信号、设文案、捕获当前 `repoGen`/`repoCtx`；网络操作给子 context 保存 `cancelNetwork`（同时受仓库取消与 120 s 超时约束）。goroutine 中**只**调 fn；结束后用 `ui.Current().Post` 回主线程：清信号/取消句柄/延迟计时器；无论成功失败都 `scheduler.Immediate(gen)`（D1）；`onSuccess` 只在 nil 错误时调用；`nil` 错误按任务 20 的错误分类显示。`ErrCanceled` 不弹错误，仅结束忙碌并可发 info “已取消”；`ErrConflict` 只发 warning Message；不要直接在 goroutine 中调用 `Message`。

`ui_theme.go` 的调色板、外壳和侧栏测试还须：用固定 Meta 渲染 `ui.NewTester`，断言 `Untracked()`、`StaticEffects()` 为空；断言当前分支排在首、空分组无标题、工作区徽标为变更条数、写忙时获取/拉取/推送/分支禁用而刷新仍可用。用 `SetDark` 后重建 tester 可验证亮/暗 Token 不写死；不要在测试里依赖屏幕像素。

- [ ] **步骤 4：运行外壳测试**

```sh
go test -run 'TestBuildSidebarRows|TestSidebarSelection|TestSplitUnits|TestBusyIndicator|TestShell' -v ./...
go test -race -run 'TestBusyIndicator' ./...
```

预期：全部 PASS；没有在绑定里 `Get` 读一次导致 untracked，没有在绑定中写信号。

- [ ] **步骤 5：Commit**

```sh
git add ui_shell.go ui_sidebar.go ui_theme.go ui_shell_test.go ui_sidebar_test.go app.go config_test.go app_test.go
git commit -m "feat(ui): add theme shell, sidebar, and write busy state"
```

---

### 任务 17：欢迎页、最近仓库与初始化

**文件：**
- 创建：`ui_welcome.go`、`ui_welcome_test.go`
- 修改：`app.go`、`app_test.go`

- [ ] **步骤 1：写欢迎页与打开/初始化测试**

固定打开相关状态/行为：最近仓库信号是 MRU 最多 10；`welcomeView` 展示完整路径、过长省略中段、点击行等于 open；`移除` 删除该路径并若它是 `lastRepo` 同时清空，之后 `saver.Set` 最新 Config。空列表用 ant `Empty` 文案“还没有打开过仓库”。

在 `app.go` 增加并测试两个纯函数（不要先改 Config 再依赖未归一的数据）：

```go
func addRecentRepo(cfg Config, root string) Config
func removeRecentRepo(cfg Config, root string) Config
```

`addRecentRepo` 先用任务 2 的规则清空/去重/截 10，再把 `root` 移到首位、把 `LastRepo` 设为它；`removeRecentRepo` 删指定项，若它等于 `LastRepo` 则清空。两函数保留其它字段不变。调用成功后把新 Config 同时写 `a.recentRepos`（用 `ui.NewSignalFunc(initial, slices.Equal)` 创建）和 `saver.Set`。

写测试：

- `TestWelcomeEmptyState` 断言无仓库时显示标题、副标题、打开/初始化按钮和空态；不显示工作区或历史。
- `TestWelcomeRecentClick` 点击一个最近项触发假 `openRepo`；预检未完成时该行禁用并显示行内 spinner，不能触发第二次。点击“移除”不调用预检。
- `TestInitExistingRepoOpensWithoutInit`：目标已经是仓库或在仓库子目录时，直接调用 open，不发 `git init`，Message “这是一个已有仓库，已直接打开”。
- `TestInitNewRepo`：空目录经后台 `git init <dir>` 创建默认分支后再按正常打开流程打开；不写 `.git` 内部文件，`git init` 失败进 error dialog；可取消的 `openSeq` 不能把迟到结果应用到用户已切换的仓库。
- 启动恢复：`lastRepo` 不存在/`ErrNotRepo` 时从最近移除并清 `lastRepo`，只发一次提示；`ErrUnsafeRepo`/`ErrGitMissing`/`ErrGitOld` 保留记录并 error Modal。最近列表手动点击不存在的路径时行保留（只有移除按钮删）。

通过 `chooseDir func() (string, bool)` 注入系统文件夹选择器，UI 事件 handler 调用系统按钮不在 UI 线程做 git；测试直接给路径，避免模态文件夹窗口。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestWelcome|TestInit|TestStartupRestore' -v ./...`

预期：页面/流程未实现。

- [ ] **步骤 3：实现欢迎页和初始化流程**

`welcomeView` 只用 ant `Empty`/`Skeleton`/`Button`/`List` 等，布局居中，标题 28、副标题 13，宽度紧凑；不要沿用 M0 的英文占位文案。点击“打开仓库”调用 `mygo.Dialog` 的目录选择功能，只在返回选定路径后调 `a.openRepo(path)`；取消零动作。初始化也走目录选择。

初始化在后台 goroutine 顺序：先用任务 5 的 `openRepo` 尝试打开目标（目标在现有仓库子目录/本身时成功）→ 仅当错误是 `ErrNotRepo` 且目录存在时运行 `git init <dir>`（timeout 60 s、父 context 可取消，kindRead 的进程限额仍生效）→ 成功后 `openRepo` 并按正常流程打开。不能为了判断是否已有仓库直接读 `.git`。目标目录不存在或 `git init` 非零按对应错误处理；已经存在指向同一个仓库的路径不重复写入 MRU。

应用启动时，在根视图显示后把一次性 `configNotice` 发为 `Message`（`configNoticeRepaired` 对应“配置文件损坏，已重置（旧文件已备份）”；`configNoticeNewer` 对应“配置文件来自更新版本的 Lithe，已备份并重置”），随后才调用 `startupOpen(cfg.LastRepo)`，避免 Message 被后续错误覆盖。只发一次，不每次刷新重发。`recentRepos` 的每次成功打开都通过本任务的 `addRecentRepo` 更新函数写到 `a.recentRepos` 和 `saver.Set`，最后统一保存。

- [ ] **步骤 4：运行欢迎页与配置写入测试**

```sh
go test -run 'TestWelcome|TestInit|TestStartupRestore' -v ./...
go test -race -run 'TestAppOpen' ./...
```

预期：PASS；打开/初始化均没有在 UI 线程执行 git、磁盘或目录遍历。

- [ ] **步骤 5：Commit**

```sh
git add ui_welcome.go ui_welcome_test.go app.go app_test.go
git commit -m "feat(welcome): add recent repositories and safe initialization flow"
```

---

### 任务 18：工作区视图、提交区与通用差异查看器

**文件：**
- 创建：`ui_workcopy.go`、`ui_diff.go`、`ui_workcopy_test.go`、`ui_diff_test.go`

- [ ] **步骤 1：写工作区纯模型、提交可用性与差异请求测试**

先把行的顺序和值逻辑做成可单测纯函数：

```go
type workRowKind uint8
const (
	workHeading workRowKind = iota
	workFile
)
type workRow struct {
	Key         string // h:staged / h:unstaged / Change.Key
	Kind        workRowKind
	Title       string
	Count       int
	Change      Change
}
func buildWorkRows(changes []Change) []workRow
func changeByKey(changes []Change, key string) (Change, bool)
func canCommit(hasHead bool, amend bool, staged, unstaged int, message string, busy bool) bool
func wcDiffRequest(rr RepoInfo, c Change, branch BranchInfo) (DiffRequest, bool)
```

测试断言：

- 行顺序固定 staged 标题 → staged 文件（按 Path）→ unstaged 标题 → unstaged 文件；空组不出现；连续行 key 唯一；部分暂存同一路径两行 key 不同；标题不进入选中态。
- `canCommit`：空/纯空白信息禁用；无 staged 且未勾选 amend 禁用；amend 需 `HasHead`；`busy=true` 禁用；其它条件齐全启用。
- `wcDiffRequest`：unstaged 用 `DiffUnstaged`，staged 用 `DiffStaged`，保留 `OrigPath`；untracked 设 `Untracked=true`；当前分组 Status D 设 `ExpectedDeleted=true`（删除动作两侧均可能缺一侧，服务层按来源判空）；提交来源由 `commitDiffRequest(commit,file)` 生成 `DiffCommit`、父哈希为第一父、根父为空；`DiffRequest` 不含 UI 类型。
- 纯函数 `applyAmendCheck(was, now bool, message, headMessage string) (newMessage, baseline string)`：勾上且框空或等于上次完整信息时填 `headMessage`；消息已改成用户文本时保留；取消时仅当内容仍等于 HEAD 完整信息才清空，否则保留。测试初始空仓库禁用 amend。

视图测试创建纯 `workingCopyView` harness（静态变更和信号），断言：

- 左右 `ui.SplitPercent` 用 0–100 的 `workcopySplit`，上下文件列表/提交区结构、`ant.List.RowHeight(28)`，每组计数和按钮文案。
- 两分组都空时显示 ant `Empty` 文案“工作区干净”和副文案“没有需要提交的改动”，不显示空分组标题；首次加载没有数据时显示 6 行骨架，Meta 失败时显示“加载工作区状态失败”+原因+重试，二者不互相覆盖。刷新时已有列表保留只显示 pending。
- 勾选已暂存文件触发 unstage，未勾选 unstaged/untracked 触发 stage，点击行本身只改 `selectedWCFile` 不调用写；全部暂存/全部取消一次调用多路径；右键按表显示操作且禁用理由正确。用 fake `runWrite` 记录参数，验证点击后立即 busy、成功后清空选中（key 变化）并刷新。
- `ant.TextArea` 的 placeholder、Ctrl/Cmd+Enter、勾选 amend 的填充/清空、切换视图期间草稿保留、切换仓库清空（app 负责）；提交成功清空 message/amend，失败保留；空文本或仅空格按钮禁用并有 Tooltip。
- `ui.NewTester` 的 `Untracked()`、`StaticEffects()` 为空；不要用普通 `if` 创建列表或长文本差异。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestWorkRows|TestCanCommit|TestWCDiffRequest|TestAmend|TestWorkingCopyView' -v ./...`

预期：新纯函数、视图或行为断言失败。

- [ ] **步骤 3：实现工作区布局**

`ui_workcopy.go` 用 `ui.SplitPercent(a.workcopySplit, left, right)` 构建左右栏，默认 48% 来自配置，限 `[30,75]`（先在配置单位 `[0.3,0.75]` 转换）。左栏自上而下：一个 `ant.List`（固定行高 28，items 由 `buildWorkRows` 生成，`ListSelected(a.selectedWCFile)`）和固定高度的提交区；列表用 `ant.List` 的 RowHeight，不用全量 Row。右栏 `diffPane`。

每个文件行横向排列 `ant.Checkbox`、状态字母（按数据模型 Tone 的 ant Token 上色，同时保留字母）、等宽路径；重命名显示 `旧 → 新`。复选框已暂存时绑定 checked，点击只触发 `runWrite`：staged → `Unstage`（传 `meta.Branch.HasHead`），unstaged → `Stage`，多选按 `cleanGitPaths` 一次传给 `svc.Stage`/`Unstage`，禁止按路径循环启动 git。标题行的“全部暂存”传所有 unstaged 的 `Path`（排除 `?` 也可，因为 `git add -A` 支持未跟踪；文档明确全部暂存包含未跟踪）；“全部取消暂存”传所有 staged 的 `Path`。

右键菜单用 ant `ContextMenu`；单文件 `丢弃改动…` / `删除文件…` 进入任务 20 的确认状态机，不能直接在这里发删除；`在文件管理器中显示` / `复制路径` 是本地 UI 操作，只在文件存在时可用。行单击/双击设置 key 并让右栏在 key 存在时显示，不要触发暂存。

提交区：`ant.TextArea(a.commitMessage)`，初始 4 行、最多 8 行，placeholder 用交互规格原文；Enter 换行由 TextArea 处理，Ctrl/Cmd+Enter 仅在提交按钮可用时调提交。提交按钮 `.Disabled(func() bool { return !canCommit(...) })` 并提供缺什么的 Tooltip。提交函数调用 `svc.Commit(ctx, rr, message, amend)`；`onSuccess` 在主线程清 `commitMessage`、`amend=false`、amend baseline。操作失败不清这些状态。勾 amend 的 HEAD 消息读取用独立后台 `HeadMessage` fetch（不占写队列），返回后与上一步结论匹配才写 message；读取失败不弹模态、不改 message。

`ui_diff.go` 为两个视图提供同一个只读差异区：

- 输入 `DiffRequest` 与 async `FileDiff`；key 的 source 包含 `{RepoGen, Rev, Request}`，因此刷新重取，选择同一 path 时 `FileDiff.Key` 稳定。使用任务 10 的 `diffCache`（键含 repoGen/rev）；fetch 用传入 ctx，不缓存失败。
- 无选中显示 ant `Empty`：“选择文件查看差异”；首次加载 `Skeleton`/`Loading`；已有旧值时用 `ui.IsPending` 在工具条加轻量提示并保留旧差异；错误用 `ui.Errored` + 重试按钮（重试只触发 `scheduler.Immediate`）。
- 工具条显示 `路径 · 状态标签`、并排/统一分段；布局值读 `diffLayout`，切换立即写 Config 并 `saver.Set`，同时用 `ui.DynamicOn(layout)` 重挂载 diff。用 `editor.NewBuffer(diff.Old/New)` 构造只读 `DiffState`，`Editable=false`，根据扩展名 `editor.LanguageFor`，只在该区域挂 `editor.DiffView(diff).Style(s.Grow(1))`；文本/二进制/过大/特殊/缺失按 `Kind` 分支，二进制显示大小、Special 显示 Note、TooLarge 顶部警示“文件过大，仅显示前 2 MiB（截断）”，Missing 显示“文件不存在或已被删除” + 刷新。工具条“打开”只对存在的工作区侧启用，调用系统默认程序打开，不使用外部 diff 程序。
- 不要创建 `DiffState` 直到有 `FileDiff`；比较/截断发生在后台 load 中，UI 只挂载只读缓冲区。测试用静态的 Text FileDiff 断言 DiffView 挂载和只读，用各 Kind 断言文案；用 `ui.NewTester` 集合测试 `Untracked()`/`StaticEffects()` 为空。对 `Refresh`/切换布局后旧 view 的挂载不重复造根。

- [ ] **步骤 4：运行工作区与差异测试**

```sh
go test -run 'TestWorkRows|TestCanCommit|TestWCDiffRequest|TestAmend|TestWorkingCopyView|TestDiffView' -v ./...
```

预期：PASS；所有写入均经 fake `runWrite` 或真实服务，不存在 handler 内 `exec.Command`/`os.ReadFile`/`os.Remove`。

- [ ] **步骤 5：Commit**

```sh
git add ui_workcopy.go ui_diff.go ui_workcopy_test.go ui_diff_test.go
git commit -m "feat(workcopy): add grouped file list, commit form, and diff pane"
```

---

### 任务 19：历史列表、提交图、过滤与提交详情

**文件：**
- 创建：`ui_history.go`、`ui_history_test.go`

- [ ] **步骤 1：写过滤、选择、图形几何与续载失败测试**

先固定无 UI 的模型函数：

```go
func filterCommits(rows []CommitRow, query string) []CommitRow
func visibleDecorations(c Commit) ([]Decoration, int)
func graphGeometry(row CommitRow, maxLanes int, width float32) []graphStroke
func historyKeyRows(rows []CommitRow) []string
```

`graphStroke` 只表示颜色索引与点/曲线，由 UI 的 `Draw` 转成 Painter 路径；测试只断言几何不依赖屏幕像素。必须验证架构 §6 的所有规则：

- 入边列到节点的竖线/曲线，出边到父列的竖线/曲线，贯通竖线，节点普通实心/合并空心；节点最后画；
- 每行行顶 y=0、行中 14、行底 28，列 `x=i*14+7`；宽度 `min(MaxLanes,8)*14+8`，最大 120；
- 所有绘制列用 `min(col,7)` 钳制，`Overflow` 行同样绘制且不改真实 `Lane`；
- `In` 中除当前 Lane 外等于本提交的列也画入边，`Edges` 额外入边不重复画；
- 8 色取 `ui_theme.go` 的调色板，颜色不写死在此文件；
- 无 `MaxLanes` 时宽为 8 DIP；不把 `Overflow` 画成额外文本。

`filterCommits` 大小写不敏感的 Subject、Body、AuthorName、AuthorEmail、Hash、ShortHash 匹配；保持原 topo 顺序；空查询返回原切片；过滤只作用于已加载 `Commits`，不改变 `HasMore`，页面底部文案必须能说出“仅过滤已加载的 N 条提交”。`visibleDecorations` 忽略 DecHead/DecOther，最多返回三项及剩余数量。选中回落测试：刷新后 Hash 仍在则保留，不在选第一；列表为空清空，文件按 Path 同样回落；切换 ref 清空过滤/选中并选第一；父提交点击存在则清空过滤并选中，不存在只发 Message “父提交未加载”，不重新拉取。

视图测试：

- 用 `ui.NewTester` 给非空 `LogModel`，断言有列表、行高 28、图区域宽、描述/作者/时间列、过滤框与 `已加载 N`(过滤时 `匹配 M / 已加载 N`)；无提交显示“还没有提交”且不出现过滤栏；无匹配显示“没有匹配的提交”+清除按钮。
- 用静态变更文件列表测试选中提交后详情/Skeleton/错误；合并提交显示“合并提交 · 以下差异相对第一父提交”；空提交显示“该提交没有文件变更”。详情左列按规格包含作者、时间、完整哈希复制、父提交；右列使用任务 10/18 的 diff helper。
- 滚动/键盘：`ant.List(...).NearEnd(50).EndReached(...)` 只在 `HasMore && !loading` 时把 `logLimit` 加 400 一次；断言追加前旧行不重排、选中和滚动键保留、加载后不跳；不要每行做 git 调用。
- 右键 M1 四项（检出此提交、从此提交创建分支、复制哈希、复制提交信息）；写忙禁用写项；M2 项不出现。
- 侧栏点击分支/远程/标签确实设了正确的 `historyRef` 并触发 `loadLog` 的 key；标签点击只查看，不检出；历史行点击 `history` 回当前分支。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestFilter|TestVisibleDecorations|TestGraphGeometry|TestHistoryView|TestHistorySelection' -v ./...`

预期：模型/视图未实现或行为断言失败。

- [ ] **步骤 3：实现历史视图**

布局照 `docs/interactions.md` §6：顶部标题+过滤 `ant.TextInput`（用 `ui.Handle` 保存该元素以便 Ctrl/Cmd+F 调 `.Focus()`），`已加载`/匹配计数；列表用 `ant.List`，`RowHeight(28)`；左列图宽 `min(MaxLanes,8)*14+8` DIP，文本列、作者 160 DIP、时间 110 DIP；图绘制使用 `Draw` 只读 `Peek()` 的不可变 `CommitRow` 和预先从启动主题解析的颜色。不要存 `ui.Element`，滚动的重绘由 MyGo 触发；主题固定后无需重挂载图形。

“并排/统一”与 diff 共用 `diffLayout`；当前选择、文件、过滤词都走 app 信号。详情在选中提交变化后 `ui.NewAsync` 以 `{RepoGen,Hash}` 取不会变化的 `CommitDetail`，不要随 rev 重取。详情缓冲 `ui.Loading` 仅首次，错误可重试。选中第一行/第一文件及回落必须由 `ui.Watch` 或 memo 完成，所有写信号都在主线程/watcher apply 中；不要把默认选择放到 git loader。

过滤输入直接绑到 `a.logQuery`，清空/ESC 变回全体；过滤后的提交列表用 memo 计算；过滤不重新请求 git。`EndReached` 仅更新 `logLimit`，保持其他 key 不变。父提交按钮只按当前 `LogModel.Commits` 查找完整哈希；按钮可复制 ShortHash 显示但复制完整哈希。

所有列表 `key` 必须是数据模型约定的 Hash/Path，不能用下标。刷新使 async 以同 key 返回新快照时，`ui.NewAsync` 的 stale-while-revalidate 保留旧行；不要在 `.source` 里写选择，避免 untracked/写信号错误。

底部一言说明：过滤空态、历史空态、错误态按 interactions §10；不能只显示 spinner。详情若选中文件被外部刷新删除，回落到第一个文件并自动取 diff，不能保留已删除文件的旧 diff。

- [ ] **步骤 4：运行历史视图测试和全量 UI 检查**

```sh
go test -run 'TestFilter|TestVisibleDecorations|TestGraphGeometry|TestHistoryView|TestHistorySelection' -v ./...
go test -run 'Test.*View' -v ./...
go tool mygo vet .
```

预期：历史视图 PASS；列宽/图几何与算法文档一致；无 `Untracked()`/`StaticEffects()`。

- [ ] **步骤 5：Commit**

```sh
git add ui_history.go ui_history_test.go
git commit -m "feat(history): add graph list, filtering, details, and diff browsing"
```

---

### 任务 20：对话框、确认、错误详情、复制与快捷键

**文件：**
- 创建：`ui_dialogs.go`、`ui_text.go`、`ui_dialogs_test.go`、`ui_text_test.go`
- 修改：`ui_shell.go`（接入快捷键、动作菜单和文件管理器动作）

- [ ] **步骤 1：写错误文案、表单校验和确认状态测试**

`ui_text.go` 固定以下纯函数（只返回字符串，不创建元素）：

```go
func explainGitError(action string, err error, repoPath string) dialogSpec
func formatRelativeTime(now, t time.Time) string
func formatBytes(n int64) string
func confirmListLines(paths []string) []string
type dialogSpec struct { Title, Summary, Next, Raw string }
```

`explainGitError` 的测试用 `errors.As(err, *GitError)` 覆盖 `docs/data-model.md` §8 的每个 `ErrorKind`：

- `ErrCanceled` 返回空 Title，不弹 Modal；`ErrTimeout` 标题含动作+失败、说明“操作超时（N 秒）”、下一步“检查网络或稍后重试”。
- `ErrGitMissing`、`ErrGitOld`、`ErrUnsafeRepo`、`ErrLocked`、`ErrAuth`、`ErrNetwork`、`ErrNonFastForward`、`ErrDirtyOverwrite`、`ErrNothingToDo`、`ErrConflict`、`ErrBranchUnmerged`、`ErrGit`、`ErrNotRepo` 各有用中文及原文；`ErrUnsafeRepo` 附可复制的 `git config --global --add safe.directory <quoted repoPath>`，只做建议、不改配置；`ErrLocked` 用 gitx 结构化提取的锁路径（见下）说明“另一个 git 进程正在操作此仓库”，绝不调用删除。
- Raw 包含脱敏后的 `git <args>` 与 stderr，最大 10 行显示且内容可滚动；有没有 stderr 都给出 GitError；不显示环境变量。`ErrConflict`/`ErrNothingToDo`/`ErrCanceled` 在 `runWrite` 中不打开这个 Modal。

`GitError` 在任务 4 的结构中补充两个可选字段 `LockPath string` 与 `Version string`，由 `classifyGitError` 从已经用于分类的 stderr 提取（只展示，UI 不再解析 stderr）；`ensureGit` 填 `Version`。不要把原始用户输入或环境变量塞入这些字段。`explainGitError` 对 `ErrUnsafeRepo` 的路径做平台安全引用，显示的命令复制后可直接运行；不要自动 `git config`。把此补充写进任务 1 的 D6 文件更新。

`formatRelativeTime` 严格按数据模型 §9 的阈值，给 `now < t` 负差返回“刚刚”；`formatBytes` 1024 进制、B 不带小数、其余一位小数（例如 1258291 → `1.2 MB`）。`confirmListLines` 最多列 5 条、超出追加 `…以及另外 N 个文件`。

对话框测试用可注入的 `dialogController` / 信号 harness，而不是弹真实系统 Modal：

- 创建分支：自动聚焦名称；空、前导 `-`、含 `..`、`@{`、控制字符、`~^:?*[\`、以 `.`/`/` 结尾、`//`、`.lock` 和已有本地分支重名都在输入框下显示规定中文，不调用服务、不关闭；通过后调用 `CreateBranch(name,start)`，写忙禁用确认防重复，成功后清空、关闭、Message，失败保留输入并用通用错误处理。
- 删除本地分支：第一确认“删除分支 / 确定删除分支 <name>？”；`DeleteBranch(force=false)` 返回 `ErrBranchUnmerged` 时打开**第二个** Modal，Danger 按钮“强制删除”，正文含“只能通过 reflog 找回…不保证永久保留”；不再调用 `-d`，确认后调用 `force=true`。取消任何一层都不改仓库。当前分支菜单已被禁用；服务也拒绝。
- `Discard` 确认标题/正文/按钮/路径列表按 §8.3；未跟踪文件走 §8.4 的“永久删除”文案，两者不能混用一个确认；确认按钮在写进行中禁用；成功/失败由 `runWrite` 统一刷新，失败保留工作区真实结果。
- 全局错误 Modal：宽 560，内容可滚动，按钮 `复制详情`/`关闭`；复制的内容等于 Summary+Next+Raw，成功后 Message “已复制”；Esc 关闭、焦点回到触发控件。`ErrGitMissing/ErrGitOld/ErrUnsafeRepo` 打开仓库失败时仍留在原处（欢迎页或旧仓库），旧监听不停止。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test -run 'TestExplainGitError|TestFormat|TestConfirmList|TestDialogs|TestShortcut' -v ./...`

预期：dialogSpec/解释函数/对话框控制器未实现。

- [ ] **步骤 3：实现 Modal 状态机与本地操作**

用 `ant.Modal(openSignal, title, body, options...)`，每个对话框拥有自己的 open 信号、输入信号/错误信号、提交中布尔绑定。输入表单用 ant 组件和 `Label`；所有不可逆按钮用 Danger；`ModalOnClosed`/Esc/取消重置临时表单。提交走任务 16 的 `runWrite`（本地写不显示取消），不可直接调 `svc`。模态打开时焦点和键盘由 ant 的 Modal/输入/按钮实现，不手写覆盖层；输入法组合中的 Enter 不能当作确认，使用控件 OnSubmit 而非全局裸 Enter 监听。

主区域动作接线：

- 顶栏 `分支` 打开创建分支对话框，起点文案 `当前 HEAD · <branch> (<short>)`；分支侧栏“从此分支创建…”传入该分支作为起点。`检出此提交` 调 `CheckoutCommit(hash)`；`从此提交创建分支…` 的起点显示 `提交 <short> · <subject 截短>`。右键复制用 MyGo 剪贴板，Message 2 s “已复制”。
- 错误分类、Message 文案和成功文案按 interactions §9；提交/暂存/检出/创建/删除成功后 Message 并有任务 16 统一刷新，不在成功回调中再次改 `refreshRev`。所有失败都显示可读说明，不能让转圈停在界面上。
- 文件管理器动作与“打开”只走本地 helper：Windows `explorer /select,<abs path>`，macOS `open -R <path>`，Linux 在目录上 `xdg-open`；使用绝对路径参数数组、不拼 shell；仅存在的工作区文件可用。打开文件用系统默认程序。接收平台实现放 `platform_windows.go`、`platform_darwin.go`、`platform_other.go` 的小函数，不在 UI 处理器中写条件分支。
- 快捷键在根视图注册：`Ctrl/Cmd+R` 和 `F5` 调 `scheduler.Immediate`；`Ctrl/Cmd+1` 选 working、`Ctrl/Cmd+2` 选 history（有仓库时）；历史过滤框有 `ui.Handle` 供 `Ctrl/Cmd+F` 聚焦；提交 TextArea 的 Ctrl/Cmd+Enter 只在可用时提交。用 MyGo `ui.Shortcut`/控件按键 API，macOS 映射 Cmd、Win/Linux 映射 Ctrl；不要手动拦截文本输入。`Esc` 清过滤由过滤输入自己的按键处理，Modal/菜单的 Esc/Enter 用 ant 控件内置语义。上下、翻页、首尾用列表组件的键盘能力。
- 全局复制、打开/刷新等只读动作在写忙期间仍可用；所有写菜单项与复选框写动作在写忙时 `.Disabled`，Tooltip 明确原因；`刷新` 永不因写忙禁用。

窗口标题设为 `Lithe — <仓库名>`（无仓库时 `Lithe`），与 `mygo.WindowOptions.Title` 不能直接在 view 中修改时用文档允许的窗口标题 API；若框架没有运行时标题更新 API，在根装配时固定 `Lithe` 并在顶栏显示仓库名，记录该视觉差异，不改测试去假装标题存在。不要写 window state 到 Config。

- [ ] **步骤 4：运行对话框/快捷键/无障碍测试**

```sh
go test -run 'TestExplainGitError|TestFormat|TestConfirmList|TestDialogs|TestShortcut' -v ./...
go test -run 'Test.*View' ./...
go tool mygo vet .
```

预期：PASS；所有纯图标按钮有 `Label` 和 Tooltip，状态字母始终伴随文字/标签；对话框关闭后焦点回到触发控件。捕获 `Untracked()`、`StaticEffects()`、`UntrackedWrites` 的失败并修复，不通过。

- [ ] **步骤 5：Commit**

```sh
git add ui_dialogs.go ui_text.go ui_dialogs_test.go ui_text_test.go ui_shell.go
git commit -m "feat(ui): add safe dialogs, errors, clipboard actions, and shortcuts"
```

---

### 任务 21：全流程验收、视图回归与浅/深主题截图

**文件：**
- 创建：`docs/acceptance/m1/welcome-light.png`、`docs/acceptance/m1/welcome-dark.png`、`docs/acceptance/m1/workcopy-light.png`、`docs/acceptance/m1/workcopy-dark.png`、`docs/acceptance/m1/history-light.png`、`docs/acceptance/m1/history-dark.png`
- 修改：`ui_*_test.go`、`app_test.go`、`main_test.go`

- [ ] **步骤 1：建立验收仓库夹具并写第一组失败断言**

在 `testrepo_test.go` 增加 `newAcceptanceFixture(t)`（真实 git 临时仓库 + 一个本地裸库）和固定的提交 DAG：

```text
root ─ A ─ B ─ main-tip
         └─ feature/x ─ merge 提交
```

再有一个暂存文件、一个未暂存修改、一个未跟踪文件、`feature/合并冲突` 分支、带 `/` 的本地分支、远程分支 `origin/main`、`v0.1.0` 标签和一条 stash。全部用真实 git 创建，不创建依赖外部路径或网络的仓库。`newTestRepo`/`newRemoteFixture` 归并到这个夹具，供前序测试复用，不能在测试中启动真窗口。

先写 `TestM1FlowThroughServices`（不属于视图）验证：

1. `openRepo` → `loadMeta` → 未跟踪/修改文件出现在正确分组 → `Stage` → `loadMeta` 看到 staged → `Commit` → `loadLog` 首条是新提交 → 在差异中读到该提交首父的文件变化。
2. 修改文件 → 丢弃改动的确认由 UI 状态机处理（此测试直接传确认结果）→ `Discard` → 状态干净。
3. 创建分支不切、切分支、从远端 DWIM 检出、删除未合并分支得到 `ErrBranchUnmerged`，强制删除才成功。
4. 另一 clone Push 到裸库 → 本仓库 Fetch 看到新远程跟踪提交 → Pull 快进 → 本仓库 Commit 后 Push；无上游的首次 Push 设置 upstream；错误所有这些步骤后 UI 用一次 refresh 得到新快照（测试断言刷新次数，不在每个服务方法内改信号）。

- [ ] **步骤 2：运行验收服务测试**

运行：`go test -run TestM1FlowThroughServices -v ./...`

预期：通过则继续视图测试；如果失败先按 `systematic-debugging` 修根因，不降低断言。

- [ ] **步骤 3：写无窗口 UI 旅程与视图状态测试**

用 `ui.NewTester` + `TesterOptions` 的亮/暗主题分别建视图；测试中注入 `gitRunner`/service/真实临时仓库的可控 fake open，等待 `tt.Frame()`/`tt.Advance` 来排空 `c.Post`、异步完成和 150 ms 忙碌计时。不要 `time.Sleep`。至少写这些用例：

- `TestViewWelcomeOpenFlow`：从 welcome 点击最近仓库（或输入 fixture path）→ 主布局出现 → 默认按变更选 working → 再选 history；切换仓库后旧分支选择不残留。
- `TestViewWorkcopyFlow`：点击 unstaged 文件行显示 diff → 勾选行触发写 → 等待后列表分组换键、选中清空 → 填提交信息时有 staged 后按钮启用（空信息仍禁用）→ 提交成功清空草稿与 amend → Message 出现。
- `TestViewHistoryFlow`：切换分支/远程/标签源、过滤、选中提交、变更文件、diff 布局切换、选中另一个提交后的 stale-while-revalidate、过期 fetch 不覆盖当前；空列表/错误/重试。
- `TestViewBusyAndCancel`：慢 fake 写 149 ms 前后 spinner/按钮状态、网络取消只发一次、错误 Modal 可关闭/复制、取消不弹 Modal、所有写结束刷新一次；期间刷新/只读可操作。
- `TestViewFallsBackAfterRefresh`：删除选中的分支/提交/文件后，选中按第 12 条回落；同一文件换暂存 key 时工作区选中清空，不自动选别的。
- 每个测试结尾用 `tt.Untracked()`、`tt.StaticEffects()` 断言为空；必要时 `tt.Advance` 清动画，`tt.Animating()` 不因静止界面误报。视图测试通过 `ui.NewTesterWith` 的亮/暗设置覆盖两主题，浅色用 `ant.Light`，深色 `ant.Dark`，不用 OS 真实外观。

把截图从测试的 `tt.Image()` 保存到 `docs/acceptance/m1/`（由测试用 `image/png` 编码，不手工改图片）。截图必须能辨别欢迎、工作区、历史的真实内容，含紧凑密度；后续 UI 改动重新生成，不把文字/色块当截图。

- [ ] **步骤 4：运行 C4 验收并审查资源**

```sh
go test -run 'TestM1FlowThroughServices|TestView' -v ./...
go test ./...
go tool mygo vet .
CGO_ENABLED=0 go test ./...
```

预期：全部 PASS。再在 Windows 真机运行 `go tool mygo dev`，手动完成一次实际流程并检查：无 >100 ms 的主线程阻塞、窗口可拖动/滚动、浅暗和紧凑布局、20 MB 二进制不崩；把发现的问题转成失败测试再修。没有真机窗口时明确记录未做的真机项，不能声称已经验收。

- [ ] **步骤 5：Commit**

```sh
git add docs/acceptance/m1 ui_*_test.go app_test.go main_test.go testrepo_test.go
git commit -m "test(m1): cover the daily Git journey and visual states"
```

---

## 7. 阶段 E：基线、文档与最终验收（检查点 C5）

### 任务 22：可复现基准、性能记录与上游 Issue 草稿

**文件：**
- 创建：`bench_test.go`、`tools/benchrepo/main.go`、`docs/upstream/mygo-system-theme.md`
- 修改：`docs/performance.md` §6、`docs/roadmap.md`、`README.md`（当前状态只改已经完成的事实）、`CHANGELOG.md`

- [ ] **步骤 1：写模型基准与视图节点断言**

在 `bench_test.go` 写三个确定性基准（用固定随机种子，不读取仓库外数据）：

```go
func BenchmarkParseStatus10k(b *testing.B)       // 10k 条含 1/2/?/u 的合法 porcelain v2 输出
func BenchmarkLayoutGraph10k(b *testing.B)      // 10k 提交、分支/合并且 <10 列
func BenchmarkFilter10kCommits(b *testing.B)    // 10k Subject/Body/Author 与查询
```

每次循环都调用纯函数，`b.ReportAllocs()`，结果包含 ns/op 与 B/op；不要只测空缓存。另在 `ui_workcopy_test.go`/`ui_history_test.go` 加节点预算测试：用 `ui.NewTester`，记录 `tt.Stats().Made` 后改一个选中项并 `tt.Frame()`，断言没有整张列表重建（只允许选中行/绑定影响范围内的计数），用实际 counts 写进断言，不用时间阈值。大列表滚动用 `tt.Scroll` 后再断言只构建可见行；这些断言防止“看起来快”的回退。

运行并记录真实输出：

```sh
go test -run '^$' -bench 'Benchmark(ParseStatus10k|LayoutGraph10k|Filter10kCommits)$' -benchmem ./...
go test -run 'TestSelectionDoesNotRebuildRows|TestLargeListVirtualization' -v ./...
```

预期：基准可运行、结果稳定；若某条性能回退到文档预算之外，先优化（减少分配/复制、避免 O(N²)、别改测试跳过），再进入下一步。

- [ ] **步骤 2：实现可复现的真实仓库夹具**

创建 `tools/benchrepo/main.go`（独立 package，不导入 `ui`），参数固定为：

```text
go run ./tools/benchrepo -dir <new-empty-dir> -commits 10000 -branches 300 -files 2000 -binary-mb 20
```

它只写入传入的新目录，已存在非空目录直接拒绝。用 `git init -b main`、本地身份设置与 Git 命令创建：10k 提交（可用 `git fast-import` 生成，之后 `git reset --hard` 得到工作树）、300 个本地分支、约 2,000 个工作区文件变更（含重命名、中文、空格文件名）、一个 20 MB 二进制文件；所有数据确定可重建，不提交生成物。生成后输出 git 版本和仓库大小，用于记录基线环境。不要把这个工具加入生产依赖。

生成空仓库、常规仓库和 10k 提交仓库各一份，分别记录：

- 手工运行 `go tool mygo dev` 后从窗口出现到首帧的计时（用 `MYGO_FRAME_STATS=1` 的帧日志/启动埋点，同一 SSD、同一机器；不伪造数字）；
- `go test -bench` 的解析、图、过滤数据；
- 打开 20 MB 二进制差异时只出现“二进制文件不可预览 · <大小>”的降级文案，内存无明显尖峰；
- 2k 文件变更仓库全选暂存期间可继续滚动/切换；10k 提交滚到底的续载服务计数和主线程帧耗时；
- Windows 真实监听：3 s 内连写 1,000 个文件只刷一次；连续写 30 s 时在 15 s 最大等待处至少刷一次；切换仓库后旧事件不再刷新。macOS/Linux 至少跑一次同样脚本，环境不具备则记录未跑原因，不宣称通过。

把以上实测（日期、机器/OS、Go/Git 版本、仓库大小、结果、是否达标）写入 `docs/performance.md` 的 §6，保留原目标表不改；不达标数字如实写并列出后续修复任务，不先勾选 M1。没有实测的行不得填“约”或估算。

- [ ] **步骤 3：写可直接提交的 MyGo Issue 草稿**

创建 `docs/upstream/mygo-system-theme.md`，标题 `feat(ui): expose system light/dark appearance changes to views`，正文必须包含：

1. 现象/期望：窗口默认可随系统改变 `ui.Theme`，但应用调用 `ant.Apply`（内部 `SetTheme`）后需要知道外观变化并在主线程重建使用构建期 Token 的控件；当前 `ui.WindowHidden/WindowActive` 不提供外观通知，`ant.WithFollowSystem()` 只叠加强调色/高对比/字号，不处理亮暗切换。
2. 最小复现：一个 `ant.Apply(ant.Light())` 后的视图在系统亮暗切换时不重建 Token 控件；给出与 `v1.0.0-beta.14` 一致的最小 Go 片段和期望 API（例如可订阅的 systemDark reader/信号，具体命名由维护者决定）。
3. 版本：MyGo `v1.0.0-beta.14`，ant `v2.0.1-0.20261228133457-27204d15a4ac`，Go 1.27.3，Windows/macOS/Linux 的受影响情况（已实测范围要如实写）。
4. 实际影响：Lithe M1 的“theme: system 启动时读取、运行中实时跟随”只能降级为重启生效；不能轮询绕过，因为性能硬规则禁止无意义唤醒。
5. 临时绕过：D8 的启动时解析并说明 M2 再评估；不复制库实现、不改模块缓存。附版本信息与引用文档链接。

先搜索上游是否有重复 Issue；能提交则提交并把链接写回草稿文件，不能提交则保留“待主代理/用户粘贴提交”的明确说明。不要伪造 Issue 链接。

- [ ] **步骤 4：同步 M1 文档与完成事实**

仅在本任务之前所有验收通过后：把 `docs/roadmap.md` M1 条目每一项勾选，填写实际验证证据（测试名/命令/截图/性能章节）；README 状态改为 M1 完成但不写 M2 功能；CHANGELOG 加 `[Unreleased]` 的 M1 Added/Changed，保留 M0 的 `[0.0.1]`；`docs/development.md` 的命令和依赖版本与代码一致；交互/架构/数据模型中的 D1–D11 已合入，不再与实现冲突。运行：

```sh
# 用编辑器或 ripgrep 按 writing-plans 的“禁止占位符”清单检查本文件
git diff --check
```

预期：计划中无禁用的空泛占位；diff 无空白错误。`docs/roadmap.md` 对未做或未达标项继续留空框，并写明原因，不能因“计划完成”就勾选。

- [ ] **步骤 5：Commit 与推送**

```sh
git add bench_test.go tools/benchrepo docs/performance.md docs/roadmap.md README.md CHANGELOG.md docs/upstream/mygo-system-theme.md
git commit -m "perf(m1): record baselines and document upstream theme limitation"
git push
```

---

### 任务 23：最终独立审核与交付门

**文件：**
- 修改：`docs/superpowers/plans/2026-12-29-m1-everyday-mvp.md`（只在顶层补执行记录，不改任务正文的验收值）
- 若审核后修复：对应实现与测试文件

本任务不是新功能，不能跳过。

- [ ] **步骤 1：从干净工作树做完整验证**

在 `git status --short` 无未提交改动时运行：

```sh
go test ./...
go tool mygo vet .
CGO_ENABLED=0 go test ./...
go test -race ./...
git diff --check
```

预期：全部通过。Linux 仅在安装 GTK3 或 CI 环境运行 `-race`；Windows 上若不可用要记录限制，并确保 CI 的 Linux `-race` 通过。重新跑任务 22 的基准和任务 21 的视图测试，确认数字没有因后续修复回退。检查 `Untracked()`、`StaticEffects()` 的断言在最新测试中仍然存在。

- [ ] **步骤 2：按 AGENTS.md 启动无上下文独立审核**

给一个新子智能体的输入只包含：

1. M1 目标与退出标准（`docs/roadmap.md` M1 段和本计划头部）；
2. 相关文档路径与章节（`docs/architecture.md` §3–§9、`docs/data-model.md`、`docs/interactions.md`、`docs/performance.md` §3、`docs/development.md` §5/§8，以及本计划）；
3. `git diff`/提交范围/新增文件列表与 `go test`/vet/基准/截图的实际结果；
4. “按严重级别列出 文件:行、原因、建议修法；没有发现也要说明审查范围”的输出要求。

不得传入本会话设计权衡、实现者辩解、“我已经检查过”的结论或前面子代理过程。要求审核者单独检查：UI 线程磁盘/进程零阻塞、信号写边界、取消与代际、队列/并发、读取上限、路径/凭据安全、刷新调度、测试是否覆盖验收而不是只跑通、文档与实现一致、以及 D1–D11 的落地。

- [ ] **步骤 3：逐条核实并闭环**

对审核每条意见按 `AGENTS.md` §3.4 逐一核实：属实就补失败测试→修复→重跑自我审查→重新独立审核；不属实或超出 M1 的，写明依据，不作为修复依据。循环直到确认无阻塞问题。修复不得跳过 TDD 或只删断言。将最终审核意见/处置摘要追加到任务末尾的“执行记录”，并附上所有验证命令的最新结果。

- [ ] **步骤 4：更新最终状态并提交**

确认所有 C1–C5 任务都有勾选证据、未完成项明确列出后：

```sh
git add docs/superpowers/plans/2026-12-29-m1-everyday-mvp.md
git commit -m "docs(m1): record completed verification and review"
git push
```

如果推送失败，不重置提交；最终汇报列出未推送提交和失败原因（网络、权限、冲突等）。交付说明只需包含：完成了哪些 M1 能力、实际运行的验证与任何未达标/未做项、未推送提交（如有）、需用户手动提交的上游 Issue 草稿。

---

## 8. 做完计划后的自检结论

本计划对照 `docs/roadmap.md` M1 的六组条目逐项映射：

1. Git 服务层 → 任务 4–12（执行器、状态/引用/日志/图/差异、写操作）。
2. 应用外壳 → 任务 14–17、20（监听、App 接线、主题/顶栏/侧栏、欢迎页、对话框/快捷键）。
3. 工作区 → 任务 11、18（列表、写操作、提交框、DiffView 降级）。
4. 历史 → 任务 8、9、13、19（日志/详情/图、续载、过滤、右键入口）。
5. 远程操作 → 任务 12、16、20（选择规则、可取消、错误路径）。
6. 质量 → 任务 6–12 的真实 git 测试、任务 13 假时钟、任务 16–21 的视图/流程测试、任务 22–23 的性能、CI、审核。

M2/M3 条目均未混入实现任务；§2 的 D1–D11 已包含需要修改文档的对应任务。所有步骤使用复选框，代码步骤给出目标接口/实现形状，测试步骤给出可运行命令和预期。执行者仍应在每个 PR 中让计划与实际 API 保持同步：发现文档之外的真问题先补失败测试和决策记录，再改代码。

- **规格覆盖：** 逐条对照 roadmap M1 六组条目，已为每项列出任务；第一次对读时补回了只读操作横幅、首次加载骨架/内联错误、`debounceMs=0` 不启动监听三个遗漏，并加上真实 git 的 C1/C2/C3 与视图 C4 证据要求。
- **占位符扫描：** 已按 writing-plans 的禁用占位语清单复查，未把空泛短语或简略的跨任务引用作为交付内容；代码块给的是具体形状或完整调用片段，测试步骤给命令与预期结果必须通过。可变数字（性能实测、时间戳）由执行时命令产生并回填，不预先编造。
- **类型一致性：** 统一 `loadMeta(ctx,g,rr)`、`loadLog(...,repoGen)`、`loadFileDiff(...,cache)`、`detectOps` 错误返回、`startRepoWatcher(...)(ready,stop,err)`、`dialogSpec`、`RepoInfo.CommonDir`、`Meta.Remotes`、`ui.Signal[float32]` 分栏单位、`themeToken` 以及 GitError 新字段；计划中的后续引用均使用这些已固定名称。

---

## 9. 执行记录（2026-12-30 回填）

本计划任务 1–23 的实现已分散落在从 `9657015` 起的多轮提交中；随后另按
`docs/superpowers/plans/2026-12-29-sourcetree-parity.md` 完成任务 6–11。
本节只记录最终验证与未完成项，不改任务正文验收值，也不把未达标项勾成完成。

截至 `eedbc9f`（SourceTree parity 任务 11 修复后）的复核：

- `go test ./... -count=1 -timeout 25m` → PASS，报告耗时 623.452s；
  `go tool mygo vet .` → exit 0；`go test -run '^$' ./...`（CGO_ENABLED=0）→
  exit 0；`gofmt` / `git diff --check` 无输出。
- `CGO_ENABLED=0 go test ./...` 的单进程尝试在 560.112s 结束并出现两项
  时序性失败（`TestPullDialogDefaultsAndRequest`、`TestGitFlowInitStartFinishRealGit`）；
  这两项在 CGO_ENABLED=0 单项复跑均通过。随后把 436 个顶层测试按 30 个
  一组改为新进程分片（避免长跑累积的 Windows 线程资源噪声），15 片中
  13 片通过；失败片中的 `TestCommitRoundTripsMessageAndAmendKeepsAuthor`、
  `TestGitFlowInitStartFinishRealGit` 的 stderr 是 `runtime error R6016 -
  not enough space for thread data`，两项在 CGO_ENABLED=0 下单独复跑分别
  PASS 4.20s / 20.08s。保留此环境限制，不声称取得了单进程干净全绿。
- `go test -race` 在 Windows 本机使用 PATH 首位的 FreePascal 旧 gcc 时构建
  失败（`runtime/cgo ... stddef.h: Invalid argument`）；后续在 §9.1 改用
  Scoop 的现代 MinGW gcc 16.2 后通过了本地完整 race 套件。`.github/workflows/ci.yml`
  在 Ubuntu 安装 `libgtk-3-dev` 后运行 `go test -race ./...`；当时还没核对
  CI 的实际运行结果，后续发现并修复了跨平台失败，见 §9.1。
- 2026-12-30 重新生成 10k 仓库的逐命令 profiling 已追加到
  `docs/performance.md` §6.6：同一机器上五个只读 git 子命令串行
  `loadMeta` 约 0.80–1.40s、`loadLog400` 约 0.24–0.38s，单进程启动是主因；
  四个独立读并发也只能省约 25–45%（455–682ms），仍无法达到
  loadMeta ≤100ms 预算。未实施并发化/缓存等高风险优化，性能继续如实
  标为**未达标**。
- 真机：2026-12-30 已通过 CUA 完成局部走查（文件状态→diff→暂存→提交
  `6647187`→History 详情→Search 2 条→创建分支 `feature/cua-smoke`）并保留
  5 张真实窗口图；合并/冲突/继续、stash/tag/reset、hunk 丢弃及
  `docs/performance.md` §6.2 的滚动帧/冷启动/空闲 CPU 等完整人工清单仍未
  验证，详见 `docs/acceptance/parity/README.md` 与
  `docs/acceptance/m1/manual-status.md`。
- 独立审核：任务 7–11 各有未参与实现的审核员逐轮复核并修复；任务 11 最终
  复核关闭了 History 泳道/Search 单行渲染、busy 测试有效性、性能文档数字
  与截图确定性等问题，未发现阻断项。真实未达标/未做项继续披露，不据此
  勾选 `docs/performance.md` §6.2、roadmap 或本计划的未满足验收项。

### 9.1 跨平台 CI 修复与验证（2026-12-30 续）

随后通过 GitHub Actions 公开 API 核对发现：从早期起所有提交的 CI 都是
failure，并非“仅未跑 CI”。通过给 workflow 添加保存测试日志/失败行
annotations 的诊断（`e631658`、`06d67e3`）后，定位并修复了以下真实可移植性
问题：

- 提交 `f39d746`：`remoteURLError` 在 Linux 不把 `C:\…` 盘符路径判为绝对
  本地 URL（改用与宿主 OS 无关的 drive-path 识别）；`gitRunner.run` 未把
  Unix 直接执行的 `ENOENT` 归为 `ErrGitMissing`（补 `errors.Is(os.ErrNotExist)`）；
  旧 `Pull` 与普通 `PullWithOptions` 依赖用户全局 `pull.rebase` 决定策略
  （显式加 `--no-rebase`，并验证空全局 config 下 Pull conflict/fast-forward 仍通过）。
- 提交 `9fe8c52`：GitHub Windows runner 默认 `core.autocrlf=true` 未在本机
  暴露；测试仓库 fixture 统一在本地设 `core.autocrlf=false`。macOS 的
  `/var`→`/private/var` 与 Windows 短/长路径别名用 `os.SameFile`
  比较，不改生产路径语义。CI 另加 race step 的日志/annotations。
- 提交 `ba0c2b9`：本地现代 gcc 的 `go test -race ./...` 暴露 4 个测试级竞态：
  `TestAppOpenBusyRejectsSecondAttempt` 的普通 bool 计数改为 atomic；
  `TestRepoTabCloseStopsWatcherAndBusyOwnerIsProtected` 改用 `testPostQueue`
  让 post 在测试 UI 线程执行（对齐生产 `Context.Post` 假设）；把 read-only
  HEAD-message 全局 hook 改为 per-app `a.hooks.headMessage`，失败读取测试用
  独立 fixture，消除 cleanup 与后台读的竞争。

修复后的最终 CI run **#22**（`head_sha=06d67e3`，`conclusion=success`）三个
matrix job 全部 success：Ubuntu 通过 `go test ./...`、vet、
`CGO_ENABLED=0 go test ./...`、`go test -race ./...`；Windows 通过普通
测试、vet、CGO=0 全测；macOS 通过普通测试、vet、CGO=0 全测。公开 run：
`https://github.com/lishuangquan1987/lithe/actions/runs/52645736807`。
同日在本机用 Scoop MinGW gcc 16.2（`CC=...mingw-winlibs.../gcc.exe`）复跑
`go test -json -race -count=1 -timeout 30m ./...` → **PASS，ok 816.470s**。
随后本机普通 `go test ./... -count=1 -timeout 25m` 在 664.991s 的末尾有
两项被 `runtime error R6016 - not enough space for thread data` 噪声污染
（`TestPushUniqueRemoteWithoutOrigin`、`TestGitFlowDialogInitAndFlows`），
两项单独复跑均 PASS（17.750s）；同一提交的三平台 CI run #22 全绿是本轮
最干净的整包证据。旧 §9 中所述 `CGO_ENABLED=0` 分片/单项证据仍保留。
以上是 2026-12-30 新取得的平台验证证据；性能仍未达标、§6.2 完整真机人工
项目仍未全部完成，故不据此把整个 M1 目标标为已完成。

### 9.2 后续真机发现与 CI 时序 flake（2026-12-30 续）

- 第三次局部 CUA 走查（重置所有、真实 merge 冲突/继续/中止）发现：Git 2.52
  的 merge 冲突说明在 stdout，原执行器只看 stderr 导致内联错误只有
  `git merge failed (exit 1)`；修复提交 `73faa6d` 经两轮无上下文独立审核
  （修正 stdout 文件名误分类与双流诊断超 64 KiB 两项阻断）后关闭，验收文档
  在 `26ce263`。第三轮 13 张真实窗口图及仍未覆盖项见
  `docs/acceptance/parity/README.md` 与 `docs/acceptance/m1/manual-status.md`；
  §6.2、任务 11 的步骤 1/4 仍未完成。
- run23（`ce0496b`）macOS job 最终 `cancelled`；run24（`ad24f9b`，仅文档差异）
  Ubuntu 失败于 remote 管理 test：成功 toast 先满足 `HasText("backup")` 而
  异步远端列表尚未出现“删除远端 backup”按钮；`e0b54c9` 改等这个真实可见
  按钮，run26 三平台 success。run25（`26ce263`）Windows 失败于
  `TestStashSelectionLoadsDetailAndDiff`：点击 `new.go` 后仍看到旧 `main.go`
  的 “Old text”并把晚到 `main.go` 请求当最后一条；`cfab76b` 让 fake diff
  内容按路径区分、等 `Old text` 字段实际显示 `new.go` 内容并只记录
  `new.go` 请求。该 test-only 修复经独立审核；run26（`e0b54c9`）三平台全
  success 是此前全部产品代码改动的干净整包证据，run27（`cfab76b`）的
  Ubuntu（含 race）与 Windows 已 success，macOS job 当时仍 queued。

### 9.3 `loadMeta` 只读并发优化（2026-12-30 续测）

在 §6.7 的 10k 仓库上做了有限优化：`loadMeta` 四个独立只读命令
（status/for-each-ref/stash list/remote）并发（全局 4 槽不变），正常分支
复用当前 ref 的 ShortOID 并校验 status 完整 OID 前缀，分离 HEAD/不一致才
回退 `rev-parse`。同仓库、同机、热缓存对照：基线 `bc23c03` 的
`BenchmarkLoadMetaReal` 为 1.132–1.358 s/op，优化后 6 次 3x 结果为
535–739 ms/op（中位约 1.196→0.549 s，约 -54%），allocs 约 -11%；
`loadLog400` 未改，仍 300–685 ms。**仍未达到 100 ms 预算**，§6.2 复选框、
任务 11 步骤 1/4 继续保持未完成；本轮没有用单次数字掩盖差距。

### 9.4 等待稳定性续修（2026-12-30 续）

- run28（`bc23c03`）Ubuntu/Windows success，macOS 的 CGO_ENABLED=0 测试失败于
  `TestHistoryDialogTagSubmitAndValidation`：tag 对话框的异步 commit probe
  尚未返回、“添加标签”仍 disabled 时测试就点击，之后只等 toast 不再重试。
  `ab65b53` 在轻量/附注/失败三个分支点击前都等待该按钮 enabled（不放宽断言）。
- 本地在 `79f95b5` 上跑全量 `go test ./...` 时唯一失败
  `TestCloneDialogRealLocalBareSuccessAddsTabAndRecent`（`waitDialogUntil` 的
  120000 次紧凑 Frame 约 16.57s 耗尽；输出已到 done.，单独复跑 7.01s PASS）；
  `ab65b53` 将该 helper 改为 60s 墙钟预算并每轮 `time.Sleep(2ms)` 让出调度。
- 两处均 test-only、经独立审核；重跑全量 `go test ./...` → PASS 633.625s，
  0 fail；目标定向 tag 测试 `-count=20` PASS、真实 clone 测试 `-count=2`
  PASS。`79f95b5`（性能）与 `ab65b53`（测试稳定性）均已 push。

### 9.5 Run29 全绿与 run30 macOS 远程写 hook 等待（2026-12-30 续）

- run29（`ab65b53`）三平台全部 success（含 macOS 的 CGO_ENABLED=0）。
  run30（`ef24d44`，仅文档差异）Ubuntu/Windows success，macOS 的
  CGO_ENABLED=0 在 `TestFetchDialogDefaultsOptionsAndSubmit` 0.02 s 失败：
  `fetch write hook was not called`。原因是点击“确定”后立刻对 fetch hook
  channel 做带 `default` 的 `select`；`runWrite` 的异步 goroutine 尚未运行
  就被判失败，属于 test-only 调度 race（不是产品缺陷）。
- `0399bfa` 新增泛型 test helper `waitRemoteCall`（用现成 60 s 墙钟
  `waitDialogUntil` 轮询 channel），替换 pull/push/all-tags/force/fetch 提交
  与 fetch 取消释放共 6 处立即读；保留 4 个“取消/未确认不得写入”的负断言
  及全部请求/选项/context 断言。只改 `ui_dialog_remote_test.go`；独立审核
  无阻断。定向 4 测试 `-count=50` PASS 11.944 s；Scoop MinGW gcc 16.2 下
  `-race -count=3` PASS 8.411 s；`go tool mygo vet .` exit 0。
- 在 `ef24d44` 重建当前 `Lithe.exe` 后尝试补真机“重置到该提交…”三模式：
  可用无障碍方式选中 B 提交，但窗口右键无菜单、系统右键审批超时未发送、
  `Shift+F10` 也无菜单，顶栏菜单无重置入口。该真机项仍未完成，详见
  `docs/acceptance/m1/manual-status.md` 末节；未勾 §6.2/任务 11。
- 另测 `for-each-ref` 去 `upstream:track`（约省 122 ms）与 status
  `--no-ahead-behind`（约省 12–24 ms），因会静默移除
  `Ref.Ahead/Behind` 或 `Branch.Ahead/Behind` 契约字段而未采用，记录于
  `docs/performance.md` §6.7 与 CHANGELOG。性能仍未达标，§6.2 不勾。
- 文档修改经同一独立审核者只读复核“无问题”。修复后首跑完整
  `go test ./...` 退出 1（1051.663 s）：`TestCheckoutRemoteUsesDWIM` 的
  git 输出出现 Windows `runtime error R6016 - not enough space for thread
  data`，`TestStashSidebarApplyConflictKeepsStashAndDropWorks` 的
  `git stash list` 子进程异常退出（日志未带 R6016 文本）；这两项隔离
  `-count=3` PASS 78.468 s。重跑完整 `go test ./...` PASS 832.521 s、
  0 fail；新 CI run31（`4014139`，含 `0399bfa`）Windows/Ubuntu/macOS 三平台
  全部 success。首跑失败保留在此，不隐去或说成通过。

### 9.6 `for-each-ref` 条件字段实验与真实 upstream 回归（2026-12-30 续）

- 在 round15 10k 仓库上测字段成本：无关并发测试结束后 5 轮交替采样的
  中位为 startup 163 ms、仅 refname 296 ms、仅加 committerdate 326 ms、
  完整当前格式 668 ms、无 track 567 ms、`show-ref --head` 328 ms。
  未据此宣称达标，§6.7 的 535–739 ms 仍未达标。
- 两种保留所有字段的 `for-each-ref` 条件格式输出均与完整格式一致（无上游
  10k 仓库与 ahead/gone 小仓库 0 差异），但都未采用：仅条件 track 的
  ABBA 中位 480→464 ms（约 3%），detached `e043264` 与改动后交替跑
  `BenchmarkLoadMetaReal` 为旧 749/811 ms、新 699/866 ms，均值无差；
  用 `%(upstream)` 条件跳过 short/track 反而 413→541 ms。`refsFormat`
  已回退原样，实验数字见 `docs/performance.md` §6.8。
- 保留 `TestLoadMetaRefsKeepRealUpstreamTrack`（真实 main ahead1/behind1、
  behind behind1、gone 远端已删但 Upstream 仍在且计数 0、plain 无上游且
  计数 0）作为契约回归。回退后一次组合测试
  中旧 `TestLoadMetaSortsRefsAndStashes` 的 branch 断言曾失败一次；已给
  该断言增加 `head` 与 `rev-parse-short` 诊断，随后旧测试单跑 `-count=6`
  PASS 39.206 s、新增测试通过、二测试共同 `-count=2` PASS 38.087 s，
  未能复现，保留诊断以便下次。生产代码无改动；未勾 §6.2/任务 11。

### 9.7 第四次 CUA 局部真机走查：Push 拒绝、Pull 冲突与成功 Push（2026-12-30 续）

- 在已推送 `70f7de8` 重建 `Lithe.exe`（33.2 s，18.5 MB）并用 CUA 打开真实
  窗口（1066×693）；自建配置目录与临时仓库 `lithe-cua-conflict16-20261230`
  中 local `9e22901` / origin/main `b240ce2` 在同一文件同处改动（共同父
  `f6757e4`），状态 `[ahead 1, behind 1]`。本轮新增 7 张 `real-cua4-*.png`，
  界面写操作经工具栏按钮/无障碍 Invoke 完成，未用系统输入；结果另用 git
  CLI 核对。
- **Push 非快进拒绝**：Push 默认 origin/main；提交后弹窗“推送失败”+
  “推送被拒绝：远程有本地没有的提交”+“先拉取（Pull）再推送；需要覆盖时
  M2 提供强制推送（with-lease）”，详情含
  `! [rejected] main -> main (non-fast-forward)`；关掉弹窗后底层对话框内联
  同一红字；取消后 CLI 核对本地/远端 HEAD 仍为 `9e22901`/`b240ce2`，未发生
  推送。
- **Pull 冲突/继续/中止**：Pull 默认 origin→main→main；提交后对话框内联
  “操作产生了未合并的冲突”、toast “已产生冲突，请解决后提交或中止”；关闭
  后横幅“合并进行中…”，继续禁用并提示“请先解决并暂存冲突文件”，中止可用，
  CLI 见 `MERGE_HEAD=b240ce2`/`UU shared.txt`/stage1-3/冲突标记。git CLI 写
  `resolved pull line` 并暂存后“继续”启用，点击出现“已继续操作”；HEAD
  `a4cb852` 双父 `9e22901 b240ce2`、status `[ahead 2]`、未合并项 0。随后 UI
  Push 成功 toast “已推送 origin”，远端 main 与 `git ls-remote` 都到
  `a4cb852`，本地 clean 且 `## main...origin/main`。仅在临时仓库恢复 refs
  到 `9e22901`/`b240ce2` 再次 Pull 冲突后点“中止”，出现“已中止操作”、横幅
  消失，CLI HEAD 回 `9e22901`、无 `MERGE_HEAD`、未合并项 0、文件回 local
  内容。冲突文件仍由 git CLI 解决/暂存，不是内置冲突编辑器。
- 上述证据与边界同步到 `docs/acceptance/parity/README.md`、
  `docs/acceptance/m1/manual-status.md` 与 CHANGELOG。Git Flow 已由 §9.8
  补齐；仍未完成：重置到该提交三模式、强制推送 with-lease、远程分支/标签删除、远端管理写，
  以及 §6.2 真机清单（滚动帧、冷启动、空闲 CPU、20 MB 二进制、断网、2k 文件/
  监听风暴、跨平台监听、启动亮暗）；§6.2、任务 11 步骤 1/4 与 M1 退出标准
  保持未完成。本轮未改生产代码；结束已关闭窗口并清理自建配置、仓库和临时
  数据，仅保留 7 张截图与文档。

### 9.8 第五次 CUA 局部真机走查：Git Flow 全流程（2026-12-30 续）

- 沿用上一轮基于 `70f7de8` 构建的 `Lithe.exe`（生产代码与 `51deb60` 相同），
  新建独立配置目录与临时仓库 `lithe-cua-gitflow17-20261230`（仅 master 与
  初始提交 `3a5753e`，无 remote）；用 CUA 打开真实窗口 1066×693，新增 7 张
  `real-cua5-gitflow-*.png`，操作经窗口级无障碍（SelectionItem.Select/
  Value.SetValue/后台 click），未用系统输入；结果用 git CLI 核对。
- **初始化**：UI 默认识别 master、develop 分支名与 feature/、release/、hotfix/ 前缀；把版本
  标签前缀设为 v 后点击“初始化 Git Flow”，UI 显示“Git Flow 已初始化”和
  摘要。CLI：HEAD=develop，master=develop=`3a5753e`，写入
  gitflow.branch.master/develop、三个前缀、gitflow.prefix.versiontag=v。
- **Feature**：后缀 login 基于 develop 起 `feature/login`；git CLI 写
  feature.txt 提交 `05049d7` 后点完成，toast“已完成 Feature 分支
  feature/login”；CLI：develop `4137abf` 双父 `3a5753e 05049d7`，
  feature/login 已删且提交是 develop 祖先。
- **Release**：后缀 1.0 基于 master 起 `release/1.0`；git CLI 写
  release.txt 提交 `0289b10` 后完成，toast“已完成 Release 分支 release/1.0”；
  CLI：develop `56874ea`，master `e7ce7f5` 双父 `3a5753e 0289b10`，tag
  `v1.0`→`e7ce7f5`，release/1.0 删除，master/develop 均含 `0289b10`。
- **Hotfix**：后缀 1.0.1 基于 master `e7ce7f5` 起 `hotfix/1.0.1`；git CLI
  写 hotfix.txt 提交 `007eab6` 后完成，toast“已完成 Hotfix 分支
  hotfix/1.0.1”；CLI：develop `e8dd6c7`，master `aedd56e` 双父
  `e7ce7f5 007eab6`，tag `v1.0.1`→`aedd56e`，hotfix/1.0.1 删除，
  master/develop 均含 `007eab6`，status 为空；刷新后侧栏显示 v1.0/v1.0.1。
  Release/Hotfix 的完成 toast 截图是刷新前即时画面（侧栏旧态），最终状态以
  刷新后的 `real-cua5-gitflow-final.png` 与 git CLI 为准。
- 提交文件由 git CLI 完成，Lithe 负责初始化、起分支、合并与打标签，非内置
  编辑器。证据与边界同步到 `docs/acceptance/parity/README.md`、
  `docs/acceptance/m1/manual-status.md` 与 CHANGELOG。仍缺：重置到该提交
  三模式、远程分支/标签删除、远端管理写及 §6.2 真机
  清单；§6.2、任务 11 步骤 1/4 与 M1 退出标准仍未完成。未改生产代码；结束
  已关闭窗口并清理自建配置、仓库与临时数据，仅保留 7 张截图和文档。

### 9.9 第六次 CUA 局部真机走查：Force with-lease 与 stale 文案修复（2026-12-30 续）

- 在 `70f7de8` 构建（当时生产代码与 `51deb60` 相同）上新建独立配置目录与
  临时仓库 `lithe-cua-forcepush18-20261230`：local main `a0289f0`、另一
  clone 推送的 origin/main `0adfd94`、共同父 `a8af4c0`，`[ahead 1, behind 1]`。
  新增 6 张 `real-cua6-*.png`；窗口级无障碍 Toggle/Invoke/后台 click，无系统
  输入，结果用 git CLI 核对。
- **Force 成功**：Push 默认 origin/main，勾选 Force 后显示仅用
  `--force-with-lease`、绝不裸 `--force`、仅远端仍与已知值一致时覆盖且需
  二次确认的警告（`real-cua6-force-ready.png`）；点推送只弹“确认强制推送”
  （`real-cua6-force-confirm.png`），确认前 CLI 远端仍 `0adfd94`。确认后 toast
  “已推送 origin”（`real-cua6-force-success.png`）；CLI 远端 main 与本地
  origin/main 均 `a0289f0`，旧 `0adfd94` 不再是新 main 祖先（merge-base
  exit1）。成功截图来自修复前构建；后续只改错误文案并在重建后复验 stale。
- **stale 拒绝与文案 bug**：另一 clone 把远端推进到 `1c2f703` 而本地未 fetch
  （origin/main 仍 `a0289f0`；本地 `git cat-file -e` 该对象 exit128）。再次
  Force+二次确认被 Git `! [rejected] main -> main (stale info)` 拒绝，远端仍
  `1c2f703`。旧 UI 却提示“推送被拒绝：远程有本地没有的提交”和“需要覆盖时
  M2 提供强制推送（with-lease）”，与已勾选 Force 的事实矛盾
  （`real-cua6-stale-error-before-fix.png`）。
- **修复与复验**：`ui_text.go` 普通 non-FF next 改为“先拉取（Pull）并检查远端
  更新后再推送；确认覆盖时可在推送对话框使用 `--force-with-lease`（需二次确认）”，
  并在 `GitError.Stderr` 含 `stale info` 时输出 Summary “强制推送被拒绝：远端
  已更新，--force-with-lease 租约已过期”与 next “先获取（Fetch）或拉取（Pull）
  远端最新状态，确认要覆盖的提交后再重新强制推送”。`TestExplainGitErrorAllKinds`
  新增普通/stale 用例（红→绿，全 ExplainGitError 测试 PASS 1.149s）。重建
  （34.8s，18.5MB）后相同 stale 状态真实复验：弹窗与取消后内联都显示新文案
  （`real-cua6-stale-error-fixed.png`、`real-cua6-stale-inline-fixed.png`），
  raw 仍含 `(stale info)`；CLI 确认远端仍 `1c2f703`、本地仍 `a0289f0`，未覆盖。
  `docs/data-model.md` 的错误表已同步。
- **仍缺**：History 右键重置到提交三模式、远程分支/标签删除、远端管理写及
  §6.2 真机清单（滚动帧、冷启动、空闲 CPU、20 MB 二进制、断网、2k 文件/
  监听风暴、跨平台监听、启动亮暗）。Force with-lease 已覆盖；§6.2、任务 11
  步骤 1/4 与 M1 退出标准仍未完成。已关闭窗口、无 Lithe 进程，清理临时配置
  与仓库，保留 6 张截图与文档。
- 验证：`TestExplainGitError*` + `TestClassifyGitError` 同跑 PASS 1.529 s；
  定向全量开启于 ui_text 修复后，`go test ./...` PASS 708.430 s、0 fail；
  `go tool mygo vet .` exit0、gofmt/diff check 干净。完整跑之后新增的 gitx
  stale 分类行仅测试断言，已由上述定向同跑覆盖。

### 9.10 CI run35 测试 fixture 数据竞争修复（2026-12-30 续）

- **CI 失败**：run35（`8326c4d`）Windows、macOS success，Ubuntu `test
  (ubuntu-latest, true)` 的 `go test -race ./...` failure。annotation 只保留
  截断片段（匿名 job logs API 403、workflow 无 artifact）：`WARNING: DATA
  RACE`，Read 在 `newWCFixture.func3()` / `ui_workcopy_test.go:494`
  （`f.patchReqs = append(f.patchReqs, req)`），经
  `(*app).newDiffPatchAsync.func2()` 调用。run36（`6bc43b3`）三平台 success。
- **根因与复现**：Scoop MinGW gcc 16.2 下本地
  `go test -race -run '^TestWorkcopySectionButtonsFollowSelectionGroup$' -count=30 .`
  稳定复现（12.598 s FAIL），完整栈为两个 `newFileDiffAsync` goroutine 在
  `newWCFixture.func2()` 的 `f.diffReqs = append(...)`（当时 line487）并发
  读/写；`patchReqs`（line494）是同类缺陷。测试快速点选 new.go→main.go、
  点击后立即 refresh 时，旧/新异步 diff/patch 加载可以重叠；`wcFixture`
  测试钩子在异步 goroutine 无锁 append 断言用 slice，测试 goroutine 又无锁
  读 len/元素。仅测试 fixture 竞态，非产品代码竞争。
- **修复（`2deeba8`）**：`wcFixture` 增加 `reqsMu sync.Mutex`；`loadFileDiff` /
  `loadDiffPatch` 钩子在锁内 append 并在同一临界区捕获 loader 后解锁调用；
  新增 `diffRequests()`/`patchRequests()` 在锁内返回切片副本，替换
  `ui_workcopy_test.go` 与 `ui_diff_test.go` 的全部读点；新增
  `setPatchLoader` 把 `ui_diff_test.go` 三处 `loadPatch` 赋值留锁内。新增
  `TestWCFixtureRecordsConcurrentDiffLoads`（8 goroutine × 25 次并发调用两个
  钩子，断言各记录 200 条）。
- **验证**：加固前新增回归 `-race` 立即 DATA RACE（`ui_workcopy_test.go:488`），修复后
  `-race -count=3` PASS 2.944 s；原复现用例 `-race -count=50` PASS
  6.204 s；24 个 fixture 测试 `-race` PASS 12.964 s。独立审核指出的 loader
  读/写窄窗口加固后：24 个 fixture 测试 `-race -count=1` PASS 30.382 s、
  stale 用例 `-race -count=20` PASS 8.170 s；`go tool mygo vet .` exit0，
  gofmt/diff check 干净；两轮独立审核无阻断。最终单独 `go test ./...` PASS
  1502.525 s、0 fail。
- **环境噪声与边界**：一次与全量 `go test -race .` 并发的标准全量（加固前
  版本）PASS 1452.347 s；并发全量 race 日志 0 DATA RACE，但并发期间 Windows
  出现 `runtime error R6016 - not enough space for thread data` 与 git
  `exit status 0xe06d7363`（与两套全量同时运行强相关，未单独做因果实验），污染 2 条无关测试；终止并发后两条隔离 `-race`
  均 PASS 16.808 s，全量 race 未作为完整通过。CI run37（`2deeba8`）
  Ubuntu（含 race）与 Windows success，但 macOS job 自 09:29:18 排队到
  09:44:20 被 GitHub cancelled（annotations：hosted runner 多次尝试未获、
  capacity constraints），run 整体 failure 非测试失败。随后 run38
  （`e79408e`，含同一代码的文档提交）三平台 completed success（Ubuntu
  含 race）。本次仅改两个测试文件；§6.2、任务 11 步骤 1/4 与 M1 退出标准
  仍未完成。

### 9.11 `loadLog` 成本探测与第七次 CUA 局部证据（2026-12-30 续）

- 在重新生成的同规格 10k 仓库 `lithe-bench-10k-round19-perf` 上复测当前
  基线：`BenchmarkLoadMetaReal` 942,060,567 ns/op（2,219,402 B/op、
  8,672 allocs/op），`BenchmarkLoadLog400Real` 561,494,100 ns/op
  （936,365 B/op、5,978 allocs/op）；仍超 100/150 ms 预算，未改生产代码。
- 原始 git 子命令用 PowerShell `Stopwatch` 测量（含调用开销、仅作方向）：
  `status` 155–220 ms、完整 `for-each-ref` 231–302 ms、`show-ref --head`
  220–476 ms；`git log --date-order -n 400` 291–325 ms，不带 date-order
  248–269 ms，不带装饰 318–392 ms（与带装饰波动重叠，无稳定收益），
  `--date-order -n 1` 180–200 ms 而普通 `-n 1` 126–135 ms，说明额外约
  50 ms 来自 date-order；`rev-list --date-order -n 400` 仅 hash 166–191 ms。
  契约明确要求日期用 `--date-order`、祖先用 `--topo-order`，不能换默认序；
  本轮未采用优化，详见 `docs/performance.md` §6.9。
- 第七次真机局部：在 13:32:44 的 `Lithe.exe`（`go version -m`：
  `vcs.revision=8326c4d`、`vcs.modified=true`；构建早于 96b9d65 提交，
  工作树已含随后提交的 ui_text.go stale 文案修复，二进制含“租约已过期”；
  `96b9d65..HEAD` 无生产差异，非干净 8326c4d 构建）上用隔离
  配置恢复 `lithe-bench-10k-round19-perf`，新增
  `docs/acceptance/parity/real-cua7-binary-20mb.png`（1334×867）。Working
  Copy 显示 2001 文件与 `big.bin`；首次窗口级 click 后选中 `file 0000`，
  随后 UIA `SelectionItem.Select` 选中 `big.bin`，右 pane 显示“二进制文件
  不可预览 · 20.0 MB”（该动作报告 foregroundChanged=true，之后未再发 UI
  交互）。CUA 往返时间不作帧 SLA；只记录 WorkingSet 约 147.7→152.3 MB、
  PrivateMemorySize 约 165.9 MB。
- 空闲 30 s（17:48:38–17:49:08，30.07 s）：`Get-Process` CPU 总时
  28.40625→28.40625 s（delta 0，单核 0%），`Responding=true`，WorkingSet
  152,272,896→152,260,608 B。该窗口 CPU 采样 0% 是局部证据；未单独验证
  “无持续重绘”，整项仍未勾选；未测滚动帧、冷启动、2k 文件全选暂存期间
  切换、断网/取消、监听风暴、跨平台监听、启动亮暗。§6.2 整张仍未勾选，
  任务 11 步骤 1/4 与 M1 退出标准仍未完成。已删除临时配置与仓库、
  无残留 Lithe 进程；详见 `docs/performance.md` §6.10 与 parity README 第七次。

### 9.12 真实时钟 fsnotify 监听风暴验收（2026-12-30 续）

- 新增环境变量门控 `watchreal_test.go`（`LITHE_REAL_WATCH_TEST=1` 才运行；
  默认 skip，不改生产代码）：真实临时仓库 + 生产 `startRepoWatcher`
  （真实 fsnotify）+ `newRefreshScheduler(realSchedulerClock{}, 3s, 15s)`；
  互斥量串行模拟主线程，refresh 后 20 ms `Complete` 模拟刷新完成，不运行
  真实 git/UI；断言新增 refresh 全为 `reasonWatch`。
- Windows 本机：16 并发 writer 在 **1.0855 s** 内写完 1000 个新文件（5 次
  1.0855–1.3023 s），fsnotify 回调 2000 次，watch refresh **1 次**，距最后
  事件 **3.00052 s**；每 500 ms 写同一文件 61 次跨 **30.0085 s**（4 次
  30.0051–30.0085 s），回调 122 次，watch refresh **2 次**，首刷新偏移
  **15.003–15.006 s**、第二次 **30.026–30.506 s**，无 non-watch refresh，
  15 s maxWait 在持续写中生效且无风暴。单线程顺序写 1000 文件需 5.41 s，
  不满足 3 s 前置，所以 Burst 改为 16 并发 writer。
- 默认 `go test -run '^TestRealWatch' -count=1 -timeout 60s` PASS 1.117 s
  （skip）；真实模式与最终文件 `-race`（46.730 s）均 PASS、vet exit0；加入
  后完整 `go test ./...` PASS 793.390 s、0 fail（新测试自动 skip）。
- **Linux WSL2 补测**：Windows Go 1.27.3 以
  `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c` 交叉编译同一最终
  `watchreal_test.go`，在 WSL2 Ubuntu-24.04（kernel 6.6.87.2、
  git 2.43.0）运行（未安装 WSL Go/gcc/GTK）：Burst 52.325 ms 写 1000
  文件、2000 callback、1 refresh、delay 3.000372 s；Continuous 30.0015 s、
  96 callback、2 refresh [15.001 s, 30.023 s]；exit0。Linux callback 少于
  Windows（96 vs 122）但 refresh 语义一致。CI run43（`6f36296`）三平台
  success。
- **仍缺 macOS**（本机无 macOS 环境；跨平台证据覆盖 Windows+Linux）；未测 refresh 后真实
  Git/UI 整条耗时。§6.2 整张仍未勾选，任务 11 步骤 1/4 与 M1 退出
  标准仍未完成；详见 `docs/performance.md` §6.11 与 manual-status。

### 9.13 CI run39 `diffFixture.patchAnswer` 测试数据竞争修复（2026-12-30 续）

- **CI 失败**：run39（`f2bc631`，上一轮只含文档/PNG）Windows success，macOS
  排队后 cancelled，Ubuntu `go test -race ./...` failure。annotations 给出
  `WARNING: DATA RACE` 与 Write at `ui_diff_test.go:520` by
  `TestHunkPanelKeepsScrollOnUnchangedRefresh`；本地完整栈的 Read 在
  `newDiffFixture.func3()` line52 → `(*app).newDiffPatchAsync`。同一有缺陷的
  `ui_diff_test.go` 在 run38 三平台 success、run40 Ubuntu（含 race）+
  Windows success（macOS 再次 runner 容量 cancelled），属偶发调度窗而非必现。
- **复现**：MinGW gcc16.2 下普通 `-race -count=30` 不复现；
  `go test -race -cpu=1 -run '^TestHunkPanelKeepsScrollOnUnchangedRefresh$' -count=200 .`
  复现完整栈：`newDiffFixture` mount 后测试主 goroutine 写 `f.patchAnswer`，
  异步 `loadDiffPatch` 钩子 line52 无锁读该字段（`newDiffPatchAsync`）。
- **修复**：`diffFixture` 加 `patchMu sync.Mutex`；钩子 `patchCalls.Add(1)`
  后锁内捕获 `answer := f.patchAnswer`、解锁后调用；新增 `setPatchAnswer`
  并在 `TestHunkPanelKeepsScrollOnUnchangedRefresh` line520 使用。`f.answer`
  仅 mount 前赋值且无后续写，不扩锁；只改测试文件，未改生产代码。
- **验证**：修复后同 `-race -cpu=1 -count=200` PASS 12.540s、0 DATA RACE；
  ui_diff 12 测试 `-race` PASS 2.020s、`-race -cpu=1 -count=20` PASS
  19.291s、0 race。修复后第一次完整 `go test ./...` 700.150s exit1 仅
  `TestLoadMetaRefsKeepRealUpstreamTrack` 的 `git.exe: Access is denied`
  （无 DATA RACE/R6016），隔离 `-count=3` PASS 32.228s；重试完整
  `go test ./...` PASS 686.985s、0 fail（新 watcher 测试自动 skip）。
  独立审核无阻断；CI run41（`50f259f`，含修复与文档）三平台 completed
  success（Ubuntu 含 race，macOS 本轮未取消）。§6.2、任务 11 步骤 1/4 与
  M1 退出标准仍未完成。

### 9.14 History 快速切换 5 次的过期结果验收（2026-12-30 续）

- `ui_history_test.go` 新增确定性
  `TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`（未改生产代码）：
  6 条合成提交先加载首条，再对 b→c→d→e→f 做 5 次 `selectedCommit.Set` +
  `Frame`。前 4 个 loadCommitDetail 钩子真实挂起且忽略 ctx 取消（旧请求仍在
  飞）；选到 f 并显示详情/`ffffff.txt` 后才放行 4 个旧成功结果。20 帧后
  仍只显示 f 的详情与文件，无旧标题/旧文件；`selectedDetFile=ffffff.txt`；
  之后 loadFileDiff 请求全部 `Hash=f`、`Path=ffffff.txt`。
- 验证：普通 `-count=10` PASS 3.479s；相关 history `-race` PASS 3.464s；
  `go tool mygo vet .` exit0。首次加入该测试后的完整 `go test ./...`
  644.872s exit1 仅 `TestRebaseCherryPickRevertReset` 被 Windows R6016
  污染（无 race），隔离 `-count=3` PASS 25.270s；重试完整 `go test ./...`
  PASS 616.249s、0 fail。该项验证 UI 过期结果保护；§6.2 整张、任务 11 步骤
  1/4 与 M1 退出标准仍未完成。

### 9.15 2k 文件全选暂存期间交互验收与 Windows argv 上限修复（2026-12-30 续）

- **目标**：§6.2“2k 文件变更仓库：全选暂存后台执行期间，界面仍可滚动与
  切换选择”。此前只有 `busyCount.Set(1)` 模拟，小 fixture 未起真实 2k
  Stage。
- **验收**：新增 `ui_workcopy_large_test.go` 的
  `TestLargeWorkcopyStageAllKeepsListInteractive`（仅
  `LITHE_LARGE_STAGE_TEST=1` 运行，默认 skip）：真实临时 repo 写 2000 个
  未跟踪文件，真实 `loadMeta`/`newWCFixture`（真实 `a.svc`），包装
  `workcopyWrite` 但调用生产 `a.runWrite`；先在真实 `Stage` 前用 gate
  保持 busy=1，放行后等进入真实 `Stage`、200 ms 后再在真实执行阶段做一次
  KeyDown。
- **交互结果**：点击“暂存所有”后 busy=1、按钮 disabled；busy 中 `.Scroll`
  3000 行见 `file-0108.txt`（rect Y=156.53，原 `file-0000.txt` Y=132.53
  滚出），`ClickAt` 行左侧选中 `bulk/file-0108.txt`，Focus+KeyDown 移走
  选择；click/滚动/选择后 busy 均 1。放行后 204.4916 ms（日志确认真实
  Stage 中、busy=1）再 KeyDown，选择由 `bulk/file-0109.txt` →
  `bulk/file-0110.txt`（busy after=1）；最终无错误弹窗，`git diff
  --cached --name-only -z` 数到 2000 条，`git diff --name-only -z` 空。
  最终验收单跑 PASS 27.29 s，`-count=2` PASS 34.54 s / 41.32 s（两次重复
  也在约 203.5 / 205.7 ms 记录 busy=1 与 0109→0110）。
- **真实 bug 与修复**：首跑（修复前）点击暂存后弹“暂存失败”：
  `fork/exec D:\Install\Git\bin\git.exe: The filename or extension is too long.`；
  一次 `git add -A -- <2000 paths>` 超过 Windows CreateProcess 32,767
  字符上限。`gitops.go` 增 `pathspecStdin`；`Stage`/`Unstage`/`Discard`
  经 `cleanGitPaths` 后用 stdin NUL pathspec
  （`--pathspec-from-file=- --pathspec-file-nul`；`add -A`、
  `restore --staged`、`rm --cached -q`、`restore --worktree`）。仍一次写
  队列操作/一次 git 进程、`GIT_LITERAL_PATHSPECS=1`；Git 2.30 的
  add/restore/rm 文档均列出该选项；`docs/architecture.md` §5.1/§5.4 与
  performance §3 规则 8 已同步。
- **回归**：新增 `gitops_large_test.go`
  `TestGitLargePathListsUsePathspecStdin`（仅 Windows 运行，其他系统 skip；
  现有小路径测试覆盖共通语义），同一 2000 文件 repo：Stage 18.49 s →
  Unstage 0.20 s → Stage+commit 2.86 s → 改 2000 → Discard 9.27 s，真实
  索引/工作区/抽样结果全 PASS；普通 43.22 s，与既有 5 个 Git 操作测试
  `-race` PASS 63.568 s、0 DATA RACE。WSL2 Ubuntu-24.04（git 2.43.0）
  CGO=0 Linux test binary 跑空仓库 Stage/Unstage、Partial、特殊名（含真实
  `:(top)literal.txt`）与 Discard 全 PASS exit0。`go tool mygo vet .`
  exit0。
- **完整回归与审核**：最终版 `go test ./...` 首轮 658.887 s exit1 仅
  `TestSearchParseCommitPathIndexAndRealPaths` 的 commit hash 被 Windows
  R6016 污染（无 race），隔离 `-count=3` PASS 15.533 s；重试完整
  `go test ./...` PASS 641.699 s、0 fail（新 Windows-only 大路径回归
  PASS 44.31 s；env-gated 验收自动 skip）。独立审核无阻断。
- **边界**：UI Tester 无窗口视图测试，不是真机滚动帧/帧耗时；gate 期交互
  与放行后实际 Stage 中交互均已验证，但 Stage 耗时不当吞吐基准；§6.2
  整张、任务 11 步骤 1/4 与 M1 退出标准仍未完成。CI 备注：run44
  （`c84c851`，History rapid）Ubuntu（含 race）/Windows success，macOS
  job cancelled 的 annotations 为 Runner 未获取（容量），非测试失败。

### 9.16 网络失败 Fetch/Pull/Push 快速返回与 UI 恢复验收（2026-12-30 续）

- **目标**：§6.2“网络断开时 Fetch/Pull/Push：≤ 超时时间内返回，错误详情
  清晰，UI 可继续操作”。
- **测试**：新增默认运行 `ui_network_failure_test.go`
  `TestRemoteNetworkFailureKeepsUiResponsive`（未改生产代码）。真实
  `newTestRepo`，origin URL `http://127.0.0.1:<closed-port>/unreachable.git`
  （刚关闭的临时 listener），真实 remote ref/upstream 配置 + `loadMeta` +
  `dialogFixture`；仅 hook 包装回传 ctx deadline 后转发原 hook，实际走真实
  gitService。三子测试从真实对话框提交 Fetch/Pull/Push。
- **结果**：Windows 真实连接拒绝返回 fetch 2.27–2.51 s、pull 2.63–2.80 s、
  push 2.41–2.51 s；断言 <30 s 且各 hook deadline 距提交约 120 s
  （105–121 s）。错误标题 `获取失败`/`拉取失败`/`推送失败`，Summary
  “网络连接失败，请检查网络与远程地址。”，Next “检查网络与远程地址”，
  Raw 含 URL 与 `fatal: unable to access ... Failed to connect ...` 并实际
  显示。Esc 关闭错误 Modal → 底层对话框行内 Summary → 取消 → busy 清空、
  工具栏“获取”恢复、Cmd+2/1 切换 History/Working Copy 成功。
- **验证**：单跑 PASS 16.24 s；`-count=3` PASS 58.759 s；`-race` PASS
  19.522 s、0 DATA RACE；WSL2 Ubuntu-24.04 CGO=0 交叉 PASS 0.74 s
  （38.3/42.6/27.4 ms）；`go tool mygo vet .` exit0。
- **边界**：loopback 关闭端口 = 真实 git 连接拒绝，不是物理断网或丢包
  黑洞等满 120 s；只验证快速失败、deadline 设置与 UI 恢复，§6.2 整张、
  任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- **完整回归与审核**：首轮 `go test ./...` 629.478 s exit1 仅
  `TestBranchCreateKeepsCurrentBranch` 被 Windows R6016 污染（无 race）；
  隔离 `-count=3` 首次第三次仍复现 R6016，15 s 后重试 PASS 11.829 s；
  重试完整 `go test ./...` PASS 637.355 s、0 fail（本轮网络验收整体 PASS
  17.23 s：fetch 5.78 / pull 5.79 / push 5.66 s）。独立审核无阻断。

### 9.17 150ms 忙碌区阈值、网络取消与操作中视图切换验收（2026-12-30 续）

- **目标**：§6.2“点击写操作 1 帧内出现反馈……网络操作 ≥150 ms 必现顶栏
  任务名与取消按钮；操作期间列表仍可滚动、切换视图，无阻塞式进度弹窗”。
- **测试**：新增默认运行 `ui_busy_acceptance_test.go`
  `TestShellBusyAreaThresholdCancelAndViewSwitch`（未改生产代码）：newShellFixture
  + Tester1080×700 + fake clock，生产 `a.runWrite("fetch",...true)` 网络写
  hook 等 ctx.Done 后再 gate，稳定看到取消中间态。
- **结果**：1 帧后 busyCount1、获取 disabled；149ms 无 busyVisible/任务名/
  取消，150ms 显示“获取中…”+可用取消。busy 中 Cmd+2→History（任务名/取消
  仍在）、Cmd+1→Working Copy 且 busy 仍1。点取消→busyCanceling1/“正在取消…”
  可见→放行 gate 后 busy0、无 error dialog、notice 已取消、busyVisible
  false、文本消失；本地写“提交中…”150ms可见但无取消按钮，放行后清空。
- **验证**：普通 PASS0.05s（包1.163s）；`-count=10` PASS0.527s；`-race`
  PASS2.843s、0 DATA RACE；WSL2 Ubuntu CGO=0 PASS0.24s；vet exit0。边界：
  非真实对话框点击、UI Tester 无窗口视图，§6.2 整张、任务 11 步骤 1/4 与
  M1 退出标准仍未完成。
- **完整回归**：Windows 连续 4 次全量都仅无关测试的 R6016/0xe06d7363
  子进程噪声（新测试每次 PASS0.04–0.06s，无 DATA RACE），分别
  695.924/662.853/672.886/690.505s exit1：仅分别命中 TestRebaseConflictAbortAndSkip
  （隔离-count3 PASS19.903s）、TestLoadDiffPatchUnsupportedRequests（git
  config 0xe06d7363，隔离3/3 PASS）+TestGitFlowInitStartFinishRealGit（该次
  full 输出仅 feature branch not created、未直接显示 R6016；隔离多次其余
  单次 PASS）、TestDiffBinaryAndMissing+TestStashKeepIndexReal（联合
  隔离-count3 PASS43.537s）、TestPushUniqueRemoteWithoutOrigin（隔离-count3
  PASS19.043s）。未取得 clean Windows full；WSL全test binary因缺go（4 helper
  测试需 go build）无 clean 结果。此前同代码（未加本测试）全量 PASS637.355s；
  新测试隔离/race/WSL定向/4轮全量均PASS；CI run47（`5d3181e`）三平台
  completed success（Ubuntu 含 race）。独立审核无阻断。

### 9.18 10k 提交 History 滚动续载与帧耗时验收（2026-12-30 续）

- **目标**：§6.2“10k 提交仓库：滚动到底部触发续载不超过 2 次卡顿（>50 ms
  的主线程任务为 0）”。
- **测试**：新增默认 `ui_history_large_test.go`
  `TestHistoryTenThousandRowsScrollLoadsNextPages`（未改生产代码）：
  benchCommits(10000)+layoutGraph，loadHistory hook 按 limit 返回前缀
  （HasMore limit<10000），真实 History 视图 Tester1280×760 初始400。
- **结果**：滚动到底 logLimit 400→800→1200，hook 收到 800/1200 两次；停住
  后断言 logLimit==1200、channel无额外请求。首次加载后所有 tt.Frame/
  tt.Scroll 调用（18次，Scroll内部Frame整体包时）均计时；Stats.Frames
  只增12（实际布局/绘制帧）。maxFrame 单跑2.0097ms、count10
  0.621–2.387ms、race21.9155ms、WSL5.7045ms，>50ms帧0次（断言slow==0）；
  Stats.Made 599→1441（重复594→1436，增842，断言<5000）。
- **验证**：单跑 PASS0.05s（包1.127s）；-count10 PASS0.590s；-race
  PASS2.896s、0 DATA RACE；WSL2 Ubuntu CGO=0 PASS0.35s；vet exit0。边界：
  合成10k数据、只滚到1200行/两次续载、shellTestMeta还带未提交更改行、
  Tester无窗口墙钟帧；§6.2整张、任务11步骤1/4与M1退出标准仍未完成。
- **完整回归与审核**：首轮 634.768s exit1 仅 TestStashRealOperationsAndDetail
  （stash list 被 R6016 拼接）与 TestGitFlowInitStartFinishRealGit（develop
  was not created at master，该次输出未直接含 R6016）；两项隔离 -count3
  全 PASS78.853s（5.11/19.67/7.02/19.55/7.01/19.96s）。重试完整 PASS684.284s、
  0 fail、0 DATA RACE；本轮 History 测试在 full 中 PASS0.07s。独立审核
  无阻断。

### 9.19 启动浅/深主题渲染与窗口缩放 DiffView 重排验收（2026-12-30 续）

- **目标**：§6.2“启动时应用浅色/深色主题、窗口缩放：无布局抖动，DiffView
  正常重排”。
- **测试**：新增 `ui_resize_theme_test.go` 两项默认测试（未改生产代码）：
  Theme：screenshotShellFixture light/dark；cfg.Theme一致、WORKSPACE rect
  相同(X6 Y108 W248 H22.518)，每8px采样比较RGBA，11880格不同(>100)。
  Resize：80行old/new diff，900×600→700×480，Old/New宽度449.5→349.5、
  文本保留、diff calls=1、Remades Remade=0、Made delta=0；缩回900×600
  宽度449.5、无Remade、无重载、文本保留，Made delta+12仅记录。
- **验证**：单跑 theme0.05s/resize0.01s(包1.207s)；-count10 PASS1.351s；
  -race PASS2.841s 0 DATA RACE；WSL2 Ubuntu CGO=0 theme0.33s/resize0.05s；
  vet exit0。CI 备注：run48(31208a8,10k History) Ubuntu/Windows success，
  macOS cancelled为hosted runner未获取(容量)非测试失败。断言取 Resize 后
  再 Frame 的稳定帧，未测中间帧抖动。边界：Tester无窗口 resize，不是真机
  拖拽帧/DPI缩放/像素级抖动测量；§6.2整张、任务11步骤1/4
  与M1退出标准仍未完成。
- **完整回归与审核**：首轮 702.579s exit1 仅 TestCheckoutBlockedByDirtyWorktree
  （R6016拼进commit hash，无race），隔离 -count3 PASS10.600s；重试完整
  PASS651.541s、0 fail、0 DATA RACE（本轮 theme PASS0.07s、resize PASS0.01s）。
  独立审核无阻断。

### 9.20 第八次 CUA 局部真机走查：远端管理写与分支删除（2026-12-31 续）

- **目标**：继续补任务 11 步骤 4 的“真机与截图”，覆盖此前仍缺的远端管理写
  （添加/移除远端）、未合并本地分支拒绝与强制删除、远端分支删除。
- **构建与隔离**：在干净 HEAD `7a89343` 上 `go tool mygo build`（25.6s；
  `Lithe.exe` 19,347,456 B，`vcs.revision=7a89343…`、`vcs.modified=false`），
  CUA 打开真实 Windows 窗口 1334×867；启动前 `%APPDATA%\lithe` 不存在，
  使用自建临时仓库 `lithe-cua-remote28-20261231`（main `8fd64f4`、未合并
  feature/unmerged-cua `f29dcc1`、标签 v-cua-28、origin 裸库、未配置的
  backup 裸库）。新增 5 张 `real-cua8-*.png`。全程窗口级无障碍动作
  Invoke/SetValue/SelectionItem/Toggle，无系统输入；git CLI 核对。
- **结果**：远端对话框把 origin 列出并有“删除远端 origin”；填 backup 和
  `C:\…\backup.git` 后“添加远端”启用，Invoke 后列表出现 backup+origin、
  toast“已添加远端 backup”，空表单禁用及即时校验“请输入远端名称”仍在。
  移除 backup 后 toast“已移除远端 backup”，列表与 `git remote -v` 只剩
  origin。删除分支页签中选 feature/unmerged-cua 直接删，出现
  “分支 … 尚未合并到当前分支，勾选‘忽略合并状态强行删除’后再试”，CLI
  ref 仍是 `f29dcc1`；勾选强制后 toast“已删除分支 feature/unmerged-cua”、
  对话框关闭，CLI 只剩 main 且 show-ref --verify exit128。再次打开该页签
  选 origin/remote-del-cua 删除，toast“已删除远端分支
  origin/remote-del-cua”，CLI 本地与裸库的 remote-del-cua ref 都消失、
  裸库只剩 main，确认走真实 `git push --delete`。
- **验证与边界**：只使用本地裸库路径，无真实网络/凭据/远端服务；“标签”
  对话框有“删除标签”页签但本轮未操作；History reset-to-commit 三模式及
  §6.2 真机性能清单仍缺。
  截图见 `docs/acceptance/parity/real-cua8-*.png`、过程见
  `docs/acceptance/m1/manual-status.md` 与 parity README 第八次。结束已
  关闭窗口、确认无 Lithe 进程，删除本轮自建配置与临时仓库/裸库。未改生产
  代码；§6.2、任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- **完整回归与审核**：`go test ./...` 前三次 exit1 均为 Windows 子进程
  噪声（无 DATA RACE）：692.491s 仅 TestLoadDiffPatchRejectsSpecialEntries
  （git hash-object exit 0xffffffff）与 TestUnstageWithHead（R6016），联合
  隔离 -count=3 PASS 20.321s；626.982s 仅 TestStashRealOperationsAndDetail
  （R6016），隔离 -count=3 PASS 21.136s；645.226s
  TestDiffBinaryAndMissing/missing_and_expected_deletion（git rev-parse exit
  3765269347=0xe06d7363）、TestPullFastForward 与
  TestRemoteAddRemoveRealGit（后两项 R6016），三项联合隔离 -count=3 PASS
  64.391s。第四次完整 PASS **625.281s**、0 fail、0 DATA RACE。独立审核
  逐图复核无阻断，建议的两处视觉说明已补入；初稿误写“标签删除无 UI 入口”
  在提交前自查纠正为有页签未操作并复核。§6.2 仍未勾。

### 9.21 第九次 CUA 局部真机走查：删除本地标签与从全部远端删除标签（2026-12-31 续）

- **目标**：任务 11 步骤 4 真机缺口中的标签删除：同时验证只删本地与
  “从全部远端删除标签”。
- **构建与隔离**：在干净 HEAD `adf5fb1` 重新 `go tool mygo build`（25.1s；
  `Lithe.exe` 19,347,456 B，mtime 2026-12-31 01:08:00；
  `vcs.revision=adf5fb1…`、`vcs.modified=false`），CUA 打开真实 Windows
  窗口 1334×867；启动前不存在的 `%APPDATA%\lithe` 配置 + 自建仓库
  `lithe-cua-tag29-20261231`。`main 93a99bb`；本地有轻量 `v-local-29` 与
  附注 `v-shared-29=90581c1`；两个裸库 `origin`、`backup` 都只有 main
  与 `v-shared-29`。新增 4 张 `real-cua9-tag-*.png`；窗口级无障碍
  Invoke/SelectionItem/Toggle/ExpandCollapse，无系统输入；git CLI 核对。
- **结果**：工具栏“标签”→“删除标签”，展开 ComboBox“需要移除的标签”
  有默认空项、v-local-29、v-shared-29；未选时按钮 disabled、红字“请选择
  要删除的标签”，复选框未勾、说明“将依次从这些远端删除标签：backup、
  origin”。选 v-local-29 后点删除：toast“已删除标签 v-local-29”，侧栏
  只剩 v-shared-29；CLI 本地 tag 列表仅 v-shared-29、show-ref 无
  v-local-29，两个裸库仍有 v-shared-29 与 main。重开下拉仅 v-shared-29；
  选它并勾“从全部远端删除标签”后删除：toast“已删除标签 v-shared-29”，
  侧栏“没有标签”，History 徽标无 v-shared-29；CLI 本地/两个裸库的所有
  refs/tags 均为空，裸库只剩 main，本地只余 main、backup/main、
  origin/main。截图 real-cua9-tag-local-ready/local-deleted/
  shared-ready/shared-deleted。
- **边界**：远端仅本地裸库路径，无真实网络/凭据；仅验证成功路径，未在
  真机覆盖远端删除失败的内联错误/部分完成重试；History reset 三模式及
  §6.2 真机性能清单仍缺。任务 11 步骤 1/4 与 M1 退出标准仍未完成。结束
  已关闭窗口（getWindows 空、无 Lithe 进程），删除本轮自建配置与临时
  仓库/裸库，只留 4 张截图与文档；未改生产代码。
- **完整回归与审核**：`go test ./...` 首跑 PASS **702.342s**、0 fail、
  0 DATA RACE（无隔离重试）；独立只读审核 4 md + 4 PNG 无阻断。§6.2 未勾，
  任务 11 步骤 1/4 与 M1 退出标准仍未完成。

### 9.22 页签切换与页签内刷新 10k History 节点预算验收（2026-12-31 续）

- **目标**：补 §6.5 审核指出的页签 `Stats().Made` 阈值缺口，让任务 11
  步骤 1 的“搜索/hunk/页签不引入每次刷新重建全部”三项都有量化回归。
  未改生产代码，新增默认 `ui_tabs_rebuild_test.go`。
- **测试**：`TestRepoTabSwitchDoesNotBuildAllTenThousandHistoryRows`：
  benchCommits(10000) 的 alpha/beta 两份 Subject，各 layoutGraph 10k 行；
  tabTestApp 的两仓库页签 A/B，loadHistory 按仓库返回前 limit 行
  （HasMore limit<10000）；两页签先显示 400 行，然后 `a.logLimit.Set(10000)`
  等下一轮 loadN 文本显示（全部 10000 行、HasMore=false）并 settle 后取数。
  每次载入把首行标成 `commit 9999 alpha loadN` / `beta loadN`，等该文本
  显示后才读 Stats().Made，避免只看后台调用。
- **结果**：Tester1280×760，initialMade=637；切换到 beta（先400行再Set10000
  并等新loadN）后 deltaToB=627；返回 alpha 后 deltaBackA=426；alpha 页签内
  refreshRev++ 后 deltaRefresh=143。断言 initial 与三个增量都 <1200
  （10000 的 12%；整表 ≥10000 节点）。
- **验证**：单跑 PASS0.07s（包1.170s）；-count10 PASS0.622s、十次
  initial632–637（首次637）、deltaToB627/deltaBackA426/deltaRefresh143
  一致；-race PASS3.064s 0 DATA RACE（initial637，三增量627/426/143）；
  WSL2 Ubuntu CGO=0 PASS0.41s（initial637/deltaToB632/deltaBackA426/
  deltaRefresh143）；vet/gofmt/diff-check 干净。边界：合成10k数据/假仓库
  路径，非真实 git 或墙钟帧；是节点数预算而非耗时 SLA；两页签实际装入
  全部10000行，但列表只建可见虚拟化节点；切换仍重建可见虚拟化行；未滚动
  遍历全部行；§6.2整张、任务11步骤1/4与M1退出标准仍未完成。
- **完整回归与审核**：强化前400行初版 full 664.237s exit1 仅
  TestLoadMetaSortsRefsAndStashes（rev-parse stash@{1} exit 0xffffffff）与
  TestGitFlowServiceFailuresDoNotPretendSuccess（R6016），隔离 -count3 全
  PASS52.765s。强化版首轮 636.932s exit1 仅 TestBranchCreateKeepsCurrentBranch
  与 TestDialogsDeleteBranchConfirmAndForce 被 R6016 污染（无 RACE）；联合
  隔离首轮 27.311s（Dialogs3/3 PASS、BranchCreate第3次仍R6016），等15s后
  BranchCreate -count3 PASS12.133s。强化版重试完整 PASS **656.979s**、
  0 fail、0 DATA RACE；本轮测试 full PASS0.14s。独立审核通过无阻断。CI备注：
  run51（25738a2，上一轮标签删除文档）Ubuntu含race/Windows success，
  macOS cancelled annotation 为 hosted runner 未获取（容量）非测试失败。

### 9.23 真实进程冷启动到首帧计时实测（2026-12-31 续）

- **目标与构建**：补 §6.2 冷启动项目前缺的真机数字；干净 HEAD `ba805f9`
  上 `go tool mygo build` 25.5s，`Lithe.exe` 19,347,456 B mtime 02:38:00，
  `vcs.revision=ba805f9…`、`vcs.modified=false`。环境 Windows 11
  NT10.0.26200/i7-1360P/Go1.27.3/Git2.52.0/MyGo beta14。未改生产代码。
- **场景**：新 `git init -b main` 无提交空仓库；tools/benchrepo 生成
  10000提交/300分支/2000文件/20MiB 的10k仓库（2.5s，HEAD c827e09）。
  各用独立 LITHE_CONFIG_DIR（theme light、lastRepo 自身），不读用户配置。
- **方法**：仓库外临时 Go GUI 探针直接 exec.Command 启动构建产物，设
  MYGO_FRAME_STATS=all；cmd.Start 前取起点，逐行读 stderr 第一条
  `mygo: frame … took`（首帧呈现）为终点；同时每5ms FindWindowW("Lithe")
  记窗口创建；首个日志后结束该子进程并Wait，每次新进程间隔500ms。
  共21次（空13、10k8），全部有首帧日志无 error；不是 Tester 合成帧。
- **结果**：空13 进程→窗口85.3–282.0中位100.6，进程→首帧122.3–**323.5**
  中位137.1，窗口→首帧33.2–55.7中位37.3；10k8 窗口83.0–94.9中位92.9，
  进程→首帧120.0–132.4中位128.5，窗口→首帧32.5–38.9中位36.6。MyGo
  frame1 自耗21次4.2–9.3均值5.7ms。10k8/8<300；空仓库12/13<300，
  唯一首个样本323.54ms超300(+23.5ms)，之后12次122.3–234.8ms未复现，
  原因未确认且未剔除；空/10k中位接近不作优化结论。
- **边界**：未清OS文件缓存（热缓存真实进程启动，不是完全冷盘）；
  MYGO_FRAME_STATS=all 帧内统计有开销；FindWindowW记窗口存在不等于可见
  像素/手感；窗口→首帧对应设计稿口径，进程→首帧对应300ms预算口径。
  未清缓存且有空仓库1次超预算 → §6.2冷启动项仍不勾，任务11步骤1/4与
  M1退出标准仍未完成。

### 9.24 再次尝试真机 History 重置到该提交三模式（未完成，无新截图，2026-12-31 续）

- 为处理此前进度记录中最后一项真机缺口，在干净 HEAD `ba805f9` 重新
  build（25.5s），新建临时仓库 `lithe-cua-reset31-20261231`：A `869f7cc`
  / B `8af12bc` / C `672f59f`（main=C，三个线性提交）。CUA 打开真窗口
  1334×867，SelectionItem.Select 选中 reset B（树 focused selected=true，
  详情/文件为 B）。
- 不重复此前 Shift+F10 等；新试两种 window 级右键：mouseMove+
  toggleMouse right down 保持400ms（up 前/后读树），以及坐标
  click(right, holdMs=2000) 在调用未完成时读树。两次均只出现系统菜单
  `MenuItem "系统"`、无 History 右键菜单项（context item count=0）。
  未用系统输入（审批不可用），所以无法 Invoke“重置到该提交…”，
  Soft/Mixed/Hard 三模式真机仍未完成、无新截图。
- 之后 TitleBar 关闭 Invoke 与 UIA Window.Close 都 dispatched=true 但
  getWindows 仍列出；仅停止本轮自建 Lithe PID 24656，删除临时仓库与配置。
  未改生产代码；§6.2、任务11步骤1/4与M1退出标准仍未完成。
- **完整回归与审核**：本轮仅改文档（Go 代码同 `ba805f9`）。`go test ./...`
  连续5次 exit1、失败症状/集合不完全相同（②与④同为
  TestGitFlowInitStartFinishRealGit，但失败点不同）且无 DATA RACE：①658.709s
  TestHunkDeletedFile(git ls-files Access denied)+
  TestMergeConflictContinueAndAbort(git rev-parse HEAD Access denied)+
  TestLoadMetaDetached(branch检查失败、日志无关键词)，联合隔离-count3
  9/9 PASS42.555s；②673.436s仅TestGitFlowInitStartFinishRealGit
  (merge-base exit1、error launching git:)，隔离-count3 PASS66.171s；
  ③684.802s仅TestCherryPickConflictAbort(conflict state not detected)，
  隔离-count3 PASS16.804s；④658.567s仅TestGitFlowInitStartFinishRealGit
  (merge commit列表含R6016，同项已隔离3/3 PASS)；⑤676.886s仅
  TestRemoteAddRemoveRealGit(remote list含R6016)，隔离-count3 PASS10.935s。
  本轮未取得clean Windows full，不写PASS；同代码ba805f9已有round30
  clean full656.979s与CI run52三平台success，提交后由新CI整轮验证。
  独立审核确认方法/数字/表格修正无阻断，并同意该无clean-full口径。

### 9.25 History 提交文本右键修复与真机“重置到该提交”三模式（2026-12-31 续）

- **起点**：HEAD `5435857`。此前多轮 CUA 只看到主窗口的“系统”菜单项，认为 History
  右键菜单不可达；本轮先只读检查 `ui_history.go` 的 `row.ContextMenu` 与
  MyGo `Text` 可选中文本的 `EditItems` 菜单挂载。
- **诊断（临时、未提交）**：把 `ui_shell.go` 的窗口全局临时设为
  `SetMenuPresentation(ui.PopoverMenus)` 后重构建，CUA 真窗口右键提交主题文本
  出现的是文本自带的 `Copy`（disabled）/`Select All` 菜单，不是 History 菜单；
  右键行顶部 padding 则出现含 10 项的完整 History 菜单。逐 y 扫描确认 CUA 窗口
  `click` 相对截图有偏移（y=245/255 命中 reset B，y=265–285 命中 reset A，
  y≥295 命中 A 的文本菜单）。撤掉全局临时设置，改做窄修。
- **修复**：`ui_history.go` 普通提交行 `row.ContextMenu(...)` →
  `row.PopoverMenu(...)`（窗口内绘制、主题/键盘/辅助技术可读）；行内
  Subject、相对时间、作者、短哈希、未提交文件数及 decoration `ant.Tag` 加
  `.Unselectable()`，避免文本的 Copy / Select All 菜单抢占行菜单。其它菜单
  未改。`docs/interactions.md` §5.3 补充该行为。
- **测试（红→绿）**：新增默认
  `ui_history_test.go::TestHistoryRightClickOnSubjectTextOpensRowMenu`：用真实
  `a.view` Tester 在 `Second change` 文本中心 `RightClickAt`；修复前失败（没有
  History 菜单），修复后 PASS（有“重置到该提交…”且无 Select All）。
  审核后补强：右键已选中 B、Escape 关闭菜单、左键主题仍选 B、KeyUp→hashA、
  KeyDown→hashB，再次右键仍为 History 行菜单（防 Unselectable 破坏选择）。同时
  `ui_history_test.go` 的 History 菜单断言从系统菜单 API（`tt.Menu`/
  `tt.SystemMenu`/`ChooseMenuItem`/`CloseMenu`）改成 drawn menu：
  `AccessByRole(ui.RoleMenuItem, …)` 检查条目与 disabled、
  `tt.Click(标签)` 选择、`tt.Key(0, ui.KeyEscape)` 关闭；busy 与 meta 变更后
  仍验证点击会重校验、不会打开写确认。全量 `TestHistory*` PASS 1.627s；
  `git diff --check`、`gofmt -l .`、`go tool mygo vet .` 通过。
- **最终构建/真机**：修复后 `go tool mygo build` exit0，`Lithe.exe`
  19,348,480 B、mtime 2026-12-31 04:34:35，`go version -m` 为
  `vcs.revision=5435857…`、`vcs.modified=true`（含未提交修复）。CUA 真窗口
  1334×867，隔离 `%APPDATA%\lithe` 与自建仓库 `lithe-cua-reset32-20261231`：
  A `8cbe31a`、B `061ccac`、C `004e4f4`，初始 main=C 干净。
- **结果（git CLI 核对）**：右键 B 行/其主题文本打开完整 History 菜单并选中 B，
  修复前 A 主题文本的 Copy / Select All 不再出现。Mixed（默认）→ HEAD
  `061ccac`、status ` M app.txt`/`?? c.txt`、cached 空、app.txt=C；
  Soft→HEAD `061ccac`、status `M  app.txt`/`A  c.txt`、cached 两文件、
  app.txt=C；Hard→警告+未勾时“重置”disabled→Toggle 勾选后启用→HEAD
  `061ccac`、status 空、app.txt=B、c.txt 不存在。各轮前 CLI `reset --hard`
  回 C 并等监听刷新。新增 8 张 `real-cua10-reset-*.png`（menu、mixed dialog/
  done、soft dialog/done、hard dialog/ack/done）。全窗口级无障碍操作、无系统
  输入；结束后停止自建 Lithe，删除临时仓库与 `%APPDATA%\lithe`，无残留。
- **边界**：本机临时仓库无远端/网络；三轮都从干净 C 开始，Hard 未制造未提交
  改动去验证“丢弃”结果，未真机覆盖失败/取消路径（已有测试覆盖）。§6.2 整张、
  任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- **完整回归**：扩展断言后的最终一轮全量首跑 `go test -json -count=1
  -timeout 30m ./...` 685.531s exit1，仅 `TestDiffCacheUsedByLoader`
  （gitdiff_test.go:541 `git commit -qm seed` fork/exec git.exe Access is
  denied，无 DATA RACE）；隔离 `-count=3` PASS 11.123s（2.57/4.04/4.21）。
  重试完整 `go test -json -count=1 -timeout 30m ./...` **PASS 729.680s、0 fail、
  无 DATA RACE**（日志 `%TEMP%\lithe-full-after-reset-menu-final2-round32.json`；
  扩展后的新回归测试在 full 中 PASS 0.08s）。另
  `go test -race -run 'TestHistory' -count=1` PASS 4.868s 无 DATA RACE；
  vet/gofmt/diff-check 已过。独立只读审核确认无阻断；其审查建议中新增的
  左键/键盘选择断言、Hard UIA disabled 说明与“已提交 Go 代码同 ba805f9”
  措辞均已处理并复核无新阻断。

### 9.26 本轮 CI 结果与 macOS Search 取消测试时序修复（2026-12-31 续）

- run54（`832ec3e` History 修复+测试）：Ubuntu（含 race）/Windows/macOS
  三平台 success。
- run55（`924e9db` docs+8 PNG）：Ubuntu/Windows success，macOS failed：
  `ui_search_test.go:789`
  `TestSearchCancelAllHistoryIsImmediateAndHidesStaleResult` 断言取消后应回空
  指引时仍显示“正在搜索全部历史…”。取消点击同步清空 `executed.Text`，但
  `newSearchAllAsync` 的 disabled 空 key 仍需异步交付后多帧才离开骨架；测试
  只多等 1 帧，macOS 慢调度下过紧（同 Go 代码 run54 macOS success）。仅改
  `ui_search_test.go`：删除最后一帧断言，改为 `waitTesterUntil` 等“空指引
  或 stale 结果”（不推进 fake clock，250 ms debounce 仍不可能解释）；stale
  仍 fatal、text 必须清空；前面 canceled/select/200 帧逻辑保留。验证
  `-count=50` PASS 1.428s、`GOMAXPROCS=1 -count=100` PASS 1.425s、全部
  `TestSearch*` PASS 37.045s；独立只读审核确认充分无阻断、无需改产品代码。
- `050e1c5`（test-only）直推 `github.com:443` 多次超时（含 HTTP/1.1），
  后经可达的 GitHub REST API 创建同 blob/tree/commit（message 补尾换行后
  SHA 精确等于本地 050e1c5）并 non-force PATCH 远端 ref；核对远端与本地
  remote-tracking 均为 050e1c5、工作树干净。**run56（050e1c5）Ubuntu（含
  race）/Windows/macOS 三平台全部 success。**

### 9.27 真机 10k History 滚动续载帧统计（2026-12-31 续）

- 干净 HEAD `ee5e9d25a3d107930916e7250c771293469f7b7c` 重建（`go tool mygo
  build` exit0，`Lithe.exe` 19,348,480 B、mtime 2026-12-31 06:10:55、
  `vcs.revision=ee5e9d2…`、`vcs.modified=false`）；`tools/benchrepo` 新建
  `%TEMP%\lithe-scroll33\bench-10k`（10000 commits/300 branches/2000 files/
  20 MiB，HEAD c827e09，2001 待处理变化，最新主题 benchmark commit 9999），
  隔离 `LITHE_CONFIG_DIR=%TEMP%\lithe-scroll33\cfg`；PowerShell 带
  `MYGO_FRAME_STATS=1` 启动真实 Lithe，stderr 重定向，CUA `getApp` 附着
  1334×867 真窗口，侧栏 UIA Invoke History 后 `app.activate()` 并用窗口级
  `scroll(x=800,y=400,deltaLinesY=-10)`。未改生产代码。
- History 稳定时 stderr 偏移 1,410 B；先 1 次滚轮确认 UIA 读树可见行
  9999…9991→9991…9979（以下为 UIA 读树范围，含被裁切行；截图实际可读：
  top 9999…9993、load1 9599…9592、load2 9199…9192）。第一段 33 次（脚本
  墙钟 59 s，含 CUA 等待/读树）到 UIA 9602…9590，出现 `<9600` → 按
  `ui_history.go` 初始 400 条/`NearEnd(50)`/限值+400 源码推断第一次续载
  （400→800）；第二段 34 次（63 s）到 UIA 9201…9189，出现 `<9200` →
  推断第二次续载（800→1200），距 1200 条理论底部约 8800 还有 389 行，立即
  停止，未触发第 3 次。合计 **68 次真实滚轮**，等 2 s 收尾后日志无追加。
  续载次数不是直接记录的 `logLimit`/加载次数。
- 滚动期间 stderr 1,410→3,328 B，新增 4 条 ≥8 ms 帧：frame172 **8.7 ms**
  （layout0.7/present1.2/other6.8）、191 8.1、206 8.4、238 8.1。最大
  **8.7 ms**，>20 ms=0、**>50 ms=0**，>8 ms 共 4。`MYGO_FRAME_STATS=1`
  记录 ≥8 ms 帧（阈值 8 ms；未记录者 <8 ms）。偏移 1,410 B 前初始化/
  History 稳定期日志含 frame3 21.0 ms、frame38 37.7 ms、frame42 8.2 ms，
  不计入滚动窗口。结论：捕获窗口帧日志无 >50 ms 帧（帧总耗时代理，未独立
  测主线程任务；不外推全量/其他平台/其他时段），但未达 §1 的“滚动每帧
  ≤8 ms”更严目标；Windows 单机单场景、未滚完全部 10,000 行、未系统测内存/
  GC/屏幕录像/独立主线程 profiler；统计有开销、脚本墙钟含 CUA 等待/读树
  不是 FPS/续载 SLA。
- 新增 3 张 `real-cua11-scroll-{top,load1,load2}.png`。走查后按路径核对并停止
  自建 PID 6092、删除自建 `%APPDATA%\lithe`（仅 `logs/crash.log` 0 B），
  临时仓库/帧日志/分析 JSON 已删除。**§6.2 整张仍不勾选**（冷启动 1 次
  超预算、loadMeta/loadLog400 时间预算未达等），任务 11 步骤 1/4 与 M1 退出
  标准仍未完成。完整证据见 `docs/performance.md` §6.20 与 manual-status。

### 9.28 默认 CGO_ENABLED=1 下本轮三次 full 尝试：两次测试二进制 heap corruption APPCRASH，未得 clean full（2026-12-31 续）

本轮 Go/测试代码与 `ee5e9d2` 相同（只改 docs+3 PNG），`go env CGO_ENABLED=1`。
这三次 full 均未得到 clean PASS（日志均在 `%TEMP%`）：

1. `lithe-full-after-real-scroll-round33.json`（06:21:15→06:27:23）：**368.210s
   package fail，无单测 FAIL、无 DATA RACE/panic/R6016/Access denied**；169 个
   test PASS，最后 RUN 是 `TestLoadMetaRefsKeepRealUpstreamTrack`（06:27:08，无
   PASS/FAIL）。Windows Event 1000 @06:27:18：`lithe.test.exe` APPCRASH
   `0xc0000374 STATUS_HEAP_CORRUPTION`，ntdll.dll 10.0.26100.8521 偏移
   0x112265；WER 1001 @06:27:23。dump
   `%LOCALAPPDATA%\CrashDumps\lithe.test.exe.4292.dmp` 36,445,208 B，SHA256
   `42AC5C67D37E45EB384165D439C36A06549BFDDB49D0BF014C340B018ACA7CD2`。
   该最后运行测试隔离 `-count=3` PASS 27.959s（7.48/9.72/10.47）。
2. `lithe-full-after-real-scroll-retry-round33.json`（06:30:22→06:36:59）：
   **396.543s exit1**，唯一 test fail 是 `TestCheckoutRemoteUsesDWIM`（git 输出
   被 `runtime error R6016` 污染），无 race；最后 RUN `TestLoadMetaCarriesInProgressOps`
   （06:36:50，无 PASS/FAIL）。再次 Event 1000 @06:36:52 + WER 1001
   @06:36:58，同一异常 `0xc0000374`/ntdll 偏移 0x112265；dump
   `lithe.test.exe.20896.dmp` 36,449,276 B，SHA256
   `B7D4AFBB315592710723522B0F5C84AF9D7421CEFBB4108784766BEDC0967AC4`。
   最后运行测试隔离 `-count=3` PASS 7.767s（1.98/2.53/2.79）。
3. `lithe-full-after-real-scroll-retry2-round33.json`：**692.063s exit1**，
   **未再 APPCRASH**（无新 `lithe.test.exe` 事件/dump）；唯一 test fail
   `TestLoadMetaSortsRefsAndStashes`（gitrefs_test.go:223 `rev-parse-short`
   输出被 `runtime error R6016` 污染），无 race。隔离 `-count=3` PASS
   19.343s（5.85/6.70/6.46）。

**结论**：本轮未取得 clean local full。两次 `lithe.test.exe` Windows
heap-corruption APPCRASH（不同 LoadMeta 邻接运行点，无测试级断言失败）原因
**未确认**；只能记录为未归因异常，不能称“已证实环境噪声”，也不能归因为某个
LoadMeta 测试的稳定复现 bug；当时无 cdb/windbg/procdump，后以临时 Python
minidump 库只读解析两份 dump（见 §9.29）；两份 dump 与 WER 存档保留（不提交
二进制）。`CGO_ENABLED=1` 是环境事实。第 2 次另有
R6016 单测失败、第 3 次亦有 R6016 唯一失败，均隔离 3/3 PASS。同代码此前 CI
run57 三平台 success 仅作背景，不解释或消除本地 crash，不写本轮 full PASS/
稳定恢复。**§6.2 整张仍不勾，任务 11 步骤 1/4 与 M1 退出标准仍未完成。**

### 9.29 两份 heap-corruption dump 的只读解析补记（2026-12-31 续）

- 环境：Python 3.14.5；`pip install --target %TEMP%\lithe-mdlib minidump`
  （0.0.24，仅临时目录，未改仓库/依赖）；临时脚本在
  `%TEMP%\lithe-dump-analysis`，由 `go test -c` 在 HEAD `6600b1f` 重建同代码
  测试二进制并用 `go tool nm`/`addr2line` 符号化（测试代码与 `ee5e9d2` 相同）。
- 两份 dump 同为异常 `0xc0000374`、ExceptionAddress `ntdll.dll+0x112265`
  （0x7ffdf02d2265）、崩溃线程 RIP `ntdll.dll+0x160bc4`（0x7ffdf0320bc4）；
  dump1（4292）线程 0x5978、RSP 0x2a75f91b8，dump2（20896）线程 0x40e0、
  RSP 0x37585f8978。两份各 **30 线程、57 模块**，都含 13 个
  `C:\Windows\LVUAAgentInstBaseRoot\system32\` 的 `Vozokopot.dll`、`MozartBreath*`
  模块（Core/OM/Web/Fw/File2/Print/Process/Bolo2/FA/Burn/Protect/Soft）。
  这些只是环境线索，不能据此认定它们导致堆损坏。
- dump1 崩溃线程 28,232 B 栈上扫到 35 个指向 `lithe.test.exe` 的地址、22 个
  不同偏移；对回同代码二进制符号，扫描命中 `runtime.sigtrampgo`、`sigtramp`、
  `runtime.asmcgocall`、`internal/runtime/syscall/windows.asmstdcall`，另有 `runtime.semasleep`、
  `runtime.greyobject`、`runtime.runqsteal`/`findRunnable`/`startm`/`execute`/
  `mstart`/`tstart_stdcall` 等调度/GC 帧；**栈扫描未发现 application/test 代码
  符号**。栈上也有 `MozartBreathCore.dll`/`MozartBreathProcess.dll` 地址。
  这是启发式栈扫描，不是完整 unwind；无法据此指出哪个模块破坏了堆。
- 结论不变：**两次 heap corruption 原因未确认**，不称环境噪声、不归因某个
  LoadMeta 测试的稳定 bug，也不声称产品已修复；本轮无生产代码改动、未取得
  clean local full。dump/WER 保留（不提交二进制）；解析库/临时脚本和测试
  二进制已清理。§6.2 整张仍不勾，任务 11 步骤 1/4 与 M1 退出标准仍未完成。

### 9.30 CGO_ENABLED=0 对照 full（第 4 次）：CreateProcess 中 Go runtime 0xc0000005（2026-12-31 续）

在 run59（`64cd234` docs-only）三平台 success 后，为判断 heap corruption 是否
与 CGO 构建有关，在同一工作树/环境用 **`CGO_ENABLED=0 go test -json -count=1
-timeout 30m ./...`** 做了一次完整对照（只改 CGO 环境变量，不改代码）。日志
`%TEMP%\lithe-full-cgo0-round34.json` 464,028 B，07:12:37→07:22:29 **591.876s
exit1**：400 条 test pass 事件、**0 条 test fail 事件**、一条 package fail、
无 DATA RACE。`TestGitFlowDialogInitAndFlows` 运行中 Go runtime 在 07:22:29
打印：

```
Exception 0xc0000005 0x0 0xffffffffffffffff 0x7ffdf01efe46
PC=0x7ffdf01efe46
```

随后打印 traceback：`runtime.cgocall` → `syscall.SyscallN` →
`syscall.CreateProcess` → `syscall.StartProcess` → `os.StartProcess` →
`os/exec.(*Cmd).Run` → `gitRunner.run`（gitx.go:201）→
`gitRunner.read`（gitx.go:309）→ `loadMeta.func5`（gitrefs.go:283）→
`runtime.goexit`，由 `loadMeta` 的 goroutine 6004 在 gitrefs.go:281 创建。
即访问冲突发生在 loadMeta 的并行只读 git 查询起子进程的 CreateProcess 路径，
不是此前的 heap corruption 异常；仅按 Go runtime 输出记录，不从异常参数推断
更多。此次**没有**新的 Windows Event 1000/1001（查 07:10 之后）也没有新 dump
（CrashDumps 仍只有 4292/20896）。`CGO_ENABLED=0 go test -run
'^TestGitFlowDialogInitAndFlows$' -v -count=3 -timeout 4m .` 隔离 exit0 PASS
33.645s（10.57/11.38/11.24；日志
`%TEMP%\lithe-gitflowdialog-isolated-cgo0-round34.txt`）。

**结论/边界**：Go 1.27.3 的 `runtime/syscall_windows.go` 中
`syscall_syscalln` 无条件执行 `cgocall(asmstdcallAddr)`，这是 Windows `SyscallN`
的固定跳板；`CGO_ENABLED=0` 仍存在，**不是启用 CGO 的证据**。把 CGO 设为 0 后
第 4 次 full 仍未 clean，且异常变为不同代码/位置的 `0xc0000005`
（CreateProcess 路径），不是复现前两次 `0xc0000374`，故不能确认同根因，也不能
据此排除此前两次与 CGO 构建有关。原因仍未确认，不称环境噪声、不归因某个
LoadMeta 测试的稳定 bug，不改生产代码；§6.2 整张仍不勾，任务 11 步骤 1/4 与
M1 退出标准仍未完成。

### 9.31 R35：聚焦压力未复现；Go 上游 Windows SyscallN 参数保活缺陷线索（2026-12-31 续）

- **聚焦压力（未复现）**：在 HEAD `34472ae`、默认 CGO=1 下运行
  `go test -json -count=10 -run '^(TestLoadMeta.*|TestGitFlowDialogInitAndFlows)$'
  -timeout 20m .`，07:46:59→07:54:24 **445.313s exit0**，120 条 test run/120 条
  test pass、0 test fail、无 race；无新 WER Event 1000/1001、无新 dump（仍
  4292/20896）。日志 `%TEMP%\lithe-loadmeta-stress-round35.json` 186,492 B。
  即把崩溃时最后运行的 11 个 `TestLoadMeta*` 与 `TestGitFlowDialogInitAndFlows`
  重复 10 次未复现，不能据此说已稳定或排除全量运行中的累积条件。
- **Go #83418 线索**：查 GitHub 时找到
  <https://github.com/golang/go/issues/83418>（Windows/amd64；报告用 1.27.4，
  评论者在 1.27.1、1.27.5 等版本复现，2026-12-12 提交修复
  `89cd6eb7e7dd668d1cdfcb8fe7558c5f0a009e9a` `runtime: keep SyscallN arguments
  alive during the call on Windows`）。其根因：`syscall_syscalln` 把参数数组
  地址只以 `uintptr` 存入 `m.winsyscall.Args`，GC 看不到；若线程进入系统调用后、
  `asmstdcall` 读取参数前发生 GC，堆上的参数数组可被释放/复用，导致 Win32
  调用收到错误参数或 fault。修复是在 `cgocall` 返回后加
  `KeepAlive(unsafe.Pointer(unsafe.SliceData(args)))`。
- **对照本机**：`go version` 是 **go1.27.3**、go.mod 的 `go` 也是 1.27.3；
  本地 `D:\Install\go1.27.3\src\runtime\syscall_windows.go` 的
  `syscall_syscalln` **没有**该 KeepAlive。GitHub API 的该文件历史显示修复已在
  master（2026-12-12），但截至 2026-12-31 查询，`release-branch.go1.27` 与
  `release-branch.go1.28` 的该文件历史均未见此提交（所以没有简单可用的已发布
  补丁版本可换，未改工具链）。
- **触发形态不匹配（反证）**：第4次 full 的 `0xc0000005` 也经过
  `SyscallN`→`syscall.CreateProcess`，但 `syscall.CreateProcess`
  （`syscall/zsyscall_windows.go:545`）是**直接固定参数**调用 `SyscallN`。在本地
  Go1.27.3 对该包执行 `go build -gcflags='syscall=-m=2'`，545 行明确输出
  `... argument does not escape`，即 variadic 参数数组在栈上，不是堆对象；而
  #83418 需要堆数组且只被 `uintptr` 引用（如 `LazyProc.Call`/`Proc.Call` 的
  堆数组）。因此按已知机制 #83418 **不适用于本次这次调用**，不能作为第4次
  0xc0000005 的候选；至多作为“同属 Windows SyscallN 区域的已修复上游缺陷，
  但本机调用形态不匹配其触发条件”的背景线索。更不能解释两次 `0xc0000374`。
- **另一备选 #81238（低权重）**：Go
  <https://github.com/golang/go/issues/81238> 仍 open（Windows/amd64 exception
  recovery 在 goroutine 栈下方写 CONTEXT 损坏 Go heap），有 CL 828724 与 1.27
  backport 讨论；主要报告在 AMX/AVX-512 主机或最低可达 SP。本机 CPU
  i7-1360P 临时 C 探针为 `avx2` 支持、`avx512f=0`、`amx-tile=0`，与主要触发
  主机不同，只保留为未证实的备选，不归因。探针临时文件已清理。
- **结论不变**：本地 full 仍未 clean，原因**未确认**；不改生产代码、未换 Go
  工具链、不称环境噪声。本轮没有找到能解释两次 `0xc0000374` 与 `0xc0000005`
  的共同根因；当前 §6.2 整张仍不勾，任务 11 步骤 1/4 与 M1 退出标准仍未完成。

### 9.32 R36：真机空闲 30 秒 CPU=0 且全帧日志无新帧，§6.2 第2项首次勾选（2026-12-31 续）

- 干净 HEAD `2df81ee` 重新 `go tool mygo build` exit0（工具报告 26.5s，墙钟
  27.2s）；`Lithe.exe` 19,348,480 B、mtime 2026-12-31 08:15:45、
  `go version -m` `vcs.revision=2df81ee5ea1c55…`、`vcs.modified=false`、
  Go1.27.3；Windows 11 amd64 / i7-1360P。
- 真实进程 + 隔离 `LITHE_CONFIG_DIR`（`theme=light`、`lastRepo` 指向自身），
  两场景：①1 提交/1 文件小仓库 `idle.txt`；②`tools/benchrepo` 4.8s 生成的
  10k 提交/300 分支/2000 文件/20 MiB 二进制仓库（`rev-list --count
  HEAD=10000`、本地分支 ref 301 含 main）。启动后两 config 的 `openRepos`
  均含对应路径（确认真窗口已打开仓库），`MainWindowTitle=Lithe`、
  Responding=True。无 CUA 输入、无新截图。
- 方法：`Start-Process` 继承 `MYGO_FRAME_STATS=all`（MyGo 文档：`all` 记录
  每一帧），stderr 重定向；小仓库启动后等 15s 检查（29 帧止于 08:16:24，
  至基线静置约33s），10k 检测连续6.13s无新字节后再等5s（26 帧止于08:18:31）。
  用 `Stopwatch` 连续 30.5s
  只读 `Get-Process.TotalProcessorTime`、WorkingSet64、Responding、stderr
  字节/`mygo: frame` 行数；期间无交互。结果：小仓库 30.5197s，CPU
  0.640625→0.640625s（delta 0，0%），帧 29→29，stderr 13,827→13,827 B，
  WS 104,935,424→104,873,984 B，Responding true；10k 仓库 30.5094s，CPU
  0.625→0.625s（0%），帧 26→26，stderr 12,353→12,353 B，WS
  103,727,104→103,731,200 B，Responding true。**同一运行 CPU 采样 0% 且无
  新帧，按 §6.2 第2项勾选（`docs/performance.md` §6.21）；当轮其余 10 项仍未
  勾（R37 见 §9.33）。**
- 边界：仅 Windows 11 单机、light 主题、上述两个场景、静置 30s 无交互；
  不外推其他主题/平台/动画/所有状态；CPU 是 Get-Process 进程时间差（非系统
  performance counter），15.625 ms 粒度下 delta 0 表示窗口内 <15.625 ms
  （单核 <0.052%）、非数学绝对零，`MYGO_FRAME_STATS=all` 有开销。清理：确认 openRepos
  后优雅关闭 PID 37772/35976，删除临时 repo/repo10k 与 cfg/cfg10k；保留
  `%TEMP%\lithe-idle-round36\idle-sample*.json` 和 `stderr*.log`；无 Lithe
  进程；本轮启动新建的 `%APPDATA%\lithe`（window-state.json 170 B、空
  logs/crash.log，无 config.json；启动前不存在）已按路径删除；正常用户
  config.json 未读写；未改生产代码。任务 11 步骤 1/4 与 M1 退出标准仍未完成。

### 9.33 R37：20 MiB 二进制局部真机（第5项仍不勾）；第8/9项按自动化测试级勾选，并获修改后本地 full clean（2026-12-31 续）

- **干净构建**：HEAD `2d43283` 上 `go tool mygo build` exit0（22.6s）；
  `Lithe.exe` 19,348,480 B、mtime 08:52:54、`vcs.revision=2d43283e…`、
  `vcs.modified=false`。`tools/benchrepo` 5.1s 生成隔离仓库 10000 提交/
  301 分支 ref/2000 文件/20 MiB `big.bin`（20,971,520 B）；隔离
  `LITHE_CONFIG_DIR`（light）、`MYGO_FRAME_STATS=all`。真窗口标题 `Lithe`，
  树中 `? big.bin`；UIA `SelectionItem.Select`（background，
  `foregroundChanged:false`）后台选择。
- **第5项——仍不勾**：从未选状态首次选：frame21（4.8ms，0 shaped/0 text
  layouts，仅选择反馈）→ frame22（2.1ms，8 shaped/11 text layouts）→frame23
  小重绘，随后树显示“二进制文件不可预览 · 20.0 MB”。重置选非二进制文本
  文件后再选：frame27（4.1ms，0 shaped/0 text layouts）→frame28（1.6ms，
  8 shaped/1 text layout）→frame29。两次都是下一个绘制帧才 shaped 提示；
  §6.2 第5项字面“1 帧内给出提示”不成立（§1“选择响应≤1帧、详情可异步”
  不能替代该具体项）。约100ms采样（实际间隔105–227ms、中位111ms；217样本/
  216间隔）：选择前 WS167,034,880–168,419,328 B（76 样本均值167,080,798）；
  选择后 +1,635ms 首次达峰值平台176,877,568 B（持续约至+2.2s；较基线min
  +9,840,688B，+5.9%），private 181,620,736→192,458,752（+6.0%）；+16.1s
  WS 回落171,642,880 B。不是20MB量级增长，但约100ms粗采样且 UIA读树本身可能
  分配，不能宣称“无内存飙升”。详见 `docs/performance.md` §6.22；新截图
  `docs/acceptance/parity/real-cua12-binary-20mb-round37.png`（1066×693）。
  优雅关闭 PID31624，删除临时 repo/cfg 与本轮自建 `%APPDATA%\lithe`
  window-state/空日志，无 Lithe进程；保留 `%TEMP%\lithe-binary-round37` 的
  stderr.log、mem-series.csv、action-epoch-ms.txt 与测试日志。
- **第9项按自动化测试级勾选（§6.23）**：`TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`
  6 提交做满 a→b→c→d→e→f 的 5 次切换，前四个旧 detail 请求真实挂起且
  忽略ctx，f显示后放行旧成功结果并20帧：旧内容不出现，之后 diff 请求/
  selectedDetFile 只指向 f。本轮 `-count=10` PASS2.605s、`-race` PASS2.908s。
  边界：ui.NewTester 状态驱动、非真机/非实际点击；未直接断言最终差异文本。
- **第8项按 scheduler+app 自动化测试级勾选（§6.23）**：发现既有测试没有
  Switch(2) 之后的旧 `Event(1)`；在 `watch_test.go` 仅加测试：Switch(2)后旧
  Event 断言 pending==0，新 gen Complete(2) 后旧 Event 再推进3s仍不刷新；
  新增 `TestAppOldWatcherChangeAfterRepoSwitchDoesNotRefresh`：旧 gen1 onChange
  在 repoGen已置2、scheduler尚未切代时 post，经 app guard丢弃，30s假时钟后
  refreshRev不变且无计时器。两条 `-count=10` PASS0.312s、`-race` PASS2.545s、
  gofmt/`go tool mygo vet .` exit0。**仅测试代码改动，无生产代码改动**；
  非真机、非真实时钟。
- **修改后完整测试**：`go test -json -count=1 -timeout 30m ./...` 09:06:36→
  09:14:53 **497.189s exit0**；644 条 test pass（另 1 条 package pass）、0 fail、无 DATA RACE/
  R6016/panic/0xc000…关键词。日志 `%TEMP%\lithe-full-round37.json` 528,575 B；
  三个新/改测试在 full 中 pass：History0.22s、Scheduler0s、App0.01s。
  这仅说明本轮加断言后的本地 full 一次 clean；R33/R34 的未归因
  `0xc0000374`/`0xc0000005` 历史记录保留，不能说根因已解。
- **状态**：R37 当时 §6.2 勾第2项（§6.21 真机 Windows/light 限定）与第8、9项
  （§6.23 自动化测试级，非真机），其余8项未勾（R38 见 §9.34）；任务11步骤
  1/4与M1退出标准仍未完成。

### 9.34 R38：按明确证据级别补勾第4/6/7项，§6.2 6/11（2026-12-31 续）

HEAD `d9140e8`。本轮只重跑并记录既有默认或 env-gated 测试，**未改测试/生产
代码**；新增 3 项勾选分别按明示级别，均非真机/非实际鼠标键盘输入。

- **#4 2k全选暂存中滚动/切换选择（自动化UI级，真实repo+真实Stage）**：
  `LITHE_LARGE_STAGE_TEST=1 go test -run '^TestLargeWorkcopyStageAllKeepsListInteractive$'
  -v -count=1 -timeout 5m .` → **PASS 24.47s**（包24.858s），log
  `%TEMP%\lithe-r38-evidence\large-stage-r38.txt`。真实2000未跟踪文件 repo
  +真实loadMeta+ui.NewTester；Click“暂存所有” busy=1禁用，gate中滚3000行、
  ClickAt选行、KeyDown移选 busy仍1；release后**202.8745ms**实际Stage执行中
  KeyDown 把选择0109→0110（busy after=1），最终2000 paths staged。边界：
  无窗口Tester、非真机滚动帧/帧耗时；env-gated（默认full skip，本轮显式重跑）。
- **#6 网络断开Fetch/Pull/Push（loopback真实连接失败级）**：当前HEAD默认
  `TestRemoteNetworkFailureKeepsUiResponsive` → **PASS 17.39s**（包17.754s；
  fetch 2.4007991s、pull 2.7659757s、push 2.3984332s），log
  `%TEMP%\lithe-r38-evidence\network-failure-r38.txt`。真实git连关闭
  127.0.0.1端口，三个op弹窗错误 detail、busy clean、可切History/Working
  Copy按§6.14断言，在约120s deadline内返回。**边界：loopback连接拒绝，
  不是物理断网/黑洞，不等满120s，不能称真机断网**。
- **#7 文件监听（真实fsnotify+真实时钟watcher级）**：
  `LITHE_REAL_WATCH_TEST=1 go test -run '^TestRealWatch' -v -count=1 -timeout 2m .`
  → burst **PASS7.46s**（16 writers写1000文件1.6659786s→2000 callbacks、
  reasonWatch refresh1次、最后事件后3.0005904s）；continuous **PASS34.98s**
  （61次500ms写跨30.00279s→122 callbacks、refresh2次、offset15.003s/30.023s）；
  包42.832s。log `%TEMP%\lithe-r38-evidence\real-watch-r38.txt`。生产
  startRepoWatcher（真实fsnotify）+realSchedulerClock的3s/15s与默认配置一致；
  onRefresh后20ms模拟Complete。边界：未跑refresh后真实git/UI耗时，无macOS
  （前轮已Win+WSL2）；env-gated默认full skip，本轮只重跑Windows实钟。
- **仍[ ]**：第10项（§6.15）缺真实点击后首帧反馈、busy中滚动列表、显式无
  阻塞dialog三点直接断言；第11项（§6.17）未量化逐帧“无布局抖动”。第1
  （一次323.5>300ms）、第3（4帧>8ms且未滚到底）、第5（提示在第二绘制帧）
  仍不勾。
- **R38当时状态**：§6.2 勾第2、4、6、7、8、9项，其余5项未勾；任务11步骤1/4与
  M1退出标准仍未完成；R39见§9.35。

### 9.35 R39：扩强第10项 busy 交互断言并按自动化测试级组合证据勾选，§6.2 7/11（2026-12-31 续）

HEAD `3c771bd`。**只改测试 `ui_busy_acceptance_test.go`（+48/−1），未改生产
代码**；第10项取 reviewer 同意的组合路线，全部为 `ui.NewTester` 自动化
测试级，非真机/非真实鼠标键盘，非单个真实对话框点击的端到端测试。

- **本轮扩强的 §6.15** `TestShellBusyAreaThresholdCancelAndViewSwitch`：
  fixture 追加80条未暂存（共82条changes）并等 `file-0000.txt`；busy可见
  （150ms）后新增断言：`a.errorDialogOpen==false` 且
  `tt.AccessByRole(ui.RoleDialog,"")` 不存在；`Find("file-0000.txt")` 处
  `Scroll(...,0,3000)`→旧首行消失或Y上移，并在窗口内找到后续
  `file-00xx.txt` 新行、滚动后busyCount仍1；`Focus("提交信息")`→
  `Type("draft")`→`commitMessage=="draft"`。原有1帧busy/disabled、149/150ms
  阈值、任务名/取消、Cmd+2/1切视图、取消→ctx.Done→“正在取消…”→清理/
  “已取消”、本地写无取消断言保留。
- **复用 §6.13 的真实点击/真实Stage交互**：真实2000文件repo+loadMeta；
  `Click("暂存所有")`后busy=1/disabled；gate中scroll3000行/ClickAt/
  KeyDown；release后202.8745ms真实Stage执行中KeyDown 0109→0110，最终
  2000 staged（env-gated，无窗口Tester，非帧耗时）。组合上本轮断言即覆盖
  点击后反馈、busy中滚动/切视图、无阻塞dialog/可继续输入；不能称真机。
- **验证**：单跑 **PASS0.05s**（包1.138s）；`-count=10` **PASS0.544s**；
  `-race` **PASS2.783s**、0 DATA RACE；gofmt、`git diff --check`、
  `go tool mygo vet .` exit0。日志
  `%TEMP%\lithe-r39-evidence\busy-expanded-count10.txt`、
  `...\busy-expanded-race.txt`。
- **首次full未clean**：10:02:46→10:13:18 **631.297s exit1**，643 test pass、
  1 test fail、6 skip、无DATA RACE（`%TEMP%\lithe-full-round39.json`，
  528,942B）。唯一失败 `TestGitFlowInitStartFinishRealGit`：
  `ui_gitflow_test.go:109: release branch still exists: "runtime error
  R6016\r\n- not enough space for thread data"`（15.94s）；本轮busy测试在
  full中PASS0.06s。该失败与本次测试改动无关，形态同历史Windows R6016
  未归因记录。隔离单跑 **PASS17.42s**（包17.808s）；隔离 `-count=3`
  **PASS16.61/15.18/14.92s**（包47.026s），log
  `...\gitflow-isolated-r39.txt`、`...\gitflow-isolated-count3-r39.txt`。
  **首次full不能称clean，也不宣称R6016根因已解。**
- **第二次full重试仍未clean**：10:14:59→10:26:41 **702.408s exit1**，643
  pass/1 fail/6 skip、无DATA RACE（`%TEMP%\lithe-full-round39-retry.json`，
  528,821B）。唯一失败 `TestLoadHistoryScopesAndRealGitFilter`：
  `history_parity_test.go:117: git [branch remote-seed]: exit status
  0xffffffff`（2.95s，无R6016关键字；同历史Windows子进程异常形态）；本轮
  busy测试在full中PASS0.09s。隔离单跑 **PASS18.30s**（包18.933s），隔离
  `-count=3` **PASS23.31/20.67/16.31s**（包60.906s），log
  `...\historyscope-isolated-r39.txt`、`...\historyscope-isolated-count3-r39.txt`。
  **两次full均未clean，不称为环境噪声，不宣称历史异常根因已解。**
- **R39当时状态**：§6.2勾第2、4、6、7、8、9、10项（共7/11）；余第1、3、5、
  11项（第11项当时仍无逐帧布局抖动证据）；任务11步骤1/4与M1退出标准仍未
  完成；R40见§9.36。

### 9.36 R40：逐级 Resize 帧级重排与主题稳态帧，第11项按自动化 Tester 帧级勾选，§6.2 8/11（2026-12-31 续）

基于 HEAD `f0df407`。**只改测试 `ui_resize_theme_test.go`（+200行），未改生产
代码、无新截图**。第11项按**自动化 Tester 帧级（有限离散尺寸的稳定帧）**
勾选；不是真机拖拽/DPI/启动加载逐帧。

- **新增 `TestDiffViewReflowsAcrossIntermediateSizesWithoutJitter`**：真实
  diff fixture（80行old/new），初始900×600；每次 `Resize` 后显式 `Frame`
  再读 Old/New `RoleTextField` 完整bounds。**`Tester.Resize` 内部已画一帧，
  测量的是每尺寸第二个稳定帧**；共20次Resize、21次采样。每态断言W/H>0、
  在窗内±0.5、Old/New二维投影重叠≤0.5、`AccessAll()`无负W/H、Value保留、
  diff calls不变、Remade=0。`AccessAll`只查负宽高，未逐控件互查重叠/越界。
- **宽度扫（height600）**：900→860→820→780→740→700→740→780→820→860→900；
  W **严格**449.5→429.5→409.5→389.5→369.5→349.5再回449.5（缩/放每步
  严格减/增），Y292.00195/H307.99805±0.5内恒定，端点恢复与基线偏差≤0.5。
- **高度扫（width700）**：600→570→540→510→480→510→540→570→600；
  H **严格**307.99805→277.99805→247.99805→217.99805→187.99805再回
  307.99805；W349.5±0.5、X0/350.5、Y292.00195±0.5恒定。最终900×600
  W449.5/H307.99805与初始偏差≤0.5；全程calls不变、Remade=0、文本未丢。
- **主题稳态帧**：原 theme 测试仍断言 light/dark cfg、同一WORKSPACE矩形与
  11880格像素不同；追加两主题各就绪后连续12次 `Frame()`，每次 `Find
  ("WORKSPACE")` 四字段完全相同。仅一个锚点，不是加载初始逐帧或全控件。
- **验证（最终加固版）**：三项单跑 PASS1.985s（theme0.17/new0.05/old0.03；
  包1.985s）、`-count=10` PASS1.841s（30条PASS）、`-race` PASS3.610s/无
  WARNING；gofmt、`git diff --check`、`go tool mygo vet .` exit0。log
  `%TEMP%\lithe-r40-evidence\theme-resize-{count1,count10,race}.txt`
  （7,324/72,268/96B）。
- **最终版后的首次full未clean**：13:41:09→13:56:28 **919.231s exit1**，
  **644 test pass/1 fail/6 skip**、无DATA RACE（`%TEMP%\lithe-full-round40-final.json`，
  536,706B）。唯一失败 `TestRemoteAddRemoveRealGit`：`ui_remote_test.go:74:
  remote list after remove = "runtime error R6016\r\n- not enough space for
  thread data"`（3.90s）；三项theme/resize在full中PASS0.07/0.02/0.05s。
  隔离单跑 **PASS5.57s**（包6.192s），隔离 `-count=3` **PASS4.09/5.17/5.39s**
  （包15.140s）；log `...\remote-add-remove-isolated-r40.txt`、
  `...-count3-r40.txt`。**full未clean；不称为环境噪声，不宣称R6016根因已解。**
- **第二次完整重试仍未clean**：13:57:29→14:18:35 **1265.753s exit1**，仍
  **644 test pass/1 fail/6 skip**、无DATA RACE（`%TEMP%\lithe-full-round40-retry.json`，
  536,708B）。唯一失败 `TestRebaseCherryPickRevertReset`：`parity_ops_test.go:481:
  cherry-picked file = "feature\n\r\nruntime error R6016\r\n- not enough
  space for thread data"`（11.16s）；三项theme/resize在full中PASS0.09/0.03/0.07s。
  隔离单跑 **PASS12.75s**（包13.289s），隔离 `-count=3`
  **PASS16.09/17.07/15.24s**（包48.782s），log `...\rebase-cherry-isolated-r40.txt`、
  `...-count3-r40.txt`。**两次明确完整运行均未clean；不称为环境噪声，不宣称
  R6016根因已解。**
- **另一次更早运行无结论**：最终版full在11:13的 `TestStashRealOperationsAndDetail`
  处被会话中断（238,809B，进程不存在、JSON无最终pass/fail事件）；另存
  `...\full-round40-interrupted.json`，不计PASS/FAIL。上方明确exit1的
  `lithe-full-round40-final.json` 才是完整结果。
- **范围边界**：无窗口Tester；仅DiffView Old/New完整几何+AccessAll非负，
  宽度扫未称X锚定、高度扫已断言X/Y，主题仅WORKSPACE单锚点；不能称全窗口
  所有控件无抖动、首帧无抖动、真实鼠标拖动逐帧平滑、DPI或像素级。
- **R40当时状态**：§6.2勾第2、4、6、7、8、9、10、11项（共8/11）；余第1、3、
  5项；任务11步骤1/4与M1退出标准仍未完成；R41见§9.37。

### 9.37 R41 冷启动同方法复测 21/21 >300ms，第1项仍不勾（2026-12-31 续）

本轮**未改生产/测试代码**，只做真实进程复测。干净`go tool mygo build`
exit0，`Lithe.exe` 19,348,480B mtime14:36:38、`vcs.revision=32019d2…`、
`vcs.modified=false`。自旧冷启动基线`ba805f9`起唯一生产差异为
`ui_history.go`的PopoverMenu/Unselectable变更；本轮无同负载基线，**不据此
归因回归**。

- **方法**：仓库外临时Go探针（仅标准库、未入库）`exec.Command`启动exe，置
  `MYGO_FRAME_STATS=all`+隔离`LITHE_CONFIG_DIR`（light、lastRepo指向场景、
  openRepos空）；`cmd.Start()`前取起点，首条含`mygo: frame`且` took `的
  stderr行即首帧，随后Kill+Wait；新进程/每次间隔500ms。空仓库13次（git init
  -b main）与benchrepo 10k/300/2000/20MiB仓库8次（14:37:23生成，
  `rev-list --count HEAD=10000`）。
- **结果**：空仓库进程→首帧 **327.649–1349.290ms/中位550.543**，首帧自耗
  6.8–98.9/中位15.5，**13/13 >300ms**；10k **321.392–1227.894ms/中位
  482.440**，自耗8.7–95.1/中位16.75，**8/8 >300ms**。21/21
  `config_changed=false`（openRepos仍0、lastRepo保留）。
- **无效冒烟**：外部另一DSH项目的`go test ./...`/`go tool mygo vet`/`go vet`
  在14:38–14:40并发占CPU（不是本会话进程，未擅止）；期间4次(2532.127/
  523.837/627.852/870.679ms)+3次(369.632/546.102/618.133ms)全部作废，原CSV
  保留不用于判定。14:43:15–14:43:31连续15s无go.exe后正式13+8次于14:43:32→
  14:43:56完成，每次后检查无go.exe。评审时另见14:43:56.996外部DSH
  `go test aly/client/aly-client/client -run TestSpeedCompareTmp -count=1 -v`，
  晚于formal-10k.csv mtime14:43:56.367/stdout14:43:56.369约0.63s（子进程
  14:44:01才出现），未覆盖/不影响21样本；不称采样后持续无go。同§6.19未清
  OS缓存、热文件缓存非完全冷盘。仍无法隔离其它后台应用，非硬实时环境，
  也无同负载历史基线；不能证明≤300ms也不能归因产品回归。按预算字面 #1 保持
  `[ ]`，旧§6.19首个323.5ms离群事实保留。
- **清理/证据**：21次后无Lithe进程；本轮首次启动创建`%APPDATA%\lithe`
  （仅空logs/crash.log，14:38:00，R40末该路径不存在），记录后按路径删除；
  临时仓库/cfg/probe清理后保留`%TEMP%\lithe-startup-r41\`的formal-empty.csv、
  formal-10k.csv、formal-{empty,10k}.stdout.txt、formal-sampling-observations.txt、
  探针源probe-main.go（无效冒烟CSV亦留档）。**R41当时§6.2为8/11（余1/3/5）**，
  任务11步骤1/4与M1退出标准仍未完成；第1仍不勾、步骤1无进展；R42见§9.38。

### 9.38 R42 第3项按自动化Tester帧级勾选，合成10k全程续载至末行，§6.2 9/11（2026-12-31 续）

本轮只改测试`ui_history_large_test.go`（+39/−1），**未改生产代码、无新截图**。
扩展默认`TestHistoryTenThousandRowsScrollLoadsNextPages`：从旧的400→800→
1200为止，继续逐页到10000条并滚到真正末行，按**自动化Tester帧级（合成10k
commit行，全程续载至末行）**勾选第3项。

- **路径**：benchCommits(10000)+layoutGraph合成提交行，`ui.NewTester`1280×760，
  仅loadHistory hook换成即时返回对应前缀及`HasMore=limit<10000`的合成模型；
  仍走真实生产History虚拟列表/滚动/EndReached→限额+400/异步结果落UI路径。
  初始400稳定后计时，之后**每次**tt.Scroll/tt.Frame墙钟（含Scroll内部Frame、
  每个waitTimedLoad等待/结算帧）都纳入累计record与slow。1200后逐页
  `scrollToBottom(want)+waitTimedLoad(want)`，want=1600..10000每+400；
  校验channel收到limit恰等want，最终logLimit=10000，继续滚到唯一匹配
  Subject末行`commit 0`（HasText）可见，最后无额外load。
- **硬断言/实测**：断言slow>50==0（累计全段）、logLimit==10000、末行可见、
  无额外load。实测单跑PASS0.13s（包1.152s）：measuredFrames202、
  statsFramesDelta148、maxFrame4.2704ms、>8ms0、>50ms0、madeDelta10503；
  `-count=10`全PASS（包1.904s），各轮max3.1915–7.1615ms、每轮>8ms0/>50ms0
  （madeDelta首轮10503其余10508）；`-race`PASS4.077s无WARNING；
  gofmt/diffcheck/vet exit0。日志`%TEMP%\lithe-r42-evidence\history-bottom-
  {count1,count10,race}.txt`。
- **完整测试本轮未clean**：15:07:45→15:27:36 **1191.83s exit1**，**644 test
  pass/1 fail/6 skip**、无DATA RACE（`%TEMP%\lithe-full-round42.json`，537,068B）。
  唯一失败 `TestRebaseConflictAbortAndSkip`：`parity_ops_test.go:415: rebase
  skip left branch "feature\n\r\nruntime error R6016\r\n- not enough space
  for thread data"`（16.25s）；与本轮改动无关、同历史R6016未归因。隔离单跑
  **PASS12.03s**（包12.547s），`-count=3` **PASS8.01/8.21/10.06s**（包26.610s），
  log `...\rebase-skip-isolated-r42.txt`、`...-count3-r42.txt`。评审注意到
  外部另一项目go test于15:05与full并行；无同负载基线，不据此归因/不称环境
  噪声；**full未clean，不宣称R6016根因已解**。full中History测试仍 **PASS0.44s**
  （measured202/statsDelta148/maxFrame**24.7149ms**/>8ms**1**/>50ms**0**/
  madeDelta10508）：硬断言>50ms0成立，但>8ms0只定向运行观察，full并发时有
  1帧>8ms。
- **边界**：合成benchCommits+layoutGraph、fake立即返回loadHistory；不测真实
  git/log耗时、真实滚轮、窗口/平台、GC/内存。Stats.Made约10503/10508与总
  节点不是内存预算，不据此作内存结论；>8ms=0仅定向运行计数未断言（full并发时见>8ms=1/max24.7149ms），不能说
  测试保证≤8ms或真有≤8ms SLA。§1“滚动每帧≤8ms”硬目标仍未过：旧§6.20
  真机68滚轮只到约9200/10000、4帧>8ms(max8.7)、>50ms0、未到真底部，
  事实原样保留；本自动化定向运行到末行且>8ms0是另一范围补证，不覆盖旧真机结果、
  不宣称真机全量≤8ms。
- **状态**：§6.2勾第2、3、4、6、7、8、9、10、11项（共9/11）；余第1、5项；
  任务11步骤1/4与M1退出标准仍未完成。

### 9.39 R43 重启恢复仓库与布局的自动化持久化闭环（2026-12-31 续）

本轮新增测试文件 `restart_persistence_test.go`（默认运行，未改生产代码）：
`TestRestartRestoresRepoAndLayoutFromSavedConfig` 用真实`saveConfigAtomic`
写临时`config.json`（theme dark、diffLayout unified、SidebarWidth300、
HistorySplit0.6、WorkcopySplit0.5、LastRepo与RecentRepos指向临时根），
再用`loadConfigAt`真实重载、`newAppTestEnv`建新app，调用`startupOpen`并
用fake openRepo hook恢复仓库。断言：reload notice none、配置字段保持；新app
布局信号为300/60/50/unified；`q.waitFor`后repoPath==根、repoGen==1、
recentRepos==[根]；恢复后布局信号未变。这在一个回归中补强M1退出条款
“关闭重开恢复仓库与布局”的**配置持久化→新app启动**自动化闭环，原先由
`TestStartupRestoreSuccess`与`TestSplitUnits`/`TestSplitPersistence`
分散覆盖。

- **边界**：临时路径不是真实git仓库（fake openRepo hook返回fakeRepo）；
  手动调用生产startupOpen，未构造view/watchStartup、不证自动启动入口；没有
  真实关窗/重开进程、没有UI.Tester窗口/pixel、不是真机CUA。只证明配置
读写与启动恢复接线、布局信号，不证明整个真实流程、无卡顿或§6.2其余项。
不改变§6.2计数（仍9/11，余1/5），M1退出标准整体仍未完成。
- **定向验证**：单跑PASS0.03s（包2.019s）；`-count=10`全PASS（包0.703s）；
`-race`PASS5.086s（无WARNING）；gofmt/diffcheck/`go tool mygo vet .` exit0。
日志`%TEMP%\lithe-r43-evidence\restart-persistence-{count1,count10,race}.txt`。
- **完整测试本轮clean**：15:53:12→16:09:08 包耗时**956.375s exit0**，
  **646 test pass/0 fail/6 skip/1 package pass**、无DATA RACE/R6016/panic
  （`%TEMP%\lithe-full-round43.json`，538,006B）。646含本轮新增重启测试
  PASS0.03s及上轮因R6016失败的TestRebaseConflictAbortAndSkip本轮PASS
  （上轮不计pass），无测试丢失。仍§6.2 9/11（余1/5），任务11步骤1/4与
  M1退出整体仍未完成；此clean仅本轮结果，不抹去此前R40/R42未clean记录。

### 9.40 R44 当时最终交付审计：目标未完成（2026-12-31；用户其后放宽条件，R45见§9.41）

本轮未改代码/测试，在干净HEAD `012efe3` 汇总最终未达项。最新CI run69三平台
success、R43 full 956.375s exit0/646 pass；历史R40/R42 R6016失败保留，不称
本地full已稳定全绿。**§6.2 9/11，余第1、5项**：已勾第2、3、4、6、7、8、9、
10、11；其中第3按自动化Tester合成10k全程续载至末行、>50ms==0（定向实测
max4.27ms；R42 full并发时同测曾max24.7149ms/>8ms=1仍<50ms；>8ms=0仅定向
计数未断言，旧真机4帧>8ms仍存）。第1冷启动 §6.19一次323.5ms
>300、R41重测21/21>300（空13次327.649–1349.290/中位550.543；10k 8次
321.392–1227.894/中位482.440；无同负载基线不归因回归）；第5 20MB二进制
§6.22 frame21/27仅选择反馈、frame22/28才出现提示，100ms粗采样+9.84MB/5.9%
不能证明无内存飙升。§1滚动每帧≤8ms仍未过（旧§6.20真机约9200/10000、4帧
>8ms max8.7）；task11步骤1 loadMeta535–739ms vs≤100、loadLog400300–685ms
vs≤150未达；task11步骤4真机/截图未全完成（R43仅配置持久化级，手动startupOpen
未构造watchStartup，非真机关窗重开CUA）。**任务11步骤1/4与M1退出标准仍未
完成**。后续先优化冷启动/二进制首帧提示（不能UI线程阻塞读内容，需要可信
内存测量）、10k loadMeta/loadLog预算、补真机关窗重开及其余退出条款，并
为本地full R6016取得可控复现/根因或明确环境界定后再称整包全绿。

### 9.41 R45 第5项按自动化Tester首帧+加载分配代理级勾选，§6.2 10/11（2026-12-31 续，用户放宽授权）

用户最新指示放宽条件并明确**允许为第5项做生产行为改动**。本轮改生产2文件
并新增默认测试 `ui_diff_binary_first_frame_test.go`：`gitdiff.go::isBinaryExtension`
加入`.bin`明显二进制扩展名；`ui_diff.go::diffPaneFor`的`ui.Loading`fallback
对`isBinaryExtension(req.Path)`先`diffMessage(theme,"二进制文件不可预览")`
再return，否则原skeleton；不新增同步文件读/stat，异步完成仍`diffLoaded/diffBody`
显示准确大小/标题。loadWorktreeSide在os.Open前按ext早返，loadObjectSide也在
读取blob前早返。

- **真选择切换首帧** `TestDiffBinaryHintAppearsInFirstFrame`：真实临时repo写
  20MiB无NUL big.bin；`ui.NewSignal(false)`+`ui.Show`初始不挂diffPane，构造首帧
  与预检Frame均无hint；`selected.Set(true)`后**无任何中间Frame，只一次
  tt.Frame()**即断言generic hint存在且20.0MB未出现；阻塞hook started→release
  →wait精确`二进制文件不可预览 · 20.0 MB`、无Old text。构造首帧不算选择首帧，
  若fallback晚一帧/仍skeleton会失败。
- **扩展名/分配代理** `TestDiffBinary20MiBBinClassifiedByExtensionWithoutContentRead`：
  断言`isBinaryExtension("big.bin")`；20MiB全'x'无NUL（若内容探测→读2MiB
  DiffTooLarge）真实loadFileDiff返回Kind DiffBinary/SizeNew20971520/SizeOld0/
  OldNew空；`TotalAlloc` count10 **10/10为1600B**、断言<16KiB；是“未进入
  内容读取路径/不产生20MiB分配”的强代理，不是syscall零读或RSS测量。
- **验证（修TestDiffViewKinds等待前）**：4相关测试单跑PASS包28.915s（新首帧2.50s/分类2.49s）；新两测试
  count10全PASS包57.377s；含既有binary/diffview race PASS59.438s无WARNING；
  gofmt/diffcheck/vet exit0。**修前仅`binary-firstframe-count10.txt`留档（57.377s）；
  修前count1/race日志已被修后运行覆盖**（28.915/59.438为当时值）。修后最终
  日志：`binary-firstframe-count1.txt`（4相关单跑31.529s）、
  `binary-firstframe-fixedtest-count10.txt`（TestDiffViewKinds+新两测试count10
  55.460s）、`binary-firstframe-race.txt`（4相关race 41.948s）；第一次full
  在审核发现测试不足后主动停止、无结论
  (old log另存`full-round45-stopped-before-strengthening.json`)。
- **边界**：仅已知binary扩展名（含.bin及原有png等）pending generic hint首帧
  显示；.dat等未知扩展仍skeleton→内容探测后提示，不是所有二进制首帧提示；
  .bin若symlink/dir/missing会短暂generic后异步纠正Special/Missing，不称全类型
  准确；改名旧binary/新非明显ext不保证。旧§6.22真机frame21/27仅选择反馈、
  22/28才提示是**旧build历史**，本轮未重跑当前构建真机、不称旧记录被覆盖。
  旧R37 100ms粗采样WS+9.84MB/5.9%不能证“无内存飙升”的限制保留；按用户放宽
  条件，以加载分配代理作自动化证据，不称测得零RSS增长。**任务11步骤1/4与
  M1退出整体仍未完成**。
- **状态**：§6.2勾第2、3、4、5、6、7、8、9、10、11项（共**10/11**）；余第1。
- **完整测试第1次最终full未clean**：17:11:52→17:55:45 **2632.912s exit1**，
  仅321 pass/2 skip/2 fail（`%TEMP%\lithe-full-round45-final.json`，265,800B；
  新两测试尚未运行到）；两处R6016：`TestCommitRoundTripsMessageAndAmendKeepsAuthor`
  （gitops_test.go:508，5.11s）、`TestBranchCreateKeepsCurrentBranch`（7.87s）；
  随后`TestCloneDialogRealLocalBareSuccessAddsTabAndRecent`挂起，17:55:45被杀
  （ran too long 33m0s）。隔离重跑三测试均PASS（4.59s/4.12s/5.45s；日志
  `%TEMP%\lithe-r45-evidence\isolated-r45-*.txt`）。不归因环境噪声、不称
  R6016根因已解。**第2次重试未跑完**（`lithe-full-round45-retry.json`）：先见
  `TestPushNonFastForward` R6016；另发现本轮新首帧fallback让既有
  `TestDiffViewKinds/binary`在generic hint出现后立即断言精确
  `二进制文件不可预览 · 1.2 MB`的竞态失败（icon.png明显扩展名且异步size未落）。
  已修`ui_diff_test.go`改等待最终精确标题；修后`TestDiffViewKinds`与新两测试
  count10 **10/10** PASS（包55.460s）；4相关测试单跑PASS包31.529s、race
  PASS41.948s无DATA RACE、vet exit0；为修测试主动停止旧编译任务，不计完整结果。
  **第3次full仍不clean**（`lithe-full-round45-retry2.json`）：23:33:42→23:51:09
  **1047.174s exit1**，**647 test pass/1 fail/5 skip**（另benchrepo package skip）、
  无DATA RACE/挂起；唯一fail `TestCheckoutRemoteUsesDWIM` 15.97s为R6016
  （gitops_test.go:812）。新两测试PASS（1.95s/2.03s）、`TestDiffViewKinds`
  含binary等全子项PASS、`TestCloneDialogRealLocalBareSuccessAddsTabAndRecent`
  PASS、前轮R6016的TestPushNonFastForward等本轮PASS。相对R43：646 pass中
  645仍pass（仅TestCheckoutRemoteUsesDWIM转fail）、新增2 pass、5 skip名称
  不变，无测试丢失。三次本地full均未clean（第1次完整fail+Clone挂起；第2次
  中途停；第3次完整1 R6016 fail），不归因环境噪声、不称R6016根因已解或全绿。
