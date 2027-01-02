# mygo-antdesign Issue 草稿：TextInput 无法聚焦内部输入框

**标题：** `bug(TextInput): ant.TextInput returns an unfocusable outer element`

## 现象与期望

`ant.TextInput` 返回的元素是包裹真正输入框的外框，未导出内部输入框。
对返回值调 `AutoFocus()` / `Focus()` 聚焦的是外框（可访问树中
`Focusable=false`），模态打开时还可能夺走 Modal 的焦点；期望聚焦 API
落到实际文本字段上。

## 最小复现

```go
value := ui.NewSignal("")
field := ant.TextInput(value)
field.AutoFocus()
// tt.AccessByRole(ui.RoleTextField, label).Focused == false
```

## 版本与环境

- Go 1.27.3，Windows amd64（`ui.NewTester` 验证）。
- MyGo `v1.0.0-beta.14`，mygo-antdesign
  `v2.0.1-0.20261228133457-27204d15a4ac`。

## 实际影响

Lithe 创建分支的名称框需要自动聚焦，历史过滤框需要 Ctrl/Cmd+F 聚焦。
当前这两处改用 MyGo 原生 `ui.TextInput`，保留 MyGo 外观/行为；未修改库
源码。提交前搜索上游重复 Issue；本文件是待提交草稿。
