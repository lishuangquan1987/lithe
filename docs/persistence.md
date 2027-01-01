# 持久化设计

> 本文定义 Lithe 的本地配置：存在哪里、存什么、怎么写不坏、坏了/旧了怎么办。实现放 `config.go`，不依赖 `ui`。
> 最后更新：2026-12-29 · 状态：M0 设计稿

## 1. 文件位置

| 平台 | 目录 | 配置路径 |
|---|---|---|
| Windows | `%AppData%\lithe`（`os.UserConfigDir()`） | `%AppData%\lithe\config.json` |
| macOS | `~/Library/Application Support/lithe` | `~/Library/Application Support/lithe/config.json` |
| Linux | `$XDG_CONFIG_HOME/lithe` 或 `~/.config/lithe` | `$XDG_CONFIG_HOME/lithe/config.json` |

- 目录不存在时在首次写入前用 `os.MkdirAll(dir, 0o700)` 创建。
- 覆盖用：若设置了环境变量 `LITHE_CONFIG_DIR`，配置目录改为该路径。单元测试与开发调试用它隔离，不污染真实配置。
- 窗口几何（位置/尺寸）由 MyGo 的 `WindowOptions.StateKey: "main"` 自行持久化（框架数据目录），**不写入本配置**。分栏比例、侧栏宽度等由本配置负责，两者不重叠。
- 不写系统注册表、不写 `.git`，不保存任何凭据。

## 2. 结构

```json
{
  "version": 1,
  "recentRepos": ["/home/me/work/lithe", "/home/me/work/demo"],
  "lastRepo": "/home/me/work/lithe",
  "openRepos": ["/home/me/work/lithe", "/home/me/work/demo"],
  "historyShowRemote": true,
  "historyOrder": "date",
  "theme": "system",
  "followSystemPreferences": false,
  "diffLayout": "split",
  "sidebarWidth": 260,
  "historySplit": 0.45,
  "workcopySplit": 0.48,
  "recentCommitMessages": ["feat: remember recent messages", "fix: older message"],
  "watch": { "debounceMs": 3000, "maxWaitMs": 15000 }
}
```

| 字段 | 类型 | 默认 | 约束 / 语义 |
|---|---|---|---|
| `version` | int | `1` | 配置结构版本；当前只接受 `1` |
| `recentRepos` | []string | `[]` | 最近仓库，MRU：最新在前，去重（按 `filepath.Clean` 后字符串相等），最多 10 条 |
| `lastRepo` | string | `""` | 上次成功打开的仓库根目录；空表示启动进欢迎页 |
| `openRepos` | []string | `[]` | SourceTree parity 页签恢复：经过清理/去重（`filepath.Clean` 后比较）的仓库根，按保存顺序最多 20 条；空时旧配置仍可用 `lastRepo` 单页签恢复。启动时逐个预检，失效路径跳过提示并移除，不能打开的不阻塞其余页签。修改/关闭页签即时写配置。 |
| `historyShowRemote` | bool | `true` | History 的“显示远程分支”开关持久化；缺失的旧配置取默认 true；请求 query 数据见交互 §5.1。 |
| `historyOrder` | string | `"date"` | `date`（日期排序）/ `ancestor`（祖先排序）；非法值回默认。历史作者过滤与滚动位置不持久化。 |
| `theme` | string | `"system"` | `system` / `light` / `dark`。M1 在启动时按该值应用一次：`system` 读取当时的系统亮暗，`light`/`dark` 为固定值；运行中不跟随系统变化、不轮询，修改后需重启生效。手动切换界面在 M2 提供，M1 修改需编辑配置。实时跟随系统亮暗依赖 MyGo 上游提供外观变化信号，移到 M2。 |
| `followSystemPreferences` | bool | `false` | 开启后启动应用主题时调用 `ant.WithFollowSystem()`，叠加桌面强调色、高对比度与文字缩放；不提供系统亮暗实时跟随，改后需重启 Lithe。缺失/类型错误取默认 false。 |
| `diffLayout` | string | `"split"` | `split` 并排 / `unified` 统一；用户切换后立即记录 |
| `sidebarWidth` | float64 | `260` | DIP，夹取到 `[180, 480]` |
| `historySplit` | float64 | `0.45` | History 视图上方提交列表占比，夹取到 `[0.25, 0.8]` |
| `workcopySplit` | float64 | `0.48` | Working Copy 视图左侧文件/提交区占比，夹取到 `[0.3, 0.75]` |
| `recentCommitMessages` | []string | `[]` | 最近成功提交信息，MRU：最新在前；每条 `TrimSpace` 后按整串去重，空白丢弃，最多 8 条。跨重启保留；只存已成功提交的信息，不是提交草稿。 |
| `watch.debounceMs` | int | `3000` | 监听尾部去抖毫秒；`0` 关闭监听；其余夹取到 `[500, 30000]` |
| `watch.maxWaitMs` | int | `15000` | 自首个事件起最长等待毫秒；夹取到 `[1000, 120000]` 且不小于 `debounceMs`（`debounceMs=0` 时忽略） |

