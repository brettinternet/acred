//go:build browser

// A sign-in form in a frame, which is filled only where both the frame's origin
// and the page's are the account's.
package e2e_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// framed is a page server, and an identity provider in its frames that signs in
// without cookies, which a browser withholds from a frame of another site.
type framed struct {
	page string // the server of the page around
	// away is another origin of the provider, which no account has.
	away string
	// same and cross are the provider's origins, of the page's site and of
	// another, which Chrome runs in another process.
	same, cross string

	mu     sync.Mutex
	posts  []string      // the path of each, if it held the password or a code
	leave  chan struct{} // closed to send the frame on /leaving away
	waited chan struct{} // closed once it waits for that
}

func newFramed(t *testing.T) *framed {
	t.Helper()
	f := &framed{leave: make(chan struct{}), waited: make(chan struct{})}
	const codeForm = `<form method="post" action="/done"><label>Verification code
<input name="code" autocomplete="one-time-code"></label><button>Verify</button></form>`
	provider := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		page := func(body string) { _, _ = io.WriteString(w, "<!doctype html>"+body) }
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			form, _ := url.ParseQuery(string(body))
			if form.Get("password") == password || form.Get("code") != "" {
				f.mu.Lock()
				f.posts = append(f.posts, r.URL.Path)
				f.mu.Unlock()
			}
		}
		switch r.URL.Path {
		// A username step, then a password page whose handler comes late: a
		// submit before it sends the form as the browser would.
		case "/late":
			page(`<form method="post" action="/late-password">` + userInput + `<button>Next</button></form>`)
		case "/late-password":
			page(`<form method="post" action="/unhandled">` + passwordInput + `<button>Sign in</button></form>
<script src="/handler.js"></script>`)
		case "/handler.js":
			time.Sleep(time.Second)
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = io.WriteString(w, `const form = document.querySelector("form");
form.addEventListener("submit", (e) => {
	e.preventDefault();
	fetch("/handled", {method: "POST", body: new URLSearchParams(new FormData(form))}).then(() => form.remove());
});`)
		// A username step that has the page around hide the frame, and then
		// asks for the password in the same document.
		case "/hides":
			page(`<form>` + userInput + `<button>Next</button></form><script>
const form = document.querySelector("form");
form.addEventListener("submit", (e) => {
	e.preventDefault();
	parent.postMessage("hide", "*");
	setTimeout(() => (form.innerHTML = '<input type="password" autocomplete="current-password"><button>Go</button>'), 200);
	form.addEventListener("submit", () => fetch("/hidden", {method: "POST", body: "password=" + encodeURIComponent(form[0].value)}));
}, {once: true});
</script>`)
		// A username step that goes on to the address in "to", or, without one,
		// has the page around ask for the password itself.
		case "/next":
			page(`<form>` + userInput + `<button>Next</button></form><script>
document.querySelector("form").addEventListener("submit", (e) => {
	e.preventDefault();
	const to = new URLSearchParams(location.search).get("to");
	if (to) location.href = to;
	else parent.postMessage("own", "*");
});
</script>`)
		case "/password":
			page(`<form method="post" action="/done">` + passwordInput + `<button>Sign in</button></form>`)
		// A sign-in after which the page around leaves.
		case "/leaves":
			page(`<form>` + userInputs + `<button>Sign in</button></form><script>
document.querySelector("form").addEventListener("submit", (e) => {
	e.preventDefault();
	parent.postMessage("leave", "*");
});
</script>`)
		case "/drops":
			page(`<form method="post" action="/dropped">` + userInputs + `<button>Sign in</button></form>`)
		case "/dropped":
			panic(http.ErrAbortHandler)
		case "/moves":
			page(`<form method="post" action="/moved">` + userInputs + `<button>Sign in</button></form>`)
		case "/moved":
			http.Redirect(w, r, f.away+"/code", http.StatusSeeOther)
		case "/hangs":
			page(`<script>onload = () => setTimeout(() => { for (;;) {} }, 100)</script>`)
		case "/signin":
			page(`<form method="post" action="/code">` + userInputs + `<button>Sign in</button></form>`)
		case "/code":
			page(codeForm)
		case "/leaving":
			page(codeForm + `<script>fetch("/wait").then((r) => r.text()).then((to) => (location.href = to))</script>`)
		case "/wait":
			close(f.waited)
			select {
			case <-f.leave:
				_, _ = io.WriteString(w, f.away+"/code")
			case <-r.Context().Done():
			}
		default:
			page("<p>Signed in</p>")
		}
	})
	serve := func(h http.Handler) string {
		s := httptest.NewServer(h)
		t.Cleanup(func() {
			s.CloseClientConnections()
			s.Close()
		})
		return s.URL
	}
	f.same = serve(provider)
	f.cross = strings.Replace(serve(provider), "127.0.0.1", "localhost", 1)
	f.away = serve(provider)
	// /?src=URL frames each src, with the style given to all of them.
	f.page = serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		body := "<!doctype html><h1>Application</h1>"
		if r.URL.Query().Has("form") {
			body += `<form method="post" action="/own">` + userInputs + `<button>Sign in</button></form>`
		}
		var sandbox string
		if r.URL.Query().Has("sandbox") {
			sandbox = fmt.Sprintf(`sandbox="%s"`, r.URL.Query().Get("sandbox"))
		}
		for _, src := range r.URL.Query()["src"] {
			body += fmt.Sprintf(`<iframe src="%s" style="%s" %s></iframe>`, src, r.URL.Query().Get("style"), sandbox)
		}
		if give, ok := ownFrames[r.URL.Query().Get("own")]; ok {
			body += `<iframe onload="document.title = 'loaded'"></iframe><script>
const frame = document.querySelector("iframe"), form = '<form>` + userInputs + `</form>';
` + give + `</script>`
		}
		body += `<script>onmessage = ({data}) => {
	const frame = document.querySelector("iframe");
	if (data === "hide") frame.style.opacity = 0;
	if (data === "leave") setTimeout(() => (location.href = "/"), 50);
	if (data === "own") {
		frame.remove();
		document.body.insertAdjacentHTML("beforeend", '<form method="post" action="/own">` + passwordInput + `<button>Sign in</button></form>');
	}
}</script>`
		_, _ = io.WriteString(w, body)
	}))
	return f
}

