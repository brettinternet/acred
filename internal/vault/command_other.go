//go:build !unix

package vault

import "os/exec"

// KillGroup leaves cancellation to kill the shell alone.
func KillGroup(*exec.Cmd) {}
