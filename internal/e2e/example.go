package e2e

import (
	"net/http"

	"github.com/brettinternet/acred/internal/totp"
)

// The fake account that signs in to the application where a person runs it:
// acred example-site and testapp.
const (
	FakeUsername = "ann@example.com"
	FakePassword = "correct horse"    // gitleaks:allow (fake account)
	FakeSeed     = "JBSWY3DPEHPK3PXP" // gitleaks:allow (fake account)
)

// NewExample is the application with the fake account, and a look-alike at
// unapprovedURL.
func NewExample(unapprovedURL string) (*App, error) {
	config, err := totp.Parse(FakeSeed)
	if err != nil {
		return nil, err
	}
	return &App{Username: FakeUsername, Password: FakePassword, TOTP: config, UnapprovedURL: unapprovedURL}, nil
}

// Example serves the pages of Approved that the examples use: sign-in, code,
// and sign-up. The pages that try to misdirect a fill stay with the tests.
func (a *App) Example() http.Handler {
	approved := a.Approved()
	mux := http.NewServeMux()
	for _, pattern := range []string{
		"GET /login", "POST /login", "GET /totp", "POST /totp", "GET /register", "POST /register", "GET /home",
	} {
		mux.Handle(pattern, approved)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, `<h1>acred example site</h1><ul><li><a href="/login">Sign in</a></li>`+
			`<li><a href="/register">Create an account</a></li></ul>`)
	})
	return mux
}
