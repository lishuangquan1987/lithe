# 架构设计

> 本文描述 Lithe 的整体分层、状态与数据流、Git 命令层规范与关键算法。
> 最后更新：2026-12-29 · 状态：M0 设计稿（M1 实施时按本文落地，若实现有偏差以代码与文档同步更新为准）
>
> **2026-12-29 SourceTree parity 修订**：用户确认以 SourceTree 3.4.30 的布局与
> 操作习惯为当前交付范围，保留 ant 视觉。当前有效交互/类型/命令参数以
> [interactions.md](interactions.md)、[data-model.md](data-model.md) 与
> [parity 实施计划](superpowers/plans/2026-12-29-sourcetree-parity.md) 为准。
> 本文中仍以旧 M1 单 ref 日志、只读操作横幅、直接一键 pull/push 描述的段落是
> 历史实现说明；其 parity 替换为 `HistoryQuery` 全分支查询、`Meta.Ops` 继续/
> 中止/跳过按钮、参数构造器与对话框（任务 3/5/8/9），实现时同步改代码。

## 1. 总览

Lithe 是一个**单进程、单二进制**的桌面应用，由四层组成：

```text
┌──────────────────────────── UI 线程（MyGo 主线程，GPU 原生绘制）────────────────────────────┐
│                                                                                            │
│   App 状态（Signals：当前仓库、侧栏选择、选中提交/文件、差异模式、刷新代际…）                   │
│        │ 读（绑定）                                  ▲ 写（Post，仅主线程）                    │
│        ▼                                            │                                       │
│   视图组件（只运行一次）                          事件处理器（OnClick / 快捷键 / 菜单 / 对话框）│
│   ant 控件（Button/Input/Modal/Message/List…）· ui.Split · ui.DiffView · 提交图自绘   │
│                                                                                            │
└───────────────────────────────────────┬────────────────────────────────────────────────────┘
                                        │ 发起命令（携带 context，可取消）
┌───────────────────────────────────────▼────────────────────────────────────────────────────┐
│                                  Git 服务层（后台 goroutine）                               │
│                                                                                            │
│   只读任务：可并发（meta / log / commit detail / file diff），结果按代际与键校验              │
│   写入任务：串行队列（stage / commit / checkout / fetch / pull / push / merge / stash…）       │
│                                                                                            │
│   git 执行器：参数数组调用 · 环境收紧 · 输出限额 · 错误归类 · 禁止交互提示                     │
└───────────────────────────────────────┬────────────────────────────────────────────────────┘
                                        ▼
                          系统 git 可执行文件  ──►  本地仓库 / 远程
```

核心约束只有一句话：**UI 线程只做“读状态、画界面、处理输入”；一切慢活交给 Git 服务层。**

支持范围：**只支持 Git**（不实现 Mercurial/SVN 等版本控制及跨 VCS 抽象）；系统 `git` 是唯一仓库引擎。

## 2. 技术选型

| 选择 | 理由 | 代价与对策 |
|---|---|---|
| **MyGo 原生 UI** | 保留式视图 + 细粒度信号，GPU 直接绘制；无 WebView、无 JS 运行时；空闲零绘制；内置虚拟化列表、可拖分栏、代码级 DiffView | 生态与组件不如 Web 丰富；用内置控件与少量自绘（提交图用 `Draw` 回调）补齐 |
| **mygo-antdesign v2 组件库** | MyGo v1 原生 UI 的 Ant Design 风格控件库（`.../mygo-antdesign/v2/ant`，139 个控件构造函数）：Token 驱动、亮/暗、紧凑密度、默认中文 Locale、`ant.List` 保持底层 `ui.List` 虚拟化；视觉与交互对齐 Ant Design 6.7.2，省去大量自造控件 | v2 仍在快速迭代；`v2.0.0` tag 暂不可作为 Go 模块拉取（见 §3.1）；固定伪版本、升级时重跑视觉验收 |
| **Go 1.27+** | 单语言全栈；`CGO_ENABLED=0` 可交叉编译三端；并发模型简单 | — |
| **系统 `git` 作为引擎** | 与用户终端行为 100% 一致；自动兼容 hooks、config、凭据助手、LFS、签名、新特性；无需维护对象库 | 需要 fork 进程与解析文本；对策见 §5：机器格式、限额、并发规范、结果校验 |
| **不引入 go-git / libgit2** | 前者对复杂操作（rebase/merge 策略）覆盖有限；后者引入 CGO 与构建复杂度 | — |

当前 `go.mod` 固定 `github.com/egoist/mygo v1.0.0-beta.14`，升级时需按其迁移说明逐项核对。

## 3. MyGo 编程模型要点（团队约定）

MyGo v1 的界面是“**视图只运行一次，状态靠信号驱动**”。写代码前必须记住：

1. **视图是普通函数，只运行一次**：在视图函数体里直接 `if`/`for` 只执行一次；会变化的结构用 `ui.Show`、`ui.For`、`ui.DynamicOn`；长列表用 `ui.List`（只创建可见行）。
2. **状态是信号**：`ui.NewSignal` / `ui.NewSignalFunc`（切片、map）；跨组件、跨生命周期的状态放在 App 模型里，组件内短命状态再放组件内。
3. **属性即绑定**：`ui.Text(sig)`、`.Style(s.Width(w))`、`.Disabled(func() bool {…})` 会自动跟随；在组件体里裸读 `sig.Get()` 只会读一次，开发模式与测试会报告为 untracked read。
4. **只在事件处理器和 `ui.Watch` 的 apply 中写信号**；绑定、memo、`Effect` 中不能写。
5. **异步数据用 `ui.NewAsync`**：`source` 在主线程读取输入作为 key，`fetch` 在独立 goroutine 执行并自动随 key 变化或组件销毁而取消；配合 `ui.Loading` / `ui.Errored` 处理首次加载与失败。
6. **跨 goroutine 写状态**：取 `c := ui.Current()` 后在 goroutine 中 `c.Post(func(){ … })`；元素（`ui.Element`）只在本次构建有效，不能存进全局状态；`Draw` 回调只画不跟随信号，读取用 `Peek` 并显式 `Repaint`。
7. **异步值、memo 的归属**：memo/async 属于创建它的组件；跨分支共享的数据放在外层组件或 App 模型。

自检工具：`go tool mygo vet .`、`tt.Untracked()`、`tt.StaticEffects()`、`tt.OwnedWrites()`、`MYGO_FRAME_STATS=1`、窗口内 Inspector。

### 3.1 UI 组件库：mygo-antdesign v2

**引入方式**

```go
import "github.com/lishuangquan1987/mygo-antdesign/v2/ant"
```

- 唯一公开包是 `ant`（主题、控件、图标、缺口控件都在其中）；不要导入 `internal/...`。
- 依赖固定为 `github.com/lishuangquan1987/mygo-antdesign/v2 v2.0.1-0.20261228133457-27204d15a4ac`（`main` 分支 2026-12-28 的提交），与项目当前固定的 MyGo `v1.0.0-beta.14` 已实测可共同编译。
- **不要使用** `v2.0.0` tag：该 tag 的 `samples/testdata/golden/` 下含全角括号/顿号文件名，Go 在生成模块 zip 时报 `malformed file path ... invalid char`，无法 `go get`。`main` 已改为 ASCII 文件名；上游发布下一个可用 tag（如 `v2.0.1`）后升级，并重跑视觉验收。
- 两条版本线不可混用：v2 对应 MyGo v1.x（信号模型）；v1.x 是 MyGo v0.11.1 的冻结线，不适用于本项目。

**使用边界**

