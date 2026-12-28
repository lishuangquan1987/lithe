# 架构设计

> 本文描述 Lithe 的整体分层、状态与数据流、Git 命令层规范与关键算法。
> 最后更新：2026-12-28 · 状态：M0 设计稿（M1 实施时按本文落地，若实现有偏差以代码与文档同步更新为准）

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

- 启动时在根视图调用 `ant.Apply` 一次：Lithe 使用 **紧凑密度**（`ant.WithDensity(ant.Compact)`：Spacing 3 / Radius 4 / FontSize 13），匹配 Git 客户端的信息密度。亮/暗主题取 `ant.Light(...)` 或 `ant.Dark(...)`。
- 运行时切换（跟随系统外观、用户手动切换亮暗）：采用 ant 库文档给出的最小方案——`ui.Watch` 监听主题信号 → `ant.Apply(next)` → 主题修订号 `themeRev++` → `ui.DynamicOn(themeRev, …)` 重建根视图。原因：ant 控件在构建期按 Token 计算度量与派生色，只调用 `Apply` 不会重算已建控件。重建只在切换瞬间发生一次；滚动位置等用独立信号或 `ui.ScrollState` 保留。
- 系统偏好：使用 `ant.WithFollowSystem()` 叠加高对比与文字缩放等桌面偏好（默认关闭，需显式开启）；系统强调色是否替换 Ant 品牌主色在 M1 视觉验收时确定。
- `ant.Sub(theme)` 用于局部主题（如设置页里的亮/暗预览），不用于主界面。

**文案与图标**

- 默认简体中文 Locale；M2 增加英文时用 `ant.SetLocale` 切换，应用自有文案集中管理。
- 图标使用 ant 内置图标（`ant.Icon` 与图标常量）；不引入第二套图标库。仅提交图节点、分支线等特殊图形用 `Painter` 绘制。

**反馈形态统一**

| 场景 | ant 控件 |
|---|---|
| 操作成功等短消息 | `Message` / `Notify`（自动消失） |
| 需要说明的失败 | `Modal`（完整 git 原文 + 复制按钮） |
| 破坏性操作确认 | `Modal`（危险确认）或 `Popconfirm`（轻量确认） |
| 侧栏/提交右键菜单 | `Dropdown` / `ContextMenu`（按库提供的菜单能力选择） |
| 无数据、首次加载 | `Empty`、`Result`、`Skeleton` |

## 4. 状态与数据流

### 4.1 两类状态

| 类别 | 例子 | 存放位置 |
|---|---|---|
| 会话/界面状态 | 当前仓库路径、最近仓库、侧栏选中项、选中提交哈希、选中文件键、差异布局（并排/统一）、分栏宽度、提交信息草稿、Amend 勾选、历史过滤词 | App 结构体中的信号（`ui.NewSignal`），跨视图共享、可持久化部分字段 |
| 仓库数据（服务端快照） | 仓库元信息（分支、ahead/behind、hasHead）、引用列表（本地/远程/标签/stash）、工作区变更列表、提交日志模型、提交详情、文件差异 | `ui.NewAsync` 在视图组件内创建，输入为 key（见 §4.2） |

原则：**仓库数据不做乐观更新**。所有写操作完成后统一 `refresh` 自增，触发重新取快照，界面只展示 git 的真实结果。

### 4.2 数据加载器与 key

| 加载器 | key | 内容 |
|---|---|---|
| `loadMeta` | `{repo, rev}` | 在后台一次完成：当前分支/HEAD、ahead-behind、全部引用、stash 列表、`git status --porcelain=v2 -z` 解析出的变更。结果为一个不可变 `Meta` 快照。 |
| `loadLog` | `{repo, ref, limit, rev}` | `git log` 指定 ref 的最近 `limit` 条（首屏 400，滚动触底 +400），含父子关系、作者、时间、引用装饰、主题；同时计算提交图布局得到 `LogModel{Commits, MaxLanes}`。 |
| `loadCommitDetail` | `{repo, hash}` | 提交的变更文件列表（`git diff --name-status -z -M` 对第一父提交或根提交）。提交对象不可变，无需随 `rev` 刷新。 |
| `loadFileDiff` | `{repo, source, hash/ref, staged/工作区标记, path, origPath, rev}` | 某文件的旧/新文本（或“二进制/过大/不存在”标记）。 |

