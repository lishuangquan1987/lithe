# Lithe

**轻盈、原生、不卡顿的 Git 桌面客户端**

[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![MyGo](https://img.shields.io/badge/UI-MyGo%20native-6C4DF6)](https://github.com/egoist/mygo)
[![mygo-antdesign](https://img.shields.io/badge/widgets-mygo--antdesign%20v2-1677ff)](https://github.com/lishuangquan1987/mygo-antdesign)
[![UI](https://img.shields.io/badge/GPU%20native%2C%20no%20WebView-2EA043)](#技术栈)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Status](https://img.shields.io/badge/status-pre--alpha-orange)](docs/roadmap.md)

> Lithe（/laɪð/）：轻盈、柔韧、动作流畅。
> 一个用 Go 和 MyGo 原生 UI 写的跨平台 Git 客户端：保留 SourceTree 那种“打开就能干活”的完整体验，同时把卡顿、假死和状态错乱留在过去。

> **当前状态：Pre-alpha（M1 功能实现完成，验收未完成）**
> M1 日常功能以及 Search、远端管理、设置、克隆、Git Flow 等 SourceTree parity 功能面已落地。2027-01-02 已向正式 `main` 合入打开仓库/作者身份等待反馈与 Git Flow 后台刷新等待提示；随后 `d413de4` 将 MyGo 升级到 `v1.0.0-beta.20`，采用上游布局修复（[issue #5029](https://github.com/egoist/mygo/issues/5029)、[PR #5030](https://github.com/egoist/mygo/pull/5030)、[PR #5037](https://github.com/egoist/mygo/pull/5037)），修复了 `28543c1` 中 `TestHunkPatchErrorRetries` 的偶发重试失败（升级后本地压力 4800 pass / 0 fail，未再复现；全量 764 pass / 0 fail / 6 skip、无 DATA RACE，独立审核通过）。该提交真实 CI [run 53316934005](https://github.com/lishuangquan1987/lithe/actions/runs/53316934005) 最终 completed/failure：Ubuntu、Windows 成功，macOS job 被取消、未产生运行结果，不能记为三端全绿；同一份 Go 代码的文档提交 `9ebfce1` 的 [run 53319396203](https://github.com/lishuangquan1987/lithe/actions/runs/53319396203) 随后 completed/success（Ubuntu 含 race、Windows、macOS），补足了 macOS 覆盖。2026-12-30 的真实 10k 仓库复测中，首屏加载仍高于[性能预算](docs/performance.md)，真机人工验收也未完成，因此 M1 退出标准尚未达成；详见[路线图](docs/roadmap.md)、[验收状态](docs/acceptance/m1/manual-status.md)与[更新日志](CHANGELOG.md)。

---

## 为什么是 Lithe

市面上并不缺 Git 客户端，缺的是**快且稳定**的那一个。Lithe 从第一天起就围绕三件事设计：

- **原生渲染，不背浏览器**：界面由 MyGo 直接绘制在 GPU 上（Windows 用 D3D11，macOS 用 Metal，Linux 用 OpenGL），没有 WebView、没有 Electron、没有 Node 运行时。单个二进制、秒开、低内存。
- **Ant Design 设计体系**：控件统一来自 [mygo-antdesign v2](https://github.com/lishuangquan1987/mygo-antdesign)。设计 Token、亮/暗主题、**紧凑密度**（13px 字号，适合信息密集的开发者工具）、统一中文文案与完整的反馈/弹层/表单控件，让 Lithe 看起来、用起来都像一把顺手的现代桌面工具。
- **引擎用真正的 Git**：所有仓库操作都调用本机 `git`，不自己重写对象库。行为与你终端里的 git 完全一致，兼容 hooks、各种配置、凭据助手与最新特性。
- **界面线程永不做慢活**：状态、日志、差异、网络操作全部在后台执行，可取消、有代际校验、不会把过期结果画到屏幕上。

## 我们想解决的痛点

| 常见困扰 | Lithe 的做法 |
|---|---|
| 启动慢、内存占用高 | 纯 Go 原生 UI，无 WebView 进程；空闲时零绘制、零轮询 |
| 操作时界面假死 | 所有 git 调用在工作线程执行，UI 线程只读状态、画界面 |
| 大仓库列表滚动卡顿 | `ui.List` 虚拟化列表 + 固定行高，只构建可见行 |
| 提交图加载慢、连线乱 | 一次 `git log` 批量取数，O(N) 泳道布局，只画可见行 |
| 刷新风暴、状态闪烁 | 文件监听去抖 + 读取串行合并 + 过期结果按代际丢弃 |
| 特殊文件名导致解析错误 | 全部使用 `-z` / 机器可读格式，不做行文本切分 |
| 网络操作卡死、凭据弹窗阻塞 | `GIT_TERMINAL_PROMPT=0`，后台执行、可取消、错误完整呈现 |
| 误操作代价高 | 破坏性操作二次确认；冲突、错误给出可读原因与下一步 |

详细设计见 [性能设计](docs/performance.md) 与 [架构设计](docs/architecture.md)。

## 设计原则

1. **界面线程零阻塞**：任何可能超过几毫秒的工作都不允许在主线程做。
2. **状态只有一个真相来源**：仓库状态来自 git；刷新只做整份快照替换，不做局部猜测。
3. **慢活可取消**：切换选择、关闭仓库、退出应用时，在途任务立即取消，结果按代际丢弃。
4. **机器格式优先**：解析只依赖 git 的稳定机器输出（porcelain v2、`for-each-ref`、NUL 分隔）。
5. **大对象不进内存**：大文件、二进制、超大 diff 有明确上限和降级展示。
6. **危险操作可预期**：重置、丢弃、删除、强推必须确认，并说清楚会丢失什么。
7. **克制**：不做 IDE、不做托管平台、不重新发明 git。
8. **只做 Git**：不支持 Mercurial、SVN 等其他版本控制，不做跨 VCS 抽象；界面与交互全部围绕 git 设计。

## 核心功能

下表是路线图功能映射；实现状态与最终验收状态以路线图和性能/验收文档为准，不把“已实现”当作“性能与真机验收已通过”。

| 模块 | 能力 | 里程碑 |
|---|---|---|
| 仓库 | 打开本地仓库、最近仓库、克隆、初始化 | M1 / M2 |
| 工作区 | 变更列表、暂存/取消暂存、丢弃、逐文件 diff、提交、修订提交 | M1 |
| 历史 | 提交图、提交详情、变更文件、差异查看、提交过滤 | M1 |
| 分支与标签 | 切换、创建、删除、合并、变基、拣选、重置、回退、打标签 | M1 / M2 |
| 远程 | Fetch、Pull、Push、首次推送设置上游、强制推送（带保护） | M1 / M2 |
| 暂存 | 保存（含未跟踪文件）、应用、弹出、删除 | M2 |
| 体验 | 快捷键、浅色/深色跟随系统、任务反馈、错误详情、冲突处理引导 | M1 / M2 |

完整清单与验收标准见 [路线图](docs/roadmap.md)。

## 技术栈

- **语言**：Go 1.27.3+
- **界面框架**：[MyGo](https://github.com/egoist/mygo) v1 原生 UI（保留式视图 + 细粒度信号，GPU 绘制，`CGO_ENABLED=0`）
- **UI 组件库**：[mygo-antdesign v2](https://github.com/lishuangquan1987/mygo-antdesign)（`github.com/lishuangquan1987/mygo-antdesign/v2/ant`，Ant Design 6.7.2 视觉与 Token；`ant.List` 等列表控件保持 `ui.List` 的虚拟化能力）
- **Git 引擎**：系统 `git` 可执行文件（建议 2.30+）
- **平台**：Windows 10/11、macOS 12+、Linux（GTK3）

> mygo-antdesign v2 当前接入状态：依赖固定为 `v2.0.3`，Lithe 通过 `go.mod` 选用 MyGo `v1.0.0-beta.20`（ant `v2.0.3` 自身 `go.mod` 仍声明 `beta.19`）。此次升级用于采用 MyGo 上游布局修复，不表示系统亮暗实时跟随或全平台真机验收已完成；详见[开发指南](docs/development.md#6-ui-组件库mygo-antdesign-v2)。

## 文档

| 文档 | 内容 |
|---|---|
| [产品设计](docs/product.md) | 定位、目标用户、体验目标、界面信息架构、功能优先级、非目标 |
| [架构设计](docs/architecture.md) | 分层、状态与数据流、文件监听与刷新调度、git 调用规范、并发与超时、解析策略、提交图算法、测试策略 |
| [数据模型](docs/data-model.md) | 共享类型、状态映射与颜色、排序规则、key 约定、错误分类与脱敏、显示格式 |
| [交互规格](docs/interactions.md) | 主窗口与各视图布局、控件行为与可用条件、对话框与文案、快捷键、空/载/错态、选中回落 |
| [持久化设计](docs/persistence.md) | 配置位置与结构、默认值与夹取、原子写、损坏/高版本恢复、启动恢复 |
| [性能设计](docs/performance.md) | 性能预算、卡顿根因与对策、工程硬规则、测量与回归方法 |
| [路线图](docs/roadmap.md) | M0–M3 里程碑、SourceTree 功能对照、技术风险 |
| [开发指南](docs/development.md) | 环境、命令、目录结构、编码约定、提交规范、CI 要求 |
| [更新日志](CHANGELOG.md) | 版本变更记录 |

## 快速开始

```sh
git clone https://github.com/lishuangquan1987/lithe.git
cd lithe

go tool mygo dev      # 热重载运行（原生窗口）
go test ./...         # 无窗口运行视图测试
go tool mygo build    # 打包当前平台
```

MyGo CLI 已通过 `go.mod` 的 `tool` 指令锁定版本，无需单独安装。

## 项目结构

```text
lithe/
├── main.go              # 应用入口、窗口与界面入口
├── main_test.go         # 无窗口视图测试
├── mygo.json            # 应用名称、标识符、版本
├── resources/icon.png   # 应用图标
└── docs/                # 产品、架构、数据模型、交互规格、持久化、性能、路线图、开发文档
```

M1 起将按架构文档 §7 拆分为 `gitx*.go`（git 调用与解析）、`gitgraph.go`（提交图布局）、`ui_*.go`（各界面组件）等文件，纯逻辑不依赖 `ui` 包。

## 路线图

| 里程碑 | 主题 | 状态 |
|---|---|---|
| M0 | 命名、文档、可运行骨架 | ✅ 已完成 |
| M1 | 日常可用的 MVP：工作区、提交、历史、分支、远程 | 🚧 实现完成，验收未完成 |
| M2 | 对齐 SourceTree：暂存、标签、合并/变基/拣选、克隆、搜索 | 🚧 部分已实现（SourceTree parity） |
| M3 | 打磨与发布：跨平台打包、性能回归、无障碍、国际化 | 🗓 计划中 |

## 参与贡献

欢迎 Issue 和 PR。开始之前请阅读 [开发指南](docs/development.md)；提交信息使用 Conventional Commits；涉及界面的改动请附截图，涉及解析与布局的改动请附测试。

## License

[MIT](LICENSE) © 2026 Lithe contributors

---

**English** — Lithe is a light, native, cross-platform Git desktop client written in Go with MyGo's GPU-rendered UI: no WebView, no Electron, and every slow operation runs off the UI thread. It drives your installed `git`, so behavior matches the CLI. The project is in pre-alpha; see [docs/roadmap.md](docs/roadmap.md) for the plan.
