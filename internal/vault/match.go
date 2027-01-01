package vault

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/brettinternet/acred/internal/origin"
)

// The choices for one site of an account, of how much of its website it stands
// for: see origin.Rule.Website.
const (
	MatchHost          = "host"           // only this host
	MatchWebsite       = "website"        // the website for a person, the default
	MatchWebsiteAgents = "website-agents" // the website for agents too
)

// ValidMatch reports whether value is a choice for a site.
func ValidMatch(value string) bool {
	return value == MatchHost || value == MatchWebsite || value == MatchWebsiteAgents
}

// CheckSiteMatch refuses the website for agents on a site that stands for no
// website. The other choices say nothing more than such a site does already.
func CheckSiteMatch(site, match string) error {
	if !ValidMatch(match) {
		return fmt.Errorf("the choice for a site must be %s, %s, or %s", MatchHost, MatchWebsite, MatchWebsiteAgents)
	}
	if match != MatchWebsiteAgents {
		return nil
	}
	r, err := origin.ParseAccountOrigin(site, true)
	if err != nil {
		return err
	}
	if _, ok := r.Website(); !ok {
		return fmt.Errorf("%s is for an https site on its usual port, such as https://github.com, and not for "+
			"http, another port, this machine, an IP address, or a pattern", MatchWebsiteAgents)
	}
	return nil
}

// canonicalMatch returns match by the canonical form of each site, every one of
// them one of origins, which are canonical. A site given two choices, as by two
// spellings, is refused: which holds would be by the order of a map.
func canonicalMatch(match map[string]string, origins []string) (map[string]string, error) {
	if len(match) == 0 {
		return nil, nil
	}
	canonical := make(map[string]string, len(match))
	for _, site := range slices.Sorted(maps.Keys(match)) {
		r, err := origin.ParseAccountOrigin(site, true)
		if err != nil || !slices.Contains(origins, r.String()) {
			return nil, errors.New("a choice is for a site that the account does not have")
		}
		if _, twice := canonical[r.String()]; twice {
			return nil, errors.New("one site is given two choices")
		}
		canonical[r.String()] = match[site]
	}
	return canonical, nil
}

// Fit is how an account fits the origin of a page, best first.
type Fit int

const (
	FitExact   Fit = iota // one of the account's sites
	FitWebsite            // another host of the website of a site, as its choice allows
	// The last two are an agent's alone, on another host of the website.
	FitAsk  // once the person says so
	FitHost // not, since the site is for its host alone
	FitNone
)

// Allowed reports whether a fill may go ahead as the account is.
func (f Fit) Allowed() bool { return f <= FitWebsite }

// Choice returns the choice for one of the account's sites.
func (s AccountSummary) Choice(site string) string {
	return cmp.Or(s.Match[site], MatchWebsite)
}

// Fit returns how the account fits the serialized page origin, for a person or
// an agent. Matches is the exact rule; this one adds the website to it.
func (s AccountSummary) Fit(page string, person bool) Fit {
	if s.Matches(page) {
		return FitExact
	}
	domain, ok := origin.Website(page)
	if !ok {
		return FitNone
	}
	fit := FitNone
	for i, r := range s.rules {
		if d, ok := r.Website(); !ok || d != domain {
			continue
		}
		switch choice := s.Choice(s.Origins[i]); {
		case choice == MatchWebsiteAgents, choice == MatchWebsite && person:
			return FitWebsite
		case person:
		case choice == MatchWebsite:
			fit = min(fit, FitAsk)
		default:
			fit = min(fit, FitHost)
		}
	}
	return fit
}

// Fitting returns those of the accounts that may be filled on the serialized
// page origin, those for the very site first and else in the order given.
func Fitting(accounts []AccountSummary, page string, person bool) []AccountSummary {
	fitting := slices.DeleteFunc(slices.Clone(accounts), func(a AccountSummary) bool {
		return !a.Fit(page, person).Allowed()
	})
	slices.SortStableFunc(fitting, func(a, b AccountSummary) int {
		return cmp.Compare(a.Fit(page, person), b.Fit(page, person))
	})
	return fitting
}

// SavedFor returns the host the account was saved for, if the page is another
// host that it fits for a person, and else "".
func (s AccountSummary) SavedFor(page string) string {
	if s.Fit(page, true) != FitWebsite {
		return ""
	}
	domain, _ := origin.Website(page)
	for i, r := range s.rules {
		if d, ok := r.Website(); ok && d == domain && s.Choice(s.Origins[i]) != MatchHost {
			return strings.TrimPrefix(s.Origins[i], "https://")
		}
	}
	return ""
}

