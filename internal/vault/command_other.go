//go:build !unix

package vault

import "os/exec"

// killGroup leaves cancellation to kill the shell alone.
func killGroup(*exec.Cmd) {}
