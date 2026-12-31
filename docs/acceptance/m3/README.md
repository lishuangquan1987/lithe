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
