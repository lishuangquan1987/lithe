# M3 提交签名状态展示 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:subagent-driven-development（推荐）或 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 在 History 与 Search 选中的提交详情中显示 Git 对提交签名的校验结果：未签名、有效、无效、有效但签名者未受信任、无法检查、已过期、密钥已过期、已吊销，以及“已签名但无法验证”（例如 SSH 签名未配置 allowedSignersFile 时 Git 返回 N 但提交仍有签名头）；并显示 Git 报告的签名者和签名密钥指纹（`%GF`，签名所用密钥的指纹）。只展示状态，不创建签名、不管理密钥、不替代 Git 验签。

**架构：** `CommitDetail` 新增 `Signature CommitSignature`；`gitlog.go::loadCommitDetail` 在原有变更文件读取外，调用 `readCommitSignature` 执行
`git cat-file commit <hash>` 的有界头部先判断存在 `gpgsig`/`gpgsig-sha256` 签名头；无签名头直接 None；有签名头再用
`git log -1 --no-patch --no-show-signature --no-decorate -z --format=%G?%x00%GS%x00%GF <hash> --`，`parseCommitSignature` 将第一个字段映射为 `SignatureStatus`，后两个字段保存为 Signer/Fingerprint；有签名头但 `%G?=N` 时记 `SignatureUnverified`，不能误报未签名。`ui_history.go::historyDetailLoaded` 在提交元数据中显示状态行；History 和 Search 共用该详情视图。`buildHistoryArgs` 同时加 `--no-show-signature`，避免用户开启 `log.showSignature=true` 后 Git 的额外验签输出污染日志记录。

**范围边界：** 不改提交路径、不新增配置字段、不实现签名/密钥管理/密钥信任设置，不给日志列表添加新列，不改 `LogModel` 的 12 字段日志格式，不缓存验签结果。状态来自本机 Git 执行 `%G?` 时的校验结论；没有可信签名的提交仍如实显示未签名/无法检查。不勾整条 M3 或 roadmap 的复合条目。

**文件：**
- 修改：`model.go`、`gitlog.go`、`ui_history.go`（CommitDetail 类型、签名读取/解析、元数据展示）
- 测试：新增 `commit_signature_test.go`；更新 `ui_history_test.go`、`history_parity_test.go`（若需要）
- 文档：`docs/data-model.md` §6、`docs/architecture.md` §4.2/§5.2、
  `docs/interactions.md` §5.2、`docs/roadmap.md` M3 进展、`CHANGELOG.md`、
  `docs/acceptance/m3/README.md`
- 截图（生成）：`docs/acceptance/m3/commit-signature-light.png`、
  `docs/acceptance/m3/commit-signature-dark.png`（1080×700，`ui.NewTester`，非真机）
- 本计划：`docs/superpowers/plans/2027-01-01-m3-commit-signature-status.md`

---

### 任务 1：签名状态模型、解析与展示文案（TDD）

**文件：** `model.go`、`gitlog.go`、`ui_history.go`、`commit_signature_test.go`

- [x] **步骤 1：先写解析/文案失败测试**

`commit_signature_test.go` 新增：
1. `TestParseCommitSignature`：表驱动覆盖 `%G?` 的 `N/G/B/U/E/X/Y/R` 与未知单字节码；
   用 `code+"\x00Signer One\x00SHA256:abc\x00"` 验证状态、Signer、Fingerprint；并覆盖
   空记录、少于/多于 3 字段、空状态、多字节状态等格式错误须返回 error。
2. `TestSignatureSummary`：逐状态验证中文标签；Good 带签名者/指纹；Untrusted
   在签名者为空时仍显示指纹；None 返回“签名： 未签名”。

运行：
```powershell
go test -run '^(TestParseCommitSignature|TestSignatureSummary)$' .
```
预期：编译失败（`CommitSignature`、`SignatureStatus`、`parseCommitSignature`、
`signatureSummary` 未定义）。

- [x] **步骤 2：实现模型、解析和文案**

