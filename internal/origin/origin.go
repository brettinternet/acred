// Package origin parses account origins and matches them against page origins.
//
// An account origin is an exact serialized origin such as https://github.com,
// or an https origin with a leading "*." label, which matches the names under a
// host without leaving its registrable domain. Hosts the browser pins to
// loopback (localhost, names under .localhost, 127.0.0.0/8, and [::1]) may also
// use http and a "*" port, and .localhost names an http "*." label.
package origin

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Rule is a parsed account origin.
type Rule struct {
	scheme   string
	host     string // lowercase; IPv6 in brackets; the suffix after "*." when anySub
	anySub   bool   // host began with "*.": match one or more labels under host
	port     string // "" for the scheme's default, "*" for any, otherwise digits
	loopback bool
}

// ParseAccountOrigin parses an origin an account may be filled on.
// A non-loopback http origin requires allowHTTP.
func ParseAccountOrigin(raw string, allowHTTP bool) (Rule, error) {
	r, err := parse(raw, true)
	if err != nil {
		return Rule{}, err
	}
	if r.anySub && !isLocalhostName(r.host) {
		if r.scheme != "https" {
			return Rule{}, fmt.Errorf(`origin %q: a "*." label on http is allowed only on .localhost names`, raw)
		}
		if _, err := netip.ParseAddr(r.host); err == nil {
			return Rule{}, fmt.Errorf(`origin %q: an IP address takes no "*." label`, raw)
		}
	}
	if r.port == "*" && !r.loopback {
		return Rule{}, fmt.Errorf(`origin %q: a "*" port is allowed only on loopback hosts`, raw)
	}
	if r.scheme == "http" && !r.loopback && !allowHTTP {
		return Rule{}, fmt.Errorf("origin %q: http on a non-loopback host requires --allow-http", raw)
	}
	return r, nil
}

// ValidateNew refuses a rule that may not be saved, though a stored account may
// still hold it: a wildcard directly under a public suffix, whose subdomains
// belong to strangers, or one whose every subdomain is a public suffix, which
// could never match. It is not part of parsing, because the suffix list grows
// between releases and must not make a stored account unreadable.
func (r Rule) ValidateNew() error {
	if !r.anySub || isLocalhostName(r.host) {
		return nil
	}
	if suffix, _ := publicsuffix.PublicSuffix(r.host); suffix == r.host {
		return fmt.Errorf("origin %q: %s is a public suffix, so anyone may register a name under it", r, r.host)
	}
	// A list entry such as *.compute.amazonaws.com shows in any one child.
	child := "acred-probe." + r.host
	if suffix, _ := publicsuffix.PublicSuffix(child); suffix == child {
		return fmt.Errorf("origin %q: every name under %s is a public suffix, so it would match nothing", r, r.host)
	}
	return nil
}

// Normalize returns the serialized origin of a page origin or page URL,
// such as self.origin or a tab's URL. Only http and https have one.
func Normalize(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("origin %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("origin %q: scheme must be http or https", raw)
	}
	if u.Opaque != "" || u.Host == "" {
		return "", fmt.Errorf("origin %q: missing host", raw)
	}
	r, err := parse(u.Scheme+"://"+u.Host, false)
	if err != nil {
		return "", err
	}
	return r.String(), nil
}

// Matches reports whether the exact serialized origin is allowed by r.
func (r Rule) Matches(serializedOrigin string) bool {
	if r.scheme == "" {
		return false
	}
	o, err := parse(serializedOrigin, false)
	if err != nil || o.scheme != r.scheme {
		return false
	}
	if r.port != "*" && o.port != r.port {
		return false
	}
	if !r.anySub {
		return o.host == r.host
	}
	return strings.HasSuffix(o.host, "."+r.host) && (isLocalhostName(r.host) || sameRegistrableDomain(o.host, r.host))
}

// sameRegistrableDomain reports whether a and b are under one domain that one
// party registered. It is false if either is a public suffix.
func sameRegistrableDomain(a, b string) bool {
	da, errA := publicsuffix.EffectiveTLDPlusOne(a)
	db, errB := publicsuffix.EffectiveTLDPlusOne(b)
	return errA == nil && errB == nil && da == db
}

