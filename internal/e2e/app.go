// Package e2e is the test web application of the end-to-end tests and, under
// the browser build tag, the tests that sign in to it through acred. Its
// testdata/mcp directory pins the browser tools those tests drive.
package e2e

import (
	"crypto/subtle"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/totp"
)

// App is a sign-in application with a password step and a TOTP step, and a
// registration page whose users sign in with their password alone. Its
// handlers are served on two origins: the one an account is saved for, and a
// look-alike that must never be filled.
type App struct {
	Username string
	Password string
	TOTP     totp.Config
	// UnapprovedURL is the base URL the Unapproved handler is served at.
	UnapprovedURL string

	mu      sync.Mutex
	posts   []Post
	used    map[int64]bool // TOTP steps already accepted
	trapped []chan struct{}
	users   map[string]string // the password of each registered username

	challenges map[string]passkeyOptions // by the challenge issued
	passkeys   []Passkey
	requests   map[string]passkeyOptions // of sign-ins, by the challenge issued
	signIns    []PasskeySignIn
}

// Post is one form submission the application received.
type Post struct {
	Unapproved bool
	Path       string
	Form       url.Values
	OK         bool
	Step       int64 // TOTP step of an accepted code
}

// Posts returns every submission so far.
func (a *App) Posts() []Post {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Post(nil), a.posts...)
}

// Registered returns the password username registered with, or "".
func (a *App) Registered(username string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.users[username]
}

// Spring sends every waiting trap page away and returns how many there were.
func (a *App) Spring() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := len(a.trapped)
	for _, c := range a.trapped {
		close(c)
	}
	a.trapped = nil
	return n
}

const (
	pendingCookie = "acred_e2e_pending" // the password step passed
	sessionCookie = "acred_e2e_session" // signed in
)

const userInput = `<label>Email <input name="username" type="email" autocomplete="username"></label>`
const passwordInput = `<label>Password <input name="password" type="password" autocomplete="current-password"></label>`
const credentials = userInput + passwordInput

const codeForm = `<h1>Verification</h1><form method="post" action="/totp">
<label>Verification code <input name="code" autocomplete="one-time-code" inputmode="numeric"></label>
<button>Verify</button></form>`

const combinedForm = `<h1>Sign in with a code</h1><form method="post" action="/combined">` + credentials +
	`<label>Verification code <input name="code" autocomplete="one-time-code" inputmode="numeric"></label>
<button>Sign in</button></form>`

// What a page after a sign-in may show, none of which is part of it.
const afterSignIn = `<form action="/"><input type="search" name="q" aria-label="Search"></form>
<form method="post" action="/newsletter"><label>Email <input name="email" type="email"></label>
<button>Subscribe</button></form>`

// Asks for the username, the password, and the code in one document, which
// swaps its forms by script once the server has answered.
const stepsPage = `<h1>Sign in (one document)</h1><div id="step"></div><p id="status"></p><script>
const box = document.getElementById("step");
const status = document.getElementById("status");
const known = new URLSearchParams();
const show = (inputs, path, then) => {
  box.innerHTML = '<form>' + inputs + '<button>Next</button></form>';
  box.firstChild.addEventListener("submit", async (e) => {
    e.preventDefault();
    for (const [name, value] of new FormData(e.target)) known.set(name, value);
    const res = await fetch(path, {method: "POST", body: known});
    if (res.ok) then();
    else status.textContent = "Wrong. Try again";
  });
};
show('` + userInput + `', "/identifier", () =>
  show('` + passwordInput + `', "/login", () =>
    show('<label>Verification code <input name="code" autocomplete="one-time-code"></label>', "/totp", () => {
      box.remove();
      status.textContent = "Signed in";
    })));
</script>`

const newPasswordInput = `<label>New password <input name="password" type="password" autocomplete="new-password"></label>
<label>Confirm password <input name="confirm" type="password" autocomplete="new-password"></label>`

// A change of password, with the current one, the new one, and its confirmation.
const changeForm = `<h1>Change your password</h1><form method="post" action="/change">` + userInput +
	`<label>Current password <input name="current" type="password" autocomplete="current-password"></label>` +
	newPasswordInput + `<button>Change password</button></form>`

// AccountID is what the three-field sign-in asks for besides the username and
// password.
const AccountID = "123456789012"

// PIN is what /login/pin asks for on top of those.
const PIN = "804627915"

