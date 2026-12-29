# SourceTree 3.4.30 布局与交互对齐实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:executing-plans 逐任务实现此计划。
> 步骤使用复选框（`- [ ]`）语法跟踪进度。每个任务结束后按 `AGENTS.md` §3 走
> 自查 → 独立审核 → 修复复核 → 提交/push，不得只在末尾补审。

**目标：** 在当前 worktree 把旧 Lithe 界面返工为 SourceTree for Windows 3.4.30 的
布局与操作习惯，同时提前实现其主路径要求的 M2/M3 能力（Merge、Stash、Tag、
Reset/Rebase/Cherry-pick、hunk 级操作、多仓库页签），保留 ant 主题与中文。

**架构：** 继续复用既有可验证的 Git 读模型（`Meta`、`LogModel`、`CommitDetail`、
`FileDiff`）、`gitRunner` 的四槽并发与输出限额、`gitService` 的串行写队列、
`refreshScheduler` 和递归 watcher。新增纯数据/参数构造函数与 read/load 函数，
`app` 只通过异步 hook 读取并在主线程更新 UI。UI 重新按 SourceTree 的外壳/侧栏/
文件状态/History 分区组织，同时保留已有危险操作的确认机制。

**技术栈：** Go、MyGo v1.0.0-beta.14、mygo-antdesign v2、`ui/editor`、真实 git 临时
仓库集成测试、`ui.NewTester` 视图/交互测试。

**规格与依据：** `docs/interactions.md`（当前有效交互规格）、
`docs/sourcetree-parity.md`（现场观察）、`docs/data-model.md`、`docs/performance.md`。
旧 M1 计划只作为已实现基础的历史记录；与本文冲突处以本文为准，并同步改规格的测试。

**已固定约束：**
- UI 线程不执行 git、不阻塞；异步键含 `RepoGen`，旧仓库结果不串到新仓库。
- 写命令一律在 `gitService.writes.Do` 内校验和执行；网络命令可取消；本地命令不可取消。
- 只展示真实有实现的按钮/菜单项；禁用时给原因。危险动作（丢弃、硬重置、强制删除、
  强制推送）必须确认，且不能由无关 Escape 绕过。
- 不复制/提交 SourceTree 截图、品牌或用户邮箱；现场截图只作观察，文档记录布局事实。
- 性能、安全、输出限额规则沿用 `docs/performance.md` §3；不得以“UI 对齐”为由绕过。

---

## 任务 1：固化 SourceTree 基线、范围的交互规格

**文件：**
- 修改：`docs/sourcetree-parity.md`、`docs/interactions.md`、`docs/data-model.md`、
  `docs/architecture.md`、`docs/persistence.md`、`docs/performance.md`、`docs/product.md`（只改交叉引用/
  当前范围声明，不提前宣称代码已实现）
- 创建：`docs/superpowers/plans/2026-12-29-sourcetree-parity.md`（本文件）

- [x] **步骤 1：确认文档中的确定与未确定项**
  - `sourcetree-parity.md` 写明用户选 B、实际窗口观察（菜单栏/页签/工具栏/
    WORKSPACE/History/File Status/八个对话框）、尚未核对的菜单。
  - `interactions.md` 不再以旧 Lithe 布局为验收标准；读完并修改与
    `docs/data-model.md` 冲突的类型名（如旧 `LogModel.Ref` 单一来源）。
  - data-model 已声明 parity 新增类型/日志查询/hunk；architecture 的加载器 key、
    只读横幅/继续中止、写操作命令/取消/页签语义已指向当前规格；persistence 列
    `openRepos`/`historyShowRemote`/`historyOrder` 与 `cloneConfig` 深拷贝；
    performance 的交互链接不再指向已不存在的小节。其它历史 M1 描述由顶部 parity
    修订声明明确为历史；遇到真正矛盾在对应任务实现时同步改，不能拖到任务 11。
- [x] **步骤 2：提交并且尝试推送**

```powershell
git diff -- docs/sourcetree-parity.md docs/interactions.md docs/data-model.md docs/architecture.md docs/persistence.md docs/performance.md docs/product.md
git add docs/sourcetree-parity.md docs/interactions.md docs/data-model.md docs/architecture.md docs/persistence.md docs/performance.md docs/product.md docs/superpowers/plans/2026-12-29-sourcetree-parity.md
git commit -m "docs(parity): record Sourcetree 3.4.30 reference and revised interaction spec"
git push
```

预期：产生文档提交；若 push 网络失败保留本地提交并在最终记录说明。若成功，后续
的每个任务在独立审核关闭后再提交并 `git push`。

---

## 任务 2：扩展纯模型和配置

**文件：** 修改 `model.go`、`config.go`、`config_test.go`、`gitrefs.go`；
测试放 `model_test.go`（创建）。

**纯类型（精确放到 `model.go`）：**

```go
type AuthorIdentity struct {
	Name, Email string
}

type HistoryScope uint8

const (
	HistoryAllBranches HistoryScope = iota
	HistoryCurrentBranch
	HistoryRef
)

type HistoryOrder uint8

const (
	HistoryDateOrder HistoryOrder = iota
	HistoryAncestorOrder
)

type HistoryQuery struct {
	Scope      HistoryScope
	Ref        string
	ShowRemote bool
	Order      HistoryOrder
	Author     string
}

type DiffHunkLine struct {
	Kind byte // ' ', '+', '-', or '\\'
	Text string
}

type DiffHunk struct {
	Header      string // "@@ -a,b +c,d @@ ..."
	Lines       []DiffHunkLine
	Patch       string // Header and Lines verbatim, for git apply stdin
	Fingerprint string // binds the full patch digest and this hunk's Patch
}

type DiffPatch struct {
	Header           string
	Hunks            []DiffHunk
	UnsupportedNote  string // binary / untracked / too large; empty when actionable
}

type FetchOptions struct {
	AllRemotes bool
	Prune      bool
	Tags       bool
}

type PullRequest struct {
	Remote, RemoteBranch, LocalBranch string
	CommitMerge, IncludeMessages        bool
	NoFastForward, Rebase               bool
}

type PushBranchPlan struct {
	Local, RemoteBranch string
	Track, Force        bool
}

type PushRequest struct {
	Remote   string
	Branches []PushBranchPlan
	AllTags  bool
}

type MergeOptions struct {
	NoCommit, IncludeMessages, NoFastForward, Rebase bool
	RenameThreshold                                 int // 0 不传；否则 1–100 映射 -X find-renames=<n>%
}

type StashOptions struct {
	Message                                             string
	Paths                                               []string // 仅选中的文件；空表示 git 默认范围
	StagedOnly, KeepIndex, IncludeUntracked, AllStash   bool
}

type TagOptions struct {
	Name, Target, Message, PushRemote string
	Lightweight, ForceMove            bool
}

type HunkAction uint8

const (
	HunkStage HunkAction = iota
	HunkUnstage
	HunkDiscard
)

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

- [x] **步骤 1：先写 `model_test.go` 测试**
  验证 `HistoryQuery` 的默认零值为 AllBranches + DateOrder；`DiffHunkLine.Kind`
  保留原文；`TagOptions`/`PushRequest` 字段的行为由后续任务测试覆盖。测试至少：

```go
func TestHistoryQueryZeroDefaults(t *testing.T) {
	q := HistoryQuery{}
	if q.Scope != HistoryAllBranches || q.Order != HistoryDateOrder {
		t.Fatalf("zero query = %#v", q)
	}
}
```

- [x] **步骤 2：写配置测试并实现**
  `Config` 增加 `OpenRepos []string`、`HistoryShowRemote bool`、
  `HistoryOrder string`（`date`/`ancestor`）。`defaultConfig()` 应设
  `HistoryShowRemote=true`、`HistoryOrder="date"`。
  `normalizeConfig`：`OpenRepos` 去重、绝对化/清理（复用 recent 清理，最多 20）、
  只保留存在的目录另在打开路径做；`HistoryOrder` 非法回默认；
  `loadConfigAt` 用 `decodeConfigField` 解码新字段；旧配置缺字段保留默认值。
  注意 `decodeConfigField` 对 absent/null 的语义，不要破坏旧测试。
  **同时更新 `cloneConfig`**：它现在只复制 `RecentRepos`；必须同样复制
  `OpenRepos`，避免 `configSaver` 后台写入与主线程修改共享切片。加
  `TestCloneConfigCopiesOpenRepos`（修改 clone 后原切片不变）。
  测试：缺 fields 的旧 JSON 得到 `HistoryShowRemote=true, HistoryOrder=date`；
  新字段 round-trip、越界/未知 order 回落默认、OpenRepos 去重和 clone 拷贝。
- [x] **步骤 3：加载作者身份（带错误，不塞进每轮 loadMeta）**
  在 `gitrefs.go` 增加：

```go
func readAuthorIdentity(ctx context.Context, g *gitRunner, rr RepoInfo) (AuthorIdentity, error)
```

  运行 `git var GIT_AUTHOR_IDENT` 并解析 `Name <email> ...`。只有 Git 明确报
  “Author identity unknown / empty ident name”等可识别“未配置身份”时返回零值和
  一个可判定 sentinel/错误类型（调用方显示“未配置作者身份”）；超时/取消/解析
  与其它 Git 错误必须返回 error，由 UI 显示错误和重试，不能静默当成未配置。
  不要把它加入 `loadMeta` 的每轮 5–7 个 git 进程；开放仓库/身份需要刷新时单独
  请求（见任务 7 的 identity async hook）。测试：临时仓库 `git config
  user.name/email` 后 identity 正确；`GIT_CONFIG_NOSYSTEM` / 空 HOME 的临时
  repo 未配置时命中有界 sentinel；模拟 context 取消时返回 error。`Meta` 不必
  新增 identity 字段（UI 单独加载）。
- [x] **步骤 4：测试并提交**

```powershell
go test -run 'Test(Config|LoadMeta|AuthorIdentity)' -count=1 -timeout 4m .
go tool mygo vet .
git add model.go config.go config_test.go gitrefs.go model_test.go
git commit -m "feat(model): add Sourcetree parity query, hunk, and dialog request types"
git push
```

---

## 任务 3：History 查询与异步键

**文件：** `gitlog.go`、`gitlog_test.go`、`app.go`、`ui_history.go`、
`ui_history_test.go`、`ui_sidebar.go`、`ui_sidebar_test.go`。

**实现边界：**

```go
func buildHistoryArgs(q HistoryQuery, limit int) ([]string, error)
func loadHistory(ctx context.Context, g *gitRunner, rr RepoInfo,
	q HistoryQuery, limit, repoGen int) (LogModel, error)
