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
	"slices"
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
// with an error of the same kind, and nothing is signed or saved. In them c is a
// challenge, and id the credential ID of the account's passkey.
func TestPasskeyOptionsAsTheBrowserReadsThem(t *testing.T) {
	overTransports(t, passkeyOptionsAsTheBrowserReadsThem)
}

// overTransports runs test once for each way of reaching a browser.
func overTransports(t *testing.T, test func(*testing.T, chrometest.Transport)) {
	t.Helper()
	for _, transport := range chrometest.Transports {
		t.Run(transport.Name, func(t *testing.T) { test(t, transport.Start(t)) })
	}
}

func passkeyOptionsAsTheBrowserReadsThem(t *testing.T, chrome chrometest.Transport) {
	site, accounts := passkeyAccount(t, &vault.MemoryStore{})
	filler := &fill.Filler{Browser: chrome.Browser, Accounts: accounts}

	// What the browser answers, by itself, to each: the name of its error, or
	// "accepted" while it waits for a passkey. Each is the members of publicKey
	// beside those of a good request, or a whole argument when it starts with
	// "(".
	gets := map[string][]string{
		"accepted": {
			``,
			`challenge: new Uint8Array(0)`, `challenge: new Uint8Array(2000)`,
			`challenge: new DataView(c.buffer)`, `challenge: c.buffer`,
			`rpId: "localhost"`, `rpId: undefined`,
			`allowCredentials: undefined`, `allowCredentials: []`, `allowCredentials: [{type: "other", id}]`,
			`allowCredentials: new Set([{type: "public-key", id}])`,
			`allowCredentials: [{type: {toString: () => "public-key"}, id}]`,
			`userVerification: "bogus"`, `userVerification: null`, `userVerification: "required"`,
			`timeout: -1`, `timeout: "abc"`, `timeout: 0`, `timeout: {}`, `extensions: null`,
			`extensions: {unknown: 1}`, `extensions: {enforceCredentialProtectionPolicy: true}`,
			`({publicKey: {challenge: c}, signal: new AbortController().signal})`,
			`(new (class { #pk = {challenge: c}; get publicKey() { return this.#pk } })())`,
			`({publicKey: {challenge: c}, password: false})`,
			`({publicKey: {challenge: c}, password: true})`, `({publicKey: {challenge: c}, federated: {}})`,
		},
		"TypeError": {
			`challenge: 5`, `challenge: "abc"`, `challenge: null`, `challenge: undefined`, `challenge: {}`,
			`challenge: [1, 2]`,
			`allowCredentials: 5`, `allowCredentials: {}`, `allowCredentials: null`, `allowCredentials: "ab"`,
			`allowCredentials: [null]`, `allowCredentials: [5]`, `allowCredentials: [{}]`,
			`allowCredentials: [{type: "public-key"}]`, `allowCredentials: [{id}]`,
			`allowCredentials: [{type: "public-key", id: 5}]`,
			`allowCredentials: [{type: "public-key", id, transports: 5}]`,
			`extensions: 5`, `hints: 5`,
			`({publicKey: 5})`, `({publicKey: "x"})`, `({publicKey: {}})`,
			`({publicKey: {challenge: c}, mediation: "bogus"})`,
			`({publicKey: {challenge: c}, signal: null})`, `({publicKey: {challenge: c}, signal: {}})`,
			`({publicKey: {challenge: c}, signal: document.body})`, `({publicKey: {challenge: c}, signal: window})`,
			`({publicKey: {challenge: c}, signal: new EventTarget()})`,
			`({publicKey: {challenge: c}, signal: {addEventListener() {}, removeEventListener() {}}})`,
			`({publicKey: {challenge: c}, identity: 5})`, `({publicKey: {challenge: c}, otp: 5})`,
			`({publicKey: {challenge: c}, digital: {requests: []}})`, `({publicKey: {challenge: c}, uiMode: 5})`,
		},
		"SecurityError": {
			`rpId: null`, `rpId: ""`, `rpId: 5`, `rpId: {}`, `rpId: "LOCALHOST"`, `rpId: "localhost."`,
			`rpId: "example.com"`,
		},
		"AbortError": {`({publicKey: {challenge: c}, signal: AbortSignal.abort()})`},
	}
	// What a payment passkey needs.
	const platform = `authenticatorSelection: {authenticatorAttachment: "platform", residentKey: "required", ` +
		`userVerification: "required"}, extensions: {payment: {isPayment: true}}`
	// The rest of a good registration.
	const good = `challenge: c, rp: {name: "n"}, user: {id: c, name: "n", displayName: "n"},
		pubKeyCredParams: [{type: "public-key", alg: -7}]`
	creates := map[string][]string{
		"accepted": {
			``,
			`challenge: new Uint8Array(0)`, `rp: {name: "n", id: undefined}`,
			`user: {id: new Uint8Array(0), name: "n", displayName: "n"}`,
			`pubKeyCredParams: []`, `pubKeyCredParams: [{type: "public-key", alg: "-7"}]`,
			`pubKeyCredParams: [{type: "public-key", alg: -7.5}]`, `excludeCredentials: [{type: "other", id}]`,
			`authenticatorSelection: null`, `authenticatorSelection: {userVerification: null}`,
			`authenticatorSelection: {authenticatorAttachment: null}`, `attestation: 5`,
			`extensions: {credProps: 1}`, `extensions: {unknown: 1}`,
			`extensions: {enforceCredentialProtectionPolicy: false}`, `extensions: {payment: {}}`,
			`timeout: -1`, `timeout: {}`,
			`({publicKey: {` + good + `}, identity: 5})`, `({publicKey: {` + good + `}, uiMode: 5})`,
		},
		"TypeError": {
			`challenge: 5`, `challenge: null`, `rp: undefined`, `rp: 5`, `rp: {}`, `rp: {id: "localhost"}`,
			`user: undefined`, `user: {id: c, name: "n"}`, `user: {id: c, displayName: "n"}`,
			`user: {name: "n", displayName: "n"}`, `user: {id: 5, name: "n", displayName: "n"}`,
			`user: {id: new Uint8Array(65), name: "n", displayName: "n"}`,
			`pubKeyCredParams: undefined`, `pubKeyCredParams: null`, `pubKeyCredParams: 5`, `pubKeyCredParams: {}`,
			`pubKeyCredParams: [{}]`, `pubKeyCredParams: [{type: "public-key"}]`, `pubKeyCredParams: [{alg: -7}]`,
			`excludeCredentials: 5`, `excludeCredentials: null`, `excludeCredentials: {}`,
			`excludeCredentials: [{id}]`, `excludeCredentials: [{type: "public-key", id: 5}]`,
			`authenticatorSelection: 5`, `extensions: 5`,
			`({publicKey: {` + good + `}, password: true})`, `({publicKey: {` + good + `}, password: false})`,
			`({publicKey: {` + good + `}, federated: {}})`,
			`({publicKey: {` + good + `}, digital: {requests: []}})`,
		},
		"SecurityError": {`rp: {name: "n", id: null}`, `rp: {name: "n", id: ""}`, `rp: {name: "n", id: 5}`},
		"NotSupportedError": {
			`pubKeyCredParams: [{type: "other", alg: -7}]`,
			`extensions: {enforceCredentialProtectionPolicy: true}`,
		},
		// The virtual authenticator below refuses it, as Touch ID does once it is turned down.
		"NotAllowedError": {platform},
	}
	// A browser without the payment extension, as Chrome on Linux, ignores it as
	// one it does not know, and goes on to wait for a passkey.
	payment := []string{`extensions: {payment: {}}`, `extensions: {payment: {isPayment: true}}`}
	tab, _ := chrome.Open(t, site)
	const has = `PublicKeyCredential.getClientCapabilities().then((has) => has["extension:payment"])`
	switch got := chrome.EvalMain(t, tab, has); got {
	case "true":
		gets["NotAllowedError"] = payment
		creates["NotSupportedError"] = append(creates["NotSupportedError"], payment[1])
	case "false":
		gets["accepted"] = append(gets["accepted"], payment...)
		creates["accepted"] = append(creates["accepted"], payment[1])
	default:
		t.Fatalf("the browser does not say whether it has the payment extension: %q", got)
	}
	// Where acred does not do as the browser, or as every browser: what it refuses
	// all the same, and what it leaves to the browser, where the page's call goes on
	// waiting. Otherwise it signs or saves what the browser accepts.
	differs := map[string]map[string]string{
		"get": {
			`challenge: new Uint8Array(0)`:                  "NotSupportedError",
			`challenge: new Uint8Array(2000)`:               "NotSupportedError",
			`allowCredentials: [{type: "other", id}]`:       "NotAllowedError", // its passkey is not listed
			`({publicKey: {challenge: c}, password: true})`: "accepted",
			`({publicKey: {challenge: c}, federated: {}})`:  "accepted",
			payment[0]: "NotAllowedError",
			payment[1]: "NotAllowedError",
		},
		"create": {
			`challenge: new Uint8Array(0)`:                               "NotSupportedError",
			`user: {id: new Uint8Array(0), name: "n", displayName: "n"}`: "NotSupportedError",
			payment[1]: "NotSupportedError",
			platform:   "NotSupportedError",
		},
	}

	// run returns what the page's call ends with: the name of its error, "ok",
	// or "accepted" while it waits. It waits long for a call that is to end, and
	// briefly for one that is to stay waiting. fillOnce, unless it is nil, puts
	// acred in the page before the call and answers it after.
	run := func(t *testing.T, method, options, want string, fillOnce func(tab string)) string {
		t.Helper()
		tab, page := chrome.Open(t, site)
		if fillOnce != nil {
			fillOnce(page)
		}
		call := `{
			const c = new Uint8Array(32), id = new TextEncoder().encode("credential");
			window.ended = navigator.credentials.` + method + `(` + options + `)
				.then(() => "ok", (error) => error.name);
			void 0;
		}`
		race := func(ms int) string {
			return fmt.Sprintf(`Promise.race([window.ended,
				new Promise((resolve) => setTimeout(() => resolve("accepted"), %d))])`, ms)
		}
		if fillOnce == nil && strings.Contains(options, platform) {
			// Chrome on a Mac gives this to Touch ID with no dialog of its own. That
			// asks on the person's screen and waits, or fails at once if the screen is
			// locked. So it goes to an authenticator that cannot verify the person.
			return strings.Trim(chrome.EvalMainWithAuthenticator(t, tab, map[string]any{
				"protocol": "ctap2", "transport": "internal",
				"hasResidentKey": true, "hasUserVerification": true, "isUserVerified": false,
			}, call+race(10000)), `"`)
		}
		chrome.EvalMain(t, tab, call)
		ended := func(ms int) string { return strings.Trim(chrome.EvalMain(t, tab, race(ms)), `"`) }
		deadline := time.Now().Add(10 * time.Second)
		for {
			if fillOnce != nil {
				fillOnce(page)
			}
			if want == "accepted" {
				return ended(500)
			}
			// Short of the deadline, since one command has 5 seconds.
			if got := ended(200); got != "accepted" || time.Now().After(deadline) {
				return got
			}
		}
	}
	compare := func(method, options, browser, whole string, opts fill.Options) {
		t.Run(method+" "+options, func(t *testing.T) {
			if native := run(t, method, whole, browser, nil); native != browser {
				t.Fatalf("%s: the browser: %s, want %s", options, native, browser)
			}
			want := browser
			if r := differs[method][options]; r != "" {
				want = r
			} else if browser == "accepted" {
				want = "ok"
			}
			signed := false
			got := run(t, method, whole, want, func(page string) {
				opts.TargetID = page
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				result, err := filler.Fill(ctx, opts)
				signed = signed || err == nil && len(result.Filled) > 0
			})
			if got != want || signed != (want == "ok") {
				t.Errorf("%s: the browser: %s; acred: %s, signed %v, want %s", options, browser, got, signed, want)
			}
		})
	}
	// A later member of an object literal takes the place of an earlier one.
	for browser, cases := range gets {
		for _, options := range cases {
			whole := options
			if !strings.HasPrefix(options, "(") {
				whole = "({publicKey: {challenge: c, " + options + "}})"
			}
			compare("get", options, browser, whole, fill.Options{Alias: "site", Only: []string{vault.FieldPasskey}})
		}
	}
	for browser, cases := range creates {
		for _, options := range cases {
			whole := options
			if !strings.HasPrefix(options, "(") {
				whole = "({publicKey: {" + good + ", " + options + "}})"
			}
			compare("create", options, browser, whole, fill.Options{
				Alias: "site", Only: []string{fill.FieldNewPasskey},
				Authorize: func(vault.AccountSummary) error { return nil },
				Replace:   func(context.Context, vault.AccountSummary) error { return nil },
			})
		}
	}
}

