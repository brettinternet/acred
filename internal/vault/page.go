package vault

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/brettinternet/acred/internal/origin"
)

// maxPage keeps the metadata small enough for an item's attributes.
const maxPage = 2048 // bytes

// tokenLength is how long a part of a path with letters and digits is taken for
// a token, such as a UUID or the key of a reset link.
const tokenLength = 20

// PageURL is address as a page to open is kept: the scheme, host, and path of an
// http or https URL. Its query, fragment, and user info are dropped, since any
// of them may hold a secret. Its error never quotes address.
func PageURL(address string) (string, error) {
	invalid := errors.New("not the address of a page: give an http or https URL")
	site, err := origin.Normalize(address)
	if err != nil {
		return "", invalid
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", invalid
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if len(site)+len(path) > maxPage {
		return "", invalid
	}
	return site + path, nil
}

// OnSites reports whether page is on one of sites, as an account has them.
func OnSites(sites []string, page string) bool {
	site, err := origin.Normalize(page)
	return err == nil && slices.ContainsFunc(sites, func(o string) bool {
		rule, err := origin.ParseAccountOrigin(o, true)
		return err == nil && rule.Matches(site)
	})
}

// TakenPage is the page to keep of an address that the person did not type as
// one, such as that of a tab or of an imported login, or "". It is kept only
// where its path says that it is for signing in, which leaves out where one
// signs up, resets, or signs out, and only where no part of the path could be
// the token of a link, since the page is metadata.
func TakenPage(address string) string {
	page, err := PageURL(address)
	if err != nil {
		return ""
	}
	u, err := url.Parse(page)
	if err != nil {
		return ""
	}
	var signIn bool
	for segment := range strings.SplitSeq(u.Path, "/") {
		if len(segment) >= tokenLength && strings.ContainsFunc(segment, unicode.IsLetter) &&
			strings.ContainsFunc(segment, unicode.IsDigit) {
			return ""
		}
		word := strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(segment))
		signIn = signIn || strings.Contains(word, "login") || strings.Contains(word, "signin")
	}
	if !signIn {
		return ""
	}
	return page
}

// rootPage is the root of the first site that names one host and port, or "".
func (s AccountSummary) rootPage() string {
	if i := slices.IndexFunc(s.Origins, func(o string) bool { return !strings.Contains(o, "*") }); i >= 0 {
		return s.Origins[i] + "/"
	}
	return ""
}

// OpenURL is the page to open to sign in: the one kept with the account, if it
// is on one of its sites, or else the root of its first exact site. It is ""
// for an account with neither. It says only where to go: what may be filled
// there is decided by the sites.
func (s AccountSummary) OpenURL() string {
	if site, err := origin.Normalize(s.Page); err == nil && s.Matches(site) {
		return s.Page
	}
	return s.rootPage()
}

// SavedPage is the page that OpenURL takes from the account, or "" where that is
// the root that it would open anyway.
func (s AccountSummary) SavedPage() string {
	if page := s.OpenURL(); page != s.rootPage() {
		return page
	}
	return ""
}
