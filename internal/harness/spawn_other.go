//go:build !unix

package harness

import (
	"os"
	"os/exec"
)

// SpawnDetachedRefresh launches `<self> _refresh --harness <id>` in the background.
func SpawnDetachedRefresh(harnessID string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "_refresh", "--harness", harnessID)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
