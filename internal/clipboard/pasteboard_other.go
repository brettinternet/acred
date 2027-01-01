//go:build !darwin

package clipboard

import "errors"

// systemCopy is never reached: Choose takes the pasteboard on macOS alone.
func systemCopy(string) (func(), error) { return nil, errors.New("this system has no pasteboard") }
