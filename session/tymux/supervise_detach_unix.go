//go:build !windows

package tymux

import (
	"os/exec"
	"syscall"
)

// detachFromSession starts tymuxd in its own session so a signal to squad's process group or
// controlling terminal cannot reach it. Never add Pdeathsig: tymuxd must outlive a restart
// (--tymuxd-keep-server), and --tymuxd-keep-server=false stops it with an explicit shutdown hook.
func detachFromSession(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}
