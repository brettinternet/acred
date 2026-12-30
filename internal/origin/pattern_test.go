package origin

import "testing"

// A pattern that covers less than a rule must not admit it: it decides which
// origins an agent may register.
func TestSavePattern(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		yes     []string
		no      []string
	}{
		{pattern: "*", yes: []string{"https://github.com", "http://dev.test", "http://*.localhost:*"}},
		{
			pattern: "http://localhost:*",
			yes:     []string{"http://localhost", "http://localhost:3000", "http://localhost:*"},
			no:      []string{"https://localhost", "http://app.localhost:3000", "http://*.localhost:*", "http://127.0.0.1:3000"},
		},
		{
			pattern: "http://localhost:3000",
			yes:     []string{"http://localhost:3000"},
			no:      []string{"http://localhost:*", "http://localhost", "http://localhost:3001"},
		},
		{
			pattern: "https://*.example.com",
			yes:     []string{"https://a.example.com", "https://a.b.example.com"},
			no:      []string{"https://example.com", "https://evilexample.com", "https://a.example.com.evil.com", "https://a.example.com:8443"},
		},
		{
			pattern: "http://*.myapp.localhost:*",
			yes:     []string{"http://a.myapp.localhost:5173", "http://*.myapp.localhost:*", "http://*.a.myapp.localhost"},
			no:      []string{"http://myapp.localhost", "http://*.localhost:*", "http://*.otherapp.localhost"},
		},
		{
			pattern: "https://example.com:*",
			yes:     []string{"https://example.com", "https://example.com:8443"},
			no:      []string{"https://a.example.com"},
		},
	}
	for _, tc := range tests {
		p, err := ParseSavePattern(tc.pattern)
		if err != nil {
			t.Fatalf("ParseSavePattern(%q): %v", tc.pattern, err)
		}
		for want, origins := range map[bool][]string{true: tc.yes, false: tc.no} {
			for _, o := range origins {
				r, err := ParseAccountOrigin(o, true)
				if err != nil {
					t.Fatalf("ParseAccountOrigin(%q): %v", o, err)
				}
				if p.MatchesRule(r) != want {
					t.Errorf("%q covers %q = %v, want %v", tc.pattern, o, !want, want)
				}
			}
		}
	}
	for _, raw := range []string{"", "**", "example.com", "https://*", "https://a.*.com", "https://example.com/x"} {
		if _, err := ParseSavePattern(raw); err == nil {
			t.Errorf("ParseSavePattern(%q) succeeded", raw)
		}
	}
}
