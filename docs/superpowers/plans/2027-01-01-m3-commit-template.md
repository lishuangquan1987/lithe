# M3 提交模板读取与套用 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:subagent-driven-development（推荐）或 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 在“提交选项…”中提供真实的“套用提交模板…”：异步读取 Git 配置的
`commit.template`，按 Git 编辑器清理语义去除注释/多余空白，仅在当前草稿为空时
把模板填入提交信息框；不自动提交、不覆盖已有草稿、不把旧仓库结果串到新仓库。

**架构：** 新 `committemplate.go::readCommitTemplate` 在后台用 `git config --path
--get commit.template` 找路径、按仓库根解析相对路径、限 64KiB 读文件，再用
`git stripspace --strip-comments` 清理；返回空串表示未配置或清理后为空。`appHooks`
提供可替换的 `loadCommitTemplate`。`app` 的新 `commitTemplateSeq` 与 `repoGen`
用于丢弃过期异步结果；`ui_commit.go::applyCommitTemplate` 只在 UI 线程读写草稿，
`提交选项…` 新菜单项在 busy 时禁用，事件回调再发起后台读取。

**范围边界：** 只读单个 Git `commit.template` 并在提交选项菜单套用。不新增配置字段、
不做模板管理/编辑/默认自动填充、不做提交签名；不改变 `git commit -m` 的提交路径。
模板文本经 Git stripspace 清理后写入草稿，用户仍可编辑；注释行不会随 `-m` 被提交。

**文件：**
- 创建：`committemplate.go`、`commit_template_test.go`
- 修改：`app.go`（appHooks 字段/默认 hook、commitTemplateSeq）、`ui_commit.go`（菜单项与 apply）
- 修改文档：`docs/interactions.md`、`docs/roadmap.md`、`CHANGELOG.md`、
  `docs/acceptance/m3/README.md`（截图说明）；重生成 `docs/acceptance/m3/commit-options-recent-{light,dark}.png`
- 本计划：`docs/superpowers/plans/2027-01-01-m3-commit-template.md`

---

### 任务 1：提交模板 loader 与清理（TDD）

**文件：** `committemplate.go`、`commit_template_test.go`

- [x] **步骤 1：先写 loader 失败测试**

`commit_template_test.go` 新增：
1. `TestReadCommitTemplateCleansCommentsAndResolvesRelative`：真实 `testRepoInfo(t)`；
   `git config commit.template .gitmessage`；写模板含尾随空格、连续空行、`#` 注释；
   `readCommitTemplate` 返回的清理结果不含注释、连续空行压成单一空行、尾随空白清理，
   保留正文多行；相对路径按仓库根读。
2. `TestReadCommitTemplateMissingAndErrors`：未配置返回 `""`, nil；配置
   `commit.template` 指向不存在文件返回非 nil 错误；写 >64KiB 模板返回错误。
3. `TestReadCommitTemplateOnlyCommentsIsEmpty`：只含注释/空白的模板清理后返回 ""。
4. `TestReadCommitTemplateEmptyRoot`：空 `RepoInfo` 返回错误。

运行：
```powershell
go test -run '^TestReadCommitTemplate' .
```
预期：编译失败（`readCommitTemplate` 未定义）。

- [x] **步骤 2：实现 loader**

`committemplate.go` 定义 `const maxCommitTemplateBytes = 64 << 10` 与
`func readCommitTemplate(ctx context.Context, g *gitRunner, rr RepoInfo) (string, error)`：
`rr.Root` 空→错误；`g.read(... "config","--path","--get","commit.template")`；
`GitError` `Kind==ErrGit && ExitCode==1`→`("", nil)`；截掉路径末尾 CRLF，空→`("", nil)`；
非绝对路径 `filepath.Join(rr.Root, path)`；用 `os.Open` + `io.LimitReader(f, max+1)`
读文件，超过上限报“提交模板超过 64 KiB”；用
`g.run(ctx, gitRequest{Dir: rr.Root, Op: "commit-template", Kind: kindRead,
Args: []string{"stripspace", "--strip-comments"}, Stdin: data,
OutputLimit: maxCommitTemplateBytes + 1})` 清理；错误或截断向上返回，成功返回
`string(out.Data)`。

运行步骤 1 测试，预期 PASS；`go test -run '^TestReadCommitTemplate' -count=10 .` 也 PASS。

---

### 任务 2：app hook 与菜单套用

**文件：** `app.go`、`ui_commit.go`、`commit_template_test.go`

- [x] **步骤 3：先写 UI 行为失败测试**

