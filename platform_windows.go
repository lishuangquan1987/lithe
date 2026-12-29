//go:build windows

package main

import (
	"os/exec"
	"syscall"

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

// platformOpenTerminal starts an interactive command prompt rooted at dir in
// its own console. No shell command string is built from the repository path.
func platformOpenTerminal(dir string) error {
	cmd := exec.Command("cmd.exe", "/D")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// platformOpenExplorer opens a repository directory in File Explorer.
func platformOpenExplorer(dir string) error {
	return windows.ShellExecute(
		0,
		windows.StringToUTF16Ptr("explore"),
		windows.StringToUTF16Ptr(dir),
		nil,
		nil,
		windows.SW_SHOWNORMAL,
	)
}
