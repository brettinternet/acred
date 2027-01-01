//go:build darwin

package confirm

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// deviceOwnerAuthentication is LAPolicyDeviceOwnerAuthentication of
// <LocalAuthentication/LAContext.h>: Touch ID, or else the login password.
const deviceOwnerAuthentication = 2

// withdrawTimeout bounds the wait for the reply of an invalidated context.
const withdrawTimeout = 5 * time.Second

var load = sync.OnceValue(func() error {
	for _, name := range []string{"Foundation", "LocalAuthentication"} {
		path := "/System/Library/Frameworks/" + name + ".framework/" + name
		if _, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return err
		}
	}
	return nil
})

// localAuthentication asks with the system's authentication dialog, which is
// drawn and answered outside every process that asks for it.
type localAuthentication struct{}

// Platform asks by Touch ID or the login password.
func Platform() Confirmer { return localAuthentication{} }

// newContext is an LAContext of its own, which no earlier unlock answers. The
// caller releases it.
func newContext() (objc.ID, error) {
	if err := load(); err != nil {
		return 0, err
	}
	la := objc.ID(objc.GetClass("LAContext")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("init"))
	if la == 0 {
		return 0, errors.New("no LAContext")
	}
	la.Send(objc.RegisterName("setTouchIDAuthenticationAllowableReuseDuration:"), float64(0))
	return la, nil
}

// available reports whether the dialog can be shown, without showing it.
func available(la objc.ID) bool {
	return objc.Send[bool](la, objc.RegisterName("canEvaluatePolicy:error:"), deviceOwnerAuthentication, uintptr(0))
}

// Available is ErrUnavailable where the dialog cannot be shown, and shows none.
func (localAuthentication) Available() error {
	la, err := newContext()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer la.Send(objc.RegisterName("release"))
	if !available(la) {
		return ErrUnavailable
	}
	return nil
}

// sessionHasGraphicAccess of <Security/AuthSession.h>, and
// callerSecuritySession, which names the caller's own.
const (
	sessionHasGraphicAccess = 0x0010
	callerSecuritySession   = -1
)

// AtScreen reports whether the process is in a session at the screen, which one
// opened over SSH is not, whatever the environment says. Where the system does
// not say, it is taken to be.
func (localAuthentication) AtScreen() bool {
	security, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return true
	}
	var sessionGetInfo func(session int32, id, attributes *uint32) int32
	purego.RegisterLibFunc(&sessionGetInfo, security, "SessionGetInfo")
	var id, attributes uint32
	return sessionGetInfo(callerSecuritySession, &id, &attributes) != 0 || attributes&sessionHasGraphicAccess != 0
}

func (localAuthentication) Confirm(ctx context.Context, change Change) error {
	text, err := change.Text()
	if err != nil {
		return err
	}
	la, err := newContext()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	release := objc.RegisterName("release")
	defer la.Send(release)
	if !available(la) {
		return ErrUnavailable
	}
	reason := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("alloc")).
		Send(objc.RegisterName("initWithUTF8String:"), text)
	if reason == 0 {
		return errors.New("no NSString")
	}
	defer reason.Send(release)
	if err := ctx.Err(); err != nil {
		return err
	}

	// The reply comes on a thread of the framework's own.
	replied := make(chan bool, 1)
	reply := objc.NewBlock(func(_ objc.Block, success bool, _ objc.ID) { replied <- success })
	la.Send(objc.RegisterName("evaluatePolicy:localizedReason:reply:"), deviceOwnerAuthentication, reason, reply)
	select {
	case approved := <-replied:
		reply.Release()
		if err := ctx.Err(); err != nil {
			return err
		}
		if !approved {
			return errors.New("not approved")
		}
		return nil
	case <-ctx.Done():
		// Takes the dialog away, and replies with a failure.
		la.Send(objc.RegisterName("invalidate"))
		select {
		case <-replied:
			reply.Release()
		case <-time.After(withdrawTimeout):
		}
		return ctx.Err()
	}
}
