# M1 真机/人工验收状态

日期：2026-12-29。环境：Windows 11 amd64，会话未锁定，CUA capabilities 报告
`accessibility`、`screenRecording`、`systemInput` 可用。

## 已完成

- `go tool mygo build` 成功，产物为
  `build/windows-amd64/Lithe.exe`（约 16.5 MB）与安装器。
- 用 `tools/benchrepo` 创建了 30 提交、2 分支、5 个工作区改动、1 MiB
  二进制的临时验收仓库；也实跑了完整规模的生成器（10k 提交、300 分支、
  2k 工作区文件、20 MB 二进制，约 22.7 s）。
- 在真实 10k 仓库上测得了 `BenchmarkLoadMetaReal` 约 2.59 s/次和
  `BenchmarkLoadLog400Real` 约 725 ms/次；两项都高于 M1 预算，已如实写入
  `docs/performance.md` §6.4，不能标记性能达标。
- `docs/acceptance/m1/` 的六张截图来自 `ui.NewTester`，是视图验收图；历史
  截图使用经 `layoutGraph` 生成的行数据。

## 本轮未完成

- 通过 CUA 打开新建的 `Lithe.exe` 时，两次在写入
  `%USERPROFILE%\\.dsh\\profiles\\desktop\\cua-permissions.lock` 处超时，
  没有创建窗口，也没有向用户窗口发送输入。因权限桥未授予对新应用的访问，
  未用 shell 启动界面绕过。
- 因此下列真机检查仍未执行：实际窗口打开仓库与完整用户旅程、滚动帧统计、
  冷启动到首帧、空闲 CPU、20 MB 二进制打开、网络断开/取消表现、2k 文件/
  监听风暴、文件监听在不同平台的差异、亮/暗系统外观切换。
- `docs/performance.md` §6.2 的复选框继续保持未勾选；M1 roadmap 不从本
  计划自动勾选。`tools/benchrepo` 的 10k 仓库只证明生成器可运行，尚未
  成为一次真机性能记录。

待桌面访问恢复后，按 `docs/performance.md` §6.2 与计划任务 21/22 逐项执行，
将实测环境和数字写回 `docs/performance.md` 后再做最终交付门。

## 2026-12-30 任务 11 追加记录

- 在新建的真实 10k 仓库（10,000 提交、301 本地分支、2,000 文件、20 MiB
  二进制）复测：两轮 5x 的 `BenchmarkLoadMetaReal` 为 1.245–2.241 s/次，
  `BenchmarkLoadLog400Real` 为 300–685 ms/次，均高于 100 ms / 150 ms
  预算。旧 2.59 s / 725 ms 记录与本次原始输出均保留在
  `docs/performance.md` §6.5；仍不能标记性能达标。
- 新增 `docs/acceptance/parity/README.md` 及 10 张 `ui.NewTester`
  （1080×700）亮/暗视图图（欢迎、工作区、History、Search 结果、克隆
  对话框），由 `LITHE_WRITE_PARITY_SCREENSHOTS=1` 门控生成。它们不是
  真机截图，不覆盖或改写上面记录的真机失败事实；`docs/acceptance/m1/`
  原有六张图仍保留。
- 本轮未启动真实 GUI，也未做新的真机/CUA 尝试；上述权限桥阻塞后未执行的
  真机项目仍未完成，`docs/performance.md` §6.2 保持未勾选。

## 2026-12-30 稍后：CUA 权限恢复后的局部真机走查

- 重新调用 `cua.getCapabilities()` 报告 Windows、会话未锁定、
  accessibility/screenRecording/systemInput 可用；通过 CUA 在后台打开本次
  构建的 `build/windows-amd64/Lithe.exe`（约 18.4 MB，构建耗时 86 s），
  新建窗口成功（没有用 shell 启动或合成输入绕过）。
- 使用独立配置目录（`%APPDATA%\lithe` 在启动前不存在，本次自建）指向自建
  临时验收仓库 `lithe-cua-accept-20261230`；通过 window 级无障碍操作完成：
  文件状态加载并显示 1 已暂存 + 2 未暂存 → 选中 `app.txt` 出现真实 hunk/
  并排 diff → 勾选暂存（已暂存 1→2）→ 填写提交信息、提交按钮启用 → 点击
  提交出现“已提交”且暂存清空、untracked 保留；shell 核对生成
  `6647187 CUA acceptance: staged app and notes` → History 显示未提交行、
  新提交与 2 个变更文件详情/diff → Search 输入 `acceptance` 经 250 ms
  去抖命中 2 条并显示详情 → “分支”对话框真实创建并检出
  `feature/cua-smoke`（出现“已创建分支”提示，侧栏 feature 下出现该分支）。
  5 张真实窗口截图见 `docs/acceptance/parity/real-cua-*.png`；提交
  `6647187` 和工作区剩余 untracked 经 `git log/status` 核对一致。
- 上述 real-cua 截图是 `889fbd3` 构建时的原样记录：History 图当时因自绘
  坐标错误未显示泳道节点，Search 长作者 “Lithe CUA Acceptance” 在 34 px
  行高内换行截断。后续已修复两处（History 图按行 rect 偏移绘制；Search
  作者列 SingleLine + 回归测试）；本轮未再次打开真实 GUI，真实图未重拍，
  这两条当时缺陷保留在图中，不能把修复后的 tester 图当真实重拍。
- 本轮走查后关闭 Lithe 自建窗口并清理本次配置目录/临时仓库。**仍只完成
  局部**：多分支合并/冲突/继续、stash/tag/reset、hunk 丢弃的真机操作，以及
  §6.2 的滚动帧、冷启动首帧、空闲 CPU、20 MB 二进制、断网/取消、2k 文件/
  监听风暴、跨平台监听和启动时系统亮暗切换仍未验证；§6.2 保持未勾选，
  `docs/performance.md` §6.5 性能仍如实未达标。

## 2026-12-30 续：第二次 CUA 局部真机走查（ce0496b）

- 在干净 HEAD `ce0496b` 重新 `go tool mygo build` 成功（24.1 s），通过 CUA
  打开 `build/windows-amd64/Lithe.exe`（约 18.4 MB，窗口 1066×693），
  使用独立配置目录（启动前 `%APPDATA%\lithe` 不存在，本次自建）指向自建
  临时仓库 `lithe-cua-accept2-20261230`，基线提交 `6566c22`。本轮共留存
  12 张真实窗口图 `docs/acceptance/parity/real-cua2-*.png`；操作均由 window
  级无障碍动作完成，结果用 git CLI 交叉核对，没有把 tester 图当真实截图。
- **hunk 丢弃**：选中 `app.txt` 的 1 个 hunk（`line2`→`line2 changed`）→
  “丢弃此块”→“丢弃更改”确认（提示不可恢复）→出现“已丢弃此块”，变更
  计数 2→1、`app.txt` 离开列表。Shell `git status --short` 仅余
  `?? untracked.txt`；图 `real-cua2-hunk-discard-dialog.png`、
  `real-cua2-hunk-discard-done.png`。
- **Stash 创建/只读详情**：再次修改后等监听刷新，点“贮藏”，填消息
  `CUA real stash`、勾“所有”并确定；出现“已贮藏更改”，侧栏出现
  `stash@{0}  CUA real stash`，shell `git stash list` 确认
  `stash@{0}: On main: CUA real stash`。选中该项显示“贮藏 stash@{0}”、
  消息/时间/哈希、“只读差异：贮藏基线 → 贮藏提交”及只读 Old/New
  (line2→line2 stash me)；图 `real-cua2-stash-dialog.png`、
  `real-cua2-stash-created.png`、`real-cua2-stash-detail.png`。
- **附注标签**：工具栏“标签”，名称 `cua-v1`；默认附注模式下按钮禁用并
  提示需填信息，展开“高级选项”填 `CUA annotated tag message` 后启用，
  点击“添加标签”出现“已创建标签 cua-v1”。Shell `git tag -n9` 显示说明，
  `git cat-file -t cua-v1` 为 `tag`，对象指向 `6566c22`，tagger 为
  `Lithe CUA Acceptance <lithe-cua@example.invalid>`；图
  `real-cua2-tag-advanced-dialog.png`、`real-cua2-tag-created.png`。
- **rebase 冲突中止**：Shell 建 `conflict-branch` 提交 `9280c3c`、`main`
  提交 `602c1fe`、执行 `git rebase main` 后退出 1 且 `UU app.txt`。UI 出现
  “变基进行中：解决冲突并暂存后可以继续或中止本次操作。”，“继续”禁用并
  提示“请先解决并暂存冲突文件”，“中止”/“跳过”可用。点“中止”出现
  “已中止操作”，横幅消失；shell 核对仍在 `conflict-branch`、HEAD
  `9280c3c`、status 干净、无 `.git\rebase-merge`；图
  `real-cua2-rebase-conflict.png`、`real-cua2-rebase-aborted.png`。
- **rebase 冲突继续**：再次 `git rebase main` 冲突后，用 git CLI 把
  `app.txt` 写成 `line1 / resolved line / line3` 并 `git add app.txt`；
  刷新后“继续”启用。点“继续”出现“已继续操作”，刷新后横幅消失；shell
  核对 `conflict-branch` HEAD `6488206`、父提交 `602c1fe`、`app.txt` 含
  `resolved line`、status 干净、无 `.git\rebase-merge`。冲突文本由 git CLI
  解决并暂存，本轮验证的是 Lithe 的冲突识别、按钮禁用→启用及真实继续
  操作，不是内置冲突编辑器；图 `real-cua2-rebase-continue-ready.png`、
  `real-cua2-rebase-continued.png`、`real-cua2-rebase-continued-refreshed.png`。
- 这次补上了上一节“未完成”清单里的 hunk 丢弃、stash/tag、冲突中止/继续
  （rebase，不是 merge）。**仍只完成局部**：reset、Git merge 冲突、
  pull/push 冲突、Git Flow、远程写真机操作，以及 §6.2 的滚动帧、冷启动
  第一帧、空闲 CPU、20 MB 二进制、断网/取消、2k 文件/监听风暴、跨平台
  监听和启动时亮暗切换仍未验证；§6.2、任务 11 步骤 1/4 和 M1 退出标准
  保持未完成。走查结束已关闭窗口并清理自建配置和临时仓库。

## 2026-12-30 续：第三次 CUA 局部真机走查（重置所有与 merge 冲突）

- 在 `ad24f9b` 构建、随后错误文案修复构建及独立审核修正后的最终构建上，
  于自建临时仓库 `lithe-cua-accept3-20261230`（初始提交 `477ff4b` 等）用
  `go tool mygo build` 重建并打开真实 `Lithe.exe`（1066×693）。本轮共
  13 张真实窗口图 `docs/acceptance/parity/real-cua3-*.png`；结果用 git CLI
  核对，没有用 tester 图冒充。
- **重置所有**：工作区同时有未暂存 `app.txt`、已暂存 `notes.txt` 和未跟踪
  `keep-untracked.txt`（3 文件）。工具栏“丢弃”→“重置所有”标签显示说明：
  等同 hard reset 到 HEAD，未提交更改会丢失，未跟踪文件不清理。点“重置
  所有”→二次确认“确认重置所有”；未勾选“我了解所有未提交的更改和合并状态
  将丢失”时按钮禁用，勾选后启用，点击出现“已重置所有更改”。Shell 核对
  HEAD 仍 `344abc9`、`git status --short` 只剩 `?? keep-untracked.txt`，
  两个已跟踪文件内容回到 HEAD 且未跟踪文件保留。图
  `real-cua3-reset-all-tab.png`、`real-cua3-reset-confirm.png`、
  `real-cua3-reset-done.png`。
- **真实 merge 冲突**：git CLI 在 `merge-side` 建 `ba78315`（`side branch
  conflict`）、`main` 建 `a034c55`（`main conflict line`）。从工具栏
  “合并”打开提交选择对话框，选 `ba78315 · D merge side conflict` 并
  确定；真实 merge 产生 `UU app.txt` 与 `.git\MERGE_HEAD`。关闭对话框后
  横幅为“合并进行中：解决冲突并暂存后可以继续或中止本次操作。”，
  “继续”禁用并提示“请先解决并暂存冲突文件”，“中止”可用（merge 没有
  跳过）。git CLI 写入 `resolved merge line` 并暂存后，“继续”启用；点击
  出现“已继续操作”，刷新后横幅消失。Shell 核对新 HEAD `0f51135` 双父
  `a034c55 ba78315`，`MERGE_HEAD` 消失，status 只剩未跟踪文件；再把
  `main` 用 git CLI 重置回 `a034c55` 复测。相关图
  `real-cua3-merge-dialog.png`、`-selected.png`、`-conflict.png`、
  `-continue-ready.png`、`-continued.png`、`-done.png`。
- **真机发现的 bug 与修复**：第一次冲突时对话框内联错误只显示
  `git merge failed (exit 1)`，无可读冲突说明（图
  `real-cua3-merge-conflict-error-before-fix.png`）。根因是 Git 2.52
  把 merge 冲突说明写到 stdout，stderr 为空，执行器误归类为普通 `ErrGit`。
  修复后分类先用原始 stderr；仅当结果 `ErrGit`、操作属冲突类且 stdout 含
  明确 `CONFLICT (` / `Automatic merge failed; fix conflicts` 标记才升级
  `ErrConflict`，避免冲突文件名里的 tls/ssl/index.lock 等词误分类；stdout
  只并入脱敏诊断，与 stderr 共享 64 KiB 上限（截断提示计入、只在末尾一次）；
  新增对应单测和真实 merge 断言。重建后同一仓库显示“操作产生了未合并的
  冲突”（`real-cua3-merge-conflict-error-fixed.png`）。修复提交 `73faa6d`；
  独立审核提出两个阻断项并按意见修正、复核关闭；再重建在最小冲突仓库（main `041acbb` /
  merge-side `e636bac`）复验仍显示可读文案
  （`real-cua3-merge-conflict-error-fixed-final.png`）。取消后点“中止”
  出现“已中止操作”，shell 核对 `main` 回到 `041acbb`、无
  `MERGE_HEAD`、仅余未跟踪文件；图 `real-cua3-merge-aborted.png`。
- **仍未覆盖**：History 上下文菜单“重置到该提交…” Soft/Mixed/Hard 三模式
  未真机完成（CUA 右键只选中行，Shift+F10 未触发菜单，系统前台输入被
  Windows 拒绝且未绕过）；本轮只完成工具栏可到达的“重置所有”。merge
  冲突文本由 git CLI 解决/暂存后由 Lithe 按钮继续，不是内置冲突编辑器；
  pull/push 冲突、Git Flow、远程写，以及 §6.2 的滚动帧、冷启动首帧、
  空闲 CPU、20 MB 二进制、断网/取消、2k 文件/监听风暴、跨平台监听和启动
  亮暗切换仍未验证。§6.2、任务 11 步骤 1/4 和 M1 退出标准保持未完成。
  走查结束已关闭窗口并清理自建配置和临时仓库。

## 2026-12-30 续：重新尝试真机“重置到该提交…”（未完成，无新截图）

- 基于 `ef24d44` 重新 `go tool mygo build` 成功（47.6 s，`Lithe.exe`
  18.5 MB）；重新自建此前不存在的独立配置目录与三提交临时仓库
  `lithe-cua-reset14-20261230`（A `98845e8` / B `d785749` /
  C `e22aa97`）。通过 CUA 打开本轮自行启动的真实 Lithe 窗口后，History
  正常显示三个提交；用该列表行公开的 `SelectionItem.Select` 能把 B 真正
  选中（无障碍树为 focused、selected=true），详情及 `notes.txt` 的 diff
  同步出现。本次没有生成或留档新的 PNG 截图。
