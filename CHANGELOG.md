# Changelog

本项目的所有重要变更都会记录在此文件。

格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### Added

- M1 History 快速切换验收测试（2026-12-30 续）：新增 `TestHistoryRapidFiveSelectionShowsOnlyFinalDetail`，6 条提交中对 b→c→d→e→f 连续切换 5 次；前 4 个 loadCommitDetail 钩子真实挂起并忽略 ctx 取消，最终选到 f 显示后放行 4 个旧成功结果，20 帧后仍只显示 f 详情/`ffffff.txt`，`selectedDetFile=ffffff.txt`，之后 loadFileDiff 请求全属 f。普通 `-count=10` PASS 3.479s；相关 history `-race` PASS 3.464s；vet exit0。首次完整 go test 644.872s exit1 仅 TestRebaseCherryPickRevertReset 被 Windows R6016 污染（无 race），隔离 -count=3 PASS 25.270s；重试完整 go test PASS 616.249s、0 fail。只验证 UI 过期结果保护，§6.2 整张仍未勾。
- M1 日常功能面（2026-12-30）：欢迎页/最近仓库、多仓库标签页、工作区暂存与提交、差异与分块操作、History 图/范围查询/详情、分支、标签、Stash、冲突继续/中止/跳过、Fetch/Pull/Push、Search（已加载范围与全部历史）、远端管理、设置、克隆、Git Flow、终端/资源管理器入口；并补齐多项安全与错误回归测试。部分功能已超过原 M1 路线图清单，按 SourceTree parity 计划交付。
- M1 验收材料（2026-12-30）：新增 `docs/acceptance/parity/` 下 10 张 `ui.NewTester`（1080×700）亮/暗视图图，覆盖欢迎、工作区、History、Search 结果与克隆对话框；它们是测试器渲染，不是真机截图。重新生成需 `LITHE_WRITE_PARITY_SCREENSHOTS=1`；未设置时该测试跳过。另附 5 张 CUA 局部真机走查图 `real-cua-*.png`（1334×867，文件状态 diff → 暂存/提交 → History → Search → 创建分支）；只是局部走查，不代替完整真机/性能验收。
- M1 CUA 验收材料（2026-12-30，续）：按任务 11 追加第二、三轮局部真机走查图 `real-cua2-*.png`（12 张）与 `real-cua3-*.png`（13 张），覆盖 hunk 丢弃、stash 创建/只读详情、annotated tag、rebase 冲突中止/继续、重置所有（hard reset to HEAD）及真实 merge 冲突中止/继续；并记录第三轮真机发现的 merge 冲突错误文案及修复。仍只是局部走查，不代替 `docs/performance.md` §6.2 的完整真机/性能验收。
- M1 CUA 验收材料（2026-12-30，第四次局部走查）：新增 7 张 `real-cua4-*.png`，在 `70f7de8` 构建的真实窗口验证 Push 非快进拒绝（错误弹窗+内联“远程有本地没有的提交”）、Pull 冲突（对话框+合并且冲突横幅）、git CLI 解决暂存后“继续”生成双父 merge、随后成功 Push 到 `a4cb852`，以及再次 Pull 冲突后“中止”恢复 `9e22901`。结果均用 git CLI 核对；仍未覆盖重置到提交三模式、Git Flow、强制推送与其它远程写等，不代替 §6.2 完整验收。
- M1 CUA 验收材料（2026-12-30，第五次局部走查）：新增 7 张 `real-cua5-gitflow-*.png`，在真实窗口与 git CLI 上验证 Git Flow 初始化（master/develop/前缀/标签前缀 v）、Feature `login`、Release `1.0`（merge master、tag `v1.0`、merge develop）与 Hotfix `1.0.1`（merge master、tag `v1.0.1`、merge develop）全流程及分支删除。提交文件仍由 git CLI 生成；仍未覆盖重置到提交三模式、强制推送与其它远程写等，不代替 §6.2 完整验收。
- M1 CUA 验收材料（2026-12-30，第六次局部走查）：新增 6 张 `real-cua6-*.png`，验证 Force with-lease 二次确认、强制覆盖远端 `0adfd94`→`a0289f0`，以及远端被另一 clone 推进后未 fetch 的 stale 租约被真实 Git `(stale info)` 拒绝且远端仍 `1c2f703`；并修复 stale 拒绝后仍建议“M2 强制推送”的过时文案。成功截图来自修复前构建，重建后复验 stale 路径；不代替 §6.2 完整验收。
- M1 CUA 验收材料（2026-12-30，第七次局部走查）：新增 `real-cua7-binary-20mb.png`（1334×867）；在用 `tools/benchrepo` 生成的 10k 提交/300 分支/2000 文件/20 MiB 未跟踪二进制临时仓库上，真实窗口 Working Copy 显示 2001 文件，UIA `SelectionItem.Select` 选中 `big.bin` 后见“二进制文件不可预览 · 20.0 MB”。选中后不交互 30.07 s，`Get-Process` CPU 总时 delta 0（单核 0%，Responding=true）。首次 window click 后树显示选中 file0000，随后 SelectionItem.Select 成功（报告 foregroundChanged=true 后未再发 UI 输入）；不把 CUA 延迟当帧耗时，未覆盖完整 §6.2，整张仍未勾选。
- M1 真实监听验收测试（2026-12-30 续）：新增 env-gated `watchreal_test.go`（仅 `LITHE_REAL_WATCH_TEST=1` 运行；默认 `go test ./...` skip；未改生产代码），用真实临时仓库 + 生产 `startRepoWatcher`（fsnotify）+ `newRefreshScheduler(realSchedulerClock{}, 3s, 15s)` 并模拟 20 ms 刷新完成。Windows 本机 16 并发 writer 1.0855 s 写 1000 文件（5 次 1.0855–1.3023 s）→ 2000 次回调、watch refresh 1 次、末事件后 3.00052 s；每 500 ms 写 61 次跨 30.0085 s → 122 次回调、watch refresh 2 次（首刷新 15.003–15.006 s、第二次 30.026–30.506 s，4 次），无 non-watch refresh。默认 skip 路径 PASS 1.117 s，真实模式与最终文件 `-race`（46.730 s）PASS，vet exit0；加入后完整 `go test ./...` PASS 793.390 s、0 fail。macOS 未跑同脚本（本机无 macOS 环境；Linux WSL2 补测见下条），refresh 后真实 Git/UI 耗时未测，§6.2 整张仍未勾。
- M1 真实监听 Linux WSL2 补证（2026-12-30 续）：同一最终 `watchreal_test.go` 用 Windows Go 1.27.3 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c` 交叉编译，在 WSL2 Ubuntu-24.04（kernel 6.6.87.2-microsoft-standard-WSL2、git 2.43.0）运行，未安装 WSL Go/gcc/GTK。Burst 52.325 ms 写 1000 文件（2000 callback、1 refresh、delay 3.000372 s）；Continuous 61 写跨 30.0015 s（96 callback、2 refresh [15.001 s, 30.023 s]）；exit0。macOS 仍未跑（本机无 macOS 环境）、refresh 后真实 Git/UI 耗时未测，§6.2 整张仍未勾。CI run43（`6f36296`，含本证据文档）三平台 success。
- 项目文档：产品设计、架构设计、性能设计、路线图、开发指南（见 `docs/`）。
- 设计补充（2026-12-29）：新增数据模型、交互规格、持久化设计三份文档；架构补充文件监听与 3 s 可配置去抖/最大等待、仅当前仓库监听、切换仓库立即刷新、命令超时与并发上限、进行中操作状态检测、配置隔离与安全边界、提交图算法精确化；明确只支持 Git（不含 Mercurial/SVN）；补充忙碌与等待反馈规范（点击 1 帧反馈、>150 ms 顶栏任务名、骨架与 pending、禁止阻塞式进度弹窗）；修正图标方案、性能规则条数、界面语言与术语、版本号等不一致。
- 确定 UI 组件库为 **mygo-antdesign v2**（Ant Design 风格，紧凑密度，主题修订重建根视图）；文档补充组件库约定、版本固定方式与已知接入注意事项。
- 基于 MyGo 原生 UI 的最小可运行骨架，应用名与标识符更新为 Lithe。
- 无窗口视图测试 `TestWelcomeView`。

### Changed

- M1 `loadLog` 排序/装饰成本探测（2026-12-30 续，未改代码）：在新生成的同规格 10k 仓库上复测 `BenchmarkLoadMetaReal` 942,060,567 ns/op、`BenchmarkLoadLog400Real` 561,494,100 ns/op（3x，热缓存），仍超 100/150 ms 预算。原始 git 对照见 `docs/performance.md` §6.9：`--date-order` 比默认序约多 40–50 ms，去 `--decorate=full` 无稳定收益；契约要求日期/祖先排序分别用 `--date-order`/`--topo-order`，未改默认序、未采用优化；§6.10 同步记录 20 MiB 二进制降级与 30 s 空闲 CPU 0% 的第七次真机局部证据（不把 CUA 延迟当帧 SLA，§6.2 未勾选）。
- M1 性能条件字段实验（2026-12-30 续，未采用）：在 round15 10k 仓库上
  `for-each-ref` 的两种保留字段条件格式（仅条件 track；用 `%(upstream)`
  条件跳过 short/track）虽与完整格式输出一致，但前者 ABBA 中位仅
  480→464 ms 且交替 `BenchmarkLoadMetaReal` 无稳定收益，后者反而
  413→541 ms；均回退。仅保留 `TestLoadMetaRefsKeepRealUpstreamTrack`
  回归，锁住真实 ahead/behind/gone 字段契约。`loadMeta` 未达标、§6.2
  未勾不变。详见 `docs/performance.md` §6.8。
- M1 性能后续测量（2026-12-30，未改代码）：在重新生成的同规格 10k 仓库上
  `for-each-ref` 完整格式 3 轮均值 533 ms，去掉 `%(upstream:track)` 后
  均值 411 ms（约省 122 ms）；`status --no-ahead-behind` 4 轮均值
  163–175 ms，对比默认 187 ms 只省约 12–24 ms。两项都会丢掉
  `docs/data-model.md` 声明的 `Ref.Ahead/Behind` 或 `Branch.Ahead/Behind`，
  未采用；`loadMeta` 535–739 ms 的性能未达标结论和 §6.2 未勾状态不变。
  详见 `docs/performance.md` §6.7。
- M1 性能优化（2026-12-30 续）：`loadMeta` 并行执行 `status`、`for-each-ref`、`stash list`、`remote` 四条独立只读命令（仍全局 4 槽），正常分支的 `ShortOID` 复用同批 refs 当前分支短 OID（校验与 status 完整 OID 的前缀一致），分离 HEAD/不一致才回退 `rev-parse --short HEAD`。同仓同机 `BenchmarkLoadMetaReal` 从 1.132–1.358 s/op 降到 535–739 ms/op（中位数约 1.196→0.549 s），allocs 约 -11%；仍远高于 100 ms 预算，`loadLog400` 未改（300–685 ms），性能未达标。详见 `docs/performance.md` §6.7。
- M1 性能复测（2026-12-30）：在新建的 10k 提交/301 本地分支/2k 工作区文件/20 MiB 二进制的真实仓库上复测（两轮 5x），`BenchmarkLoadMetaReal` 为 1.245–2.241 s/次、`BenchmarkLoadLog400Real` 为 300–685 ms/次，两轮均高于 100/150 ms 预算；新增 Search/AllHistory/AllBranches/作者过滤基准。旧实测保留，性能未达标；真机与人工验收未完成。详见 `docs/performance.md` §6.5。
- M1 implementation decisions（2026-12-29）：所有写操作无论成功失败返回后只递增一次 `refreshRev`；输出限额明确为诊断 stderr 64 KiB、结构化 `status`/`log` 16 MiB（超限以 `ErrGit` 失败，不截断解析）、diff/blob 每侧 2 MiB；`git log` 使用 `-z` 的 NUL 字段、每条固定 12 字段与 `--decorate=full`；工作区监听改用 `fsnotify v1.10.1` 并显式递归（三端共用 10,000 目录上限，超限或失败降级）；`RepoInfo` 增加 `CommonDir`，`Meta` 增加排序后的 `Remotes`；所有 git 调用设置 `GIT_LITERAL_PATHSPECS=1`，`GitError` 增加 `ErrBranchUnmerged` 与可选 `LockPath`/`Version`；`FileDiff.Key` 保持文件身份，差异缓存键为 `{RepoGen, Rev, FileDiff.Key}`；M1 主题在启动时解析（`system` 读取启动时亮暗，切换需重启；实时跟随依赖 MyGo 上游信号，移到 M2，不用轮询）；分栏信号改用 `float32`（侧栏 DIP，History/Working Copy 为 0–100 百分比，配置仍为 `float64` 分数并在边界换算）；固定 `mygo-antdesign` 与 `fsnotify` 依赖版本。

### Fixed

- 2026-12-30 `diffFixture.patchAnswer` 测试数据竞争修复：CI run39（`f2bc631`，仅 docs+PNG）Windows success、macOS 仍排队后 cancelled、Ubuntu `go test -race ./...` failure；annotations 为 `WARNING: DATA RACE` 与 Write at `ui_diff_test.go:520` by `TestHunkPanelKeepsScrollOnUnchangedRefresh`。本地完整栈为 Read at line52 `newDiffFixture.func3()` → `(*app).newDiffPatchAsync`。同一有缺陷的 `ui_diff_test.go` 在 run38 三平台 success、run40 Ubuntu（含 race）+ Windows success（macOS cancelled），属偶发调度窗。本地普通 `-race -count=30` 不复现，`go test -race -cpu=1 -run '^TestHunkPanelKeepsScrollOnUnchangedRefresh$' -count=200 .` 复现完整栈：mount 后测试主 goroutine 写 `f.patchAnswer`，异步 loadDiffPatch 钩子无锁读它。修复：`diffFixture` 加 `patchMu sync.Mutex`，钩子锁内捕获 `patchAnswer` 后解锁调用，新增 `setPatchAnswer` 并在该测试 line520 使用；`f.answer` 仅 mount 前赋值无后续写，不扩锁；未改生产代码。修复后同 CPU1×200 PASS 12.540s、0 race；ui_diff 12 测试 `-race` PASS 2.020s、`-race -cpu=1 -count=20` PASS 19.291s。修复后首次完整 `go test ./...` 700.150s exit1 仅 `TestLoadMetaRefsKeepRealUpstreamTrack` 的 `git.exe: Access is denied`（无 race/R6016），隔离 `-count=3` PASS 32.228s；重试完整 `go test ./...` PASS 686.985s、0 fail；独立审核无阻断。CI run41（`50f259f`，含修复与文档）三平台 completed success（Ubuntu 含 race，macOS 本轮未取消）。
- 2026-12-30 测试 fixture 并发竞态修复（`2deeba8`）：CI run35（`8326c4d`）Windows/macOS success，Ubuntu `go test -race ./...` 报 `WARNING: DATA RACE`，annotation 指向 `newWCFixture.func3()` 的 `ui_workcopy_test.go:494`（`patchReqs = append(...)`，调用 `(*app).newDiffPatchAsync.func2()`）；run36（`6bc43b3`）三平台 success。本地 MinGW gcc 16.2 `go test -race -run '^TestWorkcopySectionButtonsFollowSelectionGroup$' -count=30 .` 稳定复现，完整栈显示快速切换 new.go→main.go 时两个 `newFileDiffAsync` goroutine 在 `diffReqs = append(...)`（当时 line487）竞争；`patchReqs` 是同类缺陷，仅测试 fixture 无锁 append/读 slice。`wcFixture` 加 `reqsMu sync.Mutex`，两个钩子锁内 append 并捕获 loader 后解锁调用，`diffRequests()`/`patchRequests()` 返回锁内快照，`setPatchLoader` 把三处 `loadPatch` 赋值留锁内；新增 `TestWCFixtureRecordsConcurrentDiffLoads`（8×25 并发钩子，200/200 条）。修复前新测试 `-race` 立即 DATA RACE，修复后 `-race -count=3` PASS 2.944s；原复现用例 `-race -count=50` PASS 6.204s；加固后 24 个 fixture 测试 `-race` PASS 30.382s、stale `-race -count=20` PASS 8.170s；`go tool mygo vet .` exit0、gofmt/diff check 干净；两轮独立审核无阻断；最终 `go test ./...` PASS 1502.525s、0 fail。并发运行标准与 race 全量期间 Windows 出现 `R6016`/`0xe06d7363`，只污染两条无关测试（隔离 `-race` PASS 16.808s，full race 日志 0 DATA RACE、未作为完整通过）。CI run37（`2deeba8`）Ubuntu（含 race）与 Windows success，但 macOS job 排队 15 分钟后被 GitHub cancelled（annotation：runner 多次尝试仍未获得 hosted runner、容量不足），run 整体 failure 非测试失败；run38（`e79408e`，含同一代码的文档提交）三平台 success，Ubuntu race 通过。
- 2026-12-30 强制推送 stale 文案修复：Force with-lease 成功覆盖后，另一 clone 把远端推进到 `1c2f703`、本地未 fetch 仍认 `a0289f0`；再次 Force 二次确认被 Git `(stale info)` 拒绝（安全正确），但 UI 沿用普通 non-FF 的“先拉取（Pull）再推送；需要覆盖时 M2 提供强制推送（with-lease）”，误导已勾选 with-lease 的用户且 M2 说法过时。现在普通 non-FF next 为“先拉取（Pull）并检查远端更新后再推送；确认覆盖时可在推送对话框使用 `--force-with-lease`（需二次确认）”；stderr 含 `stale info` 时 Summary 为“强制推送被拒绝：远端已更新，--force-with-lease 租约已过期”，next 为“先获取（Fetch）或拉取（Pull）远端最新状态，确认要覆盖的提交后再重新强制推送”。`TestExplainGitErrorAllKinds` 新增普通/stale 断言（红→绿，1.149s），重建后真实 UI弹窗与内联复验，远端仍 `1c2f703` 未覆盖；`docs/data-model.md` 错误表同步。后续 `TestClassifyGitError` 增加 stale-lease 分类行，与 explain 测试同跑 PASS 1.529s；完整 `go test ./...` PASS 708.430s、0 fail，vet/gofmt/diff check 通过。
- 2026-12-30 远程对话框等待修复（`0399bfa`）：CI run30（`ef24d44`，仅文档差异）macOS CGO_ENABLED=0 的 `TestFetchDialogDefaultsOptionsAndSubmit` 在点击“确定”后立即用带 `default` 的 `select` 读 fetch hook channel，异步写 hook 尚未运行就报 `fetch write hook was not called`（0.02 s）。新增泛型 test helper `waitRemoteCall`（沿用 60 s 墙钟 `waitDialogUntil` 轮询 channel），替换 pull/push/all-tags/force/fetch 提交与 fetch 取消释放共 6 处立即读；取消不写入等 4 个负断言和全部请求/选项/context 断言保留。仅测试改动、独立审核无阻断；定向 4 测试 `-count=50` PASS（11.944 s），Scoop MinGW gcc 16.2 下 `-race -count=3` PASS（8.411 s），vet 通过；run29（`ab65b53`）三平台已 success。首跑完整 `go test ./...` 退出 1（1051.663 s）：`TestCheckoutRemoteUsesDWIM` 的 git 输出被 Windows `runtime error R6016 - not enough space for thread data` 污染，`TestStashSidebarApplyConflictKeepsStashAndDropWorks` 的 `git stash list` 子进程异常退出（日志未带 R6016 文本）；两项隔离 `-count=3` 复跑 PASS（78.468 s），不涉及本次改动。重跑完整 `go test ./...` PASS 832.521 s、0 fail；新 CI run31（`4014139`，含 `0399bfa`）Windows/Ubuntu/macOS 三平台全部 success。
- 2026-12-30 等待稳定性续修（`ab65b53`）：CI run28 macOS CGO=0 的 `TestHistoryDialogTagSubmitAndValidation` 在 `commitObjectProbe` 异步结果尚未返回、“添加标签”仍 disabled 时点击无效；测试现在在轻量/附注/失败分支点击前都等待按钮 enabled，不放宽断言。本地全量中的 `TestCloneDialogRealLocalBareSuccessAddsTabAndRecent` 因 `waitDialogUntil` 120000 次紧凑 Frame 约 16.57s 耗尽预算超时（单独复跑 7.01s PASS）；helper 改为 60s 墙钟预算 + 每轮 2ms 让步。两改均为 test-only、经独立审核，随后本地全量 `go test ./...` PASS 633.625s、0 fail。
- 2026-12-30 CI 时序 flake 修复：GitHub Actions run24（Ubuntu）的 `TestRemoteManagerDialogListsRedactedAndAddsRemoves` 在 toast “已添加远端 backup” 提前满足 `HasText("backup")`、而远端列表尚未异步重载出按钮时继续点击，现在改为等待可见的“删除远端 backup”按钮；run25（Windows）的 `TestStashSelectionLoadsDetailAndDiff` 在点击 `new.go` 后仍可能看到旧 `main.go` 的 “Old text”，并把晚到 `main.go` 请求当最后一条，现在让 fake diff 内容按路径区分、等待 `Old text` 字段真实显示 `new.go` 内容并只记录 `new.go` 请求。均为 test-only 修复（`e0b54c9`、`cfab76b`），不修改产品代码；run26 三平台 success。
- 2026-12-30 真机 merge 冲突错误文案修复：Git 2.52 将 merge 冲突说明写到 stdout 而 stderr 为空，执行器误将冲突判为普通 `ErrGit`，合并对话框只显示 `git merge failed (exit 1)`。现在分类仍只读 stderr，仅在结果为 `ErrGit`、操作属冲突类且 stdout 有明确冲突标记时升级 `ErrConflict`；stdout 只并入脱敏诊断并与 stderr 共享 64 KiB 上限（截断提示计入、仅在末尾一次）。回归覆盖 tls/ssl/index.lock 文件名误判、stderr 认证优先、stdout 脱敏、仅 stdout/双流超限/恰好 64 KiB 边界及真实 merge 的 `ErrConflict`/可读文案。
- 2026-12-30 复核修复：History 提交图自绘误用窗口坐标（图形被行裁切而不显示），改为按 `ui.Box.Draw` 回调的 rect 偏移绘制并新增像素级回归；Search 结果长作者名在 34 px 行高内换行，为作者列加 `SingleLine` 并新增布局回归；Tester 截图生成前将指针移到中性区并预选 `main.go`，连续两次重新生成 10 张 PNG 哈希一致（见 `docs/acceptance/parity/README.md`）。以上是提交 `889fbd3` 后未提交的工作树改动。

## [0.0.1] - 2026-12-28

### Added

- 仓库初始化：项目命名 Lithe，确定“轻盈、原生、不卡顿的 Git 桌面客户端”定位。
- MIT License、README、CHANGELOG。

[Unreleased]: https://github.com/lishuangquan1987/lithe/compare/v0.0.1...HEAD
[0.0.1]: https://github.com/lishuangquan1987/lithe/releases/tag/v0.0.1
