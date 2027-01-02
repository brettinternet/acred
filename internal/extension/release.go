package extension

import (
	"regexp"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
)

// Release is the release of this acred, as `acred version` gives it. Only main
// sets it, before anything runs.
var Release = "dev"

var releaseShape = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)

// named is a release as it is shown. The other end says its own, so nothing
// without the shape of one is repeated.
func named(release string) string {
	if !releaseShape.MatchString(release) {
		return "(unknown release)"
	}
	return release
}

// Mismatch is an extension and an acred, or an acred and the one the browser
// runs as the host, that do not work together.
type Mismatch struct {
	message string // which releases they are
	Fix     string // how to update each
}

func (m *Mismatch) Error() string { return m.message }

// mismatch is one of this acred with the extension that sent the greeting.
func mismatch(greeting hello) *Mismatch {
	update := "update the extension with Update on the browser's extensions page, in Developer mode"
	if greeting.Unpacked {
		update = "build the extension from the source of the same release with task extension:build " +
			"and reload it on the browser's extensions page"
	}
	return &Mismatch{
		message: "acred " + named(Release) + " and its extension " + named(greeting.Release) + " do not match",
		Fix:     "update acred, such as with brew upgrade acred, " + update + ", then start the browser again",
	}
}

// hostMismatch is one of this acred with the host: the browser goes on running
// the one from before an update, or runs another that was installed.
func hostMismatch(greeting hello) *Mismatch {
	m := mismatch(greeting)
	m.message = "this is acred " + named(Release) + ", and the browser runs acred " + named(greeting.Acred) +
		" with extension " + named(greeting.Release) + ", which do not match"
	m.Fix += "; if that does not help, run acred extension install"
	return m
}

// CheckScripts refuses an extension that runs other scripts than those acred was
// built with.
func (c *Client) CheckScripts() error {
	if c.greeting.Script == fill.ScriptDigest() {
		return nil
	}
	m := mismatch(c.greeting)
	return &acrederr.Error{
		Code:    acrederr.BrowserUnavailable,
		Message: m.message + "; " + m.Fix,
		Details: map[string]any{
			"extension": c.name, "browser_script": c.greeting.Script, "acred_script": fill.ScriptDigest(),
		},
		Err: m,
	}
}
