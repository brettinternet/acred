package vault

import "testing"

// A page from a tab or an import is metadata, which others read without a
// question, so it must not carry the token of a link.
func TestTakenPage(t *testing.T) {
	for address, want := range map[string]string{
		"https://github.com/login?return_to=x#y":                        "https://github.com/login",
		"https://gitlab.com/users/sign_in":                              "https://gitlab.com/users/sign_in",
		"https://x.example/Account/Log-In.aspx":                         "https://x.example/Account/Log-In.aspx",
		"https://x.example/login/8f3c1a9b2d4e6f708192":                  "",
		"https://x.example/signin/123e4567-e89b-12d3-a456-426614174000": "",
		"https://x.example/login/%38f3c1a9b2d4e6f708192":                "",
		"https://x.example/reset/8f3c1a9b":                              "",
		"https://x.example/invite/abc":                                  "",
		"https://x.example/signup":                                      "",
		"https://x.example/logout":                                      "",
		"https://x.example/":                                            "",
		"https://x.example/wp-login.php":                                "https://x.example/wp-login.php",
		"https://x.example/ServiceLogin":                                "https://x.example/ServiceLogin",
		"https://x.example/userlogin":                                   "https://x.example/userlogin",
		"https://x.example/sign-in":                                     "https://x.example/sign-in",
		"https://x.example/SAMLSignIn":                                  "https://x.example/SAMLSignIn",
		"https://x.example/login/signup":                                "https://x.example/login/signup",
		"https://x.example/loginov":                                     "",
		"https://x.example/signing-up":                                  "",
		"https://x.example/signing-out":                                 "",
		"https://x.example/design-inspiration":                          "",
		"https://x.example/blog-in-2020":                                "",
	} {
		if got := TakenPage(address); got != want {
			t.Errorf("TakenPage(%q) = %q, want %q", address, got, want)
		}
	}
}