`model.go`：新增 `SignatureStatus`（`SignatureNone`, `SignatureGood`, `SignatureBad`,
`SignatureUntrusted`, `SignatureCheckFailed`, `SignatureExpired`, `SignatureKeyExpired`,
`SignatureRevoked`, `SignatureUnknown`, `SignatureUnverified`；零值为 None）与
`CommitSignature{Status, Signer, Fingerprint}`；`CommitDetail` 增加
`Signature CommitSignature`。`SignatureUnverified` 专用于“对象有签名头但 Git 的
`%G?` 给出 N（典型为未配置 allowedSignersFile）”，不写进 `%G?` 单字节映射。
`gitlog.go`：`parseCommitSignature(data []byte)` 按 NUL 切分（允许末尾空片），严格
3 字段，状态必须单字节；`N`→None、`G`→Good、`B`→Bad、`U`→Untrusted、
`E`→CheckFailed、`X`→Expired、`Y`→KeyExpired、`R`→Revoked，其它单字节→Unknown；
Signer/Fingerprint 去首尾空白。`ui_history.go` 增加
`signatureStatusLabel`、`signatureSummary`（`签名： <标签>`，有 Signer/Fingerprint
时追加 ` · 签名者：…` / ` · 密钥指纹：…`，None 不追加）及
`signatureStatusTone(t,status)`（Good→Success，Bad/Revoked→Danger，其余签名非 Good
状态→Warning，None→TextMuted）。

运行步骤 1 测试，预期 PASS；`go test -run '^(TestParseCommitSignature|TestSignatureSummary)$' -count=10 .` 也 PASS。

---

### 任务 2：真实 Git 签名读取与详情整合

**文件：** `gitlog.go`、`history_parity_test.go`、`commit_signature_test.go`

- [x] **步骤 3：写真实 Git 签名状态与配置污染测试**

`commit_signature_test.go` 新增 `TestLoadCommitDetailSignatureStates`：
- 用 `newTestRepo` 的未签名根提交验证 `loadCommitDetail` 返回
  `SignatureNone`，Files 语义不变。
- 用本机 `ssh-keygen -t ed25519 -N ""` 生成临时密钥（缺失则明确 `t.Skipf`），
  在临时仓库配置 `gpg.format=ssh`、`user.signingkey`、
  `gpg.ssh.allowedSignersFile`，用 `git commit -S` 创建真实签名提交；读
  `loadCommitDetail` 应得 `SignatureGood`、Signer=`signer@example.com`、
  Fingerprint 含 `SHA256:`。
- 在 `log.showSignature=true` 配置下再读详情，`--no-show-signature` 必须保证解析
  成功（这也验证真实签名的文件列表仍被读回）。
- 用 `git cat-file commit` 原始对象追加一行后用
  `git hash-object -t commit -w --stdin` 创建篡改提交，`loadCommitDetail`
  应得 `SignatureBad` 且文件列表仍可用。
- 配置指向存在的空 allowedSignersFile（配置存在但不含签名者）时得
  `SignatureUntrusted`，Fingerprint
  与 Good 时相同；再撤销 allowedSignersFile 时 Git 返回 N 但 commit 仍有 gpgsig，
  必须得 `SignatureUnverified`（不能误报未签名）。
- 独立纯函数校验提交头识别：`gpgsig`/`gpgsig-sha256` 头为 true；消息正文中的伪
  `gpgsig` 行、普通未签名提交为 false。
- `TestLoadHistoryIgnoresLogShowSignatureConfig`：同一真实签名仓库配置
  `log.showSignature=true` 后，`loadHistory` 仍能解析提交，不把验签说明当字段。

运行：
```powershell
go test -run '^(TestLoadCommitDetailSignatureStates|TestLoadHistoryIgnoresLogShowSignatureConfig)$' -v -count=1 .
```
预期：编译/断言失败（签名读取未实现；history 在 config 下多输出而解析失败）。

- [x] **步骤 4：实现签名读取并接入 loadCommitDetail**

