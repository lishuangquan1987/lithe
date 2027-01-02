# Upstream issue 草稿：为顶层菜单提供文本选择/全选命令 API

> 状态：当前无法直接提交 GitHub Issue，保留可直接粘贴的草稿。Lithe 中的临时绕过见文末。

**仓库**：<https://github.com/egoist/mygo/issues>

**建议标题**：`feat(edit-menu): expose text-editing commands (copy/selectAll) to top-level menus`

## 现象与期望

MyGo 的 `ui.Menu.EditItems()` 可以为在该文本上打开的右键菜单生成“复制/全选”，
`ui.Tester.Command` 也能在测试里发 `copy`/`selectAll`。但应用自己实现的窗口级菜单
（例如 Lithe 用 ant 的 `ant.Dropdown` 画出的 编辑(E) 菜单）没有公开方式让当前焦点
文本/选择区接收这些命令：

- `ui.Context` / `ui.Element` 没有公开的 `Command(name)` 或设置选区的方法；
- 只有 `*ui.Menu` 的 `EditItems()` 能用，而它要求菜单的 owner 是焦点的祖先
  （或就是被右键的文本）；`ui.MenuButton` 的 owner 是触发按钮，顶层菜单按钮不在
  焦点文本的祖先链上，所以 `m.EditItems()` 不生成任何项；
- 点击顶层菜单会把 `ui.Selectable` 的选区清空，菜单视图再读
  `Root().SelectedTexts()` 已经是空。

期望提供公开 API（名称可另定）：

1. 向当前焦点文本或当前 `Selectable` 选择区发送标准编辑命令
   （`copy`/`cut`/`paste`/`selectAll` 等），并返回该命令是否被接收；
2. 或在应用中打开与当前焦点/选择关联的编辑菜单（含 MyGo 自动生成的
   Copy/Select All 启用态），而不要求它是右键触发的菜单。

这样窗口级 编辑 菜单的“复制/全选”就不需要依赖私有 engine 状态或模拟按键。

## 最小复现

```go
ui.Column().Selectable().Children(func() {
    ui.Text("hello world")
    ui.TextInput(&text)
})
```

在工具栏/ant 顶层菜单的点击回调里，当前没有公开 API 可以：

- 把焦点输入框的文本全选，或把 `Selectable` 容器的全部段落设成选中；
- 让刚被点击清空选区之前的选中文本继续响应 Edit 菜单的复制命令。

## 版本与环境

- `github.com/egoist/mygo v1.0.0-beta.14`
- `github.com/lishuangquan1987/mygo-antdesign/v2 v2.0.1-0.20261228133457-27204d15a4ac`
- Go 1.27.3，Windows 11（原生 UI，MyGo `ui.Tester` 复现）

## 在 Lithe 中的实际影响

Lithe 按 SourceTree 3.4.30 布局提供窗口级菜单栏（`ant.Dropdown` 绘制）与
`编辑(E)` 菜单。文本选择可通过根容器的 `ui.Selectable()` 工作，但：

- 只能先通过 `ui.Watch` 读取 `root.SelectedTexts()` 缓存最近一次非空选择，
  才能在点击 编辑→复制 后复制（点击菜单会清选区）；
- “全选”无法真实执行，只能显示为带说明的禁用项
  `全选（请在输入框内按 Ctrl+A）`，不能做成空回调按钮。

## 临时绕过（Lithe）

- 文件 `ui_shell.go`：根容器 `.Selectable()`；`selectedTextIn(root)` 读
  `SelectedTexts()`，`ui.Watch` 存 `selectedText` signal；`编辑→复制` 用该快照
  调 `copyText`；
- `编辑→全选` 保留禁用并写明原因，未伪造交互；输入框自身的 Ctrl+A 仍由
  MyGo 控件处理；
- 移除条件：MyGo 暴露上面的公开命令/选择 API 后，改为真实命令并删除快照与禁用提示。
