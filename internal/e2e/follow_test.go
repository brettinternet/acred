//go:build browser

// A sign-in followed through its pages, through every transport.
package e2e_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/vault"
)

func TestFollowSignIn(t *testing.T) {
	// What the application received, as path and whether it took it.
	received := func(e *env) []string {
		var got []string
		for _, post := range e.app.Posts() {
			path := post.Path
			if post.Unapproved {
				path = "unapproved " + path
			}
			if !post.OK {
				path += " refused"
			}
			got = append(got, path)
		}
		return got
	}
	all := []string{"username", "password", "totp"}
	const wrong = "not it" // gitleaks:allow (test fixture)
	steps := []string{"/identifier", "/login", "/totp"}
	for _, transport := range chrometest.Transports {
		for _, tc := range []struct {
			name, page string
			// password, if set, is saved instead of the application's.
			password string
			filled   []string
			pages    int
			ended    string
			posts    []string
		}{
			{name: "by navigation", page: "/identifier", filled: all, pages: 3, ended: "done", posts: steps},
			{name: "by script in one document", page: "/steps", filled: all, pages: 3, ended: "done", posts: steps},
			{
				name: "a slow server", page: "/slow", filled: all, pages: 3, ended: "done",
				posts: []string{"/slow", "/login", "/totp"},
			},
			{
				name: "a wrong password", page: "/login", password: wrong, filled: all[:2], pages: 1,
				ended: "asked_again", posts: []string{"/login refused"},
			},
			{
				name: "a wrong password in one document", page: "/steps", password: wrong, filled: all[:2], pages: 2,
				ended: "asked_again", posts: []string{"/identifier", "/login refused"},
			},
			{
				name: "a redirect to another site", page: "/away", filled: all[:1], pages: 1,
				ended: "other_site", posts: nil,
			},
			{
				name: "a page after the sign-in", page: "/trusted", filled: all[1:2], pages: 1,
				ended: "done", posts: []string{"/trusted"},
			},
		} {
			t.Run(transport.Name+"/"+tc.name, func(t *testing.T) {
				e := newEnv(t)
				t.Chdir(t.TempDir())
				if tc.password != "" {
					store, err := e.deps.OpenStore(vault.Options{})
					if err != nil {
						t.Fatal(err)
					}
					err = (&vault.Service{Store: store}).Save(t.Context(), vault.Account{
						Alias: alias, Origins: []string{e.approved}, Username: username, Password: tc.password,
						TOTP: &e.totp, CreatedVia: vault.CreatedViaCLI,
					}, true)
					if err != nil {
						t.Fatal(err)
					}
				}
				browser := transport.Start(t)
				t.Setenv(browser.Env, browser.Value)
				_, page := browser.Open(t, e.approved+tc.page)
				got := e.cli(t, "", "fill", alias, "--target", page)
				if !slices.Equal(got.Filled, tc.filled) || got.Steps != tc.pages || got.Ended != tc.ended || !got.Submitted {
					t.Errorf("answered %s", got.raw)
				}
				if tc.ended == "done" {
					last := tc.posts[len(tc.posts)-1]
					eventually(t, "the last page", func() bool { return slices.Contains(received(e), last) })
				}
				if posts := received(e); !slices.Equal(posts, tc.posts) {
					t.Errorf("the application received %v, want %v", posts, tc.posts)
				}
			})
		}
	}
}

// A password that a page already has is not written again when its form cannot
// be submitted, and a page that was sent nothing does not count.
func TestFollowSignInLeavesWhatItCannotSubmit(t *testing.T) {
	// Each sends the password as soon as it is written, as a page may.
	const sends = `<script>document.querySelector("[type=password]").addEventListener("change",
		(e) => fetch("/sink", {method: "POST", body: e.target.value}))</script>`
	const input = `<input type="password" name="password" autocomplete="current-password">`
	const name = `<input name="username" autocomplete="username">`
	const unsent = "The form was not submitted; finish it in the browser."
	var mu sync.Mutex
	sent := 0
	pages := map[string]string{
		"/first":    `<form method="post" action="/sink">` + name + input + `<button disabled>Go</button></form>` + sends,
		"/disabled": `<form method="post" action="/password">` + name + `<button>Next</button></form>`,
		"/password": `<form method="post" action="/sink">` + input + `<button disabled>Go</button></form>` + sends,
		"/required": `<form method="post" action="/box">` + name + `<button>Next</button></form>`,
		"/box": `<form method="post" action="/sink">` + input +
			`<input type="checkbox" name="terms" required><button>Go</button></form>`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sink" {
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			if strings.Contains(string(body), password) {
				sent++
			}
			mu.Unlock()
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!doctype html>"+pages[r.URL.Path])
	}))
	t.Cleanup(server.Close)
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return sent
	}
	for _, tc := range []struct {
		page, said string
		sends      int
		// stays is whether the password is left to the person.
		stays bool
	}{
		// A first page that is left to the person says nothing, as ever.
		{"/first", "", 1, true},
		{"/disabled", unsent, 1, true},
		// A page that blocked the submit was sent nothing, and is cleared.
		{"/required", "The form is not complete. Finish it, then fill again; it was not submitted.", 0, false},
	} {
		t.Run(tc.page, func(t *testing.T) {
			mu.Lock()
			sent = 0
			mu.Unlock()
			p := newPerson(t)
			p.save(t, vault.Account{Alias: "plain", Origins: []string{server.URL}, Username: username, Password: password})
			id := p.x.OpenTab(t, server.URL+tc.page)
			p.x.Click(t, server.URL+tc.page)
			p.choose(t, "plain")
			if tc.said == "" {
				p.closes(t)
			} else {
				p.says(t, tc.said)
			}
			eventually(t, "what the page sends", func() bool { return count() >= tc.sends })
			if n := count(); n != tc.sends {
				t.Errorf("the password was sent %d times, want %d", n, tc.sends)
			}
			if got := p.x.Eval(t, id, `function () { return document.querySelector("[type=password]").value.length }`); (got != "0") != tc.stays {
				t.Errorf("the password has %s characters, want it kept %v", got, tc.stays)
			}
		})
	}
}
