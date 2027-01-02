# M1 parity 视图验收截图

本目录是任务 11 新增的最终视图示意图（2026-12-30），2027-01-03 增补快捷键表对话框 2 张。12 张亮/暗 PNG 由
`TestWriteParityScreenshots` 在 **`ui.NewTester`（1080×700）** 中根据固定
临时/合成夹具渲染，亮/暗各一套；**不是真机窗口截图**。另附十二批真机窗口
图：5 张 `real-cua-*.png` 来自 `889fbd3` 构建（1334×867），12 张
`real-cua2-*.png` 来自 `ce0496b` 构建（1066×693），13 张
`real-cua3-*.png` 来自 `ad24f9b` 构建、本次 merge 冲突错误文案修复构建及
审核修正后的最终构建（1066×693），7 张 `real-cua4-*.png` 来自 `70f7de8`
构建（1066×693），7 张 `real-cua5-gitflow-*.png` 沿用上一轮 `70f7de8`
构建（1066×693），6 张 `real-cua6-*.png` 来自 `70f7de8` 构建及本轮 stale
文案修复后的重建（1066×693），1 张 `real-cua7-binary-20mb.png` 来自
2026-12-30 13:32:44 构建（1334×867；10k 仓库 20 MiB 二进制降级与 30 s
空闲 CPU 局部证据），5 张 `real-cua8-*.png` 来自 `7a89343` 干净构建
（1334×867；远端管理与分支删除局部证据），4 张 `real-cua9-tag-*.png` 来自
`adf5fb1` 干净构建（1334×867；标签删除局部证据），8 张
`real-cua10-reset-*.png` 来自 `5435857` 加本轮未提交 History 右键修复的
构建（1334×867，`vcs.modified=true`；提交文本右键与重置三模式局部证据），
3 张 `real-cua11-scroll-{top,load1,load2}.png` 来自 `ee5e9d2` 干净构建
（1334×867；10k History 真机滚动续载帧统计局部证据），1 张
`real-cua12-binary-20mb-round37.png` 来自 `2d43283` 干净构建（1066×693；
20 MiB 二进制提示、帧序与内存局部补测）。
它们是 2026-12-30 至 12-31 在本机 Windows 上
通过 CUA 打开真实 `Lithe.exe`、操作自建临时验收仓库时截取的，均不是合成
截图。它们只覆盖下文的局部走查，不替代 `docs/performance.md` §6.2 的完整
真机性能/人工验收，也不覆盖 `docs/acceptance/m1/manual-status.md` 记录的
历史阻塞和未完成项。

## 重新生成

测试默认跳过；只有显式设置环境变量才写入本目录（会改写下列 12 张 PNG）：

```sh
LITHE_WRITE_PARITY_SCREENSHOTS=1 go test -run '^TestWriteParityScreenshots$' -count=1 .
```

Windows PowerShell：

```powershell
$env:LITHE_WRITE_PARITY_SCREENSHOTS='1'; go test -run '^TestWriteParityScreenshots$' -count=1 .
```

未设置变量时 `go test -run '^TestWriteParityScreenshots$' .` 中该测试为
`SKIP`，普通测试仍照常运行。使用 `ui.NewTester` 的亮/暗主题 token（紧凑
密度），每次使用独立 app 与临时数据，不启动真实窗口、不访问用户仓库。

## 覆盖范围

| 视图 | 亮色 | 暗色 | 固定内容 |
|---|---|---|---|
| 欢迎页 | `welcome-light.png` | `welcome-dark.png` | 空欢迎页与最近仓库/克隆入口 |
| 工作区 | `workcopy-light.png` | `workcopy-dark.png` | 测试夹具的 3 项变更、提交框；预选 `main.go` 显示 hunk 与并排 old/new 差异 |
| History | `history-light.png` | `history-dark.png` | 测试提交、图泳道节点/连线、详情与 `main.go` 差异 |
| Search 结果 | `search-light.png` | `search-dark.png` | 已加载范围查询 `milestone`，消息匹配 1 条，命中列表/选中提交详情 |
| 克隆对话框 | `clone-dialog-light.png` | `clone-dialog-dark.png` | 预填 `https://example.invalid/org/lithe.git`、`C:\Work\repos`、目录名 `lithe`，含来源验证/克隆入口 |
| 快捷键表对话框 | `shortcut-dialog-light.png` | `shortcut-dialog-dark.png` | 帮助→快捷键表打开，列出 10 行实际绑定与底部 SourceTree/常用绑定说明 |

6 个视图 × 亮/暗 = 12 张图。夹具里的作者、时间、路径、提交信息与差异是
测试数据，不代表真实用户仓库；Search 图是已加载范围结果，不是 AllHistory
搜索截图。上表 12 张 tester 图没有单独覆盖 Pull、Merge、GitFlow、Remote、
Settings、Stash、Tag 等对话框。后文十二批真实 CUA 走查不是这些 tester 图
的覆盖范围，也没有真机滚动帧、冷启动、内存/CPU 或系统外观切换的完整
证据。

2026-12-30 定稿重新生成前把 tester 指针移到中性区并 settle，工作区图预选
`main.go`，History 图在修复 `historyGraphDraw` 的窗口坐标偏移后真实绘出
节点/连线。同一命令连续两次重新生成的 10 张 PNG SHA-256 完全一致；另把
源码/go.mod/go.sum 复制到干净临时目录、按同一命令生成，10 张图也与本目录
逐张哈希一致。该次哈希比对针对当时的 10 张；2027-01-03 新增的 2 张快捷键表
图未纳入该次比对，也不宣称做过同等哈希验证。

## 真实 CUA 走查（2026-12-30）

`Lithe.exe`（任务 10 提交 `889fbd3` 后构建）以新配置目录指向自建临时仓库
`lithe-cua-accept-20261230`，通过 CUA window 级无障碍操作完成：

1. 打开后加载文件状态：`notes.txt` 已暂存、`app.txt` 未暂存、`untracked.txt`
   未跟踪；选中 `app.txt` 显示真实 hunk 与并排 diff（`real-cua-filestatus-diff.png`）。
2. 勾选 `app.txt` 暂存，已暂存计数 1→2；填写提交信息后提交按钮启用，点击出现
   “已提交”，已暂存清空而 untracked 保留（`real-cua-commit-success.png`）。
   Shell 核对 `git log` 得到新提交 `6647187`，`git status` 仅剩 untracked。
3. 切到 History 看到 `未提交的更改 1 个文件`、新提交首行及 2 个变更文件详情
   和真实 diff（`real-cua-history-detail.png`）。
4. 打开真实 Search：输入 `acceptance` 后 250 ms 去抖命中 2 条，选中结果显详情
   与 diff（`real-cua-search-results.png`）。
5. 工具栏“分支”对话框创建并检出 `feature/cua-smoke`，出现“已创建分支”提示，
   侧栏 feature 下出现该分支，过渡到 Search 未受影响（`real-cua-branch-created.png`）。

这 5 张 `real-cua-*` 图截取自提交 `889fbd3` 构建的窗口：当时
`real-cua-history-detail.png` 的 History 图形因自绘坐标错误被裁掉而没有
泳道节点/连线，`real-cua-search-results.png` 的作者 “Lithe CUA Acceptance”
在 34 px 行高内换行截断。两者都是当时的真机事实；随后代码已修复（见
`CHANGELOG.md`），但本轮未再打开真实 GUI 重拍，5 张真实图保持原样。

这次真实走查**未完成**：多分支合并/冲突/继续、stash/tag/reset、hunk 丢弃的
真机操作，以及滚动帧、冷启动、空闲 CPU 等 §6.2 全项仍无真机证据；未覆盖
的真机项目保留给最终验收继续补。走查结束已关闭自建窗口并清理临时配置与
自建仓库。

## 第二次真实 CUA 走查（2026-12-30，ce0496b）

在当前 HEAD `ce0496b` 重新 `go tool mygo build` 成功，通过 CUA 打开
`build/windows-amd64/Lithe.exe`（18.4 MB，窗口 1066×693）。使用独立配置
目录（启动前 `%APPDATA%\lithe` 不存在，本次自建）指向自建临时验收仓库
`lithe-cua-accept2-20261230`（基线提交 `6566c22`）。以下操作均在真实窗口
用无障碍 Invoke/Toggle/SetValue 完成，结果另用 git CLI 核对；共 12 张真实
窗口图 `real-cua2-*.png`，没有用 `ui.NewTester` 或合成图冒充。

1. **hunk 丢弃**：选中 `app.txt` 的 1 个 hunk（`line2`→`line2 changed`），
   点“丢弃此块”出现“丢弃更改”确认框（提示不可恢复）；确认后出现
   “已丢弃此块”，变更计数 2→1，`app.txt` 从列表消失，shell
   `git status --short` 只有 `?? untracked.txt`
   （`real-cua2-hunk-discard-dialog.png`、`real-cua2-hunk-discard-done.png`）。
2. **Stash 创建与只读详情**：再改 `app.txt` 为 `line2 stash me`，等文件
   监听刷新后点“贮藏”，填消息 `CUA real stash`、勾“所有”并确定；出现
   “已贮藏更改”，侧栏出现 `stash@{0}  CUA real stash`，shell
   `git stash list` 为 `stash@{0}: On main: CUA real stash`。选中侧栏该
   stash 后显示“贮藏 stash@{0}”、消息/时间/哈希和“只读差异：贮藏基线 →
   贮藏提交”，只读 Old/New 文本为 `line2`→`line2 stash me`
   （`real-cua2-stash-dialog.png`、`real-cua2-stash-created.png`、
   `real-cua2-stash-detail.png`）。
3. **附注标签**：从工具栏打开“标签”，名称填 `cua-v1` 时“添加标签”禁用并
   提示附注标签必须填写信息；展开“高级选项”，填信息
   `CUA annotated tag message` 后按钮启用，点击出现
   “已创建标签 cua-v1”。Shell `git tag -n9` 显示该消息，
   `git cat-file -t cua-v1` 为 `tag`，标签对象指向基线 `6566c22`，tagger
   为 `Lithe CUA Acceptance <lithe-cua@example.invalid>`
   （`real-cua2-tag-advanced-dialog.png`、`real-cua2-tag-created.png`）。
4. **rebase 冲突与中止**：Shell 在 `conflict-branch` 创建提交 `9280c3c`、
   在 `main` 创建 `602c1fe` 后执行 `git rebase main`，退出 1 且 `UU app.txt`；
   刷新后 Lithe 显示蓝色横幅“变基进行中：解决冲突并暂存后可以继续或中止
   本次操作。”，“继续”禁用并注明“请先解决并暂存冲突文件”，“中止”/
   “跳过”可用。点击“中止”出现“已中止操作”toast，横幅和冲突文件消失；
   shell 核对分支仍为 `conflict-branch`、HEAD `9280c3c`、status 干净、
   `.git\rebase-merge` 不存在
   （`real-cua2-rebase-conflict.png`、`real-cua2-rebase-aborted.png`）。
