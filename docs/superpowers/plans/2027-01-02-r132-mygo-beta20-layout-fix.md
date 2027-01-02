# R132：MyGo beta.20 布局修复升级

- 日期：2027-01-02。状态：依赖升级 `d413de4` 已独立审核并推送正式 `main`；本记录给出真实 CI 最终结果、走查与升级边界。
- 范围：`github.com/egoist/mygo` 从 `v1.0.0-beta.19` 升至 `v1.0.0-beta.20`；新增确定性回归测试 `ui_layout_growth_test.go::TestUILayoutAfterRowsGrowNodes`。不改 Lithe 生产逻辑，不修改或复制模块缓存中的库实现。

## 问题、上游修复与提交

- 正式 `main` 在 `28543c1` 的 Ubuntu CI 中，`TestHunkPatchErrorRetries` 偶发无法点击“重试”。R131 诊断在失败帧确认：右侧差异面板自身已布局，但差异内容子树为 `laid=false`、0×0，根节点没有布局脏标记。
- 根因与上游 [issue #5029](https://github.com/egoist/mygo/issues/5029) 相同：`arrange()` 在 `tryArrangeSingleDirty` 前保存 `n := &e.nodes[id]`；该快速布局可能让虚拟列表挂载新行，`growNodes()` 随后扩容 `e.nodes`。快速路径返回 false 后，`arrange()` 继续用旧指针清除 layout 脏位，真实节点保留待布局标记而父链已经清除；后续 `mark` 在节点处提前停止，根节点不再布局。失败 trace 显示 `CLEARED2 local_dirty=0x260002 live_dirty=0x270002 ... same_ptr=false nodes_len=135 cap=256`，扩容栈经过虚拟列表 `virtual.row`。
- 上游修复：[PR #5030](https://github.com/egoist/mygo/pull/5030) 在 `tryArrangeSingleDirty` 后重新取得 `&e.nodes[id]`；[PR #5037](https://github.com/egoist/mygo/pull/5037) 同时刷新 fast layout 路径缓存的 nodes/styles/ext 切片。两项修复包含在 [MyGo v1.0.0-beta.20](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.20) 中，无需另提重复 Issue。
- Lithe 提交 [`d413de4`](https://github.com/lishuangquan1987/lithe/commit/d413de4b2178890a7bd3c4fbd55c3f919876c250)（`fix(deps): upgrade MyGo to v1.0.0-beta.20`，父 `7136f4d`）只改 `go.mod`、`go.sum` 与新增测试。`mygo-antdesign` 固定版本仍为 `v2.0.3`；其 `go.mod` 声明 MyGo `beta.19`，Lithe 通过 `go.mod` 的 MVS 选用 `beta.20`。
- beta.20 的 `ui/markdown` 破坏性变更（`LoadImage`、`FileImages` 增加 `context.Context`）不影响 Lithe：全仓未使用这两项 API，ant 使用的 `markdown.View` 签名未变。
- 独立审核 `review-beta20-upgrade` 未发现阻断或需修改的问题；其“版本与状态文档仍停留在 beta.19”的建议由本次文档更新处理。评审确认新测试只使用公开 API、在 beta.19 上必然失败、在 beta.20 上通过，且 `go.mod`/`go.sum` 与模块校验一致。

## 验证与走查

- 确定性回归：新测试在 beta.19 基线失败（`below` 停在 y=320，期望 380）；在 beta.20 上 `-count=5` 5/5 通过。证据 `r132-beta19-red.json`、`r132-beta20-green.json`。
- 原失败测试压力：`-run '^TestHunkPatchErrorRetries$' -count=1600 '-cpu=2,4,8'` 4800 pass / 0 fail，退出码 0；证据 `r132-beta20-retry-stress.json`。
- 独立审核复核：新测试 `-count=20` 全过；原失败测试 `-count=50 '-cpu=2,4,8'` 全过；`go tool mygo vet .` 退出码 0。
- 本地全量：2027-01-02 23:04:57–23:11:56，`go test -json -count=1 -timeout 30m ./...` 退出码 0；**764 test pass / 0 fail / 6 skip**，package pass=1 / fail=0 / skip=1，无 DATA RACE；证据 `r132-beta20-full.json`。`go tool mygo vet .` 退出码 0（`r132-beta20-vet.txt`）。
- 视觉走查：在隔离工作树中以同一 Lithe 源码分别链接 beta.19 与 beta.20，重新生成 `docs/acceptance/m1` 与 `docs/acceptance/parity` 的亮/暗 × 紧凑密度 Tester 图片共 88 张；两版本 **88/88 像素一致**（`r132-screenshot-beta19-vs-beta20.txt`）。这是进程内 Tester 走查，不是真机截图。对比还发现仓库中已提交的 4 张 parity 图片（history/search 亮暗）原本就落后于当前界面（缺少签名状态行），该差异在 beta.19 与 beta.20 间相同，与本升级无关，未纳入本次改动。
- 真实 CI（2027-01-02 23:42 +08:00 核对）：[run 53316934005](https://github.com/lishuangquan1987/lithe/actions/runs/53316934005) 最终 completed/failure：Ubuntu job 于 23:27:24 成功、Windows job 于 23:29:28 成功，macOS job 被取消、未产生运行结果；因此不能记为三端全绿。
- 边界：此次升级只消除所述布局脏标记失效及 fast layout 切片缓存问题，不表示全部异步等待、M1 §6.2 真机人工验收、性能预算或完整 SourceTree parity 已完成；未做真机运行验收。上游 #5037 的 fast layout 扩容窗口没有另写 Lithe 侧确定性用例，其保护由上游 `TestFastLayoutRefreshesSlicesAfterGrowNodes` 与本次压力/全量测试覆盖。

## 后续 CI 复核（交接后）

- 2027-01-02 23:55 +08:00 核对 GitHub API（交接后）：文档提交 `9ebfce1` 的 [run 53319396203](https://github.com/lishuangquan1987/lithe/actions/runs/53319396203) 最终 **completed/success**；Ubuntu（含 race）、Windows、macOS 三个 job 均 success（完成时间分别约 23:44:33、23:45:26、23:49:02 +08:00）。该提交与 `d413de4` 使用同一份 Go 依赖与测试代码，只多出文档改动，因此同一 Go 树的 macOS 覆盖已由这次 run 补足。
- 这不改写历史事实：`d413de4` 的 [run 53316934005](https://github.com/lishuangquan1987/lithe/actions/runs/53316934005) 仍是 completed/failure、macOS job 被取消；`7136f4d` 的 run 53311227567 同样为 completed/failure、macOS job 被取消。证据保存于 `%TEMP%\lithe-r53-evidence\r133-docs-ci-run.json` 与 `r133-docs-ci-jobs.json`。
- README、`docs/development.md` 与 `docs/roadmap.md`（顶部状态及第 140 行）中关于 macOS 覆盖的旧表述已同步更新；三处均保留 `d413de4` 原 run 为 completed/failure、macOS job 被取消的事实。
- 三端 CI 仍不等于 M1 §6.2 真机人工验收、性能预算或完整 SourceTree parity 完成；相关未完成结论不变。
