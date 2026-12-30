//go:build !windows

package ipc

import "os/exec"

func hideCmdWindow(cmd *exec.Cmd) {}