5. **rebase 冲突解决后继续**：再次 `git rebase main` 冲突后，用 git CLI
   把 `app.txt` 写为 `line1 / resolved line / line3` 并 `git add app.txt`；
   刷新后“继续”启用（`real-cua2-rebase-continue-ready.png`）。点击“继续”
   出现“已继续操作”toast（`real-cua2-rebase-continued.png`），再刷新后
   横幅消失（`real-cua2-rebase-continued-refreshed.png`）。Shell 核对
   `conflict-branch` HEAD 为 `6488206`（父提交 `602c1fe`）、`app.txt` 内容为
   `resolved line`、status 干净且无 `.git\rebase-merge`。冲突文本由 git CLI
   解决并暂存，这一项验证的是 Lithe 的冲突识别、按钮禁用→启用和真实
   “继续”操作，不是内置冲突文本编辑器。

截至第二次走查，补上了第一次未做的 hunk 丢弃、stash 创建/只读详情、
annotated tag、rebase 冲突中止和继续。**当时仍未验证**：reset、Git merge
冲突、pull/push 冲突、Git Flow、远程写操作，以及真机滚动帧、冷启动到
首帧、空闲 CPU、20 MB 二进制、断网/取消、2k 文件/监听风暴、跨平台监听、
启动时系统亮暗切换；`docs/performance.md` §6.2 与任务 11 的步骤 1、4 保持
未完成。走查结束已关闭窗口并清理自建配置和临时仓库。

## 第三次真实 CUA 走查（2026-12-30：重置所有与 merge 冲突）

在已推送 HEAD `ad24f9b` 构建、随后 merge 冲突错误文案修复构建及独立审核
修正后的最终构建上，用独立配置目录和自建临时仓库
`lithe-cua-accept3-20261230`（初始 A `477ff4b`、B `435d908`、C `344abc9`）
重新用 `go tool mygo build` 并打开真实 `Lithe.exe`（1066×693）。13 张
`real-cua3-*.png` 均为真实窗口图，结果另用 git CLI 核对。

1. **重置所有（hard reset to HEAD）**：同时做未暂存 `app.txt`、已暂存
   `notes.txt` 和未跟踪 `keep-untracked.txt` 三项改动后，点工具栏“丢弃”→
   “重置所有”标签（说明取消全部本地变更/合并状态，未跟踪文件不清理）→
   “重置所有”→二次确认“确认重置所有”：未勾选“我了解所有未提交的更改和
   合并状态将丢失”时按钮禁用，勾选后启用，点击出现“已重置所有更改”。
   Shell 核对 HEAD 仍 `344abc9`，`git status --short` 只剩
   `?? keep-untracked.txt`，`app.txt`/`notes.txt` 回到 HEAD 内容，未跟踪
   文件保留（`real-cua3-reset-all-tab.png`、`real-cua3-reset-confirm.png`、
   `real-cua3-reset-done.png`）。
2. **真实 merge 冲突**：git CLI 在 `merge-side` 建 `ba78315`（D，改
   `app.txt` 为 `side branch conflict`）、在 `main` 建 `a034c55`（E，改同
   一行 `main conflict line`）。从工具栏“合并”打开“选择一个提交合并到当前的
   分支”，选 `ba78315 · D merge side conflict`，保持“立即提交合并（如果
   没有冲突）”并确定；真实 merge 产生 `UU app.txt` 与 `.git\MERGE_HEAD`。
   取消对话框后横幅显示“合并进行中：解决冲突并暂存后可以继续或中止本次
   操作。”，“继续”禁用并提示“请先解决并暂存冲突文件”，“中止”可用
   （merge 没有“跳过”）。用 git CLI 写 `app.txt` 为
   `line1 / resolved merge line / line3` 并 `git add` 后“继续”启用；点击
   出现“已继续操作”，刷新后横幅消失。Shell 核对新 HEAD `0f51135` 的两个
   父提交为 `a034c55 ba78315`、`MERGE_HEAD` 消失、status 仅余 untracked；
   随后用 git CLI 把 `main` 重置回 `a034c55` 复测
   （`real-cua3-merge-dialog.png`、`real-cua3-merge-dialog-selected.png`、
   `real-cua3-merge-conflict.png`、`real-cua3-merge-continue-ready.png`、
   `real-cua3-merge-continued.png`、`real-cua3-merge-done.png`）。
3. **发现并修复错误文案**：上述第一次真实 merge 冲突时，对话框内联错误只
   显示 `git merge failed (exit 1)`（
   `real-cua3-merge-conflict-error-before-fix.png`），没有冲突说明。查明
   Git 2.52 把 `Auto-merging ... / CONFLICT ...` 写 stdout 而 stderr 为空；
   `gitRunner.run` 只看 stderr 诊断，误分类为普通 `ErrGit`。修复后分类只
   使用原始 stderr；仅当结果为 `ErrGit`、操作属冲突类且 stdout 有明确
   `CONFLICT (` / `Automatic merge failed; fix conflicts` 标记才升级
   `ErrConflict`。stdout 只并入脱敏后的诊断文本，与 stderr 共享 64 KiB
   上限（截断提示计入、只在末尾一次）；回归测试覆盖 `tls`/`ssl`/`index.lock`
   文件名不误判、认证 stderr 优先、stdout 脱敏、仅 stdout/双流超限与恰好
   64 KiB 边界、真实 merge 的 `ErrConflict` 与可读文案。重建后在相同冲突
   仓库复验，对话框显示“操作产生了未合并的冲突”
   （`real-cua3-merge-conflict-error-fixed.png`）；独立审核修正后再次重建，
   在新隔离仓库（main `041acbb` / merge-side `e636bac`）重复真实 merge 冲突
   仍显示同一可读文案（`real-cua3-merge-conflict-error-fixed-final.png`）。
   取消后点“中止”出现“已中止操作”；shell 核对 `main` 回到 `a034c55`（复验
   仓库回到 `041acbb`）、无 `MERGE_HEAD`、只剩未跟踪文件
   （`real-cua3-merge-aborted.png`）。该修复提交为 `73faa6d`，另经无上下文
   独立审核两轮并关闭全部阻断项。
4. **未覆盖**：History 上下文菜单“重置到该提交…”（Soft/Mixed/Hard 三模式）
   未在真机完成：CUA 的右键只选中行、Shift+F10 未触发菜单，且系统前台输入
   被 Windows 拒绝（未绕过）；本轮只完成工具栏可到达的“重置所有”。merge
   冲突文本由 git CLI 解决/暂存后由 Lithe 按钮继续，不是内置冲突编辑器；
   pull/push 冲突、Git Flow、远程写，以及 §6.2 的滚动帧、冷启动、空闲 CPU、
   20 MB 二进制、断网、2k 文件监听风暴、跨平台监听、启动亮暗切换仍缺真机
   证据。任务 11 步骤 1、4 与 §6.2 保持未完成。走查结束已关闭窗口并清理
   本轮自建配置与临时仓库。

## 第四次真实 CUA 走查（2026-12-30：Push 非快进拒绝、Pull 冲突与成功 Push）

在已推送 `70f7de8`（生产代码与 `e043264` 相同）上重新 `go tool mygo build`
成功（33.2 s，`Lithe.exe` 18.5 MB），用本轮新建的独立配置目录与临时仓库
`lithe-cua-conflict16-20261230` 通过 CUA 打开真实窗口（1066×693）。仓库
初始共同提交 `f6757e4`；local 的 `main` 为 `9e22901`（local pull change），
从另一 clone 推送到 `origin.git` 的 `origin/main` 为 `b240ce2`（remote pull
change），两边在同一文件同一行改动，状态 `[ahead 1, behind 1]`。7 张
`real-cua4-*.png` 是真实窗口图，结果另用 git CLI 核对；界面操作经工具栏
按钮/无障碍 Invoke 完成，未使用系统输入。

1. **Push 非快进拒绝**：工具栏“推送”对话框默认 `origin`、勾选 main、
   远程分支 main；提交后弹窗标题“推送失败”，正文“推送被拒绝：远程有本地
   没有的提交”与“先拉取（Pull）再推送；需要覆盖时 M2 提供强制推送
   （with-lease）”，详情含真实 `! [rejected] main -> main (non-fast-forward)`
   （`real-cua4-push-dialog.png`、`real-cua4-push-nonff-error.png`）。关闭
   弹窗后底层 Push 对话框仍有同行内联红字（`real-cua4-push-nonff-inline.png`）；
   取消后 git CLI 核对本地仍 `9e22901`、远端仍 `b240ce2`，工作区仍为 local
   改动，没有发生任何 push。
2. **Pull 冲突**：工具栏“拉取”对话框默认 `origin` → `main` → `main`，默认
   “立即提交合并的改动”勾选。提交后对话框内联“操作产生了未合并的冲突”，
   上方 toast “已产生冲突，请解决后提交或中止”；关闭对话框后横幅显示
   “合并进行中：解决冲突并暂存后可以继续或中止本次操作。”，“继续”禁用并
   提示“请先解决并暂存冲突文件”，“中止”可用
   （`real-cua4-pull-conflict-dialog.png`、`real-cua4-pull-conflict-banner.png`）。
   CLI 核对 `MERGE_HEAD=b240ce2`、`UU shared.txt`、索引 stage 1/2/3 与
   `<<<<<<< HEAD` 冲突标记均存在。
3. **解决后继续并成功 Push**：用 git CLI 写 `resolved pull line` 并
   `git add shared.txt` 后，“继续”启用；点击出现“已继续操作”。CLI 核对
   HEAD `a4cb852` 的两个父提交是 `9e22901 b240ce2`、`MERGE_HEAD` 消失、
   未合并项 0、status 为 `## main...origin/main [ahead 2]`、文件保持解决
   内容。随后工具栏“推送”成功，toast “已推送 origin”
   （`real-cua4-push-success.png`）；`git ls-remote origin` 与远端 main
   均为 `a4cb852`，本地 status 为 `## main...origin/main` 且干净。
4. **再次冲突并中止**：仅在临时仓库把 local/远端 ref 恢复为 `9e22901` /
   `b240ce2`（fetch 后再次 `[ahead 1, behind 1]`）并重复 Pull；出现真实
   `UU shared.txt` 后关闭对话框，点“中止”出现“已中止操作”，刷新后横幅
   消失（`real-cua4-pull-conflict-aborted.png`）。CLI 核对 HEAD 回到
   `9e22901`、`MERGE_HEAD` 消失、未合并项 0、`shared.txt` 仍是 local 改动
   内容。冲突文件由 git CLI 解决/暂存、由 Lithe 按钮继续或中止，不是内置
   冲突编辑器。
