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