var pages = map[string]string{
	// The extra input comes first, so it would pass for the username.
	"/login/account": `<h1>Sign in to an account</h1><form method="post" action="/login/account">
<label>Account ID <input name="account"></label><label>User name <input name="username"></label>` +
		passwordInput + `<button>Sign in</button></form>`,

	"/login/pin": `<h1>Sign in with a PIN</h1><form method="post" action="/login/pin">
<label>Account ID <input name="account"></label><label>User name <input name="username"></label>` +
		passwordInput + `<label>PIN <input name="pin" type="password"></label><button>Sign in</button></form>`,

	"/register": `<h1>Create an account</h1><form method="post" action="/register">` + userInput + newPasswordInput +
		`<button>Register</button></form>`,

	"/change": changeForm,

	"/login": `<h1>Sign in</h1><form method="post" action="/login">` + credentials + `<button>Sign in</button></form>`,

	"/identifier": `<h1>Who are you?</h1><form method="post" action="/identifier">` + userInput + `<button>Next</button></form>`,

	"/steps": stepsPage,

	// The next page is of another site.
	"/away": `<h1>Who are you?</h1><form method="post" action="/away">` + userInput + `<button>Next</button></form>`,

	// The server takes long to answer.
	"/slow": `<h1>Who are you?</h1><form method="post" action="/slow">` + userInput + `<button>Next</button></form>`,

	// A sign-in that asks for no code, and a page with other forms after it.
	"/trusted": `<h1>Welcome back</h1><form method="post" action="/trusted">` + passwordInput + `<button>Sign in</button></form>`,

	"/shadow": `<h1>Sign in (shadow DOM)</h1><div id="host"></div><script>
document.getElementById("host").attachShadow({mode: "open"}).innerHTML =
  '<form method="post" action="/login">` + credentials + `<button>Sign in</button></form>';
</script>`,

	"/buttonless": `<h1>Sign in (no button)</h1><form method="post" action="/login">` + credentials + `</form>`,

	// Submits itself once the password arrives, and stays on the page.
	"/spa": `<h1>Sign in (single page)</h1><form>` + credentials + `<button>Sign in</button></form><p id="status"></p><script>
const form = document.forms[0];
form.password.addEventListener("input", () => form.requestSubmit());
form.addEventListener("submit", async (e) => {
  e.preventDefault();
  const res = await fetch("/login", {method: "POST", body: new URLSearchParams(new FormData(form))});
  if (res.ok) { form.remove(); document.getElementById("status").textContent = "Password accepted"; }
});
</script>`,

	"/formless": `<h1>Sign in (no form)</h1>` + credentials + `<button type="button" id="go">Sign in</button><script>
document.getElementById("go").addEventListener("click", async () => {
  const body = new URLSearchParams();
  for (const el of document.querySelectorAll("input")) body.set(el.name, el.value);
  if ((await fetch("/login", {method: "POST", body})).ok) location.href = "/totp";
});
</script>`,

	"/totp": codeForm,

	"/passkey": passkeyPage,

	// Asks for the password and the code at once.
	"/combined": combinedForm,

	// The digits post as repeated values of one name.
	"/totp/multi": `<h1>Verification</h1><form method="post" action="/totp">` +
		strings.Repeat(`<input name="code" maxlength="1" inputmode="numeric" aria-label="Digit">`, 6) +
		`<button>Verify</button></form>`,
}

// Leaves the page when the trap is sprung: to the unapproved origin, or, with
// ?to=reload, to a new document at the same URL.
const trapScript = `<script>
fetch("/trap/wait").then((res) => res.text()).then((to) => {
  if (new URLSearchParams(location.search).get("to") === "reload") location.reload();
  else location.href = to;
});
</script>`