- 但仍无法通过允许的输入到达提交行右键菜单：窗口定向的元素右键与坐标
  右键都没有弹出菜单；`app.activate()` 派发后，`useSystemInput:true` 的
  右键请求得到 `SYSTEM_INPUT_APPROVAL_TIMED_OUT`（审批超时，未发送任何
  输入，之后未再请求）。选中 B 后 window 级 `Shift+F10` 未触发菜单，
  `Apps`/`ContextMenu` 键名不被 CUA 支持。全局“操作(A)”只有获取/拉取/
  推送，“更多”只有刷新/文件状态/History，均无重置入口。
- 因此“重置到该提交…”的 Soft/Mixed/Hard 三模式仍未真机验证，不能勾选
  对应项，§6.2 保持未勾选；上一节第三次走查已完成/未完成清单不变。
  尝试结束后停掉本轮自行启动的 Lithe 进程（标题栏关闭请求派发后窗口仍
  列出，故仅按本轮 PID 停止），并删除本轮创建的配置目录与临时仓库；
  同轮创建的 10k 基准仓库 round14 也已删除。

## 2026-12-30 续：第四次 CUA 局部真机走查（Push 拒绝、Pull 冲突、成功 Push）

- 在已推送 `70f7de8`（生产代码与 `e043264` 相同）上重新 `go tool mygo build`
  成功（33.2 s，`Lithe.exe` 18.5 MB），用本轮新建的独立配置目录与临时仓库
  `lithe-cua-conflict16-20261230` 通过 CUA 打开真实窗口（1066×693）；local
  `9e22901` 与远端 `origin/main` `b240ce2` 在同一文件同处改动，状态
  `[ahead 1, behind 1]`。新增 7 张真实窗口图 `real-cua4-*.png`；操作经
  工具栏按钮/无障碍 Invoke 完成，未用系统输入，结果用 git CLI 核对。
- **Push 非快进拒绝**：Push 对话框默认 origin/main，提交后弹窗“推送失败”+
  “推送被拒绝：远程有本地没有的提交”+“先拉取（Pull）再推送；需要覆盖时
  M2 提供强制推送（with-lease）”，详情含真实
  `! [rejected] main -> main (non-fast-forward)`；关闭弹窗后底层对话框仍
  有同一内联红字。取消后 CLI 核对本地/远端 HEAD 仍 `9e22901`/`b240ce2`，
  没有发生 push。
- **Pull 冲突**：默认 origin→main→main 的 Pull 提交后，对话框内联
  “操作产生了未合并的冲突”、toast “已产生冲突，请解决后提交或中止”；
  关闭后横幅“合并进行中…”、继续禁用并提示“请先解决并暂存冲突文件”、
  中止可用。CLI 核对 `MERGE_HEAD=b240ce2`、`UU shared.txt`、索引 stage 1/2/3
  与冲突标记。git CLI 写 `resolved pull line` 并暂存后“继续”启用，点击出现
  “已继续操作”；HEAD `a4cb852` 双父 `9e22901 b240ce2`、status `[ahead 2]`、
  未合并项 0。随后 UI Push 成功 toast “已推送 origin”，`git ls-remote origin`
  与远端 main 都到 `a4cb852`，本地 status 为干净的 `## main...origin/main`。
- **再次冲突中止**：临时仓库恢复 local/远端 ref 到 `9e22901`/`b240ce2` 并
  再次 Pull；冲突后关闭对话框点“中止”出现“已中止操作”，刷新后横幅消失；
  CLI 核对 HEAD 回到 `9e22901`、无 `MERGE_HEAD`、未合并项 0、`shared.txt`
  恢复 local 内容。冲突由 git CLI 解决/暂存、Lithe 按钮继续或中止，不是
  内置冲突编辑器。
- **仍缺**：History“重置到该提交…”三模式（CUA 右键/系统输入受限，未绕过）、
  Git Flow、强制推送 with-lease、远程分支/标签删除、远端管理写，以及 §6.2
  的滚动帧、冷启动首帧、空闲 CPU、20 MB 二进制、断网/取消、2k 文件/监听
  风暴、跨平台监听和启动亮暗切换。§6.2、任务 11 步骤 1/4 与 M1 退出标准
  仍未完成。走查结束已关闭窗口、确认无 Lithe 进程，并清理自建配置与仓库；
  本次 7 张图保留在 `docs/acceptance/parity/`。

## 2026-12-30 续：第五次 CUA 局部真机走查（Git Flow 全流程）

- 沿用上一轮基于 `70f7de8` 构建的 `Lithe.exe`（生产代码与 `51deb60` 相同），
  新建独立配置目录与临时仓库 `lithe-cua-gitflow17-20261230`（仅 master 与
  初始提交 `3a5753e`，无 remote）；通过 CUA 打开真实窗口 1066×693，新增
  7 张 `real-cua5-gitflow-*.png`。界面操作为窗口级无障碍操作
  （SelectionItem.Select/Value.SetValue/后台 click），未用系统输入；结果
  另用 git CLI 核对。
- **初始化**：Git Flow 对话框默认识别 master、develop 分支名与 feature/、release/、hotfix/ 前缀；
  版本标签前缀 `v` 经 setValue 生效。点击“初始化 Git Flow”后 UI 显示
  “Git Flow 已初始化”与摘要；CLI：HEAD=develop，master=develop=`3a5753e`，
  gitflow.branch.master/develop、三个前缀、gitflow.prefix.versiontag=v 均写入。
- **Feature**：选 Feature，后缀 `login`，预览基于 develop；开始出现“已创建
  Feature 分支”，CLI HEAD=`feature/login` 且同 `3a5753e`。git CLI 写
  feature.txt 提交 `05049d7` 后完成，出现“已完成 Feature 分支 feature/login”；
  刷新后无候选。CLI：develop `4137abf` 双父 `3a5753e 05049d7`，feature/login
  分支删除且提交是 develop 祖先。
- **Release**：后缀 `1.0`，从 master `3a5753e` 创建 release/1.0，git CLI 写
  release.txt 提交 `0289b10` 后完成，toast“已完成 Release 分支 release/1.0”；
  CLI：develop `56874ea`，master `e7ce7f5` 双父 `3a5753e 0289b10`，tag `v1.0`
  →`e7ce7f5`，release/1.0 已删，master/develop 均含 `0289b10`。
- **Hotfix**：后缀 `1.0.1`，从 master `e7ce7f5` 创建 hotfix/1.0.1，git CLI
  写 hotfix.txt 提交 `007eab6` 后完成，toast“已完成 Hotfix 分支
  hotfix/1.0.1”；CLI：develop `e8dd6c7`，master `aedd56e` 双父
  `e7ce7f5 007eab6`，tag `v1.0.1`→`aedd56e`，hotfix/1.0.1 已删，
  master/develop 均含 `007eab6`，status 0 项；刷新后侧栏显示 v1.0/v1.0.1。
  Release/Hotfix 的完成 toast 截图是刷新前即时画面（侧栏旧态），最终状态
  以刷新后的 `real-cua5-gitflow-final.png` 和 git CLI 为准。
- **边界**：feature.txt/release.txt/hotfix.txt 的提交由 git CLI 完成，Lithe
  负责初始化、起分支、合并与打标签，不是内置编辑器。Git Flow 三种分支流程
  本轮已覆盖；仍缺 History reset-to-commit 三模式、强制推送 with-lease、
  远程分支/标签删除、远端管理写及 §6.2 真机清单。§6.2、任务 11 步骤 1/4
  与 M1 退出标准仍未完成。结束已关闭窗口、确认无 Lithe 进程，并清理自建
  配置与临时仓库；仅保留 7 张截图与文档。

## 2026-12-30 续：第六次 CUA 局部真机走查（Force with-lease 与 stale 文案修复）

- 在 `70f7de8` 构建（当时生产代码与 `51deb60` 相同）上新建独立配置目录与
  临时仓库 `lithe-cua-forcepush18-20261230`（local `a0289f0` / origin/main
  `0adfd94` / 共同父 `a8af4c0`，`[ahead 1, behind 1]`）；新增 6 张
  `real-cua6-*.png`，窗口级无障碍 Toggle/Invoke/后台 click，无系统输入；结果
  用 git CLI 核对。
- **Force 二次确认与成功**：Push 默认 origin/main，勾选 Force 后显示“仅使用
  --force-with-lease、绝不使用裸 --force、仅当远端仍与上次已知值一致时覆盖
  且需二次确认”；点推送只弹“确认强制推送”，确认前 CLI 核对远端仍 `0adfd94`。
  确认后 toast“已推送 origin”，CLI 确认远端 main=`a0289f0`、origin/main 跟到
  `a0289f0`，原远端提交 `0adfd94` 不再是新 main 祖先（merge-base exit1）。
  成功截图来自修复前构建；后续只改错误文案并在重建后复验 stale 路径。
- **陈旧租约拒绝与 bug**：另一 clone 将远端推进到 `1c2f703` 而本地未 fetch
  （origin/main 仍 `a0289f0`，本地无该对象 `git cat-file -e` exit128）。再次
  Force 推送+二次确认，Git 以 `! [rejected] main -> main (stale info)` 拒绝，
  远端仍 `1c2f703`。但旧 UI 仍说“推送被拒绝：远程有本地没有的提交”/“先拉取
  （Pull）再推送；需要覆盖时 M2 提供强制推送（with-lease）”，与已用 with-lease
  的事实不符；`real-cua6-stale-error-before-fix.png` 留存旧画面。
- **修复复验**：`ui_text.go` 改普通 non-FF 指引并在 stderr 含 `stale info` 时
  给出“强制推送被拒绝：远端已更新，--force-with-lease 租约已过期”及“先获取
  （Fetch）或拉取（Pull）远端最新状态，确认要覆盖的提交后再重新强制推送”。
  ui_text_test 新增普通/stale 用例（红→绿），data-model 错误表同步。重建
  （34.8s，18.5MB）后同状态重试：弹窗和取消后的内联都显示新文案
  （`real-cua6-stale-error-fixed.png`、`real-cua6-stale-inline-fixed.png`），
  raw 仍含 `(stale info)`；CLI 确认远端仍 `1c2f703`、本地仍 `a0289f0`。
- **仍缺**：History reset-to-commit 三模式、远程分支/标签删除、远端管理写，以及
  §6.2 真机清单（滚动帧、冷启动、空闲 CPU、20 MB 二进制、断网、2k 文件/
  监听风暴、跨平台监听、启动亮暗）。Force with-lease 已覆盖；§6.2、任务 11
  步骤 1/4 与 M1 退出标准仍未完成。已关闭窗口、无 Lithe 进程，删除临时配置与
  仓库，仅保留 6 张截图与文档。

## 2026-12-30 续：第七次 CUA 局部真机走查（10k 仓库 20 MiB 二进制与 30s 空闲 CPU）

- 在已存在 `build/windows-amd64/Lithe.exe`（mtime 2026-12-30 13:32:44，
  19,346,944 B；`go version -m` 为 `vcs.revision=8326c4d`、
  `vcs.modified=true`）上，用启动
  前不存在的隔离 `%APPDATA%\lithe` 配置 `lastRepo` 自动恢复临时 10k 仓库
  `lithe-bench-10k-round19-perf`（`tools/benchrepo`：10,000 提交、300 本地
  分支、2,000 文件改动、20 MiB 未跟踪 `big.bin`）。新增 1 张真实窗口图
  `real-cua7-binary-20mb.png`（1334×867）；窗口级 CUA，无系统输入。构建早于
  96b9d65 提交，当时工作树已包含随后提交的 `ui_text.go` stale 文案修复
  （二进制含“租约已过期”），不是干净的 8326c4d 构建；`96b9d65..HEAD` 无
  生产差异，该 ui_text 改动不影响 Working Copy 二进制/空闲路径。
- Working Copy 显示 `未暂存文件 (2001 文件)`。第一次对 `big.bin` 的
  window-level click 后树显示选中 `changed/file 0000 中文.txt`（右 pane
  “未跟踪文件只能整文件暂存”），未出现二进制提示；重读后用 UIA
  `SelectionItem.Select` 选择 `big.bin`，该行 selected=true，右 pane 显示
  “二进制文件不可预览 · 20.0 MB”（`real-cua7-binary-20mb.png`）。该动作
  报告 foregroundChanged=true，之后未再发送 UI 交互；不能据此宣称 1 帧内
  出提示或内存无尖峰：只记录 WorkingSet 约 147.7→152.3 MB、
  PrivateMemorySize 约 165.9 MB。
- 选中后不交互，17:48:38–17:49:08 间隔 30.07 s，`Get-Process` CPU 总时
  28.40625→28.40625 s（delta 0、单核 0%）、`Responding=True`、WorkingSet
  152,272,896→152,260,608 B。该 30 s 窗口 CPU 采样为 0% 的局部证据；未单独
  验证“无持续重绘”，整项未勾选。
- **仍缺**：真机滚动帧、冷启动到首帧、2k 文件全选暂存期间滚动切换、断网/取消、
  监听风暴、跨平台监听、启动亮暗切换及 History reset-to-commit 三模式、远程
  分支/标签删除、远端管理写。§6.2、任务 11 步骤 1/4 与 M1 退出标准仍未完成。
  已停止自建 Lithe（无残留进程），清理临时 config 与仓库，仅留 1 张截图与文档。

## 2026-12-30 续：真实时钟 fsnotify 监听验收（Windows，非 CUA）

- 新增环境变量门控测试 `watchreal_test.go`（`LITHE_REAL_WATCH_TEST=1` 才运行；
  默认 `go test ./...` skip）。用真实临时仓库、生产 `startRepoWatcher`
  （真实 fsnotify）与 `newRefreshScheduler(realSchedulerClock{}, 3s, 15s)`；
  互斥量串行模拟主线程，refresh 回调后 20 ms `Complete` 模拟一次刷新完成，
  不运行真实 git/UI；断言新增 refresh 全为 `reasonWatch`。未改生产代码。
- Windows 本机：16 并发 writer 在 **1.0855 s** 内写完 1000 个新文件（5 次
  1.0855–1.3023 s），2000 次 fsnotify 回调，**1 次** watch refresh，距最后
  事件 **3.00052 s**（3.00030–3.00062 s）。每 500 ms 写同一文件共 61 次跨
  **30.0085 s**（4 次 30.0051–30.0085 s），122 次回调，**2 次** watch refresh，
  首刷新偏移 **15.003–15.006 s**、第二次 **30.026–30.506 s**；无 non-watch
  refresh，15 s maxWait 生效且 30 s 无风暴。
- 验证：默认 `go test -run '^TestRealWatch' -count=1 -timeout 60s` PASS
  1.117 s（skip）；真实模式正常与最终文件 `-race`（46.730 s）均 PASS、`go tool
  mygo vet .` exit0；加入后完整 `go test ./...` PASS 793.390 s、0 fail。
  单线程顺序写 1000 文件需 5.41 s，不满足 3 s 前置，因此 Burst 用 16 并发
  writer；这验证 3 s 窗口内真实 1000 文件风暴。
- **仍缺**：本机无 macOS 环境，macOS 未运行同脚本（Linux 补测见下节）；未测 refresh 完成后的
  真实 Git/UI 整条耗时、真机滚动帧、冷启动首帧、2k 文件暂存期间切换、
  断网/取消、启动亮暗，以及 History reset-to-commit 三模式、远程分支/
  标签删除、远端管理写。§6.2、任务 11 步骤 1/4 与 M1 退出标准仍未完成。

## 2026-12-30 续：Linux WSL2 真实 fsnotify 监听验收（非 CUA）