const (
	userInput     = `<input name="username" autocomplete="username">`
	passwordInput = `<input name="password" type="password" autocomplete="current-password">`
	userInputs    = userInput + passwordInput
)

// ownFrames gives a frame a form and no address of its own.
var ownFrames = map[string]string{
	"srcdoc":      `frame.srcdoc = form;`,
	"about:blank": `frame.contentDocument.body.innerHTML = form;`,
	"blob":        `frame.src = URL.createObjectURL(new Blob([form], {type: "text/html"}));`,
	"data":        `frame.src = "data:text/html," + encodeURIComponent(form);`,
}

func (f *framed) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posts)
}

// around is the address of a page with frames of the addresses.
func (f *framed) around(frames ...string) string {
	return f.page + "/?" + url.Values{"src": frames}.Encode()
}

// save replaces the test's account with one of these origins.
func (e *env) save(t *testing.T, origins ...string) {
	t.Helper()
	store, err := e.deps.OpenStore(vault.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = (&vault.Service{Store: store}).Save(t.Context(), vault.Account{
		Alias: alias, Origins: origins, Username: username, Password: password, TOTP: &e.totp,
		CreatedVia: vault.CreatedViaCLI,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFrames(t *testing.T) {
	overTransports(t, func(t *testing.T, e *env, browser chrometest.Transport) {
		f := newFramed(t)
		e.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
		open := func(t *testing.T, address string) string {
			t.Helper()
			_, page := browser.Open(t, address)
			return page
		}

		for name, frame := range map[string]string{"same site": f.same, "another site": f.cross} {
			t.Run(name, func(t *testing.T) {
				e.save(t, f.page, frame)
				before := len(f.received())
				got := e.cli(t, "", "fill", alias, "--target", open(t, f.around(frame+"/signin")))
				if got.Frame != frame || got.Origin != f.page || got.Steps != 2 || got.Ended != "done" {
					t.Errorf("answered %s", got.raw)
				}
				eventually(t, "both steps", func() bool {
					return slices.Equal(f.received()[before:], []string{"/code", "/done"})
				})
				entries, err := e.deps.Activity.Entries()
				if err != nil || len(entries) == 0 || entries[0].Origin != f.page || entries[0].Frame != frame {
					t.Errorf("recorded %+v, %v", entries, err)
				}
			})
		}

		before := len(f.received())
		t.Run("refused", func(t *testing.T) {
			page := open(t, f.around(f.cross+"/signin"))
			e.save(t, f.page)
			e.cli(t, acrederr.NoField, "fill", alias, "--target", page)
			e.save(t, f.cross)
			e.cli(t, acrederr.OriginNotAllowed, "fill", alias, "--target", page)

			e.save(t, f.page, f.same, f.cross)
			two := open(t, f.around(f.same+"/signin", f.cross+"/signin"))
			got := e.cli(t, acrederr.AmbiguousField, "fill", alias, "--target", two)
			if !strings.Contains(got.raw, f.same) || !strings.Contains(got.raw, f.cross) {
				t.Errorf("the frames are not listed: %s", got.raw)
			}
			for _, style := range []string{"display:none", "opacity:0", "position:absolute;left:-9999px"} {
				hidden := open(t, f.around(f.cross+"/signin")+"&style="+url.QueryEscape(style))
				e.cli(t, acrederr.NoField, "fill", alias, "--target", hidden)
			}
			if got := f.received()[before:]; len(got) != 0 {
				t.Errorf("the provider received %v", got)
			}
		})

		// Over CDP such a frame takes the origin of the page that made it, and the
		// extension is not let into one. Neither fills it.
		for kind := range ownFrames {
			t.Run("no address of its own: "+kind, func(t *testing.T) {
				e.save(t, f.page)
				target, page := browser.Open(t, f.page+"/?own="+url.QueryEscape(kind))
				eventually(t, "the frame", func() bool {
					return browser.Eval(t, target, `function () { return document.title }`) == `"loaded"`
				})
				e.cli(t, acrederr.NoField, "fill", alias, "--target", page, "--no-submit")
			})
		}

		t.Run("sandboxed", func(t *testing.T) {
			e.save(t, f.page, f.cross)
			address := f.around(f.cross+"/signin") + "&sandbox=allow-forms+allow-scripts"
			e.cli(t, acrederr.NoField, "fill", alias, "--target", open(t, address), "--no-submit")
			got := e.cli(t, "", "fill", alias, "--target", open(t, address+"+allow-same-origin"), "--no-submit")
			if got.Frame != f.cross {
				t.Errorf("answered %s", got.raw)
			}
		})

		// What is recorded and answered is where the password went.
		for _, tc := range []struct{ name, to, frame string }{
			{"the password in another frame", f.same + "/password", f.same},
			{"the password in the page", "", ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e.save(t, f.page, f.same, f.cross)
				first := f.cross + "/next?" + url.Values{"to": {tc.to}}.Encode()
				got := e.cli(t, "", "fill", alias, "--target", open(t, f.around(first)))
				entries, err := e.deps.Activity.Entries()
				if err != nil || len(entries) == 0 {
					t.Fatalf("recorded %+v, %v", entries, err)
				}
				if got.Steps != 2 || got.Frame != tc.frame || entries[0].Frame != tc.frame {
					t.Errorf("answered %s, recorded the frame %q", got.raw, entries[0].Frame)
				}
			})
		}

		// A command of the account takes a while, in which a page can hide its
		// frame.
		t.Run("hidden while a command runs", func(t *testing.T) {
			dir := t.TempDir()
			ran, done := filepath.Join(dir, "ran"), filepath.Join(dir, "done")
			store, err := e.deps.OpenStore(vault.Options{})
			if err != nil {
				t.Fatal(err)
			}
			err = (&vault.Service{Store: store}).Save(t.Context(), vault.Account{
				Alias: alias, Origins: []string{f.page, f.cross}, Username: username, CreatedVia: vault.CreatedViaCLI,
				PasswordCommand: fmt.Sprintf("touch %s; while [ ! -f %s ]; do sleep 0.05; done; echo %s",
					vault.ShellQuote(ran), vault.ShellQuote(done), vault.ShellQuote(password)),
			}, true)
			if err != nil {
				t.Fatal(err)
			}
			for name, style := range map[string]string{
				"invisible":    "visibility:hidden",
				"transparent":  "opacity:0",
				"off the page": "position:absolute;left:-9999px",
			} {
				t.Run(name, func(t *testing.T) {
					_ = os.Remove(ran)
					_ = os.Remove(done)
					target, page := browser.Open(t, f.around(f.cross+"/signin"))
					ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
					defer cancel()
					var got outcome
					var err error
					filled := make(chan struct{})
					go func() {
						defer close(filled)
						got, err = e.runCLI(ctx, "fill", alias, "--target", page, "--no-submit")
					}()
					defer func() { cancel(); <-filled }()
					eventually(t, "the command to run", func() bool {
						_, err := os.Stat(ran)
						return err == nil
					})
					browser.Eval(t, target, fmt.Sprintf(
						`function () { document.querySelector("iframe").style.cssText = %q }`, style))
					if err := os.WriteFile(done, nil, 0o600); err != nil {
						t.Fatal(err)
					}
					<-filled
					e.check(t, acrederr.NoField, "fill", got, err)
				})
			}
		})

		// Over CDP a call on the frame that the navigation takes is refused in
		// words of its own, which are no failure. It does so most times.
		t.Run("a page that leaves after the submit", func(t *testing.T) {
			e.save(t, f.page, f.cross)
			for range 10 {
				// Of the named fields, so that no next step is waited for.
				e.cli(t, "", "fill", alias, "--target", open(t, f.around(f.cross+"/leaves")),
					"--only", "username,password", "--submit")
			}
		})

		t.Run("the main frame first", func(t *testing.T) {
			e.save(t, f.page, f.cross)
			got := e.cli(t, "", "fill", alias, "--target", open(t, f.around(f.cross+"/signin")+"&form"), "--no-submit")
			if got.Frame != "" {
				t.Errorf("answered %s", got.raw)
			}
		})

		// A frame that did not load, as a blocked advertisement or one whose
		// address is no URL, is no reason to refuse the one that did.
		t.Run("beside a frame that did not load", func(t *testing.T) {
			e.save(t, f.page, f.cross)
			page := open(t, f.around("http://localhost:1/", "http://[", f.cross+"/signin"))
			got := e.cli(t, "", "fill", alias, "--target", page, "--no-submit")
			if got.Frame != f.cross {
				t.Errorf("answered %s", got.raw)
			}
		})

		// A sign-in goes on in a frame as in a page.
		extension := browser.Env == "ACRED_EXTENSION"
		lost := "failed"
		if extension {
			lost = "no_access"
		}
		for _, tc := range []struct {
			name, path, ended string
			posts             []string
		}{
			{"a step waits for the frame to load", "/late", "done", []string{"/handled"}},
			{"a frame hidden between steps gets no more", "/hides", "done", nil},
			// The extension cannot tell an error page in a frame from a frame
			// that it has no access to.
			{"a lost connection in the frame", "/drops", lost, []string{"/dropped"}},
			{"a frame that goes to another site", "/moves", "other_site", []string{"/moved"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e.save(t, f.page, f.cross)
				before := len(f.received())
				got := e.cli(t, "", "fill", alias, "--target", open(t, f.around(f.cross+tc.path)))
				if got.Ended != tc.ended {
					t.Errorf("answered %s", got.raw)
				}
				eventually(t, "the submits", func() bool { return len(f.received()[before:]) >= len(tc.posts) })
				if posts := f.received()[before:]; !slices.Equal(slices.Compact(posts), tc.posts) {
					t.Errorf("the provider received %v, want %v", posts, tc.posts)
				}
			})
		}

		// A code fill waits for its period after checking the origins and the
		// fields, as in TestTransports.
		t.Run("a frame that leaves while a code is waited for", func(t *testing.T) {
			e.save(t, f.page, f.cross)
			page := open(t, f.around(f.cross+"/leaving"))
			before := len(f.received())
			if left := period - time.Duration(time.Now().UnixNano())%period; left < 3*time.Second {
				time.Sleep(left)
			}
			e.deps.Queue.CacheDir = t.TempDir()
			if _, err := e.deps.Queue.Reserve(alias, period); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
			defer cancel()
			var got outcome
			var err error
			done := make(chan struct{})
			go func() {
				defer close(done)
				got, err = e.runCLI(ctx, "fill", alias, "--target", page, "--only", "totp", "--submit")
			}()
			defer func() { cancel(); <-done }()
			eventually(t, "the fill to reserve a period", func() bool {
				markers, err := filepath.Glob(filepath.Join(e.deps.Queue.CacheDir, "acred", "totp", "*", "*"))
				return err == nil && len(markers) == 2
			})
			<-f.waited
			close(f.leave)
			<-done
			e.check(t, acrederr.Navigated, "fill", got, err)
			if posts := f.received()[before:]; len(posts) != 0 {
				t.Errorf("the provider received %v", posts)
			}
		})

		// Last, since its process goes on spinning. The extension lists the
		// frames in one call, which a frame that hangs holds up.
		t.Run("beside a frame that hangs", func(t *testing.T) {
			e.save(t, f.page, f.same, f.cross)
			page := open(t, f.around(f.cross+"/hangs", f.same+"/signin"))
			time.Sleep(300 * time.Millisecond) // until it does
			if browser.Env == "ACRED_EXTENSION" {
				e.cli(t, acrederr.NoField, "fill", alias, "--target", page, "--no-submit")
				return
			}
			if got := e.cli(t, "", "fill", alias, "--target", page, "--no-submit"); got.Frame != f.same {
				t.Errorf("answered %s", got.raw)
			}
		})
	})
}

// A frame that is open gets nothing once the person takes back the site of the
// page around it, though its own site stays allowed.
func TestExtensionFrameLosesThePagesGrant(t *testing.T) {
	newEnv(t)
	x := chrometest.StartExtension(t, "127.0.0.1", "localhost")
	f := newFramed(t)
	transport := chrometest.Transport{Chrome: x.Chrome, Browser: x.Client}
	_, page := transport.Open(t, f.around(f.cross+"/signin"))
	frames, err := x.Client.Frames(t.Context(), page)
	if err != nil || len(frames) != 1 {
		t.Fatalf("Frames = %v, %v", frames, err)
	}
	realm, err := x.Client.OpenFrame(t.Context(), page, frames[0])
	if err != nil {
		t.Fatal(err)
	}
	defer realm.Close()
	if _, err := realm.Call(t.Context(), "origin", nil); err != nil {
		t.Fatal(err)
	}
	settings := x.OpenTab(t, "chrome://extensions/")
	x.EvalMain(t, settings, fmt.Sprintf(
		`chrome.developerPrivate.removeHostPermission(%q, "http://127.0.0.1/*")`, extension.ID))
	if _, err := realm.Call(t.Context(), "origin", nil); !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Fatalf("Call after the page's site was taken back = %v", err)
	}
}

// The click's access does not reach a frame of another origin: a person's fill
// reaches one only on a site that was allowed.
func TestPersonFillsAFrame(t *testing.T) {
	for _, tc := range []struct {
		name    string
		granted []string
		filled  bool
	}{
		{name: "the click alone"},
		{name: "the frame's site allowed", granted: []string{"localhost"}, filled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPerson(t, tc.granted...)
			f := newFramed(t)
			p.save(t, vault.Account{
				Alias: "provider", Origins: []string{f.page, f.cross}, Username: username, Password: password,
			})
			address := f.around(f.cross + "/signin")
			p.x.OpenTab(t, address)
			p.x.Click(t, address)
			p.choose(t, "provider")
			if !tc.filled {
				p.says(t, "No sign-in form on this page.")
				if got := f.received(); len(got) != 0 {
					t.Errorf("the provider received %v", got)
				}
				return
			}
			p.closes(t)
			eventually(t, "the password", func() bool { return slices.Equal(f.received(), []string{"/code"}) })
		})
	}
}