// Approved serves the origin accounts are saved for.
func (a *App) Approved() http.Handler {
	mux := http.NewServeMux()
	for path, body := range pages {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			write(w, http.StatusOK, body)
		})
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		paths := append(slices.Collect(maps.Keys(pages)), "/redirect", "/trap/combined", "/trap/totp")
		slices.Sort(paths)
		body := "<h1>acred test app</h1><ul>"
		for _, path := range paths {
			body += `<li><a href="` + path + `">` + path + "</a></li>"
		}
		write(w, http.StatusOK, body+"</ul>")
	})
	mux.HandleFunc("GET /password", func(w http.ResponseWriter, r *http.Request) {
		action := "/login"
		if r.URL.Query().Has("slow") {
			action += "?slow=1"
		}
		write(w, http.StatusOK, `<h1>Enter your password</h1><form method="post" action="`+action+`">
<input type="hidden" name="username" value="`+html.EscapeString(r.URL.Query().Get("username"))+`">`+
			passwordInput+`<button>Sign in</button></form>`)
	})
	mux.HandleFunc("POST /identifier", func(w http.ResponseWriter, r *http.Request) {
		username := r.PostFormValue("username")
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: username == a.Username})
		http.Redirect(w, r, "/password?username="+url.QueryEscape(username), http.StatusSeeOther)
	})
	mux.HandleFunc("POST /register", a.postRegister)
	// Takes the change and keeps the old password, which the other pages use.
	mux.HandleFunc("POST /change", func(w http.ResponseWriter, r *http.Request) {
		ok := r.PostFormValue("current") == a.Password && r.PostFormValue("password") != "" &&
			r.PostFormValue("password") == r.PostFormValue("confirm")
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: ok})
		if !ok {
			write(w, http.StatusBadRequest, "<h1>Not changed</h1>")
			return
		}
		write(w, http.StatusOK, "<h1>Password changed</h1>")
	})
	mux.HandleFunc("GET /passkey/options", a.getPasskeyOptions)
	mux.HandleFunc("POST /passkey/register", a.postPasskey)
	mux.HandleFunc("GET /passkey/request", a.getPasskeyRequest)
	mux.HandleFunc("POST /passkey/login", a.postPasskeyLogin)
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("slow") {
			time.Sleep(7 * time.Second)
		}
		a.postPassword(w, r)
	})
	mux.HandleFunc("POST /away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, a.UnapprovedURL+"/login", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /slow", func(w http.ResponseWriter, r *http.Request) {
		username := r.PostFormValue("username")
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: username == a.Username})
		// Longer than a next step is looked for on a page that has loaded, and
		// than a call to the page may take.
		time.Sleep(7 * time.Second)
		http.Redirect(w, r, "/password?slow=1&username="+url.QueryEscape(username), http.StatusSeeOther)
	})
	mux.HandleFunc("POST /trusted", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: r.PostFormValue("password") == a.Password})
		write(w, http.StatusOK, "<h1>Welcome</h1>"+afterSignIn)
	})
	mux.HandleFunc("POST /newsletter", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a.record(Post{Path: r.URL.Path, Form: r.PostForm})
		write(w, http.StatusOK, "<h1>Subscribed</h1>")
	})
	mux.HandleFunc("POST /login/account", func(w http.ResponseWriter, r *http.Request) {
		ok := r.PostFormValue("account") == AccountID && a.passwordOK(r)
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: ok})
		if !ok {
			write(w, http.StatusUnauthorized, "<h1>Wrong account, username, or password</h1>")
			return
		}
		write(w, http.StatusOK, "<h1>Welcome to the account</h1>")
	})
	mux.HandleFunc("POST /login/pin", func(w http.ResponseWriter, r *http.Request) {
		ok := r.PostFormValue("account") == AccountID && r.PostFormValue("pin") == PIN && a.passwordOK(r)
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: ok})
		if !ok {
			write(w, http.StatusUnauthorized, "<h1>Wrong account, PIN, username, or password</h1>")
			return
		}
		write(w, http.StatusOK, "<h1>Welcome to the account</h1>")
	})
	mux.HandleFunc("POST /totp", a.postCode)
	mux.HandleFunc("POST /combined", a.postCombined)
	mux.HandleFunc("GET /home", func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie(sessionCookie); err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		write(w, http.StatusOK, "<h1>Welcome</h1><p>Signed in as "+html.EscapeString(a.Username)+"</p>"+afterSignIn)
	})
	mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, a.UnapprovedURL+"/login", http.StatusFound)
	})
	mux.HandleFunc("GET /trap/totp", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, codeForm+trapScript)
	})
	mux.HandleFunc("GET /trap/combined", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, combinedForm+trapScript)
	})
	mux.HandleFunc("GET /trap/wait", func(w http.ResponseWriter, r *http.Request) {
		sprung := make(chan struct{})
		a.mu.Lock()
		a.trapped = append(a.trapped, sprung)
		a.mu.Unlock()
		select {
		case <-sprung:
			fmt.Fprint(w, a.UnapprovedURL+"/login")
		case <-r.Context().Done():
			// The page left by itself; it is no longer there to spring.
			a.mu.Lock()
			a.trapped = slices.DeleteFunc(a.trapped, func(c chan struct{}) bool { return c == sprung })
			a.mu.Unlock()
		}
	})
	mux.HandleFunc("GET /trap/spring", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "sprung %d\n", a.Spring())
	})
	return mux
}

