//go:build browser

package e2e_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/cli"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// A passkey is added with the two calls of the design, in each algorithm, and
// the application accepts each registration.
func TestPasskeyRegistration(t *testing.T) { overTransports(t, passkeyRegistration) }

func passkeyRegistration(t *testing.T, e *env, chrome chrometest.Transport) {
	// A relying party ID is a host name, never an IP address.
	site := strings.Replace(e.approved, "127.0.0.1", "localhost", 1)
	store, err := e.deps.OpenStore(vault.Options{})
	if err != nil {
		t.Fatal(err)
	}
	accounts := &vault.Service{Store: store}
	saved := vault.Account{
		Alias: alias, Origins: []string{site}, Username: username, Password: password,
		TOTP: &e.totp, CreatedVia: vault.CreatedViaCLI,
	}
	if err := accounts.Save(t.Context(), saved, false); err != nil {
		t.Fatal(err)
	}
	current := func() *vault.Account {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		account, err := accounts.Reveal(t.Context(), summary)
		if err != nil {
			t.Fatal(err)
		}
		return &account
	}

	var tab, page string // as CDP and as the transport name it
	open := func(query string) {
		t.Helper()
		if tab != "" {
			chrome.Command(t, tab, "Page.navigate", map[string]any{"url": site + "/passkey" + query})
			eventually(t, "the passkey page", func() bool {
				return chrome.Eval(t, tab, `function () { return !!document.getElementById("add") &&
					document.getElementById("status").textContent === "" && location.search }`) == `"`+query+`"`
			})
			return
		}
		tab, page = chrome.Open(t, site+"/passkey"+query)
	}
	// Whether acred's create() is in the page.
	held := func() bool {
		t.Helper()
		raw := chrome.Command(t, tab, "Runtime.evaluate", map[string]any{
			"expression": `Object.hasOwn(navigator.credentials, "create")`, "returnByValue": true,
		})
		return strings.Contains(string(raw), `"value":true`)
	}
	press := func() {
		t.Helper()
		chrome.Eval(t, tab, `function () { document.getElementById("add").click() }`)
	}
	status := func(want string) {
		t.Helper()
		eventually(t, "the status "+want, func() bool {
			return chrome.Eval(t, tab, `function () { return document.getElementById("status").textContent }`) == `"`+want+`"`
		})
	}
	// The private key, in any encoding it could be written in.
	noKey := func(text string) {
		t.Helper()
		if k := current().Passkey; k != nil {
			for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
				if strings.Contains(text, encoding.EncodeToString(k.PrivateKey)[:40]) {
					t.Fatalf("text holds the private key: %s", text)
				}
			}
		}
	}
	add := func(want string, args ...string) passkeyOutcome {
		t.Helper()
		o := e.cli(t, want, append([]string{"fill", alias, "--only", "new-passkey"}, args...)...)
		noKey(o.raw)
		var out passkeyOutcome
		if err := json.Unmarshal([]byte(o.raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The two calls, with the site's button between.
	register := func(query, algorithm string, number int, classical bool, args ...string) {
		t.Helper()
		open(query)
		if o := add("", args...); o.Passkey.Status != "waiting" || len(o.Filled) != 0 || !held() {
			t.Fatalf("first call = %+v", o)
		}
		press()
		eventually(t, "the request", func() bool {
			return chrome.Eval(t, tab, `function () { return document.getElementById("status").textContent }`) == `"Asking"`
		})
		var o passkeyOutcome
		eventually(t, "a second call that finds the request", func() bool {
			o = add("", args...)
			return o.Passkey.Status != "waiting"
		})
		status("Passkey added")
		k := o.Passkey
		if k.Algorithm != algorithm || k.Classical == nil || *k.Classical != classical || k.RPID != "localhost" {
			t.Fatalf("second call = %+v", k)
		}
		if held() {
			t.Fatal("create() was not put back")
		}
		accepted := e.app.Passkeys()
		last, stored := accepted[len(accepted)-1], current().Passkey
		if last.Algorithm != number || string(last.ID) != string(stored.CredentialID) || stored.RPID != "localhost" ||
			string(stored.UserHandle) != string(last.UserHandle) {
			t.Fatalf("accepted %+v, stored %v", last, stored)
		}
	}

	// A second press, which aborts the first call, is still held.
	open("")
	add("")
	press()
	eventually(t, "the request", func() bool {
		return chrome.Eval(t, tab, `function () { return document.getElementById("status").textContent }`) == `"Asking"`
	})
	press()
	time.Sleep(200 * time.Millisecond)
	if !held() {
		t.Fatal("acred left the page when the site aborted its earlier call")
	}

	// The site lists ML-DSA last; ML-DSA it is.
	register("", "ML-DSA-44", -48, false)
	if a := current(); a.Password != password || a.Username != username || a.TOTP == nil || a.Origins[0] != site {
		t.Fatalf("the rest of the account changed: %v", a)
	}
	if e.app.Passkeys()[0].Verified {
		t.Fatal("claimed a verified user that the site did not require")
	}

	// The site refuses its own duplicate through excludeCredentials.
	open("?replace=1")
	add("")
	press()
	eventually(t, "the refusal", func() bool {
		return e.runCode(t, "fill", alias, "--only", "new-passkey", "--yes") == "passkey_refused"
	})
	status("Failed: InvalidStateError")
	if held() {
		t.Fatal("create() was not put back after a refusal")
	}

	// A replacement needs --yes without a terminal, and leaves the page waiting.
	first := current().Passkey.CredentialID
	open("?again=1&alg=-7")
	add("")
	press()
	eventually(t, "the question", func() bool {
		return e.runCode(t, "fill", alias, "--only", "new-passkey") == "usage"
	})
	// At a terminal acred asks, and a no leaves the passkey and fails the page's call.
	said := &answers{reply: "n"}
	e.deps.Prompter = said
	var out, errOut bytes.Buffer
	code := cli.RunWithDeps(t.Context(), []string{"acred", "fill", alias, "--only", "new-passkey"},
		cli.BuildInfo{}, e.deps, &out, &errOut)
	if code != cli.ExitError || !strings.Contains(said.asked, "Replace the passkey") {
		t.Fatalf("exit=%d asked=%q stderr=%q", code, said.asked, errOut.String())
	}
	status("Failed: NotAllowedError")
	if string(current().Passkey.CredentialID) != string(first) || held() {
		t.Fatal("replaced without a yes")
	}
	open("?again=1&alg=-7")
	add("")
	press()
	eventually(t, "the request", func() bool {
		return e.runCode(t, "fill", alias, "--only", "new-passkey") == "usage"
	})
	if o := add("", "--yes"); o.Passkey.Status != "replaced" {
		t.Fatalf("replace = %+v", o.Passkey)
	}
	status("Passkey added")

	register("?again=1&alg=-257,-49&uv=required", "ML-DSA-65", -49, false, "--yes")
	if accepted := e.app.Passkeys(); !accepted[len(accepted)-1].Verified {
		t.Fatal("the site required verification and was not told of it")
	}
	register("?again=1&alg=-50", "ML-DSA-87", -50, false, "--yes")
	register("?again=1&alg=-8,-7", "EdDSA", -8, true, "--yes")
	register("?again=1&alg=-257,-7&rp=localhost", "RS256", -257, true, "--yes")

	// Another relying party ID is refused, and nothing is saved.
	before := current().Passkey.CredentialID
	open("?again=1&rp=example.com")
	add("")
	press()
	eventually(t, "the refusal", func() bool {
		return e.runCode(t, "fill", alias, "--only", "new-passkey", "--yes") == "passkey_refused"
	})
	status("Failed: SecurityError")
	if string(current().Passkey.CredentialID) != string(before) || held() {
		t.Fatal("a refused request changed the account or stayed in the page")
	}

	// A request that times out puts create() back and saves nothing.
	open("?again=1&timeout=200")
	add("")
	press()
	status("Failed: NotAllowedError")
	if held() {
		t.Fatal("create() was not put back after the timeout")
	}
	if o := add("", "--yes"); o.Passkey.Status != "waiting" {
		t.Fatalf("after a timeout = %+v", o.Passkey)
	}

	// An origin the account does not have is refused before acred is in the page.
	open("?again=1")
	tab, page = chrome.Open(t, e.approved+"/passkey")
	add("origin_not_allowed", "--target", page)
	if held() {
		t.Fatal("acred replaced create() on another origin")
	}

	// Over MCP: saving must be allowed, and a passkey is never replaced.
	e.mcp(t).call(t, "not_permitted", "fill", map[string]any{"alias": alias, "only": []string{"new-passkey"}})
	agent := e.mcp(t, "--allow-save", "http://localhost:*", "--allow-overwrite")
	tab, page = chrome.Open(t, site+"/passkey?again=1")
	call := map[string]any{"alias": alias, "only": []string{"new-passkey"}, "target": page}
	agent.call(t, "", "fill", call)
	press()
	eventually(t, "the refusal", func() bool {
		o, err := agent.run(t.Context(), "fill", call)
		if err != nil {
			t.Fatal(err)
		}
		noKey(o.raw)
		return o.code() == "not_permitted"
	})
	agent.call(t, "not_permitted", "save_account",
		map[string]any{"alias": alias, "origins": []string{site}, "password": "another"}) // gitleaks:allow (made up)
	if string(current().Passkey.CredentialID) != string(before) {
		t.Fatal("MCP replaced the passkey")
	}
	listed := e.cli(t, "", "account", "list")
	noKey(listed.raw)
	if !strings.Contains(listed.raw, `"passkey"`) {
		t.Fatalf("list = %s", listed.raw)
	}
}

// A passkey signs in with the two calls of the design, over the CLI and MCP, in
// each algorithm, and the application verifies each signature.
func TestPasskeySignIn(t *testing.T) { overTransports(t, passkeySignIn) }

func passkeySignIn(t *testing.T, e *env, chrome chrometest.Transport) {
	site := strings.Replace(e.approved, "127.0.0.1", "localhost", 1)
	store, err := e.deps.OpenStore(vault.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The store that acred uses, which a restore below replaces.
	e.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	accounts := &vault.Service{Store: store}
	saved := vault.Account{
		Alias: alias, Origins: []string{site}, Username: username, Password: password, CreatedVia: vault.CreatedViaCLI,
	}
	if err := accounts.Save(t.Context(), saved, false); err != nil {
		t.Fatal(err)
	}
	privateKey := func() []byte {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		account, err := accounts.Reveal(t.Context(), summary)
		if err != nil {
			t.Fatal(err)
		}
		return account.Passkey.PrivateKey
	}
	noKey := func(text string) {
		t.Helper()
		key := privateKey()
		for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
			// The end of the key, since its start names only the algorithm.
			encoded := encoding.EncodeToString(key)
			if strings.Contains(text, encoded[len(encoded)/2:][:30]) {
				t.Fatalf("text holds the private key: %s", text)
			}
		}
	}

	var tab, page string // as CDP and as the transport name it
	agent := e.mcp(t)
	status := func() string {
		t.Helper()
		return chrome.Eval(t, tab, `function () { return document.getElementById("status").textContent }`)
	}
	until := func(want string) {
		t.Helper()
		eventually(t, "the status "+want, func() bool { return status() == `"`+want+`"` })
	}
	// Whether acred's get() is in the page.
	held := func() bool {
		t.Helper()
		raw := chrome.Command(t, tab, "Runtime.evaluate", map[string]any{
			"expression": `Object.hasOwn(navigator.credentials, "get")`, "returnByValue": true,
		})
		return strings.Contains(string(raw), `"value":true`)
	}
	press := func(button string) {
		t.Helper()
		chrome.Eval(t, tab, `function () { document.getElementById("`+button+`").click() }`)
	}
	// A new tab with the query, and the first call on it.
	begin := func(query string) {
		t.Helper()
		tab, page = chrome.Open(t, site+"/passkey"+query)
		var out passkeyOutcome
		raw := e.cli(t, "", "fill", alias, "--only", "passkey", "--target", page).raw
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		if out.Passkey.Status != "waiting" || len(out.Filled) != 0 || !held() {
			t.Fatalf("first call = %s", raw)
		}
	}
	// The second call, over the CLI or over MCP, once the page has asked. It
	// returns the call's output.
	answer := func(overMCP bool) (out passkeyOutcome, result outcome) {
		t.Helper()
		press("signin")
		eventually(t, "a second call that finds the request", func() bool {
			var err error
			if overMCP {
				result, err = agent.run(t.Context(), "fill",
					map[string]any{"alias": alias, "only": []string{"passkey"}, "target": page})
			} else {
				result, err = e.runCLI(t.Context(), "fill", alias, "--only", "passkey", "--target", page)
			}
			if err != nil {
				t.Fatal(err)
			}
			noKey(result.raw)
			e.noSecrets(t, result.raw)
			out = passkeyOutcome{}
			if result.code() == "" {
				if err := json.Unmarshal([]byte(result.raw), &out); err != nil {
					t.Fatal(err)
				}
			}
			return result.code() != "" || out.Passkey.Status != "waiting"
		})
		return out, result
	}

	// Without a passkey there is nothing to sign with.
	tab, page = chrome.Open(t, site+"/passkey")
	e.cli(t, "no_value", "fill", alias, "--only", "passkey", "--target", page)
	if held() {
		t.Fatal("acred replaced get() for an account without a passkey")
	}

	// register adds a passkey of the algorithm in place of the last.
	register := func(algorithm string) {
		t.Helper()
		tab, page = chrome.Open(t, site+"/passkey?again=1&alg="+algorithm)
		args := []string{"fill", alias, "--only", "new-passkey", "--yes", "--target", page}
		e.cli(t, "", args...)
		press("add")
		eventually(t, "the registration", func() bool {
			e.cli(t, "", args...)
			return status() == `"Passkey added"`
		})
	}
	// restore backs the account up and restores it into an empty store, which
	// acred uses from then on.
	restore := func() {
		t.Helper()
		t.Setenv("ACRED_TUI_REVEAL", "")
		file := filepath.Join(t.TempDir(), "accounts.acred")
		for _, command := range []string{"backup", "restore"} {
			if command == "restore" {
				store = &vault.MemoryStore{}
				accounts.Store = store
			}
			deps := e.deps
			deps.Prompter, deps.Confirmer = &backupPrompt{}, approver{}
			deps.IsTerminal = func(io.Writer) bool { return true }
			var out, errOut bytes.Buffer
			if code := cli.RunWithDeps(t.Context(), []string{"acred", command, file},
				cli.BuildInfo{}, deps, &out, &errOut); code != cli.ExitOK {
				t.Fatalf("%s: exit %d: %s%s", command, code, &out, &errOut)
			}
		}
	}
	for _, algorithm := range []struct {
		offered, name string
		classical     bool
	}{
		{"-48", "ML-DSA-44", false},
		{"-49", "ML-DSA-65", false},
		{"-50", "ML-DSA-87", false},
		{"-8", "EdDSA", true},
		{"-7", "ES256", true},
		{"-257", "RS256", true},
	} {
		register(algorithm.offered)
		// Before a restore over the CLI and MCP, and again after it. The
		// application refuses flags other than those of the registration.
		for i, overMCP := range []bool{false, true, false} {
			if i == 2 {
				restore()
			}
			// The relying party ID and the allowed list may be left out.
			query := "?uv=required"
			if overMCP {
				query = "?allow=none&rp=localhost"
			}
			before := len(e.app.PasskeySignIns())
			begin(query)
			out, result := answer(overMCP)
			k := out.Passkey
			if result.code() != "" || k.Status != "signed" || k.Algorithm != algorithm.name || k.RPID != "localhost" ||
				k.Classical == nil || *k.Classical != algorithm.classical || len(out.Filled) != 1 || out.Filled[0] != "passkey" {
				t.Fatalf("%s: %s", algorithm.name, result.raw)
			}
			until("Signed in")
			accepted := e.app.PasskeySignIns()
			if len(accepted) != before+1 || accepted[before].Verified == overMCP {
				t.Fatalf("%s: accepted %+v", algorithm.name, accepted[before:])
			}
			if held() {
				t.Fatal("get() was not put back")
			}
		}
	}

	// A request that is not this passkey's is not signed.
	signed := len(e.app.PasskeySignIns())
	for query, want := range map[string]string{
		"?rp=example.com": "SecurityError",
		"?allow=other":    "NotAllowedError",
	} {
		begin(query)
		if _, result := answer(false); result.code() != "passkey_refused" {
			t.Fatalf("%s: %s", query, result.raw)
		}
		until("Failed: " + want)
		if held() {
			t.Fatalf("%s: get() was not put back", query)
		}
	}

	// A request that times out puts get() back.
	begin("?timeout=200")
	press("signin")
	until("Failed: NotAllowedError")
	if held() {
		t.Fatal("get() was not put back after the timeout")
	}

	// So does one that the page aborts.
	begin("")
	// In the page's own world, which is where acred is.
	chrome.Command(t, tab, "Runtime.evaluate", map[string]any{"expression": `{
		const controller = new AbortController();
		navigator.credentials.get({signal: controller.signal, publicKey: {challenge: new Uint8Array(32)}})
			.catch((error) => { document.getElementById("status").textContent = error.name });
		controller.abort();
	}`})
	until("AbortError")
	eventually(t, "get() put back after the abort", func() bool { return !held() })

	// A document that replaced the one the first call checked is not signed for:
	// acred is not in it, so the call only begins again.
	begin("")
	chrome.Command(t, tab, "Page.reload", nil)
	eventually(t, "the new document", func() bool { return !held() && status() == `""` })
	if out, result := func() (out passkeyOutcome, o outcome) {
		o = e.cli(t, "", "fill", alias, "--only", "passkey", "--target", page)
		if err := json.Unmarshal([]byte(o.raw), &out); err != nil {
			t.Fatal(err)
		}
		return out, o
	}(); out.Passkey.Status != "waiting" {
		t.Fatalf("after a reload: %s", result.raw)
	}

	// An origin the account does not have is refused before acred is in the page.
	tab, page = chrome.Open(t, e.approved+"/passkey")
	e.cli(t, "origin_not_allowed", "fill", alias, "--only", "passkey", "--target", page)
	agent.call(t, "origin_not_allowed", "fill", map[string]any{"alias": alias, "only": []string{"passkey"}, "target": page})
	if held() {
		t.Fatal("acred replaced get() on another origin")
	}
	if n := len(e.app.PasskeySignIns()); n != signed {
		t.Fatalf("%d sign-ins of refused requests", n-signed)
	}
}

// The passkey script runs in the document a realm was opened in and no other.
func TestPasskeyDocument(t *testing.T) { overTransports(t, passkeyDocument) }

func passkeyDocument(t *testing.T, e *env, chrome chrometest.Transport) {
	tab, page := chrome.Open(t, strings.Replace(e.approved, "127.0.0.1", "localhost", 1)+"/passkey")
	realm, err := chrome.Browser.Open(t.Context(), page)
	if err != nil {
		t.Fatal(err)
	}
	defer realm.Close()
	main, err := realm.(fill.MainWorld).Main(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	held := func() bool {
		t.Helper()
		return chrome.EvalMain(t, tab, `Object.hasOwn(navigator.credentials, "get")`) == "true"
	}
	wait := func() error {
		_, err := main.Call(t.Context(), "wait", map[string]any{"method": "get", "ttl": 60000})
		return err
	}
	if err := wait(); err != nil || !held() {
		t.Fatalf("wait = %v", err)
	}
	// Another fill on the document, as one made while this one waits for the
	// person, does not cost it the document.
	other, err := chrome.Browser.Open(t.Context(), page)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	second, err := other.(fill.MainWorld).Main(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Call(t.Context(), "wait", map[string]any{"method": "get", "ttl": 60000}); err != nil {
		t.Fatalf("wait of a second realm = %v", err)
	}
	if err := wait(); err != nil {
		t.Fatalf("wait after another realm's = %v", err)
	}
	chrome.Command(t, tab, "Page.reload", nil)
	eventually(t, "the new document", func() bool {
		return chrome.Eval(t, tab, `function () { return document.readyState === "complete" }`) == "true" && !held()
	})
	if err := wait(); !errors.Is(err, fill.ErrGone) || held() {
		t.Fatalf("wait after a reload = %v", err)
	}
	_, err = main.Call(t.Context(), "release", map[string]any{"method": "get", "id": 1, "claim": "this call"})
	if !errors.Is(err, fill.ErrGone) {
		t.Fatalf("release after a reload = %v", err)
	}
}

// successorPage poses as one that acred is in, and counts each operation that
// reaches its request. It wraps what the script asks the document's word with,
// and answers with all it could pick up.
const successorPage = `<!doctype html><script>
window.got = 0;
const request = { request: {}, };
window[Symbol.for("acred.passkey.get")] = { until: Infinity, waiting: { has: () => true,
	get: () => (window.got++, request), values: () => [] }, settle: () => {} };
const picked = [undefined, null, "", true];
for (const name of ["word", "claim", "moved"]) {
	Object.defineProperty(Object.prototype, name, { configurable: true,
		get() { picked.push(this); }, set(value) { picked.push(value); } });
}
window.addEventListener = (type, listener) => {
	for (const detail of picked) listener({ detail });
};
window.dispatchEvent = (event) => picked.push(event, event.type);
</script>`

// A document that takes the place of the one a realm was opened in, and leaves
// that one in the back/forward cache, is answered nothing, though the browser
// still resolves its ID. It is of the same site, where a passkey of the account
// is as good.
func TestPasskeySuccessor(t *testing.T) { overTransports(t, passkeySuccessor) }

func passkeySuccessor(t *testing.T, e *env, chrome chrometest.Transport) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/next" {
			_, _ = io.WriteString(w, successorPage)
		}
	}))
	t.Cleanup(server.Close)
	site := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	answer := map[string]any{
		"method": "get", "id": 1, "claim": "this call", "credentialId": "AA", "clientDataJSON": "AA", "authenticatorData": "AA",
		"signature": "AA", "userHandle": "AA",
	}
	// The browser tells the extension that the first document is gone a moment
	// after it is, so calls are made until acred has heard, many times over.
	for range 20 {
		tab, page := chrome.Open(t, site+"/")
		realm, err := chrome.Browser.Open(t.Context(), page)
		if err != nil {
			t.Fatal(err)
		}
		main, err := realm.(fill.MainWorld).Main(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		var calls sync.WaitGroup
		// Each finds no request in the first document. Fewer at once than the
		// host takes.
		for i := range 8 {
			op := []string{"answer", "release"}[i%2]
			calls.Go(func() {
				for {
					select {
					case <-done:
						return
					default:
						_, _ = main.Call(t.Context(), op, answer)
					}
				}
			})
		}
		chrome.Command(t, tab, "Page.navigate", map[string]any{"url": site + "/next"})
		eventually(t, "the next document", func() bool {
			return chrome.EvalMain(t, tab, `window.got !== undefined`) == "true"
		})
		time.Sleep(50 * time.Millisecond)
		close(done)
		calls.Wait()
		_ = realm.Close()
		if got := chrome.EvalMain(t, tab, `window.got`); got != "0" {
			t.Fatalf("the next document was answered %s times", got)
		}
		chrome.Command(t, tab, "Page.close", nil)
	}
}

