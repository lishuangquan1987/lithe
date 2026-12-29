//go:build windows

package main

import (
	"os/exec"

	"golang.org/x/sys/windows"
)

// platformOpenPath opens a worktree file with the system's default program.
func platformOpenPath(abs string) error {
	return windows.ShellExecute(
		0,
		windows.StringToUTF16Ptr("open"),
		windows.StringToUTF16Ptr(abs),
		nil,
		nil,
		windows.SW_SHOWNORMAL,
	)
}

// platformRevealPath selects the worktree file in Explorer. The whole
// /select,<absolute path> token is one argument; no shell is involved.
func platformRevealPath(abs string) error {
	cmd := exec.Command("explorer.exe", "/select,"+abs)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