- 字段名固定小驼峰，与 Go 结构体 `json` tag 一致。实现用 `encoding/json`；**未知字段忽略**，**缺失字段取默认值**。
- 配置只存上面这些；不存选中项、滚动位置、提交信息草稿、历史过滤词等会话状态。
  `recentCommitMessages` 存的是已成功提交过的完整提交信息（本机历史），当前草稿
  仍只在内存、按标签隔离。
  多页签只在 `openRepos` 持久化**打开过的页签集合/顺序**与 `lastRepo`；每页的提交
  草稿、筛选、selection 仅存在内存。`cloneConfig` 必须深拷贝 `OpenRepos`、
  `RecentRepos` 与 `RecentCommitMessages`（parity 计划任务 2 的并发测试），
  不要与后台保存器共享可变切片。
- `sidebarWidth` 为 DIP；`historySplit`/`workcopySplit` 是 0–1 的 `float64` 分数（不是百分比）。应用层分栏信号为 `float32`：侧栏仍为 DIP，两个比例在界面上用 0–100 百分比；只在启动读取配置时乘 100、拖动结束写配置时除 100，不把 0.45 直接传给 `ui.SplitPercent`。
- JSON 文件不写注释；修改方式 M1 为手动编辑（关闭应用后编辑）或由应用写入，M2 提供设置界面。

## 3. 读：加载与校验

启动时（`mygo.App.WhenReady` 之前，尚无界面线程）同步读取一次，得到内存中的 `Config`：

1. 文件不存在 → 全默认值，不创建文件（等首次写入再落盘）。
2. 读取失败 / JSON 语法错误 / 顶层不是对象 → 把原文件重命名为 `config.json.bak-<YYYYMMDD-HHMMSS>`（同目录；失败则忽略重命名），使用默认值，并在界面就绪后显示一次 `Message` 提示“配置文件损坏，已重置（旧文件已备份）”。
3. `version < 1` 或缺省 → 按 `version=1` 读取（缺省字段取默认）。
4. `version > 1`（更新版本的应用写的文件）→ 同上备份后使用默认值，提示“配置文件来自更新版本的 Lithe，已备份并重置”，不尝试猜测。
5. 逐字段做类型与范围校验：类型不符用默认值；数值越界按上表夹取；`diffLayout`/`theme` 非法值用默认值。**校验永不失败**（单个坏字段不影响其他字段）。
6. `recentRepos` 清理：去除空串与重复项，截断到 10 条。启动时**不**对所有最近仓库执行 git 校验（避免启动变慢）。`recentCommitMessages` 同样 `TrimSpace`、去空串与重复项、保序截断到 8 条。
7. 启动恢复：`lastRepo` 非空时按正常打开流程尝试打开（`git --version` 预检 + 仓库预检 + 进入主界面 + 立即刷新）。打开失败：不进入主界面，回欢迎页并提示原因（`ErrUnsafeRepo`、`ErrGitMissing`、`ErrGitOld` 用错误 Modal）。其中仅“路径不存在”或 `ErrNotRepo`（不是工作区/裸库）时把该路径从 `recentRepos` 移除、`lastRepo` 置空并立即保存；可修复错误（`ErrUnsafeRepo`、`ErrGitMissing`、`ErrGitOld`）保留 `recentRepos` 与 `lastRepo`，用户修复后可直接再次打开。
8. 主题在启动构建根视图前解析一次：`theme: system` 读取当时的系统亮暗并选择 `ant.Light`/`ant.Dark`，`light`/`dark` 直接使用固定主题，随后在根视图 `ant.Apply` 一次。运行中不重新读取、不设置定时器；改 `theme` 配置后需重启。仅当 `followSystemPreferences:true` 时在根视图 token 上追加 `ant.WithFollowSystem()`，它只叠加强调色/高对比度/文字缩放偏好，不提供亮暗变化通知，不用它或轮询来跟随系统；该开关在启动时读取，改值需重启。

