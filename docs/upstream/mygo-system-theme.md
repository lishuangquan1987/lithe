# MyGo Issue 草稿：暴露系统亮暗外观变化

**标题：** `feat(ui): expose system light/dark appearance changes to views`

## 现象与期望

MyGo 窗口默认会随系统亮暗切换主题，但应用调用 `ant.Apply` 后，窗口主题由
`Context.SetTheme` 固定；ant 控件在构建期按主题 Token 计算度量和派生色，
运行时换主题必须重建控件。当前公开 API 没有“系统外观变化”的只读信号，
`Context.WindowHidden` / `Context.WindowActive` 也不包含它。

`ant.WithFollowSystem()` 只叠加强调色、高对比和文字缩放偏好
（mygo-antdesign ADR 0002），并不处理亮暗切换。

期望提供可订阅的系统亮暗状态（命名由维护者决定），让应用在系统切换时
在主线程应用对应主题并重建根视图；不需要轮询，也不依赖平台私有通知。

## 最小复现

```go
view := func() {
    ant.Apply(ant.Light(ant.WithDensity(ant.Compact))) // 内部调用 SetTheme
    ui.Text("theme")
}
// 系统从浅色切换到深色，已构建的 ant 控件不会获得新的派生色；
// 应用也没有公开信号可 Watch 到这次变化。
```

## 版本与环境

- Go 1.27.3，Windows amd64（实测）；macOS / Linux 受影响逻辑相同。
- MyGo `v1.0.0-beta.14`。
- mygo-antdesign `v2.0.1-0.20261228133457-27204d15a4ac`。

## 实际影响

Lithe M1 的 `theme: system` 只能启动时读取当前系统外观并应用，运行中切换
需要重启；不能通过轮询规避（项目性能规则禁止空闲时无意义唤醒）。

## 临时绕过

启动时用当前 `ui.Theme.Dark` 选择 `ant.Light` 或 `ant.Dark`；实时跟随移到
M2，等待上游信号。未修改 MyGo 或 mygo-antdesign 的源码/模块缓存。

提交前仍需在
<https://github.com/egoist/mygo/issues> 搜索重复 Issue，并附上对应版本的
实际运行截图或失败测试；本文件是待提交草稿，不代表已经提交。
