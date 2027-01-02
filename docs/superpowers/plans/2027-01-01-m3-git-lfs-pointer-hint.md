# M3 Git LFS 指针提示 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:subagent-driven-development（推荐）或 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 当选中文件差异的旧侧或新侧是 Git LFS 指针文件时，显示明确警告“这是 Git LFS 指针，不是文件实际内容”，并保留可用的文本 diff/hunk 操作；不下载内容、不调用 `git lfs`、不自动改配置。小扩展名二进制文件（如 `.bin` pointer）也必须识别，不能只显示“二进制不可预览”。

**架构：** `gitdiff.go` 新增 `< 1024` 字节约束的 `isLFSPointer`（UTF-8、`version` URL、`oid sha256:<64hex>`、`size <十进制>`、可选 `ext-N-name sha256:<64hex>`；version 后键按字节字典严格升序、ext priority 唯一；允许 CRLF，不把普通文本/正文伪 pointer 识别）。`diffSide` 加 `lfs bool`，`FileDiff` 加 `LFSPointer bool`；对象侧/工作区侧把小型二进制扩展名文件的 pointer 检测提前到二进制早退之前，组合后仅 Text/Binary/TooLarge 保留 `LFSPointer`。`ui_diff.go` 在差异体顶部用 `ant.Alert` 警告（文本 diff 仍显示编辑器与 hunk；binary/too-large 也能看到警告）。不新增 LFS 专用 git 命令/调用（<1024B 明显二进制扩展名沿用既有 `cat-file blob` 读取），不新增配置、不改变 LFS 文件实际内容的读取上限。

**范围边界：** 只提示“内容是指针”，不判断某个路径是否被 `.gitattributes` 配置为 LFS、不检查/下载 LFS 对象、不做 LFS 管理、不调用 git-lfs、不替代 Git。指针在旧侧/新侧任一出现即警告（可能是 index 中 pointer 对工作区实际内容，或反之）。不勾整条 M3。

**文件：**
- 生产：`model.go`、`gitdiff.go`、`ui_diff.go`
- 测试：新增 `lfs_pointer_test.go`；必要时更新 `gitdiff_test.go`、`ui_diff_test.go`
- 文档：`docs/data-model.md` §7、`docs/architecture.md` §4.2 附近/§5.5 文本、`docs/interactions.md` §7、`docs/roadmap.md` M3 进展、`CHANGELOG.md`、`docs/acceptance/m3/README.md`
- 截图：`docs/acceptance/m3/git-lfs-pointer-{light,dark}.png`（1080×700，`ui.NewTester`，非真机）
- 计划：`docs/superpowers/plans/2027-01-01-m3-git-lfs-pointer-hint.md`

---

### 任务 1：LFS pointer 内容识别（TDD）

- [x] **步骤 1：写识别失败测试**

`lfs_pointer_test.go` 新增 `TestIsLFSPointer`：
- 真：标准 LF pointer（version/oid sha256:64 lowercase hex/size/末尾换行）、CRLF、无末尾换行、legacy version URL、带可选 `ext-N-name sha256:<64hex>` 的 pointer；1023 字节边界为真。
- 假：空、普通文本、错误 version、无 oid/无 size、oid 长度/大小写错误、非数字 size、重复键、`size` 在 `oid` 前、重复 ext priority、ext 乱序、未知键、前导空格、空行/多余行、含 NUL 或非法 UTF-8、1024 字节边界。
运行 `go test -run '^TestIsLFSPointer$' .`，预期编译失败（`isLFSPointer` 未定义）。

- [x] **步骤 2：实现 `isLFSPointer`**

