# Changelog

本项目的所有重要变更都会记录在此文件。

格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### Added

- 项目文档：产品设计、架构设计、性能设计、路线图、开发指南（见 `docs/`）。
- 设计补充（2026-12-29）：新增数据模型、交互规格、持久化设计三份文档；架构补充文件监听与 3 s 可配置去抖/最大等待、仅当前仓库监听、切换仓库立即刷新、命令超时与并发上限、进行中操作状态检测、配置隔离与安全边界、提交图算法精确化；明确只支持 Git（不含 Mercurial/SVN）；补充忙碌与等待反馈规范（点击 1 帧反馈、>150 ms 顶栏任务名、骨架与 pending、禁止阻塞式进度弹窗）；修正图标方案、性能规则条数、界面语言与术语、版本号等不一致。
- 确定 UI 组件库为 **mygo-antdesign v2**（Ant Design 风格，紧凑密度，主题修订重建根视图）；文档补充组件库约定、版本固定方式与已知接入注意事项。
- 基于 MyGo 原生 UI 的最小可运行骨架，应用名与标识符更新为 Lithe。
- 无窗口视图测试 `TestWelcomeView`。

### Changed

- M1 implementation decisions（2026-12-29）：所有写操作无论成功失败返回后只递增一次 `refreshRev`；输出限额明确为诊断 stderr 64 KiB、结构化 `status`/`log` 16 MiB（超限以 `ErrGit` 失败，不截断解析）、diff/blob 每侧 2 MiB；`git log` 使用 `-z` 的 NUL 字段、每条固定 12 字段与 `--decorate=full`；工作区监听改用 `fsnotify v1.10.1` 并显式递归（三端共用 10,000 目录上限，超限或失败降级）；`RepoInfo` 增加 `CommonDir`，`Meta` 增加排序后的 `Remotes`；所有 git 调用设置 `GIT_LITERAL_PATHSPECS=1`，`GitError` 增加 `ErrBranchUnmerged` 与可选 `LockPath`/`Version`；`FileDiff.Key` 保持文件身份，差异缓存键为 `{RepoGen, Rev, FileDiff.Key}`；M1 主题在启动时解析（`system` 读取启动时亮暗，切换需重启；实时跟随依赖 MyGo 上游信号，移到 M2，不用轮询）；分栏信号改用 `float32`（侧栏 DIP，History/Working Copy 为 0–100 百分比，配置仍为 `float64` 分数并在边界换算）；固定 `mygo-antdesign` 与 `fsnotify` 依赖版本。

## [0.0.1] - 2026-12-28

### Added

- 仓库初始化：项目命名 Lithe，确定“轻盈、原生、不卡顿的 Git 桌面客户端”定位。
- MIT License、README、CHANGELOG。

[Unreleased]: https://github.com/lishuangquan1987/lithe/compare/v0.0.1...HEAD
[0.0.1]: https://github.com/lishuangquan1987/lithe/releases/tag/v0.0.1
