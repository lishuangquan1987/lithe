# mygo-antdesign Issue 草稿：TextArea 缺少自动增高

**标题：** `feat(TextArea): support autoSize line range`

## 现象与期望

`ant.TextArea` 只有 `TextAreaRows(n)` 固定行数，不能像 MyGo `ui.TextArea`
的 `Lines(min,max)` 那样从 4 行随内容增高到 8 行后内部滚动。Lithe 的提交
信息框按交互规格需要这一行为。

## 最小复现

```go
text := ui.NewSignal("")
ant.TextArea(text, ant.TextAreaRows(4))
// 输入八行正文，文本框仍是四行且不能按规格增高到八行后滚动
```

## 版本与环境

- Go 1.27.3，Windows amd64。
- MyGo `v1.0.0-beta.14`；mygo-antdesign `v2.0.1-0.20261228133457-27204d15a4ac`。

## 实际影响

Lithe M1 的 Working Copy 提交框暂用固定四行；内容仍提交完整，但少 4–8
行的渐进高度。临时绕过是固定行数，不复制库内部实现。

提交前搜索 <https://github.com/lishuangquan1987/mygo-antdesign/issues>；本文件
是待提交草稿，不代表已提交。