```

- [x] **步骤 1：写参数单测（先失败）**
  `buildHistoryArgs` 纯函数，覆盖：
  - `HistoryAllBranches` + ShowRemote=true → `log --date-order -n 400 ... --branches --tags --remotes --`；
  - ShowRemote=false 不含 `--remotes`；
  - `HistoryCurrentBranch` 用当前分支名/HEAD，默认不额外加 `--all`；
  - `HistoryRef` 用 `q.Ref` 并拒绝空/前导 `-`；`HistoryAncestorOrder` 用
    `--topo-order`。作者过滤**不传给 `git --author`**（那是未转义 regex，且每次
    键入都起 git 进程）：`buildHistoryArgs` 不读 `q.Author`。
  断言首段含 `"--decorate=full", "-z", "--format="+logFormat` 与 `--` 终止。
- [x] **步骤 2：实现 `loadHistory`，保留 `loadLog` 兼容**
  `loadLog` 仅包装 `HistoryRef` 的旧调用路径供旧测试/基准使用；新 UI 只走
  `loadHistory`。`LogModel` 增加 `Query HistoryQuery`（或保留 `Ref` 同时填显示
  用的值），`LogModel` 成功时写入实际 query。
  解析仍用 `parseLog` + `layoutGraph`；`HasMore = len(commits) == limit`（按未过滤
  的返回数量）。作者过滤用新的纯函数
  `filterHistoryByAuthor(rows []CommitRow, author string) []CommitRow` 在已加载
  行上做大小写不敏感的字面匹配（AuthorName 或 AuthorEmail），不重排图谱也不改
  query key；因此 `historyAuthor` 的大小写/输入法组合不触发 git 重载。测试
  `author="[a.+"` 这样的 regex 特殊字符按字面处理，不得报 Git regex 错误。
- [x] **步骤 3：改 app 查询信号**
  `app` 增加 `historyAllBranches *ui.Signal[bool]`（默认 true）、
  `historyShowRemote *ui.Signal[bool]`、`historyOrder *ui.Signal[HistoryOrder]`、
  `historyAuthor *ui.Signal[string]`。`historyRef` 保留为显式引用选择；
  点击侧栏引用后将 `historyAllBranches=false` 并切到 History；从控件选
  “所有分支”则 `historyAllBranches=true`、`historyRef=""`；“当前分支”则
  `historyAllBranches=false`、`historyRef=""`。
  `logKey` 改为包含 `Query HistoryQuery` 和 `Rev, RepoGen, Limit`；
  **构造 key 时把 `Query.Author` 清零**（`keyQuery := q; keyQuery.Author=""`）；
  作者输入只存独立视图 signal、只过滤已加载行，不能改变 key 或触发 load。
  `newLogAsync`/hook 签名改为传 `HistoryQuery`（其中 Author 恒空）；所有返回写入
  只经主线程。`logKey` 的 comparable 字段必须全为可比较值（不要塞 slice）。
- [x] **步骤 4：视图与回落测试**
  更新 `ui_history_test.go`/`ui_sidebar_test.go`：
  `TestHistoryBranchSelectionShowsHistory` 保持；
  `TestHistoryQueryControlsDriveLoad` 断言改变 scope/order/showRemote 后新 hook
  调用 query 正确；`TestHistoryAuthorFilterDoesNotReloadGit` 断言键入作者过滤不
  改变 logKey（含 `Author=""` 归一化）、只过滤已加载行且不增加 load 调用；
  `TestHistoryDeletedRefFallsBackToAll` 让当前
  显式分支从 meta 消失后回到所有分支而不是空白。
  对 `loadHistory` 加真实 git 用例：两个分支有不同提交，AllBranches 两者都包含；
  CurrentBranch 只含当前可达；date/ancestor 参数不崩；过滤 helper 对作者名/邮箱
  与特殊字符有表驱动用例。
- [x] **步骤 5：运行并 commit**

```powershell
go test -run 'Test(BuildHistory|LoadHistory|HistoryQuery|History.*FallsBack|HistoryBranchSelection)' -count=1 -timeout 5m .
go tool mygo vet .
git add gitlog.go gitlog_test.go app.go ui_history.go ui_history_test.go ui_sidebar.go ui_sidebar_test.go
git commit -m "feat(history): add Sourcetree all-branch history query and controls"
git push
```

---

## 任务 4：逐 hunk 的差异读取、暂存、取消暂存和丢弃

**文件：** 新 `githunk.go`、`githunk_test.go`；修改 `gitdiff.go`（复用），
`app.go`（async hook）、`gitops.go`（`ApplyHunk`）。

**纯解析函数：**

```go
func loadDiffPatch(ctx context.Context, g *gitRunner, rr RepoInfo,
	req DiffRequest) (DiffPatch, error)
func parseDiffPatch(raw []byte) (DiffPatch, error)
func hunkPatchByFingerprint(doc DiffPatch, fingerprint string) ([]byte, error)
func hunkFingerprintFor(docDigest, patch string) string
```

实现把原始 patch 放在 `DiffPatch.Header` 与各 `DiffHunk.Patch` 中，不额外
返回一整份原始字节，保持公共签名最小。

- [x] **步骤 1：先写真实补丁解析测试**
  用一段含两个 hunk、`\ No newline at end of file`、空上下文行和中文文件名的
  unified diff 文本，断言：Header 含 `diff --git`/`---`/`+++`；每个 hunk 的
  `Header` 是 `@@ … @@` 行；`Lines` 逐字保留首字符；`Patch` 可再加 Header 拼回
  原 patch；非法 hunk 返回 error 而非 panic。`DiffPatch.Digest` 是原始 diff 的
  SHA-256；每个 `Fingerprint` 是 `Digest + NUL + hunk.Patch` 的 SHA-256 hex。
  **任何 hunk/文件头变化都会让旧指纹全部失效**（同 doc 内不能出现同指纹的多个
  hunk；若出现，解析报错而不是任选）。
  二进制无 `@@` 且含 `Binary files` → `UnsupportedNote` 非空；untracked 请求
  不尝试 hunk。
- [x] **步骤 2：实现 `loadDiffPatch`（只文本，有界）**
  - 统一用现有 diff 安全参数并补全：`git diff --no-color --no-ext-diff
    --no-textconv --src-prefix=a/ --dst-prefix=b/ --unified=3 [--cached] -- <path(s)>`。
    `--no-textconv` 与禁外部程序是硬规则；固定 a/b prefix 防止用户配置改变补丁
    头导致 git apply 失败。**负测夹具必须真的激活 textconv**：临时仓库写
    `.gitattributes` 将目标文件标为 `diff=lithetest`，并设置
    `git config diff.lithetest.textconv "<会创建 sentinel 的命令>"`（不是无效的
    `diff.textconv`）；断言 sentinel 不存在且输出为未转义原文、补丁可应用。
  - **允许已跟踪文本的 M/D/A**（删除文件的删除块可暂存/丢弃；新增文件只在
    DiffStaged 时可有 hunk）；DiffCommit/untracked 返回 `UnsupportedNote`（UI 走
    只读旧 DiffView）。重命名/复制的 hunk 操作只有当集成测试证明补丁应用安全后
    才显示动作；否则 `UnsupportedNote` 且 UI 说明只能整文件操作。不得默默缺功能。
    `cleanGitPaths` + `repo.Root` 校验，`readAllowTruncated(maxDiffBytes)` 并
    处理截断：截断时 `UnsupportedNote` 说明不能做 hunk 操作。
  - 解析只依赖 patch 文本，不再重新计算 old/new；与 `loadFileDiff` 的 2 MiB
    安全限制一致。任何 hunk 解析失败都返回错误。
- [x] **步骤 3：`gitService.ApplyHunk` 在写队列内重取并应用**

```go
func (s *gitService) ApplyHunk(ctx context.Context, rr RepoInfo,
	req DiffRequest, fingerprint string, action HunkAction) error