在 `commit_template_test.go` 新增（复用 `newWCFixture`/`openCommitOptionsMenu`）：
1. `TestCommitOptionsApplyTemplateToEmptyDraft`：hook `loadCommitTemplate` 返回
   `"feat: template\n\nbody"`；点“提交选项…”→菜单存在“套用提交模板…”→点击→等待
   `a.commitMessage.Peek()` 等于模板文本，`lastNotice` 含“已套用提交模板”；
   可反查 hook 调用一次并带有当前 Repo。不触发 commit。
2. `TestCommitOptionsApplyTemplateKeepsNonEmptyDraft`：`commitMessage` 为
   `"my draft"` 时点击菜单项；等待 `lastNotice` 含“已有内容”；draft 仍 `"my draft"`，
   hook 调用次数为 0（点击前就拒绝加载）。
3. `TestCommitOptionsApplyTemplateDiscardsStaleResult`：hook 阻塞（started/release）；
   空草稿点击“套用提交模板…”并等 started；随后 `a.repoGen.Set(a.repoGen.Peek()+1)`
   并 `a.commitMessage.Set("new repo draft")`；release 并等若干帧；draft 仍
   `"new repo draft"`，不被旧结果覆盖。
4. `TestCommitOptionsApplyTemplateEmptyOrErrorDoesNotChangeDraft`：用两个子测分别 hook
   返回 `"", nil` 与 errors.New("boom")；点击后 `commitMessage` 仍空；`lastNotice`
   分别含“未配置提交模板”与“读取提交模板失败”；不记录/不提交。

运行：
```powershell
go test -run '^TestCommitOptionsApplyTemplate' .
```
预期：编译失败（hook/菜单项/方法未定义）。

- [x] **步骤 4：实现 hook、状态与异步 guard**

`appHooks` 加 `loadCommitTemplate func(context.Context, *gitRunner, RepoInfo) (string, error)`；
`defaultAppHooks` 指向 `readCommitTemplate`。`app` 加 `commitTemplateSeq int`。
`ui_commit.go` 加：
```go
func (a *app) applyCommitTemplate(meta *ui.Async[Meta]) {
    if strings.TrimSpace(a.commitMessage.Peek()) != "" {
        a.notifyInfo("提交信息已有内容；请先清空草稿再套用提交模板")
        return
    }
    rr := meta.Peek().Repo
    gen := a.repoGen.Peek()
    a.commitTemplateSeq++
    seq := a.commitTemplateSeq
    ctx := a.repoCtx
    if ctx == nil { ctx = a.backgroundCtx }
    a.notifyInfo("正在读取提交模板…")
    go func() {
        text, err := a.hooks.loadCommitTemplate(ctx, a.runner, rr)
        a.post(func() {
            if seq != a.commitTemplateSeq || gen != a.repoGen.Peek() { return }
            if err != nil { a.notifyWarning("读取提交模板失败：" + firstLine(err.Error())); return }
            if text == "" { a.notifyInfo("未配置提交模板，或模板内容为空"); return }
            if strings.TrimSpace(a.commitMessage.Peek()) != "" {
                a.notifyInfo("提交信息已有内容；未覆盖草稿")
                return
            }
            a.commitMessage.Set(text)
            a.notifySuccess("已套用提交模板")
        })
    }()
}
```
`submitWorkcopy` 两条提交路径不变；`commitOptions` 的原两项之后、最近历史分隔线之前加
`ant.MenuItem{Label:"套用提交模板…", Disabled: busy, OnSelect: func(){ a.applyCommitTemplate(meta) }}`。
不自动调用、不改 `commitMessage` 以外状态。

- [x] **步骤 5：跑新测试与相关回归**

```powershell
gofmt -w committemplate.go app.go ui_commit.go commit_template_test.go
go test -run '^(TestReadCommitTemplate.*|TestCommitOptionsApplyTemplate.*|TestCommitRecordsRecentMessageAndReusesItFromOptions|TestWorkingCopyCommitForm|TestCommitCtrlEnterUsesSameAvailability)$' -v -count=1 .
go test -run '^(TestReadCommitTemplate.*|TestCommitOptionsApplyTemplate.*)$' -count=10 .
go test -race -run '^(TestReadCommitTemplate.*|TestCommitOptionsApplyTemplate.*)$' -count=1 .
go tool mygo vet .
```
预期：全部 PASS / 无 DATA RACE / vet exit0。若失败修到过，不以噪声解释。

---

### 任务 3：文档、截图、全量与交付

- [x] **步骤 6：更新文档与截图**

