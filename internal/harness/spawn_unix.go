//go:build unix

package harness

import (
	"os"
	"os/exec"
	"syscall"
)

// SpawnDetachedRefresh launches `<self> _refresh --harness <id>` in a new session
// with detached stdio so the parent CLI command can exit immediately.
func SpawnDetachedRefresh(harnessID string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "_refresh", "--harness", harnessID)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