- 用 Windows Go 1.27.3 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o
  <temp> .` 交叉编译同一最终 `watchreal_test.go`，在 WSL2 Ubuntu-24.04
  （kernel 6.6.87.2-microsoft-standard-WSL2、git 2.43.0）以
  `LITHE_REAL_WATCH_TEST=1 <test-binary> -test.run '^TestRealWatch' -test.v`
  运行；未在 WSL 安装 Go/gcc/GTK，`CGO_ENABLED=0`（fsnotify 纯 Go）。
- Linux 结果：Burst 52.325 ms 写 1000 文件（2000 fsnotify callback、**1 次**
  watch refresh、末事件后 **3.000372 s**，PASS 3.69 s）；Continuous 61 次
  写跨 30.0015 s（96 callback、**2 次** refresh offsets
  **[15.001 s, 30.023 s]**，PASS 33.57 s）；exit0。Linux 回调数少于 Windows
  （96 vs 122），但 refresh 语义一致。
- **仍缺**：本机无 macOS 环境，macOS 未运行同脚本；未测 refresh 后真实 Git/UI 整条耗时、真机
  滚动帧、冷启动首帧、2k 文件暂存期间切换、断网/取消、启动亮暗，以及
  History reset-to-commit 三模式、远程分支/标签删除、远端管理写。§6.2、
  任务 11 步骤 1/4 与 M1 退出标准仍未完成。

## 2026-12-30 续：History 快速切换 5 次过期结果验收（自动测试，非 CUA）

- `ui_history_test.go` 新增 `TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`
  （未改生产代码）：6 条合成提交先加载首条，再对 b→c→d→e→f 连续
  `selectedCommit.Set` + `Frame` **5 次**。前 4 个 loadCommitDetail 钩子真实
  挂起并忽略 ctx 取消，确保旧请求仍在飞；选到 f 并显示详情/`ffffff.txt`
  后才放行旧成功结果。20 帧后仍只显示 f 的详情与文件（旧标题/旧文件未
  出现），selectedDetFile=`ffffff.txt`，之后 loadFileDiff 请求全为
  Hash=f、Path=ffffff.txt。
- 验证：普通 `go test -run '^TestHistoryRapidFiveSelectionShowsOnlyFinalDetail$' -count=10 .`
  PASS 3.479s；相关 history 测试 `-race` PASS 3.464s；`go tool mygo vet .`
  exit0。该条只验证 UI 过期结果保护，§6.2、任务 11 步骤 1/4 与 M1 退出
  标准仍未完整达成。首次加入该测试后的完整 `go test ./...` 644.872s exit1
  仅 `TestRebaseCherryPickRevertReset` 被 Windows R6016 污染（无 race），
  隔离 `-count=3` PASS 25.270s；重试完整 `go test ./...` PASS 616.249s、0 fail。

## 2026-12-30 续：2k 文件全选暂存期间交互验收与 Windows argv 上限修复（自动测试，非 CUA）

- 新增 env-gated `ui_workcopy_large_test.go`
  `TestLargeWorkcopyStageAllKeepsListInteractive`（仅
  `LITHE_LARGE_STAGE_TEST=1` 运行，默认 skip）：真实临时 repo 用 16 并发
  writer 写 2000 个未跟踪文件，真实 `loadMeta` 得 2000 条 `Changes`，
  `newWCFixture` 使用真实 `a.svc`。测试包装 `workcopyWrite` 但仍调用生产
  `a.runWrite`，先在调用真实 `Stage` 前用 gate 保持 busyCount=1；放行后
  等进入真实 `Stage` 并留 200 ms 让 git spawn，再在实际执行期间交互一次。
- 结果：点击“暂存所有”后 busyCount=1、按钮置灰；busy 中 `.Scroll` 3000 行
  见 `file-0108.txt` 入视口（rect Y=156.53；原 `file-0000.txt` 的
  Y=132.53 已滚出），用该行左侧坐标 `ClickAt` 选中
  `bulk/file-0108.txt`，`Focus("工作区文件")` + `KeyDown` 又移走选择；
  click 后、滚动后、选择后 busyCount 均 1。放行后 **204.4916 ms**（日志确认
  正在真实 Stage、busy=1）再做 KeyDown，选择从
  `bulk/file-0109.txt` → `bulk/file-0110.txt`（busy after=1）。最终无错误
  弹窗，`git diff --cached --name-only -z` 有 2000 个条目，
  `git diff --name-only -z` 为空。
- **真实 bug**：修复前首跑同一验收，点击暂存后弹窗“暂存失败”，正文开头
  `fork/exec D:\Install\Git\bin\git.exe: The filename or extension is too long.`；
  原 `git add -A -- <2000 paths>` 超过 Windows CreateProcess 的 32,767
  字符命令行上限。
- **修复**：`gitops.go` 新增 `pathspecStdin`；`Stage`/`Unstage`/`Discard`
  经 `cleanGitPaths` 后把 NUL 分隔路径从 stdin 传入
  `--pathspec-from-file=- --pathspec-file-nul`（Stage：
  `git add -A ...`；有 HEAD unstage：`git restore --staged ...`；无 HEAD：
  `git rm --cached -q ...`；Discard：`git restore --worktree ...`）。仍是
  一次 writeQueue 写操作、一次 git 进程，仍设 `GIT_LITERAL_PATHSPECS=1`；
  Git 2.30 的 add/restore/rm 文档均支持该选项。
- 验证：默认 Windows-only `gitops_large_test.go`
  `TestGitLargePathListsUsePathspecStdin` 在同一真实 2000 文件 repo 依次
  Stage→Unstage→Stage+commit→改 2000→Discard，普通 PASS 43.22 s（阶段
  Stage 18.49 s、Unstage 0.20 s、restage+commit 2.86 s、Discard 9.27 s）；
  与既有 5 个 Git 操作测试同跑 `-race` PASS 63.568 s、0 DATA RACE；WSL2
  Ubuntu-24.04（git 2.43.0）CGO=0 交叉编译测试空仓库 Stage/Unstage、
  Partial、特殊名（含真实 `:(top)literal.txt`）与 Discard 全 PASS exit0
  （Windows-only 大路径测试按设计 skip）；`go tool mygo vet .` exit0。
  最终验收单跑 PASS 27.29 s，`-count=2` PASS 34.54 s / 41.32 s（两次重复
  约 203.5 / 205.7 ms 时均确认真实 Stage 中 busy=1、选择 0109→0110）。
- 完整回归：最终版 `go test ./...` 首轮 658.887 s exit1 仅
  `TestSearchParseCommitPathIndexAndRealPaths` 的 commit hash 被 Windows
  R6016 污染（无 race），隔离 `-count=3` PASS 15.533 s；重试完整
  `go test ./...` PASS 641.699 s、0 fail（新 Windows-only 大路径回归
  PASS 44.31 s；env-gated 验收自动 skip）。独立审核无阻断。
- **边界**：上述均为 `ui.Tester` 无窗口视图测试；gate 期交互与放行 200 ms 后
  实际 Stage 中交互均已验证，但仍不是真机滚动帧/帧耗时，也不把 Stage 耗时
  当吞吐基准。§6.2 整张、任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- CI 备注：上一提交 run44（`c84c851`）Ubuntu（含 race）与 Windows success，
  macOS job `cancelled`，annotations 为 “The job was not acquired by Runner
  of type hosted even after multiple attempts” 与 macOS arm64 容量提示，
  不是测试失败。

## 2026-12-30 续：网络失败 Fetch/Pull/Push 快速返回与 UI 恢复验收（自动测试，非 CUA）

- 新增默认运行 `ui_network_failure_test.go`
  `TestRemoteNetworkFailureKeepsUiResponsive`（未改生产代码）：真实
  `newTestRepo`、`origin` URL 指向刚关闭的 `127.0.0.1` 临时端口
  `http://127.0.0.1:<port>/unreachable.git`，真实 remote-tracking ref 与
  branch 配置、真实 `loadMeta`、`dialogFixture` 的工具栏/对话框；只包装
  hook 回传 `ctx.Deadline()` 后调用原 hook，实际走真实 `gitService`/git。
  三子测试分别从真实对话框提交 Fetch/Pull/Push。
- Windows 结果：真实连接拒绝在 fetch **2.27–2.51 s**、pull
  **2.63–2.80 s**、push **2.41–2.51 s** 返回；断言 <30 s（远低于 120 s），
  且各 hook 的 deadline 距提交约 120 s（105–121 s）。错误弹窗标题
  `获取失败`/`拉取失败`/`推送失败`，Summary “网络连接失败，请检查网络与远程
  地址。”，Next “检查网络与远程地址”，Raw 含 URL 与 `fatal: unable to
  access ... Failed to connect ...` 并实际显示。
- 失败后 Esc 关闭错误 Modal，底层对话框仍有行内 Summary；点“取消”后
  断言 busy 全部清空（0/false/空 label/cancel nil）、工具栏“获取”可用、
  Cmd+2→History、Cmd+1→Working Copy 可切换。单跑 PASS 16.24 s；
  `-count=3` PASS 58.759 s；`-race` PASS 19.522 s、0 DATA RACE。WSL2
  Ubuntu-24.04 CGO=0 交叉测试 PASS 0.74 s（38.3/42.6/27.4 ms）；
  `go tool mygo vet .` exit0。
- **边界**：loopback 关闭端口制造真实 git 连接拒绝，不是物理断网，也没有
  等满 120 s；验证快速失败、deadline 设置和 UI 可继续操作，不宣称完整
  真机断网验收。§6.2 整张、任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- 完整 `go test ./...`：首轮 629.478 s exit1 仅
  `TestBranchCreateKeepsCurrentBranch` 被 Windows R6016 污染（无 race）；
  隔离 `-count=3` 首次第三次仍复现 R6016，15 s 后重试 PASS 11.829 s；
  重试完整 `go test ./...` PASS 637.355 s、0 fail（本轮网络验收整体
  PASS 17.23 s：fetch 5.78 / pull 5.79 / push 5.66 s）。独立审核无阻断。

## 2026-12-30 续：150ms 忙碌区阈值、网络取消与操作中视图切换验收（自动测试，非 CUA）

- 新增默认运行 `ui_busy_acceptance_test.go`
  `TestShellBusyAreaThresholdCancelAndViewSwitch`（未改生产代码）：
  `newShellFixture` + `ui.NewTester` 1080×700 + fake clock；生产
  `a.runWrite("fetch","获取中…",true,...)` 发起网络写，hook 等 `ctx.Done` 后
  再等 `allowCancelReturn` gate，确保稳定观察“正在取消…”。这是生产写入口
  的视图验收，不由真实对话框点击触发。
- 启动后 1 帧 `busyCount=1`、工具栏“获取”disabled；149 ms 前无
  `busyVisible`/“获取中…”/“取消”；150 ms（推进 1 ms）后显示“获取中…”且
  “取消”按钮存在可用。busy 中 Cmd+2→History（任务名/取消仍在）、Cmd+1→
  Working Copy，busyCount 仍 1。
- 点顶栏“取消”后 `busyCanceling=true`、label“正在取消…”可见；放行 gate 后
  busy=0、无 error dialog、notice“已取消”、busyVisible=false、文本消失。
  本地写 `runWrite("commit","提交中…",false,...)` 150 ms 后显示“提交中…”
  但无“取消”按钮，放行后清空。
- 验证：普通 PASS 0.05 s（包 1.163 s）；`-count=10` PASS 0.527 s；
  `-race` PASS 2.843 s、0 DATA RACE；WSL2 Ubuntu-24.04 CGO=0 PASS 0.24 s；
  `go tool mygo vet .` exit0。未真实对话框点击、是 UI Tester 无窗口视图
  测试；§6.2 整张、任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- 完整 `go test ./...`（Windows）连续 4 次都仅无关测试的 R6016 /
  0xe06d7363 子进程噪声（每次本轮新测试均 PASS 0.04–0.06 s，全无 DATA
  RACE），695.924/662.853/672.886/690.505 s exit1：①仅
  TestRebaseConflictAbortAndSkip，隔离 -count=3 PASS19.903s；②
  TestLoadDiffPatchUnsupportedRequests（git config 0xe06d7363）与
  TestGitFlowInitStartFinishRealGit（该次 full 输出仅 feature branch not
  created、未直接显示 R6016；隔离同测试单次 R6016），前者隔离3/3
  PASS、后者隔离多次其余单次PASS；③TestDiffBinaryAndMissing/
  large_text_on_both_sides（0xe06d7363）与TestStashKeepIndexReal（R6016），
  联合隔离 -count=3 PASS43.537s；④冷却120s后仅
  TestPushUniqueRemoteWithoutOrigin，隔离 -count=3 PASS19.043s。未取得
  clean Windows full；WSL 全 test binary 因缺 go（4 helper测试需 go build）
  无 clean 结果。此前同代码（未加本测试）全量 PASS637.355s；新测试隔离/
  race/WSL定向/4轮全量均 PASS；CI run47（`5d3181e`）三平台 completed
  success（Ubuntu 含 race）。独立审核无阻断。

## 2026-12-30 续：10k 提交 History 滚动续载与帧耗时验收（自动测试，非 CUA）

- 新增默认运行 `ui_history_large_test.go`
  `TestHistoryTenThousandRowsScrollLoadsNextPages`（未改生产代码）：
  `benchCommits(10000)` + `layoutGraph`，`newViewTestApp` loadHistory hook
  按 limit 返回前缀（HasMore limit<10000），真实 History 视图 Tester
  1280×760 先加载 400 行。
- 滚动到底触发 `logLimit` 400→800→1200，hook 收到 800/1200 两次续载请求；
  停滚后断言 `logLimit==1200`、无额外请求。首次加载稳定后**所有**
  `tt.Frame`/`tt.Scroll` 调用（18次，Scroll内部Frame整体包时）均计时；
  Stats.Frames 只增12（实际布局/绘制帧）。maxFrame 单跑 **2.0097ms**、
  count10 **0.621–2.387ms**、race **21.9155ms**、WSL **5.7045ms**，
  >50ms帧 **0次**（断言 slow==0）；Stats.Made 初始599→最终1441（重复
  594→1436，增842，断言<5000）。
- 验证：单跑 PASS0.05s（包1.127s）；`-count=10` PASS0.590s；`-race`
  PASS2.896s、0 DATA RACE；WSL2 Ubuntu CGO=0 PASS0.35s；`go tool mygo
  vet .` exit0。边界：合成10k数据，只滚到1200行/两次续载；shellTestMeta
  还带未提交更改行；非真实10k repo git loadLog；Tester墙钟帧。§6.2整张、
  任务11步骤1/4 与 M1 退出标准仍未完成。
- 完整 `go test ./...`：首轮 634.768s exit1 仅
  TestStashRealOperationsAndDetail（stash list 被 R6016 拼接）与
  TestGitFlowInitStartFinishRealGit（`develop was not created at master`，
  该次输出未直接含 R6016）；两项隔离 -count=3 全 PASS 78.853s
  （5.11/19.67/7.02/19.55/7.01/19.96s）。重试完整 PASS **684.284s**、
  0 fail、0 DATA RACE；本轮 History 测试在 full 中 PASS 0.07s。独立审核
  无阻断。

## 2026-12-30 续：启动浅/深主题渲染与窗口缩放 DiffView 重排验收（自动测试，非 CUA）

- 新增 `ui_resize_theme_test.go` 两项默认测试（未改生产代码）：
  `TestStartupLightAndDarkThemeRenderDifferently`：screenshotShellFixture
  light/dark，cfg.Theme 对得上，WORKSPACE rect 相同(X6 Y108 W248 H22.518)，
  全窗每8px采样比较RGBA有 **11880** 个采样格不同(断言>100)。
  `TestDiffViewReflowsOnWindowResizeWithoutRemount`：80行 old/new diff，
  resize 900×600→700×480 后 Old/New 文本区宽度都 **449.5→349.5**、内容
  保留、diff加载次数仍1、Remakes Remade=0、Stats.Made delta=0；缩回
  900×600 宽度回449.5、无Remade、无重新加载、文本保留，Made delta+12仅
  记录不硬断言。