`docs/interactions.md` §4.3 写清“套用提交模板…”仅空草稿可用、已有草稿不覆盖并提示、
未配置/空模板/读取失败提示、busy 禁用；`docs/roadmap.md` M3 进展补提交模板已实现
（仍不勾整条 M3）；`docs/acceptance/m3/README.md` 说明截图菜单新增“套用提交模板…”项
且仍为 Tester 非真机；重生成 light/dark 两张菜单截图（临时 env-gated 生成器，用预置
历史+可用模板菜单视觉；生成后删临时文件），人工查看；`CHANGELOG.md` 顶部新增条目。
本计划勾步骤并追加实施/验证结果。

- [x] **步骤 7：全量验证与交付**

完整 `go test -json -count=1 -timeout 30m ./...` 修后日志
`%TEMP%\lithe-full-round47-retry{,2,3,4}.json`（修前首版为
`%TEMP%\lithe-full-round47.json`），
记录起止、包耗时、pass/fail/skip、新测试结果、R6016/race/挂起；`go tool mygo vet .`、
`gofmt -l`、`git diff --check`；核对工作树仅本轮文件、无 Lithe/APPDATA 残留。
把 diff/验证/文档/边界发独立审核者，处理意见，确认后 `git add` 全部并提交
（如 `feat(commit): apply repository commit template from options`），push（若
`github.com` 网络仍故障，记录失败并把 R46 与 R47 本地提交保留待推送），成功后
查 CI 三平台结果。不把 M3 整项标完成，目标保持 active 继续后续阶段。

### 实施与验证结果（2027-01-01，第47轮）

- **生产**：新 `committemplate.go::readCommitTemplate`（`config --path --get
  commit.template`、相对按仓库根、64KiB 限制、`git stripspace --strip-comments`）；
  `appHooks.loadCommitTemplate` + `app.commitTemplateSeq`；`ui_commit.go::applyCommitTemplate`
  异步空草稿套用、类型中/非空草稿保护、未配置/空/错提示，`提交选项…`新增
  “套用提交模板…”（busy 禁用）；不新增配置、不改提交路径。
- **测试（修前首版）**：`commit_template_test.go` 新增 loader 4 + UI 5（含加载中输入、
  stale repo guard）。定向 15 top PASS 包17.992s；模板相关 count10 90 top PASS
  （9×10）包149.606s；race PASS12.710s 无 WARNING；gofmt/diffcheck/vet exit0。
- **审核修正（阻断，已修）**：① `readCommitTemplate` 的 OutputLimit 由 max+1 改=max，
  修 64KiB off-by-one（65536 无换行经 stripspace 增为 65537 必须拒绝；65536 含换行
  允许）；`TestReadCommitTemplateMissingAndErrors` 补两个边界。② stale-repo 测试删去
  “新仓库草稿赋值”让草稿保持空，使 repoGen 判断独立可测；新增
  `TestCommitOptionsApplyTemplateSeqKeepsLatestRequest`：同仓库两请求，后发 fresh
  胜出；旧 stale 到达不覆盖草稿/不改成功通知，测 commitTemplateSeq。灵敏度实测：
  临时恢复 OutputLimit=max+1→边界测试 FAIL；临时去 gen→DiscardsStaleResult FAIL；
  临时去 seq→SeqKeepsLatestRequest FAIL；均恢复。**修后最终**：定向 16 top PASS
  包 **14.928s**；模板相关 count10 **100 top PASS**（10×10）包 **151.482s**；
  race PASS **15.774s** 无 WARNING；gofmt/diffcheck/vet exit0。日志
  `%TEMP%\lithe-r47-evidence\template-{targeted-count1,count10,race}.txt`
  （已覆盖为修后最终；灵敏度日志 `boundary-oldlimit-red.txt`、
  `gen-guard-removed-red.txt`、`seq-guard-removed-red.txt`）。
- **截图**：`docs/acceptance/m3/commit-options-recent-{light,dark}.png` 已重生成
  （76164 / 75066B），人工查看“套用提交模板…”与既有菜单项清晰；仍是 Tester
  进程内、light/dark 紧凑密度、非真机，仅菜单视觉证据。
- **修前首版 full clean**：`%TEMP%\lithe-full-round47.json`，01:58:26→02:23:15
  **1489.538s exit0**，**665 test pass/0 fail/5 skip**（另benchrepo package skip；
  554,822B），无 DATA RACE/R6016/挂起；新增 11 个测试 actions 全 PASS（loader
  7.75/6.41/6.29/0s；UI 0.07/0.03/0.02/0.03/0.04s，空/错子测 0.02/0.02s）。
  相对 R46 clean（654 pass/5 skip）仅新增这 11 个 pass（9 top-level+2 子测），
  无丢失/无 changed；这是修复审核阻断前的版本，不代表最终代码。
