//go:build browser

// These tests sign in to the test application with acred while Chrome DevTools
// MCP or Playwright MCP drives a headless Chrome: task test:browser.
package e2e_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/e2e"
)

// accepted returns the accepted submissions to path.
func accepted(app *e2e.App, path string) []e2e.Post {
	var got []e2e.Post
	for _, p := range app.Posts() {
		if p.OK && p.Path == path {
			got = append(got, p)
		}
	}
	return got
}

func TestTwoStepLogin(t *testing.T) {
	for _, kind := range []toolKind{devTools, playwright} {
		t.Run(string(kind), func(t *testing.T) {
			e := newEnv(t)
			dir := workspace(t)
			t.Chdir(dir)
			browser := startTool(t, kind, dir)
			server := e.mcp(t)

			signIn := func(login, code func()) {
				browser.open(t, e.approved+"/login")
				browser.await(t, e, "Sign in")
				login()
				// The first snapshot after a fill must already be clean.
				e.noSecrets(t, browser.snapshot(t))
				browser.await(t, e, "Verification")
				code()
				e.noSecrets(t, browser.snapshot(t))
				browser.await(t, e, "Signed in as "+username)
			}
			filled := func(o outcome, fields ...string) {
				if o.Alias != alias || !slices.Equal(o.Filled, fields) || !o.Submitted {
					t.Fatalf("fill = %s, want %v of %s submitted", o.raw, fields, alias)
				}
			}
			signIn( // the CLI, without an alias
				func() { filled(e.cli(t, "", "fill"), "username", "password") },
				func() { filled(e.cli(t, "", "fill"), "totp") },
			)
			signIn( // acred mcp, without an alias
				func() { filled(server.call(t, "", "fill", map[string]any{}), "username", "password") },
				func() { filled(server.call(t, "", "fill", map[string]any{}), "totp") },
			)
			if logins, codes := accepted(e.app, "/login"), accepted(e.app, "/totp"); len(logins) != 2 || len(codes) != 2 {
				t.Fatalf("accepted %d passwords and %d codes, want 2 of each: %v", len(logins), len(codes), e.app.Posts())
			}
		})
	}
}

// A sign-in form with a third input, filled from a named field.
func TestThreeFieldLogin(t *testing.T) {
	e := newEnv(t)
	dir := workspace(t)
	t.Chdir(dir)
	browser := startTool(t, devTools, dir)
	server := e.mcp(t, "--allow-save", e.approved)
	const iam = "iam"

	server.call(t, "", "save_account", map[string]any{
		"alias": iam, "origins": []string{e.approved}, "username": username, "password": password,
		"fields": map[string]any{"account": e2e.AccountID},
	})
	browser.open(t, e.approved+"/login/account")
	browser.await(t, e, "Sign in to an account")
	got := server.call(t, "", "fill", map[string]any{"alias": iam})
	if !slices.Equal(got.Filled, []string{"username", "password", "account"}) || !got.Submitted {
		t.Fatalf("fill = %s", got.raw)
	}
	e.noSecrets(t, browser.snapshot(t))
	browser.await(t, e, "Welcome to the account")
	if logins := accepted(e.app, "/login/account"); len(logins) != 1 {
		t.Fatalf("sign-ins = %v", e.app.Posts())
	}
}