5. **边界**：本轮只覆盖普通 Push 的非快进拒绝/成功与 Pull 冲突继续/中止；
   远程分支/标签删除、远端管理写仍未真机验证；强制推送已在第六次走查中
   补齐，Git Flow 已在下一节第五次走查中补齐。History 右键“重置到该提交…”
   三模式
   也未补上。§6.2 的滚动帧、
   冷启动、空闲 CPU、20 MB 二进制、断网、2k 文件监听风暴、跨平台监听与
   启动亮暗切换仍缺真机证据；任务 11 步骤 1、4 与 §6.2 保持未完成。走查
   结束已关闭窗口并清理本轮自建配置、仓库与截图之外的临时数据。

## 第五次真实 CUA 走查（2026-12-30：Git Flow 初始化、Feature、Release、Hotfix）

沿用上一轮基于 `70f7de8` 构建的 `Lithe.exe`（生产代码与当前 `51deb60` 相同），
新建本轮专用配置目录与临时仓库 `lithe-cua-gitflow17-20261230`（仅 `master`
分支与初始提交 `3a5753e`，含 `app.txt`，无 remote，状态干净），通过 CUA
打开真实窗口（1066×693）。7 张 `real-cua5-gitflow-*.png` 为真实窗口图；
结果另用 git CLI 核对。界面操作使用工具栏/对话框的窗口级无障碍操作
（`SelectionItem.Select`、`Value.SetValue`、后台 click），未用系统输入。

1. **初始化**：工具栏“Git工作流”对话框默认识别 master=`master`、develop=
   `develop`、feature=`feature/`、release=`release/`、hotfix=`hotfix/`；
   把版本标签前缀从空设为 `v`（`setValue` 后树显示 `="v"`），点击“初始化
   Git Flow”。UI 显示“Git Flow 已初始化”、配置摘要含标签前缀 v、侧栏出现
   develop 且当前为 develop（`real-cua5-gitflow-init.png`、
   `real-cua5-gitflow-initialized.png`）。CLI：HEAD=develop，master 与
   develop 同为 `3a5753e`；本地 `gitflow.branch.master=master`、
   `gitflow.branch.develop=develop`、三个前缀、`gitflow.prefix.versiontag=v`。
2. **Feature**：选择默认的“Feature 功能”，后缀 `login`，预览“将创建分支
   feature/login（基于 develop）”；点击“开始分支”出现“已创建 Feature 分支”，
   侧栏 feature/login 为当前分支（`real-cua5-gitflow-feature-started.png`）。
   CLI 验证 HEAD=`feature/login` 且与 develop 同为 `3a5753e`。用 git CLI
   写 `feature.txt` 并提交 `05049d7` 后，刷新出现“要完成的 Feature 分支”
   feature/login；点击“完成分支”，toast“已完成 Feature 分支 feature/login”，
   刷新后无 Feature 候选（`real-cua5-gitflow-feature-done.png`）。CLI：
   HEAD 回到 develop `4137abf`，双父 `3a5753e 05049d7`，`feature/login`
   分支已删除，`05049d7` 是 develop 祖先。
3. **Release**：选“Release 发布”，后缀 `1.0`，预览“将合并到 master 并创建
   标签 v1.0，随后合并回 develop 并删除分支”；开始后 toast“已创建 Release
   分支”，CLI 验证 HEAD=`release/1.0` 等于 master `3a5753e`。git CLI 写
   `release.txt` 并提交 `0289b10`；完成 toast“已完成 Release 分支
   release/1.0”（`real-cua5-gitflow-release-done.png` 是刷新前的即时 toast
   画面，侧栏仍为旧态；最终以刷新后的 final 图和 CLI 为准）。CLI：HEAD 回
   develop `56874ea`；master `e7ce7f5` 双父 `3a5753e 0289b10`；tag `v1.0`
   指向 `e7ce7f5`；`release/1.0` 已删除；master/develop 都包含 `0289b10`。
4. **Hotfix**：选“Hotfix 修复”，后缀 `1.0.1`，开始后 toast“已创建 Hotfix
   分支”，CLI 验证 HEAD=`hotfix/1.0.1` 起点为 master `e7ce7f5`（即 v1.0
   的提交）。git CLI 写 `hotfix.txt` 并提交 `007eab6`；完成 toast“已完成
   Hotfix 分支 hotfix/1.0.1”（`real-cua5-gitflow-hotfix-done.png` 同为刷新前
   即时 toast 画面）。CLI：HEAD 回到 develop `e8dd6c7`；master `aedd56e`
   双父 `e7ce7f5 007eab6`；tag `v1.0.1` 指向 `aedd56e`；hotfix 分支删除；
   master/develop 均包含 `007eab6`；`git status` 为空。刷新后的
   `real-cua5-gitflow-final.png` 显示侧栏当前 develop、标签 v1.0 与 v1.0.1、
   Hotfix 页无候选。流程提交（feature.txt/release.txt/hotfix.txt）由 git CLI
   创建，Lithe 负责初始化、起分支、合并与打标签，不是内置编辑器。
5. **边界**：Git Flow 的初始化与三种分支全流程已由真实 UI+CLI 覆盖；仍未
   覆盖 History 右键“重置到该提交…”三模式、远程分支/标签删除、远端管理写，
   以及 §6.2 的滚动帧、冷启动、空闲 CPU、20 MB
   二进制、断网、2k 文件监听风暴、跨平台监听与启动亮暗切换。§6.2、任务 11
   步骤 1、4 与 M1 退出标准仍未完成。走查结束已关闭窗口、无残留 Lithe 进程，
   并删除本轮自建配置与临时仓库，仅保留 7 张截图与文档。强制推送已在下一节
   第六次走查中补齐。

## 第六次真实 CUA 走查（2026-12-30：Force with-lease 成功、陈旧租约拒绝与文案修复）

在 `70f7de8` 构建（当时生产代码与 `51deb60` 相同）上新建独立配置目录与临时
仓库 `lithe-cua-forcepush18-20261230`（local main `a0289f0` 有本地提交；
另一 clone 推送到 `origin/main` 的 `0adfd94` 有远端提交；共同父 `a8af4c0`，
状态 `[ahead 1, behind 1]`）。6 张 `real-cua6-*.png` 为真实窗口图，结果另用
git CLI 核对；界面操作为窗口级无障碍 Invoke/Toggle/后台 click，未用系统输入。

1. **Force 开启与二次确认**：Push 对话框默认 origin/main，强制推送复选框初始
   false；`Toggle.Toggle` 后 true，界面显示只使用 `--force-with-lease`、绝不
   使用裸 `--force`、仅当远端分支仍与上次已知值一致时覆盖且需二次确认
   （`real-cua6-force-ready.png`）。点击“推送”只出现“确认强制推送”二次确认，
   说明远端若被他人更新会拒绝（`real-cua6-force-confirm.png`）；确认前 CLI
   核对远端 main 仍 `0adfd94`，没有提前写入。
2. **成功强制覆盖**：点击“确认强制推送”后 toast“已推送 origin”，刷新后的
   History 显示 main 与 origin/main 都在 `a0289f0 local force change`、旧远端
   提交不再在历史上（`real-cua6-force-success.png`）。CLI：远端 main
   `a0289f02c14cb8d9a990f949fcd31fcea5f2c532`，本地 HEAD 与 origin/main
   同为它，旧 `0adfd94df08ef97c807565092e2069307ee2706c` 已不是新 main 的
   祖先（merge-base exit 1）。该成功截图来自修复前构建；随后改动只涉及错误
   文案，重建后重新验证了下面的 stale 路径。
3. **陈旧租约拒绝与发现文案 bug**：另一 clone 在不 fetch 本地的前提下把远端
   main 推进到 `1c2f703 remote second change`；本地 origin/main 仍 `a0289f0`，
   对象库甚至没有 `1c2f703`（`git cat-file -e` exit 128）。再次 UI Push→勾选
   Force→二次确认后，Git 以 `! [rejected] main -> main (stale info)` 拒绝，
   远端 main 仍 `1c2f703`。安全上正确，但修复前 UI 沿用普通 non-FF 文案：
   “推送被拒绝：远程有本地没有的提交”以及“先拉取（Pull）再推送；需要覆盖时
   M2 提供强制推送（with-lease）”，对已勾选 with-lease 的用户误导且“M2”说法
   过时（`real-cua6-stale-error-before-fix.png`）。
4. **文案修复与修复后复验**：`ui_text.go` 中普通 non-FF 的 next 改为“先拉取
   （Pull）并检查远端更新后再推送；确认覆盖时可在推送对话框使用
   `--force-with-lease`（需二次确认）”；若 `GitError.Stderr` 含 `stale info`，
   Summary 为“强制推送被拒绝：远端已更新，--force-with-lease 租约已过期”，
   next 为“先获取（Fetch）或拉取（Pull）远端最新状态，确认要覆盖的提交后再
   重新强制推送”。`ui_text_test.go` 新增普通/陈旧两用例（红→绿），data-model
   错误表同步。重建后（34.8 s，18.5 MB）在完全相同的 stale 状态再次 Force
   推送，真实错误弹窗显示新摘要/新 next 且 raw 仍含 `(stale info)`
   （`real-cua6-stale-error-fixed.png`），关闭弹窗后 Push 对话框内联同样新摘要
   （`real-cua6-stale-inline-fixed.png`）；CLI 再确认远端仍 `1c2f703`、本地
   a0289f0 未被覆盖。
5. **边界**：Force with-lease 成功、二次确认与 stale 拒绝已由真实 UI+CLI 覆盖，
   并修复了发现的过时文案。仍未覆盖 History 右键“重置到该提交…”三模式、远程
   分支/标签删除、远端管理写，以及 §6.2 的滚动帧、冷启动、空闲 CPU、20 MB
   二进制、断网、2k 文件监听风暴、跨平台监听与启动亮暗切换。§6.2、任务 11
   步骤 1、4 与 M1 退出标准仍未完成。走查结束已关闭窗口、无残留 Lithe 进程，
   并删除临时配置与仓库，仅保留 6 张截图与文档。

## 第七次真实 CUA 局部走查（2026-12-30：10k 仓库 20 MiB 二进制降级与 30 s 空闲 CPU）