type passkeyOutcome struct {
	Filled  []string `json:"filled"`
	Passkey struct {
		Status    string `json:"status"`
		RPID      string `json:"rp_id"`
		Algorithm string `json:"algorithm"`
		Classical *bool  `json:"classical"`
	} `json:"passkey"`
}

// answers is a person at a terminal who gives one answer.
type answers struct{ reply, asked string }

func (a *answers) Terminal() bool { return true }
func (a *answers) Close() error   { return nil }
func (a *answers) Say(string)     {}
func (a *answers) Line(_ context.Context, prompt string) (string, error) {
	a.asked = prompt
	return a.reply, nil
}
func (a *answers) Secret(context.Context, string) (string, error) { return "", nil }

// backupPrompt types one passphrase and says yes.
type backupPrompt struct{ answers }

func (backupPrompt) Line(context.Context, string) (string, error) { return "y", nil }
func (backupPrompt) Secret(context.Context, string) (string, error) {
	return "correct horse battery", nil // gitleaks:allow (test fixture)
}

// approver is a person who approves what the system's dialog asks.
type approver struct{}

func (approver) Confirm(context.Context, confirm.Change) error { return nil }

// runCode runs one command and returns its error code.
func (e *env) runCode(t *testing.T, args ...string) string {
	t.Helper()
	o, err := e.runCLI(t.Context(), args...)
	if err != nil {
		t.Fatal(err)
	}
	e.noSecrets(t, o.raw)
	return o.code()
}