**手动点击最近仓库**：同样走打开流程；失败时留在欢迎页并显示原因。若目录已不存在，`Message` 提示“仓库路径不存在：<path>”，该行保留，用户可通过行尾移除按钮删除。

## 4. 写：时机、合并与原子性

**触发时机**（均为低频事件）：

- 成功打开/切换仓库：`lastRepo` 更新，仓库加入 `recentRepos` 头部（已存在则移到头部）；
- 成功提交后记录最近提交信息：每条成功提交信息（含 amend 与立即推送路径的提交阶段）
  移到 `recentCommitMessages` 头部、去重并截到 8 条；提交失败不记录。只在 UI 线程
  更新快照并发给保存器（延迟合并写），切换标签后才完成的提交也记录到全局历史。
- 从最近列表移除某仓库（若是 `lastRepo` 则同时清空）；
- 拖动侧栏宽度、History 上下分栏、Working Copy 左右分栏**结束**（拖动过程中只更新信号，不写盘）；
- 切换并排/统一差异布局；
- 启动恢复失败后的清理。

**写路径**：

1. 主线程（事件处理器 / `Watch` apply）只更新内存快照并把新快照发给保存器；**不做磁盘写入**。
2. 保存器是单个后台 goroutine：收到快照后 300 ms 合并窗口（期间新快照覆盖旧快照，只保留最新），然后串行执行一次原子写。
3. 原子写：`json.MarshalIndent(cfg, "", "  ")` → 写同目录临时文件 `config.json.tmp-<pid>` → `file.Sync()` → `file.Close()` → `os.Rename(tmp, config.json)`。临时文件与目标同目录以保证同文件系统重命名。失败时删除临时文件；写盘失败不弹模态框（不打断用户操作），仅在开发者 stderr 记录一次。
4. 退出：应用退出前尽力同步落盘一次最新快照（等待上限 500 ms）；超时或失败不影响退出。因为每次变更后 300 ms 内就会写盘，退出时通常无待写数据。

**多实例**：M1 单窗口、无单实例锁；两个 Lithe 进程同时写配置时是“各自原子写、后写覆盖”，文件不会损坏（临时文件 + rename），不保证字段级合并。

## 5. 写盘失败与只读场景

- 配置目录不可写（权限、只读介质）：打开仓库、拖动分栏仍正常工作，只是重启后不保留；不反复弹错，仅在 stderr 记录。
- 磁盘满导致临时文件写一半：`Rename` 不会发生，原 `config.json` 保持不变。

## 6. 测试要求

- 临时目录（`LITHE_CONFIG_DIR` 或注入目录）覆盖：默认值、未知字段忽略、缺失字段补默认、越界夹取、版本过高备份重置、损坏 JSON 备份重置、`recentRepos` 去重截断、原子写后文件内容正确且无残留临时文件、启动 `lastRepo` 失效时的清理结果。
- 解析/夹取/序列化是纯函数，无需窗口与 git。
