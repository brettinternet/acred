package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/vault"
)

// activityLog is the record of activity, as the screen shows it.
type activityLog struct {
	entries []activity.Entry // newest first
	loaded  bool
	err     error
	cursor  int
	offset  int
	filter  lineInput
}

type activityMsg struct {
	entries []activity.Entry
	err     error
}

func (m *model) loadActivity() tea.Cmd {
	ctx, client := m.ctx, m.client
	return func() tea.Msg {
		entries, err := client.Activity(ctx)
		return activityMsg{entries, err}
	}
}

func (m *model) activityRead(msg activityMsg) {
	m.log.loaded, m.log.err = true, msg.err
	if msg.err != nil {
		m.failed = msg.err
		return
	}
	m.log.entries = msg.entries
	m.moveActivity(0)
}

func (m *model) openActivity() tea.Cmd {
	m.screen = activityScreen
	m.log = activityLog{}
	return m.loadActivity()
}

// visibleActivity is the entries that the filter keeps, by what their columns
// say.
func (m *model) visibleActivity() []activity.Entry {
	want := strings.ToLower(m.log.filter.text)
	if want == "" {
		return m.log.entries
	}
	var kept []activity.Entry
	for _, e := range m.log.entries {
		texts := append([]string{e.Client, e.ClientName, e.Operation, e.Alias, e.Origin, e.Frame, e.Result}, e.Fields...)
		if slices.ContainsFunc(texts, func(text string) bool {
			return strings.Contains(strings.ToLower(text), want)
		}) {
			kept = append(kept, e)
		}
	}
	return kept
}

func (m *model) moveActivity(delta int) {
	m.log.cursor = clamp(m.log.cursor+delta, 0, max(0, len(m.visibleActivity())-1))
}

func (m *model) activityKey(id actionID) tea.Cmd {
	if delta, ok := moves(id, m.listLayout().rows); ok {
		m.moveActivity(delta)
		return nil
	}
	switch id {
	case doFilter:
		m.filtering = true
	case doFix:
		if shown := m.visibleActivity(); len(shown) > 0 {
			return m.fixRefusal(shown[m.log.cursor])
		}
	}
	return nil
}

// fix is what enter opens on an entry: the account of a failure, its form with
// the site added where that is what it lacked, or the form of a new account for
// a site that an agent had none for. Nothing fixes an entry that was no failure.
func (m *model) fix(e activity.Entry) (account *vault.AccountSummary, site string) {
	// The list names what cannot be read, and Status says why.
	unread := func(u vault.Unreadable) bool { return !u.Token && u.Name == e.Alias }
	if e.Result == activity.OK || e.Alias != "" && slices.ContainsFunc(m.unreadable, unread) {
		return nil, ""
	}
	if i := slices.IndexFunc(m.accounts, func(a vault.AccountSummary) bool { return a.Alias == e.Alias }); i >= 0 {
		a := m.accounts[i]
		if e.NeedsSite() && e.Origin != "" && !a.Fit(e.Origin, false).Allowed() {
			return &a, e.Origin
		}
		return &a, ""
	}
	// One that the list shows for the site might be the one.
	listed := func(a vault.AccountSummary) bool { return a.Fit(e.Origin, false).Allowed() }
	if e.NeedsAccount() && !slices.ContainsFunc(m.accounts, listed) {
		return nil, e.Origin
	}
	return nil, ""
}

func (m *model) fixRefusal(e activity.Entry) tea.Cmd {
	account, site := m.fix(e)
	switch {
	case account != nil && site == "":
		return m.openAccount(*account)
	case site != "":
		cmd := m.openForm(account)
		m.form.site = site
		return cmd
	}
	return nil
}

var activityColumns = []column{
	{title: "TIME", max: 6},
	{title: "CLIENT", min: 6, max: 20, rank: 2},
	{title: "ACTION", min: 6, max: 7, rank: 3},
	{title: "NAME", min: 6, max: 24, rank: 1, stays: true},
	{title: "SITE", min: 8, max: 40, soft: 24, rank: 2, stays: true},
	{title: "FIELDS", min: 8, max: 24, rank: 4},
	{title: "RESULT", max: 19},
}