```

  规则：HunkStage 仅 DiffUnstaged、执行 `git apply --cached`；HunkUnstage 仅
  DiffStaged、执行 `git apply --cached --reverse`；HunkDiscard 仅 DiffUnstaged、
  执行 `git apply --reverse`（不加 `--cached`）。调用前在队列内重新
  `loadDiffPatch`，**用 `hunkFingerprintFor(doc.Digest, h.Patch)` 精确查找**用户在界面上看到的那一块：
  对当前 doc 的每个 hunk 重算指纹，必须恰好一个匹配才取它，并以该当前补丁构造
  patch；不按 index 取块。若找不到/不唯一，返回可读 `GitError`（不应用 stale
  patch），UI 刷新后让用户重新选择。`hunkPatchByFingerprint` = Header + 匹配
  当前 hunk 原文并确保结束 `\n`；stdin 传给 `localWrite`。丢弃的工作区变更只能
  用 `HunkDiscard`，由对话框确认后调用；对已更改/同索引换块必须实际失败。
- [x] **步骤 4：真实 git 集成测试**
  `TestHunkStageDiscardAndUnstage`：临时仓库有一个已跟踪文件、两个分离改动
  hunk；`HunkStage` 后 `git diff --cached` 仅含该 hunk、工作区仍含另一个；
  `HunkUnstage` 恢复该 hunk 到未暂存；`HunkDiscard` 只撤销目标 hunk 的工作区
  改动。`TestApplyHunkRejectsStaleFingerprint` 覆盖两种 stale：改文件后旧指纹
  不存在；**在原目标之前新增一个 hunk 使 index 仍指向另一块**时，用旧指纹必须
  失败且文件不变（再应用新指纹也成功）。`TestHunkDeletedFile` 覆盖已跟踪文本
  删除的 stage/discard（或按该真实结果明确禁止并更新规格，不可两头不一致）。
  重命名/复制的实际补丁行为也写一条真实测试决定是否开放按钮。
  `TestLoadDiffPatchUntrackedHasNoHunkActions` 覆盖整文件暂存替代路径；
  `TestDiffPatchDisablesTextconv` 覆盖 `--no-textconv`。
- [x] **步骤 5：app async hook 与测试**
  `appHooks` 增 `loadDiffPatch`（默认 `loadDiffPatch`），键包含 RepoGen/Rev/
  Request；`ui_diff.go` 新 hunk 数据异步只在 diff pane 内创建。不改变
  `loadFileDiff` 的既有 2 MiB 缓存语义。视图测试用 fake hook 断言 hunk 按钮调用
  了正确的 action/fingerprint（不是 index）且 `Untracked()`/`StaticEffects()` 为空。
- [x] **步骤 6：运行并提交**

```powershell
go test -run 'Test(Hunk|LoadDiffPatch|ApplyHunk|DiffPatch)' -count=1 -timeout 6m .
go tool mygo vet .
git add githunk.go githunk_test.go gitdiff.go gitops.go app.go ui_diff.go
git commit -m "feat(diff): add hunk-level stage, unstage, and discard"
git push
```

---

## 任务 5：补齐 SourceTree 写操作服务

**文件：** `gitops.go`（新增方法，保留旧签名供测试）、`gitops_test.go`、
`gitx.go`/`gitx_test.go`（缓存 Git 版本用于 stash staged 门控）、
`model.go`（必要时类型调整）。每个方法都是写队列内 `g.localWrite` 或
`g.networkWrite`，参数数组带 `--` 校验，超时与输出限额不降。

- [x] **步骤 1：拉取/推送/获取**
  新增：
  ```go
  func (s *gitService) FetchWithOptions(ctx context.Context, rr RepoInfo, o FetchOptions) error
  func (s *gitService) PullWithOptions(ctx context.Context, rr RepoInfo, req PullRequest) error
  func (s *gitService) PushWithOptions(ctx context.Context, rr RepoInfo, req PushRequest) error
  func (s *gitService) RemoteURLs(ctx context.Context, rr RepoInfo) (map[string]string, error)
  func pullArgs(req PullRequest) ([]string, error)
  ```
  - Fetch: AllRemotes/Prune/Tags 映射 `--all`、`--prune`、`--tags`；全 false
    时执行普通 fetch（至少一个参数语义要有实际命令）。
  - Pull: `pullArgs` 先校验再构造参数数组；remote/远端分支非空、不以 `-` 开头，
    本地分支用 `branchNameError` 校验。`Rebase=true` 时不得同时
    `NoFastForward=true` 或 `IncludeMessages=true` 或 `CommitMerge=false`，否则
    `pullArgs` 返回带明确中文原因的错误，UI 也禁用冲突项并显示原因。
    `git pull --no-edit`（Rebase 时仍可用 `--no-edit`；`git pull --rebase`）
    `[--no-commit]` `[--log]` `[--no-ff]` `[--rebase]` remote remoteBranch。
    `LocalBranch` 若为空按当前；若与当前分支不同，先在队列中 switch 该分支，
    失败即停。`CommitMerge=false` → `--no-commit`；`IncludeMessages=true` →
    `--log`；`NoFastForward` → `--no-ff`；`Rebase` → `--rebase`。
    测试表驱动所有合法组合的 `pullArgs` 和每个互斥组合的 error（含把
    `--no-ff` 与 `--rebase` 同时拼出的回归）。
  - Push: 每个 `Branches` 行执行一次 `git push`，可带 `-u`（Track）、
    `--force-with-lease`（Force，不接受裸 `--force`）；映射
    `remote local:remoteBranch`；空选择返回可读错误；`AllTags` 时再 `push
    remote --tags`。一次请求内所有 push 都在同一个写队列令牌中顺序执行，部分
    失败返回错误但保留已成功状态供刷新。Remote 非空且不含 `-`。
  - RemoteURLs：`git remote -v` 的 fetch line 解析为 map；**对外返回展示用 URL
    必须先经 `redactSecrets`**（`https://user:token@host/x` → `https://***@host/x`），
    不能让带凭据 URL 进入对话框或 Tooltip。无 URL 时给空。加
    `TestRemoteURLsRedactCredentials`。
- [x] **步骤 2：分支更多动作**
  ```go
  func (s *gitService) CreateBranchEx(ctx context.Context, rr RepoInfo,
      name, start string, checkout bool) error
  func (s *gitService) DeleteRemoteBranch(ctx context.Context, rr RepoInfo,
      remote, branch string) error
  ```
  `CreateBranchEx`：`git branch -- name [start]`，checkout 时 `git switch -c name [start]`（一个命令即原子）；删除本地沿用 `DeleteBranch(force)`；
  删除远程用 `git push --delete remote branch`（networkWrite），并校验 remote/branch。
