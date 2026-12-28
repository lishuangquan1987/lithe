# 开发指南

> 面向参与 Lithe 开发与提交 PR 的贡献者。开始前请先读 [架构设计](architecture.md) 与 [性能设计](performance.md)。
> 最后更新：2026-12-28

## 1. 环境要求

| 工具 | 版本 | 说明 |
|---|---|---|
| Go | 1.27+ | `go.mod` 中声明 |
| git | 2.30+（建议最新） | 运行时引擎；开发测试也会用到 |
| MyGo CLI | 由 `go tool mygo` 自动使用 `go.mod` 中固定的版本 | 无需单独安装 |
| 操作系统 | Windows 10/11、macOS 12+、Linux（需 GTK3） | 纯原生 UI，无 WebView 依赖 |

首次拉取依赖：

```sh
go mod download
```

## 2. 常用命令

```sh
go tool mygo dev        # 热重载运行原生窗口（改 .go 自动重建重启）
go tool mygo dev -web   # 可选：浏览器中调试原生 UI（wasm）
go test ./...           # 全部测试（无窗口视图测试 + 逻辑测试）
go tool mygo vet .      # MyGo 专用静态检查（信号误读、元素误建等）
CGO_ENABLED=0 go test ./...
go tool mygo build      # 打包当前平台，产物在 build/
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64
```

说明：

- `go tool mygo dev` 的应用名是 `Lithe Dev`，数据与正式版隔离。
- 原生窗口按 `F12`（或 View → Toggle Developer Tools）打开 Inspector，可查看元素树、信号读一次（untracked）与每帧耗时。
- 设置环境变量 `MYGO_FRAME_STATS=1` 可打印超过 8 ms 的帧。

## 3. 目录结构

```text
lithe/
├── main.go              # 入口：窗口创建与根视图
├── main_test.go         # 无窗口视图测试
├── mygo.json            # 应用名、标识符、版本、构建配置
├── go.mod / go.sum      # 依赖与固定版本的 mygo CLI（tool 指令）
├── resources/icon.png   # 应用图标（1024×1024）
├── docs/                # 设计与开发文档
├── CHANGELOG.md
└── LICENSE
```

