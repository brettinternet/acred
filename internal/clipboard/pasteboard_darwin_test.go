//go:build darwin

package clipboard

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

// Clearing a secret must take only the secret: what the person copied since is
// theirs. It runs on a pasteboard of its own, never the general one.
func TestClearSparesALaterCopy(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
	board := objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("pasteboardWithUniqueName"))
	defer board.Send(objc.RegisterName("releaseGlobally"))
	read := func(kind string) (string, bool) {
		name := nsString(kind)
		defer name.Send(objc.RegisterName("release"))
		s := board.Send(objc.RegisterName("stringForType:"), name)
		if s == 0 {
			return "", false
		}
		return objc.Send[string](s, objc.RegisterName("UTF8String")), true
	}

	clear, err := put(board, "made up é")
	if err != nil {
		t.Fatal(err)
	}
	if value, _ := read(textType); value != "made up é" {
		t.Fatalf("copied %q", value)
	}
	if _, marked := read(concealedType); !marked {
		t.Fatal("not marked concealed")
	}
	clear()
	if value, held := read(textType); held {
		t.Fatalf("after a clear it holds %q", value)
	}

	clear, err = put(board, "made up")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := put(board, "copied later"); err != nil {
		t.Fatal(err)
	}
	clear()
	if value, _ := read(textType); value != "copied later" {
		t.Fatalf("a later copy = %q", value)
	}
}