- **修后第1次 retry 未clean**：`%TEMP%\lithe-full-round47-retry.json`，
  02:44:20→03:00:46 **986.208s exit1**，**664 pass/2 fail/5 skip**（另benchrepo
  package skip；557,621B）、无 DATA RACE/R6016/挂起；两 fail：
  `TestLoadDiffPatchRejectsRealRename` 3.35s `git version failed: fork/exec
  D:\Install\Git\bin\git.exe: Access is denied.`（隔离PASS5.33s）、
  `TestGitFlowDialogInitAndFlows` 66.85s 超时 `git gitflow-init failed (exit
  4294967295)`（隔离PASS16.86s）；模板 12 actions 全PASS。不归因环境噪声/不称
  根因已解。**修后第2次 retry 未clean**（`round47-retry2.json`）：
  03:02:15→03:23:40 **1285.42s exit1**，**665 pass/1 fail/5 skip**（另benchrepo
  package skip；556,005B）、无 DATA RACE/挂起；唯一 fail
  `TestConflictBannerRealRebaseContinue` 11.14s 为 R6016（ui_ops_test.go:96
  resolved content 含 R6016），隔离 PASS11.86s（包12.242s，
  `isolated-conflict-banner-r47-retry2.txt`）；模板 12 actions 全PASS；相对 R46
  clean 654旧pass仅此1转fail+12新=665。不归因环境噪声、不称根因已解。
  **修后第3次 retry 崩溃（未完整）**：`round47-retry3.json`，03:24:46→03:41:51
  **1024.915s exit1**，仅 **422 pass/2 skip/0 test fail**（未跑完）；
  **Exception 0xc0000005 access violation** 在
  `TestGitFlowConflictFinishRefreshesOpsAndDisablesDialog` 运行期间发生：faulting
  goroutine 栈为 `runtime.cgocall→syscall.CreateProcess→os/exec.(*Cmd).Run→
  gitRunner.run(gitx.go:201)→gitRunner.read→readStatus(gitstatus.go:191)→
  loadMeta.func2(gitrefs.go:256)`；**未解的原生进程创建崩溃**，无 R6016 标记，
  隔离重跑 PASS15.59s（包16.044s，
  `isolated-gitflow-conflict-r47-retry3.txt`）；模板 12 actions 此前已 PASS。
  修后三轮 full 均未clean且失败互不相同，不归因环境噪声、不称根因已解。
  **修后第4次受控尝试（GOMAXPROCS=4）仍未clean**：`round47-retry4.json`，
  03:43:34→04:02:16 **1122.266s exit1**，**665 pass/1 fail/5 skip**（另benchrepo
  package skip；556,086B）；唯一 fail `TestRemoteAddRemoveRealGit` 5.78s 为 R6016
  （ui_remote_test.go:77，git输出含R6016）；本轮此前风险测试全PASS，隔离重跑
  PASS5.55s（包5.951s，`isolated-remote-addremove-r47-retry4.txt`）。
  修后四次 full 均未clean、失败互不相同且逐一隔离PASS；不归因环境噪声、不称
  根因已解/全绿。不再盲目重跑，以完整定向证据+审阅后 push/CI 继续验证。
- **push/CI**：R46 `5bce504` 已成功 push（origin 同步）。run72 attempt1 的
  Ubuntu/Windows success，macOS queued 约15分钟后 cancelled；经 API
  rerun-failed-jobs→attempt2 **completed/success**（macOS 18:43:02Z→18:45:59Z
  success，Ubuntu/Windows保留attempt1 success；run72 整体 success）。
- **R47 提交/push/CI 闭环**：独立审核最终确认三项阻断修复正确，允许按“修后本地
  full 四轮未clean、逐项隔离PASS”的放宽授权流程例外提交并让 CI 验证（不等于
  full 通过/根因已解/全绿；修后 full 四轮未clean记录保留）。提交
  `9f3583d`（12文件，`feat(commit): apply repository commit template from
  options`），push 成功（HEAD=origin）。CI **run 53030824378**（`9f3583d`，
  attempt1）`completed/success`：Ubuntu（含race）20:09:04Z→20:11:48Z success、
  macOS 20:09:04Z→20:11:31Z success、Windows 20:09:04Z→20:14:29Z success。
