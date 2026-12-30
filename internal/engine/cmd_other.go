//go:build !windows

package engine

import "os/exec"

func hideEngineCmd(cmd *exec.Cmd) {}
