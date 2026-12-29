package main

// Temporary scaffolding while tasks 18–19 land; this file is deleted before
// the final result.

import (
	"github.com/egoist/mygo/ui"
)

func workingCopyView(a *app, meta *ui.Async[Meta]) {
	ui.Text("工作区")
}

func historyView(a *app, meta *ui.Async[Meta]) {
	ui.Text("历史")
}