| 区域 | 用什么 | 说明 |
|---|---|---|
| 通用控件 | **ant 控件优先** | 按钮、输入框、选择、复选框、开关、分段/标签页、下拉、树、弹窗、抽屉、消息、空态、骨架屏等一律用 ant 对应控件，不重复手写 |
| 列表 | `ant.List` | 是对 `ui.List` 的 antd 皮肤封装，签名同数据驱动并同样只构建可见行；提交列表、文件列表、stash 列表都基于它 |
| 提交图泳道、差异视图 | MyGo 原生能力 | 提交图用固定高度的行 + `Draw` 自绘；差异用 `ui/editor.DiffView`；颜色与间距取 ant 主题 Token（`t.Space(n)`、`s.Palette.*`） |
| 复杂表格 | `ant.Table` | 只在需要列排序/拖宽的场景使用；大批量只读列表优先 `ant.List` + 固定行高 |

**主题与密度**

- 启动时在根视图调用 `ant.Apply` 一次：Lithe 使用 **紧凑密度**（`ant.WithDensity(ant.Compact)`：Spacing 3 / Radius 4 / FontSize 13），匹配 Git 客户端的信息密度。亮/暗主题取 `ant.Light(...)` 或 `ant.Dark(...)`；M1 只在启动时应用一次：构建根视图前解析 `theme`（`system` 读取启动时的当前系统亮暗，`light`/`dark` 为固定主题），随后在根视图开头调用 `ant.Apply`。运行中不跟随系统变化、不切换，改主题需编辑配置并重启，也不得用定时轮询。
- 运行时切换（实时跟随系统外观、用户手动切换亮暗）在 M2 交付：MyGo `v1.0.0-beta.14` 不暴露系统外观变化通知，`ant.Apply` 又以 `SetTheme` 锁定主题；待 MyGo 上游提供外观信号后，采用 ant 库文档给出的最小方案——`ui.Watch` 监听主题信号 → `ant.Apply(next)` → 主题修订号 `themeRev++` → `ui.DynamicOn(themeRev, …)` 重建根视图。原因：ant 控件在构建期按 Token 计算度量与派生色，只调用 `Apply` 不会重算已建控件；重建只在切换瞬间发生一次，滚动位置等用独立信号或 `ui.ScrollState` 保留。
- 系统偏好：`followSystemPreferences` 默认 false；为 true 时根视图 token 在 Compact 后追加 `ant.WithFollowSystem()`，只叠加桌面强调色、高对比度、文字缩放等偏好，不提供亮暗变化通知（不得用它或轮询冒充实时跟随亮暗）；只在启动应用主题时读取，改值需重启。默认 false 保持 Ant 品牌主色；显式开启后桌面强调色会替换 Accent。
- `ant.Sub(theme)` 用于局部主题（如设置页里的亮/暗预览），不用于主界面。

**文案与图标**

- 默认简体中文 Locale；M2 增加英文时用 `ant.SetLocale` 切换，应用自有文案集中管理。
- 图标使用 ant 内置图标（`ant.Icon` 与图标常量）；不引入第二套图标库。仅提交图节点、分支线等特殊图形用 `Painter` 绘制。

**反馈形态统一**

| 场景 | ant 控件 |
|---|---|
| 操作成功等短消息 | `Message`（自动消失；Lithe 不使用 `Notify`） |
| 需要说明的失败 | `Modal`（完整 git 原文 + 复制按钮） |
| 破坏性操作确认 | `Modal`（危险确认；Lithe 统一用 Modal，不用 `Popconfirm`） |
| 侧栏/提交右键菜单 | `Dropdown` / `ContextMenu`（按库提供的菜单能力选择） |
| 无数据、首次加载 | `Empty`、`Result`、`Skeleton` |

## 4. 状态与数据流

### 4.1 两类状态

| 类别 | 例子 | 存放位置 |
|---|---|---|
| 会话/界面状态 | 当前仓库路径、最近仓库、侧栏选中项、选中提交哈希、选中文件键、差异布局（并排/统一）、分栏宽度、提交信息草稿、Amend 勾选、历史过滤词 | App 结构体中的信号（`ui.NewSignal`），跨视图共享、可持久化部分字段 |
| 仓库数据（服务端快照） | 仓库元信息（分支、ahead/behind、hasHead）、引用列表（本地/远程/标签/stash）、工作区变更列表、提交日志模型、提交详情、文件差异 | `ui.NewAsync` 在视图组件内创建，输入为 key（见 §4.2） |

原则：**仓库数据不做乐观更新**。所有写操作返回后（无论成功失败）统一 `refreshRev` 自增一次，触发重新取快照；失败也可能已经改变工作区（冲突、hooks、部分执行的 checkout），整份快照仍是唯一真相，界面只展示 git 的真实结果。

### 4.2 数据加载器与 key