- **stale-while-revalidate**：key 变化时旧值继续显示直到新结果到达；`ui.IsPending` 用于显示轻量忙碌指示，避免每次刷新白屏。
- **代际校验**：刷新频繁时旧请求必须被丢弃。`ui.NewAsync` 自带“key 变化即取消并丢弃旧结果”；写操作的串行队列另带世代号，提交结果回到主线程前确认仍属当前仓库。
- **取消**：切换仓库、关闭窗口、选择变化时 `context.Context` 取消对应 `git` 进程（`exec.CommandContext`）。

### 4.3 App 级信号（M1 草案）

```text
repoPath        *ui.Signal[string]        // "" = 欢迎页
recentRepos     *ui.SignalFunc[[]string]  // 最近仓库，持久化到用户配置目录
refreshRev      *ui.Signal[int]           // 自增 = 重新读取仓库快照
busyCount       *ui.Signal[int]           // 进行中的写操作数
busyLabel       *ui.Signal[string]        // 当前写操作名称（Fetching… / Pushing…）
sidebarPick     *ui.Signal[string]        // 侧栏选中的行 ID（history / working / branch:… / remote:… / tag:… / stash:…）
logQuery        *ui.Signal[string]        // 提交过滤词
selectedCommit  *ui.Signal[string]        // 选中提交哈希
selectedFile    *ui.Signal[fileKey]       // 选中文件（含 staged 标记；提交详情与工作区各一套）
diffLayout      *ui.Signal[int]           // 0 并排 / 1 统一
sidebarWidth    *ui.Signal[float32]       // 分栏宽度（可持久化）
commitMessage   *ui.Signal[string]        // 提交信息草稿
amend           *ui.Signal[bool]          // 修订上次提交
```

### 4.4 交互 → 数据流示例：暂存文件

```text
用户点击文件行首复选框
  → handler：busy +1；go service.Stage(paths…)
      → 写队列串行执行 `git add -A -- <paths…>`
      → 成功/失败 c.Post(...)
          → busy -1；失败则 errorDialog.Set(err)；成功则 refreshRev++
  → meta 的 async key 变化 → 自动取消旧请求、后台重新 loadMeta
  → 侧栏徽标、Working Copy 列表、diff 依次更新（只更新读这些信号的绑定）
```

## 5. Git 命令层规范

### 5.1 调用约定

- **永不经过 shell**：`exec.CommandContext(ctx, "git", args...)`，路径以 `--` 结尾隔离，杜绝注入与通配符展开。
- **统一前缀**：`--no-pager`；读取命令加 `-c core.quotepath=false`（配合 `-z` 其实已无需转义，但保持一致）。
- **环境变量**：

| 变量 | 值 | 用途 |
|---|---|---|
| `GIT_TERMINAL_PROMPT` | `0` | 禁止终端交互提示，避免进程挂死 |
| `GIT_OPTIONAL_LOCKS` | `0`（仅只读命令） | 读取状态时不与写操作争抢 `index.lock` |
| `GIT_MERGE_AUTOEDIT` | `no` | merge 不打开编辑器 |
| `LC_ALL` / `LANG` | `C` | 稳定英文错误输出，便于归类与展示 |
| `GIT_PAGER` | `cat` | 双保险 |

- **工作目录**：仓库根目录；克隆/初始化用目标父目录。
- **Windows 隐藏控制台窗口**：通过平台构建标签文件为子进程设置 `HideWindow`，避免每次调用闪现黑色控制台。
- **输出限额**：读取 blob 与 diff 原始文本单次上限 2 MiB、命令 stderr/stdout 日志上限 64 KiB，超限截断并标记。
- **错误模型**：`GitError{Op, Args, ExitCode, Stderr}`；展示时优先取 stderr 中 `fatal:`/`error:` 行并附完整原文；对冲突类失败（merge/rebase/cherry-pick 返回非零且工作区存在未合并路径）标记为 `ErrConflict`，UI 提示“已产生冲突，请解决后提交或中止”。

### 5.2 只读命令与解析格式

