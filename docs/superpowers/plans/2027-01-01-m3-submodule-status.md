# M3 子模块状态展示 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:subagent-driven-development（推荐）或 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 仓库存在 Git 子模块时，`loadMeta` 读取顶层 `git submodule status --`（不递归）并显示在 sidebar 的“子模块”段：`路径 · 状态`（已同步 / 提交不一致 / 未初始化 / 合并冲突）。不显示提交 OID。只读展示，不执行更新/初始化，不改 gitlink 内容。

**架构：** `model.go` 加 `SubmoduleState`/`Submodule` 与 `Meta.Submodules`；`gitrefs.go` 的 `loadMeta` 在原有四个并发读取完成后，仅当工作区存在 `.gitmodules` 时调用 `readSubmodules`（否则不启 git 进程）：先用 `git config -f .gitmodules --null --list` 取已知 `submodule.*.path`，再读顶层 `git submodule status --`，用已知路径消歧可选尾部 ` (describe)`，按 `Path` 排序；`U` 的全零 OID 是占位。`ui_sidebar.go` 加 `sideSubmodule` 行与只在非空时显示的“子模块”段；过滤覆盖路径；这些行是只读信息，不改变 `sidebarPick`/History 引用。更新操作留待后续小步，不勾整条 M3。

**技术栈：** Go 1.27.3；MyGo v1.0.0-beta.14；mygo-antdesign v2；真实临时 Git 仓库测试（`newTestRepo`/`testGit`）。

**范围边界：** 仅状态读取/展示，只读顶层，不递归展开嵌套子模块；不执行 `git submodule update`、`init`、`sync`，不改 `.gitmodules` 或 URL，不下载，不新增设置；不显示未实现按钮。仓库无 `.gitmodules` 时不新增 git 子进程、不显示“子模块”段。子模块行点击不改变 `sidebarPick`/History，没有应用自定义右键菜单项（文本默认 Copy/Select All 仍可用），不把它们塞进 History 的引用选择。

**文件：**
- 生产：`model.go`、`gitrefs.go`、`ui_sidebar.go`
- 测试：`gitrefs_test.go`、`ui_sidebar_test.go`
- 文档：`docs/data-model.md`、`docs/architecture.md`、`docs/interactions.md`、`docs/roadmap.md`、`CHANGELOG.md`、`docs/acceptance/m3/README.md`
- 截图：`docs/acceptance/m3/submodule-status-{light,dark}.png`（1080×700，Tester，非真机）
- 计划：`docs/superpowers/plans/2027-01-01-m3-submodule-status.md`

---

### 任务 1：子模块状态解析（纯函数）

**文件：** `model.go`、`gitrefs.go`、`gitrefs_test.go`

- [x] **步骤 1：写失败 parse 测试**

在 `gitrefs_test.go` 加：

```go
func TestParseSubmoduleStatus(t *testing.T) {
	sha := strings.Repeat("a", 40)
	zero40, zero64 := strings.Repeat("0", 40), strings.Repeat("0", 64)
	known := []string{
		"vendor/changed", "vendor/conflict", "vendor/conflict (copy)",
		"vendor/lib", "vendor/lib (copy)", "vendor/my lib", "vendor/uninitialized",
	}
	data := " " + sha + " vendor/lib (heads/main)\n" +
		"+" + sha + " vendor/changed\n" +
		"-" + sha + " vendor/uninitialized\r\n" +
		"U" + zero40 + " vendor/conflict (v1.0)\n" +
		"-" + sha + " vendor/my lib\n" +
		"-" + sha + " vendor/lib (copy)\n" +
		"U" + zero64 + " vendor/conflict (copy)\n"
	got, err := parseSubmoduleStatus([]byte(data), known)
	if err != nil {
		t.Fatal(err)
	}
	want := []Submodule{
		{Path: "vendor/changed", Commit: sha, State: SubmoduleMismatch},
		{Path: "vendor/conflict", Commit: zero40, State: SubmoduleConflict},
		{Path: "vendor/conflict (copy)", Commit: zero64, State: SubmoduleConflict},
		{Path: "vendor/lib", Commit: sha, State: SubmoduleClean},
		{Path: "vendor/lib (copy)", Commit: sha, State: SubmoduleUninitialized},
		{Path: "vendor/my lib", Commit: sha, State: SubmoduleUninitialized},
		{Path: "vendor/uninitialized", Commit: sha, State: SubmoduleUninitialized},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseSubmoduleStatus = %+v, want %+v", got, want)
	}
	if empty, err := parseSubmoduleStatus(nil, known); err != nil || len(empty) != 0 {
		t.Fatalf("empty status = %v, %v", empty, err)
	}
	for name, bad := range map[string]string{
		"bad prefix":                "? " + sha + " vendor/lib\n",
		"short oid":                 " " + sha[:39] + " vendor/lib\n",
		"non hex oid":               " " + strings.Repeat("g", 40) + " vendor/lib\n",
		"no path":                   " " + sha + " \n",
		"extra blank":               " " + sha + " vendor/lib\n\n",
		"missing space":             " " + sha + "vendor/lib\n",
		"path not in gitmodules":    " " + sha + " vendor/not-listed\n",
		"known prefix not in paths": " " + sha + " vendor/lib2 (heads/main)\n",
	} {
		if got, err := parseSubmoduleStatus([]byte(bad), known); err == nil {
			t.Errorf("%s: accepted %+v", name, got)
		}
	}
}
```

