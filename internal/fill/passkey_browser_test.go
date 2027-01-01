//go:build browser

// These tests compare what acred answers of a page's passkey request with what
// headless Chrome does with the same: task test:browser.
package fill_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/passkey"
	"github.com/brettinternet/acred/internal/vault"
)

// Options that the browser's get() and create() reject are rejected by acred
// with an error of the same kind, and nothing is signed or saved. c is a
// challenge, and id the credential ID of the account's passkey.
func TestPasskeyOptionsAsTheBrowserReadsThem(t *testing.T) {
	site, accounts := passkeyAccount(t, &vault.MemoryStore{})
	chrome := chrometest.Start(t)
	filler := &fill.Filler{Browser: chrome.Client, Accounts: accounts}

	// The options of a sign-in: the members of publicKey beside the challenge,
	// or a whole argument when it starts with "(".
	gets := []string{
		``,
		// challenge
		`challenge: 5`, `challenge: "abc"`, `challenge: null`, `challenge: undefined`, `challenge: {}`,
		`challenge: [1, 2]`, `challenge: new Uint8Array(0)`, `challenge: new Uint8Array(2000)`,
		`challenge: new DataView(c.buffer)`, `challenge: c.buffer`,
		// rpId
		`rpId: "localhost"`, `rpId: undefined`, `rpId: null`, `rpId: ""`, `rpId: 5`, `rpId: {}`, `rpId: "LOCALHOST"`,
		`rpId: "localhost."`, `rpId: "example.com"`,
		// allowCredentials
		`allowCredentials: undefined`, `allowCredentials: []`, `allowCredentials: 5`, `allowCredentials: {}`,
		`allowCredentials: null`, `allowCredentials: "ab"`, `allowCredentials: [null]`, `allowCredentials: [5]`,
		`allowCredentials: [{}]`, `allowCredentials: [{type: "public-key"}]`, `allowCredentials: [{id}]`,
		`allowCredentials: [{type: "public-key", id: 5}]`, `allowCredentials: [{type: "other", id}]`,
		`allowCredentials: new Set([{type: "public-key", id}])`,
		`allowCredentials: [{type: {toString: () => "public-key"}, id}]`,
		`allowCredentials: [{type: "public-key", id, transports: 5}]`,
		// the rest
		`userVerification: "bogus"`, `userVerification: null`, `userVerification: "required"`,
		`timeout: -1`, `timeout: "abc"`, `timeout: 0`, `timeout: {}`, `extensions: 5`, `extensions: null`, `hints: 5`,
		`({publicKey: 5})`, `({publicKey: "x"})`, `({publicKey: {}})`, `({publicKey: {challenge: c}, mediation: "bogus"})`,
		`({publicKey: {challenge: c}, signal: null})`, `({publicKey: {challenge: c}, signal: {}})`,
	}
	// The options of a registration: what replaces or adds to those three.
	creates := []string{
		``,
		`challenge: 5`, `challenge: null`, `challenge: new Uint8Array(0)`,
		`rp: undefined`, `rp: 5`, `rp: {}`, `rp: {name: "n", id: null}`, `rp: {name: "n", id: ""}`,
		`rp: {name: "n", id: undefined}`, `rp: {name: "n", id: 5}`, `rp: {id: "localhost"}`,
		`user: undefined`, `user: {id: c, name: "n"}`, `user: {id: c, displayName: "n"}`,
		`user: {name: "n", displayName: "n"}`, `user: {id: 5, name: "n", displayName: "n"}`,
		`user: {id: new Uint8Array(0), name: "n", displayName: "n"}`,
		`user: {id: new Uint8Array(65), name: "n", displayName: "n"}`,
		`pubKeyCredParams: undefined`, `pubKeyCredParams: null`, `pubKeyCredParams: 5`, `pubKeyCredParams: {}`,
		`pubKeyCredParams: []`, `pubKeyCredParams: [{}]`, `pubKeyCredParams: [{type: "public-key"}]`,
		`pubKeyCredParams: [{alg: -7}]`, `pubKeyCredParams: [{type: "other", alg: -7}]`,
		`pubKeyCredParams: [{type: "public-key", alg: "-7"}]`, `pubKeyCredParams: [{type: "public-key", alg: -7.5}]`,
		`excludeCredentials: 5`, `excludeCredentials: null`, `excludeCredentials: {}`, `excludeCredentials: [{id}]`,
		`excludeCredentials: [{type: "public-key", id: 5}]`, `excludeCredentials: [{type: "other", id}]`,
		`authenticatorSelection: 5`, `authenticatorSelection: null`,
		`authenticatorSelection: {userVerification: null}`, `authenticatorSelection: {authenticatorAttachment: null}`,
		`attestation: 5`, `extensions: 5`, `extensions: {credProps: 1}`, `timeout: -1`, `timeout: {}`,
	}

	// What the browser takes and acred refuses all the same, with its error.
	stricter := map[string]map[string]string{
		"get": {
			`challenge: new Uint8Array(0)`:            "NotSupportedError",
			`challenge: new Uint8Array(2000)`:         "NotSupportedError",
			`allowCredentials: [{type: "other", id}]`: "NotAllowedError", // its passkey is not listed
		},
		"create": {
			`challenge: new Uint8Array(0)`:                               "NotSupportedError",
			`user: {id: new Uint8Array(0), name: "n", displayName: "n"}`: "NotSupportedError",
		},
	}

	// run returns what the page's call ends with: the name of its error, "ok",
	// or "accepted" while it waits.
	run := func(t *testing.T, method, options string, answer func(tab string)) string {
		t.Helper()
		tab := chrome.OpenTab(t, site)
		if answer != nil {
			answer(tab) // puts acred in the page
		}
		chrome.EvalMain(t, tab, `{
			const c = new Uint8Array(32), id = new TextEncoder().encode("credential");
			window.ended = navigator.credentials.`+method+`(`+options+`)
				.then(() => "ok", (error) => error.name);
			void 0;
		}`)
		ended := func(ms string) string {
			return strings.Trim(chrome.EvalMain(t, tab, `Promise.race([window.ended,
				new Promise((resolve) => setTimeout(() => resolve("accepted"), `+ms+`))])`), `"`)
		}
		if answer == nil {
			return ended("500")
		}
		if got := ended("50"); got != "accepted" {
			return got
		}
		answer(tab)
		return ended("2000")
	}
	compare := func(method, options, whole string, opts fill.Options) {
		t.Run(method+" "+options, func(t *testing.T) {
			native := run(t, method, whole, nil)
			signed := false
			got := run(t, method, whole, func(tab string) {
				opts.TargetID = tab
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				result, err := filler.Fill(ctx, opts)
				signed = signed || err == nil && len(result.Filled) > 0
			})
			want := native
			if native == "accepted" {
				want = "ok"
				if r := stricter[method][options]; r != "" {
					want = r
				}
			}
			if got != want || signed != (want == "ok") {
				t.Errorf("%s: the browser: %s; acred: %s, signed %v, want %s", options, native, got, signed, want)
			}
		})
	}
	// A later member of an object literal takes the place of an earlier one.
	for _, options := range gets {
		whole := options
		if !strings.HasPrefix(options, "(") {
			whole = "({publicKey: {challenge: c, " + options + "}})"
		}
		compare("get", options, whole, fill.Options{Alias: "site", Only: []string{vault.FieldPasskey}})
	}
	for _, options := range creates {
		whole := `({publicKey: {challenge: c, rp: {name: "n"}, user: {id: c, name: "n", displayName: "n"},
			pubKeyCredParams: [{type: "public-key", alg: -7}], ` + options + "}})"
		compare("create", options, whole, fill.Options{
			Alias: "site", Only: []string{fill.FieldNewPasskey},
			Authorize: func(vault.AccountSummary) error { return nil },
			Replace:   func(context.Context, vault.AccountSummary) error { return nil },
		})
	}
}

