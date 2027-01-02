package tui

// The view of one account, in the whole window or in a pane beside the list.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	// paneFrom is the width from which the selected account is beside the list.
	paneFrom = 110
	// paneMost is more than the values of most accounts take.
	paneMost = 72
	// keysFrom is the width from which a key is drawn beside what it acts on.
	keysFrom = 40
	// tabsInView is how many open tabs an account names.
	tabsInView = 3
	// usesInView is how many entries of the record of activity it has.
	usesInView = 3
)

// accountsBody draws the list, the account that is open, or in a wide window
// both, in at most height rows.
func (m *model) accountsBody(height int) []string {
	shown := m.visible()
	switch {
	case m.width < paneFrom && m.screen == accountScreen:
		return m.accountBody(m.account, m.width, height)
	case m.width < paneFrom || m.screen == listScreen && len(shown) == 0:
		return m.listBody(m.width)
	}
	a := m.account
	if m.screen == listScreen {
		s := shown[m.cursor]
		a = &account{alias: s.Alias, values: m.listedValues(s), loaded: true, cursor: -1}
	}
	width := min(m.width*2/5, paneMost)
	left := m.width - width - 1
	list, pane := m.listBody(left), m.accountBody(a, width, height)
	rows := make([]string, max(0, height))
	for i := range rows {
		if i < len(list) {
			rows[i] = list[i]
		}
		rows[i] += strings.Repeat(" ", max(0, left-ansi.StringWidth(rows[i]))) + m.theme.faint.render("│")
		if i < len(pane) {
			rows[i] += pane[i]
		}
	}
	return rows
}

// accountBody draws a in width cells and at most height rows, its cursor in
// view. One that is only selected in the list has no cursor.
func (m *model) accountBody(a *account, width, height int) []string {
	t, s := m.theme, m.summaryOf(a.alias)
	var state []span
	switch {
	case a.loaded:
	case a.err != nil:
		state = []span{{"not read · ", t.muted}, {keyOf(doRead), t.key}, {" to try again ", t.muted}}
	default:
		state = []span{{"Reading… ", t.muted}}
	}
	rows := []string{justify(width, style{}, []span{{" ", style{}}, {a.alias, t.strong}}, state)}
	if m.gap() {
		rows = append(rows, "")
	}

	labels := ansi.StringWidth("Open tabs")
	rowLabel := func(v Value) string {
		switch {
		case v.Name == "":
			return "Previous"
		case !v.Previous.IsZero():
			return " " + replacedOn(v.Previous, m.now())
		}
		return labelOf(v.Name)
	}
	values := a.rows()
	// The column holds the closed ones too, so that opening them moves nothing.
	for _, v := range slices.Concat(a.values, values) {
		labels = max(labels, ansi.StringWidth(displayText(rowLabel(v))))
	}
	labels = min(labels, max(9, width/3)) + 2

	var lines []string
	first, last := 0, 0 // of the selected value
	top, end := 0, 0    // of the shown value
	// add draws one value, wrapped, with its note and the key that acts on it at
	// the right.
	add := func(selected bool, label, value string, valueStyle style, note string, key actionID) {
		fill, marker := style{}, span{" ", style{}}
		if selected {
			fill, marker, first = t.selected, span{"▎", t.marker}, len(lines)
		}
		var right []span
		if note != "" {
			right = append(right, span{note, t.faint})
		}
		if width >= keysFrom && (note != "" || key != doNothing) {
			drawn := " "
			if key != doNothing {
				drawn = keyOf(key)
			}
			right = append(right, span{"  ", style{}}, span{drawn, t.key})
		}
		noted := spansWidth(right)
		room := width - 3 - labels - 1
		if noted > 0 {
			room -= noted + 2
		}
		room = max(1, room)
		// Cut anywhere, and keeping every space of a value.
		for i, part := range strings.Split(ansi.Hardwrap(displayText(value), room, true), "\n") {
			head := []span{{" ", style{}}, marker, {" ", style{}}}
			name, beside := label, right
			if i > 0 {
				head[1], name, beside = span{" ", style{}}, "", nil
			}
			line, used := clipSpans(head, width, fill)
			w := min(labels, max(0, width-used))
			line += fitSpans([]span{{name, t.muted}}, max(0, w-1), fill) + fill.render(strings.Repeat(" ", min(1, w)))
			used += w
			w = max(0, width-used)
			if beside != nil {
				w = max(0, w-noted-1)
			}
			line += fitSpans([]span{{part, valueStyle}}, w, fill)
			used += w
			if beside != nil {
				line += fitSpans(append(beside, span{" ", style{}}), max(0, width-used), fill)
			}
			lines = append(lines, line)
		}
		if selected {
			last = len(lines) - 1
		}
	}
	for i, v := range values {
		value, valueStyle, note := v.Value, t.text, ""
		switch {
		case v.Off:
			note = "off"
		case v.Command:
			note = "from a command"
		}
		if v.Secret {
			value, valueStyle = "••••••••", t.muted
			if v.Name == vault.FieldTOTP {
				value = "••••••"
			}
		}
		if v.Name == "" {
			value, valueStyle = "▸", t.muted
			if a.opened {
				value = "▾"
			}
		}
		sh := m.shown
		if sh.is(v) {
			value, valueStyle = sh.value, t.text
			if !sh.codeEnds.IsZero() {
				value, note = grouped(value), strconv.Itoa(secondsUntil(m.now(), sh.codeEnds))+"s"
			}
		}
		key := doNothing
		for id, field := range copies {
			if v.Name == field && v.Previous.IsZero() {
				key = id
			}
		}
		from := len(lines)
		add(i == a.cursor, rowLabel(v), value, valueStyle, note, key)
		if sh.is(v) {
			top, end = from, len(lines)
		}
	}
	blank := func() {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
	}
	blank()
	for i, site := range s.Origins {
		add(false, labelFor("Site", i, len(s.Origins)), strings.TrimPrefix(site, "https://"), t.muted, "", doNothing)
	}
	if s.Agents != "" {
		add(false, "Agents", s.Agents, t.text, "", doNothing)
	}
	var tabs []fill.Page
	if m.tabsErr == nil {
		tabs = m.tabsFor(s)
	}
	// Where a sign-in goes: to an open tab, or else to the page that it opens.
	if page := s.SavedPage(); len(tabs) == 0 && m.tabsSeen && page != "" {
		add(false, "Opens", strings.TrimPrefix(page, "https://"), t.muted, "", doSignIn)
	}
	for i, page := range tabs[:min(len(tabs), tabsInView)] {
		key, note := doNothing, ""
		if i == 0 {
			key = doSignIn
		}
		if more := len(tabs) - tabsInView; more > 0 && i == tabsInView-1 {
			note = "+" + strconv.Itoa(more)
		}
		// On one row, since a page chooses how long its address is.
		address := cutMiddle(displayText(strings.TrimPrefix(page.URL, "https://")), max(1, width-3-labels-1-5-len(note)))
		add(false, labelFor("Open tab", i, len(tabs)), address, t.muted, note, key)
	}
	if used := m.recentUses(a.alias, width); len(used) > 0 {
		blank()
		lines = append(lines, fitSpans([]span{{"   Recent", t.muted}}, width, style{}))
		lines = append(lines, used...)
	}
	blank()
	lines = append(lines, fitSpans([]span{{"   ", style{}}, {savedText(s), t.faint}}, width, style{}))

	room := max(1, height-len(rows))
	start := 0
	if len(lines) > room {
		if a.cursor == len(values)-1 {
			// The last value brings what is below the values into view.
			last = len(lines) - 1
		}
		// The selected value whole, or else its start.
		start = clamp(last-room+1, 0, first)
	}
	stop := min(len(lines), start+room)
	visible := slices.Clone(lines[start:stop])
	// A part of a value must not pass for all of it.
	if top < stop && end > start {
		cut := fitSpans([]span{{"   … cut off", t.warning}}, width, style{})
		if top < start {
			visible[0] = cut
		}
		if end > stop {
			visible[len(visible)-1] = cut
		}
	}
	return append(rows, visible...)
}