- [x] **步骤 3：Merge/Rebase/Cherry-pick/Revert/Reset**
  ```go
  func (s *gitService) Merge(ctx context.Context, rr RepoInfo, rev string, o MergeOptions) error
  func (s *gitService) Rebase(ctx context.Context, rr RepoInfo, onto string) error
  func (s *gitService) CherryPick(ctx context.Context, rr RepoInfo, rev string) error
  func (s *gitService) Revert(ctx context.Context, rr RepoInfo, rev string) error
  func (s *gitService) Reset(ctx context.Context, rr RepoInfo, rev, mode string) error
  func (s *gitService) AbortOp(ctx context.Context, rr RepoInfo, op string) error
  func (s *gitService) ContinueOp(ctx context.Context, rr RepoInfo, op string) error
  func (s *gitService) SkipOp(ctx context.Context, rr RepoInfo, op string) error
  func mergeArgs(rev string, o MergeOptions) ([]string, error)
  ```
  - Merge: `mergeArgs` 先校验 rev 非空且不以 `-` 开头。`Rebase=true` 时仅允许
    纯 rebase（`NoCommit/IncludeMessages/NoFastForward/RenameThreshold` 必须全为
    零/false，否则 error）；服务调用 `Rebase`（同一队列内一次）。普通 merge：
    `git merge --no-edit`（仅 `NoCommit=false` 时；`NoCommit=true` → `--no-commit`）
    `[--log]` `[--no-ff]` `-X find-renames=<n>%` `<rev>`；`IncludeMessages=true`
    与 `NoCommit=true` 互斥（error）。阈值 0 不传，非 0 必须 1–100 否则 error；
    不允许使用 `-M` 当合并策略参数。冲突按 Git 退出错误返回，状态由 detectOps
    读取；测试断言最终参数的精确数组和非法组合 error。
  - Rebase: 当前分支到 rev：`git rebase rev`；冲突保留进行中状态。
    Cherry-pick `git cherry-pick rev`；Revert
    `git revert --no-edit rev`（保留冲突错误）。
  - Reset: mode 仅允许 `soft|mixed|hard`，对应 `git reset --<mode> <rev>`；
    hard 的确认只在 UI 层，服务层强制 mode 枚举。
  - Abort/Continue/Skip: 仅 merge/rebase/cherry-pick/revert 的已知映射：
    `merge --abort|--continue`、`rebase --abort|--continue|--skip`、
    `cherry-pick --abort|--continue|--skip`、`revert --abort|--continue|--skip`；
    未知 op 拒绝。复用 `gitx.go` 已设置的 `GIT_EDITOR=true`，不再自造环境变量；
    `--continue`/`--skip` 可因仍有冲突失败，按普通 `GitError` 给用户解释。
    菜单/横幅只在 `Meta.Ops` 指示对应操作时显示可用项；无冲突可走恢复命令，
    冲突仍在时继续命令由 Git 拒绝而不是 UI 猜状态。
    `SkipOp` 只允许 rebase/cherry-pick/revert（merge 没有 skip），其余 op 拒绝。
- [x] **步骤 4：Stash 与 Tag**
  ```go
  func (s *gitService) StashPush(ctx context.Context, rr RepoInfo, o StashOptions) error
  func (s *gitService) StashApply(ctx context.Context, rr RepoInfo, selector string, pop bool) error
  func (s *gitService) StashDrop(ctx context.Context, rr RepoInfo, selector string) error
  func (s *gitService) CreateTag(ctx context.Context, rr RepoInfo, o TagOptions) error
  func (s *gitService) DeleteTag(ctx context.Context, rr RepoInfo, name string) error
  func (s *gitService) DeleteTagRemote(ctx context.Context, rr RepoInfo, remote, name string) error
  func stashArgs(o StashOptions, stagedSupported bool) ([]string, error)
  ```
  - Stash options 的确定参数表：

    | 字段 | git 参数 | 约束 |
    |---|---|---|
    | `IncludeUntracked` | `--include-untracked` | 与 `AllStash`/`StagedOnly`/`KeepIndex` 互斥 |
    | `AllStash`（“所有”） | `--all` | 与 `IncludeUntracked`/`StagedOnly`/`KeepIndex`/`Paths` 互斥；包括 ignored |
    | `StagedOnly`（未选文件时的“已暂存文件”） | `--staged` | 仅当 `Paths` 为空且 Git ≥2.35；与 `KeepIndex`/`AllStash`/`IncludeUntracked` 互斥 |
    | `Paths` 非空（“选中的文件”） | `-- <cleanGitPaths(...)>`，**绝不加 `--staged`** | 与 `StagedOnly`/`AllStash` 互斥；选中未暂存内容必须藏所选内容 |
    | `KeepIndex`（“保留暂存的更改”） | `--keep-index` | 与 `StagedOnly`/`AllStash` 互斥 |
    | `Message` 非空 | `-m <msg>` | 空不传，使用 Git 默认 stash 消息 |

    `stashArgs` 返回 `stash push ...`（不含 `git` 自身）；任一互斥组合返回可读
    error，UI 也有相同 disabled 原因和纯函数测试。
    **Git 版本门控**：`git stash push --staged` 是 Git 2.35 新增，而 Lithe 仍
    声明支持 2.30。扩 `gitRunner` 缓存 `versionMajor/versionMinor`（在现有
    `ensureGit` 成功解析时受锁写入，新增 `supportsStashStaged()` 受锁读，≥2.35
    才 true）；`stashArgs(o,true/false)` 在 `StagedOnly && !supported` 时返回
    error，UI 在旧 Git 上禁用“已暂存文件”并加 Tooltip 说明升级，**不得**发一个
    必失败的参数。保留现有 2.30 最低支持版本及其测试；加
    `TestStashStagedRequires235`（2.34 禁用/拒绝、2.35 允许）和 2.35+真实
    `--staged` stash 用例。`Paths`（选中的文件）模式不依赖 2.35。
    无变更由调用方先按 meta 预检，
    服务层让 Git 错误透传。selector 必须以 `stash@{n}` 形态校验，避免选项注入；
    `StashApply(pop)` 对应 `stash apply/pop`；`StashDrop` 对应 `stash drop`。
    测试：每个选项和组合的 args 精确值；`StagedOnly+Paths`、
    `StagedOnly+KeepIndex`、`AllStash+Paths` 被拒绝；真实 git 做 `--staged`
    （supported=true）、`--keep-index`、`-u`、`--all`、带 paths 的 selected-files
    stash（selected 未暂存内容确实被藏）并断言 stash 内容和残留工作区。
    实现陷阱：`gitRunner` 默认的 `GIT_LITERAL_PATHSPECS=1` 会让不带 pathspec 的
    `stash push --include-untracked/--all` 留下未跟踪项，`--keep-index` 的无
    pathspec 形式会报 pathspec 错误并留下错误状态；请求级
    `gitRequest.NoLiteralPathspec` 仅对“无 Paths 的这类 stash”清除该变量
    （含 `--keep-index`，已实测），任何用户 Paths 仍走 literal；写测试证明 `-u`
    真把 new.txt 收入 stash 且工作区清了、`--keep-index` 保留 index 并 stash
    其余改动，architecture §5.1 记录例外。
  - Tag: 轻量 `git tag name target`；附注 `git tag -a -m msg name target`；
    ForceMove 用 `-f`；target 默认 HEAD；名字校验复用分支名基础规则并拒绝空白/
    前导 `-`。PushRemote 非空则成功后 `git push remote refs/tags/name`（单独
    报告）。删除本地 `git tag -d name`；远端用 `git push remote --delete
    refs/tags/name`。
- [x] **步骤 4b：Stash 只读详情**
  增加纯数据与 loader：
  ```go
  type StashDetail struct {
      Stash Stash
      Files []FileChange
      Base  string // stash 第一父提交，用于 DiffRequest.ParentHash
  }
  func loadStashDetail(ctx context.Context, g *gitRunner, rr RepoInfo,
      stash Stash) (StashDetail, error)
  ```
  - 用 `git stash show --name-status -z -M <selector>`（若该库不支持 -z，用
    `git diff --name-status -z -M <base> <stash.Hash>` 且 base 用
    `git rev-parse <selector>^`）；只读，不加写队列。`CommitDetail` 的
    `DiffCommit` + `Hash=stash.Hash` + `ParentHash=detail.Base` 复用既有文本 diff
    加载；未跟踪的额外父提交若无法安全展示，UI 须标明只读文件范围而不是丢文件。
  - 测试：stash 两个 tracked 改动后 `loadStashDetail` 的 Files/Base 正确且
    `loadFileDiff` 对该 request 返回改动文本；无 stash/非法 selector 报可读错。
    不可把 stash 当成普通提交 source 混用（DiffSource 保持三值）。
- [x] **步骤 5：真实 git 集成测试**
  每个方法至少一条成功路径和一条失败/拒绝路径：`PullWithOptions`/`PushWithOptions`
  用本地 bare remote；Merge/Rebase/CherryPick/Revert/Reset 在临时仓库分支上做
  前后 commit 断言；Stash pop/apply/drop 及带未跟踪；Tag 轻量/附注/删除/远端
  删除；分支 checked-out 创建及远程删除。冲突后 `detectOps` 应检测状态；
  abort 恢复。不要使用用户仓库。
