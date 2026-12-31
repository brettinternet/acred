package chrometest

import (
	"context"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/fill"
)

// Transport is one way acred reaches a headless browser. What holds for one
// holds for each of Transports.
type Transport struct {
	Chrome               // drives and observes the browser, over CDP
	Browser fill.Browser // what a fill goes through
	// Env and Value are the variable that binds acred to this browser.
	Env, Value string
}

// Transports starts a browser for each way of reaching one.
var Transports = []struct {
	Name  string
	Start func(*testing.T) Transport
}{
	{"cdp", func(t *testing.T) Transport {
		t.Helper()
		chrome := Start(t)
		return Transport{Chrome: chrome, Browser: chrome.Client, Env: "ACRED_USER_DATA_DIR", Value: chrome.Dir}
	}},
	{"extension", startExtensionTransport},
}

// Open is OpenTab, also returning the ID the transport gives the new page.
func (tr Transport) Open(t *testing.T, address string) (target, page string) {
	t.Helper()
	pages := func() []fill.Page {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		listed, err := tr.Browser.Pages(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return listed
	}
	old := map[string]bool{}
	for _, p := range pages() {
		old[p.ID] = true
	}
	target = tr.OpenTab(t, address)
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, p := range pages() {
			if !old[p.ID] {
				return target, p.ID
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the transport does not list the tab at %s", address)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
