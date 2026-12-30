package origin

import "strings"

// Pattern is a parsed --allow-save pattern: a set of account origins.
type Pattern struct {
	all  bool // "*"
	rule Rule // otherwise, with "*." and a "*" port allowed on any host
}

// ParseSavePattern parses origin syntax in which a leading "*." label and a "*"
// port are allowed on any host, or "*" alone for every origin.
func ParseSavePattern(raw string) (Pattern, error) {
	if raw == "*" {
		return Pattern{all: true}, nil
	}
	r, err := parse(raw, true)
	if err != nil {
		return Pattern{}, err
	}
	return Pattern{rule: r}, nil
}

// MatchesRule reports whether p covers every origin rule can match, so
// http://localhost:3000 does not cover http://localhost:*.
func (p Pattern) MatchesRule(rule Rule) bool {
	switch {
	case rule.scheme == "":
		return false
	case p.all:
		return true
	case p.rule.scheme != rule.scheme || (p.rule.port != "*" && p.rule.port != rule.port):
		return false
	case !p.rule.anySub:
		return !rule.anySub && rule.host == p.rule.host
	case rule.anySub && rule.host == p.rule.host:
		return true
	}
	return strings.HasSuffix(rule.host, "."+p.rule.host)
}

// String returns the canonical form of p.
func (p Pattern) String() string {
	if p.all {
		return "*"
	}
	return p.rule.String()
}
