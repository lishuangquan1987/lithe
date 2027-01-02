# M1 视图验收截图

这些截图由需要显式开启的 `TestWriteAcceptanceScreenshots` 在 `ui.NewTester`（1080×700）中
根据固定临时数据渲染，亮色用 `ant.Light(ant.WithDensity(ant.Compact))`，
暗色用 `ant.Dark(ant.WithDensity(ant.Compact))`。它们不是真机截屏，不替代
`docs/performance.md` §6.2 的真机验收。

重新生成（会改写本目录 PNG）：

```sh
LITHE_WRITE_ACCEPTANCE_SCREENSHOTS=1 go test -run TestWriteAcceptanceScreenshots .
```

Windows PowerShell：

```powershell
$env:LITHE_WRITE_ACCEPTANCE_SCREENSHOTS='1'; go test -run TestWriteAcceptanceScreenshots .
```

| 视图 | 亮色 | 暗色 |
|---|---|---|
| 欢迎页 | `welcome-light.png` | `welcome-dark.png` |
| 工作区 | `workcopy-light.png` | `workcopy-dark.png` |
| 历史 | `history-light.png` | `history-dark.png` |

历史图的提交数据经 `layoutGraph` 生成；截图中的作者、时间、路径与差异均是
测试夹具，不代表用户仓库内容。
