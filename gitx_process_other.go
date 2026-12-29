//go:build !windows

package main

import "os/exec"

func hideGitWindow(cmd *exec.Cmd) {}