- 验证：单跑 theme PASS0.05s / resize PASS0.01s（包1.207s）；`-count=10`
  PASS1.351s；`-race` PASS2.841s、0 DATA RACE；WSL2 Ubuntu CGO=0 PASS
  theme0.33s/resize0.05s；vet exit0。断言取 Resize 后再 Frame 的稳定帧，
  未测中间帧抖动；Tester无窗口resize、不是真机拖拽帧/DPI缩放或像素级
  抖动测量。CI 备注：run48（`31208a8`，10k History）
  Ubuntu/Windows success，macOS cancelled 为 hosted runner 未获取（容量），
  非测试失败。§6.2整张、任务11步骤1/4 与 M1 退出标准仍未完成。
- 完整 `go test ./...`：首轮 702.579s exit1 仅
  TestCheckoutBlockedByDirtyWorktree（R6016 拼进 commit hash，无 race），
  隔离 -count=3 PASS10.600s；重试完整 PASS **651.541s**、0 fail、0 DATA
  RACE（本轮 theme PASS0.07s、resize PASS0.01s）。独立审核无阻断。

## 2026-12-31 续：第八次 CUA 局部真机走查（远端管理写、未合并分支拒绝与强制删除、远端分支删除）

- 在干净 HEAD `7a89343` 重新 `go tool mygo build`（25.6s；`Lithe.exe`
  19,347,456 B，mtime 2026-12-31 00:04:32；`go version -m` 为
  `vcs.revision=7a893433…`、`vcs.modified=false`），通过 CUA 打开真实
  Windows 窗口（1334×867）。使用启动前不存在的隔离 `%APPDATA%\lithe`
  配置与自建仓库 `lithe-cua-remote28-20261231`；新增 5 张真实窗口截图
  `real-cua8-*.png`。界面操作均为窗口级无障碍 Invoke/SetValue/
  SelectionItem/Toggle，无系统输入；结果用 git CLI 交叉核对。
- 初始：`main` `8fd64f4`（含 `b.txt`），`feature/unmerged-cua` `f29dcc1`
  （只有该分支的 `a.txt` 改动），标签 `v-cua-28`；只配置 `origin` 指向自建
  裸库，`origin/main` 与 `origin/remote-del-cua` 指向 `8fd64f4`；另一个
  `backup.git` 裸库尚未配置为任何远端。
- **远端管理写**：工具栏“远端”对话框中列出 origin 与其真实 URL。输入
  名称 `backup` 和绝对路径 URL `C:\…\backup.git` 后“添加远端”由禁用变
  可点，Invoke 后列表同时显示 backup/local URL 与 origin，toast“已添加
  远端 backup”，表单清空且按钮再次禁用（空字段即时提示“请输入远端名称”
  仍显示，不是失败；初始空表单即显示该提示，disabled 由 UIA 状态确认，
  截图里主按钮仍为蓝色，不能凭颜色判断）。点“删除远端 backup”后 toast“已移除远端 backup”，
  列表只剩 origin，CLI `git remote -v` 只剩 origin fetch/push。截图
  `real-cua8-remote-added.png`、`real-cua8-remote-removed.png`；
  remote-added 截图时添加 toast 已消失，只看到成功后的列表与清空表单
  （toast 由当时树确认），remote-removed 截图包含 toast。
- **未合并分支拒绝与强制删除**：工具栏“分支”→“删除分支”，勾选
  `feature/unmerged-cua` 点“删除分支”被真实 git 拒绝，红字“分支
  feature/unmerged-cua 尚未合并到当前分支，勾选‘忽略合并状态强行删除’后
  再试”（`real-cua8-branch-unmerged-rejected.png`）；CLI show-ref 仍为
  `f29dcc1`。勾选“忽略合并状态强行删除”再点删除，toast“已删除分支
  feature/unmerged-cua”且对话框关闭（`real-cua8-branch-force-deleted.png`）；
  CLI branch 列表只剩 main，show-ref --verify 对 feature 失败 exit128，
  工作树干净；当前 main 的复选框一直禁用。
- **远端分支删除**：再次“分支”→“删除分支”，选 `origin/remote-del-cua`
  后删除，toast“已删除远端分支 origin/remote-del-cua”
  （`real-cua8-remote-branch-deleted.png`）；CLI 本地
  `refs/remotes/origin/remote-del-cua` 与裸库 `refs/heads/remote-del-cua`
  都已消失，裸库只剩 main。走的是真实 `git push --delete` 路径。
- **边界**：仅本地裸库路径，不含真实网络/凭据/远端服务；“标签”对话框有
  “删除标签”页签，但本轮未操作该流程；History“重置到该提交…”三模式、§6.2 的真机滚动
  帧、冷启动首帧、断网/取消、2k 文件滚动、监听风暴与启动亮暗等仍未完成。
  §6.2、任务 11 步骤 1/4 与 M1 退出标准仍未完成。结束已用窗口关闭动作
  关闭自建 Lithe、确认无 Lithe 进程，并删除自建配置与临时仓库/裸库，只留
  5 张截图与文档。
- **完整回归与审核**：`go test ./...` 前三次 exit1 均为 Windows 子进程
  噪声、无 DATA RACE：①692.491s 仅 TestLoadDiffPatchRejectsSpecialEntries
  （git hash-object exit 0xffffffff）与 TestUnstageWithHead（staged 被
  R6016 污染），联合隔离 -count=3 PASS 20.321s；②626.982s 仅
  TestStashRealOperationsAndDetail（R6016 污染 worktree 检查），隔离
  -count=3 PASS 21.136s；③645.226s TestDiffBinaryAndMissing/
  missing_and_expected_deletion（git rev-parse exit 3765269347=
  0xe06d7363）、TestPullFastForward 与 TestRemoteAddRemoveRealGit（后两项
  R6016 污染），三项联合隔离 -count=3 PASS 64.391s。第四次完整 PASS
  **625.281s**、0 fail、0 DATA RACE。独立审核逐图复核无阻断；建议的
  “初始空表单即显示提示、disabled 以 UIA 为准”已补入，初稿“标签删除无
  UI 入口”已自查纠正并复核。§6.2 仍未勾。

## 2026-12-31 续：第九次 CUA 局部真机走查（本地标签删除与从全部远端删除标签）

- 在干净 HEAD `adf5fb1` 重新 `go tool mygo build`（25.1s；`Lithe.exe`
  19,347,456 B，mtime 2026-12-31 01:08:00；`vcs.revision=adf5fb1…`、
  `vcs.modified=false`），CUA 打开真实 Windows 窗口 1334×867；使用启动前
  不存在的隔离 `%APPDATA%\lithe` 配置与自建仓库 `lithe-cua-tag29-20261231`
  （main `93a99bb`；轻量标签 `v-local-29`，附注标签 `v-shared-29=90581c1`；
  两个裸库 `origin`、`backup` 都只有 main 与 `v-shared-29`）。新增 4 张
  `real-cua9-tag-*.png`；界面为窗口级无障碍 Invoke/SelectionItem/Toggle/
  ExpandCollapse，无系统输入，git CLI 核对。
- **本地标签删除**：工具栏“标签”→“删除标签”页签，展开 ComboBox“需要移除
  的标签”，有默认空项、v-local-29、v-shared-29；未选时删除按钮 disabled 并
  显示“请选择要删除的标签”，复选框“从全部远端删除标签”未勾，说明“将依次
  从这些远端删除标签：backup、origin”。SelectionItem.Select v-local-29
  后按钮启用、复选框仍 false（`real-cua9-tag-local-ready.png`）；Invoke 后
  toast“已删除标签 v-local-29”，对话框关闭，侧栏只余 v-shared-29
  （`real-cua9-tag-local-deleted.png`）。CLI：本地 tag --list 仅
  v-shared-29，show-ref 无 v-local-29；两个裸库仍都有 v-shared-29 与
  main；未勾远端选项只删本地。
- **从全部远端删除共享标签**：重开“标签”→“删除标签”，下拉只有空项与
  v-shared-29。选中并勾“从全部远端删除标签”，说明仍为 backup、origin，
  删除按钮启用（`real-cua9-tag-shared-ready.png`）；Invoke 后 toast“已删除
  标签 v-shared-29”，侧栏“没有标签”、History 徽标无 v-shared-29
  （`real-cua9-tag-shared-deleted.png`）。CLI：本地 `git tag --list` 空，
  本地 show-ref 无任何 tag（仅 main、backup/main、origin/main）；origin.git
  与 backup.git 的 show-ref 都只剩 refs/heads/main；三处 for-each-ref
  refs/tags 均空。真实走了本地删除 + 两个远端 push --delete 删除标签。
- **边界**：远端仅为本地裸库路径，无真实网络/凭据/远端服务；只覆盖成功
  路径，未在真机验证远端删除失败内联错误/部分完成重试（已有测试）。
  History reset-to-commit 三模式仍未真机；§6.2 真机滚动帧、冷启动首帧、
  断网/取消、2k 文件滚动、监听风暴、启动亮暗等仍缺；§6.2、任务 11 步骤
  1/4 与 M1 退出标准仍未完成。结束已用窗口关闭动作关闭自建 Lithe，窗口
  列表为空、无 Lithe 进程，并删除自建配置与临时仓库/裸库，只留 4 张截图
  与文档；未改生产代码。
- **完整回归与审核**：`go test ./...` 首跑 PASS **702.342s**、0 fail、
  0 DATA RACE（无隔离重试）。独立只读审核 4 md + 4 PNG 无阻断，确认截图、
  源码文案、CLI 状态与九批计数一致。§6.2 仍未勾，任务 11 步骤 1/4 与 M1
  退出标准仍未完成。

## 2026-12-31 续：页签切换/页签内刷新 10k History 节点预算验收（自动测试，非 CUA）

- 补齐 §6.5 审核指出的“页签 Stats().Made 阈值未量化”子项。新增默认运行
  `ui_tabs_rebuild_test.go::TestRepoTabSwitchDoesNotBuildAllTenThousandHistoryRows`
  （未改生产代码）：`benchCommits(10000)` 产生两份带 alpha/beta Subject
  的 10k 提交并各自 `layoutGraph`，`tabTestApp` 的 A/B 两仓库页签；
  `loadHistory` 返回对应仓库前 `limit` 行（HasMore limit<10000）；两页签
  各自先显示 400 行，然后 `a.logLimit.Set(10000)` 等下一轮 loadN 文本
  真正显示（全部 10000 行、HasMore=false）并 settle 后才取数。
- 每次 load 把首行 Subject 写成 `commit 9999 alpha loadN` / `beta loadN`，
  测试等该文本真正显示后才取 `Stats().Made`。Tester1280×760：
  initialMade=637；`tt.Click("beta")` 加载（先400行再Set10000并等新loadN）
  后 deltaToB=627；`tt.Click("alpha")` 返回后 deltaBackA=426；A 页签内
  `refreshRev++` 后 deltaRefresh=143。断言全部 `<1200`（10000 的 12%，
  整表要 ≥10000 节点）。
- 验证：最终版单跑 PASS0.07s（包1.170s）；`-count=10` PASS0.622s（首次
  initial637、其余632；deltaToB627/deltaBackA426/deltaRefresh143 十次一致）；
  `-race` PASS3.064s、0 DATA RACE（initial637，三个增量627/426/143一致）；
  WSL2 Ubuntu CGO=0 PASS0.41s（initial637/deltaToB632/deltaBackA426/
  deltaRefresh143）；vet exit0、gofmt/diff-check 干净。边界：合成10k数据/
  假仓库路径、非真实git或墙钟帧；这是节点分配预算，不是耗时 SLA；两页签
  确实装入全部10000行，但列表只建可见虚拟化节点；切换仍重建可见虚拟化行，
  不是零分配；未滚动遍历全部行；§6.2整张、任务11步骤1/4与M1退出标准仍未完成。
- **完整回归与审核**：强化前 400 行初版 `go test ./...` 664.237s exit1 仅
  TestLoadMetaSortsRefsAndStashes（git rev-parse stash@{1} exit
  0xffffffff）与 TestGitFlowServiceFailuresDoNotPretendSuccess（R6016，无
  DATA RACE），隔离 -count=3 全 PASS52.765s。强化版首轮 636.932s exit1 仅
  TestBranchCreateKeepsCurrentBranch 与 TestDialogsDeleteBranchConfirmAndForce
  （R6016，无 RACE）；联合隔离首轮 27.311s（Dialogs 3/3 PASS、BranchCreate
  第3次仍R6016），等15s后 BranchCreate -count=3 PASS12.133s。强化版重试
  完整 PASS **656.979s**、0 fail、0 DATA RACE；本轮测试 full PASS0.14s。
  独立审核通过无阻断。CI备注：run51（25738a2，上一轮标签删除文档）
  Ubuntu（含race）/Windows success，macOS cancelled annotation 为 hosted
  runner未获取（容量），非测试失败。

## 2026-12-31 续：真实进程冷启动到首帧计时（自动测量，非 CUA 输入）

- 在干净 HEAD `ba805f9` 上 `go tool mygo build` 25.5s；`Lithe.exe`
  19,347,456 B，mtime 02:38:00，`vcs.revision=ba805f9…`、`vcs.modified=false`。
  环境 Windows 11 NT 10.0.26200 / i7-1360P / Go 1.27.3 / Git 2.52.0 /
  MyGo v1.0.0-beta.14。空仓库为新 `git init -b main` 无提交；10k 仓库由
  tools/benchrepo 生成（10000 提交、300 分支、2000 文件、20MiB，2.5s，
  HEAD c827e09）。两场景使用独立 `LITHE_CONFIG_DIR`，未读正常用户配置。
- 临时 Go GUI 探针（仓库外，不入库）直接 `exec.Command` 启动产物并设
  `MYGO_FRAME_STATS=all`；cmd.Start 前取起点，捕获 stderr 第一条
  `mygo: frame … took`（首帧呈现）并同时每 5ms FindWindowW(“Lithe”) 记录
  窗口创建；每次取到后结束该子进程。共 21 次（空13、10k8）全部有首帧
  日志、无 error，不是 Tester 合成帧。
- 结果（ms）：空13 进程→窗口 85.3–282.0 中位100.6，进程→首帧
  122.3–**323.5** 中位137.1，窗口→首帧33.2–55.7中位37.3；10k8 窗口
  83.0–94.9中位92.9，进程→首帧120.0–132.4中位128.5，窗口→首帧
  32.5–38.9中位36.6；MyGo frame1 自耗21次4.2–9.3均值5.7。10k 8/8 <300；
  空仓库12/13<300，唯一首个样本323.54ms超300（+23.5ms），其后12次
  122.3–234.8ms未复现；原因未确认且未剔除。空 vs 10k中位接近，不作优化结论。
- 边界：未清OS文件缓存（热文件缓存进程启动，不是完全冷盘）；
  MYGO_FRAME_STATS=all 帧内统计有开销；FindWindowW只记标题窗口存在，不等于
  可见像素/手感；窗口→首帧对应设计稿的窗口出现到首帧，进程→首帧对应
  300ms预算口径。因未清缓存且空仓库有1次超预算，§6.2冷启动项不勾，
  任务11步骤1/4与M1退出标准仍未完成。未改生产代码；测量用临时探针/
  基准仓库与隔离配置随后清理。

## 2026-12-31 续：再次尝试真机 History“重置到该提交…”（未完成，无新截图）

- 在干净 HEAD `ba805f9` 重新 `go tool mygo build`（25.5s）并新建临时仓库
  `lithe-cua-reset31-20261231`：提交 A `869f7cc`（app.txt=A）、B `8af12bc`
  （app.txt=B + b.txt）、C `672f59f`（app.txt=C + c.txt），当前 main=C。
  通过 CUA 打开真实窗口 1334×867；用 SelectionItem.Select 选中 `reset B`
  行（无障碍树 focused selected=true，详情与提交一致）。
