package tui

import (
	"fmt"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/activity"
)

// tabs are the screens in the title row, in their order, each by the action that
// opens it.
var tabs = [...]actionID{doAccounts, doActivity, doStatus}

var tabScreens = map[actionID]screen{doAccounts: listScreen, doActivity: activityScreen, doStatus: statusScreen}

// openTab shows one of the three screens, as it was left.
func (m *model) openTab(to screen) tea.Cmd {
	if m.screen == to {
		return nil
	}
	m.screen, m.scroll = to, 0
	if to == activityScreen {
		return m.loadActivity()
	}
	return nil
}

// onTab reports that the screen is one of the tabs. From the others a number
// leads nowhere, and they show no tabs.
func (m *model) onTab() bool {
	return m.screen == listScreen || m.screen == activityScreen || m.screen == statusScreen
}

// tabMark is what a tab has to be looked at for: refusals of agents that were
// not seen, or a check that warns or fails.
func (m *model) tabMark(tab actionID) []span {
	t := m.theme
	switch tab {
	case doActivity:
		if n := len(activity.Refusals(m.log.entries[:m.log.unseen], m.now())); n > 0 {
			return []span{{" ▲ " + strconv.Itoa(n), t.warning}}
		}
	case doStatus:
		var mark []span
		for _, c := range m.checks {
			switch c.Status {
			case StatusFail:
				return []span{{" ✗", t.failure}}
			case StatusWarn:
				mark = []span{{" ▲", t.warning}}
			}
		}
		return mark
	}
	return nil
}

// tabCount is how many rows the chosen tab has, and its filter after a space.
func (m *model) tabCount() string {
	shown, all, loaded := 0, 0, false
	switch m.screen {
	case listScreen:
		shown, all, loaded = len(m.visible()), len(m.accounts), m.loaded
	case activityScreen:
		shown, all, loaded = len(m.visibleActivity()), len(m.log.entries), m.log.loaded
	default:
		return ""
	}
	if filter := m.currentFilter().text; filter != "" {
		return fmt.Sprintf("%d/%d /%s", shown, all, filter)
	}
	if !loaded {
		return ""
	}
	return strconv.Itoa(shown)
}

// tabsWidth is how much of the tabs is drawn.
type tabsWidth struct {
	brand  bool
	others int // the tabs that are not chosen
}

const (
	othersGone   = iota
	othersMarked // those with a mark, by their key
	othersNamed
)

// tabsWidths is from the widest to the narrowest: the tabs that are not chosen
// give up their room first.
var tabsWidths = []tabsWidth{{true, othersNamed}, {true, othersMarked}, {false, othersMarked}, {false, othersGone}}

func (m *model) tabSpans(as tabsWidth, count string) []span {
	t := m.theme
	var spans []span
	add := func(part ...span) {
		gap := "  "
		if spans == nil {
			gap = " "
		}
		spans = append(append(spans, span{gap, style{}}), part...)
	}
	if as.brand {
		add(span{"acred", t.key})
	}
	if !m.onTab() {
		return spans
	}
	for _, tab := range tabs {
		name, mark := catalog[tab].name, m.tabMark(tab)
		switch {
		case tabScreens[tab] == m.screen:
			// The brackets say which it is without color.
			part := []span{{"[" + name + "]", t.strong}}
			if count != "" {
				part = append(part, span{" " + count, t.muted})
			}
			add(append(part, mark...)...)
		case as.others == othersNamed:
			add(append([]span{{name, t.muted}}, mark...)...)
		case as.others == othersMarked && mark != nil:
			add(append([]span{{keyOf(tab), t.muted}}, mark...)...)
		}
	}
	return spans
}

// titleRow is the tabs, and the store and the bound browser, which are named on
// every screen so that nothing goes to one the person cannot see. The tabs have
// only the room that those leave. untold is the count and filter of the chosen
// tab where there is none for them.
func (m *model) titleRow() (row, untold string) {
	t := m.theme
	var bound []span
	if m.storeErr != nil {
		bound = append(bound, span{"✗ ", t.failure})
	}
	bound = append(bound, span{m.options.Store, t.strong})
	switch {
	case m.tabsErr != nil:
		bound = append(bound, span{"  ", style{}}, span{"✗ ", t.failure}, span{"browser", t.strong})
	case m.browser.Name != "":
		bound = append(bound, span{"  ", style{}}, span{m.browser.Name, t.muted})
	}
	count := m.tabCount()
	if name := m.options.SSHHost; name != "" {
		host := span{"ssh " + name, t.muted}
		hostWidth := spansWidth([]span{host})
		switch {
		case 1+spansWidth(bound)+2+hostWidth+1 <= m.width:
			bound = append(bound, span{"  ", style{}}, host)
		case hostWidth+3 <= m.width/2:
			// The browser is cut, and not the host.
			left := append([]span{{" ", style{}}}, bound...)
			return justify(m.width, style{}, left, []span{host, {" ", style{}}}), count
		}
		// A host that takes more than half of the row gives way to the two.
	}
	bound = append(bound, span{" ", style{}})
	boundWidth := spansWidth(bound)
	if 1+boundWidth > m.width {
		return fitSpans(append([]span{{" ", style{}}}, bound...), m.width, style{}), count
	}
	draw := func(left []span) string {
		return fitSpans(left, m.width-boundWidth, style{}) + fitSpans(bound, boundWidth, style{})
	}
	for _, said := range []string{count, ""} {
		for _, as := range tabsWidths {
			left := m.tabSpans(as, said)
			if spansWidth(left)+2+boundWidth <= m.width {
				if said == count {
					return draw(left), ""
				}
				return draw(left), count
			}
		}
	}
	return draw(nil), count
}
