# 依赖升级证据索引

2027-01-01 的 R54 记录以已推送依赖提交 `9b084bf`、文档提交 `f4077a9` 为准；
历史测量与失败永久保留。来源日志位于本机 `%TEMP%\lithe-r53-evidence\`：

| 文件 | 含义 |
|---|---|
| `r54-upgrade-reviewed.diff` | 独立审查的版本要求和测试 API 最小改动 |
| `upgrade-main-vet.txt`、`upgrade-main-smoke.txt` | 主树当时静态检查通过、8 个主题/Stash/设置/分支对话框定向用例通过 |
| `r54-isolated-smoke.txt` | 隔离树的定向指导性回归（先前试验结果） |
| `r54-exact-full.json` | 基于旧测试源码的精确提交全量尝试；原样保留失败，不能标签为全绿 |
| `rename-fixtures-fixed.txt` | 分支 backend 夹具修正后的隔离验证（12 项 PASS） |

这不是全平台真机或性能验收。本机截图能力不稳定；没有完成的完整亮/暗×紧凑
像素走查。系统主题仍按启动配置锁定：框架已有相关 API，而 Lithe 尚未接入。
跨平台夹具另修，不计作依赖升级本身的行为迁移。