// An agent registers a user with a password it never sees, then signs in.
func TestRegistration(t *testing.T) {
	e := newEnv(t)
	dir := workspace(t)
	t.Chdir(dir)
	browser := startTool(t, devTools, dir)
	server := e.mcp(t, "--allow-save", e.approved)
	const newUser, devUser = "dev@example.com", "dev-user"
	var answers []string
	call := func(tool string, args map[string]any) outcome {
		t.Helper()
		o := server.call(t, "", tool, args)
		answers = append(answers, o.raw)
		return o
	}

	call("save_account", map[string]any{
		"alias": devUser, "origins": []string{e.approved}, "username": newUser, "generate_password": true,
	})
	browser.open(t, e.approved+"/register")
	browser.await(t, e, "Create an account")
	got := call("fill", map[string]any{"alias": devUser, "only": []string{"username", "new-password"}, "submit": true})
	if !slices.Equal(got.Filled, []string{"username", "new-password"}) || !got.Submitted {
		t.Fatalf("register = %s", got.raw)
	}
	answers = append(answers, browser.snapshot(t))
	browser.await(t, e, "Account created")

	browser.open(t, e.approved+"/login")
	browser.await(t, e, "Sign in")
	call("fill", map[string]any{"alias": devUser})
	answers = append(answers, browser.snapshot(t))
	browser.await(t, e, "Signed in as "+newUser)

	generated := e.app.Registered(newUser)
	if len(generated) != 24 {
		t.Fatalf("registered %d characters, want 24: %v", len(generated), e.app.Posts())
	}
	for _, answer := range answers {
		if strings.Contains(answer, generated) {
			t.Fatalf("an answer or snapshot holds the generated password:\n%s", answer)
		}
	}
	if logins := accepted(e.app, "/login"); len(logins) != 1 || logins[0].Form.Get("password") != generated {
		t.Fatalf("sign-ins = %v", e.app.Posts())
	}
}

