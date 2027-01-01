//go:build darwin

package clipboard

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	textType = "public.utf8-plain-text"
	// Clipboard managers do not record what is marked with this.
	concealedType = "org.nspasteboard.ConcealedType"
	utf8Encoding  = 4 // NSUTF8StringEncoding
)

var load = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	return err
})

var errPasteboard = errors.New("the pasteboard did not take the value")

// systemCopy puts value on the general pasteboard.
func systemCopy(value string) (clear func(), err error) {
	if err := load(); err != nil {
		return nil, err
	}
	board := objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("generalPasteboard"))
	return put(board, value)
}

// put replaces what board holds with value, concealed. clear empties board,
// unless something else was copied to it since.
func put(board objc.ID, value string) (clear func(), err error) {
	text, kind := nsString(value), nsString(textType)
	concealed, empty := nsString(concealedType), nsString("")
	defer func() {
		for _, s := range []objc.ID{text, kind, concealed, empty} {
			if s != 0 {
				s.Send(objc.RegisterName("release"))
			}
		}
	}()
	if board == 0 || text == 0 || kind == 0 || concealed == 0 || empty == 0 {
		return nil, errPasteboard
	}
	board.Send(objc.RegisterName("clearContents"))
	set := objc.RegisterName("setString:forType:")
	// The mark goes on first, so that no manager sees the value without it.
	if !objc.Send[bool](board, set, empty, concealed) || !objc.Send[bool](board, set, text, kind) {
		return nil, errPasteboard
	}
	count := objc.RegisterName("changeCount")
	mine := objc.Send[int](board, count)
	return func() {
		if objc.Send[int](board, count) == mine {
			board.Send(objc.RegisterName("clearContents"))
		}
	}, nil
}

// nsString is an NSString of s, which the caller releases.
func nsString(s string) objc.ID {
	bytes := unsafe.StringData(s)
	if s == "" {
		bytes = new(byte)
	}
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("alloc")).
		Send(objc.RegisterName("initWithBytes:length:encoding:"), bytes, len(s), utf8Encoding)
}
