package cli

import (
	"context"
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/fill"
)

// A command that cannot start a browser is said at once, not as an extension
// that never connected.
func TestOpenCommandFails(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://github.com", "")
	h.deps.OpenBrowser = func(context.Context, Binding) (Browser, error) { return nil, fs.ErrNotExist }
	h.deps.OpenURL = func(context.Context, string) error { return &exec.Error{Name: "xdg-open", Err: exec.ErrNotFound} }
	client := tuiClient{deps: h.deps, binding: Binding{Extension: "chromium"}}
	_, err := client.Fill(t.Context(), fill.Options{Alias: "github", Person: true, Open: true})
	if err == nil || !strings.Contains(err.Error(), "xdg-open was not found") {
		t.Fatalf("err = %v", err)
	}
}