// narrowActivityColumns are those where the four that stay longest do not fit:
// TIME and SITE are left out whole, and not each cut to a letter or two.
var narrowActivityColumns = func() []column {
	columns := slices.Clone(activityColumns)
	columns[0].min, columns[0].rank = 6, 2
	columns[4].stays = false
	return columns
}()

// Below this, TIME, NAME, SITE, and RESULT do not fit at their least.
const narrowActivity = 49

func clientText(e activity.Entry) string {
	if e.ClientName != "" {
		return e.ClientName
	}
	return e.Client
}

// whenText is the time of day of today's entries, and else the day.
func whenText(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	if at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	return at.Format("Jan 2")
}

func accountsText(e activity.Entry) string {
	switch {
	case e.Accounts == 1:
		return "1 account"
	case e.Accounts > 1:
		return fmt.Sprintf("%d accounts", e.Accounts)
	}
	return e.Alias
}

func (m *model) activityBody() []string {
	t := m.theme
	layout := m.listLayout()
	shown := m.visibleActivity()

	title := []span{{" ", style{}}, {"activity", t.strong}}
	switch {
	case m.log.filter.text != "":
		title = append(title, span{fmt.Sprintf("  %d/%d  /%s", len(shown), len(m.log.entries), m.log.filter.text), t.muted})
	case m.log.loaded:
		title = append(title, span{fmt.Sprintf("  %d", len(shown)), t.muted})
	}
	rows := []string{fitSpans(title, m.width, style{})}
	if layout.gap {
		rows = append(rows, "")
	}
	switch {
	case !m.log.loaded:
		return append(rows, m.emptyRow(span{"Reading activity…", t.muted}))
	case len(m.log.entries) == 0 && m.log.err != nil:
		return append(rows, m.emptyRow(span{"Activity not read · ", t.muted}, span{keyOf(doRead), t.key}, span{" to try again", t.muted}))
	case len(m.log.entries) == 0:
		return append(rows, m.emptyRow(span{"No activity", t.muted}))
	case len(shown) == 0:
		return append(rows, m.emptyRow(span{"No entry matches", t.muted}))
	}

	now := m.now()
	cells := make([][][]span, len(shown))
	for i, e := range shown {
		result := t.muted
		if e.Result != activity.OK {
			result = t.warning
		}
		cells[i] = [][]span{
			{{whenText(e.Time, now), t.muted}},
			{{clientText(e), t.text}},
			{{e.Operation, t.text}},
			{{accountsText(e), t.text}},
			{{strings.ReplaceAll(e.Site(), "https://", ""), t.muted}},
			{{strings.Join(e.Fields, " "), t.muted}},
			{{e.Result, result}},
		}
	}
	columns := activityColumns
	if m.width < narrowActivity {
		columns = narrowActivityColumns
	}
	tb := newTable(columns, cells, m.width)
	rows = append(rows, tb.header(t, m.width))
	for i := m.log.offset; i < min(len(cells), m.log.offset+layout.rows); i++ {
		if i == m.log.cursor {
			rows = append(rows, tb.row(cells[i], t.selected, span{"▎", t.marker}, m.width))
		} else {
			rows = append(rows, tb.row(cells[i], style{}, span{" ", style{}}, m.width))
		}
	}
	if !layout.detail {
		return rows
	}
	for range layout.rows - min(layout.rows, len(cells)-m.log.offset) {
		rows = append(rows, "")
	}
	// The selected entry whole, as its columns are cut in a narrow window.
	e := shown[m.log.cursor]
	who := []string{e.Client, e.ClientName, e.Operation, accountsText(e), e.Site()}
	what := []string{strings.Join(e.Fields, " "), e.Result, e.Time.Local().Format("Jan 2 15:04")}
	line := func(parts []string, s style) string {
		parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })
		return fitSpans([]span{{" ", style{}}, {strings.Join(parts, " · "), s}}, m.width, style{})
	}
	return append(rows, "", line(who, t.muted), line(what, t.faint))
}

// currentFilter is that of the screen the person is on.
func (m *model) currentFilter() lineInput {
	if m.screen == activityScreen {
		return m.log.filter
	}
	return m.filter
}