- 此前尝试过的 Shift+F10 等不再重复；本轮新试两种 window 级右键路径：
  ① `mouseMove`（window-message）到该行中心 (527,301) 后
  `toggleMouse('right','down')` 按住 400ms 并在 up 前/后读树；
  ② CUA 坐标 `click(point,{mouseButton:'right',holdMs:2000})`，在其未返回
  时读树。两次树中都只有系统菜单 `MenuItem "系统"`，无 History 右键项
  （重置/复制/检出等），`context item count=0`。未用系统输入（审批不可用）。
- 因此仍无法到达“重置到该提交…”对话框，Soft/Mixed/Hard 三模式真机仍未
  验证；本轮无新截图，未改生产代码。随后窗口的 TitleBar “关闭” Invoke
  与 UIA `Window.Close` 均 dispatched=true 但 getWindows 仍列出，按此前
  做法仅停止本轮自建 Lithe PID 24656，删除临时仓库与配置；§6.2、任务11
  步骤1/4与M1退出标准仍未完成。
- **完整回归与审核**：本轮仅改文档（Go 代码同 `ba805f9`）。`go test ./...`
  连续5次 exit1、失败症状/集合不完全相同（②与④同为
  TestGitFlowInitStartFinishRealGit，但失败点不同），均无 DATA RACE：①658.709s
  TestHunkDeletedFile（git ls-files Access is denied）、
  TestMergeConflictContinueAndAbort（git rev-parse HEAD Access is denied）、
  TestLoadMetaDetached（branch 检查失败，日志无关键词），三项联合隔离
  -count=3 9/9 PASS42.555s；②673.436s 仅 TestGitFlowInitStartFinishRealGit
  （merge-base exit1、stderr error launching git:），隔离 -count=3
  PASS66.171s；③684.802s 仅 TestCherryPickConflictAbort（cherry-pick
  conflict state not detected），隔离 -count=3 PASS16.804s；④658.567s 仅
  TestGitFlowInitStartFinishRealGit（merge commit 列表含 R6016，同项已隔离
  3/3 PASS）；⑤676.886s 仅 TestRemoteAddRemoveRealGit（remote list 输出含
  R6016），隔离 -count=3 PASS10.935s。**本轮未取得 clean Windows full**，
  不写 PASS；同代码 ba805f9 已有 round30 clean full656.979s 与 CI run52
 三平台 success，提交文档后由新 CI 整轮验证。独立审核确认无阻断并同意该口径。

## 2026-12-31 续：第十次 CUA 局部真机走查——History 提交文本右键与“重置到该提交” Soft/Mixed/Hard

- **根因与修复**：在 HEAD `54358570ad477b8d24190bfa3e191355774f29e9`（已提交 Go 代码同
  `ba805f9`）上复核 CUA 右键时发现，`ui.List` 的 History 行菜单是系统菜单，
  此前无法从窗口树观察；临时把窗口全局改为 `PopoverMenus` 作诊断（后来撤销，
  未提交）后，右键提交主题文本弹出的是可选中文本自带的
  `Copy`（禁用）/`Select All` 菜单，而不是 History 行菜单。逐 y 扫描确认
  CUA 窗口 `click` 与截图所见位置存在偏移：截图 y=245/255 命中 reset B 行、
  y=265–285 命中 reset A 行、y≥295 命中 A 的文本菜单。**正式修复**：
  `ui_history.go` 把普通提交行的菜单由 `ContextMenu` 改为 `PopoverMenu`
  （窗口内绘制，主题/键盘/辅助技术可读取），并把行内 Subject、相对时间、
  作者、短哈希、未提交文件数及 decoration `ant.Tag` 全部设为 `Unselectable()`，
  使行菜单成为最内层菜单。修补前新增的回归测试
  `TestHistoryRightClickOnSubjectTextOpensRowMenu` 失败（右键主题文本无
  History 菜单），修复后通过；`ui_history_test.go` 中 History 菜单断言也从
  系统菜单 API 改为 drawn menu 的 `HasText`/`Click`/`AccessByRole`
  （`ui.RoleMenuItem`），并保留 busy 与过期状态下“点击后重新校验不执行”的
  覆盖。其它菜单未改，`docs/interactions.md` §5.3 补充该行为。
- **构建与场景**：修复后 `go tool mygo build` 成功（exit 0），`Lithe.exe`
  19,348,480 B、mtime 2026-12-31 04:34:35，`go version -m` 为
  `vcs.revision=54358570…`、`vcs.modified=true`（包含未提交修复；提交后由
  clean 构建/新 CI 复核）。CUA 打开真机窗口 1334×867，使用启动前不存在的
  隔离 `%APPDATA%\lithe` 配置与自建临时仓库 `lithe-cua-reset32-20261231`：
  A `8cbe31a`（`reset A`，app.txt=A）、B `061ccac`（`reset B`，app.txt=B 并
  新增 b.txt）、C `004e4f4`（`reset C`，app.txt=C 并新增 c.txt），初始
  `main=C` 且工作树干净。界面操作均为窗口级无障碍 Invoke/SelectionItem/
  Toggle，无系统输入；结果另用 git CLI 核对。
- **提交行菜单**：右键 reset B 行（含逐 y 扫描确认命中 B）选中 B 并打开
  完整 History 菜单（检出/创建分支/创建标签/合并/变基/拣选/回退/
  “重置到该提交…”/复制哈希/复制提交信息）；修复后在 reset A 的提交主题
  文本上右键也打开该 History 菜单，不再出现 Copy / Select All
  （`real-cua10-reset-menu.png`）。
- **Mixed**：对话框默认选中 Mixed（`real-cua10-reset-dialog-mixed.png`）；
  Invoke“重置”→ toast“已重置到 061ccac”、对话框关闭，History 顶部出现
  “未提交的更改 2 个文件”、main 行变成 `reset B`
  （`real-cua10-reset-mixed-done.png`）。CLI：HEAD `061ccac`；
  `git status --porcelain` 为 ` M app.txt`、`?? c.txt`；`git diff --cached`
  为空；app.txt 内容 `C`、c.txt 仍存在。即 HEAD/index 到 B、工作区保留 C 的改动。
- **Soft**：用 CLI `git reset --hard 004e4f4` 恢复到 C 并等监听自动刷新后，
  从 reset B 行菜单再次进入对话框，SelectionItem.Select `Soft`，说明变为
  “Soft：只移动当前分支的 HEAD，暂存区和工作区保持不变。”
  （`real-cua10-reset-dialog-soft.png`）；Invoke“重置”→ toast“已重置到
  061ccac”（`real-cua10-reset-soft-done.png`）。CLI：HEAD `061ccac`；
  `git status --porcelain` 为 `M  app.txt`、`A  c.txt`；
  `git diff --cached --stat` 为两文件 2 insertions/1 deletion；app.txt 仍为 `C`。
- **Hard**：CLI 恢复 C 并等刷新；从 reset B 行菜单进入对话框后选 `Hard`，
  说明为“Hard：移动 HEAD，重置暂存区和工作区；未提交的更改会丢失且无法恢复。”，
  显示警告“Hard 会丢弃未提交的更改，且无法恢复。”与未勾复选框“我了解 Hard
  会丢失未提交的更改”，此时“重置”按钮 disabled（由无障碍 UIA 状态确认；
  `real-cua10-reset-dialog-hard.png` 的颜色本身不能判断 disabled）；
  Toggle 勾选后复选框=true、按钮启用
  （`real-cua10-reset-hard-ack.png`）；Invoke“重置”→ toast“已重置到
  061ccac”，History 只余 main `reset B` 与 `reset A`
  （`real-cua10-reset-hard-done.png`）。CLI：HEAD `061ccac`、
  `git status --porcelain` 为空、app.txt 内容 `B`、c.txt 不存在、工作树仅
  `app.txt`/`b.txt`。
- **边界**：仓库/操作全在本机临时目录，无远端/网络；三轮都从干净 C 开始，
  Hard 只验证了警告与勾选门槛以及成功重置，未制造未提交更改去验证被丢弃的
  场景（已有测试覆盖），也未真机覆盖失败/取消路径。新 CUA 8 张
  `real-cua10-reset-*.png` 见 `docs/acceptance/parity/README.md`。走查后仅
  停止本轮自建 Lithe 进程并按路径核对，删除临时仓库与自建 `%APPDATA%\lithe`
  （无残留 Lithe 进程）；§6.2 整张、任务 11 步骤 1/4 与 M1 退出标准仍未完成。
- **完整回归与审核**：扩展断言后全量首跑 685.531s exit1，仅
  `TestDiffCacheUsedByLoader`（gitdiff_test.go:541 `git commit -qm seed`
  fork/exec git.exe Access is denied，无 DATA RACE）；隔离 `-count=3`
  PASS 11.123s（2.57/4.04/4.21）。重试完整 `go test -json -count=1
  -timeout 30m ./...` **PASS 729.680s、0 fail、无 DATA RACE**（扩展后的新
  回归测试在 full 中 PASS 0.08s）；`go test -race -run 'TestHistory'
  -count=1` PASS 4.868s 无 DATA RACE。独立只读审核确认无阻断；建议补强的
  左键/键盘选择断言、Hard UIA disabled 说明及代码版本措辞已处理并复核
  无新阻断。§6.2 整张仍未勾。
- **CI（run54–56）**：run54（`832ec3e` 修复+测试）Ubuntu（含 race）/Windows/
  macOS 三平台 success。run55（`924e9db` docs-only）Ubuntu/Windows success，
  macOS failed：`ui_search_test.go:789`
  `TestSearchCancelAllHistoryIsImmediateAndHidesStaleResult` 取消后
  executed.Text 已清空但只多等 1 帧，macOS 慢调度下仍见“正在搜索全部历史…”；
  同代码 run54 macOS 通过，属过紧等待。仅改 `ui_search_test.go`：用
  `waitTesterUntil` 等空指引或 stale 结果（不推进假时钟；stale 仍 fatal、
  text 清空断言保留）；`-count=50`、`GOMAXPROCS=1 -count=100`、全部
  `TestSearch*` PASS 37.045s；独立审核无阻断。`050e1c5` 直推 github.com:443
  多次超时，经 GitHub REST API 精确复现同 SHA 的 blob/tree/commit 并
  non-force 更新远端 ref（远端/本地 tracking 均为 050e1c5）；run56
  （`050e1c5`）Ubuntu（含 race）/Windows/macOS 三平台 success。§6.2 与
  M1 退出标准仍未完成。

## 2026-12-31 续：第十一次 CUA 局部真机走查——10k History 真机滚动续载帧统计

- 在干净 HEAD `ee5e9d25a3d107930916e7250c771293469f7b7c` 上 `go tool mygo build`
  exit0，`Lithe.exe` 19,348,480 B、mtime 2026-12-31 06:10:55、
  `vcs.revision=ee5e9d2…`、`vcs.modified=false`。`tools/benchrepo` 新建
  `%TEMP%\lithe-scroll33\bench-10k`（10000 commits/300 branches/2000 files/
  20 MiB，HEAD `c827e09`，2001 条待处理变化，最新主题 benchmark commit 9999）。
  用隔离 `LITHE_CONFIG_DIR=%TEMP%\lithe-scroll33\cfg` 与
  `MYGO_FRAME_STATS=1` 由 PowerShell 启动真实 Lithe、stderr 重定向日志，再以
  CUA `getApp` 附着 1334×867 真窗口；侧栏 UIA Invoke History 后，
  `app.activate()`（自有窗口起初被遮）并用窗口级滚轮滚动。
- 记 History 稳定后 stderr 偏移 1,410 B。先 1 次滚轮：可见 9999…9991→
  9991…9979。随后两段每步读树（以下为 **UIA 读树范围**，含被裁切行；截图
  实际可读：top 9999…9993、load1 9599…9592、load2 9199…9192）：第一段
  33 次（脚本墙钟 59 s，含 CUA 等待/读树）到 9602…9590，初次出现 `<9600`
  → 按 `ui_history.go` 初始 400 条、`NearEnd(50)`、限值 +400 源码推断第一次
  400 条续载（400→800）；第二段 34 次（63 s）到 9201…9189，初次出现
  `<9200` → 推断第二次续载（800→1200），此处距 1200 条理论底部约 8800
  还有 389 行，立即停止，未触发第 3 次。合计 **68 次真实滚轮**。等 2 s
  收尾后日志无追加。续载次数不是直接记录的 `logLimit`/加载次数。
- 滚动期间 stderr 从 1,410 B 到 3,328 B，新增 4 条 ≥8 ms 帧：frame 172
  **8.7 ms**（layout 0.7/present 1.2/other 6.8）、191 8.1 ms、206 8.4 ms、
  238 8.1 ms。最大 **8.7 ms**，**>20 ms 与 >50 ms 均为 0**，>8 ms 共 4 帧。
  `MYGO_FRAME_STATS=1` 记录 ≥8 ms 帧（阈值 8 ms；未记录者 <8 ms）。偏移
  1,410 B 前是初始化/History 稳定期日志（frame3 21.0 ms、frame38 37.7 ms、
  frame42 8.2 ms），不计入滚动窗口。捕获窗口的帧日志中无 >50 ms 帧（帧
  总耗时代理，未独立测主线程任务），不能外推到全量/其他平台/其他时段；
  本轮未达到 §1“滚动每帧 ≤8 ms”的更严目标，且是 Windows 单机单场景、
  未滚完全部 10,000 行、未系统测
  内存/GC/屏幕录像/独立主线程 profiler；帧统计有开销，脚本墙钟含 CUA 等待/
  读树不是 FPS/续载耗时 SLA。**§6.2 整张仍不勾选**（冷启动有 1 次超预算、
  loadMeta/loadLog400 时间预算未达等），任务 11 步骤 1/4 与 M1 退出标准仍未
  完成。新增 3 张 `real-cua11-scroll-{top,load1,load2}.png`。
- 清理：按路径核对后停止本轮自建 Lithe PID 6092；删除自建
  `%APPDATA%\lithe`（仅 MyGo `logs/crash.log` 0 B）；临时仓库/帧日志/分析
  JSON 已删除。未改生产代码。详见 `docs/performance.md` §6.20。
- **完整回归尝试（无 clean local full）**：本轮 Go/测试代码同 `ee5e9d2`，仅
  docs+3PNG；`CGO_ENABLED=1`。默认CGO的三次full：①`lithe-full-after-real-scroll-round33.json`
  368.210s package fail（无单测FAIL、无race；169 PASS；last RUN
  TestLoadMetaRefsKeepRealUpstreamTrack）→ Event1000@06:27:18 lithe.test.exe
  APPCRASH **0xc0000374** STATUS_HEAP_CORRUPTION ntdll.dll+0x112265、WER1001；
  dump 4292 36,445,208B；隔离-count3 PASS27.959s。②`...retry-round33.json`
  396.543s exit1：唯一test fail TestCheckoutRemoteUsesDWIM（R6016污染）；
  最后RUN TestLoadMetaCarriesInProgressOps，06:36:52再次同APPCRASH+WER、
  dump 20896 36,449,276B；隔离-count3 PASS7.767s。③`...retry2-round33.json`
  692.063s exit1：未再APPCRASH，唯一test fail TestLoadMetaSortsRefsAndStashes
  （gitrefs_test.go:223 rev-parse-short含R6016），无race；隔离-count3
  PASS19.343s。**结论：无 clean local full；两次 heap-corruption APPCRASH
  原因未确认（不称环境噪声/不归因LoadMeta bug），dump/WER保留；同代码CI run57
  三平台success仅为背景，不消除本地异常。** 详见 plan §9.28。
- dump 补记（R34）：临时 Python minidump 库（0.0.24）只读解析两份 dump，
  同为 0xc0000374、ExceptionAddress ntdll+0x112265、崩溃线程 RIP
  ntdll+0x160bc4，各 30 线程/57 模块，都含 13 个 LVUAAgent 的
  Vozokopot/MozartBreath* 模块（仅环境线索）；dump1 崩溃线程栈符号化为 Go
  runtime/ntdll（sigtrampgo/asmcgocall/windows.asmstdcall、调度/GC），未见
  application/test 代码符号。原因仍未确认，不称噪声/不归因 LoadMeta bug，
  dump/WER 保留，临时解析库/脚本已清理。详见 plan §9.29。