`gitlog.go` 新增常量 `commitSignatureFormat = "%G?%x00%GS%x00%GF"` 与
`readCommitSignature(ctx,g,rr,hash)`：先用有界 `g.run` 执行
`git cat-file commit <hash>`，`commitHasSignatureHeader` 只扫描头部段直到空行，
识别行首 `gpgsig ` 或 `gpgsig-sha256 `（不把正文里的相似行当签名；头部未结束
报错）；无签名头返回 None；有签名头再用 `g.read(... "log", "-1", "--no-patch",
"--no-show-signature", "--no-decorate", "-z", "--format="+commitSignatureFormat,
hash, "--")`，调用 `parseCommitSignature`；若 `%G?` 为 N 则改成
`SignatureUnverified`。`loadCommitDetail` 在 diff 文件读取外取得签名并填入
`CommitDetail.Signature`；任何一步失败都返回可重试错误，不静默假装未签名。
`buildHistoryArgs` 在 `--decorate=full` 后加 `--no-show-signature`（history_parity
测试补断言）。

运行步骤 3 测试，预期 PASS；再跑
`go test -run '^(TestLoadCommitDetail|TestBuildHistoryArgs|TestLoadHistory|TestLoadCommitDetailSignatureStates|TestLoadHistoryIgnoresLogShowSignatureConfig)$' -count=1 .` 预期 PASS。

- [x] **步骤 5：自查竞态/错误/兼容**

核对 `loadCommitDetail` 的调用只在既有异步详情 fetch 中，签名只随选中提交读取，
不进入日志列表/启动路径；无新信号写；hash 来自已解析日志且作为独立参数传 Git。
验证未签名、无 allowedSigners、用户 `log.showSignature=true` 三种现实配置；
不使用用户全局配置覆盖（测试本地配置）。若发现真实 Git 输出与预期不符，先修
解析/命令再继续。

---

### 任务 3：提交详情 UI 展示

**文件：** `ui_history.go`、`ui_history_test.go`

- [x] **步骤 6：更新 UI 测试**

`TestHistoryCommitDetail` 的假 `loadCommitDetail` 返回
`Signature: CommitSignature{Status: SignatureGood, Signer: "Ada Lovelace <ada@example.invalid>", Fingerprint: "SHA256:test-fingerprint"}`
并在期望文本中加可见状态 `签名： 签名有效`；完整 `signatureSummary`（签名有效/
签名者/指纹）由 `TestSignatureSummary` 纯测、UI 状态行 Tooltip 引用该函数；继续
断言 `Untracked()` 为空。确保无签名默认值与纯函数表覆盖其它状态。

运行：
```powershell
go test -run '^TestHistoryCommitDetail$' -v -count=1 .
```
预期：断言失败（当前详情没有签名字段/状态行）。

- [x] **步骤 7：实现详情状态行**

`historyDetailLoaded` 在“日期”行右侧用 `ui.Row` 内联显示 `签名： <状态>`，以
响应式 `ui.Text(func() string { detail.Get().Signature … })` 和 `s.TextColor(func() s.Color { … })`
读取签名并按 `signatureStatusTone` 设色，Tooltip 使用完整
`signatureSummary(detail.Get().Signature)`（签名者/签名密钥指纹）。状态行
`SingleLine`、与日期共用一行，不新增行高、不截断提交者、不整段重载正文、不改
选择/文件/差异逻辑；原先用本地变量在 Loading 首值前读 `.Get()` 得到零值的错误差异
已自查发现并修正。
运行步骤 6 测试，预期 PASS；再跑 History 定向回归。

---

### 任务 4：文档、截图与证据

**文件：** `docs/data-model.md`、`docs/architecture.md`、`docs/interactions.md`、
`docs/roadmap.md`、`CHANGELOG.md`、`docs/acceptance/m3/README.md`、两张新 PNG

- [x] **步骤 8：同步文档**

