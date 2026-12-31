//go:build windows

package procjob

import (
	"os/exec"
	"testing"
	"time"
)

func TestJobObjectKillsChildOnClose(t *testing.T) {
	grp, err := NewGroup()
	if err != nil {
		t.Fatalf("NewGroup failed: %v", err)
	}

	// Launch a silent child process that would otherwise live for ~30 seconds.
	cmd := exec.Command("cmd.exe", "/C", "ping -n 30 127.0.0.1 >NUL")
	ConfigureHidden(cmd)
	if err := cmd.Start(); err != nil {
		_ = grp.Close()
		t.Fatalf("start child failed: %v", err)
	}

	if err := grp.AssignCmd(cmd); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = grp.Close()
		t.Fatalf("AssignCmd failed: %v", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	// Closing the Job Object handle must immediately terminate the assigned child.
	if err := grp.Close(); err != nil {
		t.Fatalf("Group.Close failed: %v", err)
	}

	select {
	case <-waitDone:
		// Success: child process terminated promptly by Windows kernel.
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("child process survived Job Object close (orphan risk)")
	}
}