- [x] **步骤 6：运行、vet、commit**

```powershell
go test -run 'Test(GitService|FetchWith|PullWith|PushWith|CreateBranchEx|Merge|Rebase|CherryPick|Revert|Reset|Stash|Tag|RemoteURL)' -count=1 -timeout 10m .
go tool mygo vet .
git add gitops.go gitops_test.go gitx.go gitx_test.go model.go
git commit -m "feat(git): add parity operations for pull, push, merge, stash, tag, reset"
git push
```

---

## 任务 6：外壳、菜单、多仓库页签与 WORKSPACE 侧栏

**文件：** `ui_shell.go`、`ui_sidebar.go`、`ui_sidebar_test.go`、
`ui_shell_test.go`、`app.go`（tabs/session）、`ui_welcome.go`、
`config.go`/`config_test.go`、`ui_dialogs.go`（快捷键），新 `ui_tabs.go`、
`ui_tabs_test.go`（或同等职责拆分）。

- [x] **步骤 1：先写外壳/页签/导航测试**
  `TestSourceTreeShellOrder`：组装根 view 后 `Texts()` 顺序含文件/编辑/查看/
  仓库/操作/工具/帮助，工具栏可见 提交/拉取/推送/获取/分支/合并/贮藏/丢弃/标签
  与右侧五项；不再出现旧 `"Lithe"` 顶栏标题或 `"工作区"` 旧标签作为主按钮。
  `TestWorkspaceNavigationOrder`：侧栏 WORKSPACE 下顺序 文件状态、History、
  Search（含 Ctrl+1/2/3 的可读提示），引用分组顺序 分支、标签、远程、贮藏；
  不把 历史 放在 工作区 前。`TestRemoteSidebarGroupsByRemote` 断言本地/远程
  引用和 remote 组层级正确；`TestSidebarFilter` 对名称搜索只影响引用树。
  `TestRepoTabOpenSwitchClose`：open A/B 后两页签；再次 open A 不新增；选中切回
  A 调用相应 load；close 活跃 tab 选相邻/最后空白；close 中停止 watcher。
  `TestRepoTabSwitchDoesNotCancelWrite`：在 A 启动一个等待 ctx 的写后切到 B；
  断言写 ctx **没有**被取消、busy 仍为真、B 可从真实状态读但不显示 A 的结果；
  完成后当前页不展示 A 的 `onSuccess`/不串台，A 标记待刷新，切回 A 立即刷新且
  清掉旧的提交草稿。写进行中关闭 A 被禁用并给原因；写结束后可关闭。
  再加 `TestRepoTabAToBToAWhileWriteInFlight`：A 发起写→切 B→在写完成前切回 A
  （新激活 token）→写完成。断言用**当前 A 的 repoGen** 调 `scheduler.Immediate`
  （不是已被切换作废的 ownerGen）、数据确实刷新；旧 token 的 onSuccess 不执行，
  因而不会清掉用户在 A 新输入的提交草稿。
  `TestShortcutsCtrlViews`: 通过现有 `ui.Shortcut(ui.Cmd,...)` 行为/键事件测试
  Ctrl+1→文件状态、Ctrl+2→History、Ctrl+3→Search（无仓库时无效果），
  F5/Ctrl+R 刷新；提交框 Ctrl+Enter 同提交按钮可用性（禁用时不触发）。
  `TestOpenReposConfigRoundTrip`：新配置字段原子保存/读取，旧配置兼容。
  `TestSourceTreeToolbarAvailabilities`：空仓库/分离 HEAD/busy/无 remote 时各
  按钮与 Tooltip 原因符合 `docs/interactions.md` §2.4；busy 只禁用写操作。
- [x] **步骤 2：实现页签模型**
  `app` 增加 `openRepos *ui.Signal[[]string]`、`activeRepo *ui.Signal[string]`
  （或同等 `repoTab` 结构），每次 `acceptRepo` 成功后登记/去重并激活；
  `openRepo(path)` 若已在 openRepos 中则直接切换，不重复 git 工作。
  `closeRepo(path)` 停止 watcher 并选择相邻（关闭正在写入的页签：写进行中
  禁用并给原因，不取消后台写也不移除页签；完成刷新后再允许关闭）。
  `openRepos` / 每个 tab 的轻量 UI 状态（sidebarPick、historyRef、选择、草稿）
  切换前保存于 controller 的内存 map，切回恢复；不要跨仓库混用 Meta。
  启动时恢复 `OpenRepos` 中仍可打开的路径：先验证一个再激活，失败跳过并提示；
  不因为一个失效仓库阻塞其他页签。写 `config.OpenRepos` 时沿用 `saveConfig`。
  页签 UI：菜单栏→页签行→工具栏；当前页签 selected 状态、title/tooltip、关闭
  菜单/按钮、`+` 调 `chooseAndOpen`、`▾` 最近仓库列表，左右箭头在溢出时滚动。
  **写任务生命周期（owner 用稳定 tab 身份，不只用 repoGen）**：`runWrite` 不再拿
  `repoCtx`（切页会 cancel），改用只随 app shutdown 取消的 `backgroundCtx`；网络
  操作仍派生独立 timeout/cancel context，本地写无取消。新增稳定 `tabID`（规范化
  仓库绝对路径）与每次激活递增的 `tabToken`；`runWrite` 捕获 `ownerPath` 与
  `ownerToken`，不存在的 ownerGen 不作为刷新依据。写完成时：
  - 当前 active `repoPath==ownerPath` 且 `tabToken==ownerToken`：正常调用
    `onSuccess`，并 `scheduler.Immediate(a.repoGen.Peek())` 刷新当前页；
  - 当前 active 同一路径但 token 已变（A→B→A）：跳过旧 token 的 `onSuccess`，
    **用当前 `repoGen`** `scheduler.Immediate` 刷新、不清新输入的草稿；不得用
    旧 ownerGen（`watch.go` 会忽略并漏刷）；
  - owner 非当前：不调用 `onSuccess`，只显示通用完成/错误通知，给该 tab 标记
    `afterWrite=true`；之后切回该 tab 时清旧提交草稿/amend 并
    `scheduler.Immediate(当前 gen)`；
  - 任何主操作成功后需要继续的业务（例如“立即推送”，见任务 7 的
    `runCommitThenPush` 两阶段任务）不能依赖可能被跳过的 UI `onSuccess`；
    它由后台任务推进，提交阶段与网络阶段分别用正确的 context/取消/超时。
  保持全局 busy 串行：任一写中所有写入口/页签关闭禁用；允许只读切换页签。
- [x] **步骤 3：替换顶栏但保留核心功能**
  把 `topBar` 拆为 `menuBar`、`repoTabBar`、`toolbar`；工具栏按钮用 SourceTree
  顺序与中文标签/图标+文字；`提交` 显示 badge（待定变更计数）并切文件状态/
  聚焦信息框；拉取/推送/获取/分支/合并/贮藏/丢弃/标签各打开任务 9 的真实对话框
  （未接好前按钮必须禁用并显示 Tooltip，不能装成功）；右侧接入远端/终端/
  资源管理器/设置/Git Flow。保留 `busyArea`，可放在工具栏右端；状态结构
  `topActionState` 扩展为纯函数并更新/保留旧测试的名字与语义。
  当前分支/仓库名展示可从页签或工具栏旁边显示，但不要在顶部恢复旧 Lithe
  大标题栏；菜单动作调用与按钮相同函数。
  在 `registerShortcuts` 增加 `ui.Shortcut(ui.Cmd, ui.Key3, ...)` → `sidebarPick=search`
  （有仓库时），保留 Ctrl+R/F5；测试实际键路径；不要自己写一个与输入框抢
  Ctrl+C/V 的全局键盘拦截。提交信息输入框的 `Ctrl+Enter` 用控件按键 API，
  只有提交条件满足才调用与提交按钮相同的函数。焦点：点工具栏“提交”后把焦点
  移到提交信息（用输入框/焦点服务的可测试 hook，不依赖真实窗口）。
