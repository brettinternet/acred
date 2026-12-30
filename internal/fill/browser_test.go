//go:build browser

// These tests run the page script in headless Chrome: task test:browser.
package fill_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	username = "ann@example.com"
	password = "correct horse" // gitleaks:allow (test fixture)
)

const creds = `<input name="email" type="email"><input name="pw" type="password">`

const otpBox = `<input maxlength="1" name="d" autocomplete="one-time-code">`

var pages = map[string]string{
	"login": `<form method="post" action="/done">` + creds + `<button name="action" value="signin">Sign in</button></form>`,

	"identifier": `<form method="post" action="/done"><input name="q" aria-label="Search">
		<label>Username <input name="u"></label><button>Next</button></form>`,

	"search": `<form method="post" action="/done"><input type="text" name="q" placeholder="Search"><button>Go</button></form>`,

	"shadow": `<div id="host"></div><script>
		const root = document.getElementById("host").attachShadow({mode: "open"});
		root.innerHTML = '<form method="post" action="/done">` + creds + `<button>Sign in</button></form>';
	</script>`,

	"split": `<form method="post" action="/done">` + strings.Repeat(otpBox, 6) + `<button>Verify</button></form>`,

	"otp": `<form method="post" action="/done"><input name="zipcode"><input name="otp" inputmode="numeric" maxlength="6">
		<input type="submit" value="Verify"></form>`,

	"buttonless": `<form method="post" action="/done">` + creds + `</form>`,

	"formless": creds + `<button>Sign in</button>`,

	"two-passwords": `<form><input type="password"><input type="password"></form>`,

	"new-password": `<form method="post" action="/done">` + creds +
		`<input name="next" type="password" autocomplete="new-password"><button>Change</button></form>`,

	// The default button is enabled by the input; the later one is never the one.
	"disabled-button": `<form method="post" action="/done">` + creds + `
		<button id="go" name="action" value="signin" disabled>Sign in</button>
		<button name="action" value="google">Google</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input",
			() => setTimeout(() => go.disabled = false, 200));
	</script>`,

	"stays-disabled": `<form method="post" action="/done">` + creds + `<button disabled>Sign in</button></form>`,

	"self-submit": `<form method="post" action="/done">` + creds + `<button name="action" value="clicked">Sign in</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => e.target.form.requestSubmit());
	</script>`,

	"alert-on-submit": `<form>` + creds + `<button>Sign in</button></form><script>
		document.forms[0].addEventListener("submit", (e) => { e.preventDefault(); alert("wrong password"); });
	</script>`,

	"alert-on-input": `<form>` + creds + `<button>Sign in</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", () => alert("caps lock"));
	</script>`,

	"required-checkbox": `<form method="post" action="/done">` + creds +
		`<input type="checkbox" name="terms" required><button>Sign in</button></form>`,

	// The invalid control is outside the form element, and there is no button.
	"required-outside": `<form id="f" method="post" action="/done">` + creds + `</form>
		<input type="checkbox" name="terms" form="f" required>`,

	// The page validates for itself and signs in by script, despite the
	// unchecked box.
	"script-signin": `<form>` + creds + `<input type="checkbox" required><button>Sign in</button></form><script>
		const form = document.forms[0];
		form.querySelector("button").addEventListener("click", async (e) => {
			e.preventDefault();
			form.checkValidity();
			await fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			form.elements.pw.value = "";
		});
	</script>`,

	"delayed-submit": `<form method="post" action="/done">` + creds +
		`<input type="checkbox" required><button>Sign in</button></form><script>
		document.querySelector("button").addEventListener("click", (e) => {
			e.preventDefault();
			setTimeout(() => document.forms[0].requestSubmit(), 100);
		});
	</script>`,

	"identifier-alert": `<form><input name="u" autocomplete="username"><button>Next</button></form><script>
		document.forms[0].addEventListener("submit", (e) => { e.preventDefault(); alert("unknown user"); });
	</script>`,

	// Signed in by script, the page reveals its next step in the same form.
	"next-step": `<form>` + creds + `<button>Sign in</button></form><script>
		const form = document.forms[0];
		form.querySelector("button").addEventListener("click", async (e) => {
			e.preventDefault();
			await fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			form.insertAdjacentHTML("beforeend", '<input name="otp" required>');
		});
	</script>`,

	"identifier-hidden-required": `<form><input name="u" autocomplete="username">
		<input type="password" required hidden><button>Next</button></form><script>
		document.querySelector("button").addEventListener("click", (e) => e.preventDefault());
	</script>`,

	// Named fields shadow the form properties the page script reads.
	"shadowed-names": `<form method="post" action="/done">` + creds + `
		<input type="hidden" name="getRootNode"><input type="hidden" name="isConnected">
		<input type="hidden" name="addEventListener"><input type="hidden" name="elements"><button>Sign in</button></form>`,

	"keeps-value": `<form>` + creds + `<button>Sign in</button></form><script>
		document.forms[0].addEventListener("submit", (e) => e.preventDefault());
	</script>`,
}