`docs/data-model.md` §6 写明 `CommitDetail.Signature`/`CommitSignature`/
`SignatureStatus` 及 `%G?/%GS/%GF` 字段语义（N/G/B/U/E/X/Y/R 与未知值）。
`docs/architecture.md` §4.2 的 loadCommitDetail 描述和 §5.2 命令表加签名只读行
（含 `--no-show-signature`）；日志命令行同步该保护参数。
`docs/interactions.md` §5.2 元数据顺序加“签名：”，说明未签名/各类无效/过期/
未信任状态及签名者、指纹展示。`docs/roadmap.md` M3 进展补本轮已实现项，明确
签名状态之外仍不勾整条 M3；`CHANGELOG.md` 顶部新增第48轮条目。

- [x] **步骤 9：生成并查看浅/深色紧凑截图**

用临时 env-gated Go 测试（`ui.NewTester` 1080×700，构造前选 light/dark、紧凑
密度）给 History 选中提交详情返回真实文案的 `CommitSignature`；保存两张
`docs/acceptance/m3/commit-signature-{light,dark}.png` 后删除临时生成器（不得
留在默认测试）。人工查看两图能看到“日期”行右侧绿色“签名： 签名有效”、作者/提交者
邮箱完整（Tooltip 未展开；签名者/指纹由纯测试与 Tooltip 文案函数覆盖），
更新 `docs/acceptance/m3/README.md` 明确标注 Tester 进程内、非真机/CUA、仅详情
视觉证据，真实 `%G?` 读取/各状态由自动化测试覆盖。核对 PNG 尺寸/文件大小。

---

### 任务 5：全量验证、独立审核与交付

- [x] **步骤 10：静态检查和确定性测试**

运行 `gofmt -l`（应空）、`git diff --check`、`go tool mygo vet .`；运行签名相关
定向（含 `-count=10`）与 `-race`；记录包耗时、通过数、warning。核对
`git status --short` 只有本轮文件、无 `zz_*` 临时文件、无 Lithe/APPDATA 残留。
**结果**：109 个根 Go 文件 `gofmt -l` 无输出、无行尾空白、`git diff --check` 0、
`go tool mygo vet .` exit0。最终相关回归（History/Search/LoadHistory/
BuildHistoryArgs/LoadCommitDetail + 新 parse/summary）**49 top-level PASS/0 fail，
包 90.130s**（`%TEMP%\lithe-r48-evidence\signature-related-count1.txt`）。
签名 6 测试（4 新 + 改后的 BuildHistoryArgsAllBranchesAndOrder/HistoryCommitDetail）
`-count=10`：**60 top-level +190 子测 PASS/0 fail，包 188.797s**
（`signature-targeted-count10.txt`）；`-race` 同 6 测试 **PASS，包 17.277s，
无 WARNING**（`signature-targeted-race.txt`）。无 `zz_*` 临时生成器，截图文件
63603/64672B；工作树为本轮预期文件（无 Lithe/APPDATA 残留）。

- [x] **步骤 11：全量验证**

