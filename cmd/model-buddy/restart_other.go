//go:build !unix

package main

import "errors"

// execReplace is unsupported off Unix; the UI reports the failure and the
// user restarts model-buddy manually.
func execReplace(exe string, args, env []string) error {
	return errors.New("in-place restart is not supported on this platform; restart model-buddy manually")
}
