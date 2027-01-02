# M3 验收与证据

## 2027-01-01 最近提交信息历史（第46轮）

`commit-options-recent-light.png`、`commit-options-recent-dark.png`（1080×700）
是 MyGo `ui.NewTester` **进程内渲染**，**不是真机截图/CUA**，两主题都使用应用的
`ant.Compact` 紧凑密度（`themeToken`）。

截图夹具在构造 app 前把三条最近提交信息放进 `cfg.RecentCommitMessages`，等文件
状态与作者身份渲染后点击“提交选项…”打开菜单。人工查看 light/dark 两图：菜单
可见原有“修改最后一次提交 / 立即推送变更”、“套用提交模板…”（第47轮已重生成）、
最近三条消息（标签把换行压平并截断）和“清除最近提交信息”。

这组图只是**菜单视觉**证据，不证明点击菜单项回填、清除不清草稿、提交成功记录/
失败不记、持久化或跨标签行为；这些由 `commit_history_test.go`、`config_test.go`
与 `app_test.go` 中的断言覆盖。截图用临时 env-gated 生成测试产生后已删除，不进入
默认测试集合；没有重跑真机或真实关窗。

## 2027-01-01 更新：提交模板读取与套用（第47轮）

上列同一对 PNG 已重新生成以包含“套用提交模板…”菜单项；仍为 1080×700、
`ui.NewTester` 进程内渲染、light/dark 紧凑密度，**非真机/CUA**。截图只证明菜单
可见、不证明模板保存/加载/套用。模板的异步读取（`git config commit.template`、
相对仓库根、64 KiB 上限、stripspace 去注释/空白）、空草稿套用、非空草稿与加载
期间输入不覆盖、旧仓库异步结果不串台、未配置/空模板/错误提示由
`commit_template_test.go` 自动化测试覆盖；未重跑真机或真实关窗。

## 2027-01-01 提交签名状态展示（第48轮）

`commit-signature-light.png`、`commit-signature-dark.png`（1080×700，63603 / 64672B）
是 MyGo `ui.NewTester` **进程内渲染**，**不是真机截图/CUA**；两主题都使用应用的
`ant.Compact` 紧凑密度（`themeToken`）。临时 env-gated 生成器在构造 app 前预置
带作者/提交者姓名与邮箱的 History 日志，选中一条签名详情为 `SignatureGood` 的提交
（签名者 `Ada Lovelace <ada@example.invalid>`，指纹为示意 SHA256）。

人工查看两图：History 提交详情的“日期”行右侧显示绿色“签名： 签名有效”，作者/提交者
邮箱完整，签名并入日期行、没有额外挤压下方文件列表。**这只是详情状态行视觉证据**；
Tooltip 未在无鼠标截图中展开，签名者/指纹摘要由 `TestSignatureSummary` 覆盖，实际
Git `%G?` 的 N/G/B/U 与无 allowedSignersFile 的 Unverified 读取、以及
`log.showSignature=true` 配置隔离由 `commit_signature_test.go` 的真实 Git 测试
覆盖，界面读取该字段由更新后的 `TestHistoryCommitDetail` 覆盖。截图用临时生成
测试产生后已删除，不进入默认测试集合；没有重跑真机或真实关窗。更早的
`docs/acceptance/m1` 与 `docs/acceptance/parity` 图来自旧构建，保持历史证据原样，
未在本轮整体重生成（本轮重生成 M1 会一并带入其它历史 UI 差异）；它们没有本轮新增
的“日期”行签名状态。

## 2027-01-01 Git LFS 指针提示（第49轮）

`git-lfs-pointer-light.png`、`git-lfs-pointer-dark.png`（1080×700，79252 / 80732B）
是 MyGo `ui.NewTester` **进程内渲染**，**不是真机截图/CUA**；两主题都使用应用的
`ant.Compact` 紧凑密度（`themeToken`）。临时 env-gated 生成器预置带作者/提交者邮箱的
History 日志，选中 `model.bin` 的提交差异；假 `loadFileDiff` 返回旧/新均为
`DiffText`、两个合法 Git LFS pointer（不同 oid/size）且 `LFSPointer=true`。

