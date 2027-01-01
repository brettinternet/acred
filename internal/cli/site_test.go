package cli

import (
	"strings"
	"testing"
)

func TestSiteOrigin(t *testing.T) {
	t.Parallel()

	const secret = "hunter2pw"
	for input, want := range map[string]struct{ origin, alias string }{
		"github.com":                     {"https://github.com", "github.com"},
		" www.GitHub.com ":               {"https://www.github.com", "github.com"},
		"github.com:443":                 {"https://github.com", "github.com"},
		"dev.example:8080":               {"https://dev.example:8080", "dev.example-8080"},
		"devbox:8080":                    {"https://devbox:8080", "devbox-8080"},
		"localhost":                      {"http://localhost", "localhost"},
		"localhost:3000":                 {"http://localhost:3000", "localhost-3000"},
		"app.localhost:3000":             {"http://app.localhost:3000", "app.localhost-3000"},
		"127.0.0.1:8000":                 {"http://127.0.0.1:8000", "127.0.0.1-8000"},
		"[::1]":                          {"http://[::1]", "localhost"},
		"[::1]:3000":                     {"http://[::1]:3000", "localhost-3000"},
		"http://localhost:*":             {"http://localhost:*", "localhost"},
		"localhost:*":                    {"http://localhost:*", "localhost"},
		"http://*.myapp.localhost:*":     {"http://*.myapp.localhost:*", "myapp.localhost"},
		"https://*.preview.example.com":  {"https://*.preview.example.com", "preview.example.com"},
		"HTTPS://GitHub.com/login?a=1#b": {"https://github.com", "github.com"},
		"https://x.com/?p=" + secret:     {"https://x.com", "x.com"},
		"github.com/login?next=https://": {"https://github.com", "github.com"},
		"https://localhost:3000/a@b":     {"https://localhost:3000", "localhost-3000"},
		"https://github.com/a,b":         {"https://github.com", "github.com"},
		"https://xn--bcher-kva.example/": {"https://xn--bcher-kva.example", "xn--bcher-kva.example"},
	} {
		got, err := siteOrigin(input, false)
		if err != nil || got != want.origin {
			t.Errorf("siteOrigin(%q) = %q, %v; want %q", input, got, err, want.origin)
		} else if alias := suggestedAlias(got); alias != want.alias {
			t.Errorf("suggestedAlias(%q) = %q, want %q", got, alias, want.alias)
		}
	}

	for _, input := range []string{
		"", secret, secret + "/", "https://*." + secret, "*." + secret + ".compute.amazonaws.com:x",
		"https://bob:" + secret + "@example.com", "bob:" + secret + "@example.com", "bob:" + secret,
		"ftp://" + secret + ".example", secret + "://example.com", "https://" + secret + " x.com",
		"http://" + secret + ".example", "https://*.compute.amazonaws.com", "https://*.co.uk",
		"https://a.example/,https://" + secret + ".example", "a.example," + secret + ".example",
		secret + ".example.", "bücher-" + secret + ".example", "example.com:*",
	} {
		got, err := siteOrigin(input, false)
		if err == nil {
			t.Errorf("siteOrigin(%q) = %q, want a refusal", input, got)
		} else if strings.Contains(err.Error(), secret) {
			t.Errorf("siteOrigin(%q) repeats the input: %v", input, err)
		}
	}

	// The page that is kept to open has no query or fragment, which may hold a
	// secret.
	for input, want := range map[string]string{
		"github.com/login?token=" + secret:                "https://github.com/login",
		"HTTPS://GitHub.com/session/new#" + secret:        "https://github.com/session/new",
		"https://github.com/?p=" + secret:                 "",
		"github.com":                                      "",
		"https://*.preview.example.com/login?p=" + secret: "",
	} {
		site, err := siteOrigin(input, false)
		got, pageErr := sitePage(input, site)
		if err != nil || pageErr != nil || got != want {
			t.Errorf("sitePage(%q) = %q, %v, %v; want %q", input, got, err, pageErr, want)
		}
	}
	// A page that cannot be kept is refused, not dropped.
	for _, input := range []string{
		"github.com/login%zz", "github.com/100%", "github.com/" + strings.Repeat("a", 2100) + secret,
	} {
		site, err := siteOrigin(input, false)
		got, pageErr := sitePage(input, site)
		if err != nil || pageErr == nil || strings.Contains(pageErr.Error(), secret) {
			t.Errorf("sitePage(%.40q) = %q, %v, %v; want a refusal", input, got, err, pageErr)
		}
	}

	// --allow-http permits an explicit http origin and never picks http itself.
	for input, want := range map[string]string{"http://dev.example": "http://dev.example", "dev.example": "https://dev.example"} {
		if got, err := siteOrigin(input, true); err != nil || got != want {
			t.Errorf("siteOrigin(%q, allowHTTP) = %q, %v; want %q", input, got, err, want)
		}
	}
}
