# M1 真机/人工验收状态

日期：2026-12-29。环境：Windows 11 amd64，会话未锁定，CUA capabilities 报告
`accessibility`、`screenRecording`、`systemInput` 可用。

## 已完成

- `go tool mygo build` 成功，产物为
  `build/windows-amd64/Lithe.exe`（约 16.5 MB）与安装器。
- 用 `tools/benchrepo` 创建了 30 提交、2 分支、5 个工作区改动、1 MiB
  二进制的临时验收仓库；也实跑了完整规模的生成器（10k 提交、300 分支、
  2k 工作区文件、20 MB 二进制，约 22.7 s）。
- 在真实 10k 仓库上测得了 `BenchmarkLoadMetaReal` 约 2.59 s/次和
  `BenchmarkLoadLog400Real` 约 725 ms/次；两项都高于 M1 预算，已如实写入
  `docs/performance.md` §6.4，不能标记性能达标。
- `docs/acceptance/m1/` 的六张截图来自 `ui.NewTester`，是视图验收图；历史
  截图使用经 `layoutGraph` 生成的行数据。

## 本轮未完成

- 通过 CUA 打开新建的 `Lithe.exe` 时，两次在写入
  `%USERPROFILE%\\.dsh\\profiles\\desktop\\cua-permissions.lock` 处超时，
  没有创建窗口，也没有向用户窗口发送输入。因权限桥未授予对新应用的访问，
  未用 shell 启动界面绕过。
- 因此下列真机检查仍未执行：实际窗口打开仓库与完整用户旅程、滚动帧统计、
  冷启动到首帧、空闲 CPU、20 MB 二进制打开、网络断开/取消表现、2k 文件/
  监听风暴、文件监听在不同平台的差异、亮/暗系统外观切换。
- `docs/performance.md` §6.2 的复选框继续保持未勾选；M1 roadmap 不从本
  计划自动勾选。`tools/benchrepo` 的 10k 仓库只证明生成器可运行，尚未
  成为一次真机性能记录。

待桌面访问恢复后，按 `docs/performance.md` §6.2 与计划任务 21/22 逐项执行，
将实测环境和数字写回 `docs/performance.md` 后再做最终交付门。
