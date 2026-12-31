# 性能设计

> 本文定义 Lithe 的性能预算、卡顿根因与对应策略，以及开发中必须遵守的硬规则。
> 最后更新：2026-12-30 · 状态：M1 实现记录（预算目标仍有效；真实 10k 基准未达标，真机验收未完成）

## 1. 性能预算（目标）

| 指标 | 目标 | 测量方式 |
|---|---|---|
| 冷启动到首帧 | ≤ 300 ms（SSD、常规开发机） | 启动计时埋点；空仓库与万级提交仓库各测一次 |
| 空闲 CPU | 0%（无轮询、无动画时窗口完全静止） | 系统监视器 / 进程采样 |
| 常驻内存 | 常规使用 ≤ 120 MB；无 WebView / GPU 进程 | 任务管理器 / `ps` |
| UI 线程单次工作 | 输入、选择、滚动每帧 ≤ 8 ms 的脚本工作；无任何阻塞调用 | `MYGO_FRAME_STATS=1`、`ui.Tester` 的 `Stats()` |
| 点击 → 可见反馈 | ≤ 1 帧（同帧置灰/行内处理中） | 视图测试 + 帧统计 |
| 加载/操作 > 300 ms | 必有可见等待提示（顶栏任务名、骨架或 pending），页面不冻结 | 慢仓库/慢网络场景计时与目检 |
| 外部文件变化 → 界面刷新（默认配置） | ≤ 3 s 去抖窗口 + 单次刷新耗时 | 批量写文件计时；默认 `watch.debounceMs=3000` |
| 工作区刷新（含渲染） | 常规仓库（≤ 2,000 文件变更）≤ 100 ms；10,000 文件变更不阻塞界面 | 基准仓库计时 |
| 日志首屏（400 条 + 图布局） | ≤ 150 ms（仓库本地热缓存） | 基准仓库计时；含 `git log` 进程启动 |
| 差异打开（≤ 5,000 行文本） | ≤ 80 ms 到可交互；大文本后台比较 | `DiffState.Comparing()` / 计时 |
| 列表滚动 | 万行列表与百行列表同速（只构建可见行） | 合成数据视图测试 + 真机滚动 |
| 选择响应 | 单击/方向键切换 ≤ 1 帧内反馈（详情可异步跟进） | 目视 + 帧统计 |

> 所有“实测”都应在同一台基准机器、同一组基准仓库（空仓库 / 常规业务仓库 / 10k 提交 + 2k 分支 / 含大文件仓库）上记录，并写入发布说明。

## 2. 卡顿从哪里来

社区对传统 Git 客户端的吐槽，绝大多数可以归到下面七类。Lithe 对每一类都有明确对策：

| # | 根因（典型表现） | Lithe 的对策 | 验证方式 |
|---|---|---|---|
| 1 | **在 UI 线程跑慢活**：拉取、推送、刷新状态时界面转圈或假死 | 所有 git 调用在后台 goroutine；UI 只处理结果；网络操作可取消并显示进度文案 | 代码审查 + 慢仓库测试：操作期间仍可滚动、切分支查看历史 |
| 2 | **重型运行时**：WebView/Electron 启动慢、内存高、首屏白屏 | MyGo 原生 GPU 绘制，单 Go 二进制；首帧只画骨架 | 冷启动计时、内存采样 |
| 3 | **全量列表构建**：每次刷新重建所有提交行/文件行，滚动掉帧 | `ui.List` 虚拟化 + 固定行高；侧栏分组建在 `ScrollView` 中但规模有限；提交图只画可见行 | 万行合成列表滚动帧率；`Tester.Stats().Made` 预算 |
| 4 | **刷新风暴**：文件监听一有风吹草动就全量刷新；多次刷新互相覆盖 | 只监听当前仓库；事件尾部去抖（默认 3 s，可配置）+ 最大等待 15 s，窗口内合并为一次刷新；手动、切换仓库、操作后刷新共用同一入口且立即执行；异步结果按 key/代际丢弃 | 模拟批量写 1,000 个文件，统计 git 调用与重渲染次数；切换仓库只刷新新仓库一次 |
| 5 | **重复且低效的 git 调用**：每个文件起一个进程；一次刷新跑十几条命令 | 一次 `loadMeta` 并发完成状态+引用+stash+远程（正常分支复用当前 ref 的短 OID，省去 `rev-parse`）；批量操作一次传多个路径；差异按选中懒加载且有缓存 | 用包装脚本/计数器统计一次交互的 `git` 进程数 |
| 6 | **解析与算法退化**：按行切分导致边界错误重试；O(N²) 字符串拼接或图布局 | `-z` NUL 解析、`bytes`/`bufio` 扫描；图布局 O(N·L)；文档解析全部有单测 | 10 万行 `status` 解析基准、10k 提交图基准 |
| 7 | **慢在意外的地方**：打开 50 MB 二进制/大文件就卡死；凭据提示让进程无限挂起 | 文本读取 2 MiB 上限、二进制快速判定、超限降级；`GIT_TERMINAL_PROMPT=0`；读命令禁用可选锁减少与写操作互斥 | 大文件、含 `NUL` 文件、无网络/错误凭据场景测试 |

## 3. 工程硬规则

以下规则是 Code Review 的拒绝项：

1. **UI 线程不碰磁盘与进程**：视图、事件处理器只做内存操作与状态写入；`git`、`os.ReadFile`、`os.Stat` 一律放到 `ui.NewAsync` 的 fetch、`go` 协程或服务层。例外仅三处：启动进入事件循环前同步读取一次配置（此时还没有界面线程）、配置保存器后台 goroutine 的原子写、`mygo.Dialog` 系统对话框（阻塞式，但由系统接管且用户可取消）。
2. **不缓存 `ui.Element`**：元素只在本次构建有效；跨构建状态一律放信号。
3. **不裸读信号**：组件体里用绑定（属性传信号/函数）或 `Peek`；`Draw` 回调内只 `Peek`，变化时显式 `Repaint`。
4. **写操作串行、读操作可并发**：同一仓库的 index 写入必须串行（服务层互斥），避免 `index.lock` 冲突；只读任务带 `GIT_OPTIONAL_LOCKS=0`，不与写操作争锁。
5. **每次刷新只有一次“真相生成”**：写操作无论成功失败，返回后由应用层只做一次 `refreshRev++`（失败也可能改变工作区）；不允许每个面板各自决定何时刷新，避免数据不一致。
6. **尽早取消**：所有 fetch 使用传入的 `ctx`；`exec.CommandContext`；选择切换不等待旧请求（`ui.NewAsync` 自动取消），切换仓库/关闭窗口取消该仓库全部任务。
7. **有界数据**：诊断文本上限 64 KiB（stderr，冲突类操作可并入 stdout；含截断提示）；结构化 `status`/`log` 的成功输出上限 16 MiB，超限以 `ErrGit` 显式失败、绝不截断后解析；diff/blob 每侧 2 MiB；提交日志分页（400/次），提交图列宽上限 8。
8. **批量优先**：`stage/unstage/discard` 接受多路径一次执行，禁止对 N 个文件循环起 N 个 git 进程；路径集经 `--pathspec-from-file=-` + `--pathspec-file-nul` 由 stdin 传，避免 Windows CreateProcess 的 32,767 字符 argv 上限（见 §6.13）。
9. **文件监听只做提示且只盯当前仓库**：使用 `fsnotify v1.10.1`（Windows ReadDirectoryChangesW / Linux inotify / macOS kqueue），三端都显式递归添加目录（覆盖 `RepoInfo.Root`、`GitDir` 根与 `CommonDir/refs`，进行中标记只查 `GitDir`），共用 10,000 目录上限；达到上限或监听失败时降级为手动 + 聚焦刷新。同一时刻只监听当前打开的仓库，切换仓库立即刷新一次并丢弃旧监听事件；事件尾部去抖（默认 3 s，`watch.debounceMs` 可配）+ 最大等待（默认 15 s，`watch.maxWaitMs`），窗口内多文件变化合并为一次整快照刷新；刷新在途时新事件只排队一次尾部补刷；窗口不可见时事件只记 `dirty`，恢复可见/聚焦时立即刷新一次。
10. **昂贵视图惰性化**：DiffView 只在有选中文件时创建；提交详情只加载选中项；并排/统一切换通过 `DynamicOn` 重挂载。
11. **避免大范围 `Dynamic`**：`ui.Dynamic` 内的所有信号变化都会重建整块；仅对确实需要整体替换的小块使用 `DynamicOn(key)`，其余用绑定、`Show`、`For`。
12. **样式用属性与状态**：hover/pressed 用 ant/MyGo 的内置状态样式，不要用 hover 信号触发整行重建。
13. **统一用 ant 控件与 Token**：通用控件一律用 mygo-antdesign v2；M1 只在启动时解析主题并 `ant.Apply` 一次（不做运行中切换、不轮询；`system` 读取启动时系统亮暗，切换需重启）；M2 的主题/密度切换（待 MyGo 上游提供外观信号）属于低频事件，走“`ui.Watch` 监听主题信号 → `ant.Apply` → 主题修订号自增 → `ui.DynamicOn` 重建根视图”的一次性流程；列表用 `ant.List`（底层 `ui.List` 虚拟化）并固定 `RowHeight`，提交图等自绘区域只读 Token 颜色。
14. **操作必有即时反馈与可见等待**：点击写操作同一帧进入忙碌态（控件置灰/行内 spinner）；持续 ≥ 150 ms 显示工具栏任务名（网络操作带取消）；首次加载用骨架；已有数据刷新保留旧内容只加轻量 pending；禁止阻塞式进度 Modal 与假百分比。进度提示与可用性规则见[交互规格 §10](interactions.md) 与 §2.1/§2.4。

## 4. 关键路径设计

### 4.1 仓库打开

```text
点击仓库 / 启动恢复
  └─ 立即显示主布局骨架（侧栏分组头 + 内容区 + Loading 占位）
       └─ 后台 loadMeta（status + refs + stash）
            ├─ 完成 → 侧栏/工作区徽标绑定更新（仅更新变化的文本与列表）
            └─ 同时后台 loadLog（并行）→ 提交列表与图出现
```

- 不等待 git 结果再开窗；窗口内用 `ui.Loading` 占位，首次结果到达后只局部更新。
- 打开到旧仓库时，先用已缓存的最近仓库路径与窗口布局立即出界面。

### 4.2 刷新调度：去抖与合并