运行 `go test -json -count=1 -timeout 30m ./...` 并把日志放
`%TEMP%\lithe-full-round48.json`；解析起止、包耗时、pass/fail/skip、新测试结果、
DATA RACE/R6016/挂起。若失败如实记录并隔离复跑，不称根因已解/全绿；处理完后
把 diff、验证结果、文档/截图路径交独立审核者，逐条核实处理；确认后才可提交。
**第1次全量未clean**：05:01:27→05:21:45 **1217.653s exit1**，
`%TEMP%\lithe-full-round48.json` 573,797B，**688 pass/1 fail/5 skip**（另benchrepo
package skip），无 DATA RACE/挂起；唯一 fail `TestConflictBannerRealRebaseContinue`
13.94s，`ui_ops_test.go:93` `rebase left branch "feature\n\r\nruntime error R6016\r\n-
not enough space for thread data", want feature`（1条 R6016）。隔离重跑 PASS14.06s
（包14.521s，`%TEMP%\lithe-r48-evidence\isolated-conflict-banner-r48.txt`）。
与 R47 retry4 的pass/fail/skip集合比对：新增 **23 actions 全 PASS**（4 top-level+
19子测），missing 0，skip 5 名称相同。签名相关 27 actions 全 PASS = 新增 **23
actions**（4 top-level + 19 子测）+ 4 个既有相关测试
（`TestBuildHistoryArgsAllBranchesAndOrder`、`TestBuildHistoryArgsScopesAndErrors`、
`TestHistoryCommitDetail`、`TestLoadCommitDetail`），全部 PASS。不归因环境噪声、
不称根因已解/全绿。**独立审核**：最终结论无生产/新测试/计数/截图阻断；要求仅改
文档事实（`%GF` 统一称“签名密钥指纹”、澄清27 actions=新增23+4个既有相关测试、
补列“未知签名状态”；另修复CHANGELOG误合并并恢复R47原文），均已修，之后未改
生产/测试。审核明确允许在用户放宽授权下按上述未clean事实提交/push让CI验证，
**无需第2次本地full**；不等于 full 通过/根因已解/全绿。步骤12提交/CI闭环待办。

- [x] **步骤 12：提交、push、CI 闭环**

审核确认后 `git add` 全部本轮文件，提交（如
`feat(history): show Git commit signature verification status`），push 并查
CI 三平台结果；更新本计划与 CHANGELOG 的实际提交/CI 状态，保留失败事实。
不把 M3 整项标完成，目标保持 active 继续后续阶段。

**提交/push 与首次 CI（未通过，已定位并补测试）**：提交 `9d41bef`（15文件，05:35:02），
push 首次 `Connection was aborted`（exit128）、重试1 `github.com:443` 连接超时（约21s）、
重试2 于 05:36:48 成功（`f7772ee..9d41bef`，HEAD=origin）。CI **run 53042246960**
（`9d41bef`，attempt1）`completed/failure`：Ubuntu success（21:36:52Z→21:39:23Z）、
Windows success（21:36:52Z→21:41:50Z）、macOS failure（21:36:53Z→21:38:36Z）。
macOS 唯一失败 `TestHistoryControls`（`ui_history_test.go:173`，0.02s，go test 包
48.614s）：仅等 `loadHistory` 钩子计数 `loads.Load()>=1`（钩子已调用但 Async 结果尚未
落 UI）便不调帧断言“分支范围”等控件文本；Ubuntu/Windows full 与本机均过，属既有测试
时序窗口。job 日志 `%TEMP%\lithe-r48-ci-job-164244236588.log`，同日志
`lithe: 保存配置失败: disk full` 来自 `config_test.go` 有意注入的 stderr，不是失败原因。
**测试修复**：`TestHistoryControls` 等
`loads.Load()>=1 && tt.HasText("分支范围") && tt.HasText("显示远程分支")` 后再执行原断言。
本地 `-count=20` PASS包4.389s（`%TEMP%\lithe-r48-evidence\history-controls-ci-fix-count20.txt`）、
`-race` PASS包3.891s无 WARNING（`history-controls-ci-fix-race.txt`）。
**follow-up 提交/push 与新 CI 成功**：测试修复连同本计划/CHANGELOG 提交 `9fda727`
（3文件，05:47:26）；push 首次 `Connection was aborted`、随后 11 次连接超时/重置失败，
05:57:49 成功（`9d41bef..9fda727`，HEAD=origin）。CI **run 53044780050**（`9fda727`，
attempt1）**completed/success**：Ubuntu 21:57:53Z→22:00:38Z、macOS
21:57:53Z→22:00:39Z、Windows 21:57:55Z→22:02:55Z，三平台 success。旧 run
53042246960 的 failure 与本地 full 第1次未clean（688/1/5，唯一旧R6016隔离PASS）
记录均保留，不抹去、不称全绿/根因已解；本次只完成 M3 的提交签名状态展示小项，
不勾整条 M3，目标保持 active 继续后续阶段。