M1 将按 [架构设计 §7](architecture.md#7-目录与模块规划) 拆分为 `gitx*.go`、`ui_*.go` 等文件。**原则：解析与命令构造不依赖 `ui` 包**，可以脱离窗口做单元测试。

## 4. 编码约定

### 4.1 Go

- 使用 `gofmt`；导出符号写文档注释；错误用 `%w` 包装。
- 文件名小写下划线：`gitstatus.go`、`ui_sidebar.go`；平台差异用构建标签后缀（`_windows.go`、`_other.go`）。
- 禁止 `os/exec` 之外自己拼 shell 命令；禁止在参数里拼接用户输入（见 4.3）。

### 4.2 MyGo 界面（v1 信号模型）

写任何 `ui` 代码前，先确认以下要点（完整说明见模块文档 `docs/ui/views.md`、`data.md`、`list.md`）：

- 视图函数**只运行一次**；会变化的结构用 `ui.Show` / `ui.For` / `ui.DynamicOn`，长列表用 `ui.List`（必须给 `RowHeight` 或 `EstimatedRowHeight`）。
- 属性传信号、memo 或函数即可建立绑定；组件体里不要裸读 `.Get()`（读一次不会更新），有意只读一次用 `.Peek()`。
- 只在事件处理器和 `ui.Watch` 的 apply 中写信号；不要在绑定、memo、`ui.Effect` 中写。
- 异步加载用 `ui.NewAsync(source, fetch)`，配合 `ui.Loading` / `ui.Errored`；fetch 里用传入的 `ctx`。
- 后台 goroutine 改状态：先 `c := ui.Current()`，再 `c.Post(func(){ … })`。
- `ui.Element` 只在当前构建有效，不存进结构体；`Draw` 回调只画不跟随，读值用 `Peek`，变化时 `Repaint`。
- 样式用 `s.Of(...)` 组合复用；状态样式用 `s.Hover` / `s.Pressed` / `s.Selected` / `s.When`，不要用 hover 信号触发重建。
- 测试或 `go tool mygo vet .` 报告 untracked read / owned write / static effect 时，必须修复而不是忽略。

参考本机模块文档（随固定版本一致）：

```sh
go list -m -f '{{.Dir}}' github.com/egoist/mygo   # 查看 docs/ui/*.md
go doc github.com/egoist/mygo/ui.List
```

### 4.3 Git 调用约定（强制）

- 统一走 `gitx` 执行器：`exec.CommandContext(ctx, "git", args...)`，**不经过 shell**；路径参数前加 `--`。
- 读取命令带 `--no-pager`、`GIT_TERMINAL_PROMPT=0`、`GIT_OPTIONAL_LOCKS=0`；写命令带 `GIT_TERMINAL_PROMPT=0`、`GIT_MERGE_AUTOEDIT=no`；统一 `LC_ALL=C`。
- 解析一律使用机器可读格式（`--porcelain=v2 -z`、`for-each-ref --format=…`、自定义 `--format`），**禁止**解析人类可读输出。
- 单次读文件 / 读 blob 上限 2 MiB；错误输出保留 ≤ 64 KiB；日志单批 400 条。
- 所有写操作经服务层串行队列；操作成功统一 `refreshRev++`，不在各处自行刷新。
- 不直接读写 `.git` 目录下的文件（`HEAD`、`index` 等），一律通过 git 命令。
- 新增 git 子命令前，先在 `gitstatus_test.go` / 对应测试里用真实 git 验证输出格式假设。

### 4.4 错误与提示

- 面向用户的关键提示使用中文（M2 起支持英文），代码标识符与日志用英文。
- 错误展示结构：**发生了什么**（一句话）+ **git 原文**（可滚动、可复制）+ 建议下一步（有则给）。
- 危险按钮使用 Danger 样式；确认文案写清后果（例如“将丢弃 README.md 在本次修改中尚未提交的内容”）。

### 4.5 界面规范

- 颜色只用主题色板（`s.Palette.*`、`s.LightDark(浅, 深)`），不写死浅色/深色值。
- 尺寸单位 DIP；列表固定行高 28–30；正文 13，次要信息 12，标题 16–20。
- 图标用内嵌 SVG（Lucide 风格线框），与文字同色；仅图标按钮必须有 `Label` 与 `Tooltip`。
- 新增界面状态必须有空态/加载态/错误态。

## 5. 测试

```sh
go test ./...                    # 全部
go test -run TestParseStatus ./... -v
go test -race ./...              # 改动并发代码时（Windows 需 CGO，可用交叉环境或 CI）
go tool mygo vet .
```

要求：

- **解析/布局/写操作**：必须配真实 git 集成测试（`t.TempDir()` 建临时仓库，`git -C` 执行后调用被测函数断言）。
- **界面**：关键视图配 `ui.NewTester` 测试（查找文本/元素、点击、输入、推进虚拟时钟），并断言 `tt.Untracked()`、`tt.StaticEffects()` 为空。
- **性能相关改动**：附基准或 `Stats()` 计数断言（例如“切换选中不新建行”）。
- 新 bug 修复先写失败测试再修。

## 6. 提交与协作

- 分支：`main` 为稳定分支；功能分支 `feat/…`、修复 `fix/…`、文档 `docs/…`。
- 提交信息遵循 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/)：

  ```text
  feat(history): draw commit graph lanes in commit list
  fix(status): parse renamed paths separated by NUL
  docs(perf): add M1 refresh budget
  ```

- 常用 scope：`git`, `status`, `graph`, `ui`, `sidebar`, `workcopy`, `history`, `diff`, `perf`, `docs`。
- 每个 PR 需说明：动机、行为变化、验证方式（测试命令 / 截图 / 性能数据）；界面改动附浅色与深色截图。
- 文档先行：行为或架构变化时同一 PR 更新 `docs/` 与 `CHANGELOG.md` 的 `[Unreleased]`。

## 7. 完成定义（DoD）

- [ ] `go test ./...` 与 `go tool mygo vet .` 通过（`CGO_ENABLED=0`）。
- [ ] 新逻辑有测试；界面改动在浅色/深色下自查，并附截图。
- [ ] 不引入主线程阻塞、无界读取或未去抖的刷新（对照性能硬规则 1–12）。
- [ ] 错误路径有可读提示与恢复方式。
- [ ] 相关文档、CHANGELOG 已更新。

## 8. 排障

| 现象 | 排查 |
|---|---|
| `mygo dev` 启动失败 | `go tool mygo doctor`；确认 Go 版本与网络可拉依赖 |
| 窗口首帧空白或报错 | 看终端日志；确认 `Content: ui.View(...)` 且视图里没有在 goroutine 中创建元素 |
| 测试报 untracked read | 某个信号在绑定外被 `.Get()`；改用绑定、函数属性或 `Peek()` |
| 列表滚动卡 | 是否用了 `ui.ScrollView` 全量构建？改用 `ui.List` + `RowHeight` |
| 界面在 git 操作时卡住 | 检查是否在处理器里直接执行了 git；改走服务层 goroutine |
| 中文路径状态错乱 | 检查解析是否用了 `-z` 与 `core.quotepath=false`，并补单测 |