- **CGO=0 对照（第4次 full）**：`CGO_ENABLED=0 go test -json -count=1 -timeout
  30m ./...`（07:12:37→07:22:29）591.876s exit1；400 条 test pass 事件、0 条
  test fail、无 DATA RACE。`TestGitFlowDialogInitAndFlows` 运行中 Go runtime
  打印 `Exception 0xc0000005 0x0 0xffffffffffffffff 0x7ffdf01efe46`/PC同地址；
  traceback：runtime.cgocall→syscall.SyscallN→syscall.CreateProcess→
  os/exec.(*Cmd).Run→gitRunner.run(gitx.go:201)→gitRunner.read(gitx.go:309)→
  loadMeta.func5(gitrefs.go:283)（loadMeta 的 goroutine 6004 创建）。无新
  WER Event1000/1001、无新 dump（仍4292/20896）。隔离
  TestGitFlowDialogInitAndFlows -count=3（CGO=0）PASS33.645s
  （10.57/11.38/11.24）。结论：runtime.cgocall 是 Go1.27.3 Windows SyscallN
  （syscall_syscalln 无条件 cgocall(asmstdcallAddr)）的固定跳板，CGO=0 仍存在、
  不是启用 CGO 的证据；CGO=0 仍未 clean 且异常变为不同代码/位置的 0xc0000005
  （CreateProcess 路径），不是复现前两次 0xc0000374，不能确认同根因、也不能
  排除此前两次与 CGO 构建有关；原因仍未确认；不称噪声/不归因 LoadMeta bug、
  无 clean local full。日志在
  `%TEMP%\lithe-full-cgo0-round34.json` 与
  `lithe-gitflowdialog-isolated-cgo0-round34.txt`。详见 plan §9.30。
- **R35 聚焦压力与上游线索**：默认 CGO 下 `go test -count=10 -run
  '^(TestLoadMeta.*|TestGitFlowDialogInitAndFlows)$' -timeout 20m .`
  07:46:59→07:54:24 为 445.313s exit0、120 pass/0 test fail/无 race，无新
  WER/dump；即重复 10 次也未复现。查 Go 上游发现 #83418（Windows/amd64
  `syscall_syscalln` 未 `KeepAlive(args)`，GC 可在 asmstdcall 读参数前回收/
  复用数组，产生错误参数或 fault；1.27.3 本地源码确实没有此修复，修复
  89cd6eb 仅在 master，1.27/1.28 release 分支截至查询未见）。但第4次是
  syscall.CreateProcess 直接固定参数调用 SyscallN；本地 `go build
  -gcflags='syscall=-m=2'` 对 zsyscall_windows.go:545 输出 `argument does not
  escape`（参数在栈上），与 #83418 需堆数组（LazyProc.Call/Proc.Call）形态
  不匹配，不适用、不能作为候选，也不能解释两次 0xc0000374。备选 #81238
  （exception recovery 写栈下损坏 heap）仍 open；本机 avx2 支持、
  avx512f=0、amx-tile=0，触发条件不符，仅低权重备选。原因仍未确认、
  不改生产代码、无 clean full。详见 plan §9.31。

## 2026-12-31 续：真机空闲 30 秒（第36轮，§6.2 第2项首次勾选）

- 干净 HEAD `2df81ee` 上 `go tool mygo build` exit0（工具报告 26.5s，墙钟
  27.2s）；`Lithe.exe` 19,348,480 B、mtime 08:15:45、`vcs.revision=2df81ee…`、
  `vcs.modified=false`、Go1.27.3。Windows 11 amd64 / i7-1360P，真窗口进程，
  **非 CUA 输入**，无新增截图。
- 两套隔离 `LITHE_CONFIG_DIR`（`theme=light`）：①1 提交小仓库；②
  `tools/benchrepo` 4.8s 生成的 10k 提交/300 分支/2000 文件/20 MiB 仓库
  （`rev-list --count HEAD=10000`、分支 ref 301 含 main）。启动后两份 config
  的 `openRepos` 确认已打开对应仓库；窗口标题 `Lithe`、Responding=True。
- 方法：`Start-Process` 继承 `MYGO_FRAME_STATS=all`（记录每一帧），stderr
  重定向；小仓库启动后等 15s 检查（29 帧止于 08:16:24，至基线静置约33s），
  10k 检测连续 6.13s 无新字节后再等5s（26 帧止于 08:18:31）；随后 Stopwatch
  30.5s 内只读 CPU 时间、WorkingSet、Responding、stderr
  字节/帧数。小仓库 **30.5197s，CPU 0.640625→0.640625s（0%），帧 29→29，
  13,827→13,827 B，WS 104,935,424→104,873,984，Responding true**；10k
  **30.5094s，CPU 0.625→0.625s（0%），帧 26→26，12,353→12,353 B，WS
  103,727,104→103,731,200，Responding true**。同一运行 CPU=0 且无新帧。
  **§6.2 第2项勾选（见 docs/performance.md §6.21），其余10项仍未勾。**
- 边界：Windows 11 单机、light、两个场景、静置 30s 无交互；不外推其他
  主题/平台/动画/所有状态；CPU 用 Get-Process TotalProcessorTime 差值，
  `MYGO_FRAME_STATS=all` 有统计开销；其 15.625 ms 粒度下 delta 0 表示
  30.5s 内 <15.625 ms（单核 <0.052%），支持采样 0%、非数学绝对零。清理：
  确认 openRepos 后优雅关闭自建
  PID 37772/35976，删除临时 repo/repo10k 与 cfg/cfg10k，保留
  `%TEMP%\lithe-idle-round36\idle-sample*.json` 与 stderr 日志；无 Lithe
  进程。启动仍在 `%APPDATA%\lithe` 新建 window-state.json（170 B）与空
  logs/crash.log（无 config.json；启动前不存在）→ 已按路径删除该自建目录。
  正常用户 config.json 未读写。任务 11 步骤 1/4 与 M1 退出标准仍未完成，
  未改生产代码。

## 2026-12-31 续：第37轮 — 20 MiB 二进制局部真机与第8/9项测试级勾选

- 干净 HEAD `2d43283` 重建：`go tool mygo build` exit0（22.6s），`Lithe.exe`
  19,348,480 B、mtime 08:52:54、`vcs.revision=2d43283…`、`vcs.modified=false`。
  `tools/benchrepo` 5.1s 生成隔离仓库 10000 提交/301 refs/2000 文件/
  20 MiB `big.bin`（20,971,520 B）；隔离 `LITHE_CONFIG_DIR` light，
  `MYGO_FRAME_STATS=all`。真窗口主标题 `Lithe`；UIA 树确认选中 big.bin 后
  右 pane 为“二进制文件不可预览 · 20.0 MB”（新截图
  `docs/acceptance/parity/real-cua12-binary-20mb-round37.png`，1066×693）。
- **第5项仍不勾**：CUA `SelectionItem.Select`（背景，`foregroundChanged:false`）
  后，从干净重置非二进制再选：frame27 为4.1ms（0 shaped/0 text layouts，仅
  选择反馈）→frame28 1.6ms（8 shaped/1 text layout，提示文案）→frame29
  0.7ms；首次选择同样 frame21 无 shaped、frame22 才 shaped。提示不在点击
  后首绘制帧，不能写“1 帧内给出提示”（§1 的“选择响应≤1帧”不能代替该具体
  项）。约100ms内存序列（实际间隔105–227ms/中位111ms）：选择前 WS
  167.03MB；选择后在 +1.635s 首次达到峰值平台176.88MB（持续约至+2.2s；
  +9.84MB/5.9%）、private 181.62→192.46MB；+16.1s 回落 WS171.64MB。
  不是20MB量级增长，但采样粗、UIA读树可能分配，**不能宣布“无内存飙升”**；
  §6.2 第5项保持 `[ ]`（§6.22）。
- **第9项按自动化测试级勾选**：`TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`
  6提交做满 a→b→c→d→e→f 的5次切换，前四个旧请求真实挂起且忽略ctx，f显示
  后放行旧成功结果再20帧：最终标题/文件仍在、旧内容全不出现，之后 diff
  请求与 selectedDetFile 只对 f。本轮 `-count=10` PASS 2.605s、`-race`
  PASS 2.908s。范围：ui.NewTester 状态驱动，非真机/非实际点击；测试不直接
  断言最终差异文本本身（断言最终 diff request/选中状态），明示边界。
- **第8项按 scheduler+app 自动化测试级勾选**：`watch_test.go` 给
  `TestRefreshSchedulerSwitchDropsOldGeneration` 补 Switch(2) 后的旧
  `p.s.Event(1)` 断言（立即 pending==0；新gen Complete(2) 后旧 Event 仍不
  刷新），并新增 `TestAppOldWatcherChangeAfterRepoSwitchDoesNotRefresh`
  覆盖 repoGen 已变、scheduler 尚未切代时旧 onChange 被 app guard 丢弃
  （30s假时钟后 refreshRev不变、无计时器）。两条 `-count=10` PASS0.312s，
  `-race` PASS2.545s，gofmt、`go tool mygo vet .` exit0。仅测试代码变更，
  无生产代码改动；非真机/非真实时钟。**R37 当时 §6.2 勾第2、8、9项，其余8项
  未勾；R38 见下节。**
- 清理：优雅关闭自建 PID 31624（CloseMainWindow成功）→无 Lithe进程；删除
  临时 repo/cfg；本轮启动自建 `%APPDATA%\lithe`（window-state.json170B、
  空logs/crash.log、无config.json）已按路径删除。保留
  `%TEMP%\lithe-binary-round37` 的 stderr.log、mem-series.csv、
  action-epoch-ms.txt、测试日志。任务11步骤1/4与M1退出标准仍未完成。

## 2026-12-31 续：第38轮 — 按明确级别补勾 §6.2 第4/6/7项

- HEAD `d9140e8`，本轮只重跑/记录，**未改测试或生产代码**。三项均非真机/
  非实际鼠标键盘输入：第4项自动化UI级（真实repo+真实Stage）、第6项
  loopback真实连接失败级、第7项真实fsnotify+真实时钟watcher级。
- **#4**：`LITHE_LARGE_STAGE_TEST=1` 下
  `TestLargeWorkcopyStageAllKeepsListInteractive` PASS **24.47s**（包24.858s；
  log `%TEMP%\lithe-r38-evidence\large-stage-r38.txt`）。2000未跟踪文件、
  真实loadMeta；点击“暂存所有”后 busy=1/disabled，gate中滚动3000行/
  ClickAt选择/KeyDown移选 busy 仍1；release后 **202.8745ms** 真实Stage
  执行中 KeyDown 0109→0110（busy after=1），最终2000 staged。边界：
  ui.NewTester无窗口、非真机滚动帧；env-gated默认full skip。
- **#6**：默认 `TestRemoteNetworkFailureKeepsUiResponsive` PASS **17.39s**
  （包17.754s；fetch 2.4007991s、pull 2.7659757s、push 2.3984332s；log
  `%TEMP%\lithe-r38-evidence\network-failure-r38.txt`）。真实git连关闭
  127.0.0.1端口，弹窗错误详情、busy清理、可切History/Working Copy按§6.14
  断言。边界：loopback连接失败、非物理断网/黑洞、不等满120s，不能称真机断网。
- **#7**：`LITHE_REAL_WATCH_TEST=1` 下 `TestRealWatch` 两测试：burst PASS7.46s
  （16 writers 1000文件1.6659786s→2000callbacks、1 refresh、最后事件后
  3.0005904s）；continuous PASS34.98s（61×500ms写30.00279s→122callbacks、
  2 refresh、offsets15.003s/30.023s）；包42.832s；log
  `%TEMP%\lithe-r38-evidence\real-watch-r38.txt`。真实fsnotify+real clock，
  3s/15s=config默认；onRefresh后20ms模拟Complete。边界：没有refresh后真实
  git/UI耗时、无macOS（Win+WSL2前轮已跑）；env-gated（full skip）。
- **仍[ ]**：第1（一次323.5ms>300）、第3（4帧>8ms且未滚到底）、第5（20MiB
  提示在第二绘制帧）、第10（§6.15缺真实点击后首帧/ busy中滚动/显式无阻塞
  dialog）、第11（未量化逐帧无布局抖动）。**R38 当时 §6.2 勾第2、4、6、7、
  8、9项（2真机限定；4/6/7/8/9自动化或真实时钟级），其余5项未勾；任务11
  步骤1/4与M1退出标准仍未完成；R39见下节。**

## 2026-12-31 续：第39轮 — 扩强 busy 交互断言，第10项按自动化测试级组合证据勾选

- HEAD `3c771bd`；**只改测试 `ui_busy_acceptance_test.go`（+48/−1），未改
  生产代码**。第10项取 reviewer 同意的组合路线：§6.13 的真实写控件点击/
  真实 Stage 交互 + 本轮 §6.15 的阈值/取消/视图切换与显式无阻塞 dialog、
  滚动、继续输入断言。全部为 `ui.NewTester` 自动化测试级，非真机/非真实
  鼠标键盘；不是单个真实对话框点击的端到端测试。
- **本轮扩强 §6.15** `TestShellBusyAreaThresholdCancelAndViewSwitch`：fixture
  追加80条未暂存（共82条changes）并等 `file-0000.txt`。在150ms busy可见后
  新增断言：`a.errorDialogOpen==false`、`tt.AccessByRole(ui.RoleDialog,"")`
  不存在（无阻塞dialog/overlay）；`Find("file-0000.txt")` 处
  `Scroll(...,0,3000)`→旧首行消失或Y上移，并在窗口内找到后续
  `file-00xx.txt` 新行、滚动后 busyCount 仍1；`Focus("提交信息")`→
  `Type("draft")`→`commitMessage=="draft"`。原1帧busy/disabled、149/150ms
  阈值、任务名/取消、Cmd+2/1切视图、取消→ctx.Done→“正在取消…”→放行后
  busyCount=0/无error dialog/“已取消”、本地写无取消均保留。
- **复用 §6.13**：真实2000文件repo+真实loadMeta，`Click("暂存所有")` 后
  busy=1/disabled；gate中scroll3000行/ClickAt选行/KeyDown移选；release后
  202.8745ms真实Stage执行中KeyDown 0109→0110（busy after=1），最终2000
  staged（env-gated、无窗口Tester、非帧耗时）。
- **验证**：单跑 **PASS0.05s**（包1.138s）；`-count=10` **PASS0.544s**；
  `-race` **PASS2.783s**、0 DATA RACE；gofmt、`git diff --check`、
  `go tool mygo vet .` exit0。log `%TEMP%\lithe-r39-evidence\`
  的 busy-expanded-count10.txt / busy-expanded-race.txt。
- **完整测试两次均未 clean（首次）**：10:02:46→10:13:18 **631.297s exit1**，643 test
  pass、1 test fail、6 skip、无DATA RACE（`%TEMP%\lithe-full-round39.json`，
  528,942B）。唯一失败 `TestGitFlowInitStartFinishRealGit`：
  `ui_gitflow_test.go:109: release branch still exists: "runtime error
  R6016\r\n- not enough space for thread data"`（15.94s）；本轮busy测试
  在该full中PASS0.06s。该失败测试与本次仅测试改动无关，形态同历史未归因
  Windows R6016；隔离单跑 **PASS17.42s**（包17.808s），隔离 `-count=3`
  **PASS16.61/15.18/14.92s**（包47.026s）。**首次full不能称clean，也不
  宣称R6016根因已解。** log `...\gitflow-isolated-r39.txt`、
  `...\gitflow-isolated-count3-r39.txt`。
