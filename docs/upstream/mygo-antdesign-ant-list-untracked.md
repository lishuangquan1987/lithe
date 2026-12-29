# mygo-antdesign Issue 草稿：ant.List 行包装触发 Untracked

**标题：** `bug(List): ant.List row wrapper calls r.Index() and triggers MyGo Tester.Untracked()`

## 现象与期望

任何使用 `ant.List` 的视图在 `ui.NewTester(...).Untracked()` 中都会报告
`ant/list.go:72`：行包装函数在组件体里调用了 `r.Index()`。MyGo 的
`ui.ListRow.Index()` 是跟踪读取，在行内容构建时裸读会被测试和开发模式判为
untracked read。期望 `ant.List` 自身不产生 untracked read，并保持虚拟化行高。

## 最小复现

```go
items := []string{"a", "b"}
view := func() {
    ant.List(items, func(s string) string { return s }, func(s string, r ui.ListRow) {
        ui.Text(s)
    }).RowHeight(28)
}
tt := ui.NewTester(view, 320, 240)
// len(tt.Untracked()) != 0，位置 ant/list.go:72 的 r.Index()
```

## 版本与环境

- Go 1.27.3，Windows amd64（本地 tester 实测）。
- MyGo `v1.0.0-beta.14`；mygo-antdesign `v2.0.1-0.20261228133457-27204d15a4ac`。

## 实际影响

Lithe M1 的 History、Working Copy 等列表无法同时满足“使用 ant.List”和
`Untracked()` 为空。当前 Lithe 用 MyGo 原生 `ui.List` 加 ant 风格行样式绕过，
没有修改库源码。

提交前搜索 <https://github.com/lishuangquan1987/mygo-antdesign/issues> 的重复
Issue；本文件是待提交草稿，不代表已提交。