- [x] **步骤 4：重写侧栏行模型与视图**
  `buildSidebarRows(m Meta)` 的行顺序改为 WORKSPACE 三项（`working` 标签
  `文件状态` 且 Badge=待定计数；`history` 标签 `History`；`search` 标签 `Search`），
  随后引用树的分组/叶子；现有 `sidebarRow` 的 kind 加 `sideWorkspaceAction`、
  `sideGroup`、`sideStash` 等即可，不为纯展示造大框架。
  `sidebarView` 加引用搜索框和 `WORKSPACE` 标题；分支层级按 `/` 分组
  （`feat` 父节点+子项），远程按 remote 分组+远程分支子项，贮藏叶子。
  分支/标签/远程选择行为、折叠、右键菜单保留已有入口并补 stash/merge 等。
  选中回落：引用消失时不清空主区，回 `HistoryAllBranches`；选中的文件消失清空。
  保持 `ui.Split` 宽度持久化和无 `Untracked()/StaticEffects()`。
- [x] **步骤 5：运行视图/交互测试、提交**

```powershell
go test -run 'Test(SourceTreeShellOrder|WorkspaceNavigationOrder|RemoteSidebarGroups|SidebarFilter|RepoTab|OpenReposConfigRoundTrip|SourceTreeToolbar|Shell)' -count=1 -timeout 5m .
go tool mygo vet .
git add ui_shell.go ui_sidebar.go ui_sidebar_test.go ui_shell_test.go app.go ui_welcome.go config.go config_test.go ui_dialogs.go ui_tabs.go ui_tabs_test.go
git commit -m "feat(ui): rebuild shell with Sourcetree menus, repo tabs, and workspace sidebar"
git push
```

---

## 任务 7：文件状态视图与提交区

**文件：** `ui_workcopy.go`、`ui_workcopy_test.go`、`ui_diff.go`、
`ui_diff_test.go`、`ui_shell.go`（提交入口/焦点）、`app.go`（信号）、
新 `ui_commit.go`（提交区）如需。

- [x] **步骤 1：先写视图/交互测试**
  - 固定布局/顺序：已暂存段在未暂存段上；段头有四个全量/所选按钮；文件树/
    flat 模式按钮真实切换；状态过滤和排序只改变显示。
  - 文件行复选框调用 `Stage/Unstage` 的路径正确；选择行触发 diff；
    `暂存所选`/`取消选定暂存` 的可用性只在正确组且有选择时启用。
  - 底部提交区跨主区：作者身份文本（加载中/错误/未配置三种状态）、多行输入、
    立即推送条件文本、amend、提交按钮；
    History 未提交行不出现提交按钮。选择 `Ctrl+Enter` 与按钮同条件。
  - 提交 amend 填入 HEAD 消息，取消恢复草稿；提交后清空；错误保留草稿。
  - `立即推送` 条件与两阶段任务测试（见下）；提交成功+推送常规成功恰好一次；
    提交成功+推送失败仍视为提交成功并单独显示错误；推送取消只显示取消提示。
    **`TestImmediatePushSurvivesTabSwitch`**：A 勾选立即推送→点击提交→提交阶段
    未完成就切到 B→提交完成→推送阶段仍发生且恰好一次（不依赖可能被跳过的 UI
    onSuccess），B 不显示 A 的结果；切回 A 后显示真实提交状态和筛选结果。
  - hunk 按钮（任务 4 的 hook）只在 `DiffUnstaged`/`DiffStaged` 文本显示正确动作；
    点击传 hunk fingerprint 并调用 `ApplyHunk` 写队列；确认后 `HunkDiscard`。
  - 无变更/无文件 diff 空态文案按 `docs/interactions.md`；`Untracked()/StaticEffects()`
    为空。旧测试如断言 `"工作区"` 标题要更新为新语义而不是删除覆盖。
- [x] **步骤 2：实现文件状态 UI**
  - 顶部过滤条：`状态筛选`（全部/未暂存/已暂存/冲突）、`文件视图`（树/平铺）、
    搜索；新增 `workcopyFilter`, `workcopySort/ViewMode` 信号（内存态）和纯函数
    `filterChanges` / `sortChanges` / `buildFileTreeRows`。
  - 把当前 staged-first 混合 rows 拆为两个段或保留 heading row + 新顺序。每段
    标题 `已暂存文件 (N 文件)`/`未暂存文件 (N 文件)` 与按钮，行 checkbox +
    状态 + path 树形缩进。文件列表保留虚拟化：节点预算测试阈值沿用并更新。
    段内行主体点击只选中/显示 diff；checkbox 与按钮才写。
  - 身份加载：`appHooks.loadAuthorIdentity` 包 `readAuthorIdentity`（任务 2），
    独立 `ui.Async` key `{RepoGen, identityRev}`，不塞进 loadMeta、不每轮
    refresh 起进程。显示 `<name> <email>`；“未配置作者身份”只对任务 2 的明确
    sentinel 显示，其它错误显示加载失败/重试，不谎称未配置；打开仓库/设置中
    修改身份后刷新。它不得在 `loadMeta` 失败时被误用空身份。
  - 底部新 `commitPanel`：显示上述身份、多行提交信息输入（`ui.TextArea` 或
    可用原生多行控件，不要假单行）、
    立即推送、amend、选项下拉、提交按钮。提交动作复用 `Commit`/
    `HeadMessage`/`runWrite`，新增 `PushImmediately` 信号并按可用条件禁用。
  - **立即推送是应用层的两阶段任务 `runCommitThenPush`，不能用单一 `runWrite`
    的 `network bool` 包住**：在 app.go 新增
    ```go
    func (a *app) runCommitThenPush(commitFn func(context.Context) error,
        pushReq PushRequest, onCommitSuccess func())
    ```
    实现要求：
    1. 开始时像 runWrite 一样检查 busy、设 `busyCount=1`、`busyLabel="提交中…"`、
       `busyNetwork=false`、清 `cancelNetwork`；提交阶段用应用级 context（本地写
       **不可取消、不派生 120s 网络超时**；gitRunner 自己的本地 300s 超时照旧）。
    2. 后台 goroutine 调 `commitFn`；回到 UI 线程的完成回调若提交失败则走现有
       finishWrite 错误路径（清 busy、显示错误、刷新），**不进入推送阶段**。
    3. 提交成功：在 owner token 仍匹配/当前时调用 `onCommitSuccess`（清草稿等）；
       owner 隐藏时按任务 6 只标 afterWrite，不套 UI 回调。然后在**同一 busy 序列**
       内（不先设 busyCount=0）设置 `busyLabel="推送中…"`、`busyNetwork=true`，
       从应用级 ctx 派生 `networkTimeout`（120s）context 并保存 cancel 句柄，
       仅此时显示取消按钮；后台调 `svc.PushWithOptions(ctx, rr, pushReq)`。
       提交阶段绝不显示取消，也不会被推送的取消/超时取消。
       两步各自调用 writes.Do，所以不声称共用一个队列令牌；全局 busyCount 保为 1，
       UI 的所有写入口/页签关闭在两步之间保持禁用，**队列本身仍串行**，提交成功
       后不会被另一个写插入。不要在两步间把 busy 置 0。
    4. 推送完成回到 UI：清 busy/cancel；若 err 为 `ErrCanceled`，仅
       `notifyInfo("已取消推送，提交已保留")`，**不要 showErrorDialog**；若为
       `ErrTimeout` 或其他错误，`showErrorDialog("推送", err)` 并保留已成功提交；
       成功则正常完成通知。不重试 Commit、不重新创建提交；按任务 6 的 owner
       path/token 对当前/隐藏页签刷新与 afterWrite 收尾。Commit 只调用一次，push
       只调用一次。不要为本任务新增 `followupError` 或把推送错误伪装成 Commit
       失败。
    5. 测试（fake svc/hook + `fakeSchedulerClock`）：`TestCommitThenPushPhases`
       记录 commit 期间 `busyNetwork=false`/无 cancel，成功后才 busyNetwork=true
       且有 cancel/120s deadline；`TestCancelPushKeepsCommit` 取消推送后 git
       提交仍在、只提示取消、不弹错、不重复提交；`TestPushFollowupFailureKeepsCommit`
       推送失败显示独立错误且提交保留；`TestImmediatePushSurvivesTabSwitch` 如步骤
       1；普通 `runWrite` 的单阶段行为/旧测试不改语义。
  - 迁移现有 workcopy 测试的辅助函数到新布局；每步运行聚焦测试。
- [x] **步骤 3：实现可操作 hunk 面板与已选文件 diff**
  `diffLoaded` 对 `DiffUnstaged`/`DiffStaged` 在 `diffBody` 上半部用
  `loadDiffPatch` async 显示 hunk 列表；每 hunk 有 `暂存此块`/`取消暂存此块`/
  `丢弃此块` 按钮和确认（仅丢弃需确认）。其它来源沿用旧 `editor.DiffView`
  只读渲染。避免在 `diffLoaded` 每次刷新无谓重挂：view 以 diff key + patch 比较。
  丢弃确认打开后调用 `ApplyHunk(req, fingerprint, HunkDiscard)`，失败显示错误并
  刷新 hunk，不重试旧指纹。
