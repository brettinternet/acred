//go:build !darwin && !linux

package extension

import (
	"errors"
	"net"
)

var errUnsupported = errors.New("the extension transport runs on macOS and Linux only")

// SocketDir reports that there is none here.
func SocketDir() (string, error) { return "", errUnsupported }

// Instances reports that there is none here.
func Instances() ([]string, error) { return nil, errUnsupported }

func socketPath(string, string) (string, error)                { return "", errUnsupported }
func checkDir(string, int) error                               { return errUnsupported }
func listen(string, string, int) (net.Listener, func(), error) { return nil, nil, errUnsupported }
func checkPeer(net.Conn, int) error                            { return errUnsupported }

// HoldQuestion has no host to hold one for.
func HoldQuestion() (func(), error) { return nil, errUnsupported }
