package cli

import (
	"errors"
	"strings"
	"unicode"

	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// Refusals of a typed site. None repeats it, since it may be a secret typed in
// the wrong place; the errors of internal/origin quote their input.
var (
	errSite = errors.New("not a site: give a host such as github.com or localhost:3000, the address of a page, " +
		`or a pattern such as https://*.preview.example.com (a "*" port only on this machine)`)
	errSiteSeveral  = errors.New("give one site at a time; for an account with several, repeat --site")
	errSiteUserInfo = errors.New(`a site cannot hold user info, the part before "@"`)
	errSiteASCII    = errors.New("write the host in its xn-- (punycode) form")
	errSiteHTTP     = errors.New("http on a host that is not this machine needs --allow-http")
	errSiteSuffix   = errors.New("that wildcard is at a public suffix, which is too wide; name a narrower host")
)

// siteOrigin turns a site as a person types it into the origin to save: a bare
// host, a page URL, or an origin or pattern. A bare host gets https, or http if
// internal/origin allows that without --allow-http, which it does only for this
// machine. Otherwise it needs a dot or a port, so that a stray word is not taken
// for a host. The result has passed the same checks as any saved origin.
func siteOrigin(input string, allowHTTP bool) (string, error) {
	scheme, rest := "", strings.TrimSpace(input)
	// A "://" further along belongs to a path or query.
	if before, after, ok := strings.Cut(rest, "://"); ok && !strings.ContainsAny(before, "/?#") {
		scheme, rest = before, after
	}
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	_, next, _ := strings.Cut(rest, ",")
	switch {
	case strings.Contains(host, ","), strings.Contains(next, "://"):
		return "", errSiteSeveral
	case strings.Contains(host, "@"):
		return "", errSiteUserInfo
	// All of it, since what follows the host is not kept.
	case strings.ContainsFunc(rest, unicode.IsControl):
		return "", errSite
	case strings.ContainsFunc(host, func(c rune) bool { return c > unicode.MaxASCII }):
		return "", errSiteASCII
	}

	var rule origin.Rule
	var err error
	if scheme != "" {
		if rule, err = origin.ParseAccountOrigin(scheme+"://"+host, allowHTTP); err != nil {
			if _, err := origin.ParseAccountOrigin(scheme+"://"+host, true); err == nil {
				return "", errSiteHTTP
			}
			return "", errSite
		}
	} else if rule, err = origin.ParseAccountOrigin("http://"+host, false); err != nil {
		if !strings.ContainsAny(host, ".:") {
			return "", errSite
		}
		if rule, err = origin.ParseAccountOrigin("https://"+host, false); err != nil {
			return "", errSite
		}
	}
	if rule.ValidateNew() != nil {
		return "", errSiteSuffix
	}
	return rule.String(), nil
}

// sitePage is the page of a site as typed, which site is saved as, or "" if it
// names none below the root, or the site is a pattern. Its query and fragment
// are not kept. It refuses a page that cannot be kept, so that none is dropped
// without a word.
func sitePage(input, site string) (string, error) {
	rest := strings.TrimSpace(input)
	if before, after, ok := strings.Cut(rest, "://"); ok && !strings.ContainsAny(before, "/?#") {
		rest = after
	}
	i := strings.IndexAny(rest, "/?#")
	if i < 0 || strings.Contains(site, "*") {
		return "", nil
	}
	path := rest[i:]
	// Dropped before they are read, as nothing of them is kept.
	if end := strings.IndexAny(path, "?#"); end >= 0 {
		path = path[:end]
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	page, err := vault.PageURL(site + path)
	if err != nil || page == site+"/" {
		return "", err
	}
	return page, nil
}

// suggestedAlias names an account after an origin's host, without a leading
// "www.", and with its port if it has one: github.com, localhost-3000.
func suggestedAlias(o string) string {
	_, host, _ := strings.Cut(o, "://")
	host = strings.TrimPrefix(strings.TrimPrefix(host, "*."), "www.")
	host = strings.TrimSuffix(host, ":*")
	// A name holds no bracket.
	if rest, ok := strings.CutPrefix(host, "[::1]"); ok {
		host = "localhost" + rest
	}
	// A colon inside an IPv6 host's brackets is not a port's.
	if i := strings.LastIndexByte(host, ':'); i > strings.LastIndexByte(host, ']') {
		host = host[:i] + "-" + host[i+1:]
	}
	return vault.SuggestName(host)
}
