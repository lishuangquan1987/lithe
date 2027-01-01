# R77：独立交付记录

## 交付范围

2027-01-02，经独立审核的两个功能提交已直接推送到 GitHub
`lishuangquan1987/lithe` 的 `m1-everyday-mvp`。这次以真实远端为准而不是旧交接中的
本地 `origin` 地址：它与工作副本同处一处，未改其设置，也未重置或覆盖用户草稿。

| 提交 | 范围 |
| --- | --- |
| `a1c9015` | 只读贮藏文件搜索计数；`ui_history.go` 的本地 memo 跟踪查询，`ui_stash_test.go` 覆盖非零、零匹配、清空及选择保持。 |
| `13521e6` | 高密度侧栏默认折叠；`ui_sidebar.go` 与 `sidebar_density_test.go`，覆盖阈值、当前分支路径、普通小树、显式展开及筛选/刷新。 |

`13521e6` 是远端 `a1c9015` 的直接子提交；自 `9e671c5` 总计四文件，不改配置、依赖、
提交规则或 `ui_sidebar_test.go`。同一已确认的修复树也推送到同名远端的
`delivery/r76-reviewed-cherry-picks` 分支，便于审阅。R73/R74 是独立实现的审核历史，
没有将两个独立的实现 parent 擅自拼成假合并。

## 审核与本地验证

- R73 的两轮独立审核：首轮指出兄弟组隔离验证和未使用的分类计数；已补齐，轮次结束
  无阻断。实现及测试见 `r73-final-reviewed.diff`、`r73-reviewed-ready-sidebar.txt`。
- R74 的两轮独立审核：首轮指出中间计数与选择保持覆盖；已补齐，最终无残余阻断。
  原 fixture 在改前看到 `(3 文件)` 而只有 `go.txt` 一条结果的状态有日志保留。
- 本次从官方远端新克隆 `13521e6` 后，Go vet 退出 0，无输出；12 项侧栏测试与全部贮藏
  测试通过，结果见 `r77-public-sidebar.txt`、`r77-public-stash.txt`。
- 此前单独从同样是官方远端抓取的 `a1c9015` 干净副本运行全量测试，退出 0，
  514 个顶层测试 PASS、0 FAIL、6 SKIP（另有 benchrepo 包跳过），包耗时 422.551 秒。
  这是该提交的完整本地回归结果，**不是 `13521e6` 的整套重跑**。最终提交的范围回归、
  vet 和下述 Linux CI 另外覆盖组合后的树。

## 远端 CI

先记录可查询的状态，不把排队、部分成功或旧提交的结果当作最终提交三平台通过：

- `a1c9015`：实查 CI run `53191731860` 已 `completed/success`（同一 SHA）。
- `13521e6`：CI run `53191883755` 的 Ubuntu 与 Windows job 完成并成功；macOS job
  完成但失败，工作流不成功。实际失败步骤是 `CGO_ENABLED=0 go test ./...`，
  `ui_dialog_remote_test.go:217` 的 `TestPushDialogDefaultsRemoteBranchAndForce`
  没有显示注入的 HTTP 远端 URL；普通 `go test ./...` 与 vet 已通过，macOS race 步骤
  未运行。该修复没有改推送对话框，没有本地 macOS 复现，未将该失败归因或宣称为已修。
  以实际 [CI run](https://github.com/lishuangquan1987/lithe/actions/runs/53191883755)
  为准，不能用历史或不同 SHA 的成功 CI 替代。

- GitHub 另对同一 SHA 的交付分支创建了 [CI run 53192031778](https://github.com/lishuangquan1987/lithe/actions/runs/53192031778)。
  该次 Windows 成功，Ubuntu 在 `TestHunkPatchErrorRetries` 的点击「重试」定位失败
  （`ui_diff_test.go:572`，普通测试步骤）。两次工作流都不成功，未证明
  这两项失败与本次补丁相关；已保留公开诊断原文，未修改无关测试或重写远端历史。

## 明确边界

主体的 `m1-everyday-mvp` 本地分支和文件尚未被这些远端提交覆盖：保留原草稿；本地
Git 跟踪引用、新建非检出交付工作树与远端一致。用户草稿和新提交不属于同一发布
提交。`ui.NewTester` 截图只能证明受测主题/布局，不代表真机验收。动态性能基准、
全窗口帧预算、支持矩阵、SourceTree 其余功能与本轮视觉/验证范围以外的契约并不因
上述两项变化而自动完成。
