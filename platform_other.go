//go:build !windows && !darwin

package main

import (
	"os/exec"
	"path/filepath"
)

// platformOpenPath opens a worktree file with the system's default program.
func platformOpenPath(abs string) error {
	return exec.Command("xdg-open", abs).Run()
}

// platformRevealPath opens the file's directory in the desktop file manager.
func platformRevealPath(abs string) error {
	return exec.Command("xdg-open", filepath.Dir(abs)).Run()
}