`gitdiff.go` 定义 `maxLFSPointerBytes = 1024`、`isLFSPointer(data []byte) bool`。按 LFS pointer spec：总长度必须 `<1024`（包含扩展行），且为 UTF-8 文本；允许 CRLF（转换后不允许孤立 CR），可选末尾 LF；第一行只接受
`version https://git-lfs.github.com/spec/v1` 或旧 `https://hawser.github.com/spec/v1`；其余每行严格一个空格 `key value`（value 不可再含空格），键符合 `[a-z0-9.-]` 规则；version 后键必须按字节字典**严格升序**（`ext` 在 `oid` 前、`oid` 在 `size` 前），`ext-<单个数字>-<name>` 的 priority 必须唯一；`oid` 必须唯一且为 `sha256:`+64 位小写十六进制；`size` 必须唯一且为可解析的非负十进制；ext value 为同样的 `sha256:<64hex>`。缺 oid/size、重复键、乱序、其它键、格式不符一律 false。不把正文里的伪 pointer 或随机小文件当 pointer。

运行步骤 1 测试，预期 PASS；`go test -run '^TestIsLFSPointer$' -count=10 .` 预期 PASS。

---

### 任务 2：真实 diff 识别（对象/工作区/组合）

- [x] **步骤 3：写真实 Git 集成测试**

`lfs_pointer_test.go` 新增 `TestLoadFileDiffDetectsLFSPointer`，用真实 `newTestRepo` 临时仓库和 `.bin` 路径（二进制扩展名）：
1. 未跟踪 `asset.bin` 写入标准 pointer：`loadFileDiff(DiffUnstaged, Untracked=true)` 应为 `DiffText`、`LFSPointer=true`、`Old=""`、`New==pointer`；不能被“二进制文件不可预览”截走。
2. `git add` 后 `DiffStaged` 从 index 读 pointer：`Kind=DiffText`、`LFSPointer=true`。
3. commit 后把工作区改成含 NUL 的实际二进制内容：`DiffUnstaged` 应为 `DiffBinary`、`LFSPointer=true`（旧侧 pointer 仍能提示）。
4. 再把工作区改回新 pointer、add、commit：`DiffCommit` 对第一父/新提交应 `DiffText`、`LFSPointer=true`、`Old==旧pointer`、`New==新pointer`。
5. 未跟踪普通小 `.bin` 文本非 pointer：仍 `DiffBinary`、`LFSPointer=false`；普通文本 diff 的 LFSPointer 默认 false（零值）。
运行该测试，预期在第1断言失败（当前 `.bin` 被扩展名早退成 binary 且无字段）。

- [x] **步骤 4：实现 side 标志与检测接入**

`model.go` 的 `FileDiff` 加 `LFSPointer bool`；`gitdiff.go` 的 `diffSide` 加 `lfs bool`。
`loadObjectSide`：`isBinaryExtension` 只在 `size >= maxLFSPointerBytes` 时早退 `DiffBinary`；小于 1024 字节则读 blob 调 `isLFSPointer`，命中返回 `DiffText` 文本 side 并置 `lfs=true`，否则非 pointer 仍按原逻辑 `DiffBinary`（或文本/NUL 判定）。对普通扩展名 pointer 的检测同样在读完文本后、进入文本 diff 前执行。
`loadWorktreeSide`：对小型二进制扩展名仍打开读取（≤1023B）并在返回 Binary 前做 pointer 检测；命中把 side 的 `lfs=true` 且保持文本；
大文件（≥1024B）仍按扩展名早退不读。`readWorktreeContent` 的 NUL/2MiB 逻辑不变。
`combineDiffSides`：结果 `Kind` 为 `DiffText`/`DiffBinary`/`DiffTooLarge` 时置
`LFSPointer = oldSide.lfs || newSide.lfs`；`DiffSpecial`/`DiffMissing` 不设 flag（特殊条目/缺失说明优先）。
运行步骤 3 测试，预期 PASS；再跑 `go test -run '^(TestIsLFSPointer|TestLoadFileDiffDetectsLFSPointer|TestLoadFileDiff|TestDiffSpecial|TestDiffViewKinds)$' -count=1 .` 预期 PASS。

- [x] **步骤 5：自查性能/缓存/边界**

