package origin

import (
	"errors"
	"net/netip"
	"strings"
)

// RelyingPartyID returns the relying party ID of a passkey request made on a
// page origin, which has been checked against the account: requested, or the
// origin's host if it is empty. Since no browser checks a request that acred
// answers, it refuses what one would: an origin that is not a secure context, a
// host that is an IP address, and an ID that is neither the host nor a parent of
// it that one party registered.
func RelyingPartyID(pageOrigin, requested string) (string, error) {
	r, err := parse(pageOrigin, false)
	if err != nil {
		return "", err
	}
	if r.scheme != "https" && !isLocalhostName(r.host) {
		return "", errors.New("a passkey needs a secure context: https, or a localhost name")
	}
	if _, err := netip.ParseAddr(r.host); err == nil || strings.HasPrefix(r.host, "[") {
		return "", errors.New("a passkey needs a host name, not an IP address")
	}
	if requested == "" || requested == r.host {
		return r.host, nil
	}
	if !strings.HasSuffix(r.host, "."+requested) || !sameRegistrableDomain(r.host, requested) {
		return "", errors.New("the relying party ID is neither the page's host nor a parent of it that one party registered")
	}
	return requested, nil
}