// mainCalls is a Browser that records the operations run in a page's own world.
type mainCalls struct {
	fill.Browser
	ops []string
}

func (b *mainCalls) Open(ctx context.Context, page string) (fill.Realm, error) {
	realm, err := b.Browser.Open(ctx, page)
	if err != nil {
		return nil, err
	}
	return countedRealm{realm, b}, nil
}

type countedRealm struct {
	fill.Realm
	calls *mainCalls
}

func (r countedRealm) Main(ctx context.Context) (fill.Realm, error) {
	main, err := r.Realm.(fill.MainWorld).Main(ctx)
	return countedMain{main, r.calls}, err
}

type countedMain struct {
	fill.Realm
	calls *mainCalls
}

func (m countedMain) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	m.calls.ops = append(m.calls.ops, op)
	return m.Realm.Call(ctx, op, arg)
}

// A page that makes very many passkey requests at once has them all refused by
// one operation, which leaves a request that another call has claimed.
func TestPasskeyManyRequestsAreRefused(t *testing.T) {
	overTransports(t, passkeyManyRequestsAreRefused)
}

func passkeyManyRequestsAreRefused(t *testing.T, chrome chrometest.Transport) {
	const many = 20000
	site, accounts := passkeyAccount(t, &vault.MemoryStore{})
	methods := map[string]struct {
		publicKey string
		opts      fill.Options
	}{
		"get": {
			`{challenge: new Uint8Array(32)}`,
			fill.Options{Alias: "site", Only: []string{vault.FieldPasskey}},
		},
		"create": {
			`{challenge: new Uint8Array(32), rp: {name: "n"}, user: {id: new Uint8Array(1), name: "n",
				displayName: "n"}, pubKeyCredParams: [{type: "public-key", alg: -7}]}`,
			fill.Options{
				Alias: "site", Only: []string{fill.FieldNewPasskey},
				Authorize: func(vault.AccountSummary) error { return nil },
			},
		},
	}
	for method, c := range methods {
		t.Run(method, func(t *testing.T) {
			tab, page := chrome.Open(t, site)
			browser := &mainCalls{Browser: chrome.Browser}
			filler := &fill.Filler{Browser: browser, Accounts: accounts}
			c.opts.TargetID = page
			if _, err := filler.Fill(t.Context(), c.opts); err != nil {
				t.Fatal(err)
			}
			hook := `window[Symbol.for("acred.passkey.` + method + `")]`
			chrome.EvalMain(t, tab, fmt.Sprintf(`{
				window.ended = {};
				for (let i = 0; i < %d; i++) {
					navigator.credentials.%s({publicKey: %s}).then(() => "ok", (error) => error.name)
						.then((name) => (window.ended[name] = (window.ended[name] ?? 0) + 1));
				}
				void 0;
			}`, many, method, c.publicKey))
			deadline := time.Now().Add(time.Minute)
			for chrome.EvalMain(t, tab, hook+`.waiting.size`) != fmt.Sprint(many) {
				if time.Now().After(deadline) {
					t.Fatal("the page's requests are not all waiting")
				}
				time.Sleep(100 * time.Millisecond)
			}
			// One of them is another call's.
			chrome.EvalMain(t, tab, `{
				const first = `+hook+`.waiting.values().next().value;
				first.claim = "other";
				first.claimedUntil = Date.now() + 60000;
			}`)

			browser.ops = nil
			start := time.Now()
			_, err := filler.Fill(t.Context(), c.opts)
			t.Logf("refused %d in %v with %d calls", many, time.Since(start), len(browser.ops))
			if !acrederr.IsCode(err, acrederr.PasskeyRefused) || !strings.Contains(err.Error(), "at once") {
				t.Fatalf("err = %v", err)
			}
			if want := []string{"wait", "refuseAll"}; !slices.Equal(browser.ops, want) {
				t.Errorf("%d calls, want %v", len(browser.ops), want)
			}
			got := chrome.EvalMain(t, tab, `[window.ended, `+hook+`.waiting.size]`)
			if want := fmt.Sprintf(`[{"NotAllowedError":%d},1]`, many-1); got != want {
				t.Errorf("the page's calls ended as %s, want %s", got, want)
			}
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
func TestPasskeyRequestIsSignedOnce(t *testing.T) { overTransports(t, passkeyRequestIsSignedOnce) }

func passkeyRequestIsSignedOnce(t *testing.T, chrome chrometest.Transport) {
	store := &readHook{}
	site, accounts := passkeyAccount(t, store)
	pages := map[string]string{} // by tab, the ID the transport gives it
	// Two of them share the browser and the store, and nothing else.
	fillOnce := func(tab string) (fill.Result, error) {
		filler := &fill.Filler{Browser: chrome.Browser, Accounts: accounts}
		return filler.Fill(t.Context(),
			fill.Options{Alias: "site", Only: []string{vault.FieldPasskey}, TargetID: pages[tab]})
	}
	// begin returns a tab whose page waits for a passkey.
	begin := func() string {
		t.Helper()
		tab, page := chrome.Open(t, site)
		pages[tab] = page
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

	// A call that died holding the request, as a killed process does: it takes
	// the request, and its realm closes with nothing given back.
	tab = begin()
	realm, err := chrome.Browser.Open(t.Context(), pages[tab])
	if err != nil {
		t.Fatal(err)
	}
	main, err := realm.(fill.MainWorld).Main(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	acred := func(op string, args map[string]any) json.RawMessage {
		t.Helper()
		args["method"] = "get"
		reply, err := main.Call(t.Context(), op, args)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		return reply
	}
	var waiting struct{ Request *struct{ ID int } }
	reply := acred("wait", map[string]any{"ttl": 60000})
	if err := json.Unmarshal(reply, &waiting); err != nil || waiting.Request == nil {
		t.Fatalf("waiting = %s, %v", reply, err)
	}
	acred("take", map[string]any{"id": waiting.Request.ID, "claim": "dead", "ttl": 1000})
	if err := realm.Close(); err != nil {
		t.Fatal(err)
	}
	// Its release, should it still come, ends in an error that fill drops.
	_, err = main.Call(t.Context(), "release",
		map[string]any{"method": "get", "id": waiting.Request.ID, "claim": "dead"})
	if err == nil {
		t.Fatal("released over a closed realm")
	}
	_, err = fillOnce(tab)
	refused(err)
	time.Sleep(1100 * time.Millisecond)
	signed(tab)
}