// String returns the canonical form of r.
func (r Rule) String() string {
	var b strings.Builder
	b.WriteString(r.scheme)
	b.WriteString("://")
	if r.anySub {
		b.WriteString("*.")
	}
	b.WriteString(r.host)
	if r.port != "" {
		b.WriteString(":")
		b.WriteString(r.port)
	}
	return b.String()
}

// parse reads scheme://host[:port] with an optional trailing "/".
// With wildcards, it accepts a "*" port and a leading "*." label on any host;
// the caller decides which hosts may carry them.
func parse(raw string, wildcards bool) (Rule, error) {
	fail := func(msg string) (Rule, error) {
		return Rule{}, fmt.Errorf("origin %q: %s", raw, msg)
	}

	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return fail("want scheme://host[:port]")
	}
	scheme = strings.ToLower(scheme)
	if scheme != "http" && scheme != "https" {
		return fail("scheme must be http or https")
	}

	rest = strings.TrimSuffix(rest, "/")
	switch {
	case strings.ContainsAny(rest, "?#"):
		return fail("an origin has no query or fragment")
	case strings.Contains(rest, "/"):
		return fail("an origin has no path")
	case strings.Contains(rest, "@"):
		return fail("an origin has no user info")
	}
	for _, c := range rest {
		if c > 0x7e {
			return fail("use the punycode (xn--) form of the host, as browsers serialize it")
		}
		if c <= ' ' || c == '\\' {
			return fail("invalid character in host")
		}
	}

	host, port, err := splitHostPort(rest)
	if err != nil {
		return fail(err.Error())
	}

	r := Rule{scheme: scheme}
	if strings.HasPrefix(host, "*.") {
		if !wildcards {
			return fail("wildcards are not allowed here")
		}
		r.anySub = true
		host = host[2:]
	}
	r.host, r.loopback, err = canonicalHost(host)
	if err != nil {
		return fail(err.Error())
	}

	switch port {
	case "":
	case "*":
		if !wildcards {
			return fail("wildcards are not allowed here")
		}
		r.port = port
	default:
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return fail("port must be 1-65535")
		}
		if (scheme == "https" && n != 443) || (scheme == "http" && n != 80) {
			r.port = strconv.FormatUint(n, 10)
		}
	}
	return r, nil
}

func splitHostPort(s string) (host, port string, err error) {
	if strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return "", "", errors.New("missing ] in IPv6 host")
		}
		host, s = s[:end+1], s[end+1:]
		if s == "" {
			return host, "", nil
		}
		if s[0] != ':' {
			return "", "", errors.New("unexpected text after IPv6 host")
		}
		return host, s[1:], nil
	}
	host, port, hasPort := strings.Cut(s, ":")
	if hasPort && (port == "" || strings.Contains(port, ":")) {
		return "", "", errors.New("invalid port")
	}
	return host, port, nil
}

// canonicalHost lowercases and validates a host and reports whether the
// browser pins it to loopback.
func canonicalHost(host string) (string, bool, error) {
	if host == "" {
		return "", false, errors.New("missing host")
	}
	if strings.HasPrefix(host, "[") {
		// After "*.", splitHostPort has not seen to the closing bracket.
		inner, closed := strings.CutSuffix(host[1:], "]")
		addr, err := netip.ParseAddr(inner)
		if !closed || err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" {
			return "", false, errors.New("invalid IPv6 host")
		}
		return "[" + addr.String() + "]", addr.IsLoopback(), nil
	}

	host = strings.ToLower(host)
	labels := strings.Split(host, ".")
	if last := labels[len(labels)-1]; last != "" && (isDigits(last) || strings.HasPrefix(last, "0x")) {
		// Browsers read a host ending in a numeric label as IPv4 and
		// serialize it in dotted-decimal form, so require that form.
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is4() {
			return "", false, errors.New("write an IPv4 host in dotted-decimal form, such as 127.0.0.1")
		}
		return host, addr.IsLoopback(), nil
	}
	for _, l := range labels {
		if l == "" {
			return "", false, errors.New("empty label in host")
		}
		for _, c := range l {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
				return "", false, fmt.Errorf("invalid character %q in host", c)
			}
		}
	}
	return host, isLocalhostName(host), nil
}

func isLocalhostName(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
