# SourceTree 布局与操作习惯对照

> 状态：需求变更记录，待确认范围后修订 `docs/interactions.md` 与实施计划。
> 目标基准：SourceTree for Windows 3.4.30（本机安装版本，2026-12-29 核对）。

## 需求解释

- **对齐**：窗口区域、控件位置、导航层级、动作入口、菜单/对话框步骤、选择与快捷操作。
- **不照抄**：品牌图标/品牌素材、配色、字体、间距、控件外观。继续使用 Lithe 的
  mygo-antdesign 主题；中文文案按同一操作含义本地化。
- 不能把 SourceTree 的 Ant 皮肤替换成旧式桌面外观；需要复刻的是信息架构和操作路径。

## 已核实的基准行为

以下事实来自 Atlassian 官方说明，不是当前 Lithe 的推测：

1. SourceTree 3.1+ 将 File Status / Log History 放到了左侧 **WORKSPACE**
   分组；Windows 可用 `Ctrl+1`（File Status）、`Ctrl+2`（Log/History）。
   - [Viewing File Status of a Repository](https://support.atlassian.com/sourcetree/kb/viewing-file-status-of-a-repository/)
   - [Viewing Log/History of a Repository](https://support.atlassian.com/sourcetree/kb/viewing-log-history-of-a-repository/)
2. File Status 的暂存操作是文件列表左侧复选框，另外提供 Stage Hunk / Discard
   Hunk；文件状态有排序和按状态过滤。点击一个文件后在 Diff 区查看/处理。
3. Log/History 点击分支、标签、远程分支会跳到图日志；有 All Branches 与
   Current Branch 的选择、Date Order / Ancestor Order 的选择，以及是否显示
   remote branches。点击提交会在下面展开/显示提交详情、涉及文件和差异。
4. 顶栏有 Commit 入口。提交时在 Pending files 面板选择文件、填写提交信息，
   再点击窗口底部 Commit。Push / Pull 会打开选择远程/分支的对话框，确认后
   才运行；不是无对话框地直接推拉当前分支。
   - [Commit, Push, and Pull a repository on SourceTree](https://support.atlassian.com/sourcetree/kb/commit-push-and-pull-a-repository-on-sourcetree/)
5. 3.1 以前的底部 File Status / Log 标签已改为侧栏 WORKSPACE 入口，因此不能
   以旧版底部标签为复刻基准。

`SourceTree` 3.4.30 的完整截图与菜单/禁用状态仍需在获得桌面访问后现场核对；
本机 CUA 申请该应用的访问时授权等待超时，未打开 SourceTree。

## 与当前 Lithe 已实现界面的差距（M1 范围内）

| 项目 | SourceTree 基准 | 当前 Lithe | 结论 |
|---|---|---|---|
| 导航 | 左栏 WORKSPACE 下 History / File Status（不同版本 Location 有变化） | 左栏「历史 / 工作区」 | 语义接近，需按 3.4.30 实际截图对齐名称、层级和点击态 |
| 顶栏 Commit | Commit 是主工具栏入口 | 顶栏没有 Commit；提交按钮在下方提交框 | 需加入主工具栏 Commit 入口并重新定义提交面板的交互 |
| Push | 先选本地/远程分支，再确认 | 直接选择策略后 `git push` / `git push -u` | 需对话框化，不能用一键直推 |
| Pull | 先选远程仓库/分支，再确认 | 直接对当前上游 `git pull --no-edit` | 需对话框化 |
| History 范围 | All Branches / Current Branch 可选，默认图日志覆盖全部相关分支 | 每次只显示一个选中引用 | 需加全分支图日志模型和切换控件；当前 `LogModel.Ref` 单一来源不够 |
| History 顺序 | Date Order / Ancestor Order | 固定 `--topo-order` | 需增加排序选择与对应命令/布局输入 |
| 远程分支显示 | 有 Show Remote Branches 开关 | 无 | 需添加持久/会话开关和 log 选择 |
| File Status | 复选框暂存、Stage Hunk / Discard Hunk、状态过滤/排序 | 复选框暂存/取消，逐文件 diff；无 hunk 操作、过滤/排序 | 至少界面需对齐；hunk 操作需要新 diff 数据层能力，已超出旧 M1 |
| 提交框 | 在文件状态 Pending files 下方 | 在文件列表下方，语义接近 | 位置/文案/按钮需对齐 3.4.30 截图 |
| 品牌与配色 | SourceTree 旧式桌面视觉 | ant 主题、紧凑密度 | **保持 Lithe 风格**，不复制品牌 |

## 范围缺口：完全复刻会带入原 M2 能力

SourceTree 主界面和右键菜单自然包含 Merge、Stash、Tag、Reset、Rebase、
Cherry-pick、hunk staging 等。当前计划只做 M1，以上多为 M2。若要求
「完全复刻」同时覆盖所有操作入口，必须把这些能力提前或拆成明确的
SourceTree Parity 里程碑；不能让按钮看起来存在但行为为空。

可选范围：

- **A. 仅对齐当前 M1 可见界面与操作路径**：仍只保留 Fetch/Pull/Push/Branch/
  Refresh；未实现的 M2 功能不显示。该选项仍需要做顶栏 Commit、Push/Pull
  对话框、History 控制项和 File Status 组织。
- **B. UI 与交互完全对齐 SourceTree 3.4.30，功能同步补齐**：将 M2 的
  Merge/Stash/Tag/Reset 等操作入口、对话框与行为提前，范围显著扩大。
- **C. 先按 A 返工布局，B 另立计划**：当前里程碑先修正外壳与现有功能入口，
  同时建立 SourceTree parity 差异矩阵和后续计划。

在用户确认范围前，不继续把当前界面截图当作最终 UI 验收，也不改现有行为测试
使其迁就旧布局。视觉层可保留已完成实现；操作语义变化需先更新
`docs/interactions.md`、`docs/data-model.md`、计划与测试用例。
