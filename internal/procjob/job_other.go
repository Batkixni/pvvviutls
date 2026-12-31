//go:build !windows

package procjob

import "os/exec"

type Group struct{}

func NewGroup() (*Group, error)         { return &Group{}, nil }
func (g *Group) AssignPID(pid int) error { return nil }
func (g *Group) AssignCmd(cmd *exec.Cmd) error { return nil }
func (g *Group) Close() error           { return nil }

func ConfigureHidden(cmd *exec.Cmd)     {}
func AssignProcess(cmd *exec.Cmd) error { return nil }
