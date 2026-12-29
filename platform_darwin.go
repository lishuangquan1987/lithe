//go:build darwin

package main

import "os/exec"

// platformOpenPath opens a worktree file with the system's default program.
func platformOpenPath(abs string) error {
	return exec.Command("open", abs).Run()
}

// platformRevealPath selects the worktree file in Finder.
func platformRevealPath(abs string) error {
	return exec.Command("open", "-R", abs).Run()
}
