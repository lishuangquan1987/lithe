# M1 parity 视图验收截图

本目录是任务 11 新增的最终视图示意图（2026-12-30）。10 张亮/暗 PNG 由
`TestWriteParityScreenshots` 在 **`ui.NewTester`（1080×700）** 中根据固定
临时/合成夹具渲染，亮/暗各一套；**不是真机窗口截图**。另附 5 张
`real-cua-*.png`，是 2026-12-30 在本机 Windows 上通过 CUA 打开真实
`Lithe.exe`、操作临时验收仓库时截取的真实窗口图（1334×867），均不是
合成截图。它们只覆盖一次走查，不替代 `docs/performance.md` §6.2 的
完整真机性能/人工验收，也不覆盖 `docs/acceptance/m1/manual-status.md`
记录的历史阻塞和未完成项。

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
搜索截图。本目录未单独覆盖 Pull、Merge、GitFlow、Remote、Settings、Stash、
Tag 等对话框，也没有真机窗口、滚动帧、冷启动、内存/CPU 或系统外观切换的
完整证据。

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

## 最终独立审核记录（2026-12-30）

任务 11 后由未参与实现的审核者按目标/文档/完整 diff 独立复核，发现的问题
（性能文档旧数字、无效 busy 测试、截图 hover/描述、History 图泳道坐标、
Search 作者列换行）均已修复并复核关闭；审核确认无阻断。复核后仍诚实保留
的未完成项：10k 仓库性能未达标（`LoadMetaReal` 1.245–2.241 s > 100 ms
预算，`LoadLog400Real` 300–685 ms > 150 ms 预算）、页签 `Stats().Made`
阈值未量化、真机只完成上面的局部 CUA 走查，`docs/performance.md` §6.2
多项人工/性能验收仍缺。任务 11 计划中步骤 1、4 保持未勾。

## 仍缺的真机人工项

见 `docs/acceptance/m1/manual-status.md`：2026-12-30 稍后 CUA 权限桥恢复，
已完成一次真实窗口走查（打开临时仓库 → 文件状态/选中 diff → 暂存 → 提交 →
History 详情 → Search → 创建并检出分支）；先前权限桥超时的记录保留。
合并/冲突/继续、stash/tag/reset、hunk 丢弃的真机操作及滚动帧、冷启动到首帧、
空闲 CPU、20 MB 二进制、断网/取消、2k 文件与监听风暴、跨平台监听、启动时
系统亮暗切换仍未验证。`docs/performance.md` §6.2 与 M1 退出标准因此仍未
达成。
