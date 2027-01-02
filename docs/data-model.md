# 数据模型

> 本文定义 Lithe 的共享数据类型、状态映射、排序规则与 key 约定；实现时类型放在 `git*.go` / `config.go` 等文件中，全部是纯数据（不依赖 `ui` 包），可独立单测。
> 最后更新：2026-12-30 · 状态：M1 实现模型（任务 10 的 Search/Git Flow/克隆类型与字段已同步）
>
> **2026-12-29 SourceTree parity 修订**：当前交互以
> [interactions.md](interactions.md) 的 SourceTree 3.4.30 规格为准。新增
> `HistoryQuery`/`SearchQuery`、`DiffPatch`/`DiffHunk`、请求类型和作者身份由
> [parity 计划](superpowers/plans/2026-12-29-sourcetree-parity.md)任务 2/3/4/5
> 定义；实现时类型放在 `model.go` 等纯数据文件中。`loadMeta` 不在每轮刷新偷加
> 作者身份进程（identity 是独立的异步读）。`LogModel` 同时保留旧 `Ref` 字段供
> 兼容显示，但新日志查询由 `HistoryQuery` 驱动，“所有分支 / 当前分支 / 选定
> 引用、显示远程、日期/祖先排序、作者过滤”的含义见交互规格 §5.1。

## 1. 约定

- **快照不可变**：`Meta`、`LogModel`、`CommitDetail`、`FileDiff` 一旦在后台 goroutine 构造完成就只读；界面替换整个值，不就地修改。
- **时间是 `time.Time`**：解析 `git` 输出的时间戳时保留时区（`%aI` / `%cI` 为 ISO 8601），只在展示层格式化。
- **哈希不截断**：`Hash` 保存 `git` 给出的完整对象名（40 位 SHA-1 或 64 位 SHA-256，不做长度假设）；短哈希一律取 `git` 的 `%h` / `%(objectname:short)`，不在应用里手动切前 7 位。
- **路径用 `/`**：git 输出中的路径原样保存（git 用 `/` 分隔）；只有访问工作区文件系统时才用 `filepath.FromSlash`。比较路径时不做大小写折叠（交给 git 判断），Windows 下同一路径的大小写差异按 git 的 `status` 输出为准。
- **不依赖 map 顺序**：所有展示列表在加载器返回前已按本文规则排序。

## 2. 仓库与会话标识

```go
type RepoInfo struct {
    Root      string // 工作区根目录绝对路径（git rev-parse --show-toplevel）
    GitDir    string // 当前 worktree 的绝对 git 目录（git rev-parse --absolute-git-dir；链接 worktree 下为 <主仓>/.git/worktrees/<name>）
    CommonDir string // 共享的绝对 git 公共目录（git rev-parse --git-common-dir；引用与对象实际位于此）
    Name      string // filepath.Base(Root)，顶栏展示与窗口标题用
}
```

- 字段都是绝对路径：`GitDir` 来自 `git rev-parse --absolute-git-dir`，`CommonDir` 来自 `git rev-parse --git-common-dir`（相对路径相对 `Root` 解析）。链接 worktree 的 `GitDir` 是 `<主仓>/.git/worktrees/<name>`，引用与对象实际位于 `CommonDir`；普通仓库/子模块下两者通常相同。监听同时覆盖 `GitDir` 根（HEAD/index/进行中标记）与 `CommonDir` 根层 + `CommonDir/refs`；进行中标记仍只查 `GitDir`。
- `repoGen int`：每次打开/切换仓库自增（App 级信号）。所有异步结果、监听事件与迟到回调都带 `repoGen`，不一致即丢弃。
- 仓库身份以 `Root` 为准（`filepath.Clean` 后比较）。同一仓库通过符号链接或 Windows 不同大小写打开，按 `Root` 字符串去重（M1 不做 realpath 归一）。

## 3. 工作区状态

```go
type Meta struct {
    Repo    RepoInfo
    Branch  BranchInfo
    Refs    []Ref
    Remotes []string // git remote 名称，按字节序排序
    Stashes []Stash
    Submodules []Submodule
    Changes []Change // 已按分组与路径排序
    Ops     OpsState // 进行中的合并/变基/拣选/回退
}

type BranchInfo struct {
    Name     string // 当前分支短名；分离 HEAD 时为空；空仓库为未出生分支名（见下）
    ShortOID string // HEAD 的 git 缩写：正常分支复用当前 ref 的 abbrev，分离 HEAD 回退 rev-parse --short HEAD；HasHead=false 时为空
    Detached bool
    OID      string // HEAD 提交完整哈希；HasHead=false 时为空
    HasHead  bool
    Upstream string // 上游短名（origin/main），无则为空
    Ahead    int
    Behind   int
}

type OpsState struct {
    Merge      bool // MERGE_HEAD 存在
    Rebase     bool // rebase-merge/ 或 rebase-apply/ 存在
    CherryPick bool // CHERRY_PICK_HEAD 存在
    Revert     bool // REVERT_HEAD 存在
}
```

