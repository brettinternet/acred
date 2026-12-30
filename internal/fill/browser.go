// Package fill selects a tab, checks its origin, and fills credentials through a Browser.
package fill

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrGone is returned by Realm.Call once the realm's document has been replaced or its tab closed.
var ErrGone = errors.New("realm gone")

// Page is a top-level page in the bound browser. It has no title: Chrome makes
// one from the URL of a page that sets none, which may hold a password.
type Page struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// Browser lists pages and opens private realms in them.
type Browser interface {
	Pages(ctx context.Context) ([]Page, error)              // top-level pages: ID, URL
	Open(ctx context.Context, pageID string) (Realm, error) // private realm in the page's current document
}

// Realm is a private script realm bound to one document.
type Realm interface {
	// Call runs a function in the realm. It returns ErrGone once the document has been replaced.
	Call(ctx context.Context, function string, args ...any) (json.RawMessage, error)
	Close() error
}