| 数据 | 命令 | 解析要点 |
|---|---|---|
| 是否仓库 / 根目录 | `git rev-parse --show-toplevel --is-inside-work-tree` | 非工作区（裸库）暂不支持，给明确提示 |
| 当前分支/HEAD | `git symbolic-ref -q --short HEAD`；失败则 `git rev-parse --short HEAD`；无提交则读 `rev-parse --verify HEAD` 判定 `HasHead=false` | 分离头指针显示短哈希；空仓库显示未出生分支名（`status` 的 `branch.head`） |
| 工作区状态 | `git status --porcelain=v2 --branch -z --untracked-files=all` | 见 §5.3 |
| 引用 | `git for-each-ref --format=%(refname)%1f%(objectname:short)%1f%(upstream:short)%1f%(upstream:track)%1f%(HEAD)%1f%(committerdate:unix)` | `refs/heads/*` 本地、`refs/remotes/*` 远程（跳过 `*/HEAD` 符号引用）、`refs/tags/*` 标签；`%(HEAD)` 为 `*` 的是当前分支；`track` 解析 ahead/behind |
| Stash | `git stash list --format=%gd%x1f%gs%x1f%ci` | `stash@{n}` + 说明；选中后按 `stash@{n}` 作为 ref 加载单条提交 |
| 提交日志 | `git log --topo-order -n <limit> --format=%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%cn%x1f%ce%x1f%cI%x1f%D%x1f%s%x1f%b%x1e <ref>` | 记录以 `\x1e` 分隔、字段以 `\x1f` 分隔；`%D` 解析引用徽标（`HEAD -> main`、`tag: v1`、`origin/main`） |
| 提交变更文件 | 有父：`git diff --name-status -z -M <parent1> <hash>`；根提交：`git diff-tree --root --no-commit-id -r -z --name-status -M <hash>` | 合并提交按第一父提交展示 |
| 对象文本 | `git show <rev>:<path>`（不存在视为空文本） | 只取普通文件；符号链接/子模块（mode 160000）标记为特殊条目，不按文本解析 |
| 文本文件直读 | 工作区文件直接 `os.ReadFile` | 仅用于“未暂存/未跟踪”的新侧；先读 `os.Stat` 判断大小上限 |

只读操作之间可以并发（不同的 `git` 进程互不共享内存）。为避免一次刷新产生过多进程，`loadMeta` 在同一个 fetch 内串行执行上述 4–5 条命令，把一次刷新的进程数控制在个位数。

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
- 同一路径可同时存在于两个分组（部分暂存），列表项 key 必须包含分组维度：`staged|path`、`unstaged|path`。

### 5.4 写操作清单

所有写操作经 `Service` 的串行队列执行（互斥锁 + 可选超时）；网络操作不持有仓库锁的时间过长时，仍允许只读任务并发。

| 操作 | 命令 | 备注 |
|---|---|---|
| 暂存 | `git add -A -- <paths…>` | 一次传多路径，避免逐文件起进程 |
| 取消暂存 | 有 HEAD：`git restore --staged -- <paths…>`；无 HEAD：`git rm --cached -q -- <paths…>` | 空仓库特例 |
| 丢弃未暂存改动 | `git checkout -- <paths…>`；未跟踪文件走确认框后删除 | 仅针对未暂存分组；必须先确认 |
| 提交 / 修订 | `git commit -F - [--amend]`，提交信息走 stdin | 不走 `-m`，避免命令行长度与转义问题 |
| Fetch | `git fetch --all --prune` | 无远程时给可读提示 |
| Pull | `git pull --no-edit` | 无上游时提示先推送或设置上游 |
| Push | 有上游：`git push`；无上游：`git push -u <remote> <branch>` | 分离 HEAD 时禁用 |
| 检出 | 分支：`git switch <name>`；提交：`git switch --detach <hash>`；远程分支：`git switch <short>`（DWIM） | 失败（脏工作区/冲突）原样展示 git 原因 |
| 创建分支 | `git switch -c <name> [<start>]` | 名称本地预校验 + git 校验双保险 |
| 删除分支 | `git branch -d <name>`；已合并检查失败时再确认是否 `-D` | |
| 合并 / 变基 / 拣选 | `git merge --no-edit <ref>` / `git rebase <ref>` / `git cherry-pick <hash>` | 冲突归入 `ErrConflict` |
| 回退 | `git revert --no-edit <hash>` | |
| 重置 | `git reset --soft|--mixed|--hard <hash>` | `--hard` 必须确认并说明丢弃内容 |
| 标签 | `git tag <name> [<hash>]`；附注：`git tag -a <name> -m <msg>`；删除 `git tag -d <name>` | |
| Stash | `git stash push -u -m <msg>` / `apply` / `pop` / `drop`（后三者带 `stash@{n}`） | `drop` 确认 |
| 克隆 / 初始化 | `git clone <url> <dir>` / `git init <dir>`（在目标父目录执行，不经过仓库队列） | 克隆可取消 |