确认大扩展名二进制（≥1024B）仍不读内容、不新增 LFS 专用 git 调用（<1024B 明显二进制扩展名沿用既有 `cat-file blob` 读取）；非 LFS 文件 `LFSPointer=false` 且缓存键/值保持；pointer 检测只在读到的有界文本（≤2 MiB，实际 pointer <1024）上进行；新字段作为 FileDiff 值的一部分随既有缓存/Async 传递。检查 sides 任一 pointer 对所有组合的 Kind 分类合理，不改变现有二进制/过大/特殊/缺失行为。若发现误报，完善测试后修检测器，不能放过假阳性。

---

### 任务 3：Diff 区提示与测试

- [x] **步骤 6：写 UI 提示测试**

`ui_diff_test.go` 新增 `TestDiffViewShowsLFSPointerHint`，用 `newDiffFixture`：
- 文本 pointer：假 `loadFileDiff` 返回 `DiffText`、`Old/New` 为 pointer、`LFSPointer=true`；等待提示文本和 `Old text` 同时出现，断言 `New text`、`差异块 (1)` 仍在，`Untracked()` 为空。
- 二进制 pointer side：返回 `DiffBinary`、`LFSPointer=true`、大小；等待提示出现，不要求 `Old text`。
- 过大 pointer side：返回 `DiffTooLarge`、`LFSPointer=true`；同时看见 LFS 警告、文件过大警告与文本 diff。
运行，预期新测试失败（当前无提示）。
再加普通非 pointer 文本断言 `!tt.HasText(lfsPointerHint)`（可并入既有 `TestDiffViewTextAndLayout`）。

- [x] **步骤 7：实现差异区警告**

`ui_diff.go` 新常量/文案：`Git LFS 指针：差异的一侧或两侧是 Git LFS 指针文本，不是文件的实际内容。获取内容请使用 git lfs（例如 git lfs pull）。`
新增 `diffLFSPointerNotice(t)` 用 `ant.Alert(文案, ant.AlertType(ant.StatusWarning), ant.AlertShowIcon(true), ant.AlertBanner())`、`s.Padding(4,8), s.Shrink(0)`。
`diffBody`：
- 文本/默认分支：当 `patch != nil` 或 `LFSPointer` 时使用既有 Column 结构，在 hunk 区与 `diffEditor` 前放警告；非 LFS 无 patch 的路径不变。
- `DiffTooLarge`：在既有“文件过大”Alert 前放本警告。
- `DiffBinary`：`LFSPointer` 时在顶部警告后仍显示“二进制文件不可预览 + size”，否则维持原 `diffMessage`。
- `DiffSpecial`/`DiffMissing` 保持不变。
运行步骤 6 测试，预期 PASS；再跑 Diff/History 相关回归。

---

### 任务 4：文档、截图与证据

- [x] **步骤 8：同步文档**

`docs/data-model.md` §7 写 `LFSPointer bool` 与检测规则（<1024B、version/oid/size/可选 ext、CRLF、小扩展名先检测、组合条件）；§3/§7 相关示例保持。
`docs/architecture.md` 差异规则处补“小文件 pointer 检测在二进制扩展早退前；LFS 只提示不调用 git-lfs；不新增 LFS 专用 git 调用”；`docs/interactions.md` §7 补差异区警告与仍显示文本/hunk 的说明。
`docs/roadmap.md` M3 进展加“Git LFS 指针提示已实现，不勾整条 M3”；`CHANGELOG.md` 顶部第49轮条目摘要实现/测试/证据。

- [x] **步骤 9：生成并查看浅/深色紧凑截图**

临时 env-gated `ui.NewTester` 生成器（1080×700、light/dark、紧凑密度）在 History 选中含 pointer 差异的提交，diff 显示警告 + pointer 文本 diff；保存
`docs/acceptance/m3/git-lfs-pointer-{light,dark}.png` 后删除生成器。
人工查看两图能看到顶部 Git LFS 警告、指针文本与文件路径；`docs/acceptance/m3/README.md` 明确 Tester 进程内非真机/CUA、仅提示视觉证据；旧 M1/parity 图不整体重生成，本轮只新增 LFS 截图。核对 PNG 尺寸/大小。

---

### 任务 5：验证、独立审核与交付

- [x] **步骤 10：确定性验证**

