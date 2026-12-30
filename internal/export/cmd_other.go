//go:build !windows

package export

import "os/exec"

func hideCmdWindow(cmd *exec.Cmd) {}