`BranchInfo` 取值规则（对应 `git status --porcelain=v2 --branch` 的 `# branch.*` 头）：

| 场景 | Name | ShortOID | Detached | HasHead | OID |
|---|---|---|---|---|---|
| 普通分支 | 分支短名 | HEAD 缩写 | false | true | HEAD |
| 分离 HEAD | 空（顶栏显示 `detached @ <ShortOID>`） | HEAD 缩写 | true | true | HEAD |
| 空仓库（未出生分支） | `status` 的 `branch.head`（如 `main`） | 空 | false | false | 空 |
| 裸库 / 非仓库 | — | — | — | — | 打开时即以 `ErrNotRepo` 拒绝 |

- `Meta.Remotes` 由 `git remote` 逐行读取，按字节序升序排序；首次 Push 选择 `origin` 或唯一远程时以此为准。不能从 `refs/remotes/*` 推断远程配置：刚 `git remote add`、尚未 Fetch 时没有任何远程跟踪引用。`Refs` 仍只保存展示用的远程跟踪引用。

**Submodules（只读状态）**

```go
type SubmoduleState uint8

const (
    SubmoduleClean SubmoduleState = iota
    SubmoduleMismatch
    SubmoduleUninitialized
    SubmoduleConflict
)

type Submodule struct {
    Path   string
    Commit string // git submodule status 报告的 40/64 位 hex OID；冲突态的全零值是占位，不是真实提交
    State  SubmoduleState
}
```

- `Meta.Submodules` 只读顶层子模块。只有工作区根存在 `.gitmodules` 时才启动该流程；不存在用 `os.Stat` 早退返回空，sidebar 不显示“子模块”段。这两个命令在 `loadMeta` 原有四条并发只读读取完成后顺序执行：先 `git config -f .gitmodules --null --list` 解析已知的 `submodule.*.path`（NUL 分隔的 key/value 记录；`active`/`fetchRecurseSubmodules` 等无值布尔项与其它 key 忽略），再 `git submodule status --`（**不带 `--recursive`**，本步不展开嵌套子模块）；没有 update/init 等写操作。
- 行首状态映射：`' '`→`SubmoduleClean`（已同步）、`'+'`→`SubmoduleMismatch`（提交不一致）、`'-'`→`SubmoduleUninitialized`（未初始化）、`'U'`→`SubmoduleConflict`（合并冲突）。其后是 40/64 位 hex 的提交 OID、空格、路径。可选尾部 ` (describe)` 只用 `.gitmodules` 的已知路径消歧：整串精确等于已知路径，或已知路径后跟 ` (` 并以 `)` 结尾时才剥离；因此路径自身以 ` (copy)` 结尾也不会被误截断，未知路径、畸形行返回错误（`loadMeta` 失败，不静默漏项）。结果按 `Path` 字节序升序。
- `Commit` 保留完整 OID 供只读模型/后续详情使用；冲突态 `U` 行的全零 OID 是 Git 输出的占位，不是真实提交，不能当实际提交使用。当前 sidebar 只显示“路径 · 状态”，不显示 OID（避免窄侧栏换行）。
- sidebar 行 key 为 `sm:<Path>`，是只读信息行：不参与 History 引用/`sidebarPick`，点击不改变选中或引用，没有应用自定义的右键动作（作为文本仍可用默认的复制/全选）。引用过滤对子模块按 `Path` 做大小写不敏感子串匹配。

**Change 与分组**

```go
type ChangeGroup uint8

const (
    GroupUnstaged ChangeGroup = iota
    GroupStaged
)

type ChangeStatus byte // 展示用状态字母：'A' 'M' 'D' 'R' 'C' 'T' 'U' '?'

type Change struct {
    Group    ChangeGroup
    Status   ChangeStatus
    Path     string // 新路径（重命名后的路径；其余为原路径）
    OrigPath string // 仅 R/C 有值：旧路径
    X, Y     byte   // porcelain v2 原始 X/Y 码，'.' 表示无
    Conflict bool   // u 记录为 true
    Key      string // 列表项 key：staged 为 "s\x00<path>"，unstaged 为 "u\x00<path>"
}
```

**分组派生规则**（解析 `status --porcelain=v2 --branch -z` 后展开）：

| 记录 | 已暂存分组 | 未暂存分组 |
|---|---|---|
| `1 XY ... path` | `X != '.'`：Status 取 X，Path=path | `Y != '.'`：Status 取 Y，Path=path |
| `2 XY ... Xscore path\0origPath` | `X != '.'`：Status 取 X（通常 R/C），Path=新路径，OrigPath=旧路径 | `Y != '.'`：同左（Y 为 R/C 时） |
| `u XY ... path` | 不进入 | 进入：Status=`U`，Conflict=true，X/Y 保留原始组合 |
| `? path` | 不进入 | 进入：Status=`?`，X=Y=`?` |

- 同一路径可同时出现在两个分组（部分暂存），key 带分组维度不会冲突。
- 状态字母 → 中文标签 → 语义色（ant Token）：