- 入口唯一：`app.refresh(reason)`，按原因分两种执行方式——**立即**（手动刷新、窗口重新聚焦、切换/打开仓库、写操作返回（无论成败））与**去抖**（文件监听）。两者共用同一份快照刷新与代际校验，规则见[架构设计 §4.5](architecture.md#45-文件监听与刷新调度)。
- 监听调度器每个仓库一个、只服务当前仓库：事件只置 `dirty` 并重置尾部去抖计时（默认 3 s，`watch.debounceMs` 可配，0 关闭）；自首个事件起最长等待 15 s（`watch.maxWaitMs`）强制刷新一次，避免构建/checkout 持续写入把刷新饿死。窗口内任意多文件变化只产生一次刷新。
- 立即刷新执行时清除待触发的去抖计时；刷新在途时到达的事件只置 `dirty`，本轮结束后补一次尾部刷新，不并发第二轮。
- 切换/打开仓库：停旧监听、取消旧计时、丢弃旧仓库事件，`repoGen++` 并立即刷新一次。非当前仓库不监听、不刷新。
- `refresh()` 只做 `refreshRev++`。`meta` 与 `log` 的 async key 都包含 `{repoGen, refreshRev}`；key 连续变化由 `ui.NewAsync` 取消前一次并只保留最后一次。
- 正在进行的 diff 加载同样以 `refreshRev` 为 key 的一部分，刷新后自动重取（例如编辑器改了文件）。

### 4.3 提交图与列表

- `loadLog` 一次 `git log` 取 400 条；提交列表用 `ant.List`（返回 `*ui.ListElement`，底层仍是 `ui.List` 虚拟化），固定行高（28 DIP）；`EndReached` 距底部 50 行时 `limit += 400` 重新请求（保持顶部条目位置，用户无跳动）。
- 列表项 key 用提交哈希；行内只有文字与自绘泳道，不挂子组件；选中状态由 `Select` 管理，仅两行样式变化。
- 过滤词变化只在前端过滤已加载集合（memo），不触发 git；底部提示“仅过滤已加载的 N 条提交”。
- 泳道布局与解析在 fetch goroutine 中完成，主线程只接收不可变 `LogModel`。

### 4.4 差异查看器

- 使用 MyGo `ui/editor.DiffView`：只布局/绘制可见行；超过 10,000 行或 1 MB 的文本由框架自动挪到后台比较，`Comparing()` 期间界面可操作。
- 读取侧再设 2 MiB 上限；二进制/超限走降级提示，不创建 DiffState。
- DiffState 挂在 `ui.DynamicOn` 内，按“文件标识 + 差异数据副本”为 key：切换文件才重建；`ui.Loading` 只在首次无数据时占位，切换文件时保留旧内容并显示轻量 pending 指示，避免闪烁。
- 已读两侧文本保留最近 8 个文件（总量 ≤ 16 MiB，LRU；缓存键 `{RepoGen, Rev, FileDiff.Key}`，刷新重新读取但不改文件身份 key，见[架构 §5.5](architecture.md#55-差异获取规则)），来回切换文件不重复读盘。
- 语法高亮按扩展名选语言（`editor.LanguageFor`），未知扩展名走纯文本。

### 4.5 侧栏

- 侧栏用 `ui.ScrollView` + `ui.For`：引用数量通常为几十到几百；单行结构简单，构建成本低。
- 若后续遇到上千引用场景：按分组折叠默认只展开 Workspace 与当前分支所在分组；超过阈值（如 300 条）分组默认折叠并显示数量，展开时仍可用。该优化在 M2 视实测决定。
- 选中态用 `s.When(active == id, …)` 仅唤醒样式变化的两行；hover 用内置状态样式。

### 4.6 长驻进程与队列

- 写操作队列长度 1（FIFO）：用户连续点击 Fetch/Pull 时排队并禁用重复按钮（`busyCount > 0` 时对应按钮置灰，或按操作类型禁用）。
- 网络操作无自动重试；失败即返回错误详情。克隆支持取消（`ctx` 取消子进程）。
- 应用退出时取消所有进行中任务，不等待网络操作完成。

## 5. 反模式清单（不要这样写）

- ❌ 在视图函数体或 `OnClick` 里直接 `exec.Command("git", …).Output()`。
- ❌ 把 `ui.Element` 存进 `App` 结构体或 goroutine。
- ❌ 在 `Draw` 回调里 `signal.Get()`（应 `Peek()` + `Repaint()`）。
- ❌ 在 `ui.Dynamic` 里读取与结构无关的高频信号（如鼠标位置、列表滚动、全量刷新版本号）。
- ❌ 为了“实时”把刷新间隔设成 100 ms 以下，或每个文件事件都 `refreshRev++`。
- ❌ 给每个打开过的仓库都挂文件监听，或在监听回调里按路径改动列表（应只监听当前仓库并触发整快照刷新）。
- ❌ 每个文件一次 `git add`；每次按键重新 `git status`。
- ❌ 在 `ui.Scroll` 里全量构建数千行（应使用 `ui.List`/`ui.Outline`）。
- ❌ 把整个 diff 字符串做大量 `strings.Split` 后再拼接（DiffView 已按行处理）。
- ❌ 读文件不设上限、`os.ReadFile` 直接吞掉 100 MB 文件。
- ❌ 在列表项里读取全局“是否选中”以外的高频信号导致所有行重算。
- ❌ 运行时只调用 `ant.Apply(...)` 却期望已建控件立即换肤（ant 控件的度量与派生色在构建期求值，必须配合根视图重建）。
- ❌ 在窗口缩放、滚动或每个输入事件里更换主题/密度并重建根视图（重建只属于低频切换）。

## 6. 测量与回归

### 6.1 工具

- `MYGO_FRAME_STATS=1`：打印超过 8 ms 的帧及其 build/layout/paint 耗时。
- `ui.NewTester` 的 `Stats()`：在测试里断言“改变一个选择不新建节点”“更新提交信息不重建列表”。
- Go 基准：`go test -bench=. -benchmem` 覆盖状态解析、日志解析、图布局、差异截断判定、过滤。
- 刷新调度器单测：假时钟覆盖“窗口内多事件只刷一次”“持续事件命中最大等待”“在途刷新后补刷一次”“切换仓库丢弃旧计时与旧事件”。
- 真机验收：Windows / macOS 各一台，使用固定基准仓库（脚本生成：10k 提交、300 分支、2k 文件变更、含重命名/中文/空格文件名/1 个 20 MB 二进制）。

### 6.2 每个里程碑的回归清单（M1 起执行）

- [ ] 冷启动首帧时间不超过预算或较上一里程碑无 >20% 回退。
- [x] 空闲 30 秒 CPU 采样为 0%，无持续重绘。见 §6.21。
- [x] 10k 提交仓库：滚动到底部触发续载不超过 2 次卡顿（>50 ms 的主线程任务为 0）。见 §6.28（自动化 Tester 合成10k，全程续载至末行；帧级）。
- [x] 2k 文件变更仓库：全选暂存后台执行期间，界面仍可滚动与切换选择。见 §6.24（自动化 UI 级，真实 repo+Stage）。
- [x] 打开 20 MB 二进制文件差异：1 帧内给出“二进制/过大”提示，无内存飙升。见 §6.30（自动化Tester首帧+加载分配代理级，.bin明显扩展名；非真机）。
- [x] 网络断开时 Fetch/Pull/Push：≤ 超时时间内返回，错误详情清晰，UI 可继续操作。见 §6.24（loopback 真实连接失败级）。
- [x] 修改文件触发监听：默认 3 s 后自动刷新一次；3 s 内连续写 1,000 个文件只刷新一次；连续写 30 s 时在 15 s 最大等待处至少刷新一次（无饥饿、无风暴）。见 §6.24（真实 fsnotify+时钟 watcher 级）。
- [x] 切换仓库：立即刷新新仓库一次；旧仓库残留的事件与计时器不再触发任何刷新。见 §6.23（自动化测试级）。
- [x] 连续快速切换 5 个提交：只显示最后选中提交的详情与差异（无过期结果覆盖）。见 §6.23（自动化测试级）。
- [x] 点击写操作 1 帧内出现反馈（按钮置灰/行内 spinner）；网络操作 ≥ 150 ms 必现顶栏任务名与取消按钮；操作期间列表仍可滚动、切换视图，无阻塞式进度弹窗。见 §6.25（自动化测试级，组合证据）。
- [x] 启动时应用浅色/深色主题、窗口缩放：无布局抖动，DiffView 正常重排。见 §6.26（自动化 Tester 帧级，有限离散尺寸稳定帧）。

最新局部证据见 §6.11（真实监听）、§6.12（History 快速切换）、§6.13
（2k 文件全选暂存期间的交互）、§6.14（网络失败 Fetch/Pull/Push）、
§6.15（150 ms 忙碌区/取消/视图切换）、§6.16（10k History 滚动续载）、
§6.17（启动主题/窗口缩放 DiffView 重排）、§6.18（页签切换/刷新 10k History
节点分配）、§6.19（冷启动到首帧进程计时）、§6.20（10k History 真机滚动
续载帧统计）、§6.21（真机空闲 30 秒）、§6.22（20 MiB 二进制旧build局部
真机，提示在第二帧的历史记录，见§6.30）、§6.23（第8/9项自动化测试级）、
§6.24（第4/6/7项自动化/真实时钟级）、§6.25（第10项自动化测试级组合证据）、
§6.26（第11项自动化Tester帧级）、§6.27（R41冷启动复测仍超300ms，第1仍不勾）、
§6.28（第3项自动化Tester合成10k全程续载至末行）、§6.29（R43重启持久化自动化
clean full）与 §6.30（R45第5项自动化Tester首帧+加载分配代理级）；**第2、3、
4、5、6、7、8、9、10、11项已勾（第2为真机；第3自动化Tester合成10k帧级；
第4自动化UI；第5自动化Tester首帧+分配代理；第6 loopback；第7真实时钟
watcher；第8/9/10自动化测试级；第11自动化Tester帧级），其余1项（第1）
仍未勾**。R41 §6.27 在干净重建的当前 HEAD 上重测冷启动：空仓库13次
327.649–1349.290ms（中位550.543）、10k仓库8次321.392–1227.894ms（中位
482.440），**21/21 >300ms，第1项仍不勾**；无同负载基线，不归因代码回归。


### 6.3 性能问题处理流程

1. 用基准仓库复现并记录（帧统计、进程计数、内存）。
2. 判断类别：主线程阻塞 / 过度重建 / 重复 git 调用 / 数据量无界 / 算法退化。
3. 修复后补一条自动化测试或基准，防止回归；必要时更新本文预算表与 `docs/architecture.md`。

### 6.4 M1 实现时的合成基准记录（2026-12-29）

环境：Windows amd64，13th Gen Intel(R) Core(TM) i7-1360P，Go 1.27.3，
Git 2.52.0。命令：

```sh
go test -run '^$' -bench 'Benchmark(LayoutGraph10k|ParseStatus10k|Filter10kCommits)$' -benchtime=1x -benchmem .
```

结果（单次调用，用于防回退，不等同于端到端帧预算）：

| 基准 | 时间/次 | 分配/次 | 分配次数/次 |
|---|---:|---:|---:|
| `BenchmarkParseStatus10k` | 15.6 ms | 9.9 MB | 40,046 |
| `BenchmarkLayoutGraph10k` | 4.2 ms | 3.8 MB | 30,000 |
| `BenchmarkFilter10kCommits` | 10.8 ms | 5.4 MB | 20,001 |

对真实临时仓库（`tools/benchrepo` 生成：10,000 提交、300 本地分支、
2,000 个工作区文件改动、20 MB 未跟踪二进制）运行：

```sh
LITHE_BENCH_REPO=<generated-dir> \
  go test -run '^$' -bench 'Benchmark(LoadMetaReal|LoadLog400Real)$' -benchtime=5x -benchmem .
```

| 真实命令路径 | 时间/次（5 次平均） | 分配/次 | 预算 | 结论 |
|---|---:|---:|---:|---|
| `BenchmarkLoadMetaReal`（status + refs + stash + remote + ops） | 2,588 ms | 2.3 MB | 2k 文件工作区刷新 ≤100 ms | **未达标** |
| `BenchmarkLoadLog400Real`（400 条 + 图布局） | 725 ms | 0.9 MB | 首屏 ≤150 ms（热缓存） | **未达标** |

这两个数是在刚生成的冷仓库、Windows 上包含真实 `git` 子进程启动的
实测（同机单次 git 进程本来偏慢）；它们不是可忽略的测量误差，也尚未做
热缓存复测或定位是哪一段 git/解析耗时。因此 M1 性能预算不能标为通过；
需要后续按 §6.3 对真实仓库做 profiling，再决定是否通过减少命令数、调整
分页或缓存改善，不能把此处的数字删掉后宣称达标。

`tools/benchrepo` 已可生成 10k 提交、300 分支、2k 工作区文件和 20 MB
二进制的可复现仓库；本次实跑生成用时约 22.7 s，`main` 历史为 10,000 提交、
本地分支计数 301（含 `main`）。`TestLargeWorkcopyListVirtualizesAndSelectionDoesNotRebuildAll`
记录 2000 行工作区视图初始 `Stats().Made=205`、切换选中 `Made=80`（阈值分别
500/200），证明列表按可见行构建而非整表重建。

冷启动、空闲 CPU、真机滚动帧、网络超时、监听风暴和 §6.2 的全项真机人工
验收尚未完成。`docs/acceptance/parity/README.md` 记录了 2026-12-30 三次
局部 CUA 真机走查：第一轮（`889fbd3`）打开/暂存/提交/History/Search/分支，
第二轮（`ce0496b`）hunk 丢弃、stash 创建与只读详情、annotated tag、rebase
冲突中止和解决暂存后的继续，第三轮（`ad24f9b` 及后续修复）重置所有（hard
reset to HEAD）、真实 merge 冲突中止与解决暂存后的继续，并修复合并冲突
内联错误只显示 `git merge failed (exit 1)` 的分类问题；三轮都只覆盖局部，
不能当作 §6.2 的端到端验收。`docs/acceptance/m1/` 的六张截图来自
`ui.NewTester`，是亮/暗视图验收图，不是真机截图。因此 §6.2 的复选框保持
未勾选；不得把合成数字或测试器截图当作端到端验收结果。

### 6.5 M1 任务 11 复测（2026-12-30）

环境：2026-12-30 05:57 +08:00，Windows 11 专业版 amd64，13th Gen Intel(R)
Core(TM) i7-1360P，Go 1.27.3，Git 2.52.0.windows.1。此节追加在旧记录之后，
§6.4 的 2026-12-29 数据保留不动。

本次新建临时基准仓库（不提交生成物）：

```powershell
go run ./tools/benchrepo -dir "$env:TEMP\lithe-bench-10k-task11-20261230"
```

生成输出：`created ... with 10000 commits, 300 branches, 2000 files, 20 MiB binary`；
生成耗时 2.905 s；随后核对 `main` 为 10,000 提交、本地分支 301 个（含
`main`）、工作区 2,001 个条目（2,000 个改动文件 + 未跟踪的 20 MiB
`big.bin`）。基准在仓库刚生成后运行，没有人工清 OS 文件缓存，**不是冷启动
验收**。

#### 6.5.1 真实 10k 仓库

```powershell
$env:LITHE_BENCH_REPO="$env:TEMP\lithe-bench-10k-task11-20261230"
go test -run '^$' -bench 'Benchmark(LoadMetaReal|LoadLog400Real)$' -benchtime=5x -benchmem -count=1 .
```

同一命令连续跑了两轮，原始输出如下。

第一轮：

```text
BenchmarkLoadMetaReal-16      	       5	1245391440 ns/op	 2344966 B/op	    9689 allocs/op
BenchmarkLoadLog400Real-16    	       5	 300150680 ns/op	  967393 B/op	    5981 allocs/op
PASS
ok  	github.com/lishuangquan1987/lithe	11.134s
```

第二轮：

```text
BenchmarkLoadMetaReal-16      	       5	2240738860 ns/op	 2377905 B/op	    9688 allocs/op
BenchmarkLoadLog400Real-16    	       5	 684782240 ns/op	  919608 B/op	    5978 allocs/op
PASS
ok  	github.com/lishuangquan1987/lithe	20.934s
```

| 真实命令路径 | 本轮两轮 5x 时间/次 | 分配/次（第一轮） | 预算 | 结论 |
|---|---:|---:|---:|---|
| `BenchmarkLoadMetaReal`（status + refs + stash + remote + ops） | **1,245–2,241 ms** | 2,344,966 B / 9,689 次 | 2k 文件工作区刷新 ≤100 ms | **未达标** |
| `BenchmarkLoadLog400Real`（400 条 + 图布局） | **300–685 ms** | 967,393 B / 5,981 次 | 首屏 ≤150 ms（热缓存） | **未达标** |

两轮之间代码没有变化，但 Meta 相差约 1.8 倍、Log 相差约 2.3 倍；同一
Windows 工作机上的计时波动很大。两轮都高于预算，不能拿第一轮的较低数值
宣称达标或宣称性能已改善；同样不能把某个单次样本当作稳定的热缓存 SLA。
本轮记录时尚未完成逐命令/逐阶段 profiling，也没有修改产品性能代码。
随后在 §6.6 补充了逐命令拆分测量。下一步可对比同一仓库重复运行前清空缓存
与不清空的结果，并继续对比 `parseLog`、
`layoutGraph` 等纯 CPU 段；优先确认 `loadMeta` 的多个子进程启动、
`status`/`for-each-ref` 输出量，以及 `loadLog` 的 git 扫描是否占主导。
没有这些分段证据前，不贸然加缓存或减少命令，以免引入陈旧状态或回归。
§6.2 的复选框继续保持未勾选。

#### 6.5.2 合成基准

```powershell
go test -run '^$' -bench 'Benchmark(LayoutGraph10k|ParseStatus10k|Filter10kCommits)$' -benchtime=5x -benchmem -count=1 .
```

```text
BenchmarkLayoutGraph10k-16      	       5	   3508040 ns/op	 4087907 B/op	   30001 allocs/op
BenchmarkParseStatus10k-16      	       5	   9472040 ns/op	 9903814 B/op	   40045 allocs/op
BenchmarkFilter10kCommits-16    	       5	   7332940 ns/op	 5606912 B/op	   20001 allocs/op
PASS
ok  	github.com/lishuangquan1987/lithe	0.464s
```

与 §6.4 的 1x 旧记录相比：LayoutGraph 4.2→3.5 ms，ParseStatus
15.6→9.5 ms，Filter 10.8→7.3 ms。它们是纯函数回归基线（本次 5x 的
单次均值），不是端到端帧预算；不能代替上面的真实仓库测量。

#### 6.5.3 Search/AllHistory 与 History query 新基准

新增 `parity_bench_test.go`，用同一命令 `-benchtime=5x -benchmem -count=1`
运行；真实仓库项用 `LITHE_BENCH_REPO`，纯内存项不要求该变量。原始输出：

```text
BenchmarkSearchLoadedMessage10k-16          	       5	    970440 ns/op	     256 B/op	       1 allocs/op
BenchmarkSearchLoadedPath10k-16             	       5	    604640 ns/op	     256 B/op	       1 allocs/op
BenchmarkSearchDebounceReschedule-16        	       5	       400.0 ns/op	      64 B/op	       1 allocs/op
BenchmarkSearchAllHistoryMessageReal-16     	       5	 344569800 ns/op	  179969 B/op	    1159 allocs/op
BenchmarkSearchAllHistoryPathReal-16        	       5	 382074320 ns/op	  186491 B/op	    1147 allocs/op
BenchmarkSearchLoadedPathIndex400Real-16    	       5	 230151580 ns/op	  454934 B/op	    1557 allocs/op
BenchmarkHistoryAllBranches400Real-16       	       5	 411430400 ns/op	  891305 B/op	    5989 allocs/op
BenchmarkHistoryAuthorFilter400-16          	       5	    150620 ns/op	  145664 B/op	     401 allocs/op
PASS
ok  	github.com/lishuangquan1987/lithe	15.499s
```

| 新基准 | 实际测的内容 | 时间/次（5x 均值） |
|---|---|---:|
| `SearchLoadedMessage10k` | 纯内存 `searchCommits`：10k 行，消息 "commit 9999"（大小写不敏感、字面子串），无 git | 0.97 ms |
| `SearchLoadedPath10k` | 纯内存 `searchCommits`：10k 行、每行 `Paths`，路径 "file-9999.go" | 0.60 ms |
| `SearchDebounceReschedule` | 非首次输入再调用 `searchDraftChanged` 重排 250 ms timer 的 CPU 成本；假时钟，确认没有执行查询。定时语义另由 `TestSearchViewDebouncesAndSearchButtonAccelerates` 用 250 ms 假时钟验证（首字符/按钮立即、后续输入去抖、清空立即） | 0.0004 ms |
| `SearchAllHistoryMessageReal` | 真实 10k 仓库 `loadSearchAll` 消息 "benchmark commit 9999"，`--all --grep --fixed-strings` 扫全部历史，返回 1 条 | 344.6 ms |
| `SearchAllHistoryPathReal` | 真实 10k 仓库 `loadSearchAll` 路径 "file.txt"，走 `NoLiteralPathspec` + `:(literal,icase)`；这个 fixture 每个提交树相同，Git 历史简化只报 1 条，但仍扫描全部历史 | 382.1 ms |
| `SearchLoadedPathIndex400Real` | 真实 10k 仓库取出 400 个 hash 后，额外执行 `loadSearchPaths`（一次 `--name-status -z -M -m --stdin` 路径索引）；不含已测的 `loadLog` 400 和内存过滤 | 230.2 ms |
| `HistoryAllBranches400Real` | 真实 10k 仓库 `loadHistory`，`HistoryAllBranches` + 日期序，400 条 + 布局 | 411.4 ms |
| `HistoryAuthorFilter400` | 纯内存 `filterHistoryByAuthor` 扫描 400 行、无匹配；不启动 git | 0.151 ms |

作者过滤按设计在已加载行上做，不进入 Git；上表分开记录其成本，未把它混入
`HistoryAllBranches400Real`。本轮 AllBranches 比同轮 `LoadLog400Real`
（当前分支）的 300–685 ms 高出约 111 ms（仅第一轮数字可比，波动很大，
不作精确倍数结论）。所有 AllHistory 搜索仍需要扫描整个仓库，百毫秒级
成本与预算的取舍应留给真机交互体验验收；上述数字不是 UI 帧耗时。
新基准也出现过一轮较慢样本（如 AllHistory 消息首次 724.6 ms、路径索引
427.5 ms）。那次首次运行因把 `SearchAllHistoryPathReal` 的命中数误断言为
400（该 fixture 实际只命中 1 条）而中止；修正断言后整组干净重跑，上表取
重跑值。因此这些数字只报告量级，后续稳定基准需要多次 `-count` 取样或中位数。

`TestLargeWorkcopyListVirtualizesAndSelectionDoesNotRebuildAll` 保留并通过。
2026-12-30 `-count=3` 实测 2,000 行工作区视图初始 `Stats().Made=255`
（三次一致）、切换选中增量 113/113/105（阈值 500/200）。§6.4 的
205/80 是 2026-12-29 的旧记录，保留作比较，不是当前值。

本轮补齐 UI 重建回归：`TestSearchQueryAndSelectionDoNotRebuildAll`（10k
loaded rows）初始 Made=432（阈值 <600），收窄查询到 1 条增量 1（阈值
<100），切换 Search 结果选中增量 70（阈值 <200）；`TestHunkPanelKeepsScrollOnUnchangedRefresh`
（16 个 hunk）刷新后 Made 增量 16（阈值 <100），同时仍保持滚动位置。
页签的节点计数阈值在本轮未新增，只有原有页签状态/代际行为测试；
因此 Step 1 的“页签不每次重建”没有 `Stats().Made` 量化断言，最终验收
不能把该子项写成全量达成。搜索/hunk 的上述阈值回归均实测通过。

后续 2026-12-31 的 §6.18 已补上页签的 `Stats().Made` 量化断言，并保留
此段作为 2026-12-30 当时状态；10k 的 `loadMeta`/`loadLog400` 时间预算仍
未达标，Step 1 仍未完成。

### 6.6 逐命令 profiling（2026-12-30 同日续测）

为定位 §6.5 的未达标来源，用同一台机器上重新生成的 10k 仓库
（10,000 提交、301 本地分支、2,001 条工作区改动、20 MiB 二进制）运行一个
未提交的临时 Go 测试：分别计时 `loadMeta` 的五个只读子步骤，然后直接
调用完整 `loadMeta`、`loadLog(..., 400, ...)`；每轮都是同一仓库的连续重复
调用（没有清 OS 缓存，也不是冷启动）。两次临时测试的逐轮结果如下，单位
均为毫秒：

| 轮次 | status | rev-parse --short | for-each-ref | stash list | remote | loadMeta 总计 | loadLog400 |
|---|---:|---:|---:|---:|---:|---:|---:|
| A0 | 112 | 121 | 336 | 114 | 116 | 797 | 256 |
| A1 | 150 | 120 | 417 | 137 | 128 | 1404 | 378 |
| A2 | 257 | 234 | 491 | 244 | 287 | 1212 | 324 |
| B0 | 87 | 79 | 321 | 113 | 124 | 851 | 236 |
| B1 | 145 | 128 | 357 | 257 | 186 | 1099 | 275 |
| B2 | 235 | 208 | 383 | 211 | 163 | 1144 | 359 |

另用同一 runner 的四个并发槽同时运行 `for-each-ref`、`stash list`、
`remote`、`rev-parse --short`（省略必须先做的 `status`）：B 三轮分别为
**455 / 553 / 682 ms**，相对同轮四个命令的串行合计约 604 / 926 / 966 ms，
只能节省约 25–45% 墙钟。数据表明主要成本是 Windows 上反复启动 Git 子进程
（同机单个只读 git 进程约 80–490ms，`for-each-ref` 通常最大）；解析和图
布局的纯 CPU 合成成本只有毫秒级（§6.5.2），不是主因。即使把四个独立读
并发，单次 `git status` 自身在测得的轮次中也要 87–257ms，仍远高于
loadMeta ≤100ms 的预算，并可能把 4 个 runner 槽占满，增加读写争用与竞态
风险。因此该轮（§6.6）**未实施并发化或缓存优化**，如实保留未达标结论；
后续若继续优化，应优先做跨仓库的 git 子命令合并（减少进程启动次数）或以
真实端到端测量验证收益/语义，而不是把毫秒级纯函数微优化当作达标。

### 6.7 `loadMeta` 只读并发与 ShortOID 复用（2026-12-30 续测）

§6.6 后实测了有限优化：`loadMeta` 把互不依赖的 `status`、`for-each-ref`、
`stash list`、`remote` 并发执行（仍受全局 4 槽限制）；正常分支的
`Branch.ShortOID` 复用同批 refs 中当前分支的 `%(objectname:short)`，并校验
它与本次 status 的完整 OID 前缀一致，分离 HEAD/不一致/缺失才回退
`rev-parse --short HEAD`。不改 UI，不缓存跨刷新状态，不减少 `status` 的
源数据。

环境同 §6.5（Windows 11 amd64、i7-1360P、Go 1.27.3、Git 2.52.0），在同一
10k 仓库（`lithe-bench-10k-round12`：10,000 提交、301 本地分支、2,000 文件
改动、20 MiB 未跟踪二进制，仓库刚生成）上执行
`go test -run '^$' -bench 'BenchmarkLoadMetaReal$' -benchtime=3x -benchmem .`。
同一仓库的优化前对照另用 `git worktree add --detach` 检出 `bc23c03` 执行，
两次测量之间没有清 OS 缓存（这是热缓存基准，不是冷启动验收）：

| 版本 / 运行 | 每次 `loadMeta` 平均 | 分配/次 | 分配次数/次 |
|---|---:|---:|---:|
| 优化前（`bc23c03`）首次基线 | 1358 ms | 2,308,234 B | 9,688 |
| 优化前（`bc23c03`）温缓存对照 2 轮 | 1196 / 1132 ms | 2.31–2.38 MB | 9,691–9,698 |
| 优化后（6 轮 3x，含首次） | **535–739 ms** | 2.12–2.21 MB | 8,656–8,668 |

按轮次中位数，从约 1196 ms 降到约 549 ms（约 -54%，约 2.2 倍；单轮比值
约 1.5–2.2 倍）；
`loadLog400` 未改，仍是 §6.5 的 300–685 ms/次。`LoadMetaReal` 仍约为
100 ms 预算的 5.4–7.4 倍，性能**未达标**，不能勾选 §6.2 或任务 11 步骤 1；
后续还需要减少/合并 Git 子进程（`for-each-ref` 仍是大头）才有机会接近预算。

2026-12-30 又在同规格的新 10k 仓库（`lithe-bench-10k-round14`，与
`lithe-bench-10k-round12` 同一生成参数与机器、热缓存）测量了两个可能继续
缩短的选项：

- `for-each-ref` 完整格式 3 轮为 547/528/523 ms（均值 533 ms）；去掉
  `%(upstream:track)` 后 3 轮为 409/431/392 ms（均值 411 ms），约省
  122 ms（约 23%）。
- `status` 默认 4 轮为 222/197/176/151 ms（均值 187 ms）；
  `--no-ahead-behind` 两个参数顺序各 4 轮，均值分别 175 ms
  （209/144/189/159）与 163 ms（189/151/150/163），只省约 12–24 ms
  （约 6–13%）。

两项均**未采用**：去掉 track 会使 `Ref.Ahead/Behind` 失去数据，
`--no-ahead-behind` 会使 `Branch.Ahead/Behind` 失去数据；两者都是
`docs/data-model.md` 声明的字段，目前只有解析/测试读取，但静默改变契约
超出“行为等价”的优化边界。若要继续，需要另行设计/评审差距的按需计算或
契约变更。`loadMeta` 的 535–739 ms 与**未达标**结论不变，不能勾选
§6.2 或任务 11 步骤 1。

### 6.8 `for-each-ref` 条件字段实验（2026-12-30 续，未采用）

在重新生成的同规格 10k 仓库 `lithe-bench-10k-round15` 上，先前那轮无关
测试进程结束后对 `git for-each-ref`（refs/heads、refs/remotes、refs/tags，
301 行）做了 5 轮交替字段采样。原始样本仍有尖峰，这里只取中位数且不把
本轮绝对值当作稳定 SLA：启动 `rev-parse --is-inside-work-tree` 163 ms、
只取 refname 296 ms、refname+committerdate 326 ms、当前完整格式 668 ms、
无 `upstream:track` 567 ms、`show-ref --head` 328 ms。§6.7 的 535–739 ms
仍是当前 `loadMeta` 的既有空载记录。

两个保留全部字段的 Git 条件格式都实测过，但**均未采用**：

1. 只有 `upstream:short` 非空时才输出 `upstream:track`：在无上游的 10k
   仓库，以及含 ahead/gone 的真实小仓库中，输出与原完整格式 0 差异。
   ABBA 8 轮中位 480→464 ms（约 3%）；但在 `e043264` detached worktree 与
   改后工作树交替跑 `BenchmarkLoadMetaReal` 两轮为旧 749/811 ms、新
   699/866 ms，均值几乎相同（约 780 ms），没有稳定的端到端收益，已回退。
2. 以 `%(upstream)` 为条件并连 `upstream:short`/track 一起跳过：输出仍与
   完整格式一致，但 ABBA 6 轮中位反而 413→541 ms（条件求值成本更高），
   已回退。

保留的代码改动只有 `gitrefs_test.go` 的
`TestLoadMetaRefsKeepRealUpstreamTrack`：在真实仓库验证 main 为
ahead 1/behind 1、behind 分支为 behind 1、gone 远端已删但
`Upstream` 仍为 `origin/gone` 且计数 0、无上游的 plain 分支为空且计数 0，
锁住“性能改动不得静默丢字段”的契约。生产代码与 `refsFormat` 未改；
`loadMeta` 未达标、§6.2 与任务 11 步骤 1 仍未完成。

### 6.9 `loadLog400` 排序/装饰成本探测（2026-12-30 续，未改代码）

在重新生成的新同规格 10k 仓库 `lithe-bench-10k-round19-perf`（10,000 提交、
300 本地分支、2,000 文件改动、20 MiB 未跟踪 `big.bin`，热缓存，同一
Windows/i7-1360P/Go 1.27.3/Git 2.52.0 环境）上先复测当前基线：

```text
BenchmarkLoadMetaReal-16     3  942060567 ns/op  2219402 B/op  8672 allocs/op
BenchmarkLoadLog400Real-16   3  561494100 ns/op   936365 B/op  5978 allocs/op
PASS  ok github.com/lishuangquan1987/lithe 9.286s
```

随后用 PowerShell `Stopwatch` 直接测同一仓库的 raw git 子命令（含 PowerShell
调用开销，轮次间抖动大，只作方向判断，不能当 SLA）：

- `status --porcelain=v2 --branch -z --untracked-files=all` 155–220 ms；
  完整 `for-each-ref` 231–302 ms；`for-each-ref` 去 track 355–425 ms
  （本轮不比完整格式快，噪声大）；`show-ref --head` 220–476 ms。
  `loadMeta` 仍由进程启动与 refs 成本主导，未找到可验证的低风险优化。
- `git log --date-order -n 400`（完整格式）291–325 ms；同命令不带
  `--date-order` 为 248–269 ms；不带 `--decorate=full` 为 318–392 ms
  （与带装饰的 344–480 ms 波动重叠，无稳定省时）。`--date-order -n 1`
  180–200 ms，而普通 `-n 1` 126–135 ms：额外的约 50 ms 主要来自
  `--date-order` 本身，不是 12 字段或装饰。`git rev-list --date-order
  -n 400` 只取 hash 166–191 ms，但还需额外取提交元数据，未证明端到端收益。
- 本 fixture 前 400 个 hash 在 date/plain/topo 输出相同，但 `docs/interactions.md`
  与 `docs/data-model.md` 的契约明确要求日期排序用 `--date-order`、祖先排序用
  `--topo-order`。不能为省约 40–50 ms 改成默认序；去除装饰也无稳定收益。

本轮未采用任何 `loadLog` 优化，未改生产代码；`loadMeta` 942 ms（预算 100 ms）
与 `loadLog400` 561 ms（预算 150 ms）仍未达标，不能勾选 §6.2 或任务 11 步骤 1。

### 6.10 §6.2 局部真机证据：20 MiB 二进制降级与 30s 空闲 CPU（2026-12-30 续）

在已存在的 `build/windows-amd64/Lithe.exe`（mtime 2026-12-30 13:32:44，
19,346,944 B）上，用启动前不存在的隔离
`%APPDATA%\lithe`（仅 `lastRepo`/`recentRepos` 指向基准仓库）恢复打开
`lithe-bench-10k-round19-perf`。新增真实窗口截图
`docs/acceptance/parity/real-cua7-binary-20mb.png`（1334×867）；窗口级 CUA
操作，无系统输入。该次只覆盖以下局部，不把 CUA 往返时间当作帧耗时。
其 `go version -m` 为 `vcs.revision=8326c4d`、`vcs.modified=true`：构建早于
96b9d65 的提交，当时工作树已包含随后提交的 `ui_text.go` stale 文案修复
（二进制含“租约已过期”新文案），所以不是干净的 8326c4d 构建；
`96b9d65..HEAD` 无生产文件差异，该 ui_text 改动不影响 Working Copy
二进制/空闲路径。

- Working Copy 真机显示 `未暂存文件 (2001 文件)`，可见 `? big.bin` 与
  `changed/file 0000 中文.txt…`，侧栏显示 bench 分支与 2001 徽标。
- 选中 `big.bin` 后右 pane 显示 `二进制文件不可预览 · 20.0 MB`
  （`ui_diff.go` 的 `DiffBinary` 分支，截图为证）。第一次窗口级 click 后
  树显示选中了 `changed/file 0000 中文.txt`（右 pane 为“未跟踪文件只能
  整文件暂存”），没有二进制提示；重新读树后用 UIA `SelectionItem.Select`
  成功选中 `big.bin`（该动作报告 `foregroundChanged: true`，之后未再发送
  UI 交互）。只记录了进程 WorkingSet 约 147.7 MB→152.3 MB、私有内存约
  165.9 MB；没有帧耗时或内存时间序列，不能宣称“1 帧内”或“无内存飙升”。
- 选中后不再交互，17:48:38–17:49:08 间隔 30.07 s，`Get-Process` CPU
  总时 28.40625→28.40625 s（delta 0，单核百分比 0%），`Responding=True`，
  WorkingSet 152,272,896→152,260,608 B。该 30 s 窗口的 CPU 采样为 0% 是
  局部证据；未单独验证“无持续重绘”，整项与 §6.2 的整张清单仍不勾选。
- 仍未覆盖：真机滚动帧、冷启动首帧、2k 文件全选暂存期间滚动切换、断网/取消、
  监听风暴、跨平台监听、启动亮暗切换等。已停止自建 Lithe（无残留进程），
  删除临时配置与仓库；仅保留 1 张截图与文档。§6.2、任务 11 步骤 1/4 与
  M1 退出标准仍未完成。

### 6.11 真实 fsnotify + 真实时钟监听验收（2026-12-30 续，Windows + Linux WSL2）

新增 `watchreal_test.go`（仅 `LITHE_REAL_WATCH_TEST=1` 时运行；默认
`go test ./...` 自动 skip，不拖慢套件；未改生产代码）。测试使用
`newTestRepo`/`opsRepoAt` 的真实临时仓库、生产 `startRepoWatcher`（真实
fsnotify）与 `newRefreshScheduler(realSchedulerClock{}, 3s, 15s, ...)`；
共享状态用互斥量串行化以模拟主线程，onRefresh 后 20 ms 调用 `Complete`
模拟一次刷新完成（不运行真实 git/UI），并断言新增 refresh 全为
`reasonWatch`。运行命令：

```powershell
$env:LITHE_REAL_WATCH_TEST='1'
go test -run '^TestRealWatch' -v -count=1 -timeout 2m .
```

Windows 本机（同一 i7-1360P 环境）结果：

- **Burst**：16 个并发 writer 在 1.0855 s 内写完 1000 个新文件（5 次运行
  1.0855–1.3023 s），fsnotify 回调 2000 次，`reasonWatch` refresh 仅 **1 次**，
  距最后事件 **3.00052 s**（各次 3.00030–3.00062 s）；没有 non-watch refresh。
  早先单线程逐文件写入实测 5.41 s，不满足“3 s 内写 1000 文件”的前置，因此
  改用并发 burst；这验证的是 3 s 窗口内的真实 1000 文件写入风暴。
- **Continuous**：每 500 ms 写 `stream.txt` 共 61 次、跨 30.0085 s（4 次运行
  30.0051–30.0085 s），回调 122 次，`reasonWatch` refresh **2 次**，首刷新
  偏移 **15.003–15.006 s**、第二次 **30.026–30.506 s**（4 次运行）。15 s
  maxWait 在持续写入中生效，两次/30 s 无风暴；无 non-watch refresh。
- 默认（不带 env）`go test -run '^TestRealWatch' -count=1 -timeout 60s` PASS
  1.117 s（skip）；`go tool mygo vet .` exit0。最终文件（含 reasonWatch 断言）
  `-race` burst/continuous 均 PASS 46.730 s、0 DATA RACE（burst 1.2038275 s、
  delay 3.0003028 s；continuous [15.005 s, 30.026 s]）；core harness 另一次
  `-race` PASS 47.405 s。加入该文件后完整 `go test ./...` PASS 793.390 s、
  0 fail（新测试自动 skip）。
- **Linux WSL2**（2026-12-30 续）：同一最终测试用 Windows Go 1.27.3
  `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o <temp> .` 交叉编译，
  在 WSL2 Ubuntu-24.04（kernel 6.6.87.2-microsoft-standard-WSL2、git
  2.43.0）以 `LITHE_REAL_WATCH_TEST=1 <test-binary> -test.run
  '^TestRealWatch' -test.v` 运行；未在 WSL 安装 Go/gcc/GTK。Burst 52.325 ms
  写 1000 文件（2000 callback、1 refresh、delay 3.000372 s，PASS 3.69 s）；
  Continuous 61 写跨 30.0015 s（96 callback、2 refresh offsets
  [15.001 s, 30.023 s]，PASS 33.57 s）；exit0。CGO=0（fsnotify 纯 Go）；
  Linux 回调数少于 Windows，但 refresh 语义一致。
- 边界：本机无 macOS 环境，macOS 未运行同一真实监听测试（跨平台证据只
  覆盖 Windows+Linux）；这里验证的是“真实文件事件 → scheduler 的 refresh
  触发”，未测 refresh 完成后的真实 Git/UI 整条耗时。§6.2 整张仍不勾选。

### 6.12 History 快速切换 5 个提交的过期结果验收（2026-12-30 续）

`ui_history_test.go` 新增确定性测试 `TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`
（未改生产代码）：6 条合成提交先加载首条，随后对 b→c→d→e→f 做 **5 次**
`selectedCommit.Set` + `Frame`。前 4 个 `loadCommitDetail` 钩子真实挂起且
忽略 ctx 取消，确保旧请求确实在飞；选到 f 并显示其详情/`ffffff.txt` 后才
放行这 4 个成功结果。再跑 20 帧后断言屏上仍只显示 f 的详情与文件
（旧标题/旧文件均未出现）、`selectedDetFile = ffffff.txt`，之后的
`loadFileDiff` 请求全部 `Hash=f` 且 `Path=ffffff.txt`。结果：普通
`go test -run '^TestHistoryRapidFiveSelectionShowsOnlyFinalDetail$' -count=10 .`
PASS 3.479s；相关 history 测试 `-race` PASS 3.464s；`go tool mygo vet .`
exit0。首次加入该测试后的完整 `go test ./...` 644.872s exit1 仅
`TestRebaseCherryPickRevertReset` 被 Windows R6016 污染（无 race），隔离
`-count=3` PASS 25.270s；重试完整 `go test ./...` PASS 616.249s、0 fail。
该条只验证 UI 的过期结果保护，§6.2 整张 checklist 仍未勾选。

### 6.13 2k 文件全选暂存期间的交互验收与 Windows 路径参数上限修复（2026-12-30 续）

- `ui_workcopy_large_test.go` 新增
  `TestLargeWorkcopyStageAllKeepsListInteractive`（仅
  `LITHE_LARGE_STAGE_TEST=1` 运行，默认 skip；未改生产 UI 代码）：真实临时
  repo 用 16 并发 writer 写 2000 个未跟踪文件，真实 `loadMeta` 得 2000 条
  `Changes`，沿用 `newWCFixture`（真实 `a.svc`）。测试只包装
  `workcopyWrite`，仍调用生产 `a.runWrite`；先以 gate 保持后台写未返回，
  放行后再确认进入真实 `Stage` 调用并继续交互。
- 点击“暂存所有”后 `busyCount=1`、按钮置灰；busy 中滚动列表 3000 行
  （首行 `file-0000.txt` 的 rect Y=132.53，滚出后可见
  `file-0108.txt` rect Y=156.53），用该行左侧坐标 `ClickAt` 选中
  `bulk/file-0108.txt`，`Focus("工作区文件")` + `KeyDown` 又把选择移走；
  click 后、滚动后、选择切换后三次断言 busyCount 均 1。放行 gate 后等后台
  进入真实 `Stage`、留 200 ms 让 git spawn；此时 busyCount 仍 1，再做一次
  KeyDown：单跑日志记录 release 后 204.4916 ms 把选择
  `bulk/file-0109.txt` → `bulk/file-0110.txt`（busy after=1）。随后真实
  `svc.Stage(2000 paths)` 完成、无错误弹窗，
  `git diff --cached --name-only -z` 数到 2000 个 NUL 结尾条目，
  `git diff --name-only -z` 为空。
- **发现并修复真实 bug**：修复前首跑同一验收在点击暂存后出现“暂存失败”
  弹窗，正文开头为
  `fork/exec D:\Install\Git\bin\git.exe: The filename or extension is too long.`；
  原 `git add -A -- <2000 paths>` 超过 Windows CreateProcess 的 32,767
  字符命令行上限。现在 `gitops.go` 新增 `pathspecStdin`，
  `Stage`/`Unstage`/`Discard` 仍先经 `cleanGitPaths`，再把路径以 NUL 分隔
  经 stdin 传：`git add -A --pathspec-from-file=- --pathspec-file-nul`；
  有 HEAD 的 unstage 用 `git restore --staged ...`、无 HEAD 用
  `git rm --cached -q ...`；discard 用 `git restore --worktree ...`（均带
  上述两个 pathspec 选项）。仍是一次 writeQueue 写操作、一次 git 进程，
  仍设 `GIT_LITERAL_PATHSPECS=1`；Git 2.30 的 add/restore/rm 文档均已列出
  `--pathspec-from-file` 与 `--pathspec-file-nul`。
- 回归：新增 `gitops_large_test.go` 的
  `TestGitLargePathListsUsePathspecStdin`（仅 Windows 运行，其他系统 skip；
  小路径现有测试覆盖共通 stdin 语义）。同一真实 2000 文件 repo 依次
  Stage→Unstage→Stage+commit→改 2000→Discard，校验真实索引/工作区/抽样
  内容；普通 PASS 43.22 s（阶段日志 Stage 18.49 s、Unstage 0.20 s、
  restage+commit 2.86 s、Discard 9.27 s），与既有 5 个 Git 操作测试同跑
  `-race` PASS 63.568 s、0 DATA RACE；`go tool mygo vet .` exit0。
  WSL2 Ubuntu-24.04（git 2.43.0）用同一 CGO=0 Linux test binary 跑空仓库
  Stage/Unstage、Partial、特殊名（含真实 `:(top)literal.txt`）与 Discard
  全 PASS exit0（大路径测试按 Windows-only skip）。
- 验收最终版单跑 PASS 27.29 s，`-count=2` PASS 34.54 s / 41.32 s；两次重复
  都在 release 后约 203.5 / 205.7 ms 记录真实 Stage 执行中 busy=1 且
  KeyDown 使选择 0109→0110，最终 staged 2000。均为 `ui.Tester` 无窗口视图
  测试：gate 阶段的滚动/点击/切换发生在调用真实 `Stage` 之前，另有放行
  200 ms 后实际 Stage 执行中的 KeyDown（busy=1）证明耗时阶段也可切换；
  不是真机滚动帧/帧耗时测量，不把阶段耗时当吞吐基准。§6.2 整张仍不勾选，
  真机滚动帧、冷启动首帧等仍缺。
- 完整 `go test ./...`：最终版首轮 658.887 s exit1 仅
  `TestSearchParseCommitPathIndexAndRealPaths` 的 commit hash 被 Windows
  R6016 污染（无 race），隔离 `-count=3` PASS 15.533 s；重试完整
  `go test ./...` PASS 641.699 s、0 fail（新 Windows-only 大路径回归
  PASS 44.31 s；env-gated 验收自动 skip）。独立审核无阻断。

### 6.14 网络失败时 Fetch/Pull/Push 快速返回与 UI 恢复验收（2026-12-30 续）

- `ui_network_failure_test.go` 新增默认运行的
  `TestRemoteNetworkFailureKeepsUiResponsive`（未改生产代码）：真实
  `newTestRepo`，`origin` 指向刚关闭的 `127.0.0.1` 临时端口
  `http://127.0.0.1:<port>/unreachable.git`，设置真实
  `refs/remotes/origin/main` 与 `branch.main.remote/merge`，真实
  `loadMeta` + `dialogFixture`。三个子测试分别打开真实工具栏的
  “获取”“拉取”“推送”对话框并提交；只包装默认 hook 以从 channel 回传
  `ctx.Deadline()` 后调用原 hook，实际仍走真实 `gitService`/git。
- Windows 实测（真实 git 连接被拒绝）：错误在提交后 fetch **2.27–2.51 s**、
  pull **2.63–2.80 s**、push **2.41–2.51 s** 内返回（单跑
  2.2656/2.6313/2.4088 s；`-count=3` 2.39–2.51/2.73–2.80/2.46–2.51 s；
  `-race` 2.42/2.64/2.50 s），断言 `<30 s`（远低于 120 s）且各 hook 的
  截止时间距提交约 120 s（105–121 s 范围）。错误弹窗标题分别为
  `获取失败`/`拉取失败`/`推送失败`，Summary 为
  “网络连接失败，请检查网络与远程地址。”，Next 为“检查网络与远程地址”，
  Raw 包含该 URL 与 `fatal: unable to access ... Failed to connect ...` 且
  实际显示（`tt.HasText(spec.Raw)`）。
- 失败后：Esc 关闭错误 Modal，底层网络对话框仍在并显示行内 Summary；
  点“取消”关闭它；断言 `busyCount=0`、busyVisible/busyNetwork=false、空
  label、`cancelNetwork=nil`，工具栏“获取”恢复可用，`Ctrl/Cmd+2`→History、
  `Ctrl/Cmd+1`→Working Copy 仍可切换。验证：单跑 PASS 16.24 s；
  `-count=3` PASS 58.759 s；`-race` PASS 19.522 s、0 DATA RACE。WSL2
  Ubuntu-24.04 CGO=0 交叉测试 PASS 0.74 s（fetch 38.3 ms、pull 42.6 ms、
  push 27.4 ms）；`go tool mygo vet .` exit0。
- 边界：这是 loopback 关闭端口触发真实 git 连接拒绝，不是物理拔网线、
  也没有让丢包黑洞等满 120 s 截止时间；验证快速失败路径、已设置 120 s
  deadline 与 UI 恢复，不宣称完整真机断网验收。§6.2 整张仍不勾选。
- 完整 `go test ./...`：首轮 629.478 s exit1 仅
  `TestBranchCreateKeepsCurrentBranch` 被 Windows R6016 污染（无 race）；
  隔离 `-count=3` 首次第三次仍复现 R6016，15 s 后重试 PASS 11.829 s。
  重试完整 `go test ./...` PASS 637.355 s、0 fail（本轮网络验收整体
  PASS 17.23 s：fetch 5.78 / pull 5.79 / push 5.66 s）。独立审核无阻断。

### 6.15 150ms 忙碌区阈值、网络取消与操作中视图切换验收（2026-12-30 续）

- `ui_busy_acceptance_test.go` 新增默认运行
  `TestShellBusyAreaThresholdCancelAndViewSwitch`（未改生产代码）：
  `newShellFixture` + `ui.NewTester` 1080×700 + fake clock；通过生产
  `a.runWrite("fetch", "获取中…", true, ...)` 发起网络写，hook 先 close
  started、等 `ctx.Done()`、再等 `allowCancelReturn` gate（以确定性观察
  “正在取消…”）。这是生产写操作入口的视图验收，不由真实对话框点击触发。
- 启动后 1 帧：`busyCount=1`、工具栏“获取”disabled；149 ms 前
  `busyVisible=false`、无“获取中…”文本、无“取消”按钮；推进 1 ms 到
  150 ms 后 `busyVisible=true`、显示“获取中…”且“取消”按钮存在可用。
  busy 中 `Cmd+2`→`sidebarPick=history` 后任务名与取消仍在，`Cmd+1`→
  `working` 后 `busyCount` 仍 1。
- 点顶栏“取消”：hook 收到 `ctx.Done()` 并停在 gate；`busyCanceling=true`、
  label“正在取消…”且实际显示。放行 gate 后 `busyCount=0`、无 error
  dialog、`lastNotice="已取消"`、busyVisible=false 且任务/取消文本消失。
  随后本地写 `runWrite("commit", "提交中…", false, ...)`：150 ms 后可见
  “提交中…”但无“取消”按钮；放行后 busy 清空且文本消失。
- 验证：普通 PASS 0.05 s（包 1.163 s）；`-count=10` PASS 0.527 s；
  `-race` PASS 2.843 s、0 DATA RACE；WSL2 Ubuntu-24.04 CGO=0 交叉 PASS
  0.24 s；`go tool mygo vet .` exit0。边界：未真实对话框点击、仍是
  `ui.Tester` 无窗口视图测试；§6.2 整张仍不勾选。
- 完整 `go test ./...`（Windows）本轮连续 4 次都只出现无关测试的
  R6016 / 0xe06d7363 子进程噪声（每次本轮新测试均 PASS 0.04–0.06 s，
  全无 DATA RACE），耗时 695.924 / 662.853 / 672.886 / 690.505 s exit1：
  ① 仅 `TestRebaseConflictAbortAndSkip`（R6016），隔离 `-count=3` PASS
  19.903 s；② `TestLoadDiffPatchUnsupportedRequests`（git config
  0xe06d7363）与 `TestGitFlowInitStartFinishRealGit`（该次 full 输出
  仅 feature branch not created、未直接显示 R6016；隔离同测试单次出现
  R6016），前者隔离 3/3 PASS、后者隔离多次其余单次 PASS；③
  `TestDiffBinaryAndMissing/large_text_on_both_sides`（0xe06d7363）与
  `TestStashKeepIndexReal`（R6016），联合隔离 `-count=3` PASS 43.537 s；
  ④ 冷却 120 s 后仅 `TestPushUniqueRemoteWithoutOrigin`（R6016），隔离
  `-count=3` PASS 19.043 s。未取得 clean Windows full；WSL 全 test
  binary 也因缺 `go`（4 个 helper 测试要 `go build`）无 clean 结果。
  此前同一代码（未加本测试）全量 PASS 637.355 s（§6.14）；新测试隔离、
  race、WSL 定向及 4 轮全量均 PASS；提交后 CI run47（`5d3181e`）三平台
  completed success（Ubuntu 含 race）。独立审核无阻断。

### 6.16 10k 提交 History 滚动续载与帧耗时验收（2026-12-30 续）

- `ui_history_large_test.go` 新增默认运行
  `TestHistoryTenThousandRowsScrollLoadsNextPages`（未改生产代码）：
  用 `benchCommits(10000)` + `layoutGraph` 得 10k 行，`newViewTestApp` 的
  loadHistory hook 按请求 limit 返回前缀（`HasMore = limit < 10000`），
  真实 History 视图在 Tester 1280×760，先加载 400 行。
- 滚动到底触发 `EndReached`：`logLimit` **400→800→1200**，hook 实际收到
  800 与 1200 两次续载请求；停滚后断言 `logLimit==1200`，channel 断言无
  额外请求。计时自首次加载稳定后**所有** `tt.Frame` 与 `tt.Scroll` 调用
  （共 18 次，Scroll 的内部 Frame 一并整体包时）均计入；`Stats().Frames`
  只增 12（实际布局/绘制帧）。maxFrame 单跑 **2.0097 ms**、`-count=10`
  **0.621–2.387 ms**、race **21.9155 ms**、WSL **5.7045 ms**，`>50 ms`
  帧 **0 次**，断言 `slow==0`。初始 `Stats().Made=599`、最终 1441（增 842；
  重复 594→1436，断言增量 `<5000`，非重建 10k 全量）。
- 验证：单跑 PASS 0.05 s（包 1.127 s）；`-count=10` PASS 0.590 s；`-race`
  PASS 2.896 s、0 DATA RACE；WSL2 Ubuntu-24.04 CGO=0 PASS 0.35 s；
  `go tool mygo vet .` exit0。边界：合成 10k commit 数据，只滚到 1200 行/
  两次续载，未遍历全部 10k；`shellTestMeta` 还带未提交更改行；非真实
  10k repo 的 git loadLog；Tester 无窗口墙钟帧；§6.2 整张仍不勾选。
- 完整 `go test ./...`：首轮 634.768 s exit1 仅
  `TestStashRealOperationsAndDetail`（stash list 被 R6016 拼接）与
  `TestGitFlowInitStartFinishRealGit`（`develop was not created at master`，
  该次输出未直接含 R6016）；两项隔离 `-count=3` 全 PASS 78.853 s
  （5.11/19.67/7.02/19.55/7.01/19.96 s）。重试完整 PASS **684.284 s**、
  0 fail、0 DATA RACE；本轮 History 测试在 full 中 PASS 0.07 s。独立审核
  无阻断。

### 6.17 启动浅/深主题渲染与窗口缩放 DiffView 重排验收（2026-12-30 续）

- `ui_resize_theme_test.go` 新增两项默认测试（未改生产代码）：
  `TestStartupLightAndDarkThemeRenderDifferently` 用
  `screenshotShellFixture(light/dark)` 启动两套主题，`cfg.Theme` 对得上；
  `WORKSPACE` 的 rect 相同（X6 Y108 W248 H22.518），全窗每 8 px 抽样比较
  RGBA，**11880** 个采样格不同（断言 >100）。这是启动主题渲染不同 +
  首屏控件几何一致，不是像素级抗锯齿或真机抖动测量。
- `TestDiffViewReflowsOnWindowResizeWithoutRemount`：真实 diff fixture
  (main.go，80 行 old/new)，resize 900×600→700×480 后 Old/New 文本区宽度
  都 **449.5→349.5**、内容 Value 保留、diff 加载次数仍 1、`Remakes()`
  Remade=0、`Stats().Made` delta=0。缩回 900×600：宽度回 449.5、无
  Remade、无重新加载、文本保留；Made delta=**+12**（仅记录，不硬断言 0）。
  断言取 `Resize` 后再 `Frame` 的稳定帧，未测中间帧抖动；这是 Tester
  无窗口 resize/重排，不是真机拖拽帧或 DPI 缩放。
- 验证：单跑 PASS 0.05 s（theme）/0.01 s（resize，包 1.207 s）；`-count=10`
  PASS 1.351 s；`-race` PASS 2.841 s、0 DATA RACE；WSL2 Ubuntu-24.04
  CGO=0 PASS（theme 0.33 s/resize 0.05 s）；`go tool mygo vet .` exit0。
  CI 备注：run48（`31208a8`，10k History）Ubuntu/Windows success，macOS
  cancelled 的 annotation 为 hosted runner 未获取（容量），非测试失败。
- 完整 `go test ./...`：首轮 702.579 s exit1 仅
  `TestCheckoutBlockedByDirtyWorktree`（R6016 拼进 commit hash，无 race），
  隔离 `-count=3` PASS 10.600 s；重试完整 PASS **651.541 s**、0 fail、
  0 DATA RACE（本轮 theme PASS 0.07 s、resize PASS 0.01 s）。独立审核无阻断。

### 6.18 页签切换与页签内刷新 10k History 节点分配预算（2026-12-31 续）

§6.5 记录“页签的节点计数阈值未新增，Step 1 的‘页签不每次重建’没有
`Stats().Made` 量化断言”。本轮新增默认运行
`ui_tabs_rebuild_test.go::TestRepoTabSwitchDoesNotBuildAllTenThousandHistoryRows`
（未改生产代码），补上这一子项的量化回归。

- **夹具与观察点**：`benchCommits(10000)` 分别给两份提交 Subject 加
  `alpha`/`beta` 后独立 `layoutGraph`（各 10k 行）；`tabTestApp` 的 A/B 两仓库
  页签；`loadHistory` 按 `Repo Root` 返回对应仓库前 `limit` 行
  （`HasMore: limit<10000`，`MaxLanes` 来自布局），并给返回的首行 Subject
  加 `loadN`（`commit 9999 alpha load1` 等）。两页签各自先在默认 400 行
  显示后调用 `a.logLimit.Set(10000)` 等下一轮 `loadN` 文本真正显示
  （`waitTesterUntil` 检查 `HasText`，此时返回全部 10000 行、
  `HasMore=false`），settle 6 帧后才读取 `Stats().Made`。
- **测量步骤与结果**：Tester 1280×760，tab A 装入全部 10k 行稳定后
  `initialMade=637`。`tt.Click("beta")` 等到 B 元数据加载并
  `openHistoryWorkspace`、先显示 400 行再 `logLimit.Set(10000)`、等 beta
  最新全量 loadN 后稳定：`deltaToB=627`。点击 `alpha` 返回（保存的
  logLimit=10000）并等到新的 alpha loadN 显示：`deltaBackA=426`。最后在
  A 页签内 `refreshRev++` 再等到新的 alpha loadN：`deltaRefresh=143`。
  测试断言 `initialMade` 和三个增量都 `<1200`（10000 的 12%；整表
  10000 行重建至少 10000 节点）；当前最大增量 632（WSL，刷新 143）、
  initial 最大 637。
- **验证**：最终版单跑 PASS 0.07 s（包 1.170 s）；`-count=10` PASS 0.622 s，
  十次 `initialMade=632–637`（首次 637，其余 632），`deltaToB=627`、
  `deltaBackA=426`、`deltaRefresh=143` 均一致；`-race` PASS 3.064 s、
  0 DATA RACE，`initialMade=637` 与三个增量 627/426/143 一致；WSL2
  Ubuntu-24.04 CGO=0 PASS 0.41 s，`initialMade=637 deltaToB=632
  deltaBackA=426 deltaRefresh=143`；`go tool mygo vet .` exit0、`gofmt -l`
  空、`git diff --check` exit0。
- **边界**：合成 10k 提交加 `tabTestApp` 假仓库路径，不是真实 git 仓库或
  真实窗口墙钟帧；阈值是 `Stats().Made` 节点分配预算，不是耗时 SLA。两个
  页签确实装入全部 10000 行（`logLimit=10000`、`HasMore=false` 且下一轮
  loadN 已显示），但列表只创建可见虚拟化节点；切换仍重建可见行
  （627/426），不是零分配；未滚动遍历全部行，未测连续多次切换后的内存或
  GC。该断言补齐了此前审核指出的“页签阈值未量化”子项，不改变 §6.2 整张
  仍未勾选、任务 11 步骤 1（10k `loadMeta`/`loadLog400` 时间预算未达标）
  与 1/4 仍未完成的口径。
- **完整回归与审核**：强化前 400 行初版 `go test ./...` 664.237 s exit1
  仅 `TestLoadMetaSortsRefsAndStashes`（git rev-parse stash@{1} exit
  `0xffffffff`）与 `TestGitFlowServiceFailuresDoNotPretendSuccess`（R6016
  分支输出，无 DATA RACE），两项隔离 `-count=3` 全 PASS 52.765 s。强化版
  首轮 636.932 s exit1 仅 `TestBranchCreateKeepsCurrentBranch` 与
  `TestDialogsDeleteBranchConfirmAndForce` 被 R6016 污染（无 DATA RACE）；
  联合隔离首轮 27.311 s 中 Dialogs 3/3 PASS、BranchCreate 第 3 次仍 R6016，
  等 15 s 后 `TestBranchCreateKeepsCurrentBranch -count=3` PASS 12.133 s。
  强化版重试完整 PASS **656.979 s**、0 fail、0 DATA RACE；本轮测试在 full
  中 PASS 0.14 s。独立审核通过、无阻断（Set(10000)+下一轮 loadN/logKey
  足以证明装入 10000 行；可选额外 hook limit 断言未加）。CI 备注：run51
  （`25738a2`，上一轮标签删除文档）Ubuntu（含 race）/Windows success，
  macOS cancelled 的 annotation 为 hosted runner 未获取（容量），非测试失败。

### 6.19 冷启动到首帧进程计时实测（2026-12-31 续，真实进程 + MYGO_FRAME_STATS=all）

§1 的冷启动到首帧预算为 ≤300 ms（SSD、常规开发机）；§6.2 第一项此前没有
真机数字。本轮在干净 HEAD `ba805f9` 上做真实进程启动测量，未改生产代码。

- **环境/构建**：Windows 11（NT 10.0.26200）、i7-1360P、Go 1.27.3、
  Git 2.52.0.windows.1、MyGo v1.0.0-beta.14。`go tool mygo build` 25.5 s；
  `Lithe.exe` 19,347,456 B，mtime 2026-12-31 02:38:00，`go version -m` 为
  `vcs.revision=ba805f9…`、`vcs.modified=false`。
- **场景与隔离**：①空仓库：新 `git init -b main`，无提交、无文件；
  ②`go run ./tools/benchrepo -dir … -commits 10000 -branches 300 -files 2000
  -binary-mb 20`（2.5 s，HEAD `c827e09`，`rev-list --count HEAD=10000`）。
  两者各用独立的 `LITHE_CONFIG_DIR`（`theme=light`、`lastRepo` 指向自身），
  不读正常用户配置；每次子进程结束后配置仍无 `openRepos` 写入。
- **计时方法**：临时 Go GUI 探针（仅本轮编译在仓库外，未入库/非生产代码）
  用 `exec.Command` 直接启动上述构建产物并设 `MYGO_FRAME_STATS=all`；
  `cmd.Start()` 调用前取起点，逐行读取子进程 stderr 的 MyGo 内置帧日志，
  以第一行含 `mygo: frame` 与 ` took ` 的行到达为“首帧已呈现”时刻；同时每
  5 ms 调 `user32!FindWindowW(nil, "Lithe")` 记录进程→窗口创建时刻。
  采到首帧日志后立即结束该子进程并 `Wait`，每次一个新进程、间隔 500 ms。
  共 21 次（空 13、10k 8），全部有首帧日志且无 error。这不是 Tester 合成帧，
  不经过 CUA 输入往返，也不把 CUA 往返延迟算入。
- **结果（ms）**：

  | 场景 | n | 进程→窗口创建 | 进程→首帧日志 | 窗口→首帧 | 首帧自耗 |
  |---|---:|---|---|---|---|
  | 空仓库 | 13 | 85.3–282.0，中位 100.6 | 122.3–**323.5**，中位 137.1 | 33.2–55.7，中位 37.3 | 4.2–7.9 |
  | 10k 仓库 | 8 | 83.0–94.9，中位 92.9 | 120.0–132.4，中位 128.5 | 32.5–38.9，中位 36.6 | 4.3–9.3 |

  首帧自耗（MyGo 日志 `frame 1 took … ms`，含统计时序自身）按场景为空仓库
  4.2–7.9 ms、10k 4.3–9.3 ms；21 次合并范围 4.2–9.3 ms、均值 5.7 ms。
  10k 仓库 8/8 低于 300 ms；空仓库 13 次中 12 次低于 300 ms，**首个空仓库
  样本 323.54 ms 超过 300 ms 预算 23.5 ms**，之后 12 次未复现（122.3–234.8
  ms）。首个空仓库样本发生于该轮首次启动探针时，原因未确认，未剔除该超预算
  事实。空仓库中位 137.1 ms 与 10k 的 128.5 ms 接近，差异不作优化结论。
- **边界**：未清 OS 文件缓存（无管理员清缓存；同机刚构建并运行过该 exe），
  这是热文件缓存下的真实进程启动，不是完全冷盘；`MYGO_FRAME_STATS=all` 的
  帧内计时本身有开销，不能当无统计开销的生产帧 SLA；`FindWindowW` 以
  标题 `"Lithe"` 是否存在记录“窗口创建”（按标题匹配未绑定子 PID，本轮启动前
  无 Lithe 进程、每轮 Kill+Wait 后无残留，5 ms 轮询有量化误差），不是可见像素出现或人工手感；
  设计稿写的“窗口出现到首帧”对应本表的窗口→首帧，表中另列预算口径的
  “进程→首帧”。因未清缓存且至少 1 次空仓库实测超过 300 ms，**不勾选
  §6.2 冷启动项**，不能宣称预算已稳定达成；任务 11 步骤 1/4 仍保持未完成。
- **完整回归与审核**：本轮仅改文档（Go 代码与 `ba805f9` 相同）。
  `go test ./...` 连续 5 次均 exit1、失败症状/集合不完全相同（②与④同为
  `TestGitFlowInitStartFinishRealGit`，但失败点不同），日志均无 DATA RACE：
  ①658.709 s：`TestHunkDeletedFile`（githunk_test.go:351 git `ls-files`
  Access is denied）、`TestMergeConflictContinueAndAbort`
  （parity_ops_test.go:328 git `rev-parse HEAD` Access is denied）、
  `TestLoadMetaDetached`（branch 检查失败，日志无关键词）；三项联合隔离
  `-count=3` 9/9 PASS 42.555 s。②673.436 s：仅
  `TestGitFlowInitStartFinishRealGit`（ui_gitflow_test.go:148 merge-base
  exit1，stderr `error launching git:`）；隔离 `-count=3` PASS 66.171 s。
  ③684.802 s：仅 `TestCherryPickConflictAbort`（parity_ops_test.go:438
  cherry-pick conflict state not detected）；隔离 `-count=3` PASS 16.804 s。
  ④658.567 s：仅 `TestGitFlowInitStartFinishRealGit`（ui_gitflow_test.go:87
  merge commit 列表含 R6016）；同项已隔离 3/3 PASS。⑤676.886 s：仅
  `TestRemoteAddRemoveRealGit`（ui_remote_test.go:49 remote list 输出含
  R6016）；隔离 `-count=3` PASS 10.935 s。因此**本轮未取得 clean Windows
  full**，不写 PASS；同代码 `ba805f9` 已有 round30 clean full 656.979 s
  与 CI run52 三平台 success，本轮文档提交后再由新 CI 整轮验证。独立审核
  确认方法/数字/表格修正无阻断，并同意该无 clean-full 的本轮口径。

### 6.20 §6.2 真机 10k History 滚动续载帧统计（2026-12-31 续，真实窗口 + MYGO_FRAME_STATS=1）

§6.16 是 `ui.Tester` 的节点/帧测试；parity README 的“仍缺真机”仍列真机滚动帧。
本轮在干净 HEAD `ee5e9d25a3d107930916e7250c771293469f7b7c` 上重建，用真实进程、
真实 10k 仓库和 CUA 窗口级滚轮补这一项，未改生产代码。

- **环境/构建**：Windows 11（NT 10.0.26200）、i7-1360P、Go 1.27.3、Git
  2.52.0.windows.1、MyGo v1.0.0-beta.14。`go tool mygo build` exit 0；
  `Lithe.exe` 19,348,480 B、mtime 2026-12-31 06:10:55，`go version -m` 为
  `vcs.revision=ee5e9d2…`、`vcs.modified=false`。用
  `go run ./tools/benchrepo -dir %TEMP%\lithe-scroll33\bench-10k -commits 10000
  -branches 300 -files 2000 -binary-mb 20` 新建仓库（HEAD `c827e09`、
  `rev-list --count HEAD=10000`、新仓库 2,001 条待处理文件变化、最新主题
  `benchmark commit 9999`）。隔离 `LITHE_CONFIG_DIR=%TEMP%\lithe-scroll33\cfg`
  （light、lastRepo 指该仓库）；用 PowerShell `Start-Process` 设置
  `MYGO_FRAME_STATS=1` 并把 stderr 重定向到 `frame-stats1-stderr.log`。
- **方法**：CUA `getApp` 附着到已经运行的真窗口 1334×867（PID 6092）；对侧栏
  History 用 UIA Invoke 切换，等 `benchmark commit 9999` 行显示。自有窗口起初
  被遮挡，`app.activate()` 后做窗口级滚轮
  `scroll(x=800,y=400,deltaLinesX=0,deltaLinesY=-10)`。记录 History 稳定后
  stderr 偏移 1,410 B；先 1 次滚动确认可见行从 9999…9991 到 9991…9979，
  然后循环滚动并在每步读虚拟化可见行。以下可见范围是 **UIA 读树范围**
  （含部分被裁切的行）；截图实际可读范围为 top 9999…9993、load1
  9599…9592、load2 9199…9192。两次续载由读树范围跨过 `<9600`/`<9200`
  结合 `ui_history.go` 初始 400 条、`NearEnd(50)`、限值 +400 的源码推断，
  不是直接记录的 `logLimit`/加载次数：
  1. 第一段 33 次（脚本墙钟 59 s，**含** CUA 每次等待与读树，不是帧耗时）：
     可见行到 9602…9590，首次出现 `<9600` 的行，推断第一次 400 条续载
     （400→800）已发生；
  2. 第二段 34 次（63 s）：可见行到 9201…9189，首次出现 `<9200` 的行，
     推断第二次续载（800→1200）；此时离 1200 条的理论底部约 8800 尚有
     389 行，立即停止，未触发第 3 次。
  合计 1+33+34 = **68 次真实滚轮**，跨过初始 400 条和两次续载后的行。
  另等 2 s 收尾后再读日志确认无追加。
- **帧统计**：滚动开始（stderr 偏移 1,410 B）至收尾，日志从 1,410 B 增至
  3,328 B，新增 **4 条** >8 ms 帧：frame 172 **8.7 ms**（layout 0.7、
  present 1.2、other 6.8）、frame 191 8.1 ms、frame 206 8.4 ms、frame 238
  8.1 ms。捕获期间最大 **8.7 ms**，**>20 ms 与 >50 ms 均为 0**；4 帧
  >8 ms。`MYGO_FRAME_STATS=1` 记录 ≥8 ms 的帧（MyGo 阈值 8 ms；未记录者
  <8 ms）；2 s 收尾后无追加行。偏移 1,410 B 之前是初始化/History 稳定期
  日志，含 frame3 21.0 ms、frame38 37.7 ms、frame42 8.2 ms，**不计入**滚动
  窗口。
- **结论/边界**：捕获窗口的帧日志中无 >50 ms 帧（帧总耗时代理，未独立测
  主线程任务），且本轮真实窗口连续滚轮跨过两次 400 条续载的读树边界；但
  观测最大 8.7 ms、4 帧 >8 ms，未达到 §1“滚动每帧 ≤8 ms”的更严目标。这是
  Windows 单机、单场景、未滚完全部 10,000 条、未系统测内存/GC、未用屏幕
  录像或独立主线程 profiler；不能外推到全量/其他平台/其他时段；
  `MYGO_FRAME_STATS=1` 的分配/GC 统计本身有开销；脚本墙钟包含 CUA 等待/读树，
  不能当 FPS/续载耗时 SLA。本项只补真机局部证据，**§6.2 整张仍不勾选**
  （冷启动仍有 1 次超预算、`loadMeta`/`loadLog400` 时间预算未达等），任务 11
  步骤 1/4 与 M1 退出标准仍未完成。新增
  `real-cua11-scroll-{top,load1,load2}.png` 见 parity README。走查后按路径核对
  并停止 PID 6092、删除自建 `%APPDATA%\lithe` 日志（`logs/crash.log` 0 B）；
  临时仓库/帧日志/分析 JSON 也已删除。

### 6.21 真机空闲 30 秒：CPU 时间 0、无新帧（2026-12-31 续，§6.2 第 2 项勾选）

在干净 HEAD `2df81ee` 上 `go tool mygo build` exit0（工具报告构建 26.5s，
墙钟 27.2s）；产物 `build/windows-amd64/Lithe.exe` 19,348,480 B，mtime
2026-12-31 08:15:45，`go version -m` 为 `vcs.revision=2df81ee5ea1c55…`、
`vcs.modified=false`、Go 1.27.3。环境同 §6.19：Windows 11 amd64、i7-1360P。
本轮全部为真实进程窗口测量，无 CUA 输入、无新增截图。

- **隔离**：新 `%TEMP%\lithe-idle-round36`；两个独立场景各自有
  `LITHE_CONFIG_DIR` 下的 `config.json`（`theme=light`、`lastRepo` 指向自身），
  正常用户 `config.json` 未被读写。①新 git 仓库：1 个提交、1 个文件
  `idle.txt`；②
  `go run ./tools/benchrepo -dir … -commits 10000 -branches 300 -files 2000
  -binary-mb 20`（4.8s，`rev-list --count HEAD=10000`、本地分支 ref 301 含
  main）。启动前 `openRepos` 未写，启动后两份 config 的 `openRepos` 均包含对应
  仓库路径（确认实际打开了仓库而非停在欢迎页）；`Get-Process` 的
  MainWindowTitle 为 `Lithe`、Responding=True。
- **方法**：用 PowerShell `Start-Process` 启动该 exe，继承
  `MYGO_FRAME_STATS=all`（MyGo 文档：`all` 记录**每一帧**），stderr 重定向到
  文件；小仓库启动后等 15s 检查（29 帧止于 08:16:24，至基线静置约 33s）；
  10k 仓库检测到 stderr 连续 6.13s 无新字节后再等 5s（26 帧止于 08:18:31）。
  随后在同一进程上以 `System.Diagnostics.Stopwatch` 计时约 30.5s，只读
  `Get-Process.TotalProcessorTime`、`WorkingSet64`、`Responding` 和 stderr
  字节数/`mygo: frame` 行数；期间无任何交互。未做系统 Performance Counter
  采样（Get-Process CPU 时间差是进程采样）。`TotalProcessorTime` 与系统计时
  按 1/64s=15.625 ms 粒度；delta 0 的实际含义是 30.5s 窗口内消耗 <15.625 ms
  （按单核计 <0.052%），支持“采样 0%”，不是数学绝对零。
- **结果**：

  | 场景 | 采样墙钟 | CPU 时间（起→终） | CPU 增量 | 帧数（起→终） | stderr 字节 | WorkingSet（起→终） | Responding |
  |---|---:|---|---:|---|---:|---|---|
  | 1 文件小仓库 | 30.5197 s | 0.640625→0.640625 s | **0（0%）** | 29→29（**0 新帧**） | 13,827→13,827 | 104,935,424→104,873,984 B | true→true |
  | 10k 仓库 | 30.5094 s | 0.625→0.625 s | **0（0%）** | 26→26（**0 新帧**） | 12,353→12,353 | 103,727,104→103,731,200 B | true→true |

  两份原始采样存 `%TEMP%\lithe-idle-round36\idle-sample.json` 与
  `idle-sample-10k.json`，帧日志为同目录 `stderr.log`（13,827 B）和
  `stderr10k.log`（12,353 B）；测量期间 stderr 字节 delta 0 且帧数 delta 0。
  同一运行同时满足“30 秒 CPU 采样为 0%”与“无持续重绘”，因此本轮勾选
  §6.2 第 2 项。
- **边界**：Windows 11 单机、light 主题、上述两个已打开仓库场景，30s 静置
  期间无人为交互；不代表 dark/system 主题、动画进行中、其他平台或所有会话
  状态。`Get-Process` 的 TotalProcessorTime 是已采样到的进程 CPU 时间，
  `MYGO_FRAME_STATS=all` 有统计开销；未外推到 10k 以外的大仓库或高负载。
- **清理**：确认 `openRepos` 后优雅关闭自建窗口（小仓库 PID 37772、10k
  PID 35976；CloseMainWindow 成功并能退出），无 Lithe 进程；删除隔离临时仓库
  repo/repo10k 和两套 cfg（保留上述日志/JSON）。本轮启动仍在 `%APPDATA%\lithe`
  新建 `window-state.json`（170 B）、空 `logs/crash.log`（无 config.json，
  目录创建于 08:16:22，启动前不存在）；已按路径删除该自建目录恢复。未改生产
  代码。**本轮（R36）首次把 §6.2 第 2 项勾选；截至 §6.23，第 8/9 项亦按测试级
  勾选，其余 8 项未勾；任务 11 步骤 1/4 与 M1 退出标准仍未完成。**

### 6.22 20 MiB 二进制文件真机补测：提示在第二绘制帧，仍不勾 §6.2 第 5 项（2026-12-31 续）

- 干净 HEAD `2d43283` 上 `go tool mygo build` exit0（22.6s）；`Lithe.exe`
  19,348,480 B、mtime 2026-12-31 08:52:54、`go version -m`
  `vcs.revision=2d43283e…`、`vcs.modified=false`。`tools/benchrepo` 5.1s
  新建隔离仓库：10000 提交、301 分支 ref、2000 文件、20 MiB 未跟踪
  `big.bin`（20,971,520 B）；`LITHE_CONFIG_DIR` 指向隔离 cfg（light），
  `MYGO_FRAME_STATS=all`，stderr 重定向。真实窗口主标题 `Lithe`、Responding
  true；启动后树中出现 `? big.bin`，`openRepos`/截图确认。
- **CUA 操作**：通过手读 tree 找到 `ListItem "? big.bin"`，调用
  `SelectionItem.Select`（`foregroundChanged:false`，232ms 含 UIA 往返，
  不是帧耗时）。先从未选中状态首次选择：选择前 frame20 止于 08:53:53；
  选择后 frame21（4.8ms，layout 30 measured/25 arranged/**0 shaped**，
  **0 text layouts**）、frame22（2.1ms，**8 shaped**、11 text layouts）、
  frame23（0.8ms 小重绘）。随后 UIA 树显示
  `Text "二进制文件不可预览 · 20.0 MB"`。
- 为复核并采样内存，再选 `? changed/file 0000 中文.txt`（树显示“未跟踪
  文件只能整文件暂存”，恢复非二进制状态）→ 等约 2s、frame26 止于
  08:56:51 → 第二次选择 big.bin。新增 frame27（4.1ms，**0 shaped/0 text
  layouts**）→ frame28（1.6ms，**8 shaped/1 text layout**）→ frame29
  （0.7ms）；树再显示同一文案。**两次都是选择反馈首帧无提示文字、下一帧
  才 shaped 提示**。按 §6.2 第5项字面“1 帧内给出提示”不成立（§1 的
  “选择响应 ≤1帧、详情可异步”不应当成该具体项的替代）；**第5项保持 [ ]**。
- **内存约 100ms 采样**（实际样本间隔 105–227ms、中位 111ms；217 样本/216
  间隔；脚本读 `Get-Process` 的 WorkingSet/Private/TotalProcessorTime，Window
  25s；从重置后开始，action epoch 标记 `action-epoch-ms.txt`）：选择前 76 个
  样本基线 WS 167,034,880–168,419,328 B
  （均值 167,080,798），private 181,620,736–183,005,184 B；选择后峰值 WS
  176,877,568 B（action+1,635ms 首次达到、持续至约 +2.2s，较基线 min
  **+9,840,688 B，+5.9%**）、
  private 192,458,752 B（+10,838,016 B，+6.0%）；action+16.1s WS 回落到
  171,642,880 B、private 186,277,888 B。观测到 <20 MiB 量级的增长，但约
  100ms 采样较粗、期间 UIA 读整棵树本身可能分配，**不能据此宣布“无内存
  飙升”**；也没有据此勾第5项。
- **证物**：新截图 [real-cua12-binary-20mb-round37.png](<acceptance/parity/real-cua12-binary-20mb-round37.png>)
  （1066×693、85,105 B；clean 构建上选中 big.bin 后右 pane 文案）。
  同目录保留 `stderr.log`（13,699 B、29 帧）、`mem-series.csv`（217 样本）、
  `action-epoch-ms.txt`。清理：优雅关闭自建 PID 31624（CloseMainWindow
  成功）、无 Lithe 进程；删除临时 repo/cfg；`%APPDATA%\lithe` 的本轮自建
  window-state.json（170B）+ 空 logs/crash.log 已按路径删除（无 config.json）。
  未改生产代码。**§6.22 只作第5项局部证据，不改其 [ ]。**

### 6.23 R37 第 8/9 项按自动化测试级勾选：直接确定性测试 + 旧 gen Event 断言（2026-12-31 续）

本轮把 §6.2 第 8、9 项标为 [x]，范围是 **自动化测试级（ui.NewTester/
假时钟；非真机、非实际点击）**，不是把测试写成真机通过。

- **第9项（连续快速切换5个提交）**：`ui_history_test.go::TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`
  用 6 提交 a–f 与稳定 shell；对 b–e 做了 4 次
  `selectedCommit.Set + tt.Frame` 并让前四个 `loadCommitDetail` 真实挂起且
  忽略 ctx 取消，第 5 次选 f（即完整 5 次切换）后才放行旧成功结果，再等
  旧结果全返回并渲染 20 帧。断言最终标题/文件仍在、旧 5 个标题/文件不
  出现、之后所有 `loadFileDiff` 请求都只指向 f、`selectedDetFile` 为 f。
  边界：ui.NewTester 状态驱动、不是实际点击；没有直接断言最终差异文本
  像素（只断言最终 diff 请求与选中状态）——按测试级口径计为满足“结果
  不覆盖”。本轮当前 HEAD 重跑：`-run '^TestHistoryRapidFiveSelectionShowsOnlyFinalDetail$'
  -count=10 -v` PASS 2.605s（10 次），`-race` PASS 2.908s；日志
  `%TEMP%\lithe-binary-round37\historyrapid-count10-round37.txt` /
  `...race-round37.txt`。
- **第8项（切换仓库）**：既有 `watch_test.go::TestRefreshSchedulerSwitchDropsOldGeneration`
  验证 Switch(2) 立刻 reasonSwitch 刷新、旧 timer/迟到 Complete(1) 不触发，
  但此前**没有在 Switch(2) 后调用旧 gen Event(1)**，所以没测“旧仓库残留
  事件”。本轮在 `watch_test.go` 仅加测试断言（不改生产代码）：Switch(2)
  后调用 `p.s.Event(1)` 断言 `pending()==0`；新 gen `Complete(2)` 后再调用
  旧 `p.s.Event(1)` 再推进 3s，仍不刷新。并新增
  `TestAppOldWatcherChangeAfterRepoSwitchDoesNotRefresh`：捕获 gen1 watcher
  的旧 onChange，在 repoGen 已置 2（scheduler 尚未切代）时 post，经 app
  guard（app.go:724-727）丢弃；q.drain 后假时钟 30s，refreshRev 不变且无
  pending timer；最后 stopWatcher。验证：两条测试 `-count=10` PASS 0.312s
  （新 app 测试单独 `-count=10` PASS 1.119s）、`-race` PASS 2.545s、
  gofmt、`go tool mygo vet .` exit0。
- **范围边界**：第8项是 scheduler 假时钟 + app onChange guard 的自动化
  测试级证据，未做真实时钟/真窗口切换；第8/9项均非真机、无实际鼠标/
  键盘点击。§6.13/6.12 旧记录仍按当时状态保留；R37 按当前口径重开
  这两项。**R37 当时 §6.2 勾第2（真机 Windows/light 限定）、第8、第9
  （自动化测试级），其余 8 项未勾；R38 见 §6.24，任务 11 步骤 1/4 与 M1
  退出标准仍未完成。**

### 6.24 R38 第4/6/7项按证据级别勾选：2k全选暂存、loopback连接失败、真实时钟监听（2026-12-31 续）

HEAD `d9140e8`。本轮只重跑/记录既有默认或 env-gated 测试，未改测试/生产
代码；以下三项分别按明确级别勾选，均非真机/非实际鼠标键盘输入。

- **第4项（2k文件全选暂存中仍可滚动与切换选择）—自动化 UI 级，真实 repo+真实
  Stage**：在 `LITHE_LARGE_STAGE_TEST=1` 下重跑当前 HEAD 的
  `ui_workcopy_large_test.go::TestLargeWorkcopyStageAllKeepsListInteractive`：
  **PASS 24.47s**（包24.858s）。日志
  `%TEMP%\lithe-r38-evidence\large-stage-r38.txt`：2000 未跟踪文件（真实
  loadMeta）+ ui.NewTester；`Click("暂存所有")` 后 busy=1 disabled，gate
  期间滚 3000 行/ClickAt选择/KeyDown移选后 busy 仍1；release 后
  **202.8745ms**（真实 Stage 执行中）`KeyDown` 将选择从 0109→0110
  （busy after=1），最终全部 2000 paths staged、无错误。边界：无窗口
  ui.NewTester，不是真机滚动帧/帧耗时；测试 env-gated，默认 full 会 skip，
  本轮已显式重跑。
- **第6项（网络断开 Fetch/Pull/Push）—loopback 真实连接失败级**：重跑当前
  HEAD 默认 `ui_network_failure_test.go::TestRemoteNetworkFailureKeepsUiResponsive`
  （真实 git，远端指向刚关闭的 127.0.0.1 端口，真实错误路径）：**PASS 17.39s**
  （包17.754s；fetch 2.4007991s、pull 2.7659757s、push 2.3984332s）；三操作
  的弹窗错误详情和可切换 History/Working Copy、清 busy/工具栏恢复均按
  §6.14 断言，在约120s deadline 内返回；日志
  `%TEMP%\lithe-r38-evidence\network-failure-r38.txt`。边界：**loopback
  连接拒绝，不是物理断网/丢包黑洞，未验证拖到120s截止或真实网卡断开**；
  按此范围勾，不宣称真机断网。
- **第7项（修改文件触发监听/节流/最大等待）—真实 fsnotify+真实时钟 watcher
  级**：在 `LITHE_REAL_WATCH_TEST=1` 下重跑当前 HEAD：
  `TestRealWatchBurstCoalescesToSingleDebouncedRefresh` **PASS 7.46s**：16并发
  writer在 **1.6659786s** 内写1000文件→fsnotify callbacks 2000、
  `reasonWatch` refresh **1次**、距最后事件 **3.0005904s**；
  `TestRealWatchContinuousWritesRefreshAtMaxWait` **PASS 34.98s**：61次
  500ms写跨 **30.00279s**→callbacks 122、refresh **2次**、offset
  **15.003s / 30.023s**；包 ok 42.832s。日志
  `%TEMP%\lithe-r38-evidence\real-watch-r38.txt`。使用生产
  startRepoWatcher（真实 fsnotify）+ newRefreshScheduler(realSchedulerClock,
  3s/15s)（与config默认一致）；onRefresh后20ms模拟Complete。边界：未跑
  refresh完成后真实git/UI耗时；无macOS（此前同测 Windows+WSL2 见§6.11）；
  env-gated（默认full skip）；本轮仅重跑Windows实钟。
- **仍留 [ ] 的第10、11项**：第10项已有 §6.15 的 runWrite/假时钟阈值/取消/
  视图切换测试，但 reviewer 指出仍缺“真实点击后首帧反馈”“busy中滚动列表”
  “显式无阻塞级dialog”三点直接断言；第11项 §6.17 只有主题稳态/缩放稳态
  重排，未量化逐帧中间状态“无布局抖动”。二者本项均不勾。第1（一次
  323.5>300ms）、第3（4帧>8ms且未滚到底）、第5（提示在第二绘制帧）
  仍不勾。
- **R38 当时状态**：§6.2 勾第2、4、6、7、8、9项，其余 5 项未勾；任务11步骤
  1/4 与 M1 退出标准仍未完成；R39 见 §6.25。

### 6.25 R39 第10项按自动化测试级勾选：点击反馈组合证据 + busy 中滚动/无阻塞 dialog/继续输入（2026-12-31 续）

HEAD `3c771bd`。**只改测试 `ui_busy_acceptance_test.go`（+48/−1），未改生产
代码**。第10项采用 reviewer 同意的组合路线：§6.13 的真实写控件点击/真实
Stage 交互，加上本轮扩强的 §6.15 阈值/取消/视图切换与显式无阻塞 dialog、
滚动列表、继续输入断言。**全部是 `ui.NewTester` 自动化测试级，非真机，也
非真实鼠标键盘输入；不是一个真实对话框点击的端到端测试。**

- **真实点击与真实 Stage 交互（已有 §6.13 的复用证据）**：真实 2000 未跟踪
  文件 repo + 真实 `loadMeta` + 生产 Stage；`Click("暂存所有")` 发起生产
  `runWrite`，即出现 busy=1、写控件 disabled（点击后反馈）。gate 中滚动
  3000 行/ClickAt 选行/KeyDown 移选 busy 均保持 1；release 后 202.8745ms
  时真实 Stage 执行中 KeyDown 仍把选择 0109→0110（busy after=1），最终
  2000 paths staged。该证据来自本轮之前已有的
  `TestLargeWorkcopyStageAllKeepsListInteractive`（env-gated）。
- **本轮扩强的 §6.15** `TestShellBusyAreaThresholdCancelAndViewSwitch`：在
  fixture 中追加 80 条未暂存（共 82 条 changes）并等待列表显示
  `file-0000.txt`；`runWrite("fetch", "获取中…", true, ...)` 后一帧
  busyCount=1/“获取”disabled、149ms 前无忙碌区、150ms 后出现任务名与可用
  “取消”。在 busy 可见后新增直接断言：
  - `a.errorDialogOpen.Peek()==false`，且 `tt.AccessByRole(ui.RoleDialog, "")`
    不存在：操作期间没有阻塞式 dialog/overlay；
  - `Find("file-0000.txt")` 后在该行处 `Scroll(..., 0, 3000)` 并 `Frame`：
    旧首行消失或 Y 上移（`after.Y < rect.Y-1`），且在窗口内（`r.Y >=
    rect.Y+rect.H && r.Y < 650`）找到一个后续 `file-00xx.txt` 新行；滚动后
    `busyCount` 仍为 1；
  - busy 中 `Focus("提交信息")` 成功，`Type("draft")` 后
    `a.commitMessage.Peek()=="draft"`：列表滚动/输入没有被阻塞。
  - 随后仍保留原断言：Cmd+2→History 任务/取消仍在、Cmd+1→Working Copy
    busyCount 仍 1；点“取消”→ctx.Done→“正在取消…”→放行后 busyCount=0、
    无 error dialog、`lastNotice="已取消"`，本地写 150ms 后“提交中…”无取消。
- **定向验证（当前 HEAD）**：单跑 **PASS 0.05s**（包 1.138s）；`-count=10`
  **PASS 0.544s**；`-race` **PASS 2.783s**、0 DATA RACE；gofmt、`git diff
  --check`、`go tool mygo vet .` exit0。日志
  `%TEMP%\lithe-r39-evidence\busy-expanded-count10.txt`、
  `...\busy-expanded-race.txt`。
- **完整测试两次均未 clean**：`go test -json -count=1 -timeout 30m ./...`
  10:02:46→10:13:18 **631.297s exit1**，643 条 test pass、1 条 test fail、
  6 条 skip、无 DATA RACE（日志 `%TEMP%\lithe-full-round39.json`，528,942 B）。
  唯一失败 `TestGitFlowInitStartFinishRealGit`：`ui_gitflow_test.go:109:
  release branch still exists: "runtime error R6016\r\n- not enough space for
  thread data"`（测试 15.94s）；本轮新增/反向测试
  `TestShellBusyAreaThresholdCancelAndViewSwitch` 在该 full 中 PASS 0.06s。
  该失败测试与本轮仅测试改动无关，输出形态与历史未归因 Windows R6016
  记录一致。隔离 `-count=1` **PASS 17.42s**（包 17.808s），`-count=3`
  三次 **PASS 16.61/15.18/14.92s**（包 47.026s），日志
  `...\gitflow-isolated-r39.txt`、`...\gitflow-isolated-count3-r39.txt`。
  **不能把首次 full 说成 clean，也不宣称 R6016 根因已解。**
- **第二次完整重试仍未 clean**：10:14:59→10:26:41 **702.408s exit1**，同样
  643 条 test pass、1 条 test fail、6 条 skip、无 DATA RACE（日志
  `%TEMP%\lithe-full-round39-retry.json`，528,821 B）。唯一失败
  `TestLoadHistoryScopesAndRealGitFilter`：`history_parity_test.go:117: git
  [branch remote-seed]: exit status 0xffffffff`（2.95s）；该次 full 输出无
  R6016 关键字；历史文档中同类 git 子进程 `0xffffffff` 属 Windows 未归因
  故障形态。本轮 busy 测试在该 full 中 PASS 0.09s。隔离单跑 **PASS 18.30s**
  （包 18.933s），隔离 `-count=3` 三次 **PASS 23.31/20.67/16.31s**（包
  60.906s），日志 `...\historyscope-isolated-r39.txt`、
  `...\historyscope-isolated-count3-r39.txt`。**两次 full 均未 clean；不
  把失败称为环境噪声，也不宣称历史 R6016/子进程异常根因已解。**
- **范围边界**：第10项的“点击→首帧反馈”和“真实 Stage 中滚动/切换”由 §6.13
  的真实 repo/Stage 自动化测试提供，本轮 §6.15 补显式无 dialog/滚动/输入
  断言；是跨测试的组合证据，不是单个真机端到端用例，也没有真机帧耗时或
  真实鼠标事件。第11项（无逐帧布局抖动证据）、第1（一次 323.5>300ms）、
  第3（4帧>8ms且未滚到底）、第5（提示在第二绘制帧）仍不勾。
- **R39 当时状态**：§6.2 勾第2、4、6、7、8、9、10项（共7/11）；余第1、3、5、
  11项；任务11步骤1/4 与 M1 退出标准仍未完成；R40 见 §6.26。

### 6.26 R40 第11项按自动化 Tester 帧级勾选：中间尺寸重排单调、Old/New 几何不重叠与主题稳态帧（2026-12-31 续）

本轮**只改测试 `ui_resize_theme_test.go`（+200 行），未改生产代码、无新
截图**。基于 HEAD `f0df407`；第11项按**自动化 Tester 帧级（有限离散尺寸的
稳定帧）**勾选，不是真机拖拽帧/DPI/启动加载逐帧证据。

- **新增 `TestDiffViewReflowsAcrossIntermediateSizesWithoutJitter`**：真实
  diff fixture（main.go，80 行 old/new），初始 900×600。每次 `Resize` 后
  显式 `Frame()` 再采样：**`Tester.Resize` 内部已调一次 Frame，所以测量的是
  每个离散尺寸的第二个稳定帧，不是缩放首帧或每个中间绘制帧**。共 20 次
  Resize、21 个采样点；每次读 Old/New `RoleTextField` 的完整 bounds 并断言：
  W/H>0、在窗口内（±0.5）、Old/New 两轴重叠量不同时>0.5、所有
  `AccessAll()` 项无负 W/H、Value 保留 old/new、diff `calls` 不变、无
  Remade；`AccessAll` 只查负宽高，未逐控件互查重叠/越界。
- **宽度扫描（height=600）**：900→860→820→780→740→700→740→780→820→860→900。
  Old/New 宽度每步**严格**减/增：449.5→429.5→409.5→389.5→369.5→349.5，
  再逐级回 449.5；Y=292.00195、H=307.99805 在 ±0.5 内保持不变；缩回/恢复
  的端点断言（旧测试的 449.5 基准）与最终基线偏差≤0.5。同步断言缩时 W
  严格减小、放时严格增大（不是允许相等）；没有回跳/重叠/负宽。
- **高度扫描（width=700）**：600→570→540→510→480→510→540→570→600。
  Old/New 高每步**严格**减/增：307.99805→277.99805→247.99805→217.99805→
  187.99805，再逐级回 307.99805；宽度恒 349.5（±0.5）、X=0/350.5、Y=292.00195
  在 ±0.5 内保持不变。最后回到 900×600：W=449.5、H=307.99805，与初始偏差
  均≤0.5；全程 diff calls 不变、`Remades()` Remade=0、文本内容未丢。
- **主题稳态帧**：原 `TestStartupLightAndDarkThemeRenderDifferently` 仍在
  light/dark 启动后断言 cfg.Theme、`WORKSPACE` 矩形相同（X6 Y108 W248
  H22.518066）和 8px 抽样 11880 格像素不同；本轮追加两主题就绪后各连续
  12 次 `Frame()`，每次 `Find("WORKSPACE")` 四字段必须完全相同。只断言这
  一个锚点的稳态帧；不是加载初始逐帧，也不是全窗口所有控件。
- **验证（最终加固版）**：三项测试单跑 **PASS 1.985s**（theme0.17/new0.05/
  old0.03s；包1.985s），`-count=10` **PASS 1.841s**（30条 PASS），`-race`
  **PASS 3.610s**、无 WARNING/0 race；gofmt、`git diff --check`、
  `go tool mygo vet .` exit0。日志 `%TEMP%\lithe-r40-evidence\
  theme-resize-count1.txt`（7,324B）、`...count10.txt`（72,268B）、
  `...race.txt`（96B）。
- **最终版后的首次完整测试未 clean**：`go test -json -count=1 -timeout 30m
  ./...` 13:41:09→13:56:28 **919.231s exit1**，**644 test pass / 1 fail /
  6 skip**、无 DATA RACE（日志 `%TEMP%\lithe-full-round40-final.json`，
  536,706 B）。唯一失败 `TestRemoteAddRemoveRealGit`：`ui_remote_test.go:74:
  remote list after remove = "runtime error R6016\r\n- not enough space for
  thread data"`（3.90s）。三项 theme/resize 测试在该 full 中均 PASS
  （0.07/0.02/0.05s）。隔离单跑 **PASS 5.57s**（包 6.192s），隔离
  `-count=3` **PASS 4.09/5.17/5.39s**（包 15.140s），日志
  `...\remote-add-remove-isolated-r40.txt`、`...-count3-r40.txt`。**full
  未 clean；不称为环境噪声，不宣称 R6016 根因已解。**
- **第二次完整重试仍未 clean**：13:57:29→14:18:35 **1265.753s exit1**，仍
  **644 test pass / 1 fail / 6 skip**、无 DATA RACE（日志
  `%TEMP%\lithe-full-round40-retry.json`，536,708 B）。唯一失败
  `TestRebaseCherryPickRevertReset`：`parity_ops_test.go:481: cherry-picked
  file = "feature\n\r\nruntime error R6016\r\n- not enough space for thread
  data"`（11.16s）。三项 theme/resize 在该 full 均 PASS（0.09/0.03/0.07s）。
  隔离单跑 **PASS 12.75s**（包 13.289s），隔离 `-count=3`
  **PASS 16.09/17.07/15.24s**（包 48.782s），日志
  `...\rebase-cherry-isolated-r40.txt`、`...-count3-r40.txt`。**两次明确
  完整运行均未 clean；不称为环境噪声，不宣称 R6016 根因已解。**
- **另一次更早的运行无结论**：最终版 full 在 11:13 的
  `TestStashRealOperationsAndDetail` 处被会话中断；进程不存在、JSON 无最终
  pass/fail 事件(238,809 B)。该日志另存 `...\full-round40-interrupted.json`，
  不计作 PASS 或 FAIL。随后启动的 `...\lithe-full-round40-final.json` 才是
  上面有明确 exit1 的完整结果。
- **范围边界**：`ui.NewTester` 无窗口；仅 DiffView 的 Old/New RoleTextField
  完整几何 + `AccessAll` 非负尺寸，宽度扫描不声称 X 锚定，高度扫描 X/Y
  已断言；主题仅 `WORKSPACE` 单锚点。不能称全窗口/所有控件无抖动、首帧
  无抖动、真实鼠标拖动逐帧平滑、DPI 缩放或像素级抗锯齿。
- **状态**：§6.2 勾第2、4、6、7、8、9、10、11项（共8/11）；余第1、3、5项；
  任务11步骤1/4 与 M1 退出标准仍未完成；R41 见 §6.27。

### 6.27 R41 冷启动复测：当前环境 21/21 超过 300ms，第1项仍不勾（2026-12-31 续）

本轮**未改生产/测试代码**，只做真实进程冷启动复测并记录负向证据。基于
HEAD `32019d2` 的干净 `go tool mygo build`（exit0），`Lithe.exe`
19,348,480 B、mtime 14:36:38、`vcs.revision=32019d2…`、
`vcs.modified=false`。自上次冷启动基线 `ba805f9` 以来唯一生产差异是
`ui_history.go` 的 PopoverMenu/Unselectable 变更；但本轮没有同负载基线，
**不能据此归因代码回归**。

- **方法与隔离**：仓库外临时 Go 探针（仅标准库、未入库）用
  `exec.Command` 启动 exe，置 `MYGO_FRAME_STATS=all` 与隔离
  `LITHE_CONFIG_DIR`（light、lastRepo 指向场景仓库、openRepos 空）；在
  `cmd.Start()` 前取起点，读到 stderr 第一行含 `mygo: frame` 且 ` took `
  的日志为“首帧”并立即 Kill+Wait；每次新进程、间隔 500ms。场景为空仓库
  （`git init -b main`）13 次与 `tools/benchrepo` 生成的 10k提交/300分支/
  2000文件/20MiB 仓库 8 次（14:37:23 生成，`rev-list --count HEAD=10000`）。
- **结果（ms）**：

  | 场景 | n | 进程→首帧 | 首帧自耗 | >300ms |
  |---|---:|---|---|---:|
  | 空仓库 | 13 | 327.649–**1349.290**，中位 550.543 | 6.8–98.9，中位 15.5 | 13/13 |
  | 10k 仓库 | 8 | 321.392–**1227.894**，中位 482.440 | 8.7–95.1，中位 16.75 | 8/8 |

  21/21 次超过 300ms；21/21 次 `config_changed=false`（配置文件字节未变、
  openRepos 仍为 0、lastRepo 保留）。本轮数值整体高于 §6.19 旧记录（空仓库
  122.3–323.5ms/中位137.1，12/13低于预算；10k 120.0–132.4ms/中位128.5）。
- **无效冒烟不纳入样本**：首轮冒烟发现外部另一 DSH 项目的 `go test ./...`、
  `go tool mygo vet`/`go vet ./...` 在 14:38–14:40 并发占 CPU（不是本会话
  进程、未擅自终止）；期间 4 次冒烟(2532.127/523.837/627.852/870.679ms)与
  3 次复测(369.632/546.102/618.133ms)全部作废，原始 CSVs 保留但不用于判定。
  等 14:43:15–14:43:31 连续15s无 `go.exe` 后，正式 13+8 次在 14:43:32→
  14:43:56 完成，空仓库后与10k后检查均无 `go.exe`。评审时另见14:43:56.996
  启动的另一外部DSH `go test aly/client/aly-client/client -run
  TestSpeedCompareTmp -count=1 -v`，晚于正式最后落盘（formal-10k.csv
  mtime14:43:56.367、stdout14:43:56.369）约0.63s（子进程14:44:01才出现），
  **未覆盖/不影响21样本**；不称采样后持续无go。同 §6.19 口径，未清 OS
  文件缓存、热文件缓存非完全冷盘。仍未隔离其它后台应用/
  CPU，非硬实时环境，也无同负载历史基线；故**当前复测不能证明 ≤300ms，也
  不将其差值归因于产品回归**。按预算字面，§6.2 第1项保持 `[ ]`；旧 §6.19
  的首个 323.5ms 离群事实保留。
- **清理与证据**：21 次结束无 Lithe 进程；`%APPDATA%\lithe` 由本轮首次启动
  创建（仅空 `logs/crash.log`，14:38:00；本轮开始前 R40 末该路径不存在），
  记录后按路径删除；临时空仓库/bench10k/隔离 cfg/probe 已删，保留
  `%TEMP%\lithe-startup-r41\` 的 formal-empty.csv、formal-10k.csv、
  formal-{empty,10k}.stdout.txt、formal-sampling-observations.txt、探针源
  probe-main.go（无效冒烟 CSVs 也留档）。**R41 当时 §6.2 为 8/11（余1/3/5）**，
  任务11步骤1/4 与 M1 退出标准仍未完成；第1项不勾，任务11步骤1无进展；
  R42 见 §6.28。

### 6.28 R42 第3项按自动化 Tester 帧级勾选：合成10k全程续载至末行，>50ms帧0（2026-12-31 续）

本轮只改测试 `ui_history_large_test.go`（+39/−1），**未改生产代码、无新截图**。
在现有默认 `TestHistoryTenThousandRowsScrollLoadsNextPages` 上扩展：此前只
从初始400条续载到800、1200条便停止；现在继续逐页到全部10000条并滚到真正
最后一行，按**自动化 Tester 帧级（合成10k commit行，全程续载至末行）**
勾选 §6.2 第3项。

- **测试路径**：`benchCommits(10000)`+`layoutGraph` 合成提交行，
  `ui.NewTester` 1280×760；仅 `loadHistory` hook 换成立即返回对应前缀与
  `HasMore=limit<10000` 的合成模型。它走真实生产 History 虚拟列表/滚动/
  EndReached→限额+400/异步结果落 UI 路径。初始400条稳定后开始计时；之后
  每一次 `tt.Scroll` 和 `tt.Frame` 墙钟（含 Scroll 内部 Frame、每个
  waitTimedLoad 的等待/结算帧）都纳入原 `record` 与 `slow` 累计计数。
- **全程加载**：从1200继续 `scrollToBottom(want)+waitTimedLoad(want)`，
  want=1600、2000、…、10000（每次+400）。`waitTimedLoad` 校验 channel
  收到的 limit 恰为 want；最终 `logLimit==10000`，继续滚到 `commit 0`
  （`benchCommits` Subject 无前导零，`HasText("commit 0")` 只可能匹配末行）
  可见；最后无额外 `loadHistory` 请求。
- **硬断言**：`slow>50ms==0`（累计全段）、`logLimit==10000`、末行可见、
  到达末行后无额外页面加载。**定向运行实测计数（不是保证，不含完整套件）**：
  单跑 **PASS 0.13s**
  （包1.152s），`measuredFrames=202`、`statsFramesDelta=148`、
  maxFrame **4.2704ms**、>8ms **0**、>50ms **0**、madeDelta 10503。
  `-count=10` 全部 PASS（包1.904s），10轮 maxFrame **3.1915–7.1615ms**，
  每轮 >8ms=0、>50ms=0（madeDelta 首轮10503、其余10508）。`-race` PASS
  4.077s 无 WARNING；gofmt、`git diff --check`、`go tool mygo vet .` exit0。
  日志 `%TEMP%\lithe-r42-evidence\history-bottom-{count1,count10,race}.txt`。
- **完整测试本轮未 clean**：`go test -json -count=1 -timeout 30m ./...`
  15:07:45→15:27:36 **1191.83s exit1**，**644 test pass / 1 fail / 6 skip**、
  无 DATA RACE（`%TEMP%\lithe-full-round42.json`，537,068B）。唯一失败
  `TestRebaseConflictAbortAndSkip`：`parity_ops_test.go:415: rebase skip left
  branch "feature\n\r\nruntime error R6016\r\n- not enough space for thread
  data"`（16.25s）；该测试与本轮改动无关，形态同历史 R6016 未归因记录。
  隔离单跑 **PASS 12.03s**（包12.547s），隔离 `-count=3`
  **PASS 8.01/8.21/10.06s**（包26.610s），日志
  `...\rebase-skip-isolated-r42.txt`、`...-count3-r42.txt`。评审注意到另一
  外部项目的 `go test` 于15:05起与full并行；无同负载基线，不据此归因/不称
  环境噪声。**full未 clean，不宣称 R6016 根因已解。**
  完整套件中 `TestHistoryTenThousandRowsScrollLoadsNextPages` 仍 **PASS
  0.44s**（`measuredFrames=202`、statsDelta148、maxFrame **24.7149ms**、
  >8ms=**1**、>50ms=**0**、madeDelta10508）：硬断言 >50ms=0 成立，但
  >8ms=0 仅定向运行观察，full 同时有负载时曾出现 1 帧 >8ms。
- **范围边界**：合成 `benchCommits`+layoutGraph、fake 立即返回的
  loadHistory hook；不测真实 git/log 加载耗时、真实滚轮、窗口/平台、GC/内存。
  `Stats().Made` 累计约10503/10508、总节点非内存预算，不据此作内存结论。
  >8ms=0 只是本轮定向计数（未断言；full 中曾 >8ms=1/max24.7149ms），不能说测试保证≤8ms。**§1“滚动每帧≤8ms”
  的工程硬目标仍未过**：旧 §6.20 真机68滚轮只到约9200/10000、4帧>8ms
  （max8.7）、>50ms=0、未到真正底部，事实原样保留；本自动化定向运行到末行且
  >8ms=0 是另一范围的补证，不覆盖旧真机结果，也不宣称真机全量≤8ms。
- **状态**：§6.2 勾第2、3、4、6、7、8、9、10、11项（共9/11）；余第1、5项；
  任务11步骤1/4 与 M1 退出标准仍未完成。

### 6.29 R43 重启恢复仓库与布局的自动化持久化闭环与 clean full（2026-12-31 续）

本轮新增默认测试 `restart_persistence_test.go::TestRestartRestoresRepoAndLayoutFromSavedConfig`
（未改生产代码），补强 M1 退出条款“关闭重开恢复仓库与布局”的配置持久化→
新 app 启动自动化闭环：真实 `saveConfigAtomic` 写临时 config.json（dark、
unified、sidebar300、history0.6、workcopy0.5、lastRepo/recent=临时根）→
`loadConfigAt` 重载→`newAppTestEnv` 新 app→`startupOpen`+fake openRepo
恢复；断言 reload notice none、字段保持、新 app 信号300/60/50/unified、
repoPath==根、repoGen==1、recent=[根]、恢复后布局信号不变。原先由
`TestStartupRestoreSuccess` 与 `TestSplitUnits`/`TestSplitPersistence`
分散覆盖。

- **边界**：临时路径非真实git仓库（fake openRepo返回fakeRepo）；手动调用
  生产startupOpen，未构造view/watchStartup、不证自动启动入口；没有真实
  关窗/重开进程、无 UI.Tester 窗口/像素、非真机CUA。只证配置读写与启动恢复
  接线/布局信号，不证整个真实流程、无卡顿或§6.2其余项；§6.2仍9/11（余1/5），
  任务11步骤1/4与M1退出整体仍未完成。
- **定向验证**：单跑PASS0.03s（包2.019s）、`-count=10`全PASS（包0.703s）、
  `-race`PASS5.086s无WARNING；gofmt/diffcheck/vet exit0。日志
  `%TEMP%\lithe-r43-evidence\restart-persistence-{count1,count10,race}.txt`。
- **完整测试本轮 clean**：15:53:12→16:09:08 包耗时 **956.375s exit0**，
  **646 test pass/0 fail/6 skip/1 package pass**、无 DATA RACE/R6016/panic
  （`%TEMP%\lithe-full-round43.json`，538,006B）。646含新增重启测试PASS
  0.03s及上轮R6016失败的 `TestRebaseConflictAbortAndSkip` 本轮PASS（上轮
  不计pass），无测试丢失。仅记本轮clean，不抹去R40/R42未clean记录。

### 6.30 R45 第5项按自动化Tester首帧+加载分配代理级勾选：`.bin` 明显扩展名首帧提示（2026-12-31 续，用户新授权）

按用户最新指示（放宽条件、允许为第5项做生产行为改动），本轮**改生产代码2
文件**并新增默认回归测试，按**自动化Tester首帧+加载分配代理级（.bin明显
扩展名；非真机）**勾选 §6.2 第5项。

- **生产改动**：`gitdiff.go::isBinaryExtension` 加入 `.bin`（明显二进制
  扩展名，先于内容探测）；`ui_diff.go::diffPaneFor` 的 `ui.Loading`
  fallback 中，若 `isBinaryExtension(req.Path)` 先 `diffMessage(theme,
  "二进制文件不可预览")` 再返回，否则仍原 skeleton。**不新增同步文件读/stat**；
  异步完成后照常 `diffLoaded/diffBody` 显示准确大小/标题。`loadWorktreeSide`
  在 `os.Open` 前先判该扩展名，`loadObjectSide` 同样在读取 blob 内容前早返。
- **真选择切换首帧回归** `TestDiffBinaryHintAppearsInFirstFrame`（新文件
  `ui_diff_binary_first_frame_test.go`）：真实临时repo写20MiB **无NUL** `big.bin`；
  `ui.NewSignal(false)`+`ui.Show` 初始不挂 `diffPane`，构造首帧与预检 Frame 均
  确认无hint；`selected.Set(true)` 后**中间无任何 Frame，只调一次 `tt.Frame()`**
  即断言 `二进制文件不可预览`存在且 `20.0 MB` 未出现；再确认阻塞的
  loadFileDiff已 started→release→wait `二进制文件不可预览 · 20.0 MB`、
  无 `Old text`。**这区分于构造首帧，若fallback晚一帧或仍skeleton会失败。**
- **扩展名/分配代理回归** `TestDiffBinary20MiBBinClassifiedByExtensionWithoutContentRead`：
  断言 `isBinaryExtension("big.bin")`；真实 `loadFileDiff` 读20MiB **全'x'
  无NUL** `.bin`（若走内容探测会读2MiB成为 `DiffTooLarge`，且分配远超阈值）
  返回 `Kind=DiffBinary, SizeNew=20971520, SizeOld=0, Old=New=""`；
  `runtime.MemStats.TotalAlloc` 增量在 `-count=10` **10/10 为 1600B**，
  断言 **<16KiB**。结合代码早返可称“未进入内容读取路径/不产生20MiB分配”的
  强代理；**不是syscall级零读计数，也不是进程RSS测量**。
- **验证（修TestDiffViewKinds等待前）**：相关4测试单跑 PASS 包28.915s（新首帧2.50s、分类2.49s、既有
  TestDiffBinaryAndMissing22.05s）；新两测试 `-count=10` 全PASS（包57.377s）；
  含既有binary/diffview的 `-race` PASS59.438s无WARNING；gofmt、`git diff
--check`、`go tool mygo vet .` exit0。**修前仅`binary-firstframe-count10.txt`
  留档（57.377s）；修前count1/race日志已被修后运行覆盖**（28.915/59.438为
  当时值）。修后最终日志：`binary-firstframe-count1.txt`（4相关单跑31.529s）、
  `binary-firstframe-fixedtest-count10.txt`（TestDiffViewKinds+新两测试
  count10 55.460s）、`binary-firstframe-race.txt`（4相关race 41.948s）。
- **边界**：仅已知二进制扩展名（含本次 `.bin` 及原有.png等）的 pending generic
  hint 首帧显示，异步结果再给准确大小/标题；`big.dat`等未知扩展仍skeleton→
  内容探测后提示，**不是所有二进制文件首帧提示**。`.bin`若是symlink/目录/
  不存在，loader随后判Special/Missing，pending generic会短暂存在并异步
  纠正，不称全类型语义准确；改名旧binary/新非明显ext不保证。旧§6.22真机
  frame21/27仅选择反馈、22/28才提示是**旧build历史**，本轮未重跑当前构建
  真机，不称旧记录被当前真机覆盖。旧R37 100ms粗采样WS峰+9.84MB/5.9%的
  “无内存飙升”限制保留；按用户放宽条件，本轮以加载分配代理作为该子项
  自动化证据，不宣称测得零RSS增长。
- **状态**：§6.2 勾第2、3、4、5、6、7、8、9、10、11项（共**10/11**）；余
  第1项（R41重测21/21>300ms）。任务11步骤1/4 与 M1 退出标准仍未完成。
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
