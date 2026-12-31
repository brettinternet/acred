package origin

import "testing"

func TestRelyingPartyID(t *testing.T) {
	// want is empty for a refusal.
	for _, tc := range []struct{ page, requested, want string }{
		{"https://login.example.com", "", "login.example.com"},
		{"https://login.example.com", "example.com", "example.com"},
		{"https://login.example.com:8443", "login.example.com", "login.example.com"},
		{"http://localhost:3000", "", "localhost"},
		{"http://a.app.localhost:3000", "app.localhost", "app.localhost"},
		{"https://example.com", "login.example.com", ""},
		{"https://badexample.com", "example.com", ""},
		{"https://example.com", "com", ""},
		{"https://ann.github.io", "github.io", ""},
		{"https://bucket.s3.amazonaws.com", "amazonaws.com", ""},
		{"https://example.com", "other.com", ""},
		{"http://intranet.example.com", "", ""},
		{"http://127.0.0.1:3000", "", ""},
		{"https://192.0.2.1", "", ""},
		{"https://[::1]", "", ""},
	} {
		got, err := RelyingPartyID(tc.page, tc.requested)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("RelyingPartyID(%q, %q) = %q, %v; want %q", tc.page, tc.requested, got, err, tc.want)
		}
	}
}