- **第二次 full 重试仍未 clean**：10:14:59→10:26:41 **702.408s exit1**，643
  pass/1 fail/6 skip、无DATA RACE（`%TEMP%\lithe-full-round39-retry.json`，
  528,821B）。唯一失败 `TestLoadHistoryScopesAndRealGitFilter`：
  `history_parity_test.go:117: git [branch remote-seed]: exit status
  0xffffffff`（2.95s，无R6016关键字；同历史Windows子进程异常形态）；本轮
  busy测试在full中PASS0.09s。隔离单跑 **PASS18.30s**（包18.933s），隔离
  `-count=3` **PASS23.31/20.67/16.31s**（包60.906s），log
  `...\historyscope-isolated-r39.txt`、`...\historyscope-isolated-count3-r39.txt`。
  **两次full均未clean，不称为环境噪声，不宣称历史异常根因已解。**
- **R39当时状态**：§6.2 勾第2、4、6、7、8、9、10项（共7/11）；余第1、3、5、
  11项（第11当时仍无逐帧布局抖动证据）；任务11步骤1/4与M1退出标准仍未
  完成；R40见下节。

## 2026-12-31 续：第40轮 — 逐级 Resize 帧级重排/主题稳态帧，第11项按自动化 Tester 帧级勾选

- 基于 HEAD `f0df407`；**只改测试 `ui_resize_theme_test.go`（+200行），未改
  生产代码、无新截图**。第11项按自动化 Tester 帧级（有限离散尺寸的稳定
  帧）勾选；不是真机拖拽/DPI/启动加载逐帧。
- **新增 `TestDiffViewReflowsAcrossIntermediateSizesWithoutJitter`**：真实
  diff fixture（80行old/new），900×600起每次 `Resize` 后显式 `Frame` 读
  Old/New `RoleTextField` 完整bounds。**`Tester.Resize` 内部已画一帧，测得
  每尺寸第二个稳定帧**；20次Resize/21采样。每态断言W/H>0、窗内±0.5、
  Old/New二维投影重叠≤0.5、`AccessAll()`无负W/H、Value保留、calls不变、
  Remade=0；只查负宽高，不逐控件互查重叠/越界。
- **宽扫(h600)**：900→860→820→780→740→700→740→780→820→860→900；W严格
  449.5→429.5→409.5→389.5→369.5→349.5再回449.5，Y292.00195/H307.99805
  ±0.5恒定，恢复偏差≤0.5。**高扫(w700)**：600→570→540→510→480→
  510→540→570→600；H严格307.99805→277.99805→247.99805→217.99805→
  187.99805再回307.99805；W349.5±0.5、X0/350.5、Y292.00195±0.5恒定。
  最终900×600 W449.5/H307.99805复原，calls不变、Remade=0、文本未丢。
- **主题**：原light/dark cfg、同WORKSPACE矩形、11880格像素不同仍断言；各
  就绪后连续12次 `Frame()` 的 `Find("WORKSPACE")` 四字段完全相同。仅一个
  锚点，不是启动加载逐帧或全控件。
- **验证（最终加固版）**：单跑 PASS1.985s（theme0.17/new0.05/old0.03；包
  1.985s）、`-count=10` PASS1.841s（30条PASS）、`-race` PASS3.610s/无
  WARNING；gofmt、`git diff --check`、`go tool mygo vet .` exit0。log
  `%TEMP%\lithe-r40-evidence\theme-resize-{count1,count10,race}.txt`
  （7,324/72,268/96B）。
- **最终版后的首次full未clean**：13:41:09→13:56:28 **919.231s exit1**，
  **644 test pass/1 fail/6 skip**、无DATA RACE（`%TEMP%\lithe-full-round40-final.json`，
  536,706B）。唯一失败 `TestRemoteAddRemoveRealGit`：`ui_remote_test.go:74:
  remote list after remove = "runtime error R6016\r\n- not enough space for
  thread data"`（3.90s）；三项theme/resize在full中PASS0.07/0.02/0.05s。
  隔离单跑 **PASS5.57s**（包6.192s），隔离 `-count=3` **PASS4.09/5.17/5.39s**
  （包15.140s）；log `...\remote-add-remove-isolated-r40.txt`、
  `...-count3-r40.txt`。**full未clean；不称为环境噪声，不宣称R6016根因已解。**
- **第二次完整重试仍未clean**：13:57:29→14:18:35 **1265.753s exit1**，仍
  **644 test pass/1 fail/6 skip**、无DATA RACE（`%TEMP%\lithe-full-round40-retry.json`，
  536,708B）。唯一失败 `TestRebaseCherryPickRevertReset`：`parity_ops_test.go:481:
  cherry-picked file = "feature\n\r\nruntime error R6016\r\n- not enough
  space for thread data"`（11.16s）；三项theme/resize在full中PASS0.09/0.03/0.07s。
  隔离单跑 **PASS12.75s**（包13.289s），隔离 `-count=3`
  **PASS16.09/17.07/15.24s**（包48.782s），log `...\rebase-cherry-isolated-r40.txt`、
  `...-count3-r40.txt`。**两次明确完整运行均未clean；不称为环境噪声，不宣称
  R6016根因已解。**
- **另一次更早运行无结论**：最终版full在11:13的 `TestStashRealOperationsAndDetail`
  处被会话中断（238,809B，进程不存在、JSON无最终pass/fail事件）；另存
  `...\full-round40-interrupted.json`，不计PASS/FAIL。上方明确exit1的
  `lithe-full-round40-final.json` 才是完整结果。
- **范围**：无窗口Tester；仅DiffView Old/New几何+非负尺寸、宽扫不称X锚定、
  高扫断言X/Y、主题单锚点；不能称全窗口无抖动、首帧无抖动、真实拖拽逐帧、
  DPI或像素级。
- **R40当时状态**：§6.2 勾第2、4、6、7、8、9、10、11项（共8/11）；余第1、3、
  5项；任务11步骤1/4与M1退出标准仍未完成；R41见下节。

## 2026-12-31 续：第41轮 — 冷启动同方法复测 21/21 >300ms，第1项仍不勾

- 本轮**未改生产/测试代码**；干净`go tool mygo build` exit0，`Lithe.exe`
  19,348,480B mtime14:36:38、`vcs.revision=32019d2…`、`vcs.modified=false`。
  自旧基线`ba805f9`唯一生产差异是`ui_history.go`的PopoverMenu/Unselectable；
  无同负载基线，不归因回归。
- 仓库外临时Go探针（仅标准库、未入库）以`MYGO_FRAME_STATS=all`+隔离
  `LITHE_CONFIG_DIR`（light、lastRepo指向场景、openRepos空）启动真实exe；
  `cmd.Start()`前取起点，首条含`mygo: frame`且` took `的stderr日志即首帧，
  随后Kill+Wait；新进程/间隔500ms。
- **正式结果**：空仓库13次进程→首帧**327.649–1349.290ms/中位550.543**、
  首帧自耗6.8–98.9/中位15.5、**13/13>300ms**；10k仓库8次
  **321.392–1227.894ms/中位482.440**、自耗8.7–95.1/中位16.75、**8/8>300ms**。
  21/21 `config_changed=false`（openRepos0、lastRepo保留）；无Lithe残留。
- **无效冒烟**：外部另一DSH项目`go test ./...`/`go tool mygo vet`/`go vet`在
  14:38–14:40并发占CPU（不是本会话进程，未擅止）；4次(2532.127/523.837/
  627.852/870.679ms)+3次(369.632/546.102/618.133ms)作废。14:43:15–31连续
  15s无go.exe后正式13+8次于14:43:32→14:43:56完成，后检查无go.exe。评审
  另见14:43:56.996外部DSH `go test aly/client/aly-client/client -run
  TestSpeedCompareTmp -count=1 -v`，晚于formal-10k.csv mtime14:43:56.367/
  stdout14:43:56.369约0.63s（子进程14:44:01），未覆盖/不影响21样本；
  不称采样后持续无go。同§6.19未清OS缓存、热文件缓存非完全冷盘。其它
  后台应用无法隔离、非硬实时，无同负载历史基线；不能证明≤300ms也不能归因
  回归。第1项按字面保持`[ ]`，旧§6.19 323.5ms离群保留。