在已有 `build/windows-amd64/Lithe.exe`（mtime 2026-12-30 13:32:44，
19,346,944 B；`go version -m` 为 `vcs.revision=8326c4d`、
`vcs.modified=true`）上，用启动前不存在的
隔离 `%APPDATA%\lithe` 配置 `lastRepo` 自动恢复临时 10k 仓库
`lithe-bench-10k-round19-perf`（`tools/benchrepo`：10,000 提交、300 本地
分支、2,000 文件改动、20 MiB 未跟踪 `big.bin`），配置指向自建临时目录。
新增 1 张真实窗口截图 `real-cua7-binary-20mb.png`（1334×867）；窗口级 CUA
操作，无系统输入。构建早于 96b9d65 的提交，当时工作树已包含随后提交的
`ui_text.go` stale 文案修复（二进制含“租约已过期”），不是干净的 8326c4d
构建；`96b9d65..HEAD` 无生产差异，ui_text 改动不影响 Working Copy
二进制/空闲路径。

1. **列表**：真实窗口 Working Copy 显示“未暂存文件 (2001 文件)”，可见
   `? big.bin` 与 `changed/file 0000 中文.txt…`；侧栏显示 bench 分支与 2001
   徽标。
2. **20 MiB 二进制**：第一次窗口级 click 后树显示选中
   `changed/file 0000 中文.txt`（右 pane 是“未跟踪文件只能整文件暂存”），
   未出现二进制提示；重新读树后对 `big.bin` 执行控件声明的 UIA
   `SelectionItem.Select`，该行变成选中且右 pane 显示
   “二进制文件不可预览 · 20.0 MB”（截图为证）。该动作报告
   `foregroundChanged: true`，之后未再发送 UI 交互。CUA 往返时间不是帧耗时，
   不能据此宣称“1 帧内”或“无内存飙升”；仅记录 WorkingSet 约
   147.7 MB→152.3 MB、PrivateMemorySize 约 165.9 MB。
3. **30 s 空闲 CPU**：选中 `big.bin` 后不再交互，17:48:38–17:49:08 间隔
   30.07 s，`Get-Process` CPU 总时 28.40625→28.40625 s（delta 0，单核
   0%），`Responding=True`，WorkingSet 152,272,896→152,260,608 B。该 30 s
   窗口 CPU 采样 0% 是局部证据；未单独验证“无持续重绘”，整项与 §6.2
   整张清单仍不勾选。
4. **边界**：未测滚动帧、冷启动首帧、2k 文件全选暂存期间滚动切换、断网/取消、
   监听风暴、跨平台监听、启动亮暗切换等。§6.2、任务 11 步骤 1/4 与 M1
   退出标准仍未完成。已停止自建 Lithe（无残留进程），删除临时配置与仓库，
   仅保留 1 张截图与文档。

## 第八次真实 CUA 局部走查（2026-12-31：远端管理写、未合并分支拒绝与强制删除、远端分支删除）

在干净 HEAD `7a893433f4137e234281a0f4489b0562cc7ea69a` 重新
`go tool mygo build`（25.6 s；`Lithe.exe` 19,347,456 B，mtime
2026-12-31 00:04:32；`go version -m` 为 `vcs.revision=7a89343…`、
`vcs.modified=false`）后，通过 CUA 打开本机 Windows 真机窗口（1334×867）。
使用启动前不存在的隔离 `%APPDATA%\lithe` 配置和自建临时仓库
`lithe-cua-remote28-20261231`；本轮新增 5 张真实窗口图 `real-cua8-*.png`。
界面操作只是窗口级无障碍 Invoke/SetValue/SelectionItem/Toggle，未用系统
输入；结果另用 git CLI 核对。

仓库初始状态：`main` 在 `8fd64f4`（另有 `b.txt`），`feature/unmerged-cua`
在 `f29dcc1`（只在该分支的 `a.txt` 改动），`v-cua-28` 标签；本地只配置
`origin`（自建裸库）。`origin/main` 与 `origin/remote-del-cua` 都指向
`8fd64f4`；另有一个无引用的裸库 `backup.git`。History“所有分支”可见
`feature/unmerged-cua`、`main`、`origin/remote-del-cua` 与标签。

1. **远端管理写**：点工具栏“远端”，对话框先列出 `origin` 与
   `C:\…\origin.git`，有“删除远端 origin”按钮。填远端名称 `backup`、URL
   `C:\…\backup.git` 后“添加远端”从禁用变为可点；Invoke 后列表同时出现
   `backup`（及其 URL）与 `origin`、toast“已添加远端 backup”，字段清空且
   添加按钮禁用（空字段的即时校验提示“请输入远端名称”仍显示，不是添加
   失败；初始空表单即显示同一提示；禁用由 UIA 状态确认，截图里主按钮
   仍为蓝色，不能凭颜色判断）。点“删除远端 backup”后 toast“已移除远端 backup”，列表只剩
   `origin`，`git remote -v` 也只余 `origin` 的 fetch/push。截图为
   `real-cua8-remote-added.png`、`real-cua8-remote-removed.png`；添加后的
   toast 在无障碍树观察到，但截图时已消失，`remote-added.png` 只显示成功
   后的 backup/origin 列表与清空表单，`remote-removed.png` 才包含 toast。
2. **未合并分支拒绝→强制删除**：点“分支”→“删除分支”，勾选
   `feature/unmerged-cua` 后点“删除分支”，出现红字“分支 feature/unmerged-cua
   尚未合并到当前分支，勾选‘忽略合并状态强行删除’后再试”
   （`real-cua8-branch-unmerged-rejected.png`）；CLI `show-ref --verify
   refs/heads/feature/unmerged-cua` 仍为 `f29dcc1`（exit 0）。勾选“忽略合并
   状态强行删除”后再次点“删除分支”，toast“已删除分支 feature/unmerged-cua”
   并关闭对话框（`real-cua8-branch-force-deleted.png`）；CLI `git branch -vv`
   只剩 `main`，对 feature 的 `show-ref --verify` 失败 exit 128，`main`
   工作树干净。`main` 的删除复选框保持禁用。
3. **远端分支删除**：重新打开“分支”→“删除分支”，此时列表是禁用的当前
   `main`、`origin/main` 与 `origin/remote-del-cua`。勾选后者后“删除分支”
   启用，Invoke 后 toast“已删除远端分支 origin/remote-del-cua”
   （`real-cua8-remote-branch-deleted.png`）；CLI 确认本地
   `refs/remotes/origin/remote-del-cua` 已消失（只余 origin/HEAD、origin/main、
   main 与 v-cua-28 标签），`origin.git` 裸库 `show-ref` 只剩
   `refs/heads/main`。这是真实 `git push --delete` 路径。
4. **边界**：本轮远端仅为 `%TEMP%` 下的本地裸库路径，不含真实网络、凭据或
   远端服务；没有覆盖 History 上下文“重置到该提交…”Soft/Mixed/Hard
   三模式；工具栏“标签”对话框虽有“删除标签”页签，本轮未操作；也没有补上 §6.2 的真机滚动
   帧、冷启动到首帧、完整断网/取消、2k 文件期间真实滚动、监听风暴或启动
   系统亮暗切换。任务 11 步骤 1/4 与 M1 退出标准仍未完成。走查结束通过
   窗口关闭动作关闭自建 Lithe，确认无 Lithe 进程，删除本轮自建配置目录与
   临时仓库/裸库，仅保留 5 张截图与文档。
5. **完整回归与审核**：`go test ./...`（`-json -count=1 -timeout 30m`）
   前三次 exit1 均为 Windows 子进程噪声、无 DATA RACE：①692.491s 仅
   `TestLoadDiffPatchRejectsSpecialEntries`（git `hash-object -w` exit
   `0xffffffff`）与 `TestUnstageWithHead`（staged 输出被 R6016 污染），
   两项联合隔离 `-count=3` 全 PASS 20.321s；②626.982s 仅
   `TestStashRealOperationsAndDetail`（R6016 污染 worktree 检查），隔离
   `-count=3` 全 PASS 21.136s；③645.226s
   `TestDiffBinaryAndMissing/missing_and_expected_deletion`（git `rev-parse`
   exit `3765269347` = `0xe06d7363`）、`TestPullFastForward` 与
   `TestRemoteAddRemoveRealGit`（后两项 R6016 污染），三项联合隔离
   `-count=3` 全 PASS 64.391s。第四次完整 PASS **625.281s**、0 fail、
   0 DATA RACE。独立审核逐图复核无阻断；其建议的“初始空表单即显示提示、
   disabled 以 UIA 为准而非截图颜色”已补入第 1 点；初稿误写“标签删除无
   UI 入口”已在自查时纠正为“有页签未操作”并复核。§6.2 未勾。

## 第九次真实 CUA 局部走查（2026-12-31：本地标签删除与从全部远端删除标签）

在干净 HEAD `adf5fb1f877f358d81dfade6358fc780e27ef0e6` 重新
`go tool mygo build`（25.1 s；`Lithe.exe` 19,347,456 B，mtime
2026-12-31 01:08:00；`go version -m` 为 `vcs.revision=adf5fb1…`、
`vcs.modified=false`）后，通过 CUA 打开本机 Windows 真机窗口（1334×867）。
使用启动前不存在的隔离 `%APPDATA%\lithe` 配置和自建临时仓库
`lithe-cua-tag29-20261231`（`main` `93a99bb`，含一次提交 `tagfile.txt`；
本地另有轻量标签 `v-local-29=93a99bb`，附注标签 `v-shared-29=90581c1`；
两个自建裸库 `origin`、`backup` 都只有 `main` 与 `v-shared-29`）。本轮新增
4 张 `real-cua9-tag-*.png`。界面操作均为窗口级无障碍 Invoke/SelectionItem/
Toggle/ExpandCollapse，无系统输入；结果用 git CLI 核对。

1. **本地标签删除**：点工具栏“标签”→“删除标签”TabItem，展开
   `ant.Select` 的 ComboBox“需要移除的标签”，选项为默认空项、`v-local-29`
   与 `v-shared-29`。未选时危险按钮“删除标签”禁用并显示
   “请选择要删除的标签”；复选框“从全部远端删除标签”未勾，说明为
   “将依次从这些远端删除标签：backup、origin”。SelectionItem.Select
   `v-local-29` 后按钮启用、复选框仍未勾（`real-cua9-tag-local-ready.png`）。
   Invoke 后 toast“已删除标签 v-local-29”，对话框关闭，侧栏只余
   `v-shared-29`（`real-cua9-tag-local-deleted.png`）。CLI 确认本地
   `git tag --list` 仅 `v-shared-29`、本地 show-ref 已无 `v-local-29`；
   `origin` 与 `backup` 两个裸库仍都有 `main` 与 `v-shared-29`。这说明未勾
   远端选项时只删除了本地标签。