func TestOriginAndNavigation(t *testing.T) {
	e := newEnv(t)
	dir := workspace(t)
	t.Chdir(dir)
	browser := startTool(t, devTools, dir)
	server := e.mcp(t)

	t.Run("redirect", func(t *testing.T) {
		browser.open(t, e.approved+"/redirect")
		browser.await(t, e, "Sign in")
		o := e.cli(t, acrederr.NoMatchingTab, "fill", alias)
		server.call(t, acrederr.NoMatchingTab, "fill", map[string]any{"alias": alias})
		e.cli(t, acrederr.NoMatchingAccount, "fill")
		server.call(t, acrederr.NoMatchingAccount, "fill", map[string]any{})
		tabs := o.Error.Details.Candidates
		if len(tabs) != 1 || tabs[0]["url"] != e.unapproved+"/login" {
			t.Fatalf("candidates = %v", tabs)
		}
		id := tabs[0]["id"]
		e.cli(t, acrederr.OriginNotAllowed, "fill", alias, "--target", id)
		server.call(t, acrederr.OriginNotAllowed, "fill", map[string]any{"alias": alias, "target": id})
		e.cli(t, acrederr.OriginNotAllowed, "fill", alias, "--only", "totp", "--submit", "--target", id)
		server.call(t, acrederr.OriginNotAllowed, "fill",
			map[string]any{"alias": alias, "only": []string{"totp"}, "submit": true, "target": id})
		e.cli(t, acrederr.NoMatchingAccount, "fill", "--target", id)
		server.call(t, acrederr.NoMatchingAccount, "fill", map[string]any{"target": id})
		browser.emptyInputs(t, 3)
	})

	// A code fill waits for its period after checking the origin and the
	// fields. Taking the current period first holds it there while the page leaves.
	for _, tc := range []struct {
		page, heading, to string
		inputs            int
	}{
		{"totp", "Verification", "unapproved", 1},
		{"totp", "Verification", "reload", 1},
		{"combined", "Sign in with a code", "reload", 3},
	} {
		to := tc.to
		t.Run("navigation during a fill: "+tc.page+" "+to, func(t *testing.T) {
			// Release a wait the last trap page left, or Spring would count it.
			browser.open(t, e.approved+"/login")
			e.app.Spring()
			browser.open(t, e.approved+"/trap/"+tc.page+"?to="+to)
			browser.await(t, e, tc.heading)
			// Not so late in a period that the next begins while the fill is held.
			if left := period - time.Duration(time.Now().UnixNano())%period; left < 3*time.Second {
				time.Sleep(left)
			}
			e.deps.Queue.CacheDir = t.TempDir()
			if _, err := e.deps.Queue.Reserve(alias, period); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
			defer cancel()
			type answer struct {
				o   outcome
				err error
			}
			done := make(chan answer, 1)
			go func() {
				o, err := e.runCLI(ctx, "fill", alias)
				done <- answer{o, err}
			}()
			defer func() { // on failure, do not leave the fill running
				cancel()
				<-done // every receive below puts the answer back
			}()

			await := func(what string, ok func() bool) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for !ok() {
					if time.Now().After(deadline) {
						t.Fatalf("timed out waiting for %s", what)
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			await("the fill to reserve a period", func() bool {
				markers, err := filepath.Glob(filepath.Join(e.deps.Queue.CacheDir, "acred", "totp", "*", "*"))
				return err == nil && len(markers) == 2
			})
			// Nothing sits in the page during the wait, neither password nor code.
			browser.emptyInputs(t, tc.inputs)
			await("the trap page", func() bool { return e.app.Spring() > 0 })
			select {
			case got := <-done:
				done <- got
				t.Fatalf("the fill finished before the page left: %s %v", got.o.raw, got.err)
			default:
			}

			got := <-done
			done <- got
			e.check(t, acrederr.Navigated, "fill", got.o, got.err)
			if to == "unapproved" {
				browser.await(t, e, "Sign in")
				browser.emptyInputs(t, 3)
			} else {
				browser.await(t, e, tc.heading)
				browser.emptyInputs(t, tc.inputs)
			}
		})
	}

	if posts := e.app.Posts(); len(posts) != 0 {
		t.Fatalf("the application received %v, want nothing", posts)
	}
}

func TestWorkspaces(t *testing.T) {
	e := newEnv(t)
	dirA, dirB := workspace(t), workspace(t)
	a := startTool(t, devTools, dirA)
	b := startTool(t, playwright, dirB)
	// One acred mcp per workspace: each takes its binding at start.
	t.Chdir(dirA)
	serverA := e.mcp(t)
	t.Chdir(dirB)
	serverB := e.mcp(t)
	a.open(t, e.approved+"/login")
	b.open(t, e.approved+"/login")

	t.Chdir(dirA)
	e.cli(t, "", "fill", alias)
	a.await(t, e, "Verification")
	b.await(t, e, "Sign in")
	b.emptyInputs(t, 2)

	a.open(t, e.approved+"/login")
	t.Chdir(dirB)
	serverB.call(t, "", "fill", map[string]any{"alias": alias})
	b.await(t, e, "Verification")
	a.await(t, e, "Sign in")
	a.emptyInputs(t, 2)

	portFile := func(dir string) (string, []byte) {
		name := filepath.Join(dir, ".acred", "profile", "DevToolsActivePort")
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return name, data
	}
	write := func(name string, data []byte) {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(server acredMCP) {
		t.Helper()
		e.cli(t, acrederr.BrowserUnavailable, "fill", alias)
		server.call(t, acrederr.BrowserUnavailable, "fill", map[string]any{"alias": alias})
	}

	// A running browser's port with another browser's GUID.
	b.open(t, e.approved+"/login")
	name, data := portFile(dirB)
	port, _, _ := strings.Cut(string(data), "\n")
	write(name, []byte(port+"\n/devtools/browser/00000000-0000-0000-0000-000000000000"))
	refused(serverB)
	b.emptyInputs(t, 2)
	write(name, data)

	// The file a browser leaves when it exits without removing it.
	t.Chdir(dirA)
	name, data = portFile(dirA)
	a.stop()
	write(name, data)
	refused(serverA)
	b.emptyInputs(t, 2)

	if logins := accepted(e.app, "/login"); len(logins) != 2 {
		t.Fatalf("accepted %d passwords, want 2: %v", len(logins), e.app.Posts())
	}
}

func TestConcurrentTOTP(t *testing.T) {
	e := newEnv(t)
	dir := workspace(t)
	t.Chdir(dir)
	browser := startTool(t, devTools, dir)
	server := e.mcp(t)
	browser.open(t, e.approved+"/login")
	e.cli(t, "", "fill", alias) // the code page needs a passed password step
	browser.await(t, e, "Verification")
	browser.call(t, "new_page", map[string]any{"url": e.approved + "/totp"})
	tabs := e.cli(t, acrederr.AmbiguousTab, "fill", alias).Error.Details.Candidates
	if len(tabs) != 2 {
		t.Fatalf("candidates = %v", tabs)
	}

	ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
	defer cancel()
	type answer struct {
		o   outcome
		err error
	}
	viaCLI, viaMCP := make(chan answer, 1), make(chan answer, 1)
	go func() {
		o, err := e.runCLI(ctx, "fill", alias, "--only", "totp", "--submit", "--target", tabs[0]["id"])
		viaCLI <- answer{o, err}
	}()
	go func() {
		o, err := server.run(ctx, "fill", map[string]any{"alias": alias, "target": tabs[1]["id"]})
		viaMCP <- answer{o, err}
	}()
	first, second := <-viaCLI, <-viaMCP
	e.check(t, "", "CLI fill", first.o, first.err)
	e.check(t, "", "MCP fill", second.o, second.err)

	deadline := time.Now().Add(5 * time.Second)
	for len(accepted(e.app, "/totp")) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	codes := accepted(e.app, "/totp")
	if len(codes) != 2 || codes[0].Step == codes[1].Step || codes[0].Form.Get("code") == codes[1].Form.Get("code") {
		t.Fatalf("accepted codes = %+v, want two of different periods; received %+v", codes, e.app.Posts())
	}
}

func TestMultiTab(t *testing.T) {
	e := newEnv(t)
	dir := workspace(t)
	t.Chdir(dir)
	browser := startTool(t, devTools, dir)
	server := e.mcp(t)
	// A query and a fragment that a refusal must not repeat.
	browser.open(t, e.approved+"/login?password=left-in-url#fragment")
	browser.call(t, "new_page", map[string]any{"url": e.approved + "/buttonless"})

	e.cli(t, acrederr.AmbiguousAccount, "fill")
	o := e.cli(t, acrederr.AmbiguousTab, "fill", alias)
	fromMCP := server.call(t, acrederr.AmbiguousTab, "fill", map[string]any{"alias": alias})
	ids := map[string]string{} // by URL
	for _, answered := range []outcome{o, fromMCP} {
		if strings.Contains(answered.raw, "left-in-url") || strings.Contains(answered.raw, "fragment") || strings.Contains(answered.raw, "title") {
			t.Fatalf("candidates say too much: %s", answered.raw)
		}
		for _, c := range answered.Error.Details.Candidates {
			if len(c) != 2 || c["id"] == "" {
				t.Fatalf("candidate = %v, want an ID and a URL", c)
			}
			ids[c["url"]] = c["id"]
		}
	}
	pageID := ids[e.approved+"/login"]
	if len(ids) != 2 || pageID == "" || ids[e.approved+"/buttonless"] == "" {
		t.Fatalf("candidates = %v", ids)
	}

	// The page target ID of the first tab.
	if got := e.cli(t, "", "fill", "--target", pageID); got.Alias != alias || got.Target != pageID {
		t.Fatalf("filled %s, want target %s", got.raw, pageID)
	}
	browser.await(t, e, "no button") // the second tab, still waiting

	// The tab target ID of the second, the tool's selected tab, which only the tool knows.
	report := browser.call(t, "get_tab_id", nil)
	tab := regexp.MustCompile(`[0-9A-F]{32}`).FindString(report)
	if tab == "" || tab == pageID || tab == ids[e.approved+"/buttonless"] {
		t.Fatalf("no tab target ID in %q", report)
	}
	if got := server.call(t, "", "fill", map[string]any{"target": tab}); got.Alias != alias || got.Target != tab {
		t.Fatalf("filled %s, want target %s", got.raw, tab)
	}
	browser.await(t, e, "Verification")
	if logins := accepted(e.app, "/login"); len(logins) != 2 {
		t.Fatalf("accepted %d passwords, want 2: %v", len(logins), e.app.Posts())
	}
}

// TestCDPEndpoint signs in to a real Chrome through each form of endpoint.
func TestCDPEndpoint(t *testing.T) {
	e := newEnv(t)
	t.Chdir(t.TempDir())
	chrome := chrometest.Start(t)
	data, err := os.ReadFile(filepath.Join(chrome.Dir, "DevToolsActivePort"))
	if err != nil {
		t.Fatal(err)
	}
	port, path, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	filled := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for len(accepted(e.app, "/login")) < n {
			if time.Now().After(deadline) {
				t.Fatalf("no accepted password: %v", e.app.Posts())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	id := chrome.OpenTab(t, e.approved+"/login")
	e.cli(t, "", "fill", alias, "--target", id, "--cdp-endpoint", chrome.HTTP)
	filled(1)
	t.Setenv("ACRED_CDP_ENDPOINT", "ws://localhost:"+port+path)
	id = chrome.OpenTab(t, e.approved+"/login")
	e.mcp(t).call(t, "", "fill", map[string]any{"alias": alias, "target": id})
	filled(2)
	if _, err := os.Stat(".acred"); !os.IsNotExist(err) {
		t.Fatalf(".acred exists: %v", err)
	}
}

// TestAppPages keeps the pages the application offers for manual checks fillable.
func TestAppPages(t *testing.T) {
	e := newEnv(t)
	chrome := chrometest.Start(t)
	open := func(t *testing.T, path string) []string {
		t.Helper()
		id := chrome.OpenTab(t, e.approved+path)
		return []string{"--user-data-dir", chrome.Dir, "--target", id}
	}
	await := func(t *testing.T, path string, n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for len(accepted(e.app, path)) < n {
			if time.Now().After(deadline) {
				t.Fatalf("no accepted post to %s: %v", path, e.app.Posts())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	logins := 0
	fillPage := func(t *testing.T, path string, extra ...string) {
		t.Helper()
		e.cli(t, "", slices.Concat([]string{"fill", alias}, open(t, path), extra)...)
		logins++
		await(t, "/login", logins)
	}

	t.Run("identifier first", func(t *testing.T) {
		tab := open(t, "/identifier")
		e.cli(t, "", slices.Concat([]string{"fill", alias}, tab)...)
		await(t, "/identifier", 1)
		deadline := time.Now().Add(5 * time.Second)
		for chrome.Eval(t, tab[3], `function () { return location.pathname === "/password" && document.readyState === "complete" }`) != "true" {
			if time.Now().After(deadline) {
				t.Fatal("no password page")
			}
			time.Sleep(20 * time.Millisecond)
		}
		e.cli(t, "", slices.Concat([]string{"fill", alias}, tab)...)
		logins++
		await(t, "/login", logins)
	})
	for _, path := range []string{"/shadow", "/buttonless", "/spa"} {
		t.Run(path[1:], func(t *testing.T) { fillPage(t, path) })
	}
	t.Run("form-less", func(t *testing.T) {
		tab := open(t, "/formless")
		e.cli(t, acrederr.NoSubmitControl, slices.Concat([]string{"fill", alias}, tab)...)
		e.cli(t, "", slices.Concat([]string{"fill", alias, "--no-submit"}, tab)...)
		want := fmt.Sprintf("[%q,%q]", username, password)
		if got := chrome.Eval(t, tab[3], chrometest.Values); got != want {
			t.Fatalf("values = %s, want %s", got, want)
		}
	})
	t.Run("password confirmation", func(t *testing.T) {
		tab := open(t, "/password?username="+username)
		got := e.cli(t, "", slices.Concat([]string{"fill", "--only", "password"}, tab)...)
		if got.Submitted || !slices.Equal(got.Filled, []string{"password"}) {
			t.Fatalf("fill = %s", got.raw)
		}
		filled := chrome.Eval(t, tab[3], `function () { return document.querySelector("[type=password]").value }`)
		if want := fmt.Sprintf("%q", password); filled != want || len(accepted(e.app, "/login")) != logins {
			t.Fatalf("password field = %s, posts %v", filled, e.app.Posts())
		}
	})
	t.Run("password and code", func(t *testing.T) {
		got := e.cli(t, "", slices.Concat([]string{"fill"}, open(t, "/combined"))...)
		if !slices.Equal(got.Filled, []string{"username", "password", "totp"}) {
			t.Fatalf("fill = %s", got.raw)
		}
		await(t, "/combined", 1)
	})
	t.Run("multi-box TOTP", func(t *testing.T) {
		fillPage(t, "/login") // /totp accepts a code only after this step
		e.cli(t, "", slices.Concat([]string{"fill", alias}, open(t, "/totp/multi"))...)
		await(t, "/totp", 1)
	})
}
