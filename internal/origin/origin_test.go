package origin

import (
	"strings"
	"testing"
)

func TestParseAccountOrigin(t *testing.T) {
	t.Parallel()

	ok := []struct {
		raw       string
		allowHTTP bool
		want      string
	}{
		{"https://github.com", false, "https://github.com"},
		{"HTTPS://GitHub.COM/", false, "https://github.com"},
		{"https://github.com:443", false, "https://github.com"},
		{"https://github.com:8443", false, "https://github.com:8443"},
		{"https://xn--bcher-kva.example", false, "https://xn--bcher-kva.example"},
		{"https://[2001:DB8::1]", false, "https://[2001:db8::1]"},
		{"http://dev.test", true, "http://dev.test"},
		{"http://dev.test:80", true, "http://dev.test"},
		{"http://localhost", false, "http://localhost"},
		{"http://localhost:3000", false, "http://localhost:3000"},
		{"http://localhost:*", false, "http://localhost:*"},
		{"http://app.localhost:*", false, "http://app.localhost:*"},
		{"http://*.localhost:*", false, "http://*.localhost:*"},
		{"http://*.myapp.localhost:5173", false, "http://*.myapp.localhost:5173"},
		{"https://*.myapp.localhost", false, "https://*.myapp.localhost"},
		{"http://127.0.0.1:*", false, "http://127.0.0.1:*"},
		{"http://127.8.9.10:8080", false, "http://127.8.9.10:8080"},
		{"http://[::1]:*", false, "http://[::1]:*"},
		{"https://*.preview.example.com", false, "https://*.preview.example.com"},
		{"HTTPS://*.Preview.Example.com:8443/", false, "https://*.preview.example.com:8443"},
		{"https://*.xn--bcher-kva.example", false, "https://*.xn--bcher-kva.example"},
	}
	for _, tc := range ok {
		r, err := ParseAccountOrigin(tc.raw, tc.allowHTTP)
		if err != nil {
			t.Errorf("ParseAccountOrigin(%q, %v): %v", tc.raw, tc.allowHTTP, err)
			continue
		}
		if got := r.String(); got != tc.want {
			t.Errorf("ParseAccountOrigin(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	bad := []struct {
		raw       string
		allowHTTP bool
		why       string
	}{
		{"github.com", false, "scheme"},
		{"ftp://github.com", false, "scheme"},
		{"https://github.com/login", false, "path"},
		{"https://github.com//", false, "path"},
		{"https://github.com?x=1", false, "query"},
		{"https://github.com?", false, "query"},
		{"https://github.com#top", false, "fragment"},
		{"https://user@github.com", false, "user info"},
		{"https://user:@github.com", false, "user info"},
		{"https://bücher.example", false, "punycode"},
		{"https://", false, "host"},
		{"https://github.com:", false, "port"},
		{"https://github.com:0", false, "port"},
		{"https://github.com:65536", false, "port"},
		{"https://github.com:*", false, "loopback"},
		{"http://*.github.com", true, ".localhost"},
		{"https://*.[", false, "IPv6"},
		{"https://*.127.0.0.1", false, "IP address"},
		{"https://*.192.168.1.10", false, "IP address"},
		{"https://*.[::1]", false, "port"},
		{"https://*.[2001:db8::1]", false, "port"},
		{"https://*.preview.example.com:*", false, "loopback"},
		{"https://*github.com", false, "character"},
		{"https://git*.com", false, "character"},
		{"https://github..com", false, "label"},
		{"https://127.1", false, "dotted-decimal"},
		{"https://0x7f.0.0.1", false, "dotted-decimal"},
		{"https://[::ffff:127.0.0.1]", false, "IPv6"},
		{"https://[fe80::1%25en0]", false, "IPv6"},
		{"http://dev.test", false, "--allow-http"},
		{"http://192.168.1.10:8080", false, "--allow-http"},
		{"http://dev.test:*", true, "loopback"},
		{"http://*.dev.test", true, ".localhost"},
		{"http://*.127.0.0.1", true, ".localhost"},
		{"http://*.localhost.evil.com", true, ".localhost"},
		{"http://128.0.0.1:*", true, "loopback"},
		{"http://[::2]:*", true, "loopback"},
		{"http://*.*.localhost", false, "character"},
		{"http://*:*", false, "character"},
		{"https://git hub.com", false, "character"},
	}
	for _, tc := range bad {
		_, err := ParseAccountOrigin(tc.raw, tc.allowHTTP)
		if err == nil {
			t.Errorf("ParseAccountOrigin(%q, %v) succeeded, want error about %s", tc.raw, tc.allowHTTP, tc.why)
			continue
		}
		if !strings.Contains(err.Error(), tc.why) {
			t.Errorf("ParseAccountOrigin(%q, %v) = %v, want error about %s", tc.raw, tc.allowHTTP, err, tc.why)
		}
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()

	ok := map[string]string{
		"https://github.com":                     "https://github.com",
		"https://GitHub.com:443/login?next=/#x":  "https://github.com",
		"https://user:@github.com/":              "https://github.com",
		"http://app.localhost:5173/dashboard":    "http://app.localhost:5173",
		"http://[0:0:0:0:0:0:0:1]:9222/json":     "http://[::1]:9222",
		"http://127.0.0.1:80/":                   "http://127.0.0.1",
		"https://xn--bcher-kva.example:8443/a/b": "https://xn--bcher-kva.example:8443",
	}
	for raw, want := range ok {
		got, err := Normalize(raw)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}

	for _, raw := range []string{
		"about:blank",
		"chrome://newtab/",
		"file:///etc/passwd",
		"data:text/html,hi",
		"null",
		"https://bücher.example/",
		"http://localhost:*",
		"http://*.localhost",
	} {
		if got, err := Normalize(raw); err == nil {
			t.Errorf("Normalize(%q) = %q, want error", raw, got)
		}
	}
}

func TestRuleMatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		rule string
		yes  []string
		no   []string
	}{
		{
			rule: "https://github.com",
			yes:  []string{"https://github.com", "https://github.com:443"},
			no: []string{
				"http://github.com", "https://github.com:8443", "https://api.github.com",
				"https://github.com.evil.com", "https://evilgithub.com", "https://github.com/login",
			},
		},
		{
			rule: "http://localhost:*",
			yes:  []string{"http://localhost", "http://localhost:3000", "http://localhost:80"},
			no:   []string{"https://localhost:3000", "http://app.localhost:3000", "http://127.0.0.1:3000"},
		},
		{
			rule: "http://localhost:3000",
			yes:  []string{"http://localhost:3000"},
			no:   []string{"http://localhost", "http://localhost:3001"},
		},
		{
			rule: "http://*.myapp.localhost:*",
			yes:  []string{"http://a.myapp.localhost:5173", "http://a.b.myapp.localhost", "http://feat-1.myapp.localhost:80"},
			no: []string{
				"http://myapp.localhost:5173", "http://amyapp.localhost:5173", "http://a.other.localhost:5173",
				"http://a.myapp.localhost.evil.com", "https://a.myapp.localhost",
			},
		},
		{
			rule: "http://*.localhost:*",
			yes:  []string{"http://app.localhost:3000", "http://x.y.localhost"},
			no:   []string{"http://localhost:3000", "http://127.0.0.1:3000", "http://localhost.com"},
		},
		{
			rule: "http://[::1]:*",
			yes:  []string{"http://[::1]:9222", "http://[0::1]"},
			no:   []string{"http://[::2]:9222", "http://localhost:9222"},
		},
		{
			rule: "http://127.0.0.1:8080",
			yes:  []string{"http://127.0.0.1:8080"},
			no:   []string{"http://127.0.0.2:8080", "http://localhost:8080"},
		},
		{
			rule: "https://*.preview.example.com",
			yes:  []string{"https://a.preview.example.com", "https://a.b.c.preview.example.com:443"},
			no: []string{
				"https://preview.example.com", "https://evilpreview.example.com", "https://a.example.com",
				"https://a.preview.example.com.evil.com", "http://a.preview.example.com", "https://a.preview.example.com:8443",
			},
		},
		{
			rule: "https://*.example.com:8443",
			yes:  []string{"https://a.example.com:8443"},
			no:   []string{"https://a.example.com", "https://a.example.com:8444", "https://example.com:8443"},
		},
		{
			rule: "https://*.xn--bcher-kva.example",
			yes:  []string{"https://a.xn--bcher-kva.example"},
			no:   []string{"https://xn--bcher-kva.example", "https://a.xn--bchr-kva.example"},
		},
		// Not a public suffix, but some names under it are.
		{
			rule: "https://*.amazonaws.com",
			yes:  []string{"https://console.amazonaws.com"},
			no:   []string{"https://evil.s3.amazonaws.com", "https://s3.amazonaws.com", "https://a.b.compute.amazonaws.com"},
		},
		// Public suffixes, as a stored account may hold them.
		{rule: "https://*.com", no: []string{"https://evil.com", "https://a.evil.com"}},
		{rule: "https://*.co.uk", no: []string{"https://evil.co.uk"}},
		{rule: "https://*.github.io", no: []string{"https://evil.github.io", "https://a.evil.github.io"}},
		{rule: "https://*.vercel.app", no: []string{"https://evil.vercel.app"}},
	}
	for _, tc := range tests {
		r, err := ParseAccountOrigin(tc.rule, false)
		if err != nil {
			t.Fatalf("ParseAccountOrigin(%q): %v", tc.rule, err)
		}
		for _, o := range tc.yes {
			if !r.Matches(o) {
				t.Errorf("%q should match %q", tc.rule, o)
			}
		}
		for _, o := range tc.no {
			if r.Matches(o) {
				t.Errorf("%q should not match %q", tc.rule, o)
			}
		}
	}

	if (Rule{}).Matches("https://github.com") {
		t.Error("zero Rule matched")
	}
}

// A wildcard directly under a shared domain would reach strangers' sites.
func TestValidateNew(t *testing.T) {
	t.Parallel()

	for raw, refused := range map[string]bool{
		"https://*.com":                   true,
		"https://*.co.uk":                 true,
		"https://*.github.io":             true,
		"https://*.vercel.app":            true,
		"https://*.s3.amazonaws.com":      true,
		"https://*.compute.amazonaws.com": true,  // every name under it is a suffix
		"https://*.amazonaws.com":         false, // the match check covers what is under it
		"https://*.myapp.vercel.app":      false,
		"https://*.preview.example.com":   false,
		"https://github.io":               false,
		"http://*.localhost:*":            false,
		"https://*.myapp.localhost":       false,
	} {
		r, err := ParseAccountOrigin(raw, false)
		if err != nil {
			t.Fatalf("ParseAccountOrigin(%q): %v", raw, err)
		}
		err = r.ValidateNew()
		if (err != nil) != refused || (refused && !strings.Contains(err.Error(), "public suffix")) {
			t.Errorf("ValidateNew(%q) = %v, want refused %v", raw, err, refused)
		}
	}
}
