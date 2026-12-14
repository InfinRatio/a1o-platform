//go:build linux

package agent

import (
	"sync/atomic"
	"syscall"
)

// sandboxSysProcAttr puts the run in its own process group so timeouts can
// kill the whole tree, and reaps the child if the gateway dies. Resource
// limits themselves come from prlimit flags on the launch command
// (sandbox.go), which stays portable across platforms.
func sandboxSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
	}
}

// watchProcessGroup kills the whole process group when the context expires;
// CommandContext only signals the direct child. The group-leading pid is
// published by the caller through the atomic after Start returns, so the
// watcher never races the Cmd's process field.
func watchProcessGroup(pid *atomic.Int64, done <-chan struct{}) {
	go func() {
		<-done
		if value := pid.Load(); value != 0 {
			_ = syscall.Kill(-int(value), syscall.SIGKILL)
		}
	}()
}