`gofmt -l`、`git diff --check`、`go tool mygo vet .`；运行 LFS 相关定向
`-count=1`/`-count=10` 与 `-race`；记录通过数、包耗时、无 warning；确认无 `zz_*` 临时文件、无 Lithe/APPDATA 残留。关联二进制首帧/缓存/特殊 diff 测试也跑。
**修前首版确定性（审核阻断修复前）**：110 个根 Go 文件 `gofmt -l` 无输出、无行尾空白、`git diff --check` 0、
`go tool mygo vet .` exit0。LFS 定向 5 测试 count1 **5 top+7 子测 PASS，0 fail，
包12.012s**（`%TEMP%\lithe-r49-evidence\lfs-targeted-count1.txt`）；同 5 测试
`-count=10` **50 top+70 子测 PASS，0 fail，包111.453s**（`lfs-targeted-count10.txt`）；
`-race` PASS包 **9.559s** 无 WARNING（`lfs-targeted-race.txt`）。相关
diff/cache/hunk/binary 回归 **exit0 包204.291s**（`%TEMP%\lithe-r49-diff-regression.txt`）。
临时截图生成器已删（`zz=0`）、无 Lithe 残留；截图 79252/80732B。

**独立审核阻断与修复**：审核用本机 `git-lfs/3.7.1 pointer --check` 复现
`isLFSPointer` 误收 `version→size→oid` 与重复 ext priority（均 exit1），当时测试未
覆盖。修复：version 之后的键按字节字典**严格升序**（`previousKey` 拒重复/乱序，
因此 ext→oid→size）；`seenExtPriority [10]bool` 拒重复 priority；
`TestIsLFSPointer` invalid 表补 `size before oid`、`duplicate ext priority`、
`unsorted ext keys`（合法 ext 样例经本机 `git lfs pointer --check --strict --stdin`
exit0；size-before-oid 默认 `--check` exit1）。审核指出原进程措辞不准确，文档/CHANGELOG
已改为准确的“不新增 LFS 专用 git 命令/调用（<1024B 明显二进制扩展名沿用既有
`cat-file blob` 读取；≥1024B 仍不读）”。

**修后确定性**：110 根 Go 文件 gofmt 0、无行尾空白、diffcheck 0、vet exit0；
LFS 定向 count1 **5 top+7 子测 PASS，0 fail，包8.830s**
（`%TEMP%` 的 `lithe-r49-evidence/lfs-targeted-count1.txt`）；`-count=10` 第一遍
**49 top PASS/1 fail、70 子测 PASS，包108.822s**：第6次迭代
`TestLoadFileDiffDetectsLFSPointer` 8.38s，`lfs_pointer_test.go:132`
`git [rev-parse HEAD~1]: exit status 1` / `error launching git:`（既有 Windows
Git 启动异常签名，不称根因已解；原文 `lfs-targeted-count10-postfix-attempt1-failure.txt`）；
第二遍 **50 top+70 子测 PASS，0 fail，包109.820s**（`lfs-targeted-count10.txt`）；
`-race` PASS 包 **16.784s** 无 WARNING（`lfs-targeted-race.txt`）；修后
diff/cache/hunk/binary 回归 exit0 包 **191.211s**（`lithe-r49-diff-regression.txt`，
副本 `diff-regression-postfix.txt`）。**修后未再跑本地 full**。临时生成器已删
（`zz=0`）、无 Lithe 残留；截图 79252/80732B。

**修后复核与测试去遮蔽**：复核确认生产修复正确、阻断解除；但指出 `duplicate ext priority`
初版样例 `ext-0-foo→ext-0-bar` 字典逆序，先被排序检查拒绝，未触达 `seenExtPriority`。
已把 invalid 样例改为字典升序的 `ext-0-bar→ext-0-foo`（改名
`sorted duplicate ext priority`），`unsorted ext keys` 仍单独测排序。正常
`TestIsLFSPointer` count1 PASS、包1.160s；count10 PASS、包0.363s（证据
`lfs-pure-final.txt`、`lfs-pure-final-count10.txt`）。工作树外临时 overlay **仅禁用
priority 拒绝**（`if false && seenExtPriority[priority]`）后该测试 FAIL：
`lfs_pointer_test.go:82: sorted duplicate ext priority: non-pointer was recognized
(len 290)`，证明确实触达 priority 检查（`priority-overlay-mutation-probe.txt`）；
overlay 临时文件已删。审核结论：阻断解除，可按用户放宽授权记录 full 例外
commit/push、由 CI 三平台验证（不要求再等本地修后 full clean）。**提交/CI结果见步骤12**。

