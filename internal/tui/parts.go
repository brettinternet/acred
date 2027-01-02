package tui

// The two parts of the list: the accounts that an open tab fits, and the others.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/brettinternet/acred/internal/vault"
)

// What a line of the list is that is not an account.
const (
	blankLine = -1 - iota
	openHeading
	otherHeading
)

// listLines is the list as it is drawn and scrolled: for each line the index of
// its account in visible, or what else it is. Without an open part there are no
// headings.
func (m *model) listLines() []int {
	shown := len(m.visible())
	open := 0
	for _, a := range m.accounts[:m.open] {
		if m.keeps(a) {
			open++
		}
	}
	var lines []int
	for i := range shown {
		switch {
		case m.open == 0:
		case i == 0 && open > 0:
			lines = append(lines, openHeading)
		case i == open:
			if i > 0 {
				lines = append(lines, blankLine)
			}
			lines = append(lines, otherHeading)
		}
		lines = append(lines, i)
	}
	return lines
}

// headingText names a part as its heading does, the browser without its version.
func (m *model) headingText(line int) string {
	switch line {
	case openHeading:
		name := strings.TrimRight(m.browser.Name, " 0123456789")
		if name == "" || name == "browser" {
			name = "the browser"
		}
		return "Open in " + name
	case otherHeading:
		return "Other accounts"
	}
	return ""
}

// takeAccounts takes what the store lists, in the order of the names. Each
// account stays in its part, and a new one joins the part that it fits.
func (m *model) takeAccounts(listed []vault.AccountSummary) {
	was := make(map[string]bool, len(m.accounts))
	for i, a := range m.accounts {
		was[a.Alias] = i < m.open
	}
	parted := m.open > 0
	m.part(listed, func(a vault.AccountSummary) bool {
		open, known := was[a.Alias]
		return open || !known && parted && m.fitsTab(a)
	})
}

// arrange puts the list in order once the store and the tabs have been read
// since that was asked for. Nothing else moves an account to the other part: f
// sends a password, so no row may move as the person aims at it.
func (m *model) arrange() {
	if !m.arranging || !m.tabsFresh || !m.loaded || m.reading {
		return
	}
	named := slices.Clone(m.accounts)
	slices.SortStableFunc(named, func(a, b vault.AccountSummary) int { return strings.Compare(a.Alias, b.Alias) })
	m.part(named, m.fitsTab)
	// A browser that does not answer yet puts it in order when it first does.
	m.arranging = m.tabsErr != nil
	if !m.chosen && !m.arranging {
		m.alias, m.cursor, m.chosen = "", 0, true
	}
	m.reselect()
}

// part splits accounts, each part in the order given.
func (m *model) part(accounts []vault.AccountSummary, open func(vault.AccountSummary) bool) {
	var first, others []vault.AccountSummary
	for _, a := range accounts {
		if open(a) {
			first = append(first, a)
		} else {
			others = append(others, a)
		}
	}
	m.accounts, m.open = append(first, others...), len(first)
}

func (m *model) fitsTab(a vault.AccountSummary) bool {
	return m.tabsErr == nil && len(m.tabsFor(a)) > 0
}

// moved is that the person moved in the list, which then stays as it is.
func (m *model) moved() {
	if len(m.accounts) > 0 {
		m.arranging, m.chosen = false, true
	}
}

// stepLines is the account delta lines from the selected one. A step that ends
// on a heading or a blank line goes back to the account before it, or past it if
// there is none to go to.
func (m *model) stepLines(delta int) int {
	lines := m.listLines()
	from := slices.Index(lines, m.cursor)
	to := clamp(from+delta, 0, len(lines)-1)
	step := 1
	if to < from {
		step = -1
	}
	for line := to; line != from; line -= step {
		if lines[line] >= 0 {
			return lines[line]
		}
	}
	for line := to; line >= 0 && line < len(lines); line += step {
		if lines[line] >= 0 {
			return lines[line]
		}
	}
	return m.cursor
}

// stepPart selects the first account of the next part, or of this part and then
// of the previous one.
func (m *model) stepPart(id actionID) {
	to := -1
	lines := m.listLines()
	for i, line := range lines {
		if line != openHeading && line != otherHeading {
			continue
		}
		first := lines[i+1]
		if id == doPreviousPart && first < m.cursor {
			to = first
		}
		if id == doNextPart && first > m.cursor && to < 0 {
			to = first
		}
	}
	if to >= 0 {
		m.selectRow(to)
	}
}

// selectRow selects the account at index i of visible.
func (m *model) selectRow(i int) {
	m.moved()
	m.cursor, m.alias = i, m.visible()[i].Alias
}

// openMark says how many open tabs the account may be filled on: a mark, and the
// number where there are several.
func (m *model) openMark(a vault.AccountSummary) (mark span, count string) {
	t := m.theme
	switch {
	case m.tabsErr != nil:
		return span{"—", t.faint}, ""
	case !m.tabsSeen:
		return span{"…", t.faint}, ""
	}
	switch n := len(m.tabsFor(a)); n {
	case 0:
		return span{" ", style{}}, ""
	case 1:
		return span{"●", t.success}, ""
	default:
		return span{"●", t.success}, strconv.Itoa(n)
	}
}
