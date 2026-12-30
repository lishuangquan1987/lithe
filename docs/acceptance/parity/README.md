# M1 parity 视图验收截图

本目录是任务 11 新增的最终视图示意图（2026-12-30）。10 张亮/暗 PNG 由
`TestWriteParityScreenshots` 在 **`ui.NewTester`（1080×700）** 中根据固定
临时/合成夹具渲染，亮/暗各一套；**不是真机窗口截图**。另附两批真机窗口
图：5 张 `real-cua-*.png` 来自 `889fbd3` 构建（1334×867），12 张
`real-cua2-*.png` 来自 `ce0496b` 构建（1066×693）。它们是 2026-12-30 在
本机 Windows 上通过 CUA 打开真实 `Lithe.exe`、操作自建临时验收仓库时截取
的，均不是合成截图。它们只覆盖下文的局部走查，不替代
`docs/performance.md` §6.2 的完整真机性能/人工验收，也不覆盖
`docs/acceptance/m1/manual-status.md` 记录的历史阻塞和未完成项。

## 重新生成

测试默认跳过；只有显式设置环境变量才写入本目录（会改写下列 10 张 PNG）：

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

5 个视图 × 亮/暗 = 10 张图。夹具里的作者、时间、路径、提交信息与差异是
测试数据，不代表真实用户仓库；Search 图是已加载范围结果，不是 AllHistory
搜索截图。上表 10 张 tester 图没有单独覆盖 Pull、Merge、GitFlow、Remote、
Settings、Stash、Tag 等对话框。后文两批真实 CUA 走查不是这些 tester 图
的覆盖范围，也没有真机滚动帧、冷启动、内存/CPU 或系统外观切换的完整
证据。

2026-12-30 定稿重新生成前把 tester 指针移到中性区并 settle，工作区图预选
`main.go`，History 图在修复 `historyGraphDraw` 的窗口坐标偏移后真实绘出
节点/连线。同一命令连续两次重新生成的 10 张 PNG SHA-256 完全一致；另把
源码/go.mod/go.sum 复制到干净临时目录、按同一命令生成，10 张图也与本目录
逐张哈希一致。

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

第二次走查补上了第一次未做的 hunk 丢弃、stash 创建/只读详情、annotated
tag、rebase 冲突中止和继续。**仍未验证**：reset、Git merge 冲突、pull/push
冲突、Git Flow、远程写操作，以及真机滚动帧、冷启动到首帧、空闲 CPU、
20 MB 二进制、断网/取消、2k 文件/监听风暴、跨平台监听、启动时系统亮暗
切换；`docs/performance.md` §6.2 与任务 11 的步骤 1、4 保持未完成。走查
结束已关闭窗口并清理自建配置和临时仓库。

## 最终独立审核记录（2026-12-30）

任务 11 后由未参与实现的审核者按目标/文档/完整 diff 独立复核，发现的问题
（性能文档旧数字、无效 busy 测试、截图 hover/描述、History 图泳道坐标、
Search 作者列换行）均已修复并复核关闭；审核确认无阻断。复核后仍诚实保留
的未完成项：10k 仓库性能未达标（`LoadMetaReal` 1.245–2.241 s > 100 ms
预算，`LoadLog400Real` 300–685 ms > 150 ms 预算）、页签 `Stats().Made`
阈值未量化；独立审核时真机只完成了第一轮局部 CUA 走查，随后追加第二轮
（见上文）同样只覆盖局部，`docs/performance.md` §6.2 多项人工/性能验收
仍缺。任务 11 计划中步骤 1、4 保持未勾。审核后未改产品代码，只追加真机
证据文档。

## 仍缺的真机人工项

见 `docs/acceptance/m1/manual-status.md`。截至 2026-12-30 共完成两次真实
窗口局部走查：第一轮（`889fbd3`；打开临时仓库 → 文件状态/选中 diff →
暂存 → 提交 → History 详情 → Search → 创建并检出分支）；第二轮
（`ce0496b`；hunk 丢弃、stash 创建/只读详情、annotated tag、rebase 冲突
中止及解决暂存后的继续）。先前权限桥超时的记录保留。

**仍未完成**：reset、Git merge 冲突、pull/push 冲突、Git Flow、远程写等
真机操作，以及真机滚动帧、冷启动到首帧、空闲 CPU、20 MB 二进制、
断网/取消、2k 文件与监听风暴、跨平台监听、启动时系统亮暗切换。
`docs/performance.md` §6.2 与 M1 退出标准因此仍未达成，任务 11 步骤 1、4
保持未勾。