// AgentSites returns the account's sites as an agent has them: each site that is
// set to the website for agents stands for its domain and every name under it.
func AgentSites(origins []string, match map[string]string) []string {
	sites := slices.Clone(origins)
	for _, o := range origins {
		if match[o] != MatchWebsiteAgents {
			continue
		}
		r, err := origin.ParseAccountOrigin(o, true)
		if err != nil {
			continue
		}
		domain, ok := r.Website()
		if !ok {
			continue
		}
		for _, site := range []string{"https://" + domain, "https://*." + domain} {
			if !slices.Contains(sites, site) {
				sites = append(sites, site)
			}
		}
	}
	return sites
}

// AgentSites returns the sites of the account as an agent has them.
func (s AccountSummary) AgentSites() []string { return AgentSites(s.Origins, s.Match) }

// Inheriting returns the account with, for each site it has no choice for, the
// choice of the account it replaces.
func (a Account) Inheriting(old *AccountSummary) Account {
	if old == nil {
		return a
	}
	if a.Page == "" {
		a.Page = old.Page
	}
	match := maps.Clone(a.Match)
	for _, o := range a.Origins {
		if _, given := match[o]; !given && old.Match[o] != "" {
			if match == nil {
				match = map[string]string{}
			}
			match[o] = old.Match[o]
		}
	}
	a.Match = match
	return a
}

// NewlyForAgents returns the domains of the sites that saving the account over
// old would set to the website for agents, which they are not yet.
func (a Account) NewlyForAgents(old *AccountSummary) []string {
	var domains []string
	a = a.Inheriting(old)
	for _, o := range a.Origins {
		if a.Match[o] != MatchWebsiteAgents || old != nil && old.Match[o] == MatchWebsiteAgents {
			continue
		}
		r, err := origin.ParseAccountOrigin(o, true)
		if err != nil {
			continue
		}
		if domain, ok := r.Website(); ok && !slices.Contains(domains, domain) {
			domains = append(domains, domain)
		}
	}
	return domains
}

// SameUsername returns the first of the accounts that has the username and a
// site on the website of one of the sites, or one of the sites itself.
func SameUsername(accounts []AccountSummary, username string, sites []string) (AccountSummary, bool) {
	if username == "" {
		return AccountSummary{}, false
	}
	for _, site := range sites {
		r, err := origin.ParseAccountOrigin(site, true)
		if err != nil {
			continue
		}
		domain, web := r.Website()
		for _, a := range accounts {
			if !strings.EqualFold(a.Username, username) {
				continue
			}
			same := slices.Contains(a.Origins, r.String()) || web && slices.ContainsFunc(a.rules, func(o origin.Rule) bool {
				d, ok := o.Website()
				return ok && d == domain
			})
			if same {
				return a, true
			}
		}
	}
	return AccountSummary{}, false
}

// SetMatch gives one site of the account that summary describes a choice, and
// keeps the rest of the account. It fails if the account was replaced since
// summary was read.
func (s *Service) SetMatch(ctx context.Context, summary AccountSummary, site, match string) (AccountSummary, error) {
	if !slices.Contains(summary.Origins, site) {
		return AccountSummary{}, errors.New("the account has no such site")
	}
	if err := CheckSiteMatch(site, match); err != nil {
		return AccountSummary{}, err
	}
	return s.change(ctx, summary, func(a *Account) {
		matches := maps.Clone(a.Match)
		if matches == nil {
			matches = map[string]string{}
		}
		matches[site] = match
		a.Match = matches
	})
}

// SetPage changes the page to open of the account that summary describes, which
// must be on one of its sites, and keeps the rest of it. It fails if the account
// was replaced since summary was read.
func (s *Service) SetPage(ctx context.Context, summary AccountSummary, page string) (AccountSummary, error) {
	page, err := PageURL(page)
	if err != nil {
		return AccountSummary{}, err
	}
	if site, err := origin.Normalize(page); err != nil || !summary.Matches(site) {
		return AccountSummary{}, errors.New("the page is not on a site of the account")
	}
	return s.change(ctx, summary, func(a *Account) { a.Page = page })
}

// AddSite adds the exact origin of a page, which the person said agents may use,
// to the account that summary describes, and keeps the rest of it. The origin
// must be another host of the website of a site that lets a person use it there.
// The site added stands for its host alone, so that the choice for the site
// saved first still decides the rest of the website. It fails if the account was
// replaced since summary was read.
func (s *Service) AddSite(ctx context.Context, summary AccountSummary, page string) (AccountSummary, error) {
	r, err := origin.ParseAccountOrigin(page, false)
	if err != nil {
		return AccountSummary{}, err
	}
	if r.String() != page || summary.Fit(page, false) != FitAsk {
		return AccountSummary{}, errors.New("this site cannot be added to the account")
	}
	if len(summary.Origins) >= MaxSites {
		return AccountSummary{}, errSites
	}
	return s.change(ctx, summary, func(a *Account) {
		matches := maps.Clone(a.Match)
		if matches == nil {
			matches = map[string]string{}
		}
		matches[page] = MatchHost
		a.Match, a.Origins = matches, append(slices.Clone(a.Origins), page)
	})
}