// labelFor is the label of the i-th of several things: on the first alone, and
// in the plural where there are more.
func labelFor(label string, i, of int) string {
	switch {
	case i > 0:
		return ""
	case of > 1:
		return label + "s"
	}
	return label
}

// recentUses are the last entries of the record of activity for an account. The
// client is cut first.
func (m *model) recentUses(alias string, width int) []string {
	t, now := m.theme, m.now()
	var uses []activity.Entry
	var widths [3]int // of the time, the client, and the operation
	results := 0
	for _, e := range m.log.entries {
		if e.Alias != alias {
			continue
		}
		uses = append(uses, e)
		for i, text := range []string{whenText(e.Time, now), clientText(e), e.Operation} {
			widths[i] = max(widths[i], ansi.StringWidth(displayText(text)))
		}
		results = max(results, ansi.StringWidth(displayText(e.Result)))
		if len(uses) == usesInView {
			break
		}
	}
	const gap = 2
	widths[1] = clamp(width-4-widths[0]-widths[2]-results-3*gap, min(widths[1], 6), widths[1])
	rows := make([]string, len(uses))
	for i, e := range uses {
		result := t.muted
		if e.Result != activity.OK {
			result = t.warning
		}
		row := "   "
		for j, part := range []span{{whenText(e.Time, now), t.muted}, {clientText(e), t.text}, {e.Operation, t.text}} {
			row += fitSpans([]span{part}, widths[j], style{}) + strings.Repeat(" ", gap)
		}
		left := width - ansi.StringWidth(row)
		if left < 1 {
			rows[i] = ansi.Truncate(row, width, "…")
			continue
		}
		rows[i] = row + fitSpans([]span{{e.Result, result}}, left, style{})
	}
	return rows
}