- [x] **步骤 4：接入 History 未提交行的文件区**
  History 的“未提交的更改”详情调用同一个文件列表/diff 组件（可传入 `embedded`
  参数），不调用 commitPanel；普通提交仍用 CommitDetail 文档+文件树+diff。
- [x] **步骤 5：运行测试、截图（亮暗）、提交**

```powershell
go test -run 'Test(WorkingCopy|Workcopy|Commit|Diff|Hunk|LargeWorkcopy|WriteAcceptanceScreenshots)' -count=1 -timeout 8m .
go tool mygo vet .
git add ui_workcopy.go ui_workcopy_test.go ui_diff.go ui_diff_test.go ui_shell.go app.go ui_commit.go gitrefs.go app_test.go
git commit -m "feat(filestatus): rebuild Sourcetree file status, commit box, and hunk actions"
git push
```

---

## 任务 8：History 视图与提交右键动作

**文件：** `ui_history.go`、`ui_history_test.go`、`ui_dialogs.go`（动作入口）、
`gitops.go`（已由任务 5 提供）、`ui_shell.go`（操作横幅）、`app.go`（异步/状态）、
`screenshots_test.go`。

- [x] **步骤 1：写控件与详情测试**
  - `TestHistoryControls`: 所有分支/当前分支 combo、显示远程、日期/祖先排序、
    作者过滤、跳转按钮的 UI 与信号联动（点击后 async query 改变，旧结果不展示）。
  - `TestHistoryCommitDetail`: 选中普通提交显示元数据、所有父级、`N 文件` 树、
    文件 diff；选中未提交行显示文件状态而不显示提交信息框。
  - `TestHistoryContextActions`: 右键先选中；菜单项与可用条件、回调参数 hash/
    subject 正确；Merge/Rebase/CherryPick/Revert/Reset/Tag dialog 入口存在且真实
    实现由任务 5/9 验证。不可用项不触发写钩子。
  - 日志行长保留虚拟化/触底 400 条加载；点击侧栏分支切到该引用（已有测试不删）。
- [x] **步骤 2：布局与控件重构**
  顶部单行控件按 §5.1 设置；日志区/详情区 `ui.SplitVerticalPercent` 保留
  `historySplit` 持久化；日志表格列顺序与 decorations 显示更新；未提交行首行。
  History 选中普通 commit 的详情左侧文档与文件树、右侧 diff；底部/左侧控件按
  §5.2。删除旧只显示单一 ref 的标题/分支限制。
  `过滤提交` 输入框/作者搜索与 query 信号串联；有 loading/empty/error 状态。
  Graph `layoutGraph` 数据不改；日期/祖先排序在 loader 产生新 `LogModel`。
- [x] **步骤 3：提交操作菜单**
  将右键菜单构建为纯 `historyMenuItem` 列表（id/label/disabled/reason）并测试。
  接入任务 5 的服务方法：Merge 打开任务 9 合并对话框；Rebase/CherryPick/Revert/
  Reset 打开各自确认（Reset 选择 soft/mixed/hard）；Checkout、CreateBranch、
  Tag、Copy hash/subject 走现有/新增服务。菜单里不得保留旧“M2”文案。

- [x] **步骤 3b：交战中继续/中止与 Stash 只读详情**
  1. 重写 `opsBannerText` 与 `opsBanner`：按 `Meta.Ops` 显示合并/变基/拣选/回退
     对应横幅，附 `继续`、`中止`、`跳过`（有该能力时）按钮，在 busy、冲突未解决、
     没有进行中操作时按规则禁用/隐藏。点击分别调用任务 5 的
     `ContinueOp`/`AbortOp`/`SkipOp`；成功/失败统一 `runWrite` 刷新。移除旧文案
     “请在终端完成或中止，或等待 Lithe M2 提供图形化操作。”。
     测试：`TestOpsBannerContinuesAndAborts`（fake hook 断言 op）、
     `TestConflictBannerRealRebaseContinue`（真实 git：制造冲突→解决→暂存→
     `ContinueOp`→Ops 清空）、`TestMergeConflictBannerAbort`（abort 恢复）。
  2. 新增 stash 详情视图（可用新 `ui_stash.go`，避免 History 文件过大）：
     侧栏 stash 选中时异步 `loadStashDetail`（key RepoGen/selector/hash），显示
     stash 消息、时间、文件树与只读 `DiffCommit`（Hash/Base 来自 detail）；
     无文件/失败/加载中都有明确状态；不把 stashes 导进 History 行模型。测试
     `TestStashSelectionLoadsDetailAndDiff` fake hook 及任务 5 的真实 loader 测试；
     没有任何写动作在详情点击时自动触发。
- [x] **步骤 4：运行测试、截图、提交**

```powershell
go test -run 'Test(History|HistoryControls|HistoryCommitDetail|HistoryContext|OpsBanner|StashSelection)' -count=1 -timeout 8m .
go tool mygo vet .
git add ui_history.go ui_history_test.go ui_dialogs.go ui_shell.go app.go ui_stash.go screenshots_test.go
git commit -m "feat(history): rebuild Sourcetree history layout and commit actions"
git push
```

---

## 任务 9：SourceTree 对话框与确认

**文件：** `ui_dialogs.go` 及 `ui_dialogs_test.go`；拆分新文件
`ui_dialog_remote.go`、`ui_dialog_ops.go`（每对话框一组同职责函数）、
`app.go`（hooks 不增加未经测试的抽象）。对话框控制器沿用现有
`dialogController`/`ui.Signal` 模式。

- [ ] **步骤 1：先写每个对话框的字段与可用性纯函数测试**
  按任务 5 的请求类型逐一写最小构造/校验函数：
  - Pull 默认 `CommitMerge=true`，参数映射；Remote/Branch 空时禁用 `拉取`。
  - Push 默认仅当前分支、`Track`/远程分支映射、AllTags/Force 二次确认；
    空 Branches 禁用 `推送`；URL 从 `RemoteURLs` 异步取。
  - Fetch 三复选默认；Branch 新/删除 tab、分支名校验、指定提交校验、
    `检出新分支` 默认 true、删除强制确认。
  - Merge 选项与 rename 百分比 1–100 范围，确定仅在选中提交时启用；
    勾选 Rebase 与 NoFastForward 的互斥/说明清晰。
  - Stash 四选项、空变更禁用；Discard 两个 tab 与不可逆确认；
    Tag 两个 tab、轻量/附注/移动/推送 remote、远程删除选择。
  - Reset 三模式（Hard 强确认）、Rebase/CherryPick/Revert 确认；
    clone/remote/settings/Git Flow 的字段和输入校验。
  UI 测试至少逐对话框渲染字段文本（`Texts()`），或有独立 fixture。
- [ ] **步骤 2：实现模态控件与动作回调**
  用 `ant.Modal`/已有 `ui` 控件，保持 §8 的字段顺序/按钮；把控件值放在每
  dialog 的 signal/struct 中（关闭重新打开时按 SourceTree 默认值初始化，保留
  用户输入仅限失败可修正）。所有确认按钮调用 `runWrite`/`ApplyHunk`，
  成功刷新及关闭逻辑沿用 `submitCreateBranch`；`err*` 在对话框内联。
  现有 Branch 对话框的 UI 重构：新分支字段 `当前分支：`、`新分支：`、
  `工作副本原本`/`指定的提交：`、`检出新分支`、`Preview`；删除 tab 用真实表。
  `trig.Conflict` 等错误由现有 explain 显示，不把 Git 原始多行错误丢到标题栏。
- [ ] **步骤 3：连接工具栏/History/侧栏入口**
  顶部 8 个按钮、菜单、右键菜单和提交选项都接同一对话框函数；
  不再存在旧“一键拉取/Push”路径（`doPull`/`doPush` 可保留给旧测试或删除，
  但 UI 不得调用）。`丢弃` 对话框恢复文件、重置所有与 hunk 丢弃统一确认流程。
- [ ] **步骤 4：真实 git 验证与视图测试**
  每个对话框至少一个 fake hook 测试断言发出的请求；任务 5 的真实 git 测试
  验证服务层。测试 `Cancel` 不调用写；busy 时按钮禁用且原因一致。
  亮/暗主题截图经 `ui.NewTester` 生成，文件放 `docs/acceptance/parity/` 且
  显式环境变量门控。