2. **从全部远端删除共享标签**：重新打开“标签”→“删除标签”，下拉只剩空
   默认项与 `v-shared-29`（`v-local-29` 不再列出）。选 `v-shared-29` 并勾选
   “从全部远端删除标签”，说明仍为“将依次从这些远端删除标签：backup、origin”，
   危险按钮启用（`real-cua9-tag-shared-ready.png`）。Invoke 后 toast
   “已删除标签 v-shared-29”，侧栏“没有标签”，History 徽标中的
   `v-shared-29` 消失（`real-cua9-tag-shared-deleted.png`）。CLI：
   `git tag --list` 为空；本地 show-ref 无任何 tag，只余 `main`、
   `backup/main`、`origin/main`；`origin.git` 与 `backup.git` 的 show-ref
   都只剩 `refs/heads/main`；三处 `for-each-ref refs/tags` 均为空。真实走了
   本地删除与两个远端的 `push --delete` 删除标签路径。
3. **边界**：远端仅为 `%TEMP%` 下的本地裸库路径，不含真实网络、凭据或
   远端服务；本轮验证删除成功路径，没有在真机覆盖远端删除失败后的内联
   错误/部分完成重试（已有测试覆盖）。History 上下文“重置到该提交…”
   Soft/Mixed/Hard 三模式仍未真机验证；§6.2 的真机滚动帧、冷启动首帧、
   断网/取消、2k 文件期间真实滚动、监听风暴或启动系统亮暗切换仍未完成。
   任务 11 步骤 1/4 与 M1 退出标准仍未完成。走查结束通过窗口关闭动作关闭
   自建 Lithe，确认窗口列表为空、无 Lithe 进程，删除自建配置目录与临时
   仓库/裸库，仅保留 4 张截图与文档；未改生产代码。
4. **完整回归与审核**：`go test ./...`（`-json -count=1 -timeout 30m`）
   首跑 PASS **702.342s**、0 fail、0 DATA RACE。独立只读审核 4 md + 4 PNG
   无阻断：四图与 `ui_dialog_tag.go`、`gitops_parity.go` 的文案及
   `push --delete refs/tags/…` 路径一致，CLI 状态与九批计数/尺寸一致；未选
   时按钮 disabled 与 CLI refs 结果由 UIA/CLI 叙述和源码支撑，未声称截图
   本身包含它们。§6.2 未勾。

## 第十次真实 CUA 局部走查（2026-12-31：History 提交文本右键与“重置到该提交” Soft/Mixed/Hard）

在 HEAD `54358570ad477b8d24190bfa3e191355774f29e9`（已提交 Go 代码同 `ba805f9`）
上修复后再 `go tool mygo build`（exit 0；`Lithe.exe` 19,348,480 B、mtime
2026-12-31 04:34:35；`vcs.revision=5435857…`、`vcs.modified=true`，包含
本轮未提交修复），通过 CUA 打开真机窗口 1334×867。使用启动前不存在的隔离
`%APPDATA%\lithe` 与自建临时仓库 `lithe-cua-reset32-20261231`：A `8cbe31a`
`reset A`、B `061ccac` `reset B`、C `004e4f4` `reset C`（main=C，初始干净）。
界面操作全为窗口级无障碍 Invoke/SelectionItem/Toggle，无系统输入；结果用
git CLI 核对。新增 8 张 `real-cua10-reset-*.png`。

本轮先确认了此前真机无法到达重置对话框的两个原因：CUA 窗口 `click` 与截图
位置存在固定偏移，以及 History 行内可选中文本自带的 `Copy`/`Select All`
菜单抢占右键。正式修复在 `ui_history.go`：普通提交行菜单由 `ContextMenu`
改为窗口内绘制的 `PopoverMenu`，行内 Subject/时间/作者/短哈希/未提交文件数
及 decoration 标签设为 `Unselectable()`。新测试
`TestHistoryRightClickOnSubjectTextOpensRowMenu` 修补前失败、修复后通过；
`ui_history_test.go` 的菜单断言改成 drawn menu 的 `HasText`/`Click`/
`AccessByRole`，`docs/interactions.md` §5.3 同步。其它菜单未改。

1. **菜单**：右键 reset B 行（含其提交主题文本）打开完整 History 菜单并先
   选中 B（`real-cua10-reset-menu.png`）；修复后在 reset A 的主题文本上右键
   也为 History 菜单而非 Copy / Select All。
2. **Mixed**：默认选中 Mixed（`real-cua10-reset-dialog-mixed.png`），
   Invoke“重置”→ toast“已重置到 061ccac”，History 出现“未提交的更改 2 个
   文件”，main 行到 reset B（`real-cua10-reset-mixed-done.png`）。CLI：
   HEAD `061ccac`；status ` M app.txt`、`?? c.txt`；cached diff 为空；
   app.txt=`C`、c.txt 仍在。即 HEAD/index 到 B、工作区保留 C 改动。
3. **Soft**：CLI `git reset --hard 004e4f4` 恢复 C 并等监听刷新，从 reset B
   菜单进入对话框选 Soft，说明为“只移动当前分支的 HEAD，暂存区和工作区保持
   不变。”（`real-cua10-reset-dialog-soft.png`）；执行后 toast 与 History
   更新（`real-cua10-reset-soft-done.png`）。CLI：HEAD `061ccac`；status
   `M  app.txt`、`A  c.txt`；cached diff 为两文件 2 insertions/1 deletion；
   app.txt 仍 `C`，暂存区/工作区保留 C 改动。
4. **Hard**：再次 CLI 恢复 C 并等刷新，选 Hard 后显示警告“Hard 会丢弃未提交
   的更改，且无法恢复。”与未勾“我了解 Hard 会丢失未提交的更改”，此时
   “重置”disabled（由 UIA 状态确认；`real-cua10-reset-dialog-hard.png`
   的颜色不能判断 disabled）；Toggle 勾选后按钮
   启用（`real-cua10-reset-hard-ack.png`）；执行后 toast、History 只余 main
   reset B 与 reset A（`real-cua10-reset-hard-done.png`）。CLI：HEAD
   `061ccac`、status 为空、app.txt=`B`、c.txt 不存在、仅 `app.txt`/`b.txt`。
5. **边界**：全在 `%TEMP%` 本机临时仓库，无远端/网络；三轮都从干净 C 开始，
   Hard 只验证警告/勾选门槛与成功重置，未制造未提交改动验证丢弃，也未真机
   覆盖失败/取消路径（已有测试覆盖）。走查后停止本轮自建 Lithe、清理临时仓库
   与自建 `%APPDATA%\lithe`，无残留进程。其它 §6.2 真机项与整张清单仍未完成。
   扩展断言后全量首跑 685.531s exit1 仅 `TestDiffCacheUsedByLoader`
   （Access is denied，无 DATA RACE），隔离 `-count=3` PASS 11.123s；重试
   `go test ./...` PASS **729.680s**、0 fail、无 DATA RACE。独立审核无阻断；
   建议已补强并复核无新阻断。CI：run54（`832ec3e`）三平台 success；run55
   （`924e9db` docs-only）macOS 出现 Search 取消测试一帧等待过紧的真实失败
   （Ubuntu/Windows success），仅改 `ui_search_test.go` 用 waitTesterUntil
   等空指引（不推进假钟）后的 `050e1c5` 经 run56 Ubuntu（含 race）/Windows/
   macOS 三平台 success。

## 第十一次真实 CUA 局部真机走查（2026-12-31：10k History 真机滚动续载帧统计）

在干净 HEAD `ee5e9d25a3d107930916e7250c771293469f7b7c` 上 `go tool mygo build`
exit 0：`Lithe.exe` 19,348,480 B、mtime 2026-12-31 06:10:55、
`vcs.revision=ee5e9d2…`、`vcs.modified=false`。`tools/benchrepo` 新建
`%TEMP%\lithe-scroll33\bench-10k`（10000 commits/300 branches/2000 files/
20 MiB，HEAD `c827e09`，2001 条待处理变化，最新主题 benchmark commit 9999）。
用隔离 `LITHE_CONFIG_DIR=%TEMP%\lithe-scroll33\cfg` 与 `MYGO_FRAME_STATS=1`
由 PowerShell 启动真实 Lithe 并把 stderr 重定向 `frame-stats1-stderr.log`，再以
CUA `getApp` 附着 1334×867 真窗口；侧栏 UIA Invoke History 后，
`app.activate()`（自有窗口起初被遮）用窗口级滚轮
`scroll(x=800,y=400,deltaLinesY=-10)` 滚动。新增 3 张
`real-cua11-scroll-{top,load1,load2}.png`；无系统输入。

1. **滚动取证**：记 History 稳定后 stderr 偏移 1,410 B。先 1 次滚轮使可见行
   9999…9991→9991…9979。以下为 **UIA 读树范围**（含被裁切行）；截图实际
   可读：top 9999…9993、load1 9599…9592、load2 9199…9192。第一段 33 次
   （脚本墙钟 59 s，含 CUA 等待/读树）滚到 UIA 9602…9590，首次出现 `<9600`
   行 → 按 `ui_history.go` 的初始 400 条/`NearEnd(50)`/限值 +400 源码推断
   第一次 400 条续载（400→800）；第二段 34 次（63 s）滚到 UIA 9201…9189，
   首次 `<9200` → 推断第二次续载（800→1200），此处距 1200 条的理论底部约
   8800 尚有 389 行，立即停止，未触发第 3 次。合计 **68 次真实滚轮**；等
   2 s 收尾后日志无追加。续载次数不是直接记录的 `logLimit`/加载次数。
2. **帧统计**：滚动期间 stderr 1,410→3,328 B，新增 **4 条 ≥8 ms 帧**：
   frame 172 **8.7 ms**（layout 0.7/present 1.2/other 6.8）、191 8.1 ms、
   206 8.4 ms、238 8.1 ms。最大 **8.7 ms**，**>20 ms 与 >50 ms 均 0**，
   >8 ms 共 4 帧。`MYGO_FRAME_STATS=1` 记录 ≥8 ms 帧（阈值 8 ms；未记录者
   <8 ms）。偏移 1,410 B 前是初始化/History 稳定期日志（frame3 21.0 ms、
   frame38 37.7 ms、frame42 8.2 ms），不计入滚动窗口。