type chrome struct {
	client *cdp.Client
	http   string // the debugging port's HTTP endpoint
}

func startChrome(t *testing.T) chrome {
	t.Helper()
	bin := os.Getenv("CHROME_PATH")
	for _, name := range []string{
		"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	} {
		if bin != "" {
			break
		}
		bin, _ = exec.LookPath(name)
	}
	if bin == "" {
		t.Fatal("Chrome not found: install it or set CHROME_PATH")
	}
	// Not t.TempDir: Chrome's children may still be writing when it is removed.
	dir, err := os.MkdirTemp("", "acred-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{
		"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + dir,
		"--no-first-run", "--no-default-browser-check", "--use-mock-keychain",
	}
	if runtime.GOOS == "linux" {
		args = append(args, "--no-sandbox")
	}
	cmd := exec.Command(bin, append(args, "about:blank")...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		timer := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		timer.Stop()
		_ = os.RemoveAll(dir)
	})

	deadline := time.Now().Add(30 * time.Second)
	for {
		client, err := cdp.Connect(t.Context(), cdp.Profile{Dir: dir})
		if err == nil {
			t.Cleanup(func() { _ = client.Close() })
			data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
			if err != nil {
				t.Fatal(err)
			}
			port, _, _ := strings.Cut(string(data), "\n")
			return chrome{client: client, http: "http://" + net.JoinHostPort("127.0.0.1", port)}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Chrome did not start: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// openTab opens address in a new tab, waits for it to load, and closes it when
// the test ends. It returns the page target ID.
func (c chrome) openTab(t *testing.T, address string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, c.http+"/json/new?"+url.QueryEscape(address), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var target struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&target); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if res, err := http.Get(c.http + "/json/close/" + target.ID); err == nil {
			res.Body.Close()
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for c.eval(t, target.ID, `function () { return location.href !== "about:blank" && document.readyState }`) != `"complete"` {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not load", address)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return target.ID
}

// eval runs function in the tab and returns its JSON, or "" while it cannot run.
func (c chrome) eval(t *testing.T, id, function string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	realm, err := c.client.Open(ctx, id)
	if err != nil {
		return ""
	}
	defer realm.Close()
	raw, err := realm.Call(ctx, function)
	if err != nil {
		return ""
	}
	return string(raw)
}

// values returns the value of every input, including those in shadow roots.
const values = `function () {
	const all = (root) => [...root.querySelectorAll("*")].flatMap((el) =>
		[...(el.tagName === "INPUT" && el.type !== "submit" ? [el.value] : []), ...(el.shadowRoot ? all(el.shadowRoot) : [])]);
	return all(document);
}`

func TestPageScript(t *testing.T) {
	var mu sync.Mutex
	var posts []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/done" {
			_ = r.ParseForm()
			mu.Lock()
			posts = append(posts, r.PostForm)
			mu.Unlock()
			_, _ = w.Write([]byte("<p>done</p>"))
			return
		}
		_, _ = w.Write([]byte("<!doctype html>" + pages[r.URL.Path[1:]]))
	}))
	t.Cleanup(server.Close)

	config, err := totp.Parse("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	err = accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{server.URL}, Username: username, Password: password,
		TOTP: &config, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	browser := startChrome(t)
	now := time.Unix(3_000_000, 0) // the start of a step, so no fill waits
	code := config.Code(now)

	form := func(pairs ...string) url.Values {
		v := url.Values{}
		for i := 0; i < len(pairs); i += 2 {
			v.Add(pairs[i], pairs[i+1])
		}
		return v
	}
	login := form("email", username, "pw", password)
	signin := form("email", username, "pw", password, "action", "signin")
	both := []string{"username", "password"}

	tests := []struct {
		page      string
		name      string
		totp      bool
		noSubmit  bool
		code      string // refusal, empty for success
		filled    []string
		submitted bool       // for page_unresponsive
		post      url.Values // what the server must receive
		values    []string   // what the inputs must hold afterwards
	}{
		{page: "login", filled: both, post: signin},
		{page: "identifier", filled: []string{"username"}, post: form("q", "", "u", username)},
		{page: "search", code: acrederr.NoField, values: []string{""}},
		{page: "shadow", filled: both, post: login},
		{page: "split", totp: true, filled: []string{"totp"}, post: url.Values{"d": strings.Split(code, "")}},
		{page: "otp", totp: true, filled: []string{"totp"}, post: form("zipcode", "", "otp", code)},
		{page: "buttonless", filled: both, post: login},
		{page: "formless", code: acrederr.NoSubmitControl, values: []string{"", ""}},
		{page: "formless", name: "no submit", noSubmit: true, filled: both, values: []string{username, password}},
		{page: "two-passwords", code: acrederr.AmbiguousField, values: []string{"", ""}},
		{page: "new-password", filled: both, post: form("email", username, "pw", password, "next", "")},
		{page: "disabled-button", filled: both, post: signin},
		{page: "stays-disabled", code: acrederr.NoSubmitControl, values: []string{username, ""}},
		{page: "self-submit", filled: both, post: login},
		{page: "required-checkbox", code: acrederr.SubmitBlocked, values: []string{username, "", "on"}},
		{page: "required-outside", code: acrederr.SubmitBlocked, values: []string{username, "", "on"}},
		{page: "script-signin", filled: both, post: login},
		{page: "delayed-submit", code: acrederr.SubmitBlocked, values: []string{username, "", "on"}},
		{page: "identifier-alert", filled: []string{"username"}},
		{page: "next-step", filled: both, post: login},
		{page: "identifier-hidden-required", filled: []string{"username"}},
		{page: "shadowed-names", filled: both, post: form("email", username, "pw", password,
			"getRootNode", "", "isConnected", "", "addEventListener", "", "elements", "")},
		{page: "alert-on-submit", code: acrederr.PageUnresponsive, submitted: true},
		{page: "alert-on-input", code: acrederr.PageUnresponsive},
		{page: "keeps-value", filled: both, values: []string{username, ""}},
	}
	for _, tc := range tests {
		t.Run(strings.TrimSpace(tc.page+" "+tc.name), func(t *testing.T) {
			mu.Lock()
			posts = nil
			mu.Unlock()
			id := browser.openTab(t, server.URL+"/"+tc.page)
			filler := &fill.Filler{
				Browser:     browser.client,
				Accounts:    accounts,
				Queue:       &totp.Queue{CacheDir: t.TempDir(), Now: func() time.Time { return now }},
				CallTimeout: 3 * time.Second,
				SubmitWait:  time.Second,
			}
			run := filler.Login
			if tc.totp {
				run = filler.TOTP
			}
			// An explicit target: the tab of an open dialog may outlive its subtest.
			result, err := run(t.Context(), "site", fill.Options{TargetID: id, Submit: !tc.noSubmit})
			if tc.code != "" {
				e, ok := err.(*acrederr.Error)
				if !ok || e.Code != tc.code {
					t.Fatalf("error = %v, want %s", err, tc.code)
				}
				if tc.code == acrederr.PageUnresponsive && e.Details["submitted"] != tc.submitted {
					t.Errorf("details = %v, want submitted %v", e.Details, tc.submitted)
				}
			} else if err != nil {
				t.Fatal(err)
			} else if !slices.Equal(result.Filled, tc.filled) || result.Submitted == tc.noSubmit {
				t.Errorf("result = %+v", result)
			}

			// The click happens after the call that schedules it returns.
			deadline := time.Now().Add(5 * time.Second)
			for tc.post != nil {
				mu.Lock()
				n := len(posts)
				mu.Unlock()
				if n > 0 || time.Now().After(deadline) {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			var want []url.Values
			if tc.post != nil {
				want = []url.Values{tc.post}
			}
			if len(posts) != len(want) || len(want) > 0 && posts[0].Encode() != want[0].Encode() {
				t.Errorf("posts = %v, want %v", posts, want)
			}
			if tc.values != nil {
				wantJSON, _ := json.Marshal(tc.values)
				if got := browser.eval(t, id, values); got != string(wantJSON) {
					t.Errorf("values = %s, want %s", got, wantJSON)
				}
			}
		})
	}
}