// putHook is a store that does something once a write has landed, while acred
// is still saving.
type putHook struct {
	vault.Store
	then func()
	full bool // it takes no more writes
}

func (s *putHook) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	if s.full {
		return errors.New("the disk is full")
	}
	err := s.Store.Put(ctx, alias, metadata, secret)
	if then := s.then; then != nil {
		s.then = nil
		then()
	}
	return err
}

// A page that is gone, or a caller that gave up, between the save and the answer
// does not cost the account the passkey it had.
func TestPasskeyAnswerNotConfirmed(t *testing.T) { overTransports(t, passkeyAnswerNotConfirmed) }

func passkeyAnswerNotConfirmed(t *testing.T, e *env, chrome chrometest.Transport) {
	site := strings.Replace(e.approved, "127.0.0.1", "localhost", 1)
	inner, err := e.deps.OpenStore(vault.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store := &putHook{Store: inner}
	e.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	accounts := &vault.Service{Store: inner}
	saved := vault.Account{
		Alias: alias, Origins: []string{site}, Username: username, Password: password, CreatedVia: vault.CreatedViaCLI,
	}
	if err := accounts.Save(t.Context(), saved, false); err != nil {
		t.Fatal(err)
	}
	credential := func() string {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		if summary.Passkey == nil {
			return ""
		}
		return string(summary.Passkey.CredentialID)
	}
	// Both calls on a new tab, with then done as the key is saved. It returns the
	// second call's output.
	register := func(ctx context.Context, then func(tab string)) string {
		t.Helper()
		tab, page := chrome.Open(t, site+"/passkey?again=1")
		args := []string{"fill", alias, "--only", "new-passkey", "--yes", "--target", page}
		e.cli(t, "", args...)
		chrome.Eval(t, tab, `function () { document.getElementById("add").click() }`)
		saving := false
		store.then = func() { saving = true; then(tab) }
		var out outcome
		eventually(t, "a second call that finds the request", func() bool {
			var err error
			if out, err = e.runCLI(ctx, args...); err != nil {
				t.Fatal(err)
			}
			return saving
		})
		e.noSecrets(t, out.raw)
		if out.code() == "" {
			t.Fatalf("confirmed: %s", out.raw)
		}
		return out.raw
	}
	navigate := func(tab string) {
		chrome.Command(t, tab, "Page.navigate", map[string]any{"url": site + "/passkey"})
	}
	closeTab := func(tab string) { chrome.Command(t, tab, "Page.close", nil) }
	kept := func(before, message string) {
		t.Helper()
		if credential() != before || !strings.Contains(message, "was kept") || !strings.Contains(message, "second passkey") {
			t.Fatalf("old passkey kept = %v: %s", credential() == before, message)
		}
	}

	// The first one stays: the site may have it.
	message := register(t.Context(), navigate)
	first := credential()
	if first == "" || !strings.Contains(message, "check on the site") {
		t.Fatalf("first registration: %s", message)
	}
	kept(first, register(t.Context(), navigate))
	kept(first, register(t.Context(), closeTab))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	kept(first, register(ctx, func(string) { cancel() }))

	// Where it cannot be put back, that is said.
	message = register(t.Context(), func(tab string) { navigate(tab); store.full = true })
	if credential() == first || !strings.Contains(message, "old passkey of account") || !strings.Contains(message, "is lost") {
		t.Fatalf("failed restore: %s", message)
	}
}