| Status | 字母 | 中文标签 | Tone | ant Token |
|---|---|---|---|---|
| A | `A` | 新增 | 成功 | `Success` |
| M | `M` | 修改 | 警告 | `Warning` |
| D | `D` | 删除 | 错误 | `Error` |
| R | `R` | 重命名 | 信息 | `Info` |
| C | `C` | 复制 | 信息 | `Info` |
| T | `T` | 类型变更 | 警告 | `Warning` |
| U | `U` | 冲突 | 错误 | `Error` |
| ? | `?` | 未跟踪 | 成功 | `Success` |

> 颜色表示**状态本身**，不表示分组：已暂存分组里的删除同样是红色。分组由列表分组标题表达。

- 冲突子类（`u` 记录的 X/Y）在详情/悬停说明中的文案：

| XY | 文案 |
|---|---|
| `UU` | 双方都修改 |
| `AA` | 双方都新增 |
| `DD` | 双方都删除 |
| `AU` | 我方新增 |
| `UA` | 对方新增 |
| `DU` | 我方删除 |
| `UD` | 对方删除 |

- **组内排序**：`sort` 按 `Path` 的字节序升序；同路径不会同组重复。空分组不渲染。
- **徽标数**：Working Copy 徽标 = `len(staged) + len(unstaged)`（部分暂存文件计 2），与列表中可见行数一致。

## 4. 引用与贮藏

```go
type RefKind uint8

const (
    RefLocalBranch RefKind = iota
    RefRemoteBranch
    RefTag
)

type Ref struct {
    Kind          RefKind
    Name          string    // 展示短名：main / origin/main / v1.0.0
    FullName      string    // refs/heads/main / refs/remotes/origin/main / refs/tags/v1.0.0
    ShortOID      string    // %(objectname:short)
    Upstream      string    // 仅本地分支：上游短名
    Ahead, Behind int       // 仅本地分支：与上游的差距；无上游为 0
    Current       bool      // %(HEAD) == "*"
    CommitterDate time.Time // %(committerdate:unix)
}

type Stash struct {
    Index    int       // stash@{Index}
    Selector string    // "stash@{0}"
    Hash     string    // %H，完整哈希
    Message  string    // %gs（不含 "WIP on main: " 前缀，原样展示）
    Time     time.Time // %ci
}
```

- 远程符号引用（`refs/remotes/origin/HEAD`）不进入 `Refs`。
- 标签不区分轻量/附注（`for-each-ref` 取到的解引用提交为 `objectname` 指向的提交；展示只用名字与短哈希）。
- **排序**（加载器返回前完成）：
  - 本地分支：当前分支置顶，其余按 `Name` 字节序升序；
  - 远程分支：按 `Name` 字节序升序；
  - 标签：按 `Name` 字节序升序；
  - 贮藏：按 `Index` 升序（`stash@{0}` 最新在最前）。
- 远程名称（`Meta.Remotes`）：按字节序升序。
- Sidebar 每行 key：本地 `b:<FullName>`，远程 `r:<FullName>`，标签 `t:<FullName>`，贮藏 `st:<Selector>`，Workspace 行固定 `working` / `history` / `search`（显示顺序见交互规格 §3）。

## 5. 提交日志与提交图

```go
type DecorationKind uint8

const (
    DecHead DecorationKind = iota // "HEAD -> main" 里的 HEAD
    DecLocalBranch
    DecRemoteBranch
    DecTag
    DecOther // 其他（如 refs/stash 等；解析到但界面不画徽标）
)

type Decoration struct {
    Kind   DecorationKind
    Name   string // main / origin/main / v1.0.0
    Target string // "HEAD -> main" 时 Name="HEAD", Target="main"
    Current bool  // 该本地分支是当前分支（HEAD -> 它），用于高亮
}

type Commit struct {
    Hash        string // %H 完整
    ShortHash   string // %h（git 决定的缩写长度）
    Parents     []string
    AuthorName  string
    AuthorEmail string
    AuthorTime  time.Time // %aI
    CommitterName  string
    CommitterEmail string
    CommitTime  time.Time // %cI，列表时间列使用
    Subject     string    // %s
    Body        string    // %b（不含 Subject）
    Decorations []Decoration
    Paths       []string // 仅 Search 的已加载路径索引填充：当前提交变更路径（含重命名/复制的旧路径与新路径，去重）；普通 log 读取为 nil
}

type LaneSlot struct {
    Hash  string // 该泳道正在等待的提交；空串表示空闲
    Color uint8  // 0..7，调色板下标
}

type CommitRow struct {
    Commit
    Lane     int        // 节点所在泳道（真实列，可 ≥ 8；绘制时钳制，见架构 §6）
    In       []LaneSlot // 行顶各泳道状态（长度 = 本行实际用到的最大列 + 1）
    Out      []LaneSlot // 行底各泳道状态
    Edges    []GraphEdge // 本行需要画的非竖直连接（见下）
    IsMerge  bool        // len(Parents) > 1
    Overflow bool        // 真实 Lane 或任一 In/Out 非空列 ≥ GraphDisplayLanes（8）
}

type GraphEdge struct {
    FromCol int // 起点列（通常本行 Lane）
    ToCol   int // 终点列（父提交所在泳道或节点列）
    Kind    GraphEdgeKind
}

type GraphEdgeKind uint8

const (
    EdgeNodeIn   GraphEdgeKind = iota // 行顶 → 节点（In 中等于本提交哈希的泳道汇入节点）
    EdgeNodeOut                       // 节点 → 行底父泳道
)

type LogModel struct {
    RepoGen  int
    Ref      string // 兼容旧接口的日志源显示值；新查询以 Query 为准
    Query    HistoryQuery // 所有分支/当前分支/引用、显示远程、日期或祖先排序；Author 在已加载行上字面过滤
    Limit    int    // 本次请求的条数上限（400 的倍数）
    Commits  []CommitRow
    HasMore  bool // 返回条数 == Limit（可能还有更多，触底续载）
    MaxLanes int  // 实际用到的最大泳道数（不截断；绘制宽度取 min(MaxLanes, 8)）
}
```

