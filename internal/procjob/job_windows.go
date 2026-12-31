//go:build windows

package procjob

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Group wraps a Windows Job Object configured with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
// so every assigned child process is terminated automatically by the OS kernel if
// the host process exits or crashes unexpectedly.
type Group struct {
	mu     sync.Mutex
	handle windows.Handle
}

// NewGroup creates a new Windows Job Object with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE.
func NewGroup() (*Group, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateJobObject: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return &Group{handle: h}, nil
}

// AssignPID binds a running child process PID to this Job Object.
func (g *Group) AssignPID(pid int) error {
	if g == nil || pid <= 0 {
		return nil
	}
	g.mu.Lock()
	h := g.handle
	g.mu.Unlock()
	if h == 0 {
		return fmt.Errorf("job object closed")
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer windows.CloseHandle(proc)
	if err := windows.AssignProcessToJobObject(h, proc); err != nil {
		return fmt.Errorf("AssignProcessToJobObject(%d): %w", pid, err)
	}
	return nil
}

// AssignCmd binds cmd.Process to this Job Object (call immediately after cmd.Start).
func (g *Group) AssignCmd(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return g.AssignPID(cmd.Process.Pid)
}

// Close closes the Job Object handle, immediately terminating all assigned child processes.
func (g *Group) Close() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	h := g.handle
	g.handle = 0
	g.mu.Unlock()
	if h == 0 {
		return nil
	}
	return windows.CloseHandle(h)
}

var (
	globalOnce  sync.Once
	globalGroup *Group
)

func defaultGroup() *Group {
	globalOnce.Do(func() {
		g, err := NewGroup()
		if err == nil {
			globalGroup = g
		}
	})
	return globalGroup
}

// ConfigureHidden sets CREATE_NO_WINDOW and HideWindow on cmd so child processes never flash a console.
func ConfigureHidden(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}

// AssignProcess binds a started child process to the process-wide Windows Job Object.
func AssignProcess(cmd *exec.Cmd) error {
	g := defaultGroup()
	if g == nil {
		return nil
	}
	return g.AssignCmd(cmd)
}
