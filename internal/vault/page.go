package vault

import (
	"errors"
	"fmt"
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
	invalid := errors.New("not the address of a page: give an http or https URL, " +
		"in which two hex digits follow each % of the path")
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
		return "", fmt.Errorf("the address of a page is at most %d bytes", maxPage)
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

// NamesSite reports whether an address as typed is that of site, which an
// account has, or of a page on it.
func NamesSite(address, site string) bool {
	rest, ok := strings.CutPrefix(address, site)
	return ok && (rest == "" || strings.ContainsAny(rest[:1], "/?#"))
}

// TakenPage is the page to keep of an address that the person did not type as
// one, such as that of a tab or of an imported login, or "". It is kept only
// where its path says that it is for signing in, and only where no part of the path
// could be the token of a link, since the page is metadata.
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
		signIn = signIn || saysSignIn(segment)
	}
	if !signIn {
		return ""
	}
	return page
}

// saysSignIn reports whether one of the words of a part of a path ends in
// "login" or "signin", or is "sign" or "log" before "in".
func saysSignIn(segment string) bool {
	words := words(segment)
	for i, word := range words {
		if strings.HasSuffix(word, "login") || strings.HasSuffix(word, "signin") {
			return true
		}
		if (word == "sign" || word == "log") && i+1 < len(words) && words[i+1] == "in" {
			return true
		}
	}
	return false
}

// words takes text apart at what is no letter and at camel case, in lower case:
// "wp-login.php" is wp, login, php, and "SAMLSignIn" is saml, sign, in.
func words(text string) []string {
	var found []string
	var word []rune
	end := func() {
		if len(word) > 0 {
			found = append(found, strings.ToLower(string(word)))
		}
		word = word[:0]
	}
	letters := []rune(text)
	for i, r := range letters {
		if !unicode.IsLetter(r) {
			end()
			continue
		}
		// A capital starts a word after a small letter, and as the last of a run
		// of capitals that small letters follow.
		if unicode.IsUpper(r) && len(word) > 0 &&
			(unicode.IsLower(word[len(word)-1]) || i+1 < len(letters) && unicode.IsLower(letters[i+1])) {
			end()
		}
		word = append(word, r)
	}
	end()
	return found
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

// FormPage is the page that a form shows in the row of its site, in place of
// that site, or "": one below the root of a site that is not a pattern.
func (s AccountSummary) FormPage() string {
	page := s.OpenURL()
	for _, site := range s.Origins {
		if path, ok := strings.CutPrefix(page, site); ok && len(path) > 1 && path[0] == '/' {
			return page
		}
	}
	return ""
}

// EditedPage is the page to keep after a form that showed FormPage was left
// with sites and page, which is "" where no site has one. A page that was shown
// is then gone, and the root is opened, and one that was not shown stays.
func (s AccountSummary) EditedPage(sites []string, page string) string {
	if page != "" || s.FormPage() == "" {
		return page
	}
	return AccountSummary{Origins: sites}.rootPage()
}

// SavedPage is the page that OpenURL takes from the account, or "" where that is
// the root that it would open anyway.
func (s AccountSummary) SavedPage() string {
	if page := s.OpenURL(); page != s.rootPage() {
		return page
	}
	return ""
}
