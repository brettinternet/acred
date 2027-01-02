package tui

// The list of actions, which is drawn over a screen, searched by typing, and runs
// what is chosen.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/vault"
)

// actionList is the open list of actions. What it was opened on is kept, so that
// a screen that changes under it does not get an action meant for another.
type actionList struct {
	at     place
	name   string // of what was selected
	input  lineInput
	cursor int
}

// actionRow is one action as it is listed.
type actionRow struct {
	id      actionID
	where   string // it works, if not here
	why     string // it cannot run, if that is not where
	blocked bool
}

// openActions lists the actions of the screen, and the keys of the others.
func (m *model) openActions() {
	// While a password is put back, which may ask, what is typed could answer.
	if m.account != nil && m.account.using {
		return
	}
	m.chosen = m.chosen || m.screen == listScreen && len(m.accounts) > 0
	m.actions = &actionList{at: m.placeBelow(), name: m.selectedName()}
}

// selectedName is the account that the actions are for, if any.
func (m *model) selectedName() string {
	switch {
	case m.screen == accountScreen:
		return m.account.alias
	case m.screen == listScreen:
		if shown := m.visible(); len(shown) > 0 {
			return shown[m.cursor].Alias
		}
	case m.screen == fileScreen && m.fileView.phase == fileList:
		if i := m.fileView.selected(); i >= 0 {
			return m.fileView.list.entries[i].Name
		}
	case m.screen == activityScreen:
		if shown := m.visibleActivity(); len(shown) > 0 {
			return shown[m.log.cursor].Alias
		}
	}
	return ""
}

// actionRows are the actions that the typed words keep: those of what is
// selected, the others of the screen, and then those of other screens. The one
// whose key was typed comes first.
func (m *model) actionRows() []actionRow {
	at, typed := m.actions.at, strings.TrimSpace(m.actions.input.text)
	words := strings.Fields(strings.ToLower(typed))
	joined := strings.ReplaceAll(typed, " ", "")
	var groups [4][]actionRow
	for i, a := range catalog {
		if a.name == "" {
			continue
		}
		row := actionRow{id: actionID(i)}
		here := a.on&at != 0
		// What an account has on one line is an action of it on the others too.
		ofAccount := a.item && a.on&inAccount != 0 && at&inAccount != 0
		opens := a.opens && at == onList
		if !here && !ofAccount {
			row.where = a.where()
		}
		if here || ofAccount || opens {
			row.why = m.cannot(row.id)
		}
		row.blocked = row.why != "" || row.where != "" && !opens

		keys := a.bindings()
		text := strings.ToLower(strings.Join([]string{a.name, a.words, row.where, strings.Join(keys, " "),
			strings.ReplaceAll(strings.Join(keys, "\x00"), " ", "")}, " "))
		if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			continue
		}
		group := 2
		switch {
		case joined != "" && slices.ContainsFunc(keys, func(key string) bool {
			return strings.ReplaceAll(key, " ", "") == joined
		}):
			group = 0
		case row.where != "" && !opens:
			group = 3
		case a.item:
			group = 1
		}
		groups[group] = append(groups[group], row)
	}
	return slices.Concat(groups[:]...)
}

// cannot says why an action of this screen does not run now, or nothing.
func (m *model) cannot(id actionID) string {
	l := m.actions
	if m.placeBelow() != l.at || l.name != "" && m.selectedName() != l.name {
		return "changed"
	}
	if l.at == onMade {
		// What leaves the passphrase takes its own key.
		switch id {
		case doBack, doQuitNow, doWritten:
			return "press " + keyOf(id)
		}
		return ""
	}
	if catalog[id].item && l.at&(onList|inAccount) != 0 && m.selectedName() == "" {
		return "no account"
	}
	switch id {
	case doAccounts, doActivity, doStatus:
		if tabScreens[id] == m.screen {
			return "in view"
		}
	case doCopyUsername:
		return m.lacks(vault.FieldUsername, "no username")
	case doCopyPassword, doShowPassword:
		return m.lacks(vault.FieldPassword, "no password")
	case doCopyCode, doShowCode:
		return m.lacks(vault.FieldTOTP, "no TOTP")
	case doCopy, doShow:
		v, ok := m.account.selected()
		if !ok || v.Name == "" {
			return "no value"
		}
		return m.lacks(v.Name, "no value")
	case doPrevious:
		if m.account.previousLine() < 0 {
			return "none"
		}
	case doUseAgain:
		if v, ok := m.account.selected(); !ok || !m.account.usable(v) {
			return "none selected"
		}
	case doSignIn, doFillOptions:
		if m.filling != nil {
			return "filling"
		}
	case doEdit, doRemove:
		if m.summaryOf(m.selectedName()).SavedAt.IsZero() {
			return "not read"
		}
	case doFix:
		if shown := m.visibleActivity(); len(shown) > 0 {
			if account, site := m.fix(shown[m.log.cursor]); account != nil || site != "" {
				return ""
			}
		}
		return "nothing to fix"
	case doTake, doDetail:
		f := m.fileView
		i := f.selected()
		if i < 0 {
			return "no account"
		}
		if e := f.list.entries[i]; id == doTake && !e.takeable() {
			return stateWords[e.State]
		}
	case doWrite:
		if added, changed := m.fileView.list.count(); added+changed == 0 {
			return "none taken"
		}
	case doAgents:
		if m.fileView.list.agents == "" {
			return "as backed up"
		}
	}
	return ""
}