| 加载器 | key | 内容 |
|---|---|---|
| `loadMeta` | `{repoGen, rev}` | 在后台一次完成：当前分支/HEAD、ahead-behind、全部引用、远程名称（`git remote` → `Meta.Remotes`）、stash 列表、`git status --porcelain=v2 -z` 解析出的变更、进行中操作状态；有 `.gitmodules` 时在四个并发读取完成后顺序读取它得到已知子模块路径，再读顶层 `git submodule status --` → `Meta.Submodules`（只读状态，见 §5.2）。结果为一个不可变 `Meta` 快照（字段见[数据模型 §3](data-model.md#3-工作区状态)）。 |
| `loadHistory` | `{repoGen, query, limit, rev}` | `HistoryQuery` 选择所有分支/当前分支/显式引用、显示远程分支、日期/祖先排序；`git log` 取最近 `limit` 条（首屏 400，触底 +400），解析后布局为 `LogModel{Query, Commits, HasMore, MaxLanes}`；作者过滤在已加载行上字面过滤，不触发 git。`loadLog` 仅保留为旧 ref 查询的兼容包装。`HasHead=false` 不发起请求；空仓库/分离 HEAD 的当前引用按默认空态或 HEAD 处理，不拿旧日志填新仓库。 |
| `loadCommitDetail` | `{repoGen, hash}` | 提交的变更文件列表（`git diff --name-status -z -M` 对第一父提交或根提交）与签名状态（有界 `git cat-file commit` 头扫描；有签名头时才 `git log -1 --format=%G?...`）。提交对象不可变，无需随 `rev` 刷新；签名结论按加载时本机 Git 配置，不缓存。只在选中详情时读取，不进入启动或日志列表路径。 |
| `loadDiffPatch` | `{repoGen, rev, 差异请求}` | 文本 unified diff（禁 `--no-ext-diff --no-textconv`，参数与 2 MiB 限额），返回 `DiffPatch`；hunk 指纹用于 `ApplyHunk`，不能按可变 index 应用 stale 补丁（交互 §4.2）。 |
| `loadFileDiff` | `{repoGen, rev, 差异请求}`（source/hash/path/origPath 等） | 某文件的旧/新文本（或“二进制/过大/不存在/特殊”标记，见[数据模型 §7](data-model.md#7-差异)）。差异缓存键另为 `{RepoGen, Rev, FileDiff.Key}`，见 §5.5。 |

- **文件身份与缓存键**：`FileDiff.Key` 只表示文件身份（[数据模型 §7](data-model.md#7-差异) 的三个定义，不含 `rev`）；差异文本的 LRU 缓存键为 `{RepoGen, Rev, FileDiff.Key}`。刷新使 `Rev` 变化而重新读取，但选中文件的 `FileDiff.Key` 不变；选中的 `Change.Key` 仍会因暂存状态改变而变化。
- **stale-while-revalidate**：key 变化时旧值继续显示直到新结果到达；`ui.IsPending` 用于显示轻量忙碌指示，避免每次刷新白屏。
- **代际校验**：刷新频繁时旧请求必须被丢弃。`ui.NewAsync` 自带“key 变化即取消并丢弃旧结果”；写操作的串行队列另带世代号，提交结果回到主线程前确认仍属当前仓库。
- **取消**：切换只读引用/页签、关闭窗口、选择变化时 `context.Context` 取消对应只读 `git` 进程（`exec.CommandContext`）。**页签切换不取消进行中的写**：写使用应用级 context，网络写派生独立 timeout/取消句柄；写所属页签切走后记录待刷新，切回时用真实 Meta；关闭正在写的页签禁用，详交互 §2.3。写任务 owner 用稳定 tabID（规范化路径）+ 激活 token 判定，不用已变化的 repoGen；当前仍是同一路径但 token 已变时只用**当前 repoGen** 刷新、不跑旧 token 的会话回调。`runCommitThenPush`（立即推送）是应用层两阶段任务：Commit 阶段无取消/无网络超时，成功后才派生网络 ctx/120s/取消；见计划任务 7。

### 4.3 App 级信号（M1 草案）

```text
repoPath        *ui.Signal[string]        // "" = 欢迎页
repoGen         *ui.Signal[int]           // 打开/切换仓库自增；异步 key 与监听事件都带它
recentRepos     *ui.SignalFunc[[]string]  // 最近仓库（MRU，最多 10 条，持久化，见持久化设计）
refreshRev      *ui.Signal[int]           // 自增 = 重新读取仓库快照
busyCount       *ui.Signal[int]           // 进行中的写操作数（串行队列，0 或 1）
busyLabel       *ui.Signal[string]        // 当前写操作名称（获取中… / 拉取中… / 推送中…）
busyCancel      func()                    // 取消句柄（App 字段，非信号；仅当前写操作可取消时非空）
sidebarPick     *ui.Signal[string]        // 侧栏选中行 ID：history / working / b:<fullName> / r:<fullName> / t:<fullName>（贮藏 st:<selector> 属 M2）
logQuery        *ui.Signal[string]        // 历史过滤词（内存态，不持久化）
selectedCommit  *ui.Signal[string]        // 历史选中的提交哈希
selectedWCFile  *ui.Signal[string]        // 工作区选中的文件 key（Change.Key）
selectedDetFile *ui.Signal[string]        // 提交详情选中的文件路径（Path）
diffLayout      *ui.Signal[string]        // "split" / "unified"（持久化）
sidebarWidth    *ui.Signal[float32]       // 侧栏宽度 DIP（持久化）
historySplit    *ui.Signal[float32]       // 历史列表占比 0–100（持久化）
workcopySplit   *ui.Signal[float32]       // 工作区左侧占比 0–100（持久化）
commitMessage   *ui.Signal[string]        // 提交信息草稿（按仓库，内存态）
amend           *ui.Signal[bool]          // 修订上次提交
```

- 非会话状态（`recentRepos`、布局比例、`diffLayout`、`watch` 等）的读写边界见[持久化设计](persistence.md)；M1 通过 `LITHE_CONFIG_DIR` 指定配置目录，测试不碰真实配置。
- **分栏信号单位**：`ui.Split`/`ui.SplitPercent`/`ui.SplitVerticalPercent` 的尺寸信号都是 `*ui.Signal[float32]`。`sidebarWidth` 是 DIP；`historySplit`/`workcopySplit` 是 0–100 的百分比（默认 45 / 48），分别传给 `ui.SplitVerticalPercent`/`ui.SplitPercent`。`Config` 中 `historySplit`/`workcopySplit` 仍为 `float64` 的 0–1 分数（默认 0.45 / 0.48）；启动读取时乘 100，拖动结束写配置时除 100，不要把 0.45 直接当百分比传给 Split。
- 选中态存 key 不存下标，刷新回落规则见[交互规格 §10](interactions.md)。
- parity 新增 signal：`openRepos`（已打开页签的顺序；当前活动页签继续由 `repoPath` 表示，`repoInfo` 只放当前仓库的 RepoInfo）、`historyAllBranches/historyShowRemote/historyOrder/historyAuthor`、`workcopyFilter/workcopyViewMode`、作者身份 async；schedule/队列/代际规则不变。`historyRef` 仅表示显式引用选择。每个 `repoTab` 在内存中保存侧栏选择与过滤、历史范围/过滤、选中项和提交草稿，切换前保存、激活后恢复；写完成而所属页签不在当前时只标记 `AfterWrite`，切回时清旧草稿/修订并由新 generation 立即刷新。

### 4.4 交互 → 数据流示例：暂存文件

```text
用户点击文件行首复选框
  → handler：busy +1；go service.Stage(paths…)
      → 写队列串行执行 `git add -A -- <paths…>`
      → 成功/失败 c.Post(...)
          → busy -1；失败则 errorDialog.Set(err)；无论成功失败都只 refreshRev++ 一次
  → meta 的 async key 变化 → 自动取消旧请求、后台重新 loadMeta
  → 侧栏徽标、Working Copy 列表、diff 依次更新（只更新读这些信号的绑定）
```

### 4.5 文件监听与刷新调度

监听用于发现用户在当前仓库里改了东西（终端 git、编辑器保存、构建产物），只做刷新提示；**同一时刻只监听当前打开的仓库**。调度规则：

```text
监听事件 → 相关性过滤 → dirty = true → 去抖计时（默认 3 s，可配置）
计时到 / 立即刷新请求 → refreshRev++ → 清 dirty → 重新取快照
```

1. **单仓库单监听**：打开或切换仓库时，先停止旧监听、取消旧计时器、清空旧事件；随后为新仓库启动监听并**立即刷新一次**（切回旧仓库同样处理）。事件与计时器回调都带仓库代号（`repoGen`），与当前仓库不一致直接丢弃；非当前仓库不做任何后台刷新。
2. **尾部去抖 + 最大等待**：`watch.debounceMs` 默认 3000；首个事件启动计时，窗口内的后续事件只重置计时、合并为一次刷新。构建、checkout、fetch 等持续写入不能无限推迟刷新，`watch.maxWaitMs` 默认 15000，自首个事件起到达即强制刷新一次。`debounceMs = 0` 关闭监听，退回手动 + 窗口聚焦刷新。
3. **立即刷新**：手动刷新、窗口重新聚焦、切换仓库、写操作完成后的刷新不等待去抖；执行时清除待触发的去抖计时（这次快照已覆盖此刻之前的变化）。
4. **在途刷新**：同一仓库同一时刻只跑一轮快照。刷新进行中到达的事件只置 `dirty`，本轮结束后按去抖规则补一次尾部刷新，不并发起第二轮。
5. **事件只回答“有没有变”，不回答“变了什么”**：不做增量更新，任何相关事件都触发同一份整快照（`loadMeta`），与 §4.1“状态只有一个真相来源”一致。
6. **过滤与范围**：CommonDir 下的 `objects`、`logs`、`hooks`、`lost-found`、`worktrees` 不触发刷新（写对象与 reflog 不改变界面可见状态；引用变化由 `HEAD`、`refs/`、`packed-refs` 覆盖）。监听范围：工作区根目录递归（跳过 `GitDir`、`CommonDir` 及其子孙）+ `GitDir` 根层（HEAD、index、进行中标记）+ `CommonDir` 根层（`packed-refs` 等）+ `CommonDir/refs` 递归与 `GitDir/refs`（若存在）；不递归进上述排除目录。`GitDir` 用 `git rev-parse --absolute-git-dir` 获取，`CommonDir` 用 `git rev-parse --git-common-dir` 获取（相对路径相对 `Root` 解析）。链接 worktree 的 `GitDir` 是 `<主仓>/.git/worktrees/<name>`，引用与对象实际位于 `CommonDir`；进行中标记仍只查 `GitDir`（不能假设 Git 目录是 `<root>/.git`）。
7. **降级**：三端共用的监听目录上限为 10,000（显式递归添加全部目录）；达到上限、添加目录失败或监听报错时，停止该仓库监听，仅保留手动 + 聚焦刷新，并给一次轻量提示，不阻塞其他功能。
8. **写操作期间**：不单独抑制监听，操作完成后的立即刷新覆盖期间事件；若事件在刷新读取期间到达，按第 4 条补一次。
9. **窗口不可见时**：最小化/隐藏期间事件只置 `dirty`、不触发刷新；窗口恢复可见或重新聚焦时立即刷新一次。窗口可见但未聚焦时照常按去抖刷新（用户能直接看到更新）。

**平台实现**：使用 `github.com/fsnotify/fsnotify v1.10.1`：Windows 用 ReadDirectoryChangesW，Linux 用 inotify，macOS 用 kqueue。三种平台都**显式递归**（`filepath.WalkDir` 后逐个 `Add` 目录，不依赖“天然递归”；注意 Linux 的 `fs.inotify.max_user_watches`），共用 10,000 目录上限。监听实现（`watchfs.go`）接收 `RepoInfo`（含 `GitDir`/`CommonDir`）并在后台 goroutine 中遍历添加目录；调度器（`watch.go`）与监听实现解耦。

## 5. Git 命令层规范

### 5.1 调用约定

- **永不经过 shell**：`exec.CommandContext(ctx, "git", args...)`；默认所有 git 调用设置 `GIT_LITERAL_PATHSPECS=1`，命令行路径以 `--` 隔离后再按字面解释（大批路径走 stdin，见下一条），杜绝注入以及 `:(magic)` 与通配符展开。只有以下两类**请求级**例外通过 `gitRequest.NoLiteralPathspec` 清除该命令的环境变量，不改全局环境：
  1. **无 pathspec 的 stash**：`stash push --include-untracked/--all/--keep-index`。实测强制 literal 时 Git 不会把未跟踪项放入 stash，且 `--keep-index` 的无 pathspec 形式会报 pathspec 错误并留下错误状态；只允许这类没有携带任何路径参数的命令清除该变量（无路径可被解释）。用户指定 `Paths`（“选中的文件”）时仍启用 literal。
  2. **Search 全部历史的路径查询**：`loadSearchAll` 先用 `buildSearchArgs`/`cleanGitPaths` 得到纯字面、经清洗的路径，然后**仅在这一个请求**中经 `readWithoutLiteralPathspec` 清除 `GIT_LITERAL_PATHSPECS`，并在 git 参数末尾的路径前加 `:(literal,icase)`。原因是 Git 不允许全局 literal 模式与 `icase` pathspec magic 混用；`literal` 仍保证搜索文本不被当通配符或 magic。已加载范围的 Search Path 是内存 `contains`（大小写不敏感），不发 git pathspec，也不走该例外；不得把这条例外推广到普通用户路径或直接用未清洗输入作为 pathspec。
- **大批路径走 stdin pathspec**：`stage/unstage/discard` 的 `cleanGitPaths` 结果以 NUL 分隔从 stdin 传入，参数用 `--pathspec-from-file=- --pathspec-file-nul`（`GIT_LITERAL_PATHSPECS=1` 仍生效）；避免 Windows CreateProcess 的 32,767 字符 argv 上限。仍是一次写队列操作、一次 git 进程（§5.4、performance §6.13）；其他少量路径命令仍以 `--` 加 argv 传路径。
- **统一前缀**：`--no-pager -c core.quotepath=false -c color.ui=false -c core.fsmonitor=false`。`diff` / `show` 类命令再加 `--no-ext-diff --no-textconv`（防止用户或仓库配置里的外部 diff / textconv 命令改变输出或执行程序）。
- **环境变量**：

| 变量 | 值 | 用途 |
|---|---|---|
| `GIT_TERMINAL_PROMPT` | `0` | 禁止终端交互提示，避免进程挂死 |
| `GIT_LITERAL_PATHSPECS` | `1` | 默认所有命令：路径只按字面解释，不被 `:(magic)` 或通配符展开。请求级例外见 §5.1：无 pathspec 的 stash include-untracked/all/keep-index，以及 Search 全部历史的路径查询（仅后者在清洗后的路径前加 `:(literal,icase)`；有 pathspec 的选中文件 stash 与普通路径仍为 1） |
| `GIT_OPTIONAL_LOCKS` | `0`（仅只读命令） | 读取状态时不与写操作争抢 `index.lock` |
| `GIT_MERGE_AUTOEDIT` | `no` | merge 不打开编辑器 |
| `GIT_EDITOR` | `true`（依赖 Git 自带 sh 的 `true` 内建；M2 继续类命令才启用） | `git merge --continue` / `rebase --continue` 等不打开编辑器 |
| `GIT_SEQUENCE_EDITOR` | `true`（M3 交互式变基由应用显式提供 todo，不用此默认） | 防止交互式命令挂住 |
| `LC_ALL` / `LANG` | `C` | 稳定英文错误输出，便于归类与展示 |
| `GIT_PAGER` | `cat` | 双保险 |

- **工作目录**：仓库根目录；克隆/初始化用目标父目录。
- **git 目录**：`GitDir` 由 `git rev-parse --absolute-git-dir` 获取，`CommonDir` 由 `git rev-parse --git-common-dir` 获取（相对路径相对 `Root` 解析）；不假设是 `<Root>/.git`（worktree/子模块下不同）。链接 worktree 的 `GitDir` 是 `<主仓>/.git/worktrees/<name>`，引用与对象实际位于 `CommonDir`；进行中标记只查 `GitDir`。
- **Windows 隐藏控制台窗口**：通过平台构建标签文件为子进程设置 `HideWindow`，避免每次调用闪现黑色控制台。
- **输出限额**：诊断文本（stderr；冲突类操作可并入 stdout 的冲突输出）合计上限 64 KiB（超限截断，截断提示计入上限且只在末尾出现一次）；结构化 `status`/`log` 的成功输出统一上限 16 MiB，超过以 `ErrGit` 显式失败，**绝不截断后继续解析**；diff/blob 每侧读取上限 2 MiB，超过按 `DiffTooLarge` 保留截断文本并标注（§5.5）。
- **错误模型**：`GitError{Kind, Op, Args, ExitCode, Stderr, LockPath, Version, Timeout}`；`LockPath`（锁分类时提取）与 `Version`（`git --version` 预检解析）可选，由分类/预检一次性提取，UI 不解析 stderr。`Timeout` 是可选的 `time.Duration`，由 `g.run` 与克隆填实际超时值，供 `ErrTimeout` 的“操作超时（N 秒）”显示（克隆 600 s、普通网络 120 s；零值保留旧文案回退）。分类与脱敏规则见[数据模型 §8](data-model.md#8-错误)。
- **配置隔离与信任边界**：每次调用都显式中和会改变机器输出或触发外部程序的用户/仓库配置（见统一前缀与环境变量）：禁用 pager、颜色、外部 diff、textconv、fsmonitor、交互编辑器与终端提示；**不禁用** hooks（commit/checkout 等写操作与用户终端 git 行为一致，属用户对本地仓库的信任范围）和凭据助手。仓库自带 hooks 在首次写操作时可能执行，需在安全说明中告知用户（见 §9）。
- **取消语义**：只读与网络操作随 `ctx` 取消，取消产生 `ErrCanceled`，不弹错误；只读取消不改变 `refreshRev`。网络写操作（fetch/pull/push）取消后由应用层统一 `refreshRev++` 一次（可能已部分更新本地引用，D1）；本地写操作（暂存/提交/检出/合并等）不提供取消入口。应用退出时取消全部在途任务；被中断的本地写可能留下 `index.lock`，下次操作按 `ErrLocked` 提示，应用不自动删锁。

### 5.2 只读命令与解析格式

| 数据 | 命令 | 解析要点 |
|---|---|---|
| 是否仓库 / 根目录 / GitDir / CommonDir | `git rev-parse --show-toplevel --is-inside-work-tree --absolute-git-dir`，再在根执行 `git rev-parse --git-common-dir` | 非工作区（裸库）暂不支持，给明确提示；`CommonDir` 若为相对路径则相对 `Root` 解析并绝对化；链接 worktree 的 `GitDir` 是 `<主仓>/.git/worktrees/<name>`，引用与对象位于 `CommonDir`；进行中标记只查 `GitDir` |
| git 是否可用 / 版本 | `git --version`（在打开仓库预检第一步执行，也是启动后第一次 git 调用） | 解析 `git version X.Y[.Z…]`；缺失 → `ErrGitMissing`，`X.Y < 2.30` → `ErrGitOld`；成功结果进程内缓存，失败不缓存（用户安装/升级 git 后无需重启即可重试） |
| 当前分支/HEAD | `status --porcelain=v2 --branch` 提供 `branch.head`（或 detached）与完整 `branch.oid` 判定 `HasHead`/`OID`/`Name`；正常分支的 `ShortOID` 复用同批 refs 当前分支的短 OID（须匹配 `OID` 前缀），分离 HEAD/不一致/缺失才回退 `rev-parse --short HEAD` | 分离头指针显示 `detached @ <ShortOID>`；空仓库显示未出生分支名（`status` 的 `branch.head`） |
| 工作区状态 | `git status --porcelain=v2 --branch -z --untracked-files=all` | 见 §5.3 |
| 引用 | `git for-each-ref --format=%(refname)%1f%(objectname:short)%1f%(upstream:short)%1f%(upstream:track)%1f%(HEAD)%1f%(committerdate:unix)` | `refs/heads/*` 本地、`refs/remotes/*` 远程（跳过 `*/HEAD` 符号引用）、`refs/tags/*` 标签；`%(HEAD)` 为 `*` 的是当前分支；`track` 解析 ahead/behind |
| 远程名称 | `git remote` | 每行一个远程名称，按字节序排序为 `Meta.Remotes`；不从 `refs/remotes/*` 推断远程配置（刚添加远程、尚未 Fetch 时没有远程跟踪引用）；`Refs` 仍是展示用跟踪引用 |
| Stash | `git stash list --format=%H%x1f%gd%x1f%gs%x1f%ci` | 字段：完整哈希、`stash@{n}`、说明、时间（模型见数据模型 §4） |
| 子模块状态 | 有 `.gitmodules`：先 `git config -f .gitmodules --null --list` 取 `submodule.*.path`，再 `git submodule status --`（仅顶层） | 先 `os.Stat` 查 `.gitmodules`，缺失则不启进程、`Meta.Submodules` 为空；NUL 记录的已知路径只用于消歧可选尾部 ` (describe)`（仅取 `submodule.*.path`；`active` 等无值布尔项忽略；先精确匹配，或已知路径后跟 ` (` 且整串以 `)` 结尾才剥离，路径自身以 ` (copy)` 结尾保留）。行首 `' '/+/-/U` → Clean/Mismatch/Uninitialized/Conflict，余为 40/64 hex OID+空格+路径；畸形/未知路径令 `loadMeta` 失败；结果按 Path 排序。`U` 的全零 OID 是占位，不是真实提交。只读，不执行 update/init（数据模型 §3）。 |
| HEAD 提交信息 | `git log -1 --format=%B HEAD` | 勾选“修订上次提交”时后台读取，用于填入提交框（见交互规格 §4.3）；只读 10 s 超时 |
| 提交日志 | `git log --topo-order -n <limit> --decorate=full --no-show-signature -z --format=%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%D%x00%s%x00%b <ref> --` | 用 `-z` 的 NUL 分字段，每条提交固定 12 个字段（Hash/ShortHash/Parents/作者三字段/提交者三字段/`%D`/`%s`/`%b`）；按 NUL 切分并去掉末尾空分片后，长度须为 12 的倍数。Subject/Body 原样放最后，不 Trim、不推导，提交消息中的 `\x1e`/`\x1f` 不当作记录分隔，解析异常显式报错。`--decorate=full` 使 `%D` 输出 `refs/...` 完整引用，按 `refs/heads/`、`refs/remotes/`、`refs/tags/` 前缀判类型（不能按“含 `/` 即远程分支”猜）；`tag: refs/tags/<name>` 取标签名，显示名去掉前缀。`--no-show-signature` 防止用户配置 `log.showSignature=true` 时额外的验签说明混入 12 字段记录。 |
| 提交变更文件 | 有父：`git diff --name-status -z -M <parent1> <hash>`；根提交：`git diff-tree --root --no-commit-id -r -z --name-status -M <hash>` | 合并提交按第一父提交展示 |
| 提交签名状态 | 先 `git cat-file commit <hash>`（输出限 1 MiB 前缀，只扫首个空行前的头）查 `gpgsig`/`gpgsig-sha256`；有签名头才 `git log -1 --no-patch --no-show-signature --no-decorate -z --format=%G?%x00%GS%x00%GF <hash> --` | 3 个 NUL 字段；无签名头→None；有头但 `%G?`=N→Unverified（不误报未签名）。`%G?` 的 G/B/U/E/X/Y/R 映射见数据模型 §6；结果随本机 Git 信任/密钥配置，不缓存 |
| 对象文本 | `git show <rev>:<path>`（不存在视为空文本） | 只取普通文件；符号链接/子模块（mode 160000）标记为特殊条目，不按文本解析 |
| 文本文件直读 | 工作区文件直接 `os.ReadFile` | 仅用于“未暂存/未跟踪”的新侧；先读 `os.Stat` 判断大小上限 |

只读操作之间可以并发（不同的 `git` 进程互不共享内存），但全局同时最多 4 个只读 `git` 子进程（信号量）。`loadMeta` 在同一个 fetch 内并发执行互不依赖的四条只读命令（`status`、`for-each-ref`、`stash list`、`remote`）；正常分支的 `Branch.ShortOID` 复用同批 `for-each-ref` 当前分支的短 OID（须与该次 `status` 的完整 OID 前缀一致），仅分离 HEAD/不一致/缺失时再回退 `rev-parse --short HEAD`，因此无 `.gitmodules` 时正常分支仍需 4 条进程、分离 HEAD 5 条，仍是个位数。写操作最多 1 个。若根目录有 `.gitmodules`，`loadMeta` 在上述四条完成后顺序执行两条只读命令：`git config -f .gitmodules --null --list` 取已知路径，再 `git submodule status --`（仅顶层；不执行 update/init）；无 `.gitmodules` 用 `os.Stat` 早退不启进程。

### 5.3 porcelain v2 `-z` 解析模型

`git status --porcelain=v2 --branch -z` 的输出是 NUL 结尾的记录流：

| 记录 | 含义 | 关键字段 |
|---|---|---|
| `# branch.oid <sha>` / `(initial)` | HEAD 提交；`(initial)` 表示空仓库 | `HasHead` |
| `# branch.head <name>` / `(detached)` | 当前分支或分离 | `Branch`, `Detached` |
| `# branch.ab +A -B` | 相对上游 ahead/behind | `Ahead`, `Behind`（无上游时不出现） |
| `# branch.upstream <ref>` | 上游引用 | `Upstream` |
| `1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>` | 普通变更 | `X`=暂存区状态，`Y`=工作区状态 |
| `2 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <X><score> <path>\0<origPath>` | 重命名/复制 | 两个 NUL 之间分别是被改路径与原路径 |
| `u <XY> <sub> <m1> <m2> <m3> <mW> <h1> <h2> <h3> <path>` | 未合并（冲突） | 归入未暂存分组，状态显示 `U` |
| `? <path>` | 未跟踪 | 仅未暂存分组 |
| `! <path>` | 被忽略（默认不输出） | 忽略 |

派生视图规则：

- **已暂存分组**：`X` 不是 `.` 的 `1`/`2` 记录（冲突 `u` 记录不计入已暂存）。
- **未暂存分组**：`Y` 不是 `.` 的 `1`/`2` 记录、全部 `u` 记录、全部 `?` 记录。
- 同一路径可同时存在于两个分组（部分暂存），列表项 key 必须包含分组维度：`s\x00<path>`（已暂存）、`u\x00<path>`（未暂存），完整模型见[数据模型 §3](data-model.md#3-工作区状态)。

### 5.4 写操作清单

所有写操作经 `Service` 的串行队列执行（互斥锁 + 可选超时）；网络操作不持有仓库锁的时间过长时，仍允许只读任务并发。

| 操作 | 命令 | 备注 |
|---|---|---|
| 暂存 | `git add -A --pathspec-from-file=- --pathspec-file-nul`（stdin：NUL 分隔的 `cleanGitPaths` 路径） | 一次传多路径，避免逐文件起进程；大路径集不占 argv（§5.1） |
| 取消暂存 | 有 HEAD：`git restore --staged --pathspec-from-file=- --pathspec-file-nul`；无 HEAD：`git rm --cached -q --pathspec-from-file=- --pathspec-file-nul`（同为 stdin 路径） | 空仓库特例 |
| 丢弃未暂存改动 | `git restore --worktree --pathspec-from-file=- --pathspec-file-nul`（stdin 路径）；未跟踪文件走确认框后删除（`os.Remove`） | 仅针对未暂存分组；必须先确认（见交互规格 §8.7） |
| 提交 / 修订 | `git commit -F - [--amend]`，提交信息走 stdin | 不走 `-m`，避免命令行长度与转义问题；Amend 且无暂存内容时只改提交信息 |
| Fetch | `FetchWithOptions`: `--all`（全部远程）、`--prune`、`--tags` | UI 打开交互 §8.3 对话框，不再直接触发无选项 fetch |
| Pull | `PullWithOptions`/`pullArgs`: `git pull --no-edit [--no-commit] [--log] [--no-ff] [--rebase] <remote> <remoteBranch>` | 打开 §8.1 对话框；`Rebase` 与 `--no-ff`/`--log`/`--no-commit` 互斥（构造器拒绝并禁用）；本地目标先校验/必要 switch；失败显示 Git 原因 |
| Push | `PushWithOptions`: 逐分支 `git push [-u] [--force-with-lease] <remote> <local>:<remoteBranch>`；可选 `--tags` | 打开 §8.2 对话框，默认且只勾当前分支；不能裸 `--force`；强制推送需二次确认；无 remote/空选择禁用；返回逐项/整体错误，刷新真实状态 |
| 检出 | 分支：`git switch <name>`；提交：`git switch --detach <hash>`；远程分支：`git switch <short>`（DWIM） | 失败（脏工作区/冲突）原样展示 git 原因 |
| 创建分支 | `git branch <name> [<start>]` | 只创建不检出；名称本地预校验 + git 校验双保险 |
| 删除分支 | `git branch -d <name>`；返回 `ErrBranchUnmerged` 时经第二确认后 `git branch -D <name>` | 当前分支禁用；UI 只按 `GitError.Kind` 判定未合并，不解析 stderr（交互 §8.4） |
| 合并 / 变基 / 拣选 | `git merge --no-edit <ref>` / `git rebase <ref>` / `git cherry-pick <hash>` | 冲突归入 `ErrConflict` |
| 回退 | `git revert --no-edit <hash>` | |
| 重置 | `git reset --soft|--mixed|--hard <hash>` | `--hard` 必须确认并说明丢弃内容 |
| 标签 | `git tag <name> [<hash>]`；附注：`git tag -a <name> -m <msg>`；删除 `git tag -d <name>` | |
| Stash | `git stash push` 选项见交互 §8.6；`apply` / `pop` / `drop`（后三者带 `stash@{n}`） | `drop` 确认；只会显示实际参数被纯函数和真实 git 测试覆盖的选项 |
| 克隆 / 初始化 | `git clone <url> <dir>` / `git init <dir>`（在目标父目录执行，不经过仓库队列） | 克隆可取消 |

**进行中操作的状态检测与继续/中止**

- 检测：对 git 目录下的固定标记做存在性判断（`os.Stat`，**只判断存在，不读取内容**）：`MERGE_HEAD` → 合并；`rebase-merge/` 或 `rebase-apply/` → 变基；`CHERRY_PICK_HEAD` → 拣选；`REVERT_HEAD` → 回退。结果进 `Meta.Ops`。路径直接用 `RepoInfo.GitDir`（`--absolute-git-dir` 已是当前 worktree 的 git 目录，worktree/子模块同样适用，不使用 `CommonDir`），不为此额外启动 git 进程。
- M1 旧实现只显示横幅；**SourceTree parity 当前规格改为一律提供按钮**
  （交互规格 §5.4）：`Meta.Ops` 的 merge/rebase/cherry-pick/revert 经
  `ContinueOp`/`AbortOp`/`SkipOp`（任务 5、8）操作，按钮可用性和完成刷新按真实
  Git 结果，不能继续只提示终端。

| 状态 | 继续 | 中止 | 跳过 |
|---|---|---|---|
| 合并 | `git merge --continue` | `git merge --abort` | — |
| 变基 | `git rebase --continue` | `git rebase --abort` | `git rebase --skip` |
| 拣选 | `git cherry-pick --continue` | `git cherry-pick --abort` | `git cherry-pick --skip` |
| 回退 | `git revert --continue` | `git revert --abort` | `git revert --skip` |

- 继续类命令走写队列；解决冲突后先用本应用或其他工具暂存文件；仍存在冲突时 continue 失败按普通错误展示。
- 任务 5 的 `pullArgs`/`mergeArgs`/`stashArgs` 是最终参数数组的纯构造器；
  `Pull/Merge/Stash` 互斥组合在 UI 与服务层同时拒绝，`remote URL` 只向 UI
  返回经 `redactSecrets` 的展示文本，hunk 用 `ApplyHunk` 指纹校验（§5.5/计划任务 4）。

所有写操作无论成功失败，返回后由应用层统一 `refreshRev++` 恰好一次；失败也可能改变工作区（冲突、hooks、部分执行的 checkout），整份快照仍是唯一真相。写方法自身不修改信号或 `refreshRev`。

### 5.5 差异获取规则

| 场景 | 旧侧 | 新侧 |
|---|---|---|
| 未暂存（`Y` 变更） | 暂存区 `:0:path`（冲突时依次尝试 `:2:`、`:0:`，都无则空） | 工作区文件 |
| 未跟踪 | 空 | 工作区文件 |
| 已暂存（`X` 变更） | `HEAD:origPath`（无 HEAD 则空） | 暂存区 `:0:path` |
| 提交详情 | `<parent1>:origPath`（根提交则空） | `<hash>:path` |

- 重命名条目（`R`/`C`）旧侧用 `origPath`、新侧用新路径，保证 diff 呈现“重命名 + 修改”而非“整文件新增”。
- diff/blob 每侧读取上限 2 MiB；检测到 NUL 字节或明显二进制扩展名时不进入 DiffView，展示“二进制文件不可预览”与文件大小。明显二进制扩展名且 **≥1024 字节**仍不读内容直接判二进制；**<1024 字节**的该扩展名文件先读入判 Git LFS pointer，命中则按文本显示并置 `LFSPointer`，否则仍二进制。
- **Git LFS 指针提示**：内容识别在 `gitdiff.go` 内部完成（<1024 字节、UTF-8、version URL、version 后键按字节字典严格升序、`oid sha256:<64hex>` 在 `size <十进制>` 前、可选 `ext-N-name sha256:<64hex>` 且 priority 唯一；允许 CRLF/legacy URL），**不新增 LFS 专用 git 命令/调用**（<1024B 明显二进制扩展名沿用既有 `cat-file blob` 读取；≥1024B 仍早退不读），不调用 git-lfs、不判断 `.gitattributes`、不下载内容。`FileDiff.LFSPointer` 在 `DiffText`/`DiffBinary`/`DiffTooLarge` 任一旧/新侧命中时为真（`DiffSpecial`/`DiffMissing` 不设）；UI 在 diff 顶部显示 `ant.Alert` 警告，文本 pointer 的文本 diff 与 hunk 操作仍保留。
- 超过上限的文本展示提示“文件过大，仅显示前 2 MiB”并对截断后的文本做 diff，同时明确标注已截断。
- 空文件与删除文件遵循 git diff 语义：空侧不显示行号。
- 已读文本在内存保留最近 8 个文件：缓存键为 `{RepoGen, Rev, FileDiff.Key}`，总文本 ≤ 16 MiB，超出按 LRU 淘汰；刷新使 `Rev` 变化而重新读取（不命中旧缓存），但 `FileDiff.Key` 仍是文件身份、选中身份不变。只缓存 `DiffText`/`DiffTooLarge` 的有界文本，不缓存“没读到/二进制/特殊/缺失”等失败结果（下次重试）。
- `status`/`log` 等结构化命令的成功输出上限 16 MiB，超限以 `ErrGit` 显式失败，绝不截断后继续解析；诊断文本上限 64 KiB（冲突类操作含 stdout，§5.1）。

### 5.6 超时、并发与锁

**超时**（每次命令独立计时，`context.WithTimeout`；超时杀进程并归类 `ErrTimeout`）：

| 类别 | 命令 | 默认超时 |
|---|---|---|
| 只读 | `status` / `for-each-ref` / `log` / `diff` / `show` / `rev-parse` / `symbolic-ref` / `stash list` | 10 s |
| 本地写 | `add` / `restore` / `commit` / `branch` / `switch` / `merge` / `reset` / `tag` / `stash push` 等（可能触发用户 hooks） | 300 s |
| 网络 | `fetch` / `pull` / `push` | 120 s |
| 克隆 / 初始化 | `clone` / `init` | 600 s / 60 s |

超时值在 `gitx` 中集中定义（不散落魔法数），M1 不提供界面配置。用户可通过“取消”主动结束网络操作，不必等超时。

**并发**：

- 只读子进程全局最多 **4** 个（带缓冲 channel 信号量）；`loadMeta` 一次 fetch 内并发四条独立只读命令（占用 4 个槽），正常分支复用 `for-each-ref` 的当前分支短 OID，仅必要时回退 `rev-parse --short HEAD`（该回退会再等一个槽释放）。有 `.gitmodules` 时在这四条全部返回后再顺序执行 `git config -f .gitmodules --null --list` 与顶层 `git submodule status --` 两条命令；无 `.gitmodules` 用 `os.Stat` 早退不启进程。
- 写操作全局最多 **1** 个（FIFO 队列）；写执行期间仍允许只读并发（只读带 `GIT_OPTIONAL_LOCKS=0`，不争锁）。
- 克隆/初始化不占仓库写队列（此时通常未打开仓库），但也受 4 进程上限约束。

**锁冲突**：`index.lock` 等锁被占用时写操作失败归类 `ErrLocked`，提示锁路径与“另一个 git 进程正在操作此仓库”，**绝不自动删除锁文件**。用户重试成功后界面随 `refreshRev++` 恢复正常。

**退出**：取消所有在途任务（读 + 网络 + 若有的写）；写被中断可能留下锁文件，由下次操作的 `ErrLocked` 提示用户处理。网络操作被取消不等待进程体面退出（`CommandContext` 默认 Kill）。

## 6. 提交图布局算法

目标：把 `git log --topo-order` 给出的 DAG 映射成稳定的泳道（lane）图。布局是纯函数 `layoutGraph(commits []Commit) (rows []CommitRow, maxLanes int)`，输入按提交顺序（新→旧），输出模型见[数据模型 §5](data-model.md#5-提交日志与提交图)。

**状态**：`lanes []string`，`lanes[i]` 是“第 i 条泳道正在等待的下一个提交哈希”，空串表示空闲槽位；**颜色不单独存状态，由槽位下标决定：`color = i % 8`**（8 色调色板，空槽被复用时沿用该槽颜色，同一槽位的线色始终稳定）。

**处理提交 `C`（哈希 `H`，父提交 `P1..Pk`，从新到旧逐行）**：

1. 取 `col` = 第一个满足 `lanes[i] == H` 的槽位；若不存在，则取第一个空槽（`lanes[i] == ""`）；没有空槽则 `col = len(lanes)` 并追加空槽。
2. `In = clone(lanes)`（行顶状态）。
3. 清空**所有**等于 `H` 的槽位（正常只有一个；其余槽位若也等待 `H`，记 `EdgeNodeIn(i → col)` 表示汇入）。
4. 依次处理每个父提交 `p`（要求 `p` 不在本次已处理的父里重复）：
   - 若 `p` 已在某槽 `j`（`lanes[j] == p`）：记 `EdgeNodeOut(col → j)`，不新增槽；
   - 否则若 `p` 是 `P1`：写回节点段 `lanes[col] = p`，记 `EdgeNodeOut(col → col)`；
   - 否则（其余父）：取第一个空槽 `j`（没有则追加），`lanes[j] = p`，记 `EdgeNodeOut(col → j)`。
5. `Out = clone(lanes)`（行底状态）；行宽 = 尾部连续空槽裁剪后的 `max(len(In), len(Out))`，中间的空槽保留（位置稳定）；`Out` 裁短后读取越界视为空串。`MaxLanes` 取所有行的最大值（不截断，含超出 8 的真实列）。
6. 行内 `Lane = col`；`IsMerge = k > 1`；`Overflow = Lane >= 8` 或任一行用到第 8 列及以后的非空槽或边。
7. 根提交（无父）清空后不写回任何槽。

**边界与容错**：

- 八爪鱼合并（>2 父）：每个父各占一条边；多条父在同一行复用已有槽。
- 浅克隆/父提交缺失：日志里没有对应父行时，该槽在本批数据末尾自然悬空，不报错、不崩溃。
- `--topo-order` 下父提交总在子提交之后出现；对违反顺序的异常输入（测试构造）按同样规则处理即可，不假设父已出现。
- 重复父提交（异常对象）在一条记录内只处理一次。

**行内绘制**（每行 28 DIP 高的自绘回调，只读不可变 `CommitRow`，颜色取主题 Token 解析结果，不写死色值）：

- 图区宽度 = `min(MaxLanes, 8) × 14 + 8` DIP（上限 120 DIP）；列坐标 `x(i) = i × 14 + 7`，**显示列钳制为 `cx(i) = min(i, 7)`**；`RowHeight = 28`，行顶 `y=0`、行中 `y=14`、行底 `y=28`。
- 贯通泳道：对每列 `i`，若 `In[i] != ""` 且 `In[i] != H` 且 `Out[i] == In[i]`，画 `(cx(i), 0) → (cx(i), 28)` 的竖线（颜色 `i % 8`）。
- 入边：`In[i] == H` 的列 `i`，若 `i == col` 画 `(cx(i), 0) → (cx(col), 14)` 竖线；否则画 `(cx(i), 0) → (cx(col), 14)` 三次贝塞尔（控制点取中点高度的竖直切线）。另外 `EdgeNodeIn` 同样按曲线绘制。
- 出边：每条 `EdgeNodeOut(col → j)` 画 `(cx(col), 14) → (cx(j), 28)`：`col == j` 为竖线，否则三次贝塞尔。
- 节点：画在所有线之上，位于 `(cx(col), 14)`：普通提交实心圆（半径 4 DIP，颜色 `col % 8`），合并提交空心圆环（半径 4 DIP、线宽 2 DIP，内部用背景色填充）。`Overflow` 行同样绘制，超出列钳制到第 7 列，不改变真实拓扑；不提供 tooltip（固定行高、无单元格命中检测）。
- 图区按行固定宽度列在描述列左侧，超出 `MaxLanes` 的部分不占额外宽度。

**复杂度**：每个提交 O(泳道数 + 父数)；总 O(N·L)，L 为并发分支宽度（通常 < 10）。**续载**（limit +400）时从第 0 行到最新 limit 完整重算布局（不保留增量状态，见数据模型 §5），400 条重算为毫秒级；行号不变，选中与滚动位置不变。

## 7. 目录与模块规划

```text
lithe/
├── main.go                 # 入口：读配置、窗口、App 装配
├── app.go                  # App 模型：信号、刷新调度、写操作封装、仓库打开/切换
├── config.go               # 配置读写：默认值、夹取、备份重置、原子写、合并保存器
├── watch.go                # 文件监听调度：单仓库监听生命周期、去抖/最大等待、dirty/代际
├── watchfs.go              # fsnotify 目录遍历、监听生命周期、目录上限与降级
├── gitx.go                 # Git 执行器：run/runRead、超时、并发信号量、环境、限额、错误分类与脱敏
├── gitstatus.go            # porcelain v2 -z 解析 + 变更分组（Change/Meta 类型）
├── gitrefs.go              # 引用、上游、stash、当前分支、进行中操作检测
├── gitlog.go               # 日志解析 + 装饰徽标（Commit/LogModel 类型）
├── gitgraph.go             # 泳道布局（纯函数，便于单测）
├── gitdiff.go              # 差异文本加载、缓存、二进制/大小判定（FileDiff 类型）
├── gitops.go               # 写操作（stage/commit/fetch/…）与写串行队列
├── ui_theme.go             # ant 主题装配：Apply/亮暗/紧凑密度、主题修订重建、Token 与图谱颜色
├── ui_sidebar.go           # 侧栏（分组、折叠、行渲染、右键菜单）
├── ui_workcopy.go          # 工作区：文件列表、提交框、差异区
├── ui_history.go           # 历史：提交列表 + 提交图绘制 + 详情 + 差异区
├── ui_diff.go              # DiffView 包装：并排/统一切换、Loading/Errored、空态
├── ui_welcome.go           # 欢迎页：最近仓库、打开/初始化
├── ui_dialogs.go           # 创建分支/删除分支/丢弃/删除文件/错误详情等对话框
├── *_windows.go / *_other.go  # 子进程隐藏窗口、文件管理器定位等平台差异
└── docs/                   # 设计文档（见 README 文档表）
```

约定：**纯逻辑（解析、布局、命令构造）不依赖 `ui` 包**，可以用普通 Go 测试覆盖；`ui_*` 文件只做绑定与布局。通用控件一律来自 `mygo-antdesign/v2/ant`，只有提交图、差异视图与少量专用行布局直接接触 MyGo 基础元素。M1 早期可以按功能合并文件，但上述职责边界保持不变。

## 8. 测试策略

| 层级 | 方式 | 重点 |
|---|---|---|
| 解析与布局单测 | `go test ./...`，在 `t.TempDir()` 用真实 `git` 构造仓库并提交/重命名/冲突，再调用解析函数 | porcelain v2 特殊文件名（空格、中文、引号、换行）、重命名、冲突、空仓库、分离 HEAD、SHA-256 仓库短哈希；泳道布局用黄金样例（分叉、合并、八爪鱼、多行复用空槽、超 8 列钳制、浅克隆父缺失） |
| 模型与配置单测 | 临时目录 + `LITHE_CONFIG_DIR`；纯函数表驱动 | 状态映射/排序/时间格式/错误分类/脱敏；配置默认值、夹取、损坏与高版本备份重置、原子写无残留 |
| 调度器单测 | 假时钟（注入 `now`/timer） | 去抖合并、最大等待、在途补刷、切仓库丢弃旧计时/旧事件、窗口不可见只记 dirty |
| Git 服务集成测试 | 针对临时仓库执行写操作，再读状态断言 | 暂存/取消暂存（含空仓库）、提交/修订、分支创建（不自动检出）/检出/删除、拒绝非仓库/裸库、锁冲突分类、超时分类 |
| 视图测试 | `ui.NewTester(view, w, h)` 无窗口运行；检查 `Untracked()`、`StaticEffects()` 为空、关键文案/行数/帧成本 | 欢迎页、工作区空态与列表、历史列表与详情、对话框校验与开关、错误展示、选中回落 |
| 静态检查 | `go tool mygo vet .`、`CGO_ENABLED=0 go test ./...`、必要时 `-race` | 信号误读、元素误建、并发访问 |
| 真机验收 | `go tool mygo dev` 打开真实仓库；按性能文档清单抽查 | 滚动流畅度、大仓库行为、浅色/深色、高 DPI |

## 9. 安全与稳健性

- **不拼 shell**：分支名、路径、提交信息一律作为参数或 stdin 传递；分支/标签名创建前做本地格式校验，默认 `GIT_LITERAL_PATHSPECS=1` 并以 `--` 隔离路径，避免 `:(magic)` 与通配符解释；唯一无 pathspec 的 stash 例外见 §5.1。
- **不信任仓库/用户的输出类配置**：每次 git 调用显式中和颜色、pager、外部 diff、textconv、fsmonitor、交互编辑器与终端提示（§5.1）；不使用户输出的机器格式被配置污染，也不因这些配置触发外部程序。
- **hooks 与凭据助手属用户信任范围**：写操作（提交、检出、合并等）会像终端 git 一样执行仓库 hooks；认证沿用系统凭据助手/SSH。应用不保存凭据、不读取或展示环境变量。README 与安全说明需告知“在不可信仓库中执行写操作会运行其 hooks”。
- **safe.directory 不自动修改**：遇到 `dubious ownership` 只展示原因与可复制的 `git config --global --add safe.directory <path>` 命令，由用户决定。
- **确认对话框**：M1 覆盖丢弃改动、删除未跟踪文件、强制删除未合并分支；parity 增加全部 §8 对话框（拉取/推送/获取/分支/合并/贮藏/丢弃/标签/重置/变基/拣选/回退/克隆/远端/设置/Git Flow）。确认文案写明对象与后果（见[交互规格 §8](interactions.md#8-对话框)）；选择/文件回落与禁止状态见 §10。
- **输出脱敏**：错误展示前按[数据模型 §8](data-model.md#8-错误)脱敏（URL 用户信息、token/password 字段），不显示环境变量；诊断文本超 64 KiB 截断（含截断提示，冲突类操作的 stdout 同样脱敏）。
- **不自动删锁**：`index.lock` 占用只提示，不替用户删除 `.git/index.lock`。
- **文件系统边界**：读取工作区文件、删除未跟踪文件前，将路径与 `RepoInfo.Root` 做 `filepath.Rel` 检查（不得逃出根目录，符号链接按 `os.Stat` 语义处理）；只读上限 2 MiB；删除未跟踪文件必须用户确认。
- **不改写 `.git`**：所有仓库写入交给 `git` 的原子机制（锁文件、对象写完再更新引用）；本应用对 git 目录只做两件事：`os.Stat` 判断固定标记文件是否存在（进行中操作检测），以及 `git rev-parse` 拿到路径；不读写 `.git` 内文件内容。
- **监听只做提示**：监听不可用/超限时退回手动 + 聚焦刷新，不作为状态真相来源。
- **崩溃安全**：应用不持有需要回放的写状态；崩溃最多丢失未落盘的配置（300 ms 合并窗口）与内存草稿，不会损坏仓库。