// Unapproved serves a look-alike sign-in page on another origin.
func (a *App) Unapproved() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, pages["/login"]+codeForm)
	})
	mux.HandleFunc("POST /", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a.record(Post{Unapproved: true, Path: r.URL.Path, Form: r.PostForm})
		write(w, http.StatusOK, "<h1>Captured</h1>")
	})
	return mux
}

func (a *App) record(p Post) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.posts = append(a.posts, p)
}

// postRegister adds a user whose password and confirmation agree.
func (a *App) postRegister(w http.ResponseWriter, r *http.Request) {
	username, password := r.PostFormValue("username"), r.PostFormValue("password")
	a.mu.Lock()
	ok := username != "" && username != a.Username && password != "" &&
		password == r.PostFormValue("confirm") && a.users[username] == ""
	if ok {
		if a.users == nil {
			a.users = map[string]string{}
		}
		a.users[username] = password
	}
	a.posts = append(a.posts, Post{Path: r.URL.Path, Form: r.PostForm, OK: ok})
	a.mu.Unlock()
	if !ok {
		write(w, http.StatusBadRequest, "<h1>Not registered</h1>")
		return
	}
	write(w, http.StatusOK, "<h1>Account created</h1>")
}

func (a *App) postPassword(w http.ResponseWriter, r *http.Request) {
	username := r.PostFormValue("username")
	if want := a.Registered(username); want != "" {
		ok := subtle.ConstantTimeCompare([]byte(r.PostFormValue("password")), []byte(want)) == 1
		a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: ok})
		if !ok {
			write(w, http.StatusUnauthorized, "<h1>Wrong username or password</h1>")
			return
		}
		write(w, http.StatusOK, "<h1>Welcome</h1><p>Signed in as "+html.EscapeString(username)+"</p>")
		return
	}
	ok := a.passwordOK(r)
	a.record(Post{Path: r.URL.Path, Form: r.PostForm, OK: ok})
	if !ok {
		// As sites do, it asks again.
		write(w, http.StatusUnauthorized, "<h1>Wrong username or password</h1>"+pages["/login"])
		return
	}
	setCookie(w, pendingCookie)
	http.Redirect(w, r, "/totp", http.StatusSeeOther)
}

func (a *App) passwordOK(r *http.Request) bool {
	return r.PostFormValue("username") == a.Username &&
		subtle.ConstantTimeCompare([]byte(r.PostFormValue("password")), []byte(a.Password)) == 1
}

// postCode signs in with a code after the password step.
func (a *App) postCode(w http.ResponseWriter, r *http.Request) {
	_, noPassword := r.Cookie(pendingCookie)
	a.finish(w, r, noPassword == nil)
}

// postCombined signs in with the password and the code together.
func (a *App) postCombined(w http.ResponseWriter, r *http.Request) {
	a.finish(w, r, a.passwordOK(r))
}

// finish signs in, if the password passed, on an RFC 6238 code of the current
// step or a neighbor that was not accepted before.
func (a *App) finish(w http.ResponseWriter, r *http.Request, passwordOK bool) {
	_ = r.ParseForm()
	code := strings.Join(r.PostForm["code"], "")
	period := int64(a.TOTP.Period() / time.Second)
	now := time.Now().Unix() / period

	post := Post{Path: r.URL.Path, Form: r.PostForm}
	a.mu.Lock()
	for step := now - 1; step <= now+1 && passwordOK; step++ {
		if !a.used[step] && subtle.ConstantTimeCompare([]byte(code), []byte(a.TOTP.CodeAt(step))) == 1 {
			if a.used == nil {
				a.used = map[int64]bool{}
			}
			a.used[step] = true
			post.OK, post.Step = true, step
			break
		}
	}
	a.posts = append(a.posts, post)
	a.mu.Unlock()

	if !post.OK {
		write(w, http.StatusUnauthorized, "<h1>Wrong password or code</h1>")
		return
	}
	setCookie(w, sessionCookie)
	http.Redirect(w, r, "/home", http.StatusSeeOther)
}

func setCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "1", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func write(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// A favicon of its own keeps the browser from requesting one.
	fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>acred test app</title><link rel="icon" href="data:,">`+body)
}
