//go:build !windows && !darwin

package main

import (
	"errors"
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

func platformOpenTerminal(dir string) error {
	candidates := []struct {
		name string
		args []string
	}{
		{"x-terminal-emulator", []string{"--working-directory", dir}},
		{"gnome-terminal", []string{"--working-directory=" + dir}},
		{"konsole", []string{"--workdir", dir}},
		{"xfce4-terminal", []string{"--working-directory", dir}},
		{"xterm", nil},
	}
	var lastErr error
	for _, candidate := range candidates {
		exe, err := exec.LookPath(candidate.name)
		if err != nil {
			lastErr = err
			continue
		}
		cmd := exec.Command(exe, candidate.args...)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			lastErr = err
			continue
		}
		return cmd.Process.Release()
	}
	if lastErr == nil {
		lastErr = errors.New("找不到可用的终端程序")
	}
	return lastErr
}

func platformOpenExplorer(dir string) error {
	return exec.Command("xdg-open", dir).Run()
}
