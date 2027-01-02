//go:build browser

// What only the extension transport does.
package e2e_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// TestExtensionWithoutCDP signs in to a browser that has no debugging port, so
// that acred can have made no call over CDP.
func TestExtensionWithoutCDP(t *testing.T) {
	e := newEnv(t)
	t.Chdir(t.TempDir())
	profile, stop := chrometest.LaunchWithoutDebugging(t, e.approved+"/login", "127.0.0.1")

	// Only the extension can say what the browser shows.
	shows := func(path string) {
		t.Helper()
		eventually(t, "a tab at "+path, func() bool {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			client, err := extension.Dial(ctx, chrometest.Instance)
			if err != nil {
				return false
			}
			defer client.Close()
			pages, err := client.Pages(ctx)
			return err == nil && len(pages) == 1 && pages[0].URL == e.approved+path
		})
	}
	shows("/login")
	e.cli(t, "", "fill", "--extension", chrometest.Instance)
	eventually(t, "the code", func() bool { return len(accepted(e.app, "/totp")) == 1 })
	if logins := accepted(e.app, "/login"); len(logins) != 1 {
		t.Fatalf("accepted %d passwords, want 1: %v", len(logins), e.app.Posts())
	}
	shows("/home")

	if _, err := os.Stat(filepath.Join(profile, "DevToolsActivePort")); !os.IsNotExist(err) {
		t.Fatalf("the browser has a debugging port: %v", err)
	}
	// Neither the browser, whose log holds the host's stderr, nor what the
	// extension keeps holds a secret.
	e.noSecrets(t, withoutLogNumbers(stop()))
	kept := filepath.Join(profile, "Default", "Local Extension Settings", extension.ID)
	err := filepath.WalkDir(kept, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		e.noSecrets(t, string(data))
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestExtensionSiteAccessAndName(t *testing.T) {
	e := newEnv(t)
	t.Chdir(t.TempDir())
	// The application at 127.0.0.1 is granted, and at localhost it is not.
	x := chrometest.StartExtension(t, "127.0.0.1")
	ungranted := strings.Replace(e.approved, "127.0.0.1", "localhost", 1)
	store, err := e.deps.OpenStore(vault.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = (&vault.Service{Store: store}).Save(t.Context(), vault.Account{
		Alias: "elsewhere", Origins: []string{ungranted}, Username: username, Password: password,
		CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	transport := chrometest.Transport{Chrome: x.Chrome, Browser: x.Client}
	id, page := transport.Open(t, e.approved+"/login?password=left-in-url")
	// The socket gives a page's URL redacted.
	listed, err := x.Client.Pages(t.Context())
	if err != nil || len(listed) != 1 || listed[0].URL != e.approved+"/login" {
		t.Fatalf("Pages = %v, %v", listed, err)
	}
	reportsAndInstalls(t)
	// A process on the socket opens no page of a site that was not granted.
	if _, err := x.Client.NewTab(t.Context(), ungranted+"/login"); !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Errorf("a tab on a site that was not granted: %v", err)
	}
	revokeSite(t, x, page)
	t.Setenv("ACRED_EXTENSION", chrometest.Instance)

	x.Eval(t, id, fmt.Sprintf(`function () { location.href = %q }`, ungranted+"/login"))
	eventually(t, "the ungranted page", func() bool {
		return x.Eval(t, id, `function () { return document.readyState === "complete" && location.hostname }`) == `"localhost"`
	})
	e.cli(t, acrederr.NotPermitted, "fill", "elsewhere")
	e.cli(t, acrederr.NotPermitted, "fill", "elsewhere", "--target", page)
	if got := x.Eval(t, id, chrometest.Values); got != `["",""]` || len(e.app.Posts()) != 0 {
		t.Fatalf("values = %s, posts = %v", got, e.app.Posts())
	}

	// The settings rename the instance.
	settings := x.OpenTab(t, extension.Origin+"options.html")
	eventually(t, "the new name", func() bool {
		x.Eval(t, settings, `function () {
			const name = document.getElementById("name");
			if (!name.value) return;
			name.value = "work";
			name.dispatchEvent(new Event("change"));
		}`)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		client, err := extension.Dial(ctx, "work")
		if err != nil {
			return false
		}
		return client.Close() == nil
	})
	e.cli(t, acrederr.BrowserUnavailable, "fill", "elsewhere")
}

// An extension of another release, whose page script is another, is refused at the
// terminal and in the popup, with what it says it is and how it was loaded.
func TestExtensionOfAnotherRelease(t *testing.T) {
	p := newPersonWith(t, func() chrometest.Extension {
		return chrometest.StartAlteredExtension(t, func(dir string) {
			path := filepath.Join(dir, "page.js")
			script, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(script, "// another\n"...), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "127.0.0.1")
	})
	said := []string{
		"acred " + extension.Release, "extension " + chrometest.ExtensionRelease + " do not match", "task extension:build",
	}
	id, _ := chrometest.Transport{Chrome: p.x.Chrome, Browser: p.x.Client}.Open(t, p.approved+"/login")
	refusal := p.cli(t, acrederr.BrowserUnavailable, "fill", "--extension", chrometest.Instance)
	for _, part := range said {
		if !strings.Contains(refusal.raw, part) {
			t.Errorf("%s does not say %q", refusal.raw, part)
		}
	}
	p.x.Click(t, p.approved+"/login")
	p.choose(t, alias)
	p.shows(t, said...)
	p.screenshot(t, "another-release")
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` {
		t.Errorf("values = %s", got)
	}
}

// revokeSite withholds the granted site, as a person can in the browser, while a
// realm is open there, and grants it again.
func revokeSite(t *testing.T, x chrometest.Extension, page string) {
	t.Helper()
	realm, err := x.Client.Open(t.Context(), page)
	if err != nil {
		t.Fatal(err)
	}
	defer realm.Close()
	if _, err := realm.Call(t.Context(), "origin", nil); err != nil {
		t.Fatal(err)
	}
	settings := x.OpenTab(t, "chrome://extensions/")
	access := func(value string) {
		x.EvalMain(t, settings, fmt.Sprintf(
			`chrome.developerPrivate.updateExtensionConfiguration({extensionId: %q, hostAccess: %q})`, extension.ID, value))
	}
	access("ON_CLICK")
	if _, err := realm.Call(t.Context(), "origin", nil); !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Fatalf("Call after the site was revoked = %v", err)
	}
	access("ON_SPECIFIC_SITES")
}

// reportsAndInstalls runs the built acred, in the test's HOME, to install the
// host manifest, report it and the connected instance, and remove it.
func reportsAndInstalls(t *testing.T) {
	t.Helper()
	home := os.Getenv("HOME")
	for _, dir := range []string{"Library/Application Support/Chromium", ".config/chromium"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	acred := func(args ...string) string {
		cmd := exec.Command(filepath.Join(home, "acred"), append([]string{"--json"}, args...)...)
		// No session bus, so that doctor reaches no keyring of the user's.
		cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME=", "DBUS_SESSION_BUS_ADDRESS=disabled:")
		out, _ := cmd.Output() // doctor exits 1: this build has no store
		return string(out)
	}
	if got := acred("extension", "install"); !strings.Contains(got, `"browser":"chromium"`) {
		t.Fatalf("install = %s", got)
	}
	got := acred("doctor", "--extension", chrometest.Instance)
	var report struct {
		Checks []struct{ Name, Status, Message string }
	}
	if err := json.Unmarshal([]byte(got), &report); err != nil {
		t.Fatalf("doctor = %s: %v", got, err)
	}
	found := false
	for _, c := range report.Checks {
		found = found || c.Name == "extension" && c.Status == "ok" &&
			c.Message == "manifest for chromium; chromium is connected; extension.save confirm (default); extension.fill allow (default); extension.reveal confirm (default)"
	}
	if !found {
		t.Fatalf("doctor = %s", got)
	}
	if got := acred("extension", "uninstall"); !strings.Contains(got, `"kept":[]`) || !strings.Contains(got, `"browser":"chromium"`) {
		t.Fatalf("uninstall = %s", got)
	}
}
