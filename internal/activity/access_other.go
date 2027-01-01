//go:build !darwin && !linux

package activity

import "errors"

const openFlags = 0

// Nothing here locks the file, so nothing is recorded.
func writable(string) error { return errors.New("acred records no activity on this operating system") }
