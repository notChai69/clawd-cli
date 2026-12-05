//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func procRunning(name string) bool { return exec.Command("pgrep", "-x", name).Run() == nil }
func killTree(pid int)             { _ = syscall.Kill(-pid, syscall.SIGKILL) }
func jobAdd(int)                   {}