- **日志读取格式**：`git log --date-order|--topo-order -n <limit> --decorate=full -z --format=%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%D%x00%s%x00%b <refs> --`；所有分支查询用 `--branches --tags [--remotes]`（显示远程分支开关控制），显式引用查询用该 ref，当前分支查询用 HEAD/当前分支。用 NUL 分字段，每条提交恰好 12 个字段，依次对应 Hash、ShortHash、Parents、AuthorName、AuthorEmail、AuthorTime、CommitterName、CommitterEmail、CommitTime、Decorations（`%D`）、Subject（`%s`）、Body（`%b`）。Subject/Body 原样放最后，不 Trim、不推导；提交消息中的 `\x1e`/`\x1f` 不是记录分隔符。按 NUL 切分并去掉末尾空分片后，长度须为 12 的倍数，异常显式报错。作者过滤是内存中的大小写不敏感字面过滤，不传给 Git regex。
- 网格布局常量：`RowHeight = 28 DIP`，`LaneWidth = 14 DIP`，`GraphDisplayLanes = 8`，泳道调色板 8 色，`Color = 槽位下标 % 8`。
- 调色板（`ui_theme.go` 集中定义；优先取 ant 主题 Token，取不到时用下列回退值；自绘代码不得另写色值）：

| 下标 | 色系 | 亮色 | 暗色 |
|---|---|---|---|
| 0 | 品牌蓝 | `#1677ff` | `#3c89e8` |
| 1 | 青 | `#13c2c2` | `#13c2c2` |
| 2 | 绿 | `#52c41a` | `#52c41a` |
| 3 | 金 | `#faad14` | `#faad14` |
| 4 | 紫 | `#722ed1` | `#9254de` |
| 5 | 品红 | `#eb2f96` | `#f759ab` |
| 6 | 火山橙 | `#fa541c` | `#ff7a45` |
| 7 | 极客蓝 | `#2f54eb` | `#597ef7` |

- 装饰解析（`%D`，命令带 `--decorate=full`）：按 `, ` 切分，每项去掉首尾空白。只按 `refs/...` 完整前缀判断类型，不能按名字里是否含 `/` 猜：
  - `HEAD -> refs/heads/<name>`：产出两条 `Decoration`——`{DecHead, "HEAD", Target:<name>, Current:true}` 与 `{DecLocalBranch, <name>, Target:"", Current:true}`；
  - `refs/heads/<name>`：`{DecLocalBranch, <name>, "", false}`（例如本地 `refs/heads/feature/x` 不能误判为远程）；
  - `refs/remotes/<name>`：`{DecRemoteBranch, <name>, "", false}`（如 `refs/remotes/origin/main` → `origin/main`）；
  - `tag: refs/tags/<name>` 或 `refs/tags/<name>`：`{DecTag, <name>, "", false}`；
  - 单独的 `HEAD`：`{DecHead, "HEAD", "", false}`；`refs/stash` 等未知引用：`{DecOther, <原字符串>, "", false}`，界面忽略 `DecOther` 徽标；
  - `refs/remotes/origin/HEAD -> refs/remotes/origin/main` 这类远程符号引用跳过，不产徽标。
