# R54 依赖升级与跨平台夹具复核

## 范围与版本

2027-01-01 再次续接时，原交接中的 R52 工作树、计划和日志在当前机器上已不存在；
本文件记录以真实提交 `9b084bf4cecbbc87f8e516a1e4565ec0cce7b2af` 为准的重做及
`f4077a985df79940c46c4012ecd50ad90beb4a85` 的文档校正，不覆盖旧交接事实。

- 依赖提交 `9b084bf`：`chore(deps): upgrade mygo-antdesign to v2.0.3`，已推送。
  `go.mod` 最小直接要求为 MyGo `v1.0.0-beta.19` 和 ant `v2.0.3`；解析依赖含
  `klauspost/compress v1.20.5`。`go.sum` 保留旧版本摘要仅为校验记录，不代表选中。
- 更新了测试 API 的 `Tester.Access` → `Tester.AccessAll`，用 `RoleSplitter`、`Value`
  和 `Bounds.Center` 读取 Stash 分栏值。没有为此重写生产界面、改变应用主题、接入系统亮暗跟随。
- `f4077a9`：`docs: align dependency and theme notes with the upgrade`，只改当前
  README、相关 docs 与路线图，不勾新功能，不改历史计划中的旧版本测量环境。
  MyGo `Theme()`、`SetThemes()`、`Preferences()` 在 beta.14 已有；`ant.Apply` 仍调用
  `SetTheme`，还不能以本次升级声称实时外观跟随已完成。

## 验证与限制

- 在 `9b084bf` 的隔离树运行 `GOFLAGS=-mod=readonly go tool mygo vet .`，退出 0。
  依赖迁移已由只读独立审核检查锁文件和测试 API；文档另经独立审核，初版所列旧口径已补改。
- `%TEMP%\lithe-r53-evidence\upgrade-main-smoke.txt`：主题、偏好、设置、Stash 与分支对话框
  8 个顶层测试 **PASS**，包 4.415 秒。`r54-isolated-smoke.txt`：隔离的 7 个通过用例
  **PASS**，包 2.894 秒。这些是定向结果，不是全量全绿。
- 精确提交的全量重试：`%TEMP%\lithe-r53-evidence\r54-exact-full.json` 保留基于先前现有
  测试源码的失败原文。自动解析计 **502 个顶层 PASS、3 个顶层 FAIL、5 个顶层 SKIP**；
  actions 中另含子测和包失败（run 728、pass 719、fail 4、skip 6）。
  `TestDiffBinaryAndMissing/nul_byte_within_probe` 及其父用例失败（NUL 数据被分类为
  Special 而非期望 Text）；`TestSidebarView` 在 Windows 的本地 `lithe-r54-review`
  先前的同一代码隔离轮也失败于点击分支，所以并非仅 macOS 的单平台现象。
- GitHub check runs `53121912152` 在 `9b084bf` 的三个平台均为 failure。公开
  annotations 明确指出 Linux/Windows 的子模块新测试夹具 `commit -qam` 返回 128，
  macOS 另有 `TestSidebarView` 点击错误。运行输出不完整（完整日志需凭据）；
  不声称本地失败与全部 CI 失败逐字一致。后续夹具修复应单列，不归入版本升级提交。
- 早期 `lithe-r53-review` / `lithe-r54-review` 等隔离树用于查错和验证，不作为发布的
  最终源码。当前没有本轮性能调优数据，也没有升级后的真机亮/暗×紧凑完整走查证据。
  真实环境 CUA 只能得到部分无障碍树，截图不稳定，不能当作截图验收。

## 仍需闭环

升级/文档的 GitHub CI 状态与后续提交以实际 API/日志为准。子模块简单更新仍有
服务策略与 UI 加固待处理，分支重命名 UI 工作未发布。不要把这两部分另加到依赖提交；
不要勾整条 M3、撤销既有失败记录或把局部 PASS 写成全部验收完成。