3. **边界**：捕获窗口的帧日志中无 >50 ms 帧（帧总耗时代理，未独立测主线程
   任务；不外推全量/其他平台/其他时段），但未达到 §1
   “滚动每帧 ≤8 ms”更严目标；Windows 单机单场景、未滚完全部 10,000 行、
   未系统测内存/GC/屏幕录像/独立主线程 profiler，帧统计有开销，脚本墙钟含 CUA
   等待/读树不是 FPS/续载耗时 SLA。**§6.2 整张仍不勾选**（冷启动 1 次超预算、
   loadMeta/loadLog400 时间预算未达等），任务 11 步骤 1/4 与 M1 退出标准仍未
   完成。走查后按路径停止自建 Lithe PID 6092、删除自建 `%APPDATA%\lithe`
   （仅 `logs/crash.log` 0 B），临时仓库/帧日志/分析 JSON 已删除。详见
   `docs/performance.md` §6.20 与 manual-status。
   本轮默认 CGO=1 的本地 full 三次均未 clean（另见第4次 CGO=0 对照）：两次 `lithe.test.exe` Windows heap-corruption
   APPCRASH（0xc0000374，ntdll.dll+0x112265；dumps 4292/20896 保留）+ 一次
   R6016 单测失败；隔离实际对象为 LoadMetaRefsKeepRealUpstreamTrack /
   LoadMetaCarriesInProgressOps / LoadMetaSortsRefsAndStashes，各 `-count=3`
   PASS（27.959/7.767/19.343s）；原因未确认，不称
   噪声/恢复，同代码 CI run57 三平台 success 仅为背景。详见 plan §9.28。
   R34 用临时 Python minidump 库只读解析两份 dump：异常地址/RIP 都相同
   （ntdll+0x112265/+0x160bc4），各 30 线程/57 模块（同 13 个 LVUAAgent
   Vozokopot/MozartBreath* 模块，仅环境线索）；dump1 崩溃线程栈只见 Go runtime/ntdll
   符号，无 application/test 代码符号；原因仍未确认，dump/WER 保留。
   详见 plan §9.29。
   第 4 次 CGO=0 对照（`CGO_ENABLED=0 go test -json -count=1 -timeout 30m ./...`）
   也未 clean：07:12:37→07:22:29 591.876s exit1，400 pass/0 test fail/无 race；
   `TestGitFlowDialogInitAndFlows` 的 loadMeta worker 在 `syscall.CreateProcess`
   路径发生 Go runtime `Exception 0xc0000005`（PC 0x7ffdf01efe46），无新
   WER/dump；隔离 -count3 PASS 33.645s。runtime.cgocall 是 Go1.27.3 Windows
   SyscallN 的固定跳板（CGO=0 仍存在，不是启用 CGO 的证据）；CGO=0 未 clean
   且异常变为不同代码/位置的 0xc0000005（CreateProcess 路径），不是复现前两次
   0xc0000374，不能确认同根因、也不能排除此前两次与 CGO 构建有关；原因仍未
   确认、无 clean full。详见 plan §9.30。
   R35 聚焦压力（11 个 TestLoadMeta* + TestGitFlowDialogInitAndFlows，-count=10）
   445.313s exit0、120 pass、0 fail、无 race、无新 WER/dump：未复现。另查 Go 上游
   #83418（Windows syscall_syscalln 未保活参数数组，GC 可使 asmstdcall 读到
   已释放/复用的参数；1.27.3 本地无修复，89cd6eb 仅在 master，1.27/1.28
   release 分支未见）；但第4次 CreateProcess 是直接固定参数 SyscallN，本地
   `go build -gcflags='syscall=-m=2'` 在 zsyscall_windows.go:545 显示 argument
   does not escape（栈上），与 #83418 的堆数组（LazyProc.Call/Proc.Call）不
   匹配，不能作为候选、不能解释两次 0xc0000374；#81238（exception recovery 栈下写 CONTEXT 损坏 heap）
   本机无 avx512f/amx，仅低权重备选。原因仍未确认、未改生产代码、无 clean
   full。详见 plan §9.31。

## 最终独立审核记录（2026-12-30）

任务 11 后由未参与实现的审核者按目标/文档/完整 diff 独立复核，发现的问题
（性能文档旧数字、无效 busy 测试、截图 hover/描述、History 图泳道坐标、
Search 作者列换行）均已修复并复核关闭；审核确认无阻断。复核后仍诚实保留
的未完成项：10k 仓库性能未达标（当时 `LoadMetaReal` 1.245–2.241 s；
后续 §6.7 优化后仍 535–739 ms > 100 ms 预算，`LoadLog400Real` 300–685 ms
> 150 ms 预算）、页签 `Stats().Made` 阈值未量化；独立审核时真机只完成了
第一轮局部 CUA 走查，随后追加第二至七轮（见上文）同样只覆盖局部，
`docs/performance.md` §6.2 多项人工/性能验收
仍缺。任务 11 计划中步骤 1、4 保持未勾。第三轮发现的 merge 错误文案另行
修复并经独立审核两轮复核；后续第二至七轮真机证据文档均经独立审核。第六轮
发现并修复了 stale 租约提示文案（`ui_text.go`、`ui_text_test.go`、
`gitx_test.go`、data-model），经独立审核确认无阻断。第七轮只补 10k 仓库的
20 MiB 二进制降级、空闲 CPU 局部证据与 loadLog 探测文档，未改生产代码。

## 仍缺的真机人工项

见 `docs/acceptance/m1/manual-status.md`。截至 2026-12-31 共完成十二次真实
窗口局部走查：第一轮（`889fbd3`；打开临时仓库 → 文件状态/选中 diff →
暂存 → 提交 → History 详情 → Search → 创建并检出分支）；第二轮
（`ce0496b`；hunk 丢弃、stash 创建/只读详情、annotated tag、rebase 冲突
中止及解决暂存后的继续）；第三轮（`ad24f9b` 及修复后；重置所有 hard
reset to HEAD、真实 merge 冲突中止/解决暂存后继续，并修复冲突错误文案）；
第四轮（`70f7de8`；Push 非快进拒绝、Pull 冲突解决继续、成功 Push 与
再次 Pull 冲突中止）；第五轮（沿用 `70f7de8` 构建；Git Flow 初始化及
Feature/Release/Hotfix 全流程）；第六轮（`70f7de8` 构建及 stale 文案修复后
重建；Force with-lease 成功、远端再推进后的 stale 拒绝与文案修复）；第七轮
（13:32 构建；10k 仓库 20 MiB 二进制降级与 30 s 空闲 CPU 局部证据）；
第八轮（`7a89343` 构建；远端管理添加/移除 backup、未合并分支拒绝与强制
删除、远端分支删除）；第九轮（`adf5fb1` 构建；本地标签删除、从全部远端
删除附注标签）；第十轮（`5435857` 加 History 右键修复构建；提交文本右键、
“重置到该提交”Soft/Mixed/Hard 三模式）；第十一轮（`ee5e9d2` 干净构建；
10k History 两次 400 条续载的 68 次真机滚动与帧统计）；第十二轮（`2d43283`
重建；20 MiB 二进制提示、帧序与内存局部真机补测）。先前权限
桥超时的记录保留。

**仍未完成（截至第38轮）**：其它未覆盖的真机操作与5个§6.2项：第1项冷启动
（一次323.5ms>300）、第3项10k滚动（4帧>8ms、未滚到底）、第5项20MiB提示/
内存（§6.22，提示在第二绘制帧）、第10项忙碌反馈的三处缺口、第11项缩放
无布局抖动未量化。已勾：第2（§6.21，真机Windows/light限定）；第4（§6.24，
自动化UI级，真实repo+Stage）；第6（§6.24，loopback真实连接失败级）；
第7（§6.24，真实fsnotify+时钟watcher级）；第8/9（§6.23，自动化测试级）。
`docs/performance.md` §6.2 与 M1 退出标准仍未完全达成，任务11步骤1、4保持未勾。

## 2026-12-31 续：真机空闲 30 秒（第36轮，非 CUA 输入）

- 干净 HEAD `2df81ee` 重新 `go tool mygo build`（exit0，工具报告 26.5s，
  `Lithe.exe` 19,348,480 B、`vcs.revision=2df81ee…`、`vcs.modified=false`）：
  两个隔离真窗口场景——1 提交小仓库、10k/300 分支/2000 文件/20 MiB 仓库——
  各自配置 `theme=light` 并确认 `openRepos` 打开。等帧稳定后以
  `MYGO_FRAME_STATS=all` 静置 30.5s（无 CUA/人工交互，无新截图）：
  小仓库 30.5197s CPU delta **0**、帧 29→29、stderr 13,827 B 无增长；
  10k 仓库 30.5094s CPU delta **0**、帧 26→26、stderr 12,353 B 无增长；
  Responding 始终 true。**§6.2 第2项“空闲30秒CPU0、无持续重绘”本轮已勾**
  （详见 `docs/performance.md` §6.21 与 manual-status）；其余 10 项仍未勾，
  任务 11 步骤 1/4 与 M1 退出标准仍未完成。临时仓库/配置已清理，保留
  `%TEMP%\lithe-idle-round36` 的采样 JSON 与帧日志；本轮启动新建的
  `%APPDATA%\lithe`（window-state.json 170 B、空 logs/crash.log，无
  config.json）也已删除，正常 config.json 未读写。

## 2026-12-31 续：20 MiB 二进制局部真机与第8/9项测试级补充（第37轮）

- 干净 HEAD `2d43283` 重建（`go tool mygo build` exit0，22.6s；`Lithe.exe`
  19,348,480 B、mtime 08:52:54、`vcs.revision=2d43283…`、`vcs.modified=false`）。
  `benchrepo` 5.1s 生成 10k/300 分支/2000 文件/20 MiB 仓库（`big.bin`
  20,971,520 B），隔离 light 配置、`MYGO_FRAME_STATS=all`。
- CUA 通过 UIA `SelectionItem.Select` 选 `? big.bin`（非系统输入）后，窗口显示
  `二进制文件不可预览 · 20.0 MB`，新截图即 `real-cua12-binary-20mb-round37.png`。
  但帧序显示首次选择 frame21 仅选择反馈（0 shaped/0 text layouts），frame22
  才 8 shaped 提示；重置到非二进制文件后重选，frame27 同样 0 shaped、frame28
  才 8 shaped。**§6.2 第5项字面“1 帧内给出提示”不成立，仍不勾**（§6.22）；
  100ms 内存采样峰值 WS +9.84 MB/5.9%，不能证明“无飙升”。
- 第9项按自动化测试级（`ui.NewTester` 状态驱动，非真机/非实际点击）勾选：
  `TestHistoryRapidFiveSelectionShowsOnlyFinalDetail` 6 提交做满 b→c→d→e→f
  5 次切换并放行旧挂起结果，20 帧后旧内容不出现、所有 diff 请求/选中文件只
  指向 f；`-count=10` PASS 2.605s、`-race` PASS 2.908s。
- 第8项补测试级断言：`watch_test.go` 的伪时钟切换测试新增 Switch(2) 后及
  new gen Complete(2) 后旧 `Event(1)` 断言，新增 app 层旧 onChange guard 测试
  （gen1 callback 在 repoGen=2、scheduler 尚未切代时 post，30s 后
  refreshRev 不变）；`-count=10` PASS 0.312s、`-race` PASS 2.545s、vet exit0；
  **第8项按 scheduler+app 自动化测试级勾选，非真机**（§6.23）。