// passkeyAccount saves the account "site" with a passkey in store, for a page it
// serves at a localhost name.
func passkeyAccount(t *testing.T, store vault.Store) (string, *vault.Service) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html><p>passkey</p>"))
	}))
	t.Cleanup(server.Close)
	// A relying party ID is a host name, never an IP address.
	site := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)

	accounts := &vault.Service{Store: store}
	err := accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{site}, Username: username, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := accounts.Lookup(t.Context(), "site")
	if err != nil {
		t.Fatal(err)
	}
	made, err := passkey.Register("localhost", passkey.ES256, false)
	if err != nil {
		t.Fatal(err)
	}
	own := &vault.Passkey{
		RPID: "localhost", CredentialID: []byte("credential"), Algorithm: passkey.ES256,
		UserHandle: []byte("user"), PrivateKey: made.PrivateKey,
	}
	if _, _, err := accounts.SetPasskey(t.Context(), summary, own); err != nil {
		t.Fatal(err)
	}
	return site, accounts
}

// readHook is a store that does something while a secret is being read.
type readHook struct {
	vault.MemoryStore
	then func()
}

func (s *readHook) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	if then := s.then; then != nil {
		s.then = nil
		then()
	}
	return s.MemoryStore.Get(ctx, alias)
}

// One request of a page is signed by one call, and a call that died holding the
// request does not keep it from a later one.
func TestPasskeyRequestIsSignedOnce(t *testing.T) {
	store := &readHook{}
	site, accounts := passkeyAccount(t, store)
	chrome := chrometest.Start(t)
	// Two of them share the browser and the store, and nothing else.
	fillOnce := func(tab string) (fill.Result, error) {
		filler := &fill.Filler{Browser: chrome.Client, Accounts: accounts}
		return filler.Fill(t.Context(), fill.Options{Alias: "site", Only: []string{vault.FieldPasskey}, TargetID: tab})
	}
	// begin returns a tab whose page waits for a passkey.
	begin := func() string {
		t.Helper()
		tab := chrome.OpenTab(t, site)
		if _, err := fillOnce(tab); err != nil {
			t.Fatal(err)
		}
		chrome.EvalMain(t, tab, `{
			window.ended = navigator.credentials.get({publicKey: {challenge: new Uint8Array(32)}})
				.then(() => "ok", (error) => error.name);
			void 0;
		}`)
		return tab
	}
	signed := func(tab string) {
		t.Helper()
		result, err := fillOnce(tab)
		if err != nil || result.Passkey.Status != fill.PasskeySigned {
			t.Fatalf("result = %+v, err = %v", result, err)
		}
		if got := chrome.EvalMain(t, tab, `window.ended`); got != `"ok"` {
			t.Fatalf("the page's call ended with %s", got)
		}
	}
	refused := func(err error) {
		t.Helper()
		if !acrederr.IsCode(err, acrederr.PasskeyRefused) || !strings.Contains(err.Error(), "another call is signing") {
			t.Fatalf("the other call: %v", err)
		}
	}

	tab := begin()
	var other error
	// The second runs whole while the first reads the key.
	store.then = func() { _, other = fillOnce(tab) }
	signed(tab)
	refused(other)

	// A call that died holding the request, as a killed process does.
	tab = begin()
	acred := func(op, arg string) string {
		return chrome.EvalMain(t, tab, "("+fill.PasskeyScript+`)("`+op+`", {method: "get", `+arg+`})`)
	}
	var waiting struct{ Requests []struct{ ID int } }
	if err := json.Unmarshal([]byte(acred("wait", "ttl: 60000")), &waiting); err != nil || len(waiting.Requests) != 1 {
		t.Fatalf("waiting = %+v, %v", waiting, err)
	}
	acred("take", fmt.Sprintf(`id: %d, claim: "dead", ttl: 1000`, waiting.Requests[0].ID))
	_, err := fillOnce(tab)
	refused(err)
	time.Sleep(1100 * time.Millisecond)
	signed(tab)
}