- [x] **步骤 11：全量验证与独立审核**

运行 `go test -json -count=1 -timeout 30m ./...` → `%TEMP%\lithe-full-round49.json`，解析起止、pass/fail/skip、新测试、DATA RACE/R6016/挂起；失败如实记录并隔离，不称全绿/根因已解。把 diff/验证/文档/截图发独立审核者，逐条处理；确认后可提交。若本地 full 出现已知间歇，需审核者明确是否按用户“放宽条件”记录例外后推进。
**修前首版全量第1次未clean**：06:43:05→07:01:09 **1083.874s exit1**，
`%TEMP%\lithe-full-round49.json` 580,651B，**693 pass/2 fail/5 skip**（另benchrepo
package skip）、无 DATA RACE/挂起/本run无R6016字符串。两 fail 均旧测试的 git 进程
启动异常：① `TestLoadCommitDetail` 6.26s，`gitlog_test.go:460` `git commit -q
--allow-empty -m empty`: exit status 1 + `error launching git:`，隔离 PASS11.34s
（包11.742s，`%TEMP%\lithe-r49-evidence\isolated-load-commit-detail-r49.txt`）；
② `TestDialogsDeleteBranchConfirmAndForce` 65.31s，`ui_dialogs_test.go:285` timed
out waiting for force deleted，界面含 `fork/exec D:\Install\Git\bin\git.exe: Access
is denied.`，隔离 PASS7.51s（包8.129s，`isolated-delete-branch-dialog-r49.txt`）。
与R48 full集合比对：old_total694→new700，**added 6 actions全部PASS**（3 top-level+
3子测），**missing 0**；R48失败`TestConflictBannerRealRebaseContinue`本轮转PASS，
上述2条旧PASS本轮fail；5 skip相同。不归因环境噪声、不称根因已解/全绿。**该 full
是审核阻断修复前版本**；审核明确修后不强制再等本地 full clean，可在修后确定性重跑
通过后提交/push、由 CI 全量继续验证；修后已重跑 LFS 定向/count10/race 与相关
diff 回归（见步骤10）。**修后复核/测试去遮蔽及敏感性探针见上**；审核确认阻断解除，按用户放宽授权记录本地 full 未clean的例外提交/push，由 CI 三平台继续验证（不要求本地修后 full clean）。**提交/CI结果见步骤12**。

- [x] **步骤 12：提交、push、CI 闭环**

`git add` 全部本轮文件，提交（如 `feat(diff): hint Git LFS pointer files in diff view`），push 并查 CI 三平台实际结果，回填计划/CHANGELOG；保留失败/重试记录。不勾整条 M3，目标保持 active 继续后续阶段。
**提交/CI结果**：`git add` 14 项、`git diff --cached --check` 0；实现提交 **263c83b**
（2027-01-01 07:35:06+08:00，`feat(diff): hint Git LFS pointer files in diff view`，
14 files，560 insertions(+), 9 deletions(-)）。`git push origin HEAD:m1-everyday-mvp`
成功（23b91b8..263c83b，HEAD=origin）。CI **run 53056283731**（head `263c83b`，
attempt1）**completed/success**：Ubuntu 23:35:35Z→23:38:03Z、macOS
23:35:23Z→23:38:03Z、Windows 23:35:23Z→23:40:11Z（run updated 23:40:12Z），三平台
success。复核允许的本地 full 例外保留：修后未再跑 full，旧 full 是修前未clean版本，
不称全绿/根因已解。随后 docs-only 回填提交（本文件+CHANGELOG）并查其 CI；不勾整条
M3，目标保持 active 继续后续阶段。