- 清理：关闭 PID 31624、无 Lithe 进程；temp repo/cfg 删除，自建
  `%APPDATA%\lithe` window-state/logs 已删；保留 `%TEMP%\lithe-binary-round37`
  的 stderr、mem-series CSV、action 时间、测试日志。未改生产代码。

## 2026-12-31 续：R38 按明确级别补勾第4/6/7项（无新截图）

- HEAD `d9140e8`；只重跑/记录，未改测试或生产代码；无新截图。证据均非真机/
  非鼠标键盘输入。
- **第4项（自动化UI级，真实repo+Stage）**：`LITHE_LARGE_STAGE_TEST=1`
  `TestLargeWorkcopyStageAllKeepsListInteractive` PASS24.47s；2000文件、
  真实loadMeta；点击暂存所有后busy1/disabled，gate中滚3000行/选行/移选、
  release后202.8745ms真实Stage执行中仍可KeyDown(0109→0110,busy1)，最终
  2000 staged。日志 `%TEMP%\lithe-r38-evidence\large-stage-r38.txt`；
  env-gated默认full skip，无窗口Tester（非真机帧耗时）。
- **第6项（loopback真实连接失败级）**：默认
  `TestRemoteNetworkFailureKeepsUiResponsive` PASS17.39s；fetch2.4008s、
  pull2.7660s、push2.3984s 经已关闭127.0.0.1 port+真实git；错误详情/清理/
  可切换History/Working Copy按§6.14断言；log `...\network-failure-r38.txt`。
  边界：非物理断网/黑洞/未等满120s，不称真机断网。
- **第7项（真实fsnotify+时钟watcher级）**：`LITHE_REAL_WATCH_TEST=1`
  `TestRealWatch` PASS42.832s：burst7.46s（1000文件1.6659786s→2000callbacks、
  1 refresh、delay3.0005904s）；continuous34.98s（61写30.00279s→122callbacks、
  2 refresh、offset15.003/30.023s）；log `...\real-watch-r38.txt`。3s/15s=
  config默认；onRefresh后20ms模拟Complete；未测refresh后真实git/UI、无macOS；
  env-gated(full skip)。
- 第10/11/1/3/5项仍[ ]（缺口见§6.24）；R38 当时 §6.2 勾第2、4、6、7、8、9
  项，其余5项未勾；任务11步骤1/4与M1退出标准仍未完成；R39见下节。

## 2026-12-31 续：R39 第10项按自动化测试级组合证据勾选（无新截图）

- HEAD `3c771bd`；只改测试 `ui_busy_acceptance_test.go`（+48/−1），未改
  生产代码，无新截图。采用 reviewer 同意的 §6.13 真实点击/真实 Stage +
  本轮扩强 §6.15 的组合证据；均 `ui.NewTester` 自动化测试级，非真机/非
  真实鼠标键盘，不是单个真实对话框点击的端到端测试。
- 本轮 §6.15 `TestShellBusyAreaThresholdCancelAndViewSwitch` 的 fixture
  追加80条未暂存（共82条）并等待 `file-0000.txt`；150ms busy可见后断言
  `errorDialogOpen==false` 且无 `RoleDialog`、`Scroll(...,0,3000)` 后旧首行
  消失/上移且窗口内出现后续 `file-00xx.txt`、busyCount仍1；随后
  `Focus("提交信息")`→`Type("draft")`→`commitMessage=="draft"`。原阈值、
  取消/“正在取消…”/清理、Cmd+2/1视图切换与本地写无取消断言保留。
- 复用 §6.13：真实2000文件repo中 `Click("暂存所有")`→busy1/disabled，gate
  中scroll3000行/ClickAt/KeyDown；release后202.8745ms真实Stage执行中
  KeyDown 0109→0110（busy1），最终2000 staged（自动化UI级，非帧耗时）。
- 验证：单跑 PASS0.05s（包1.138s）、`-count=10` PASS0.544s、`-race`
  PASS2.783s/0 DATA RACE、vet exit0；日志
  `%TEMP%\lithe-r39-evidence\busy-expanded-{count10,race}.txt`。两次full
  均未clean：首次 **631.297s exit1**，643 pass/1 fail/6 skip、无DATA RACE；唯一失败
  `TestGitFlowInitStartFinishRealGit` 为历史形态 Windows R6016
  （`release branch still exists: "runtime error R6016..."`），本轮busy测试
  在full中PASS0.06s；隔离单跑PASS17.42s、`-count=3` 16.61/15.18/14.92s。
  第二次 **702.408s exit1**（10:14:59→10:26:41），仍643 pass/1 fail/6 skip、
  无DATA RACE；唯一失败 `TestLoadHistoryScopesAndRealGitFilter`（
  `history_parity_test.go:117: git [branch remote-seed]: exit status
  0xffffffff`，2.95s，无R6016关键字），busy测试在full中PASS0.09s；隔离
  单跑PASS18.30s（包18.933s）、`-count=3` 23.31/20.67/16.31s（包60.906s）。
  两次full均未clean，不称环境噪声，不宣称R6016/子进程异常根因已解。
- R39 当时 §6.2 勾第2、4、6、7、8、9、10项（共7/11）；余第1、3、5、11项，
  任务11步骤1/4与M1退出标准仍未完成；R40见下节。

## 2026-12-31 续：R40 第11项按自动化 Tester 帧级勾选（无新截图）

- 基于 HEAD `f0df407`；只改测试 `ui_resize_theme_test.go`（+200行），未改
  生产代码、无新截图，证据为自动化Tester帧级（有限离散尺寸稳定帧），非
  真机拖拽/DPI/启动加载逐帧。
- 新增 `TestDiffViewReflowsAcrossIntermediateSizesWithoutJitter`：真实diff
  fixture 80行old/new；每次 `Resize`（内部已画一帧）后显式 `Frame`，读
  Old/New完整bounds——每尺寸**第二个稳定帧**。20次Resize/21采样；每态
  W/H>0、窗口内、Old/New二维投影不重叠、AccessAll无负W/H、Value保留、
  calls不变、Remade0。宽扫900→860→…→700→…→900（h600）W严格
  449.5→429.5→409.5→389.5→369.5→349.5再逐级回；Y/H恒定。高扫
  700×600→570→540→510→480→逐级回600，H严格308→278→248→218→188
  再逐级回308，W/X/Y恒定；最终W449.5/H307.99805复原，文本未丢。
- 主题原测试（light/dark cfg、同WORKSPACE矩形、11880格像素不同）保留；
  各就绪后连续12次 `Frame()`，`WORKSPACE`四字段完全一致。只是单锚点，
  非加载初始逐帧/全窗口。
- 验证最终加固版：单跑PASS1.985s（theme0.17/new0.05/old0.03）、
  `-count=10` PASS1.841s、`-race` PASS3.610s/无WARNING、vet exit0；log
  `%TEMP%\lithe-r40-evidence\theme-resize-{count1,count10,race}.txt`
  （7,324/72,268/96B）。最终版首次full **919.231s exit1**（13:41:09→
  13:56:28）：644 pass/1 fail/6 skip、无DATA RACE；唯一失败
  `TestRemoteAddRemoveRealGit` 为R6016（`ui_remote_test.go:74`，3.90s），
  三项theme/resize在full中PASS0.07/0.02/0.05s；隔离单跑PASS5.57s（包
  6.192s）、`-count=3` PASS4.09/5.17/5.39s（包15.140s），**full未clean，
  不称环境噪声，不宣称R6016根因已解**。更早一次full在11:13
  `TestStashRealOperationsAndDetail` 处被会话中断（238,809B、无最终事件），
  日志另存 `...\full-round40-interrupted.json`，不计PASS/FAIL。
- **第二次完整重试仍失败**：13:57:29→14:18:35 **1265.753s exit1**，仍
  644 pass/1 fail/6 skip、无DATA RACE（`lithe-full-round40-retry.json`，
  536,708B）；唯一失败 `TestRebaseCherryPickRevertReset` 为R6016
  （`parity_ops_test.go:481`，11.16s），三项theme/resize在full中PASS
  0.09/0.03/0.07s；隔离单跑PASS12.75s（包13.289s）、`-count=3`
  PASS16.09/17.07/15.24s（包48.782s）。两次明确完整运行均未clean，不称
  环境噪声，不宣称R6016根因已解。
- 边界：仅DiffView双栏几何，AccessAll只查负宽高，宽扫不称X锚定、高扫X/Y
  已断言，主题单锚点；不可称全窗口/首帧/真实拖动/DPI无抖动。
- R40当时§6.2勾第2、4、6、7、8、9、10、11项（共8/11）；余第1、3、5项，任务11
  步骤1/4与M1退出标准仍未完成；R41见下节。

## 2026-12-31 续：R41 冷启动复测 21/21 >300ms（无截图，未改勾选）

- 未改生产/测试代码；干净`go tool mygo build` exit0，`Lithe.exe`
  19,348,480B mtime14:36:38、`vcs.revision=32019d2…`、`vcs.modified=false`。
  临时仓库外Go探针以`MYGO_FRAME_STATS=all`+隔离`LITHE_CONFIG_DIR`（light、
  lastRepo指向场景、openRepos空）启动真实进程；`cmd.Start()`前取起点，
  首条含`mygo: frame`且` took `的stderr行即首帧，随后Kill+Wait；新进程/
  间隔500ms。
- 空仓库13次**327.649–1349.290ms/中位550.543**（自耗6.8–98.9/中位15.5，
  13/13>300ms）；benchrepo 10k/300/2000/20MiB 8次
  **321.392–1227.894ms/中位482.440**（自耗8.7–95.1/中位16.75，8/8>300ms）。
  21/21 `config_changed=false`（openRepos0、lastRepo保留），无Lithe残留。
- 外部另一DSH项目go test/vet在14:38–14:40并发，4+3冒烟样本作废；14:43:15–31
  连续15s无go.exe后正式13+8次14:43:32→14:43:56完成，后检查无go.exe。评审
  另见14:43:56.996外部DSH `go test aly/client/aly-client/client -run
  TestSpeedCompareTmp -count=1 -v`，晚于formal-10k.csv mtime14:43:56.367/
  stdout14:43:56.369约0.63s（子进程14:44:01），未覆盖/不影响21样本；
  不称采样后持续无go。同§6.19未清OS缓存、热文件缓存非完全冷盘。其它
  后台应用未隔离、无同负载历史基线，不能证明≤300ms也不归因回归；#1仍[ ]，
  旧§6.19 323.5ms离群保留。