// lacks is why where the selected account has no such value, and says that one
// that is waited for comes first.
func (m *model) lacks(field, why string) string {
	has := slices.Contains(m.summaryOf(m.selectedName()).Fields, field)
	if m.screen == accountScreen {
		has = has || slices.ContainsFunc(m.account.values, func(v Value) bool { return v.Name == field })
	}
	switch {
	case !has:
		return why
	case m.revealing != nil:
		return "cancelling"
	}
	return ""
}

// actionsKey is a key of the list of actions.
func (m *model) actionsKey(id actionID, key, text string) tea.Cmd {
	l := m.actions
	rows := m.actionRows()
	if delta, ok := moves(id, 10); ok {
		l.cursor = clamp(l.cursor+delta, 0, max(0, len(rows)-1))
		return nil
	}
	switch id {
	case doBack:
		m.actions = nil
	case doRunAction:
		if l.cursor >= len(rows) || rows[l.cursor].blocked {
			return nil
		}
		m.actions = nil
		chosen := rows[l.cursor].id
		// From the accounts, in the account.
		if l.at == onList && catalog[chosen].on&onList == 0 && catalog[chosen].opens {
			return tea.Batch(m.openAccount(m.visible()[m.cursor]), m.run(chosen, "", ""))
		}
		return m.run(chosen, "", "")
	case doNothing:
		if _, changed := l.input.edit(key, text); changed {
			l.cursor = 0
		}
	}
	return nil
}

const (
	actionsWidth = 56
	// The least that is left of the name of an action that does not run beside
	// where it does.
	actionNameWidth = 8
)

// actionsBox is the list of actions in at most height rows, its cursor in view.
func (m *model) actionsBox(width, height int) []string {
	t, l := m.theme, m.actions
	bordered := height >= 4 && width >= 12
	inner := width
	if bordered {
		inner, height = width-2, height-2
	}
	lines := []string{fitSpans([]span{{" › ", t.accent}, {truncateLeft(l.input.view(cursorMark), max(1, inner-4)), t.text}}, inner, style{})}
	height--
	if height >= 6 {
		lines = append(lines, fitSpans(nil, inner, style{}))
		height--
	}
	rows := m.actionRows()
	if len(rows) == 0 && height > 0 {
		lines = append(lines, fitSpans([]span{{"   No action matches", t.muted}}, inner, style{}))
	}
	visible := max(0, min(height, len(rows)))
	start := clamp(l.cursor-visible/2, 0, len(rows)-visible)
	for i := start; i < start+visible; i++ {
		lines = append(lines, m.actionLine(rows[i], i == l.cursor, inner))
	}
	if !bordered {
		return lines
	}
	title := m.selectedName()
	if l.name != "" {
		title = l.name
	}
	if title == "" {
		title = "actions"
	}
	title = ansi.Truncate(displayText(title), inner-3, "…")
	edge := func(text string) string { return t.faint.render(text) }
	box := []string{edge("╭ ") + t.strong.render(title) + edge(" "+strings.Repeat("─", max(0, inner-2-ansi.StringWidth(title)))+"╮")}
	for _, line := range lines {
		box = append(box, edge("│")+line+edge("│"))
	}
	return append(box, edge("╰"+strings.Repeat("─", inner)+"╯"))
}

func (m *model) actionLine(row actionRow, selected bool, width int) string {
	t := m.theme
	fill, marker, name := style{}, span{" ", style{}}, t.text
	if selected {
		fill, marker = t.selected, span{"▎", t.marker}
	}
	if row.blocked {
		name = t.faint
	}
	right := []span{{keyOf(row.id), t.key}}
	switch {
	case row.why != "":
		right = []span{{row.why, t.muted}}
	case row.where != "":
		right = []span{{row.where + " ", t.faint}, {keyOf(row.id), t.muted}}
		least := actionNameWidth
		if !row.blocked {
			least = len(catalog[row.id].name)
		}
		if 3+least+1+spansWidth(right)+1 > width {
			right = right[1:]
		}
	}
	room := max(1, width-3-spansWidth(right)-2)
	head := fitSpans([]span{{" ", style{}}, marker, {" ", style{}}, {catalog[row.id].name, name}}, min(width, 3+room), fill)
	return head + fitSpans(append([]span{{" ", style{}}}, right...), width-min(width, 3+room), fill)
}

// overActions draws the list of actions over body, which has height rows.
func (m *model) overActions(body []string, height int) []string {
	for len(body) < height {
		body = append(body, "")
	}
	body = body[:height]
	width := min(m.width, actionsWidth)
	left := (m.width - width) / 2
	for i, line := range m.actionsBox(width, height) {
		if i >= height {
			break
		}
		before, end := ansi.Truncate(body[i], left, ""), left+width
		rest := max(0, ansi.StringWidth(body[i])-end)
		after := ansi.TruncateLeft(body[i], end, "")
		// A wide character that is cut leaves a cell.
		if ansi.StringWidth(after) > rest {
			after = ansi.TruncateLeft(body[i], end+1, "")
		}
		pad := strings.Repeat(" ", max(0, left-ansi.StringWidth(before)))
		gap := strings.Repeat(" ", max(0, rest-ansi.StringWidth(after)))
		body[i] = before + pad + line + gap + after
	}
	return body
}
