# mygo-antdesign Issue 草稿：Modal 无法禁用 footer 按钮

**标题：** `feat(Modal): allow disabling confirm/cancel while an action runs`

## 现象与期望

`ant.Modal` 没有禁用 footer 主按钮的选项；Lithe 在写操作进行中需要禁用
“创建/删除/丢弃”等按钮并保持对话框打开。期望 Modal 可给确认按钮绑定
Disabled 信号并保留 ant 外观。

## 最小复现

打开 `ant.Modal`，在 `ModalOnOk` 后启动异步写入；当前没有公开选项能让
Modal 的 footer OK 按钮在 busy 信号为真时禁用，用户可再次触发 OnOk。

## 版本与环境

- Go 1.27.3，Windows amd64。
- MyGo `v1.0.0-beta.14`，mygo-antdesign
  `v2.0.1-0.20261228133457-27204d15a4ac`。

## 实际影响

Lithe 的创建分支与破坏性确认对话框需要防重复提交；当前用 MyGo
`ui.DialogBase` + `ant.Button.Disabled` 实现，错误详情仍用 ant.Modal。
未修改库源码。提交前搜索上游重复 Issue；本文件是待提交草稿。