运行 `go test -run '^TestParseSubmoduleStatus$' -count=1 .`，预期因类型/函数未定义失败。首版测试用单参 `parseSubmoduleStatus(data)`；审核发现括号路径误截断后改为已知路径签名并补如上 `vendor/lib (copy)` 与全零冲突 OID 样例（另见 `TestParseSubmodulePaths`）。再补真实 Git 测试 `TestLoadMetaReadsSubmodules`：`root := newTestRepo(t)`、`child := newTestRepo(t)`；对 root 执行 `testGit(t, root, "-c", "protocol.file.allow=always", "submodule", "add", child, "vendor/my lib (copy)")` 与 `commit -qm "add submodule"`；`loadMeta` 应发现一项 `Path=="vendor/my lib (copy)"`、`State==SubmoduleClean`、40 hex `Commit`；再 `testGit(t, root, "submodule", "deinit", "-f", "--", "vendor/my lib (copy)")`，再次 `loadMeta` 同路径应 `State==SubmoduleUninitialized`、Commit 不变。

- [x] **步骤 2：实现模型与解析**

`model.go` 加：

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
	Commit string // 40/64 位 hex；冲突态全零 OID 是占位，不是真实提交；界面不显示 OID
	State  SubmoduleState
}
```
`Meta` 加 `Submodules []Submodule`。

`gitrefs.go` 加 `parseSubmodulePaths(data []byte) ([]string, error)`：解析
`git config -f .gitmodules --null --list` 的 NUL 记录（非空输出必须以 NUL 结尾），先
`bytes.Cut(record, "\n")` 再仅看 `submodule.` 前缀且 `.path` 后缀的 key；没有 value 的
`active`/`fetchRecurseSubmodules` 等无关布尔项忽略，只有匹配的 `.path` 缺 value 或空
path 才报错，返回按字节序排序的已知路径。`submodulePathFromStatus(rest string, knownPaths []string)`：
先精确匹配已知路径，否则选最长的已知路径 `path` 且 `rest` 以 `path+" ("` 开头、以 `)` 结尾，
返回 `path`；找不到返回 false。`parseSubmoduleStatus(data []byte, knownPaths []string)`：
- 空前数返回 nil；按 `\n` 拆行、去行尾 `\r`；空行/畸形使 error。
- 首字符 `' '`→Clean，`'+'`→Mismatch，`'-'`→Uninitialized，`'U'`→Conflict；其他 error。
- 余串第一空格前是 OID：必须 40 或 64 位 hex（`isHex`），无空格/无路径 error。
- 用已知路径消歧可选尾部 `" (...)"`（仅已知路径后的括号 describe 才剥离）；路径自身可为
  空格或 ` (copy)` 结尾；未知路径 error，不能靠 `LastIndex(" (")` 猜测。
- 按 `Path` 字节升序 `sort.SliceStable`。

运行 `go test -run '^TestParseSubmoduleStatus$' -count=1 .` 预期 PASS，再跑新增真实 Git 测试（实现见下步后）。

---

### 任务 2：loadMeta 接入（无 `.gitmodules` 不加进程）

**文件：** `gitrefs.go`、`gitrefs_test.go`

- [x] **步骤 3：写 loadMeta 接入测试/实现**

`gitrefs.go` 新 `readSubmodules(ctx, g, rr) ([]Submodule, error)`：
1. `os.Stat(filepath.Join(rr.Root, ".gitmodules"))`；`errors.Is(err, os.ErrNotExist)` → `return nil, nil`（不调用 git）；其他错误返回。
2. 否则先 `pathData, err := g.read(ctx, rr.Root, "submodule paths", maxStructuredOut, "config", "-f", ".gitmodules", "--null", "--list")` 并 `parseSubmodulePaths(pathData)`；再 `data, err := g.read(ctx, rr.Root, "submodule status", maxStructuredOut, "submodule", "status", "--")`（仅顶层，**不传 `--recursive`**），最后 `parseSubmoduleStatus(data, paths)`，保留 git 错误。
3. `loadMeta` 在原有四个并发读取 `wg.Wait()` 且 `firstErr == nil` 之后，调用 `submodules, err := readSubmodules(runCtx, g, rr)`；失败返回 `Meta{}, err`；结果写入返回 `Meta.Submodules`。不改原有 4 条并发命令；有 `.gitmodules` 时多两条顺序只读命令（先 config 取 path、再 status）。
4. 导入 `os`、`path/filepath`；不新增写操作/配置/超时（沿用 gitRunner 的只读超时与信号量）。

运行 `go test -run '^Test(ParseSubmodulePaths|ParseSubmoduleStatus|ReadSubmodulesSkipsGitWithoutGitmodules|LoadMetaReadsSubmodules)$' -count=1 .` 预期 PASS；旧 `go test -run 'Refs|Meta' -count=1 .` 预期不破坏现有读取。`TestReadSubmodulesSkipsGitWithoutGitmodules` 把 `g.exe` 指向不存在的可执行文件，证明无 `.gitmodules` 时没有 git 调用。

---

### 任务 3：sidebar “子模块”只读段

**文件：** `ui_sidebar.go`、`ui_sidebar_test.go`

- [x] **步骤 4：写失败 sidebar 测试**

`ui_sidebar_test.go` 新增：

```go
func TestSubmoduleSidebarRowsAndFilter(t *testing.T) {
	m := sidebarTestMeta()
	sha := strings.Repeat("a", 40)
	m.Submodules = []Submodule{
		{Path: "vendor/lib", Commit: sha, State: SubmoduleClean},
		{Path: "vendor/uninitialized", Commit: sha, State: SubmoduleUninitialized},
	}
	rows := buildSidebarRows(m)
	var subRows []sidebarRow
	for _, row := range rows {
		if row.Kind == sideSubmodule {
			subRows = append(subRows, row)
		}
	}
	if len(subRows) != 2 || subRows[0].Submodule.Path != "vendor/lib" || subRows[1].Submodule.Path != "vendor/uninitialized" {
		t.Fatalf("submodule rows = %+v", subRows)
	}
	if subRows[0].Section != "submodule" || subRows[0].Key != "sm:vendor/lib" || subRows[0].Ref != "vendor/lib" {
		t.Fatalf("submodule row identity = %+v", subRows[0])
	}
	if subRows[0].Label != "vendor/lib · 已同步" ||
		subRows[1].Label != "vendor/uninitialized · 未初始化" {
		t.Fatalf("submodule labels = %q / %q", subRows[0].Label, subRows[1].Label)
	}
	filtered := filterSidebarReferences(m, "uninitial")
	if len(filtered.Submodules) != 1 || filtered.Submodules[0].Path != "vendor/uninitialized" {
		t.Fatalf("filtered submodules = %+v", filtered.Submodules)
	}
}
```

`TestSidebarView` 的 meta 加 `Submodules: []Submodule{{Path: "vendor/lib", Commit: strings.Repeat("a", 40), State: SubmoduleClean}}`；在期望文本列表加 `"子模块"`、`"vendor/lib · 已同步"`。再断言点击该行后 `sidebarPick` 不变（保留只读信息行）。先运行 `go test -run '^Test(SubmoduleSidebarRowsAndFilter|SidebarView)$' -count=1 .` 预期因 `sideSubmodule` 等未定义失败。审核后又加：点击错误不吞、右键不允许应用自定义菜单项（默认文本 Copy/Select All 可用）且不改 pick/historyRef、`sidebarDoubleClick` 不改 pick/historyRef、完整 `sidebarView` 的路径过滤与“没有子模块”空态恢复。

- [x] **步骤 5：实现 sidebar 行、段与只读行为**

`ui_sidebar.go`：
- `sidebarKind` 加 `sideSubmodule`；`sidebarRow` 加 `Submodule Submodule`。
- `buildSidebarRows` 在 stash 行后追加：`sidebarRow{Key: "sm:"+s.Path, Label: submoduleRowLabel(s), Ref: s.Path, Kind: sideSubmodule, Section: "submodule", Submodule: s}`（只读，不参与 History 引用）。
- `submoduleRowLabel(s Submodule) string`：State→`已同步`/`提交不一致`/`未初始化`/`合并冲突`，返回 `Path + " · " + state`；不显示 OID（实际截图发现 `@ 短OID` 在 260px 侧栏换行；完整 Commit 仍在模型中供后续使用，但冲突态全零 OID 只是占位，不能当真实提交）。
- `filterSidebarReferences` 同样按 `Path`（小写 contains）过滤 `out.Submodules`。
- `sidebarView` 在 stash 组之后，`ui.Show(func() bool { return len(meta.Get().Submodules) > 0 }, func(){ a.sidebarSection(meta, pick, "子模块", "submodule", "submodule", "没有子模块") })`；无子模块时隐藏整段，不显示空行。
- `sidebarRow`：对 `sideSubmodule` 不加 `OnClick`/左键 press 的 `setSidebarPick`，不注册应用自定义的 ContextMenu（作为文本默认 Copy/Select All 仍可用）；`sidebarDoubleClick` 已有 default no-op。`sidebarMenuItems` default nil 已安全。保留可读文本与 hover，不新增禁用假按钮。
- 不修改 `applyMetaDefaults`/`metaSidebarSignature` 的引用逻辑，不把 `sm:` 当作 History 选择。

运行 `go test -run '^(TestSubmoduleSidebarRowsAndFilter|TestSidebarView|TestBuildSidebarRows|TestSidebarFilterAndCollapseAffectOnlyTheTree|TestLoadMetaReadsSubmodules|TestParseSubmoduleStatus)$' -count=1 .` 预期 PASS。并检查 `ui_sidebar_test.go` 需 import `strings`。

---

### 任务 4：文档、截图与验证交付

**文件：** 文档列表同头部；截图两文件

- [x] **步骤 6：同步文档**

- `docs/data-model.md`：`Meta` 加 `Submodules []Submodule`；加 `SubmoduleState`/`Submodule` 定义、状态映射（空格/+/-/U → Clean/Mismatch/Uninitialized/Conflict）、`Submodule.Commit` 含义、解析规则（`.gitmodules` 存在才读、先 config 取已知路径再顶层 `submodule status --`、已知路径消歧 describe、40/64 hex、全零冲突 OID 为占位、按 Path 排序）、sidebar key `sm:<Path>`。
- `docs/architecture.md`：`loadMeta` 字段列表与只读命令表加先 `git config -f .gitmodules --null --list` 再顶层 `git submodule status --`；注明无 `.gitmodules` 用 `os.Stat` 早退不启 git，存在时在原有四个并发读取完成后顺序执行两条；不执行 update/init。
- `docs/interactions.md` §3.2：sidebar 分组在现有四项后增加“子模块”（仅存在时有内容），每行 `路径 · 状态`（不显示 OID）；点击不改 pick/History、无应用自定义右键项（文本默认复制/全选可用）；过滤框覆盖路径；已同步/不一致/未初始化/冲突的显示词；只展示顶层、本轮不做简单更新。
- `docs/roadmap.md` 2027-01-01 进展加“**子模块状态只读展示** 已实现；简单更新仍未实现，不勾整条 M3”。
- `CHANGELOG.md` 顶部 R51 bullet：实现/parser/测试/截图/验证/审核/提交；不改旧 bullet 原文。
- `docs/acceptance/m3/README.md`：新增截图节（Tester、非真机、1080×700、Meta.Submodules 示例、折叠引用让 sidebar 子模块段可见、无更新按钮）。

- [x] **步骤 7：生成浅/深色截图**

临时 env-gated `zz_m3_submodule_screenshot_test.go`：用 `screenshotShellFixture(t, meta, mode)`（`meta := shellTestMeta()` + `Submodules` 含已同步/未初始化/不一致三条）；建 tester 后 `a.sidebarCollapsed.Set(map[string]bool{"branch": true, "tag": true, "remote": true, "stash": true})`，`tt.Frame()`，等待“子模块”与任一行文本，保存 `docs/acceptance/m3/submodule-status-{light,dark}.png`。查看两图确有子模块段、三条状态、无更新按钮，1080×700；记录字节（实际 54184/54995B）。生成器用后删除，`zz=0`，无 Lithe/APPDATA 残留。

- [x] **步骤 8：确定性验证**

`gofmt -l`（根 Go）、行尾空白、`git diff --check`、`go tool mygo vet .`；
`go test -run '^(TestParseSubmodulePaths|TestParseSubmoduleStatus|TestReadSubmodulesSkipsGitWithoutGitmodules|TestLoadMetaReadsSubmodules|TestSubmoduleSidebarRowsAndFilter|TestSidebarView|TestBuildSidebarRows|TestSidebarFilterAndCollapseAffectOnlyTheTree|TestLoadMetaEmptyRepo|TestLoadMetaRemotesWithoutFetch)$' -count=1 -v .` 记录 top/sub 数与包耗时；同组 `-count=10` 和 `-race`（MinGW CC 按往轮）。证据写 `%TEMP%\lithe-r51-evidence\`。确认无 `.gitmodules` 的既有仓读取不回归。
**审核前初版结果（recursive + 通用 `LastIndex` 解析，非最终代码）**：110 根 Go 文件 gofmt 无输出、无行尾空白、`git diff --check` 0、`go tool mygo vet .`
exit0。定向 8 top PASS（无子测），0 fail，包 **27.896s**（`%TEMP%` 的
`lithe-r51-evidence/targeted-count1.txt`）。同组 `-count=10` **第一遍失败**：78 top PASS/
2 fail，包331.032s——旧 `TestLoadMetaRemotesWithoutFetch` 在 `gitrefs_test.go:420`
`git rev-parse failed: error launching git:`（明确启动失败）；新真实 Git 测试
`TestLoadMetaReadsSubmodules` 第二次 loadMeta 在 `gitrefs_test.go:612` 报
`git submodule status failed (exit -1)`（Stderr 空，Git 子进程层失败，未到解析/状态断言；
可能是启动异常也可能是 10s 超时，原因未定，不称根因已解）。
失败原文保留 `targeted-count10-attempt1-failure.txt`；**第二遍 80 top PASS，0 fail，包
326.026s**（`targeted-count10.txt`）。`-race` PASS 包 **46.775s**，无 DATA RACE/WARNING
（`targeted-race.txt`）。无 `.gitmodules` 仓库不显示子模块段、既有 meta/sidebar 回归 PASS；
截图生成 PASS，两图 1080×700、54184/54995B，`zz=0`、无 Lithe 残留。
上述是审核修复前初版数据；修复后的最终验证与再次审核见下文“审核修复”，不得把旧数值
当作最终代码的证据。

- [ ] **步骤 9：全量、独立审核、提交与 CI**

`go test -json -count=1 -timeout 30m ./...` → `%TEMP%\lithe-full-round51.json`，保留失败并隔离，不称全绿若失败。启动无实现上下文的新独立审核子代理，只给目标/规格/改动/验证；逐条核实修复/重跑。确认后 `git add` 全部本轮文件、`git diff --cached --check`、提交（如 `feat(sidebar): show read-only submodule status`），push 并查三平台 CI；成功（或真实失败）回填计划/CHANGELOG，docs-only 提交 push 并查其 CI。最终 `HEAD=origin`、工作树干净、无残留、目标保持 active；**不勾整条 M3、也不宣称“简单更新”已实现**。
**全量第1遍未clean**：10:00:50→10:23:55 **1385.192s exit1**，`%TEMP%\lithe-full-round51.json`
586,992B，**698 pass / 3 fail / 5 skip**（706 actions），新 3 个子模块测试均 PASS。
失败① `TestLoadCommitDetailSignatureStates` 14.46s：`commit_signature_test.go:215`
夹具 `git diff` 报 `runtime error R6016? - not enough space for thread data`；②
`TestTagOperationsAndRemotePush` 3.55s：`parity_ops_test.go:739` `git [commit -m base]`
`fork/exec D:\Install\Git\bin\git.exe: Access is denied.`；③
`TestPushDialogDefaultsRemoteBranchAndForce` 0.05s：Push 对话框缺 URL（在②之后失败）。
三个失败逐条隔离复跑均 PASS（7.03s/4.74s/0.04s；日志 `isolated-*-r51.txt`），原文保留
`full-round51-attempt1-failure.json`，不称根因已解。
**全量第2遍（retry）clean**：10:25:32→10:42:31 **1018.614s exit0**，
`%TEMP%\lithe-full-round51-retry.json` 583,040B，**701 pass / 0 fail / 5 skip**（另
benchrepo package skip），无 DATA RACE/R6016/挂起/启动异常标记。与 R50 final 703→706：
**added 3 子模块测试全 PASS、missing 0**；第1遍 3 个 fail 在 retry 均 PASS，5 skip 相同。
retry 后仅把 `buildSidebarRows` 注释更新为提及只读子模块行（comment-only，无行为改动；
之后只跑静态/定向）。**独立审核/提交/CI待回填**。

## 审核修复记录（第一轮独立审核：无阻断）

无实现上下文的第一轮独立审核确认目标/只读行为/无 `.gitmodules` 早退/并发槽位/文档与
截图基本一致，未发现阻断；以下意见逐条核实，均属实并已修（不是宣称未修）：

1. **中低边界 bug：路径尾部 ` (copy)` 被误当 describe 截断。** 初版用
   `LastIndex(rest, " (")` 启发式；真实 Git 的未初始化/冲突行可为
   `-<oid> vendor/lib (copy)`、`U<全零> vendor/lib (copy)`，会被截成 `vendor/lib`。
   已改为：`.gitmodules` 存在时先读 `git config -f .gitmodules --null --list` 的
   `submodule.*.path`（NUL key/value 记录、要求末尾 NUL、筛选/排序/空值报错），再由
   `submodulePathFromStatus` 精确匹配或最长已知路径后接 ` (` 且整串 `)` 结尾才剥离
   describe；未知路径报错以拒绝畸形输出（`parseSubmodulePaths` /
   `submodulePathFromStatus` / `parseSubmoduleStatus(data, knownPaths)`）。
   同时把状态命令改为**顶层** `git submodule status --`（不递归）：嵌套子模块路径不在根
   `.gitmodules` 的顶层已知路径中，递归会产生无法消歧项；本步明确只展示顶层，文档同步。
   回归：`TestParseSubmoduleStatus` 的 `vendor/lib (copy)` 未初始化、`vendor/conflict (copy)`
   64 位全零冲突、`vendor/lib` 带 describe、未知路径/前缀碰撞坏例；真实 Git
   `TestLoadMetaReadsSubmodules` 改用 `vendor/my lib (copy)` clean→deinit；新
   `TestParseSubmodulePaths` 覆盖空格/括号 path、非 path 项忽略、无末尾 NUL/空 value 坏例。
2. **证据措辞过强。** count10 第1遍新真实 Git 测试 `git submodule status failed (exit -1)`
   的 Stderr 为空，同样可能是 10s 超时；计划/CHANGELOG 已改为“Git 子进程层失败、未到解析/
   状态断言，可能启动异常或超时，原因未定”，只有旧 `git rev-parse failed: error launching
   git:` 称启动失败。失败日志原文保留，不改写。
3. **冲突态全零 OID 是占位。** `U` 输出 Git 的全零 OID，不是实际提交；`model.go`/
   `docs/data-model.md` 注释与正文均明确，测试用真实 40/64 位全零 OID（不再只用非零 `B`），
   文档说明界面不显示 OID、不得把占位当真实提交用于后续。
4. **计划旧口径残留。** 头部目标/架构/边界、步骤 1 测试片段与真实路径、步骤 2 签名与解析
   规则、步骤 5 label/commit、步骤 6 文档条目、失败措辞均改为最终 known paths + 顶层命令、
   `路径 · 状态`（不显示短 OID）、全零占位；旧初版证据显式标注“审核修复前”。
5. **测试硬化。** 新增 `TestReadSubmodulesSkipsGitWithoutGitmodules`：把 runner 的 git
   可执行文件指向不存在的路径，无 `.gitmodules` 的 `readSubmodules` 仍返回空且不调用
   git；`TestSidebarView` 不再吞 `tt.Click` 错误；覆盖双击不改 pick/historyRef、完整
   `sidebarView` 按路径过滤出现“没有子模块”空态再恢复、清除过滤后行恢复。
   右键实测 MyGo 文本默认可打开 `["Copy","-","Select All"]`（不是应用自定义菜单）；全局
   规格要求侧栏文本可复制，因此测试只允许这三项且断言 pick/historyRef 不变，另断言
   `sidebarMenuItems(subRow,false)` 为空；文档从“无右键菜单”收紧为“无应用自定义右键项，
   默认文本复制/全选可用”，不宣称右键完全无菜单。该项是审核后核实的新事实并已同步。

审核提出的重跑要求已执行：第一轮审核修复后的代码重新静态检查、定向 count1 10 top PASS，
并重跑 `-count=10`、`-race` 与全量；证据与再次独立审核/提交/CI 的结果见步骤 9 与最终
交付记录。
**第一轮审核修复后确定性验证（第二轮复核阻断修复前的代码）**：110 根 Go 文件
gofmt0/无行尾空白/`git diff --check`0/`go tool mygo
vet .` exit0；定向 count1 **10 top PASS / 0 fail，包 17.745s**
（`targeted-count1-postreview.txt`）；同组 `-count=10` **100 top PASS / 0 fail，包
229.598s**（`targeted-count10-postreview.txt`，无 R6016/启动失败/DATA RACE 标记）；
`-race` PASS 包 **18.441s**，无 WARNING（`targeted-race-postreview.txt`）。这些仍不是
最终代码结果：第二轮复核又发现布尔无值 `.gitmodules` 的解析阻断，见下。

### 第二轮独立复核：阻断 bug（已修）

复核者用真实临时 Git 仓库证明：`.gitmodules` 合法的无值布尔项（如
`[submodule "..."]` 下单独一行 `active` 或 `fetchRecurseSubmodules`）在
`git config -f .gitmodules --null --list` 输出 `submodule.<name>.active\0`（无 `\n`），
同时 `git submodule status --` exit0；前一版 `parseSubmodulePaths` 在判断 key 是否
`submodule.*.path` 之前对所有非空 record 要求 `\n`，于是对合法配置报
`submodule paths: malformed record`，令整个 `loadMeta` 失败。**属实且是阻断，已修**：
现在先 `bytes.Cut(record, "\n")`，仅对 `submodule.*.path` 要求有 value 且非空；其它
无值布尔项与有值非 path 项都忽略。`TestParseSubmodulePaths` 有效数据加入
`submodule.vendor/my lib.active` 与 `.fetchRecurseSubmodules` 两种无值记录，坏例加入
`submodule.foo.path\0`（path 无 value 分隔）；真实 `TestLoadMetaReadsSubmodules` 在
deinit 后向 `.gitmodules` 追加 `\tactive\n` 再 loadMeta，仍 PASS。刚跑这 4 个解析/真实
测试 PASS（包 13.927s，真实测试 12.66s）。

**第二轮阻断修复前的全量尝试（postreview attempt1）**：11:14:14→11:33:42
**1167.99s exit1**，`%TEMP%\lithe-full-round51-postreview.json` 584,888B，
**702 pass / 1 fail / 5 skip**（708 events），所有子模块相关测试 PASS；唯一失败
`TestRemoteAndPushAndPullOperations` 14.87s：`parity_ops_test.go:262` `fetch options:
git fetch failed: fatal: unpack-objects failed`；隔离复跑 PASS **20.72s**
（`isolated-remote-push-pull-r51-postreview.txt`）。原文另存
`full-round51-postreview-attempt1-failure.json`，不称 clean、不称根因已解；且这是
optional-bool 修复前代码结果。随后对最终代码重跑静态/10 top 定向、count10、race、全量，
结果待回填；再次独立复核/提交/CI 也待回填。

**optional-bool 修复后（第二轮复核关闭阻断时）**：110 根 Go 文件 gofmt0/无行尾空白/
diffcheck0/vet0；定向 count1 **10 top PASS / 0 fail，包 20.051s**
（`targeted-count1-postreview2.txt`）；同组 `-count=10` **100 top PASS / 0 fail，包
202.338s**（`targeted-count10-postreview2.txt`）。复核者独立复跑这三个纯/早退测试 PASS，
并发跑同组真实 Git 用例时一次 `gitrefs_test.go:650: git submodule status failed (exit -1)`
（空 Stderr），**隔离重跑 PASS 21.48s / 包 21.998s**；该次不称 clean，属已记录的
Git 子进程层间歇，不归因于 optional-bool 修复。复核者另确认 `TestParseSubmodulePaths -count=10` PASS（包 0.462s）、gofmt/diffcheck/vet 全过，并关闭阻断。

**复核者剩余非阻断意见的处理**：

1. 右键测试原先 `if err == nil { … }` 会在 RightClick 返回错误时静默跳过菜单白名单。
   已加严为显式 `switch`：`err == nil` 时 `tt.Menu()` 必须非空且只能
   `Copy`/`-`/`Select All`，随后 `tt.CloseMenu()`；非 nil 只接受包含
   `"opens its own menu"` 的“无菜单可开”错误（相当于无右键菜单，要求满足），其他错误
   `Fatalf`。`sidebarMenuItems(subRow,false)` 长度为 0 的断言仍保留。该改动只加严测试，
   不改生产代码。加严后重跑最终 count1 **10 top PASS / 0 fail，包 20.206s**
   （`targeted-count1-r51-final.txt`）；最终 count10 **100 top PASS / 0 fail，包 220.898s**
（`targeted-count10-r51-final.txt`），`-race` PASS 包 **18.829s** 无 WARNING
（`targeted-race-r51-final.txt`）。**最终全量第一次（final attempt1）未 clean**：
11:48:30→12:07:09 **1119.621s exit1**，`%TEMP%\lithe-full-round51-final.json` 586,417B，
**701 pass / 2 fail / 5 skip**（708 events；2 个 fail 是同一顶层测试及其子测
`TestRemoteNetworkFailureKeepsUiResponsive` / `/fetch`，24.80s）；原文
`ui_network_failure_test.go:112` 夹具 `git update-ref` 输出 `runtime error R6016`。所有
子模块相关测试 PASS。隔离复跑顶层测试 **PASS 19.99s / 包 20.406s**
（`isolated-remote-network-failure-r51-final.txt`）。原文另存
`full-round51-final-attempt1-failure.json`，不称 clean、不称根因已解。未改代码，已在同
最终树启动第二次全量 `%TEMP%\lithe-full-round51-final2.json`，结果待回填。
2. “子模块内部提交的 Git 元数据变化可能不触发根 watcher 自动刷新”：复核者标为非阻断；
   本小项只做只读状态展示，未改文件监听，属于后续简单更新/刷新阶段范围，不宣称已修。
   在此期间状态会在下一次 Meta 刷新（打开仓库、显式刷新或其他已监听变更）时读取。

### 最终全量多次尝试（最终代码；均保留失败原文，均未称 clean）

- **第1次**（上）：11:48:30→12:07:09 **1119.621s exit1**，701 pass / 2 fail / 5 skip；
  `TestRemoteNetworkFailureKeepsUiResponsive` / `/fetch`，`runtime error R6016`；隔离
  PASS 19.99s。日志 `full-round51-final-attempt1-failure.json`。
- **第2次**：12:08:11→12:22:08 **837.235s exit1**，585,441B，**700 pass / 3 fail / 5
  skip**（708 events）；失败 `TestDiscardUnstagedRestoresFromIndex` 2.34s
  （`gitops_test.go:350` `git [add -- seed.txt]: exit status 1` + `error launching git:`）
  与 `TestStashStagedOnlyAndAllReal` / `/staged-only`（top+subtest，`parity_ops_test.go:625`
  `git [stash list]: exit status 0xffffffff`）。隔离复跑两条均 PASS（3.39s / 10.32s，包
  14.201s；`isolated-discard-stash-r51-final2.txt`）。日志
  `full-round51-final2-attempt2-failure.json`。该次启动前曾见 1 个 `go` 进程正在退出；
  第3次启动前则等了 8s 到 `go`/Lithe 进程清零后再启动，仍出现 R6016。
- **第3次**：12:23:15→12:38:37 **921.993s exit1**，585,729B，**702 pass / 1 fail / 5
  skip**；唯一失败 `TestCommitRoundTripsMessageAndAmendKeepsAuthor` 3.74s
  （`gitops_test.go:523` message-only amend 夹具输出 `runtime error R6016`）；隔离复跑
  PASS 5.95s / 包 6.295s（`isolated-amend-r51-final3.txt`）。日志
  `full-round51-final3-attempt3-failure.json`。
- 三次最终树 full 全部子模块相关测试 PASS，失败均在 Git/Windows CRT 进程层
  （R6016/启动/退出状态异常），隔离全部 PASS，但 **三次 exit1、从未 clean**；不称根因
  已解。修复 optional-bool 前的 `full-round51-postreview-attempt1-failure.json` 及更早
  初版全量证据也全部保留。是否按放宽验收先例带这些失败提交需独立复核者判断。

**独立复核最终裁决（无剩余阻断）**：复核者独立重算了三份最终全量日志（计数/耗时/大小一致，
三次无 DATA RACE、5 个 skip 相同、所有子模块测试 PASS）、核对了隔离日志及加严后的右键
测试，并独立跑了 `TestSidebarView`、解析/早退测试、gofmt/diffcheck/vet。裁决：代码、测试、
文档可接受；依据用户放宽验收授权及 R47–R49 先例，可带三次最终 full 失败记录提交 push，
以三平台 CI 为下一验收门，不必无改动反复重跑本地 full。**不得说全量通过/全绿/根因已解**；
这是经独立复核确认的验收例外。步骤 9 必须保持 `[ ]` 直到实现提交 push 后 CI 三平台
completed/success（并核对 head SHA），随后在计划写明：“按用户放宽验收例外提交：本地
最终树 full 三次为 701/2/5、700/3/5、702/1/5，均 exit1、从未 clean；失败原文保留、
逐项隔离 PASS、不归因/不称根因已解；由 CI 三平台 success 验证”。CI 若失败/取消则如实
记录、不勾完成。docs-only 回填后也查其 CI；最终 HEAD=origin、工作树干净、无残留，目标
保持 active；不勾整条 M3、不称“简单更新”已实现。
