// Package fill selects a tab, checks its origin, and fills credentials through a Browser.
package fill

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Script is the page script: a function of an operation's name and one argument,
// called with `this` the realm's global object. A transport runs exactly these
// bytes.
//
//go:embed page.js
var Script string

// ScriptDigest returns the hex SHA-256 digest of the scripts a transport runs:
// Script and PasskeyScript, one after the other.
func ScriptDigest() string {
	sum := sha256.Sum256([]byte(Script + PasskeyScript))
	return hex.EncodeToString(sum[:])
}

// ErrGone is returned by Realm.Call once the realm's document has been replaced or its tab closed.
var ErrGone = errors.New("realm gone")

// ErrLost is wrapped by an error of Open or Realm.Call once the connection to
// the browser is lost, which leaves a document as it was. Such a failure is an
// *acrederr.Error, and Fill adds to its message what is left in the page.
var ErrLost = errors.New("connection lost")

// Page is a top-level page in the bound browser. It has no title: Chrome makes
// one from the URL of a page that sets none, which may hold a password.
type Page struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// Browser lists pages and opens private realms in them.
type Browser interface {
	Pages(ctx context.Context) ([]Page, error) // top-level pages: ID, URL
	// Open returns a private realm that runs the page script in the page's
	// current document.
	Open(ctx context.Context, pageID string) (Realm, error)
	// CheckScripts refuses with browser_unavailable a browser that runs other
	// scripts than those of ScriptDigest.
	CheckScripts() error
}

// Framed is a Browser that reaches the frames of a page.
type Framed interface {
	// Frames lists the documents below the page's main frame that the browser
	// may run the page script in.
	Frames(ctx context.Context, pageID string) ([]string, error)
	// OpenFrame returns a private realm, as Open does, in one that Frames listed.
	OpenFrame(ctx context.Context, pageID, frame string) (Realm, error)
}

// Access is a Browser that lists only the pages of sites it was granted.
type Access interface {
	// Permitted refuses with not_permitted when none of the origins was granted.
	Permitted(ctx context.Context, origins []string) error
}

// Realm is a private script realm bound to one document.
type Realm interface {
	// Call runs an operation of the page script with one argument, which is sent
	// as JSON. It returns ErrGone once the document has been replaced.
	Call(ctx context.Context, op string, arg any) (json.RawMessage, error)
	Close() error
}
