//go:build unix

package main

import "syscall"

// execReplace replaces the current process image (same PID).
func execReplace(exe string, args, env []string) error {
	return syscall.Exec(exe, args, env)
}