人工查看两图：diff 顶部有橙黄色警告“Git LFS 指针：差异的一侧或两侧是 Git LFS 指针
文本，不是文件的实际内容。获取内容请使用 git lfs（例如 git lfs pull）。”；下方仍
显示旧/新 pointer 文本差异、路径与状态。**这只是 diff 提示视觉证据**；真实内容识别
（`.bin` 小 pointer、index/object/commit 旧新 side、NUL 实际二进制侧、普通小 `.bin`
不误报）由 `lfs_pointer_test.go` 的真实 Git 测试覆盖，文本 pointer 保留 diff/hunk 与
二进制 pointer side 的界面由 `TestDiffViewShowsLFSPointerHint` 覆盖。生成器用后已删，
不进入默认集合；旧 `docs/acceptance/m1`、`parity` 图保持历史原样，没有重跑真机。

## 2027-01-01 跟随系统无障碍偏好（第50轮）

`system-accessibility-light.png`、`system-accessibility-dark.png`（1080×700，
71800 / 71153B）是 MyGo `ui.NewTesterWith` **进程内渲染**，**不是真机截图/CUA**。
临时 env-gated 生成器在未建 Tester 前设 `Theme=light/dark`、
`FollowSystemPreferences=true`，并以 `TesterOptions{Preferences}` 注入
`HighContrast=true`、`TextScale=1.25`、`Accent=#7c3aed`；加载外壳后打开设置弹窗。

人工查看两图：设置弹窗“外观”下显示**已勾选**的“跟随系统无障碍偏好”复选框及说明；
文字比紧凑基线放大、主色为注入的紫色、边框/次要文字对比增强，浅/深底色正确。
截图只是该开关的视觉证据；默认关闭不跟随、开启后的 Border/FontSize/Accent 变化由
`TestThemeTokenFollowsSystemPreferences` 覆盖，配置加载/保存与无障碍树 Checked 状态
由 `TestLoadConfigFollowSystemPreferences`、`TestSettingsDialogSavesAndAppliesConfig`
覆盖。该开关只叠加系统强调色/高对比度/文字缩放，不跟随亮暗，保存后需重启生效；减少动态效果验证、
无障碍审查等其余 M3 项仍未完成。生成器用后已删，不进入默认集合；旧
`docs/acceptance/m1`、`parity` 图保持历史原样，没有重跑真机。

## 2027-01-01 子模块状态只读展示（第51轮）

`submodule-status-light.png`、`submodule-status-dark.png`（1080×700，54184 / 54995B）
是 MyGo `ui.NewTester` **进程内渲染**，**不是真机截图/CUA**。临时 env-gated 生成器用
screenshot 外壳 fixture 的 `Meta.Submodules` 注入 `vendor/lib`（已同步）、
`vendor/uninitialized`（未初始化）、`vendor/modified`（提交不一致），提交 OID 为示意
`a…`/`b…`/`c…`（仅测试夹具，界面不显示 OID）；折叠分支/标签/远程/贮藏分组，让
“子模块”段在首屏可见。

人工查看两图：sidebar 底部“子模块”分组显示三条只读行 `路径 · 状态`，浅/深色均单行
清晰、无“更新/初始化”按钮。**只是只读状态展示的视觉证据**；四类状态解析与畸形拒绝由
`TestParseSubmoduleStatus` 覆盖（包括路径以 ` (copy)` 结尾、冲突全零 OID 占位）；
`TestParseSubmodulePaths` 覆盖 `.gitmodules` 的 NUL 记录与 `submodule.*.path` 筛选，
`TestReadSubmodulesSkipsGitWithoutGitmodules`（用不存在的 git 可执行文件）证明无
`.gitmodules` 不启子进程；真实 Git 顶层 clean→deinit 且带括号路径的读取由
`TestLoadMetaReadsSubmodules` 覆盖；sidebar 行/过滤/点击、右键不改变
`sidebarPick` 或 History 引用由 `TestSubmoduleSidebarRowsAndFilter`、`TestSidebarView`
覆盖（允许默认文本复制菜单，不允许应用自定义菜单项）。本轮**未实现子模块更新**，
不勾整条 M3 子模块项；Tester 进程内渲染，无真机；旧 `docs/acceptance/m1`、`parity` 图
保持原样；生成器用后已删，不进入默认集合。