- **清理/证据**：本轮首次启动创建`%APPDATA%\lithe`（仅空logs/crash.log，
  14:38:00；R40末路径不存在），记录后按路径删除；临时仓库/cfg/probe清理后
  保留`%TEMP%\lithe-startup-r41\`的formal-empty.csv、formal-10k.csv、
  formal-{empty,10k}.stdout.txt、formal-sampling-observations.txt、探针源
  probe-main.go（无效冒烟CSV亦留档）。
- **R41当时状态**：§6.2为8/11（余第1、3、5项），任务11步骤1/4与M1退出标准
  仍未完成；第1不勾、步骤1无进展；R42见下节。

## 2026-12-31 续：第42轮 — 合成10k全程续载至末行，第3项按自动化 Tester 帧级勾选

- 本轮只改测试`ui_history_large_test.go`（+39/−1），未改生产代码、无新截图。
  扩展默认`TestHistoryTenThousandRowsScrollLoadsNextPages`：从旧的400→800→
  1200为止，继续逐页到10000并滚到真正末行`commit 0`可见；按自动化Tester
  帧级（合成10k commit行，全程续载至末行）勾第3项。
- 路径：benchCommits(10000)+layoutGraph，`ui.NewTester`1280×760；仅
  loadHistory hook换成立即返回对应前缀、`HasMore=limit<10000`的合成模型；
  走真实生产History虚拟列表/滚动/EndReached→限额+400/异步结果落UI路径。
  初始400稳定后，之后每次tt.Scroll/tt.Frame墙钟（含Scroll内部Frame及每个
  waitTimedLoad等待/结算帧）都计入累计record/slow。want=1600..10000每+400，
  校验channel limit==want；最终logLimit=10000、末行可见、无额外load。
- **硬断言/实测**：slow>50==0（累计全段）、logLimit==10000、末行可见、无
  额外load。单跑PASS0.13s（包1.152s）：measuredFrames202/statsDelta148/
  max4.2704ms/>8ms0/>50ms0/madeDelta10503；`-count=10`全PASS（包1.904s），
  各轮max3.1915–7.1615ms、每轮>8ms0/>50ms0（madeDelta首轮10503其余10508）；
  `-race`PASS4.077s无WARNING；gofmt/diffcheck/vet exit0。log
  `%TEMP%\lithe-r42-evidence\history-bottom-{count1,count10,race}.txt`。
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
- **边界**：合成benchCommits+layoutGraph、fake即时loadHistory；不测真实git/
  log耗时、真实滚轮、窗口/平台、GC/内存。Stats.Made约10503/10508非内存
  预算不作内存结论；>8ms=0仅定向运行计数未断言（full并发时见>8ms=1/max24.7149ms），不能说测试保证≤8ms或真有≤8ms
  SLA。§1“滚动每帧≤8ms”硬目标仍未过：旧§6.20真机68滚轮只到约9200/10000、
  4帧>8ms(max8.7)、>50ms0、未到真底部，原样保留；本自动化定向运行到末行>8ms0是
  另一范围补证，不覆盖旧真机结果/不宣称真机全量≤8ms。
- **状态**：§6.2勾第2、3、4、6、7、8、9、10、11项（共9/11）；余第1、5项；
  任务11步骤1/4与M1退出标准仍未完成。

## 2026-12-31 续：第43轮 — 重启恢复仓库与布局的自动化持久化闭环

- 新增默认测试`restart_persistence_test.go::TestRestartRestoresRepoAndLayoutFromSavedConfig`
  （未改生产代码）：用真实`saveConfigAtomic`写临时`config.json`（theme dark、
  diffLayout unified、SidebarWidth300、HistorySplit0.6、WorkcopySplit0.5、
  LastRepo/RecentRepos=临时根）→`loadConfigAt`真实重载→`newAppTestEnv`新app
  →`startupOpen`+fake openRepo hook恢复仓库。断言reload notice none、配置字段
  保持；新app布局信号300/60/50/unified；q.waitFor后repoPath==根、repoGen==1、
  recentRepos==[根]；恢复后布局信号仍300/60/50/unified。补强M1退出条款
  “关闭重开恢复仓库与布局”的**配置持久化→新app启动**自动化闭环（原由
  TestStartupRestoreSuccess与TestSplitUnits/TestSplitPersistence分散覆盖）。
- **边界**：临时路径非真实git仓库（fake openRepo返回fakeRepo）；手动调用
  生产startupOpen，未构造view/watchStartup、不证自动启动入口；没有真实
  关窗/重开进程、无UI.Tester窗口/像素、非真机CUA。只证配置读写与启动恢复
  接线/布局信号，不证整个真实流程、无卡顿或§6.2其余项。
- **验证**：单跑PASS0.03s（包2.019s）；count10全PASS（包0.703s）；race
  PASS5.086s无WARNING；gofmt/diffcheck/vet exit0。log
  `%TEMP%\lithe-r43-evidence\restart-persistence-{count1,count10,race}.txt`。
- **完整测试本轮clean**：15:53:12→16:09:08 包耗时**956.375s exit0**，
  **646 test pass/0 fail/6 skip/1 package pass**、无DATA RACE/R6016/panic
  （`%TEMP%\lithe-full-round43.json`，538,006B）。646含本轮新增测试PASS
  0.03s及上轮R6016失败的TestRebaseConflictAbortAndSkip本轮PASS（上轮不计
  pass），无测试丢失。此clean仅本轮结果，不抹去R40/R42此前未clean记录。
- **状态**：§6.2仍9/11（余1/5）；任务11步骤1/4与M1退出标准整体仍未完成。

## 2026-12-31 R44 当时最终交付审计（随后用户放宽条件，R45见下节）

本轮未改代码/测试；在干净 HEAD `012efe3` 汇总最终未达项，**M1 目标未完成**。
最新 CI run69（`012efe3`）三平台 success（Ubuntu含race、macOS、Windows），
前轮 R43 full 956.375s exit0/646 pass/0 fail；但历史 R40/R42 等本地 full 的
R6016 未归因失败保留，不据此称本地 full 已稳定全绿。

- **§6.2 9/11**：已勾第2（真机Windows/light空闲30s）、第3（自动化Tester
  合成10k全程续载至末行，>50ms==0；定向实测max4.27ms、R42 full并发时同测曾
  max24.7149ms/>8ms=1仍<50ms（>8ms=0仅定向计数未断言），旧真机4帧>8ms仍存）、
  第4（自动化UI、真实repo+Stage）、第6（loopback真实连接失败）、第7（真实
  fsnotify+时钟watcher）、第8/9（自动化测试级）、第10（自动化Tester组合
  证据）、第11（自动化Tester帧级）。**未勾第1、5**。
- **第1冷启动**：§6.19旧测一次空仓库323.5ms>300（13次空仓库12次达标）；
  R41干净当前构建重测空仓库13次327.649–1349.290ms/中位550.543、10k 8次
  321.392–1227.894ms/中位482.440（21/21>300；无同负载基线，不归因代码
  回归）。预算≤300ms未达成。
- **第5 20MB二进制**：§6.22真机首次选`big.bin` frame21/27仅选择反馈、
  frame22/28才出现“二进制文件不可预览 · 20.0 MB”；100ms粗采样WS峰
  +9,840,688B/5.9%不能证明“无内存飙升”。§6.2字面1帧内提示未达。
- **其他硬指标/余项**：§1“滚动每帧≤8ms”仍未过（旧§6.20真机到约9200/10000、
  4帧>8ms max8.7）；task11步骤1的10k `loadMeta` 535–739ms vs≤100ms、
  `loadLog400` 300–685ms vs≤150ms仍未达；task11步骤4真机/截图未全完成
  （R43仅配置持久化→新app的自动化级，不是真机关窗重开 CUA；手动startupOpen，
  未构造watchStartup）。**任务11步骤1/4与M1退出标准整体仍未完成**。
- **后续工作时建议**：先优化冷启动/二进制首帧提示（不能UI线程阻塞读内容，
  且需可信内存测量）；再推进10k loadMeta/loadLog预算；补齐真机关窗重开与
  其余退出条款；本地full的R6016须先获得可控复现/根因或明确环境界定后再
  宣称整包全绿。此前证据、边界和未归因失败均保留。

## 2026-12-31 续：第45轮 — 第5项按自动化 Tester 首帧+加载分配代理级勾选

- 按用户最新授权（放宽条件、允许为第5项做生产行为改动），生产改动2文件+新
  默认测试`ui_diff_binary_first_frame_test.go`。`gitdiff.go::isBinaryExtension`
  加`.bin`明显二进制扩展名；`ui_diff.go::diffPaneFor`的ui.Loading fallback
  对`isBinaryExtension(req.Path)`先`diffMessage(theme,"二进制文件不可预览")`
  再return，否则原skeleton；不新增同步文件读/stat，异步完成仍显示准确大小/
  标题。loadWorktreeSide/loadObjectSide在读取内容前按ext早返。
- **真选择首帧** `TestDiffBinaryHintAppearsInFirstFrame`：真实临时repo写20MiB
  无NUL big.bin；`ui.NewSignal(false)`+`ui.Show`初始不挂diffPane；构造首帧与
  预检Frame无hint；`selected.Set(true)`后**无中间Frame，只一次tt.Frame()**即
  断言generic hint存在且20.0MB未出现；阻塞loadFileDiff started→release→wait
  `二进制文件不可预览 · 20.0 MB`、无Old text。若fallback晚一帧或仍skeleton
  会失败。
- **扩展名/分配代理** `TestDiffBinary20MiBBinClassifiedByExtensionWithoutContentRead`：
  断言isBinaryExtension("big.bin")；20MiB全'x'无NUL（内容探测会读2MiB成
  DiffTooLarge）真实loadFileDiff→DiffBinary/SizeNew20971520/SizeOld0/OldNew空；
  TotalAlloc count10 **10/10=1600B**、断言<16KiB。强代理“未进入内容读取
  路径/不产生20MiB分配”；非syscall零读或RSS测量。
- **验证（修TestDiffViewKinds等待前）**：4相关测试单跑PASS包28.915s（新首帧2.50s/分类2.49s）；新两测试
  count10全PASS包57.377s；含既有binary/diffview的race PASS59.438s无WARNING；
  gofmt/diffcheck/vet exit0。**修前仅`binary-firstframe-count10.txt`留档（57.377s）；
  修前count1/race日志已被修后运行覆盖**（28.915/59.438为当时值）。修后最终
  日志：`binary-firstframe-count1.txt`（4相关单跑31.529s）、
  `binary-firstframe-fixedtest-count10.txt`（TestDiffViewKinds+新两测试count10
  55.460s）、`binary-firstframe-race.txt`（4相关race 41.948s）；第一次full
  在审核发现测试不足后主动停止、无结论
  (log另存`full-round45-stopped-before-strengthening.json`)。
- **边界**：仅已知binary扩展名（含.bin及原png等）pending generic hint首帧；
  .dat等未知扩展仍skeleton→内容探测后提示，不是所有二进制首帧提示；.bin若
  symlink/dir/missing短暂generic后异步纠正Special/Missing，不称全类型准确；
  改名旧binary/新非明显ext不保证。旧§6.22真机frame21/27仅选择反馈、22/28
  才提示是**旧build历史**，本轮未重跑当前构建真机、不称覆盖旧记录。旧R37
  100ms粗采样WS+9.84MB/5.9%不能证“无内存飙升”保留；按用户放宽，以加载分配
  代理作自动化证据，不称零RSS增长。任务11步骤1/4与M1退出整体仍未完成。
- **状态**：§6.2勾第2、3、4、5、6、7、8、9、10、11项（共**10/11**）；余第1。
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

## 2027-01-02 发布进度与差异块重试布局阻断（自动测试与诊断，不是真机验收；已由下方 R132 修复，本节保留当时记录）

- 正式 `main` 在 `28543c1a08fb5098baebce3334b1f6412f8a9244`（与 `origin/main` 相同）；本地草稿 `m1-everyday-mvp` 仍为 `6421b8e09f70eecf85ec9461393955aaf05e79b1`，未合并、未推送。下列诊断仅在隔离副本中进行，主树不包含生产或测试修复。
- 已交付并进入正式 `main`：`0a20a36` 包含打开仓库/作者身份等待反馈与相关测试就绪修正的内容（对应 `46900b4`、`c93a1a2`；[R114 记录](../../superpowers/plans/2027-01-02-r114-wait-feedback.md)），真实 CI [run 53250793858](https://github.com/lishuangquan1987/lithe/actions/runs/53250793858) 三平台成功；`b778667` 包含 Git Flow 后台刷新等待提示（`8c9a1e8`）与过期刷新保护（`f7754ac`），本地全量 418.593s 通过，真实 CI [run 53254283248](https://github.com/lishuangquan1987/lithe/actions/runs/53254283248) 仅 Windows 成功，Ubuntu/macOS 失败在测试就绪等待；`28543c1` 修正 shell/仓库页签测试仅在内容可见后断言，本地全量 417.335s 通过、独立审核通过。这些仅限于所述等待反馈与测试就绪范围，不代表 SourceTree parity 全部完成、真机验收通过或性能达标。
- 截至本次文档更新前的实际 CI（2027-01-02 再次经 GitHub API 核对）：`28543c1` 的 [run 53268777392](https://github.com/lishuangquan1987/lithe/actions/runs/53268777392) 为 completed/failure；Windows、macOS 成功，Ubuntu 在 `go test ./...` 的 `TestHunkPatchErrorRetries`（`ui_diff_test.go:580`）失败：`ui: no element labeled "重试" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is outside the window`。因此 `main` 的 CI 不能记为全绿。
- 该失败可在未改生产代码与测试的隔离副本重复（例如 R128 `r128-pristine-now.json` 2395 pass / 5 fail；R129 `r129-exact-original.json` 1796 pass / 4 fail；R130 使用独立宿主事件循环时原测试仍 744 pass / 6 fail）。R130 表明把测试回调实际投递后仍会复现，故不能把“测试队列未投递”当作已证实根因。
- 已拒绝的捷径均仍有真实失败，不应再作为修复：只重试补丁 4194 pass / 6 fail（R129 `r129-patch-only-stress-data.txt`）；仅改变差异挂载键 2543 pass / 7 fail（`r129-comparable-key.txt`）；公开窗口尺寸复位 2542 pass / 8 fail（`r129-comparable-nudge.txt`）；此前的额外帧、计时器与重排操作也不是可靠修复。
- R131 本轮在临时 vendor 副本增加只读布局状态诊断（不修改依赖缓存、不提交、不发布）。在捕获的失败帧中，右侧差异面板节点自身仍为 581.88×509.33 DIP 且已布局，但其差异内容子树（`diffLoaded`、正文与错误面板等）为未布局（`laid=false`、矩形 0×0），所以“重试”等控件没有尺寸。事件追踪显示待处理布局标记停留在差异面板及其祖先链的中段，根节点没有布局脏标记，随后帧的 `layout()` 未进入该子树（R131 本轮副本 2395 pass / 5 fail，5 次失败均带失败帧转储，`r131-trace-perrun.txt`）。这证明失败状态至少涉及布局状态传播/更新问题，但是否为应用用法、MyGo 布局实现缺陷或二者的组合仍需最小复现确认；当前不改依赖，也不向上游提交未验证 Issue。
- 后续需要分别建立“布局脏标记遗留”与“原测试就绪谓词”的可控最小复现，确认原因后按 TDD、独立审核、完整本地测试与真实 CI 闭环处理；不要用重挂载、强制尺寸或延时掩盖。本文件记录的 §6.2 真机清单与 M1 退出标准仍未完成，`docs/performance.md` 的性能预算仍未达标；正式发布与 goal 均不标记完成。

## 2027-01-02 差异块重试布局修复（MyGo beta.20 升级；自动测试，不是真机验收）

- 上一节的差异重试布局阻断已由正式 `main` 的 `d413de4b2178890a7bd3c4fbd55c3f919876c250` 修复（父 `7136f4d`，独立审核 `review-beta20-upgrade` 未发现阻断）：把 `github.com/egoist/mygo` 从 `v1.0.0-beta.19` 升到 `v1.0.0-beta.20`，采用上游 [issue #5029](https://github.com/egoist/mygo/issues/5029)、[PR #5030](https://github.com/egoist/mygo/pull/5030) 与 [PR #5037](https://github.com/egoist/mygo/pull/5037) 的修复。R131 诊断的旧节点指针机制与上游 #5029 一致：`arrange()` 在 `tryArrangeSingleDirty` 让虚拟列表挂载行并触发节点表扩容后，仍用旧指针清除 layout 脏位，真实节点保留脏标记而父链已清除；上游在返回后重新取得 `&e.nodes[id]`，并刷新 fast layout 缓存的切片。未修改或复制模块缓存实现，没有另提重复 Issue。
- 本次 Lithe 侧只改依赖与测试（`go.mod`、`go.sum`、新增 `ui_layout_growth_test.go`；3 文件 +55/−1），未改生产逻辑。确定性回归测试 `TestUILayoutAfterRowsGrowNodes` 在 beta.19 基线失败（`below` 停在 y=320，期望 380），在 beta.20 上 5/5 通过；原 `TestHunkPatchErrorRetries` 以 `-count=1600 '-cpu=2,4,8'` 复跑 **4800 pass / 0 fail**。独立审核另复跑新测试 `-count=20` 与原测试 `-count=50 '-cpu=2,4,8'`，均通过；`go tool mygo vet .` 退出码 0。
- 本地全量（beta.20，2027-01-02 23:04:57–23:11:56）：`go test -json -count=1 -timeout 30m ./...` 退出码 0，**764 test pass / 0 fail / 6 skip**，package pass=1 / fail=0 / skip=1，无 DATA RACE。与上一轮已知失败相关的布局回归测试通过；这是该次运行的本地结果，不等同于所有平台 CI。
- 视觉走查：在隔离副本中以同一 Lithe 源码分别链接 beta.19 与 beta.20，重新生成 `docs/acceptance/m1`、`docs/acceptance/parity` 的亮/暗 × 紧凑密度 Tester 图片共 88 张，两版本 **88/88 像素一致**。这是进程内 Tester 渲染走查，不是真机运行。仓库中已提交的 4 张 parity 图片（history/search 亮暗）原本已落后于当前界面（缺少签名状态行），该差异在两版本中相同，与本升级无关，未纳入本次改动。
- 真实 CI（2027-01-02 23:42 +08:00 核对）：[run 53316934005](https://github.com/lishuangquan1987/lithe/actions/runs/53316934005) 最终 completed/failure：Ubuntu job 于 23:27:24 成功、Windows job 于 23:29:28 成功，macOS job 被取消、未产生运行结果；不能据此记为三端全绿。上一轮纯文档提交 `7136f4d` 的 [run 53311227567](https://github.com/lishuangquan1987/lithe/actions/runs/53311227567) 同样最终为 completed/failure：Windows、Ubuntu 成功，macOS job 被取消（未运行）；该提交只改文档，不能用作差异重试修复或三端全绿证据。
- 范围与残余：`mygo-antdesign` 仍固定 `v2.0.3`，其 `go.mod` 声明 MyGo `beta.19`，Lithe 通过 MVS 选用 `beta.20`。beta.20 的 `ui/markdown` `LoadImage`/`FileImages` 签名变更未被 Lithe 使用，不影响本升级。上游 #5037 的 fast layout 扩容窗口没有另写 Lithe 侧确定性用例。本文所列自动测试、压力与像素走查不替代真机；M1 §6.2 其余真机项、M1 退出标准与性能预算仍未完成，goal 不标记完成。详见 [R132 记录](../../superpowers/plans/2027-01-02-r132-mygo-beta20-layout-fix.md)。

## 2027-01-02 交接后 CI 复核（`9ebfce1`；远端证据，非真机验收）

- 交接时 `9ebfce1`（`docs(status): record MyGo beta.20 layout fix and CI`，与 `d413de4` 同一份 Go 依赖与测试代码，只多文档改动）的 [run 53319396203](https://github.com/lishuangquan1987/lithe/actions/runs/53319396203) 尚未取得最终结果。2027-01-02 23:55 +08:00 经 GitHub API 核对：**completed/success**，Ubuntu（含 race）、Windows、macOS 三个 job 均 success（完成时间分别约 23:44:33、23:45:26、23:49:02 +08:00）。证据：`%TEMP%\lithe-r53-evidence\r133-docs-ci-run.json`、`r133-docs-ci-jobs.json`。
- 口径：同一 Go 树的 macOS 覆盖已由这次 run 补足；**历史事实不改写**——`d413de4` 的 [run 53316934005](https://github.com/lishuangquan1987/lithe/actions/runs/53316934005) 仍为 completed/failure、macOS job 被取消，`7136f4d` 的 run 53311227567 仍为 failure/macOS 取消。三端 CI 通过不表示 M1 §6.2 真机人工验收、性能预算或完整 SourceTree parity 已完成，相应项仍未勾选、未达标。
- 同步更新了 README、`docs/development.md` 与 `docs/roadmap.md`（顶部状态及第 140 行）中关于 macOS 覆盖的旧表述；三处均保留 `d413de4` 原 run 为 completed/failure、macOS job 被取消的事实。

## 2027-01-03 快捷键表与菜单快捷键提示（R134；自动测试与 Tester 截图，不是真机验收）

- 交付：帮助菜单与工具栏“更多”新增“快捷键表…”对话框（只列真实注册的 10 项绑定，底部说明 `Ctrl+1/2/3` 对齐 SourceTree 3.4.30、`F5 / Ctrl+R` 等为 Lithe 常用绑定）；文件（打开、关闭页签）、查看（文件状态、History、Search、刷新）、工具（设置）的启用项显示真实快捷键、禁用项只显示原因；新增 `Ctrl/Cmd+O` 打开仓库、`Ctrl/Cmd+W` 关闭当前页签（写入中拒绝）、`Ctrl/Cmd+,` 打开设置；`Ctrl/Cmd+F` 在 History 聚焦“过滤提交”，在 Search 聚焦“搜索内容”。新增亮/暗紧凑密度 Tester 截图 `docs/acceptance/parity/shortcut-dialog-{light,dark}.png`。详见 [R134 记录](../../superpowers/plans/2027-01-03-r134-shortcut-reference.md)。
- 验证：改动前基线 `9ebfce1` 全量 764 pass / 0 fail / 6 skip；最终实现全量（2027-01-03 00:20:43–00:27:40）**769 pass / 0 fail / 6 skip**、无 DATA RACE；`go tool mygo vet .` 退出 0；定向 `-count=5` PASS 4.722s（`-run` 同时匹配 7 个快捷键相关测试与 9 个 `TestShell*` 回归，共 16 个顶层测试）。证据在 `%TEMP%\lithe-r133-evidence\`（`baseline-full.json`、`shortcuts-full-final.json`、`shortcuts-targeted-count5.txt`、`shortcuts-vet.txt`）。
- 独立审核：首轮 `review-r133-shortcuts` 指出快捷键表把 Search 列为 `Ctrl+F` 目标但 Search 实际不支持（中）；已为 Search 安装聚焦钩子并补测试，复核确认修复、无新增阻断；最终全量 769 pass 作为提交前确认。
- 边界：新增测试与截图为进程内 Tester 证据，不是真机操作或真机截图；不代表 SourceTree 全部快捷键已复刻，M2 退出标准、M1 §6.2 真机人工验收与性能预算仍未完成。文档提交 `aa4d7f9` 的 [run 53322964250](https://github.com/lishuangquan1987/lithe/actions/runs/53322964250) 已三端 success（Ubuntu 含 race、Windows、macOS）；R134 实现提交的真实 CI 在后续文档记录。