- 布局算法与绘制细节见[架构设计 §6](architecture.md#6-提交图布局算法)。
- **续载**：`Limit += 400` 后以相同 `Ref` 重新取全量已加载范围并**从头完整重算布局**（不保留增量状态）；已有行的行号不变，列表按 key（`Hash`）保留选中与滚动位置。400 → 800 的重算在毫秒级，不构成性能风险。

### Search 查询类型

```go
type SearchField uint8

const (
    SearchMessage SearchField = iota
    SearchAuthor
    SearchHash
    SearchPath
)

type SearchQuery struct {
    Field      SearchField
    Text       string
    AllHistory bool
}

type SearchResult struct {
    RepoGen int
    Query   SearchQuery
    Commits []Commit
    HasMore bool
}
```

- 已加载范围搜索是纯内存的大小写不敏感字面子串匹配：Message 匹配 `Subject` + `Body`，Author 匹配 `AuthorName` + `AuthorEmail`，Hash 匹配完整/短哈希；Path 匹配 `Commit.Paths` 的每个变更路径。`Commit.Paths` 只由 Search 的路径索引懒加载（对当前已加载的提交集合执行一次 `git log --no-walk=unsorted --name-status -z -M -m --stdin`），返回的不可变日志行本身不变；普通 History 行该字段为 nil。改变 Search 的选中/查询不应改写 History 的过滤与选中状态。
- 全部历史搜索的消息、作者与路径由 `git log --all` 执行；消息/作者用 `--fixed-strings --grep/--author` 并 `-i`，哈希走 `rev-parse --verify <hash>^{commit}`。路径搜索仍先用 `cleanGitPaths` 生成纯字面路径，但只有这**一个请求**通过 `NoLiteralPathspec` 清除进程级 `GIT_LITERAL_PATHSPECS`，并在 git 参数末尾的路径前置 `:(literal,icase)`（原因与边界见架构 §5.1）。`SearchResult.Query` 与 `RepoGen` 用于丢弃/隐藏与当前已执行查询不匹配的旧结果；`HasMore` 表示本批达到 400 条上限。

### Git Flow 与克隆请求类型

```go
type GitFlowKind string

const (
    GitFlowFeature GitFlowKind = "feature"
    GitFlowRelease GitFlowKind = "release"
    GitFlowHotfix  GitFlowKind = "hotfix"
)

type GitFlowConfig struct {
    Master, Develop                            string
    FeaturePrefix, ReleasePrefix, HotfixPrefix string
    VersionTagPrefix                           string
    Initialized                                bool
}

type CloneRequest struct {
    URL       string
    ParentDir string
    DirName   string
}
```

- `GitFlowConfig` 对应六个标准本地 Git 配置键 `gitflow.branch.master`、`gitflow.branch.develop`、`gitflow.prefix.feature`、`gitflow.prefix.release`、`gitflow.prefix.hotfix`、`gitflow.prefix.versiontag`（从 `git config --local --list -z` 读取）。`gitFlowCleanConfig` 在构造输入/校验时 trim 各字段；`Initialized` 由 `Master`、`Develop` 是否都非空派生，不是独立配置键。它不属于 Lithe `Config`。`GitFlowKind` 表示三类流程。
- `CloneRequest.Destination()` 为 `filepath.Join(ParentDir, DirName)`。`URL`、`ParentDir`、`DirName` 是提交前纯字符串输入；文件系统存在性校验在后台克隆任务里做。相对本地 URL（`./`、`../`）在执行 `git clone` 前相对原始 `ParentDir` 解析为绝对路径，再在 `ParentDir` 下的 `.lithe-clone-*` 临时目录克隆，成功后才 rename 到目标；URL/SCP 形式和绝对路径保持原样。

## 6. 提交详情

```go
type SignatureStatus uint8

const (
    SignatureNone SignatureStatus = iota // N：无签名
    SignatureGood                       // G：有效签名
    SignatureBad                        // B：无效签名
    SignatureUntrusted                  // U：有效签名，但签名者未受信任
    SignatureCheckFailed                // E：无法检查签名（缺密钥/校验工具等）
    SignatureExpired                    // X：有效签名已过期
    SignatureKeyExpired                 // Y：有效签名，但签名者密钥已过期
    SignatureRevoked                    // R：有效签名，但签名者密钥已吊销
    SignatureUnknown                    // 其它 %G? 单字节码
    SignatureUnverified                 // 提交有签名头，但 Git 的 %G? 为 N
)

type CommitSignature struct {
    Status      SignatureStatus
    Signer      string // %GS
    Fingerprint string // %GF
}

type CommitDetail struct {
    Hash      string
    Files     []FileChange // 已按 Path 字节序排序
    IsMerge   bool         // 合并提交按第一父提交展示，界面标注“相对第一父提交”
    Signature CommitSignature
}

type FileChange struct {
    Status   ChangeStatus // A/M/D/R/C/T（不含 U/?）
    Path     string
    OrigPath string // 仅 R/C
}
```

- 解析 `git diff --name-status -z -M <parent1> <hash>`（根提交用 `git diff-tree --root --no-commit-id -r -z --name-status -M <hash>`）。`-z` 输出为 `状态\0路径\0`，R/C 为 `状态\0旧路径\0新路径\0`；状态字段可能带相似度后缀（如 `R100`），解析时取首字母、忽略数字。
- 合并提交不计算多父差异；根提交全部记为 A。
- 签名只随选中的提交详情读取：先用有界 `git cat-file commit <hash>`（输出上限 1 MiB）只看首个空行前的提交头，识别 `gpgsig ` 或 `gpgsig-sha256 `（正文中的相似行不算）；没有签名头即 `SignatureNone`。有签名头再执行 `git log -1 --no-patch --no-show-signature --no-decorate -z --format=%G?%x00%GS%x00%GF <hash> --`：3 个 NUL 字段（允许末尾空片），状态必须单字节，`N/G/B/U/E/X/Y/R` 依次映射 None/Good/Bad/Untrusted/CheckFailed/Expired/KeyExpired/Revoked，其它单字节映射 Unknown；Signer/Fingerprint 去首尾空白。记录字段数或状态字节数不符、提交头在限额内未结束都返回错误，不静默当作未签名。
- 有签名头但 Git `%G?` 为 `N` 时记 `SignatureUnverified`（典型是 SSH 签名提交未配置 `gpg.ssh.allowedSignersFile`，Git 会报配置错误并返回 N），界面不能误报“未签名”；`U` 则是有效签名但签名者未含在配置的信任名单中。签名结论取决于本机 Git 的验签配置/密钥，不缓存；`--no-show-signature` 同时加到历史日志查询，避免用户配置 `log.showSignature=true` 时额外的验签文字混入记录字段。

## 7. 差异

```go
type DiffSource uint8

const (
    DiffUnstaged  DiffSource = iota // 暂存区 ↔ 工作区（未跟踪：空 ↔ 工作区）
    DiffStaged                      // HEAD ↔ 暂存区
    DiffCommit                      // 第一父 ↔ 提交（根提交：空 ↔ 提交）
)

type DiffKind uint8

const (
    DiffText    DiffKind = iota
    DiffBinary          // 二进制，不进入 DiffView
    DiffTooLarge        // 任一单侧超过 2 MiB，按截断文本展示
    DiffSpecial         // 符号链接 / 子模块（mode 120000 / 160000）
    DiffMissing         // 工作区文件已被外部删除等，无法读取
)

type FileDiff struct {
    Key            string // 见下
    Kind           DiffKind
    Old, New       string // Kind 为 Text/TooLarge 时的文本；其余为空
    OldTruncated   bool
    NewTruncated   bool
    SizeOld        int64  // 原侧字节数（未知为 -1）
    SizeNew        int64
    Note           string // Special 时的说明，如 "符号链接 → ../x"、"子模块 160000（不预览）"
    LFSPointer     bool   // 任一文本侧被识别为 Git LFS pointer（仅 Text/Binary/TooLarge）
}
```

**SourceTree parity 的 hunk 数据**（计划任务 2/4）：`loadDiffPatch` 读取受
`--no-ext-diff --no-textconv --src-prefix=a/ --dst-prefix=b/ --unified=3` 保护的
文本 unified diff，`DiffPatch{Header, Hunks, Digest, UnsupportedNote}`；`Digest`
是原始 unified diff 的 SHA-256。每个 `DiffHunk{Header, Lines, Patch, Fingerprint}`
保留原文；`Fingerprint` 绑定整份原文的 Digest 与该 hunk 的 Patch（任何 hunk 或
文件头变化都会让旧指纹失效），UI 提交的是指纹而不是可变 index。`ApplyHunk` 在
写队列内重取当前 diff，指纹缺失/不唯一即失败。支持范围与暂不开放的重命名/复制
边界见交互规格 §4.2。

- **Key 构造**（不透明字符串，分隔符用 NUL，路径不可能包含 NUL）：
  - 未暂存/未跟踪：`"\x01" + path`
  - 已暂存：`"\x02" + path`
  - 提交：`"\x03" + hash + "\x00" + path`
- **缓存键**：差异文本缓存的键是 `{RepoGen, Rev, FileDiff.Key}`；`FileDiff.Key` 本身只是文件身份，不含 `rev`。刷新会重新读取（`Rev` 变、缓存不命中），但选中文件的身份不变。
- **上限与判定**：
  - 每侧读取上限 **2 MiB**；超过即 `DiffTooLarge`，只保留前 2 MiB 文本并置对应 `Truncated`。
  - 二进制判定：先看扩展名白名单（`png jpg jpeg gif bmp ico webp tiff psd pdf zip gz tgz bz2 xz 7z rar exe dll so dylib a o class jar war wasm mp3 mp4 m4a mov avi mkv woff woff2 ttf otf eot sqlite db`），命中且大小 **≥1024 字节**直接 `DiffBinary`（不读内容）；命中但 **<1024 字节**时先读取这一小段判 Git LFS pointer，pointer 命中则 `DiffText`+`LFSPointer=true`，否则仍 `DiffBinary`。未命中扩展名时读取文本，先判 LFS pointer，再按前 8000 字节是否含 NUL 判定二进制。
  - 超限且含混（大文件但不是二进制）：`DiffTooLarge`。
  - 工作区文件不存在或不可读（权限/被外部删除）：`DiffMissing`。
  - 符号链接/子模块：`DiffSpecial`，`Note` 给出 `readlink` 结果或模式说明；不做文本 diff。
  - **Git LFS 指针提示**：内容识别遵循 Git LFS pointer spec：文件必须 <1024 字节且为 UTF-8；允许 CRLF 和可选末尾 LF；第一行必须是
    `version https://git-lfs.github.com/spec/v1`（也接受旧 `https://hawser.github.com/spec/v1`）；其余行严格单空格 `key value`，`version` 之后的键按字节字典**严格升序**（因此 `oid` 必须在 `size` 前、`ext` 在两者前），可选 `ext-<一位数字>-<name>` 的 priority 必须唯一；`oid`/`size` 必须唯一，`oid` 为 `sha256:`+64 位小写十六进制，`size` 为可解析的非负十进制（`ext` value 同样为 `sha256:`+64 小写 hex）。格式不符、重复键/priority、乱序、未知键、文本伪头、NUL/非法 UTF-8、≥1024 字节都不算。每个 `diffSide` 记 `lfs`；组合后的 `Kind` 为 `DiffText`/`DiffBinary`/`DiffTooLarge` 时 `LFSPointer = 旧侧或新侧 lfs`；`DiffSpecial`/`DiffMissing` 不设（优先特殊/缺失说明）。
  - LFS pointer 检测只读已经取到的有界内容（小文件最多 1023B；二进制扩展名 ≥1024B 仍早退不读）；**不新增 LFS 专用 git 命令/调用**，不调用 git-lfs、不判断 `.gitattributes`、不下载内容；`<1024B` 的明显二进制扩展名会沿用既有 `cat-file blob` 读取（此前只取尺寸）。命中后 `LFSPointer` 随不可变 `FileDiff` 缓存/Async 传递，仍按对应 Kind 展示（文本 pointer 仍可显示文本 diff 与 hunk 操作）。
- 差异文本由 `ui/editor.DiffView` 做真正的行级比较；本模型只提供两侧文本与降级信息。

## 8. 错误

```go
type ErrorKind uint8

const (
    ErrGit          ErrorKind = iota // 其他 git 失败（兜底）
    ErrGitMissing   // 找不到 git 可执行文件
    ErrGitOld       // git 版本低于最低要求 2.30
    ErrNotRepo      // 目录不是 git 工作区 / 裸库
    ErrUnsafeRepo   // dubious ownership（safe.directory）
    ErrLocked       // index.lock 等锁文件被占用
    ErrConflict     // 操作产生了未合并路径
    ErrAuth         // 认证/凭据/SSH 失败
    ErrNetwork      // 解析/连接/传输失败
    ErrNonFastForward // 推被拒（需要先拉取）
    ErrDirtyOverwrite // 本地改动会被覆盖，git 拒绝切换/合并
    ErrBranchUnmerged // git branch -d 被拒：分支尚未合并
    ErrNothingToDo  // nothing to commit / no changes added
    ErrTimeout      // 超过单命令超时
    ErrCanceled     // 用户主动取消
)

type GitError struct {
    Kind     ErrorKind
    Op       string   // 操作标识，如 "status" "commit" "fetch"
    Args     []string
    ExitCode int      // 被取消/超时为 -1
    Stderr   string   // 脱敏后的诊断文本（通常为 stderr；冲突类操作可含 stdout），≤ 64 KiB
    LockPath string   // 可选：锁分类时提取的锁文件路径；无则空
    Version  string   // 可选：git --version 预检解析的版本（如 ErrGitOld）；无则空
    Timeout  time.Duration // 可选：ErrTimeout 实际使用的超时（g.run/clone 填入）；零值保留给旧错误/兼容文案
}
```

- `LockPath` 由锁分类从已匹配的 stderr 中一次性提取；`Version` 由 `git --version` 预检填写。两者只供展示与建议，UI 不再解析 stderr，也不得填入原始用户输入或环境变量。`Timeout` 让 `ErrTimeout` 的“操作超时（N 秒）”使用真实超时（克隆 600 s、普通网络 120 s）；`Timeout == 0` 的旧错误文案按操作回退（clone→600 s，其余网络→120 s）。

**分类规则**（按顺序匹配；分类在 `gitx` 执行器完成，UI 不解析 stderr）：

| Kind | 判定 | 界面处理 |
|---|---|---|
| `ErrCanceled` | `ctx.Err() == context.Canceled` | 不弹错误，仅结束忙碌态（用户自己取消的） |
| `ErrTimeout` | `ctx.Err() == context.DeadlineExceeded` | 错误 Modal，文案“操作超时（N 秒）”+ 下一步“检查网络或稍后重试” |
| `ErrGitMissing` | 预检执行 `git --version` 启动失败（`exec.ErrNotFound` 等） | 错误 Modal：`未找到 git 命令，请安装 Git 2.30 或更新版本，并确认其在 PATH 中`；不进入仓库 |
| `ErrGitOld` | `git --version` 输出的 `major.minor < 2.30` | 错误 Modal：`当前 git 版本为 X，Lithe 需要 2.30 或更新版本`；不进入仓库 |
| `ErrConflict` | 非零退出且操作属 merge/rebase/cherry-pick/revert 且刷新后 `Meta.Changes` 含冲突，或 stderr 含 `CONFLICT`；或冲突类操作 stderr 未命中更高优先级分类且 stdout 有明确 `CONFLICT (...)`/合并失败冲突标记（由 gitx 执行器识别） | 不弹 Modal；Message 提示“已产生冲突，请解决后继续或中止”；触发刷新 |
| `ErrNotRepo` | 打开仓库预检失败（非仓库、裸库） | 欢迎页/打开流程内联或 Message；不进错误 Modal |
| `ErrUnsafeRepo` | stderr 含 `detected dubious ownership` / `safe.directory` | 错误 Modal，附 `git config --global --add safe.directory <path>` 与复制按钮；**不自动改全局配置** |
| `ErrLocked` | stderr 含 `index.lock` / `Unable to create '...lock'` / `Another git process` | 错误 Modal，解释“另一个 git 进程正在操作此仓库”，附 `LockPath`；**不自动删锁** |
| `ErrAuth` | stderr 含 `Authentication failed` / `could not read Username` / `terminal prompts disabled` / `Permission denied (publickey)` / `Host key verification failed` / `access denied` | 错误 Modal，下一步“检查凭据助手或 SSH 密钥配置” |
| `ErrNetwork` | stderr 含 `Could not resolve host` / `Connection timed out` / `Connection refused` / `unable to access` / `Could not read from remote repository` / `SSL` / `TLS` / `The remote end hung up` | 错误 Modal，下一步“检查网络与远程地址” |
| `ErrNonFastForward` | stderr 含 `non-fast-forward` / `fetch first` / `Updates were rejected` / `failed to push some refs` | 错误 Modal：普通 next“先拉取（Pull）并检查远端更新后再推送；确认覆盖时可在推送对话框使用 `--force-with-lease`（需二次确认）”；在 `ErrNonFastForward` 分支内，`GitError.Stderr` 小写化后含 `stale info`（`--force-with-lease` 租约已过期）时，Summary“强制推送被拒绝：远端已更新，`--force-with-lease` 租约已过期”，next“先获取（Fetch）或拉取（Pull）远端最新状态，确认要覆盖的提交后再重新强制推送”（`stale info` 文本不单独决定 ErrorKind） |
| `ErrDirtyOverwrite` | stderr 含 `Your local changes to the following files would be overwritten` / `Please commit your changes or stash them` | 错误 Modal，下一步“先提交或贮藏改动” |
| `ErrBranchUnmerged` | `git branch -d` 非零退出且 stderr 含 `is not fully merged`（不区分大小写） | 不弹普通错误；弹出强制删除确认框（交互 §8.4），确认后执行 `git branch -D`，取消不做任何修改 |
| `ErrNothingToDo` | stderr 含 `nothing to commit` / `no changes added to commit` | 不弹 Modal，Message 提示“没有可提交的改动” |
| `ErrGit` | 其余非零退出（兜底） | 错误 Modal（可读说明取 stderr 首个 `fatal:` / `error:` 行） |

结构化 `status`/`log` 输出超过 16 MiB 归 `ErrGit`（不截断后继续解析）；诊断文本（stderr；冲突类操作可并入 stdout）统一截断到 64 KiB，截断提示计入上限且只在末尾出现一次。

**脱敏**（构造 `GitError` 前执行）：

- URL 中 userinfo：`scheme://user:token@host` → `scheme://***@host`。
- 行内出现 `Authorization:`、`password=`、`token=` 的值替换为 `***`（大小写不敏感）。
- 不采集、不展示环境变量。
- `Args` 原样保留（只含命令参数，不含环境）；错误 Modal 展示 `git <Args>` 时路径过长可截断中段。

## 9. 显示格式

| 项 | 规则 |
|---|---|
| 提交时间列 | 相对时间：`d < 60s` → `刚刚`；`d < 60m` → `N 分钟前`；`d < 24h` → `N 小时前`；`d < 30*24h` → `N 天前`；否则本地日期 `2006-01-02`。`d` 为 `now - CommitTime`，为负（时钟偏差）按 `刚刚` |
| 时间悬停 | 本地时间 `2006-01-02 15:04` |
| 提交哈希 | `ShortHash`（git 缩写），等宽字体；悬停/复制给完整 `Hash` |
| 字节数 | `1.2 KB / 3.4 MB`（1024 进制，一位小数，B 不带小数） |
| 文件大小提示 | 二进制/过大时显示大小，如 `图标.png · 2.4 MB` |

## 10. 信号与列表 key 约定

- 列表项 key 必须稳定且唯一：
  - 提交列表：`Hash`
  - 工作区文件列表：`Change.Key`（`s\x00path` / `u\x00path`）
  - 提交详情文件列表：`Path`
  - 侧栏：见 §4
  - 差异视图：`FileDiff.Key`
- 选中态信号存 key（字符串），不存下标；刷新后 key 仍存在则保持选中，不存在则清空（交互规则见[交互规格](interactions.md)）。
- 模型不含 UI 类型（`ui.Signal`、`ui.Element`）。

## 11. 配置模型

配置结构与默认值见[持久化设计](persistence.md)。模型层只暴露 `Config` 结构，字段与 JSON 同名（小驼峰）。