所有操作成功后统一 `refreshRev++`；失败不改变 `refreshRev`，但涉及工作区状态变化的失败（如合并冲突）仍需刷新以显示冲突文件。

### 5.5 差异获取规则

| 场景 | 旧侧 | 新侧 |
|---|---|---|
| 未暂存（`Y` 变更） | 暂存区 `:0:path`（冲突时依次尝试 `:2:`、`:0:`，都无则空） | 工作区文件 |
| 未跟踪 | 空 | 工作区文件 |
| 已暂存（`X` 变更） | `HEAD:origPath`（无 HEAD 则空） | 暂存区 `:0:path` |
| 提交详情 | `<parent1>:origPath`（根提交则空） | `<hash>:path` |

- 重命名条目（`R`/`C`）旧侧用 `origPath`、新侧用新路径，保证 diff 呈现“重命名 + 修改”而非“整文件新增”。
- 只读文本上限 2 MiB；检测到 NUL 字节或明显二进制扩展名时不进入 DiffView，展示“二进制文件不可预览”与文件大小。
- 超过上限的文本展示提示“文件过大，仅显示前 2 MiB”并对截断后的文本做 diff，同时明确标注已截断。
- 空文件与删除文件遵循 git diff 语义：空侧不显示行号。

## 6. 提交图布局算法

目标：把 `git log --topo-order` 给出的 DAG 映射成稳定的泳道（lane）图，每个提交只需记录本行的少量信息，绘制与布局都只与可见行相关。

**状态**：`lanes []string`，位置 `i` 的值是“该泳道正在等待的下一个提交哈希”，空串表示空闲槽位；同时记录每槽颜色序号。

**处理提交 `C`（哈希 H，父提交 P1..Pk，行号 r）**：

1. 在 `lanes` 中查找等于 H 的槽位；找到则为节点列 `col`，否则取第一个空槽（没有则追加到末尾），`col` 即新槽。
2. 记录本行 `In = lanes` 的副本（行顶各泳道状态）。
3. 把 `lanes[col]` 置为 `P1`（无父则置空）；`k>1` 的其余父提交：若已在某槽等待则复用该槽并记一条汇合边，否则占用一个空槽并记一条分叉边。
4. 记录本行 `Out = lanes` 的副本（行底各泳道状态），裁剪尾部连续空槽得到 `MaxLanes`（跨行取最大值用于列宽）。
5. 颜色按槽位取模调色板；空槽复用时获得新颜色，读者自然看到分支换色。

**行内绘制**（每行一个固定高度的自绘区域，回调内只读不可变数据）：

- 节点：圆点（普通提交实心，合并提交空心圆环），位于 `(col, 行中)`。
- 行顶到行底：对每个槽位 `i`，若 `In[i] != ""` 且 `In[i] != H` 且 `Out[i] == In[i]`，画竖直贯通线（穿过式泳道）；若 `In[i] == H`，画 `(i, 行顶) → (col, 行中)`（同列即直线，异列用三次贝塞尔曲线）。
- 节点到父提交：对每个父所在的 `Out[j]`，画 `(col, 行中) → (j, 行底)`。
- 右边距留白，最宽 `MaxLanes` 限制在 8 列（超出部分合并/截断绘制并在 tooltip 中提示，不改动真实拓扑）。