- [ ] **步骤 5：运行、vet、提交**

```powershell
go test -run 'Test(Dialog|BranchDialog|PushDialog|PullDialog|FetchDialog|MergeDialog|StashDialog|DiscardDialog|TagDialog|ResetDialog|GitFlow)' -count=1 -timeout 8m .
go tool mygo vet .
git add ui_dialogs.go ui_dialogs_test.go ui_dialog_remote.go ui_dialog_ops.go app.go screenshots_test.go
git commit -m "feat(dialogs): add Sourcetree pull, push, merge, stash, discard, and tag flows"
git push
```

---

## 任务 10：Search、远端、设置、Git Flow、克隆与剩余入口

**文件：** 新 `ui_search.go`、`ui_settings.go`、`ui_remote.go`、`ui_gitflow.go`（或
等价小文件）；`ui_welcome.go`、`ui_dialogs.go`、`app.go`、对应测试。

- [ ] **步骤 1：Search 视图**
  新搜索 view：字段/范围（当前已加载或全部历史）、取消/加载/空态；
  纯函数 `searchCommits(rows []CommitRow, q SearchQuery) []Commit` 对已加载
  message/author/hash/path 大小写不敏感匹配；打开命中提交详情和对应文件 diff。
  全部历史搜索新增：`func buildSearchArgs(q SearchQuery, limit int) ([]string,
  error)`、`func loadSearchAll(ctx,g,rr,q,limit,repoGen) (SearchResult,error)`。
  - Message → `git log --all -i --fixed-strings --grep=<text> ...`；Author → 同
    上 `--author=<text>`（均作为字面串，不将用户输入当 regex；空 Text 返回空
    error/空结果，输入长度等由 UI 限制）。Path → `log --all ... -- <literal
    path>`（经 cleanGitPaths 与 `GIT_LITERAL_PATHSPECS`）。Hash → 先验证只含
    `[0-9a-fA-F]` 且 4–64 位，用 `git rev-parse --verify --quiet <hash>^{commit}`
    查唯一提交（不存在的空结果，歧义给可读错误）；命中只返回该 Commit（仍以
    `SearchResult`，HasMore=false）。
  - 与当前 History 的已加载（最多 400）对象区分；AllHistory 每批 400 条，
    触底加载下一页或明确全部加载进度，取消走 ui.Async context，key 包含
    RepoGen/Query/limit/rev 少量 debounce（250ms `schedulerClock.AfterFunc`），
    输入首个字/搜索按钮可加速，不无去抖地对每次按键起 git。
  - 测试 `TestSearch...` 含无命中、大小写、regex 特殊字符、hash 唯一/歧义、
    path、自身文件路径之外不接受 `..`、跨 repo 丢弃晚到结果、查看 diff 的
    导航、取消。不要将引用过滤框当提交搜索。
- [ ] **步骤 2：远端与设置**
  远端管理面板：remote/URL 表格、添加/删除 remote（实际 git remote add/remove
  且不删本地分支），空态；测试真实 remote 仓库。设置对话框：主题、diff 布局、
  watch 去抖/最大等待、最近仓库移除/置顶；保存经 `saveConfig` 原子持久化，
  非法输入 inline 反馈。系统实时主题仍不做轮询；不得放空开关。
- [ ] **步骤 3：终端/资源管理器与 Git Flow**
  `platform_*` 增加打开终端的可注入函数；点击在仓库根启动，测试替换 hook
  不启动真实终端。Git Flow 对话框/操作：初始化 master/develop 标识与命名前缀
  （按实际仓库状态默认/可编辑），feature/release/hotfix 的 start/finish 用真实
  `git switch -c`/merge/tag/delete；所有分支前缀字符串校验，finish 完成后刷新；
  未初始化仓库通过初始化流。每条流程写真实 git 集成测试。不可用/前置不足时
  禁用并显示原因，绝不空按钮。
- [ ] **步骤 4：克隆/新建、欢迎页与仓库管理**
  克隆对话框（URL、目标目录、可选目录名、来源验证）；进度输出与取消映射
  `git clone --progress` 并接入网络取消；成功加入页签/最近；失败不声称成功。
  Welcome 的打开/初始化/克隆入口与最近仓库移除/置顶；`关闭页签` 与配置
  留存的页签路径冲突处理。测试真实本地 bare 仓库 clone 到临时目录。
- [ ] **步骤 5：提交**

```powershell
go test -run 'Test(Search|Remote|Settings|Terminal|GitFlow|Clone|Welcome)' -count=1 -timeout 10m .
go tool mygo vet .
git add ui_search.go ui_settings.go ui_remote.go ui_gitflow.go ui_welcome.go ui_dialogs.go app.go platform_*.go '*_test.go'
git commit -m "feat(parity): add search, remote, settings, clone, and git flow surfaces"
git push
```

---

## 任务 11：性能、安全复核与最终验收

**文件：** `docs/performance.md`、`docs/acceptance/parity/README.md` 等验收文档、
`*_test.go`、必要时优化文件。

- [ ] **步骤 1：性能回归不可回避**
  在真实 10k 仓库按 `docs/performance.md` §6.4 跑 `BenchmarkLoadMetaReal`、
  `BenchmarkLoadLog400Real`，记录新 History query（尤其 AllBranches 范围；作者
  过滤在内存进行、不计入 git 耗时）的额外成本。此前 2.59 s/725 ms 超过预算，需要 profiling（git 子进程数 vs
  解析/图布局），优化或如实维持“未达标”。不能把旧数据删掉宣称通过。
  UI 不能因重构退回整表 rebuild：保留 `Stats().Made` 阈值测试；新增搜索/
  hunk/页签不引入每次刷新重建全部。
- [ ] **步骤 2：安全/错误回归**
  用真实写入测试、fake hook/视图测试覆盖：busy 禁用全部写入口、取消网络写、
  stale hunk、stale repo 结果、冲突/中止/继续、强制操作二次确认、URL 凭据
  脱敏、无仓库/分离 HEAD/空仓库、读失败重试。`go test` 全量 + `go tool mygo vet .`
  + `$env:CGO_ENABLED='0'; go test -run '^$' ./...`。
- [ ] **步骤 3：独立审核与修复复核**
  每任务完成后启动未参与实现的独立审核（只给目标、文档、diff、验证结果）；
   rectify each verified issue and re-review。最后一轮审核之后不得再改代码不审。
  记录审核结果/未处理意见/理由。
- [ ] **步骤 4：真机与截图**
  用 `go tool mygo build` 产出的 Lithe 真机（CUA 允许时）在临时仓库走：
  打开页签→文件状态→选择/暂存/提交→History 多分支→合并/冲突/继续→
  stash/tag/reset→hunk 丢弃；记录真实结果到 `docs/acceptance/parity/`。
  若桌面权限仍阻塞，写明阻塞与未完成项，不以 `ui.NewTester` 截图冒充真机。
  文档同步 `docs/data-model.md`、`docs/roadmap.md`、`CHANGELOG`、`README` 状态
  只在事实满足后更新；不把旧 M1 截图当最终 UI 验收。
- [ ] **步骤 5：最终验证与推送**

```powershell
go test -count=1 -timeout 25m ./...
go tool mygo vet .
$env:CGO_ENABLED='0'; go test -run '^$' ./...
git status --short --branch
git push
```

预期：全量通过；工作树干净；最新提交在 `origin/m1-everyday-mvp`；任何 push
网络失败保留本地并说明。完成后查看 `get_goal`，只有证据满足才标记目标完成；
未达到的性能或人工验收不得口头宣称完成。

---

## 规格自检

- **覆盖度**：§2.1-2.5 → 任务 6；§3 → 任务 6；§4 → 任务 4、7；§5 → 任务 3、8；
  §6 → 任务 10；§7 → 任务 4、7；§8 → 任务 5、9、10；§9-10 → 任务 6、7、11。
- **类型一致性**：`HistoryQuery`/`DiffPatch`/请求类型只在任务 2 定义，后续任务
  只引用这些名字；`ApplyHunk` 的任务 4 服务与任务 7 UI 参数一致；
  `FetchWithOptions`、`PullWithOptions`、`PushWithOptions` 在任务 5 定义、任务 9
  调用；`gitRunner` 仍只有四槽与三类超时，不新增绕过。
- **红旗扫描**：无“TBD / TODO / 后续实现 / 补充细节”步骤；未核对的 SourceTree
  菜单在任务 6/10 里要求先现场核对或按真实已实现项接入，不以占位菜单填充。
  未在规格中要求的子模块/LFS/自动更新/签名等不加入当前工作。
