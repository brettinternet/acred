package origin

import (
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Website returns the domain that one party registered, if r is a site that
// stands for its website: an exact https origin on the default port, whose host
// is neither this machine, an IP address, nor a public suffix.
func (r Rule) Website() (string, bool) {
	if r.scheme != "https" || r.port != "" || r.anySub || r.loopback || strings.HasPrefix(r.host, "[") {
		return "", false
	}
	// The suffix list would read the last two numbers of an address as a domain.
	if _, err := netip.ParseAddr(r.host); err == nil {
		return "", false
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(r.host)
	return domain, err == nil
}

// Website is Rule.Website of a serialized page origin.
func Website(serializedOrigin string) (string, bool) {
	r, err := parse(serializedOrigin, false)
	if err != nil {
		return "", false
	}
	return r.Website()
}