**复杂度**：每个提交 O(泳道数 + 父数)；总 O(N·L)，其中 L 为并发分支宽度（通常 < 10）。日志取数上限（默认一次 400 条、续载 +400）保证单次计算在毫秒级。

**边界**：八爪鱼合并（>2 父）、交叉合并、根提交、`--topo-order` 下父提交必在后出现；对异常输入（父提交缺失，如浅克隆边界）按“无父”处理，不崩溃。

## 7. 目录与模块规划

```text
lithe/
├── main.go                 # 入口：窗口、菜单、App 装配
├── app.go                  # App 模型：信号、刷新调度、写操作封装、文件监听
├── gitx.go                 # Git 执行器：run / runRead / 限额 / 环境 / 错误类型
├── gitstatus.go            # porcelain v2 -z 解析 + 变更分组
├── gitrefs.go              # 引用、上游、stash、当前分支
├── gitlog.go               # 日志解析 + 装饰徽标
├── gitgraph.go             # 泳道布局（纯函数，便于单测）
├── gitdiff.go              # 差异文本加载、二进制/大小判定
├── gitops.go               # 写操作（stage/commit/fetch/…）
├── ui_theme.go             # ant 主题装配：Apply/亮暗/紧凑密度、主题修订重建、Token 取值
├── ui_sidebar.go           # 侧栏（分组、折叠、行渲染、右键菜单）
├── ui_workcopy.go          # 工作区：文件列表、提交框、差异区
├── ui_history.go           # 历史：提交列表 + 提交图绘制 + 详情 + 差异区
├── ui_diff.go              # DiffView 包装：并排/统一切换、Loading/Errored、空态
├── ui_welcome.go           # 欢迎页：最近仓库、打开/克隆/初始化
├── ui_dialogs.go           # 克隆、分支、标签、合并选择、确认、错误详情
├── *_windows.go / *_other.go  # 子进程隐藏窗口等平台差异
└── docs/                   # 本文档目录
```

约定：**纯逻辑（解析、布局、命令构造）不依赖 `ui` 包**，可以用普通 Go 测试覆盖；`ui_*` 文件只做绑定与布局。通用控件一律来自 `mygo-antdesign/v2/ant`，只有提交图、差异视图与少量专用行布局直接接触 MyGo 基础元素。M1 早期可以按功能合并文件，但上述职责边界保持不变。

## 8. 测试策略

| 层级 | 方式 | 重点 |
|---|---|---|
| 解析与布局单测 | `go test ./...`，在 `t.TempDir()` 用真实 `git` 构造仓库并提交/重命名/冲突，再调用解析函数 | porcelain v2 特殊文件名（空格、中文、引号）、重命名、空仓库、分离 HEAD；泳道布局用黄金样例（合并、分叉、八爪鱼） |
| Git 服务集成测试 | 针对临时仓库执行写操作，再读状态断言 | 暂存/取消暂存（含空仓库）、提交/修订、分支检出/删除、stash、merge 冲突识别 |
| 视图测试 | `ui.NewTester(view, w, h)` 无窗口运行；检查 `Untracked()` 为空、关键文案/行数/帧成本 | 欢迎页、工作区空态与列表、历史列表与详情、对话框开关、错误展示 |
| 静态检查 | `go tool mygo vet .`、`CGO_ENABLED=0 go test ./...`、必要时 `-race` | 信号误读、元素误建、并发访问 |
| 真机验收 | `go tool mygo dev` 打开真实仓库；按性能文档清单抽查 | 滚动流畅度、大仓库行为、浅色/深色、高 DPI |

## 9. 安全与稳健性

- 不把用户输入拼进 shell；分支名、路径、提交信息一律作为参数或 stdin 传递。
- 确认对话框覆盖：丢弃改动、硬重置、删除分支（强制）、删除标签、删除 stash、强制推送。
- 错误对话框做输出脱敏：不显示环境变量与凭据；URL 中的用户信息（`https://user:token@…`）在展示前打码。
- 文件监听只用于“提示可以刷新”，不作为状态真相来源；监听不可用时退回手动刷新与窗口聚焦刷新。
- 崩溃时不留半写状态：所有写入都交给 `git` 原子机制（index.lock、对象写入后更新引用），本应用不直接改写 `.git` 下的文件。
