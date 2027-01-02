# 开发指南

> 面向参与 Lithe 开发与提交 PR 的贡献者。开始前请先读[架构设计](architecture.md)、[数据模型](data-model.md)、[交互规格](interactions.md)与[性能设计](performance.md)；配置与持久化约定见[持久化设计](persistence.md)。
> 最后更新：2026-12-29

## 1. 环境要求

| 工具 | 版本 | 说明 |
|---|---|---|
| Go | 1.27+ | `go.mod` 中声明 |
| git | 2.30+（建议最新） | 运行时引擎；开发测试也会用到 |
| MyGo CLI | 由 `go tool mygo` 自动使用 `go.mod` 中固定的版本 | 无需单独安装 |
| mygo-antdesign | `github.com/lishuangquan1987/mygo-antdesign/v2`：`v2.0.3` | Ant Design 风格控件库；版本固定见 §6.1 |
| fsnotify | `github.com/fsnotify/fsnotify v1.10.1` | 工作区文件监听（三端显式递归，10,000 目录上限）；版本固定见 §6.1 |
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
go mod tidy             # 仅依赖变更后：整理 go.mod/go.sum，完成后核对 go.sum
```

说明：

- `go tool mygo dev` 的应用名是 `Lithe Dev`，数据与正式版隔离。
- 原生窗口按 `F12`（或 View → Toggle Developer Tools）打开 Inspector，可查看元素树、信号读一次（untracked）与每帧耗时。
- 设置环境变量 `MYGO_FRAME_STATS=1` 可打印超过 8 ms 的帧。
- 开发/测试时设置 `LITHE_CONFIG_DIR=/tmp/lithe-dev` 可隔离配置，避免改动真实配置；单元测试一律使用临时目录。配置结构与默认值见[持久化设计](persistence.md)。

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

- 统一走 `gitx` 执行器：`exec.CommandContext(ctx, "git", args...)`，**不经过 shell**；所有 git 调用设置 `GIT_LITERAL_PATHSPECS=1`，路径参数前加 `--`，防止 `:(magic)` 与通配符展开。
- 读取命令带 `--no-pager`、`GIT_TERMINAL_PROMPT=0`、`GIT_OPTIONAL_LOCKS=0`；写命令带 `GIT_TERMINAL_PROMPT=0`、`GIT_MERGE_AUTOEDIT=no`；所有命令统一 `LC_ALL=C`、`GIT_LITERAL_PATHSPECS=1`。
- 解析一律使用机器可读格式（`--porcelain=v2 -z`、`for-each-ref --format=…`、自定义 `--format`），**禁止**解析人类可读输出。
- 诊断文本保留 ≤ 64 KiB（stderr，冲突类操作可并入 stdout；含截断提示）；结构化 `status`/`log` 成功输出上限 16 MiB，超限以 `ErrGit` 失败、绝不截断后解析；diff/blob 每侧读 2 MiB；日志单批 400 条。
- 所有写操作经服务层串行队列；无论成功失败都在返回后由应用层统一 `refreshRev++` 一次（失败也可能改变工作区），不在各处自行刷新。
- 不直接读写 `.git` 目录下的文件（`HEAD`、`index` 等），一律通过 git 命令。
- 新增 git 子命令前，先在 `gitstatus_test.go` / 对应测试里用真实 git 验证输出格式假设。

### 4.4 错误与提示

- 面向用户的关键提示使用中文（M2 起支持英文），代码标识符与日志用英文。
- 错误展示结构：**发生了什么**（一句话）+ **git 原文**（可滚动、可复制）+ 建议下一步（有则给）。
- 危险按钮使用 Danger 样式；确认文案写清后果（例如“将丢弃 README.md 在本次修改中尚未提交的内容”）。

### 4.5 界面规范

- 颜色只用主题色板（`s.Palette.*`、`s.LightDark(浅, 深)`），不写死浅色/深色值。
- 尺寸单位 DIP；列表固定行高 28–30；正文 13，次要信息 12，标题 16–20。
- 图标一律用 ant 内置图标（`ant.Icon` 与图标常量，见架构 §3.1），与文字同色，不引入第二套图标库；仅提交图节点/连线等特殊图形用 `Painter` 绘制；仅图标按钮必须有 `Label` 与 `Tooltip`。
- 新增界面状态必须有空态/加载态/错误态（清单见交互规格 §10）。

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

### 5.1 CI（已配置）

推送和拉取请求由 [CI 工作流](https://github.com/lishuangquan1987/lithe/blob/m1-everyday-mvp/.github/workflows/ci.yml) 检查：

- Ubuntu、macOS、Windows 三个 runner 均运行 `go test ./...` 和 `go tool mygo vet .`（无窗口视图测试不依赖显示服务）；Ubuntu 额外安装 GTK3 开发包。
- 三个平台还会运行 `CGO_ENABLED=0 go test ./...`；`go test -race ./...` 只在 Ubuntu 运行。
- Go 版本从 `go.mod` 读取；`git` 用 runner 自带版本。三个平台的任务相互独立，一个平台的完成状态不代表其余平台；以具体提交的 [Actions 运行结果](https://github.com/lishuangquan1987/lithe/actions) 为准。

历史示例：[`9136cc2` 的 Windows、Ubuntu、macOS CI 运行](https://github.com/lishuangquan1987/lithe/actions/runs/53200434357) 均成功：三端普通测试、vet 和禁用 CGO 的测试通过，Ubuntu 的竞态测试通过；另外两端的竞态测试按配置跳过。这只代表该提交的自动化检查，不代替真机人工验收或性能预算。

当前状态（2027-01-02）：正式 `main` 的 `d413de4` 已将 MyGo 升至 `v1.0.0-beta.20`，采用上游 #5029/#5030、#5037 的布局修复；原 `TestHunkPatchErrorRetries` 偶发失败已不再复现（压力 4800 pass / 0 fail，本地全量 764 pass / 0 fail / 6 skip、无 DATA RACE，独立审核通过）。该提交的真实 CI [run 53316934005](https://github.com/lishuangquan1987/lithe/actions/runs/53316934005) 最终 completed/failure：Ubuntu、Windows 成功，macOS job 被取消、未产生运行结果，不能记为三端全绿。同一份 Go 代码的文档提交 `9ebfce1` 的 [run 53319396203](https://github.com/lishuangquan1987/lithe/actions/runs/53319396203) 随后 completed/success（Ubuntu 含 race、Windows、macOS），补足了 macOS 覆盖；不要用旧提交的失败记录推断当前 `main` 仍受该布局阻断；进度与证据见[验收状态](acceptance/m1/manual-status.md)。

测试需要真实 `git` 与临时目录，不访问网络（网络类测试用本地裸仓库做远端）。

## 6. UI 组件库：mygo-antdesign v2

Lithe 的界面控件统一来自 [mygo-antdesign](https://github.com/lishuangquan1987/mygo-antdesign) 的 **v2 线**（Ant Design 6.7.2 视觉与 Token，适配 MyGo v1 信号模型）。

### 6.1 依赖与固定版本

| 项 | 值 |
|---|---|
| Go 模块 | `github.com/lishuangquan1987/mygo-antdesign/v2` |
| 导入包 | `github.com/lishuangquan1987/mygo-antdesign/v2/ant`（唯一公开包） |
| 当前固定版本 | `v2.0.3`（本项目锁定 ant `v2.0.3`；其 `go.mod` 仍声明 MyGo `beta.19`，Lithe 通过 MVS 选用 `beta.20`） |
| 配套 MyGo | `github.com/egoist/mygo v1.0.0-beta.20`（Lithe `go.mod` 固定；ant `v2.0.3` 的 `go.mod` 声明 `beta.19`） |
| 文件监听模块 | `github.com/fsnotify/fsnotify` |
| 文件监听固定版本 | `v1.10.1`（Windows ReadDirectoryChangesW / Linux inotify / macOS kqueue；三端显式递归，共用 10,000 目录上限） |

- `mygo-antdesign` 与 `fsnotify` 在 M1 任务 1 加入 `go.mod`，使用上表固定版本；不要手改模块缓存（`GOMODCACHE`），只用 `go get`/`go mod tidy`，完成后核对 `go.sum`。升级后，Stash 分栏测试从旧 `Tester.Access` 迁移到 MyGo 的 `Tester.AccessAll`，读取 `RoleSplitter`、`Value` 与 `Bounds.Center`；其他测试和主题行为并未因此自动改变。

**关于版本，务必知道：**

- 旧的 `v2.0.0` tag 曾因 `samples/testdata/golden/` 下的中文标点文件名而不能作为 Go 模块拉取；当前固定正式的 `v2.0.3`，不再依赖旧伪版本。
- 更新已有锁定版本的推荐方式（读取 `go.mod` 后核对 `go.sum`）：

  ```sh
  go get github.com/lishuangquan1987/mygo-antdesign/v2@v2.0.3 github.com/egoist/mygo@v1.0.0-beta.20
  ```

- 后续升级：改 `go.mod` → 读库的 `CHANGELOG.md` 与 MyGo 的迁移说明 → `go build` / `go test` → 按亮/暗 × 紧凑密度走查界面 → 更新本节版本号。
- v2 与 v1 是两条互不兼容的线（v1 绑定 MyGo v0.11.1），**不要**导入不带 `/v2` 的旧路径。

### 6.2 使用约定

- **控件优先用 ant**：按钮、输入、选择、复选、开关、分段/标签页、下拉、树、弹窗、抽屉、消息、空态、骨架屏等一律使用 ant 对应控件；列表用 `ant.List`（底层为虚拟化 `ui.List`，签名一致并返回 `*ui.ListElement`），固定行高。
- **只有专用区域直接用 MyGo**：提交图泳道、`ui/editor.DiffView`、少量自绘行。颜色与间距取 ant 主题 Token（`ui.Current().Theme().Space(n)`、`s.Palette.*` 等），不写死色值。
- **主题初始化**：根视图调用一次

  ```go
  ant.Apply(ant.Light(ant.WithDensity(ant.Compact))) // 或 ant.Dark(...)
  ```

- **主题应用与运行时切换**：当前 Lithe 仍只启动应用一次：构建根视图时用 `ant.Apply(themeToken(...))`，`system` 取启动时亮暗、`light`/`dark` 为固定值，修改需重启。`themeToken` 始终带 `ant.WithDensity(ant.Compact)`，`followSystemPreferences=true` 才追加 `ant.WithFollowSystem()`；它只叠加强调色/高对比度/文字缩放偏好，不是亮暗信号。MyGo 1.0（当前 beta.20）已有响应式 `Context.Theme()`、`SetThemes` 和 `Preferences`，**不是缺少上游 API**；Lithe 尚未接入，不能声称实时跟随已实现。后续接入应重做 ant 控件的度量/派生色，不能只再次调用 `Apply`，也不引入轮询。
- **图标**：使用 ant 内置图标（`ant.Icon` 与图标常量），不引入第二套图标库。
- **反馈**：短消息用 `Message`，失败详情与确认统一用 `Modal`（不使用 `Notify` / `Popconfirm`）；不再手写底部 Toast 组件。
- **Locale**：默认简体中文；M2 用 `ant.SetLocale` 切换英文。
- **常见坑**：
  - 信号只在视图/组件体内创建一次，不要在绑定或事件处理器的重跑路径里创建 `ui.NewSignal`。
  - ant v2 中传入的静态切片变化不会自动刷新控件；需要 `*ui.Signal[[]T]` 或 `ui.Dynamic` 重建。
  - 不要在 `Draw` 回调里换主题或重建视图。
  - 局部主题 `ant.Sub(...)` 仅用于预览（如设置页亮/暗对照），主界面一律 `ant.Apply`。

参考：库仓库的 `README.zh-CN.md`、`docs/design/04-theme-system.md`（主题与运行时切换）、`docs/design/15-v2-migration.md`（v2 API 差异与绑定签名）、`docs/guides/faq.md`。

## 7. 提交与协作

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

## 8. 完成定义（DoD）

- [ ] `go test ./...` 与 `go tool mygo vet .` 通过（`CGO_ENABLED=0`）。
- [ ] 新逻辑有测试；界面改动在浅色/深色下自查，并附截图。
- [ ] 不引入主线程阻塞、无界读取或未去抖的刷新（对照性能硬规则 1–14）。
- [ ] 错误路径有可读提示与恢复方式。
- [ ] 相关文档、CHANGELOG 已更新。

## 9. 排障

| 现象 | 排查 |
|---|---|
| `mygo dev` 启动失败 | `go tool mygo doctor`；确认 Go 版本与网络可拉依赖 |
| 窗口首帧空白或报错 | 看终端日志；确认 `Content: ui.View(...)` 且视图里没有在 goroutine 中创建元素 |
| 测试报 untracked read | 某个信号在绑定外被 `.Get()`；改用绑定、函数属性或 `Peek()` |
| 列表滚动卡 | 是否用了 `ui.ScrollView` 全量构建？改用 `ui.List` + `RowHeight` |
| 界面在 git 操作时卡住 | 检查是否在处理器里直接执行了 git；改走服务层 goroutine |
| 中文路径状态错乱 | 检查解析是否用了 `-z` 与 `core.quotepath=false`，并补单测 |
| `go get .../mygo-antdesign/v2@v2.0.0` 报 `malformed file path ... invalid char` | 旧 tag 含不可打包的中文标点文件名；改用 §6.1 的正式版本 `v2.0.3`，不要切回旧伪版本 |
| 运行时调用 `ant.Apply` 后界面没换肤（M2 运行时切换） | v2 需配合根视图重建（`themeRev` + `ui.DynamicOn`），见 §6.2 |
| ant 控件不随切片变化刷新 | 改为 `*ui.Signal[[]T]` 或用 `ui.Dynamic` 重建该区域 |
| 外部改动后界面约 3 s 才刷新 | 正常：文件监听尾部去抖默认 3 s（`watch.debounceMs`）；手动刷新/窗口聚焦/自身写操作是立即刷新。见[架构 §4.5](architecture.md#45-文件监听与刷新调度) |
| 配置文件异常后启动回到默认 | 看配置目录下是否有 `config.json.bak-*`；结构见[持久化设计](persistence.md) |
| 写操作报 `index.lock` 占用 | 另一个 git 进程正在操作该仓库；等其结束或由用户手动删除锁文件，Lithe 不自动删锁 |