- 本轮首次启动创建`%APPDATA%\lithe`（仅空logs/crash.log，14:38:00），记录后
  删除；临时仓库/cfg清理，保留`%TEMP%\lithe-startup-r41\`的formal-*.csv、
  formal-*.stdout.txt、formal-sampling-observations.txt、probe-main.go
  （无效冒烟CSV留档）。
  R41当时§6.2为8/11（余1/3/5），任务11步骤1/4与M1退出标准仍未完成；
  R42见下节。

## 2026-12-31 续：R42 第3项按自动化 Tester 合成10k全程到末行勾选（无新截图）

- 只改测试`ui_history_large_test.go`（+39/−1），未改生产代码、无新截图。
  扩展默认`TestHistoryTenThousandRowsScrollLoadsNextPages`：从旧的到1200
  为止，继续从1200→1600→…→10000逐页走生产loadHistory异步调度路径、由fake即时前缀hook回填，再滚到
  唯一Subject末行`commit 0`可见（benchCommits+layoutGraph合成，Tester1280×
  760，fake即时prefix Hook；走真实生产History虚拟列表/Scroll/EndReached→
  限额+400路径）。
- 初始400稳定后每次tt.Scroll/tt.Frame墙钟（含Scroll内部Frame及
  waitTimedLoad等待/结算帧）全部计入累计slow；want=1600..10000每+400，
  校验channel limit==want。硬断言：累计slow>50==0、logLimit==10000、末行
  可见、无额外load。实测单跑PASS0.13s（包1.152s）：measuredFrames202/
  statsDelta148/maxFrame4.2704ms/>8ms0/>50ms0/madeDelta10503；count10全
  PASS（包1.904s），各轮max3.1915–7.1615ms、每轮>8ms0/>50ms0（madeDelta
  首轮10503其余10508）；race PASS4.077s无WARNING；gofmt/diffcheck/vet
  exit0。log `%TEMP%\lithe-r42-evidence\history-bottom-{count1,count10,race}.txt`。
- **完整测试本轮未clean**：15:07:45→15:27:36 **1191.83s exit1**，**644 test
  pass/1 fail/6 skip**、无DATA RACE（`%TEMP%\lithe-full-round42.json`，537,068B）。
  唯一失败 `TestRebaseConflictAbortAndSkip`：`parity_ops_test.go:415: rebase
  skip left branch "feature\n\r\nruntime error R6016\r\n- not enough space
  for thread data"`（16.25s）；与本轮改动无关、同历史R6016未归因。隔离单跑
  **PASS12.03s**（包12.547s），`-count=3` **PASS8.01/8.21/10.06s**（包26.610s），
  log `...\rebase-skip-isolated-r42.txt`、`...-count3-r42.txt`。评审注意到
  外部另一项目go test于15:05与full并行；无同负载基线，不据此归因/不称环境
  噪声；**full未clean，不宣称R6016根因已解**。full中History测试仍 **PASS0.44s**
  （measured202/statsDelta148/maxFrame**24.7149ms**/>8ms**1**/>50ms**0**/
  madeDelta10508）：硬断言>50ms0成立，但>8ms0只定向运行观察，full并发时有
  1帧>8ms。
- 边界：合成数据+即时loadHistory hook，不测真实git/log耗时/真实滚轮/窗口/
  平台/GC/内存；Stats.Made~10503/10508与总节点不是内存预算；>8ms=0只是
  定向运行计数未断言（full并发时见>8ms=1/max24.7149ms），不称测试保证≤8ms或真实≤8ms SLA。§1“滚动每帧≤8ms”硬目标
  仍未过：旧§6.20真机68滚轮只到约9200/10000、4帧>8ms(max8.7)、>50ms0、
  未到真底部，原样保留；本自动化定向运行到末行>8ms0是另一范围补证，不覆盖旧真机
  结果、不称真机全量≤8ms。
- §6.2现勾第2、3、4、6、7、8、9、10、11项（共9/11）；余第1、5项，任务11
  步骤1/4与M1退出标准仍未完成。

## 2026-12-31 续：R43 重启恢复仓库与布局的自动化持久化闭环（无新截图）

- 新增默认测试`restart_persistence_test.go::TestRestartRestoresRepoAndLayoutFromSavedConfig`
  （未改生产代码）：真实`saveConfigAtomic`写临时config.json（dark/unified/
  sidebar300/history0.6/workcopy0.5/lastRepo+recent=临时根）→`loadConfigAt`
  重载→`newAppTestEnv`新app→`startupOpen`+fake openRepo hook恢复；断言reload
  notice none、配置字段保持、新app信号300/60/50/unified、repoPath==根、
  repoGen==1、recent=[根]、恢复后布局信号不变。补强M1退出标准“关闭重开
  恢复仓库与布局”的配置持久化→新app启动自动化闭环。
- 边界：临时路径非真实git仓库/fake openRepo；手动调用生产startupOpen，
  未构造view/watchStartup、不证自动启动入口；非真实关窗重开进程、无窗口
  Tester/像素、非真机CUA；不证整个真实流程/无卡顿/§6.2其余项。§6.2仍
  9/11（余1/5）；任务11步骤1/4与M1退出标准整体仍未完成。
- 验证：单跑PASS0.03s（包2.019s）、count10全PASS（包0.703s）、race PASS
  5.086s无WARNING、gofmt/diffcheck/vet exit0；log
  `%TEMP%\lithe-r43-evidence\restart-persistence-{count1,count10,race}.txt`。
- 完整测试本轮clean：15:53:12→16:09:08包耗时**956.375s exit0**，**646
  test pass/0 fail/6 skip/1 package pass**、无DATA RACE/R6016/panic
  （`%TEMP%\lithe-full-round43.json`，538,006B）；646含本轮新增测试PASS
  0.03s及上轮R6016失败的TestRebaseConflictAbortAndSkip本轮PASS（上轮不计
  pass），无测试丢失。此clean仅本轮结果，不抹去R40/R42此前未clean记录。

## 2026-12-31 R44 当时最终交付审计（无新截图；随后用户放宽条件，R45见下节）

- 干净HEAD `012efe3`；本轮未改代码/测试。最新CI run69三平台success、R43
  full 956.375s exit0/646 pass；R40/R42 R6016失败保留，不称本地full已稳定
  全绿。**§6.2 9/11，勾第2、3、4、6、7、8、9、10、11，未勾第1、5**：第3按
  自动化Tester合成10k全程续载至末行、>50ms==0；定向实测max4.27ms，但R42
  full并发时同测曾max24.7149ms/>8ms=1仍<50ms，>8ms=0仅定向计数未断言；旧
  真机4帧>8ms仍存。第1旧§6.19一次323.5ms>300、R41重测
  21/21>300（空13次327.649–1349.290/中位550.543；10k 8次321.392–1227.894/
  中位482.440；无同负载基线不归因）；第5 §6.22真机frame21/27仅选择反馈、
  frame22/28才出现“二进制文件不可预览 · 20.0 MB”，100ms粗采样+9.84MB/
  5.9%不能证明无内存飙升。§1滚动每帧≤8ms未过（旧§6.20真机约9200/10000、
  4帧>8ms max8.7）。task11步骤1 loadMeta535–739ms vs≤100、loadLog400
  300–685ms vs≤150未达；步骤4真机/截图未全完成（R43仅配置持久化级、
  手动startupOpen、未构造watchStartup，非真机关窗重开CUA）。任务11步骤
  1/4与M1退出标准整体仍未完成。

## 2026-12-31 续：R45 第5项按自动化 Tester 首帧+加载分配代理级勾选

- 按用户最新授权（放宽条件、允许第5项生产行为改动），改生产2文件+新默认
  测试`ui_diff_binary_first_frame_test.go`：gitdiff.go `isBinaryExtension`加
  `.bin`明显二进制扩展名；ui_diff.go `diffPaneFor`的ui.Loading fallback对
  `isBinaryExtension(req.Path)`先`diffMessage(theme,"二进制文件不可预览")`
  再return，否则原skeleton；无新增同步文件读/stat，异步完成仍显示准确大小/
  标题。loadWorktreeSide/loadObjectSide读取内容前按ext早返。
- 真选择切换首帧`TestDiffBinaryHintAppearsInFirstFrame`：真实临时repo写
  20MiB无NUL big.bin；ui.NewSignal(false)+ui.Show初始不挂diffPane，构造首帧
  与预检Frame无hint；selected.Set(true)后**无中间Frame、只一次tt.Frame()**即
  generic hint存在且20.0MB未出现；阻塞hook started→release→wait精确
  `二进制文件不可预览 · 20.0 MB`、无Old text。扩展名/分配代理
  `TestDiffBinary20MiBBinClassifiedByExtensionWithoutContentRead`：断言
  isBinaryExtension；20MiB全'x'无NUL（否则DiffTooLarge）真实loadFileDiff→
  DiffBinary/SizeNew20971520/SizeOld0/OldNew空；TotalAlloc count10 **10/10
  1600B**、断言<16KiB（强代理未进内容读取路径/无20MiB分配，非syscall零读/
  RSS）。
- 验证（修TestDiffViewKinds等待前）：4相关测试单跑PASS包28.915s（首帧2.50/分类2.49s）；新两测试count10
  全PASS包57.377s；含既有binary/diffview race PASS59.438s无WARNING；
  gofmt/diffcheck/vet exit0。**修前仅`binary-firstframe-count10.txt`留档（57.377s）；
  修前count1/race日志已被修后运行覆盖**（28.915/59.438为当时值）。修后最终
  日志：`binary-firstframe-count1.txt`（4相关单跑31.529s）、
  `binary-firstframe-fixedtest-count10.txt`（TestDiffViewKinds+新两测试count10
  55.460s）、`binary-firstframe-race.txt`（4相关race 41.948s）；第一次full
  因审核发现测试不足主动停止、无结论
  (log另存）。边界：仅已知binary ext（.bin及原png等）pending generic hint首帧；
  .dat等仍skeleton→内容探测后提示；.bin symlink/dir/missing短暂generic后异步
  纠正，不称全类型准确；改名非明显ext不保证。旧§6.22真机frame21/27仅选择
  反馈、22/28提示为旧build历史，未重跑当前真机、不称覆盖旧记录。旧R37
  100ms粗采样WS+9.84MB/5.9%不能证无飙升保留；按用户放宽，以加载分配代理
  为自动化证据，不称零RSS增长。
- §6.2现勾第2、3、4、5、6、7、8、9、10、11项（共**10/11**）；余第1项；任务11
  步骤1/4与M1退出整体仍未完成。
- 完整测试第1次最终full未clean：17:11:52→17:55:45 **2632.912s exit1**，仅
  321 pass/2 skip/2 fail（`%TEMP%\lithe-full-round45-final.json`，265,800B；新
  两测试尚未运行到）；两处R6016：`TestCommitRoundTripsMessageAndAmendKeepsAuthor`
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
