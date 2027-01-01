//go:build browser && pictures

// The popup's pictures in docs/, which `task docs:popup` records. This is a test
// only to reuse the harness: the real extension and host, over a file store in a
// temporary HOME, in a headless browser.
package e2e_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	pictureHost  = "git.example.net" // the made-up site of the popup
	pictureSite  = "https://" + pictureHost
	pictureScale = 1.5
)

const pictureForm = `<!doctype html><title>Sign in</title><form method="post">
<label>Username <input name="username" autocomplete="username"></label>
<label>Password <input name="password" type="password" autocomplete="current-password"></label>
<button>Sign in</button></form>`

// panel is one state of the popup, with its label in a picture.
type panel struct {
	label string
	png   []byte
}

func TestPictures(t *testing.T) {
	config, err := totp.Parse("otpauth://totp/git?secret=" + seed)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := filepath.Abs("../../docs")
	if err != nil {
		t.Fatal(err)
	}
	// Google Chrome skips, which would pass with nothing recorded.
	t.Cleanup(func() {
		if t.Skipped() {
			t.Error("no picture was recorded")
		}
	})
	t.Chdir(t.TempDir())

	// A sign-in that is posted waits, so that "Filling…" can be seen.
	posted := make(chan struct{})
	app := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			<-posted
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/login" {
			_, _ = io.WriteString(w, pictureForm)
		}
	}))
	t.Cleanup(app.Close)
	// A page with no account, on this computer.
	const local = "http://localhost:5173/"
	for _, address := range []string{"127.0.0.1:5173", "[::1]:5173"} {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.NotFoundHandler()}
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() { _ = server.Close() })
	}

	// Over SSH, which a host takes these for, no value is shown. The test host
	// opens no dialog anyway.
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	x := chrometest.StartExtensionWith(t, []string{
		"--host-resolver-rules=MAP " + pictureHost + " " + app.Listener.Addr().String(),
		"--ignore-certificate-errors", "--hide-scrollbars",
		// A screen and window as large as the tests' once scaled, or a popup is cut.
		fmt.Sprintf("--force-device-scale-factor=%v", pictureScale),
		"--screen-info={1920x1350}", "--window-size=1280,900",
	}, "https://app.example.com", "https://gitlab.example.com")
	store, err := vault.Open(chrometest.HostStore())
	if err != nil {
		t.Fatal(err)
	}
	p := person{x: x, store: &vault.Service{Store: store}}

	shots := t.TempDir()
	t.Setenv("ACRED_SHOTS", shots)
	both := func(label string) (light, dark panel) {
		t.Helper()
		p.screenshot(t, "shot")
		read := func(scheme string) panel {
			png, err := os.ReadFile(filepath.Join(shots, "shot-"+scheme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			return panel{label, png}
		}
		return read("light"), read("dark")
	}
	light := func(label string) panel {
		t.Helper()
		shot, _ := both(label)
		return shot
	}

	tab := p.x.OpenTab(t, pictureSite+"/")
	// popup opens it on the tab, which goes to address first.
	popup := func(address string, texts ...string) {
		t.Helper()
		p.x.ClosePopup(t)
		p.x.Command(t, tab, "Page.bringToFront", map[string]any{})
		p.goTo(t, tab, address)
		p.x.Click(t, address)
		p.shows(t, texts...)
	}
	press := func(selector string, texts ...string) {
		t.Helper()
		p.eval(t, fmt.Sprintf(`document.querySelector(%q).click()`, selector))
		p.shows(t, texts...)
	}
	const open = `#accounts li:has([data-alias=work]) button + button`

	popup(pictureSite+"/login", "No accounts", "Add account")
	none := light("No accounts")

	account := func(name, site string) vault.Account {
		return vault.Account{Alias: name, Origins: []string{site}, Username: username, Password: password}
	}
	work := account("work", pictureSite)
	work.Match = map[string]string{pictureSite: vault.MatchWebsite}
	work.TOTP = &config
	work.Values = map[string]string{"account": "123456789012"}
	work.SecretValues = map[string]string{"pin": "4711-4711"}
	personal := account("personal", pictureSite)
	personal.Username = "ann"
	aws := account("aws", "https://signin.aws.amazon.com")
	localhost := account("localhost-3000", "http://localhost:3000")
	stripe := account("stripe-test", "https://dashboard.stripe.com")
	staging := account("staging", "https://app.example.com")
	all := []vault.Account{
		work, personal, aws, localhost, stripe, staging,
		account("customer", "https://staging.example.com"), account("docs", "https://docs.example.com"),
		account("grafana", "https://grafana.example.com"),
	}
	keep := func(accounts ...vault.Account) {
		t.Helper()
		names, err := p.store.Names(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if err := p.store.Delete(t.Context(), name); err != nil {
				t.Fatal(err)
			}
		}
		for _, a := range accounts {
			p.save(t, a)
		}
	}

	keep(all...)
	popup(pictureSite+"/login", "Other accounts", "stripe-test")
	accounts, dark := both("Accounts")
	dark.label = "Dark"

	p.eval(t, `document.getElementById("list-window").click()`) // the popup goes with it
	eventually(t, "the window", func() bool { return strings.Contains(p.eval(t, `location.hash`), "list") })
	p.shows(t, "Other accounts", "stripe-test")
	// A headless browser gives the window another size than a screen does.
	window := panel{"In a window", p.clip(t, p.x.Popup(t), 400, 567)}

	popup(pictureSite+"/login", "Other accounts")
	press(open, "TOTP code", "Sites")
	viewed := light("Account")
	press("#edit", "Edit work", "Add field")
	edit, editDark := both("Edit")
	editDark.label = "Dark"

	popup(pictureSite+"/login", "Other accounts")
	press("#add", "Add account", "Add field")
	add := light("Add")

	popup(pictureSite+"/", "Other accounts")
	p.choose(t, "work")
	p.says(t, "No sign-in form on this page.")
	failed := light("Failed")

	popup(pictureSite+"/login", "Other accounts")
	p.choose(t, "work")
	p.shows(t, "Filling…")
	filling := light("Filling")
	close(posted)
	p.closes(t) // or the next accounts replace one that is being filled

	p.x.ClosePopup(t)
	settingsTab := p.x.OpenTab(t, extension.Origin+"options.html")
	eventually(t, "the settings", func() bool {
		return p.x.Eval(t, settingsTab, `function () {
			return document.getElementById("name").value !== "" && document.querySelectorAll("#sites li").length === 2
		}`) == "true"
	})
	settings := panel{"Settings", p.clip(t, settingsTab, 380, 0)}

	// This site first, with few accounts.
	keep(work, personal, aws, localhost, stripe)
	popup(pictureSite+"/login", "Other accounts", "stripe-test")
	first, firstDark := both("This site first")

	// With one of them moved to this site, which the search then finds in both parts.
	moved := slices.Clone(all)
	at := slices.IndexFunc(moved, func(a vault.Account) bool { return a.Alias == staging.Alias })
	moved[at].Origins, moved[at].TOTP = []string{pictureSite}, &config
	keep(moved...)
	popup(pictureSite+"/login", "Other accounts", "grafana")
	p.typed(t, "st")
	p.shows(t, "customer", "stripe-test")
	search, searchDark := both("Search, with more than eight accounts")

	keep(account("git", pictureSite), localhost)
	popup(local, "No accounts", "Other accounts")
	unlisted, unlistedDark := both("None for this site")
	press(`#others li:last-child button`, "Add this site", "Sites")
	opened, openedDark := both("Another site’s account, opened")

	// Last: the browser finds no host from here on.
	p.x.ClosePopup(t)
	if err := os.Remove(filepath.Join(p.x.Dir, "NativeMessagingHosts", extension.HostName+".json")); err != nil {
		t.Fatal(err)
	}
	p.x.StopWorker(t)
	popup(pictureSite+"/login", "Set up acred", "Get acred")
	setup := light("acred not found")

	p.compose(t, filepath.Join(docs, "extension-ui.png"), []panel{
		accounts, filling, failed, dark,
		none, setup, settings, window,
		viewed, add, edit, editDark,
	})
	p.compose(t, filepath.Join(docs, "extension-all-accounts.png"), []panel{
		first, search, unlisted, opened,
		firstDark, searchDark, unlistedDark, openedDark,
	})
}

// compose writes the panels, four to a row and each under its label, as one PNG.
func (p person) compose(t *testing.T, path string, panels []panel) {
	t.Helper()
	dir := t.TempDir()
	page := `<!doctype html><meta charset="utf-8"><style>
body { margin: 0; padding: 26px 30px 30px; background: #d9d9d9; color: #222;
  font: 13px/18px system-ui; display: grid; grid-template-columns: repeat(4, 380px);
  gap: 32px 20px; align-items: start; }
figure { margin: 0 } figcaption { margin-bottom: 9px } img { display: block; border-radius: 8px }
</style>`
	for i, shot := range panels {
		name := fmt.Sprintf("%d.png", i)
		if err := os.WriteFile(filepath.Join(dir, name), shot.png, 0o600); err != nil {
			t.Fatal(err)
		}
		page += fmt.Sprintf(`<figure><figcaption>%s</figcaption><img srcset="%s %vx"></figure>`,
			shot.label, name, pictureScale)
	}
	index := filepath.Join(dir, "index.html")
	if err := os.WriteFile(index, []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	tab := p.x.OpenTab(t, "file://"+index)
	if err := os.WriteFile(path, p.clip(t, tab, 1640, 0), 0o644); err != nil {
		t.Fatal(err)
	}
}

// clip captures a page laid out width wide and height high, or as high as it is,
// in light.
func (p person) clip(t *testing.T, tab string, width, height int) []byte {
	t.Helper()
	var body float64
	eventually(t, "the page's size", func() bool {
		got := p.x.Eval(t, tab, `function () {
			const loaded = [...document.images].every((image) => image.complete)
			return loaded && document.body.getBoundingClientRect().height
		}`)
		return json.Unmarshal([]byte(got), &body) == nil && body > 0
	})
	if height == 0 {
		height = int(math.Ceil(body))
	}
	call := p.devtools(t, tab)
	call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": height, "deviceScaleFactor": pictureScale, "mobile": false,
	})
	call("Emulation.setEmulatedMedia", map[string]any{
		"features": []map[string]string{{"name": "prefers-color-scheme", "value": "light"}},
	})
	shot, err := base64.StdEncoding.DecodeString(call("Page.captureScreenshot", map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	return shot
}
