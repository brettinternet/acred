package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

const spinnerInterval = 100 * time.Millisecond

// panelMargin is the cells left of what a panel row says.
const panelMargin = 3

var spinnerFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type (
	fillMsg struct {
		result fill.Result
		err    error
	}
	spinnerMsg struct{}
)

// filling is the fill that runs. There is at most one.
type filling struct {
	options   fill.Options
	started   time.Time
	cancel    context.CancelFunc
	cancelled bool
	// at is where the fill has come to, which it says from its own goroutine.
	at atomic.Pointer[progress]
}

// progress is the stage of a fill that opens a page.
type progress struct {
	stage fill.Stage
	host  string
}

// cancelledText says what a cancelled fill leaves behind.
func (f *filling) cancelledText() string {
	switch at := f.at.Load(); {
	case at == nil:
		return "Cancelled"
	case at.stage == fill.StageStarting:
		return "Cancelled · browser still opening"
	}
	return "Cancelled · the tab stays open"
}

// spin keeps the spinner turning, with one timer for all that runs.
func (m *model) spin() tea.Cmd {
	if m.spinning {
		return nil
	}
	m.spinning = true
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg { return spinnerMsg{} })
}

// fillKey signs in with a, or offers the options of a fill. One fill runs at a
// time.
func (m *model) fillKey(id actionID, a vault.AccountSummary) tea.Cmd {
	if m.filling != nil {
		return nil
	}
	if id == doFillOptions {
		m.openOptions(a)
		return nil
	}
	return m.startFill(fill.Options{Alias: a.Alias, Open: true})
}

// startFill runs one fill. acred waits for it to end, since a cancelled fill
// still clears the page.
func (m *model) startFill(options fill.Options) tea.Cmd {
	if m.filling != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	running := &filling{options: options, started: time.Now(), cancel: cancel}
	m.filling = running
	ctx = fill.WithStage(ctx, func(stage fill.Stage, host string) { running.at.Store(&progress{stage, host}) })
	client := m.client
	run := m.awaited(func() tea.Msg {
		// Cancelled or quit before it began, so there is nothing to clear.
		if ctx.Err() != nil {
			return fillMsg{err: ctx.Err()}
		}
		result, err := client.Fill(ctx, options)
		return fillMsg{result, err}
	})
	return tea.Batch(run, m.spin())
}

// awaitRunning returns once no fill runs and no value is being revealed. The
// model's context must be cancelled first, so that none starts after.
func (m *model) awaitRunning() {
	m.running.Lock()
	defer m.running.Unlock()
}

// filled shows how the fill ended, and offers the tabs if it could not choose.
func (m *model) filled(msg fillMsg) tea.Cmd {
	ran := m.filling
	if ran == nil {
		return nil
	}
	ran.cancel()
	m.filling, m.message = nil, ""
	// Why a sign-in ended, and what to do, is read whole.
	m.whole = true
	switch {
	case msg.err == nil:
		m.done, m.failed = summary(ran.options, msg.result), nil
	case ran.cancelled:
		m.message = ran.cancelledText()
	default:
		// The menu of tabs is on the list or the open account, and a form, file, or
		// backup is not left for it. Nor does it come up at another account or over
		// the list of actions, whose enter it would take for a fill of this one.
		on, at := listScreen, m.alias
		if m.screen == accountScreen {
			on, at = accountScreen, m.account.alias
		}
		if tabs := candidates(msg.err); len(tabs) > 0 && at == ran.options.Alias &&
			m.actions == nil && m.form == nil && m.fileView == nil && m.backup == nil {
			m.screen, m.filtering = on, false
			m.panel = &panel{options: ran.options, tabs: tabs}
		} else {
			m.failed = msg.err
		}
	}
	return tea.Batch(m.reloadTabs(), m.loadActivity())
}

// summary says what a fill did, in the words of acred fill.
func summary(options fill.Options, result fill.Result) string {
	if result.NoForm != "" {
		return "Opened " + result.NoForm + " · no sign-in form there"
	}
	text := "Filled " + strings.Join(result.Filled, ", ")
	if result.Submitted {
		text += " · submitted"
	} else {
		text += " · not submitted"
		if wantsSubmit(options) && result.Ending() == "" {
			text += " · submit it in the browser"
		}
	}
	if result.Steps > 1 {
		text += fmt.Sprintf(" · %d pages", result.Steps)
	}
	if ending := result.Ending(); ending != "" {
		text += " · " + ending
	}
	return text
}

// wantsSubmit is the rule of acred fill: a sign-in submits and a fill of chosen
// fields does not, unless told otherwise.
func wantsSubmit(options fill.Options) bool {
	if options.Submit != nil {
		return *options.Submit
	}
	return len(options.Only) == 0
}

// candidates is the tabs of an ambiguous_tab refusal.
func candidates(err error) []fill.Page {
	e, ok := errors.AsType[*acrederr.Error](err)
	if !ok || e.Code != acrederr.AmbiguousTab {
		return nil
	}
	tabs, _ := e.Details["candidates"].([]fill.Page)
	return tabs
}

// panel is drawn at the bottom of the list or of the open account: the menu of tabs of a fill that
// could not choose one, or else the options of a fill.
type panel struct {
	options fill.Options
	cursor  int
	tabs    []fill.Page // the menu's tabs, or those the options offer
	form    bool
	fields  []string // the fields the options offer
	chosen  []string
	tab     int // of tabs in the options, counted from 1; 0 leaves it to the fill
}

// The rows of the options below the fields.
const (
	submitRow = iota
	tabRow
	optionRows
)

func (p *panel) rows() int {
	if p.form {
		return len(p.fields) + optionRows
	}
	return len(p.tabs)
}

// openOptions offers the fields of a that an input takes, new-password, whether
// to submit, and the tab.
func (m *model) openOptions(a vault.AccountSummary) {
	var fields []string
	for _, name := range a.Fields {
		if name == vault.FieldPasskey {
			continue
		}
		fields = append(fields, name)
		if name == vault.FieldPassword {
			fields = append(fields, fill.FieldNewPassword)
		}
	}
	m.panel = &panel{options: fill.Options{Alias: a.Alias}, form: true, fields: fields, tabs: m.tabsFor(a)}
}

// toggle chooses or drops a field. password and new-password are one stored
// value, so choosing one drops the other.
func (p *panel) toggle(name string) {
	if i := slices.Index(p.chosen, name); i >= 0 {
		p.chosen = slices.Delete(p.chosen, i, i+1)
		return
	}
	other := map[string]string{vault.FieldPassword: fill.FieldNewPassword, fill.FieldNewPassword: vault.FieldPassword}[name]
	p.chosen = append(slices.DeleteFunc(p.chosen, func(c string) bool { return c == other }), name)
}

// request is the fill that the panel asks for.
func (p *panel) request() (fill.Options, error) {
	options := p.options
	if !p.form {
		options.TargetID = p.tabs[p.cursor].ID
		return options, nil
	}
	var err error
	if len(p.chosen) > 0 {
		options.Only, err = fill.ParseOnly(p.chosen)
	}
	if p.tab > 0 {
		options.TargetID = p.tabs[p.tab-1].ID
	}
	return options, err
}

func (m *model) panelKey(id actionID) tea.Cmd {
	p := m.panel
	if delta, ok := moves(id, p.rows()); ok {
		p.cursor = clamp(p.cursor+delta, 0, p.rows()-1)
		return nil
	}
	switch id {
	case doBack:
		m.panel = nil
	case doFill:
		options, err := p.request()
		m.panel = nil
		if err != nil {
			m.failed = err
			return nil
		}
		return m.startFill(options)
	case doToggle, doNextTab, doPreviousTab:
		p.change(id)
	}
	return nil
}

// change sets the option under the cursor. Only the tab has more than two
// values, so only it takes a direction.
func (p *panel) change(id actionID) {
	if !p.form {
		return
	}
	switch row := p.cursor - len(p.fields); {
	case row == tabRow:
		step := 1
		if id == doPreviousTab {
			step = -1
		}
		p.tab = (p.tab + step + len(p.tabs) + 1) % (len(p.tabs) + 1)
	case id != doToggle:
	case row == submitRow:
		options := p.options
		options.Only = p.chosen
		submit := !wantsSubmit(options)
		p.options.Submit = &submit
	default:
		p.toggle(p.fields[p.cursor])
	}
}

// tabAddress is the address of tab i in width cells, cut in the middle. If
// another tab would then read the same, it is shown from near where they differ.
func (m *model) tabAddress(i, width int) string {
	if width < 1 {
		return ""
	}
	address := displayText(m.panel.tabs[i].URL)
	cut, differs := cutMiddle(address, width), 0
	for _, tab := range m.panel.tabs {
		if other := displayText(tab.URL); other != address && cutMiddle(other, width) == cut {
			same := 0
			for same < min(len(address), len(other)) && address[same] == other[same] {
				same++
			}
			differs = max(differs, same)
		}
	}
	if differs == 0 {
		return cut
	}
	return cutMiddle(ansi.Truncate(address, width/3, "")+"…"+address[differs-width/8:], width)
}

// panelRow is what one row of the panel says.
func (m *model) panelRow(i int) []span {
	t, p := m.theme, m.panel
	if !p.form {
		return []span{{m.tabAddress(i, m.width-panelMargin), t.text}}
	}
	switch i - len(p.fields) {
	case submitRow:
		options := p.options
		options.Only = p.chosen
		value := "no"
		if wantsSubmit(options) {
			value = "yes"
		}
		return []span{{"submit  ", t.muted}, {value, t.text}}
	case tabRow:
		const label = "tab     "
		value := "the one that fits"
		if p.tab > 0 {
			value = m.tabAddress(p.tab-1, m.width-panelMargin-len(label))
		}
		return []span{{label, t.muted}, {value, t.text}}
	}
	mark := span{"[ ] ", t.faint}
	if slices.Contains(p.chosen, p.fields[i]) {
		mark = span{"[x] ", t.accent}
	}
	return []span{mark, {p.fields[i], t.text}}
}

// panelLines is the panel in at most height rows, its cursor in view.
func (m *model) panelLines(height int) []string {
	t, p := m.theme, m.panel
	title := "which tab?"
	if p.form {
		title = "fill"
	}
	var lines []string
	if height > 1 {
		lines = []string{fitSpans([]span{{" ", style{}}, {p.options.Alias, t.strong}, {"  " + title, t.muted}}, m.width, style{})}
		height--
	}
	visible := min(height, p.rows())
	start := clamp(p.cursor-visible/2, 0, p.rows()-visible)
	for i := start; i < start+visible; i++ {
		rowStyle, marker := style{}, span{" ", style{}}
		if i == p.cursor {
			rowStyle, marker = t.selected, span{"▎", t.marker}
		}
		spans := append([]span{{" ", style{}}, marker, {" ", style{}}}, m.panelRow(i)...)
		lines = append(lines, fitSpans(spans, m.width, rowStyle))
	}
	return lines
}

// overPanel draws the panel over the bottom of body, which has height rows.
func (m *model) overPanel(body []string, height int) []string {
	lines := m.panelLines(height)
	if len(lines) < height {
		lines = append([]string{""}, lines...)
	}
	for len(body) < height {
		body = append(body, "")
	}
	return append(body[:height-len(lines)], lines...)
}

// fillingSpans is the status of the running fill: what it waits for, and the
// time that has passed.
func (m *model) fillingSpans() []span {
	t, f := m.theme, m.filling
	// name is cut where the line is too narrow, and what is said after it stays.
	what, name := "Filling ", f.options.Alias
	if at := f.at.Load(); at != nil {
		switch at.stage {
		case fill.StageStarting:
			what, name = "Starting the browser", ""
		case fill.StageOpening:
			what, name = "Opening ", at.host
		case fill.StageLooking:
			what, name = "Looking for a form", ""
		}
	}
	if f.cancelled {
		what, name = "Cancelling ", f.options.Alias
	}
	mark := span{" " + spinnerFrames[m.frame%len(spinnerFrames)] + " ", t.accent}
	after := []span{{fmt.Sprintf(" · %ds", int(time.Since(f.started).Seconds())), t.text}}
	if !f.cancelled && m.escCancels() {
		after = append(after, span{"  ", style{}}, span{keyOf(doBack), t.key}, span{" cancel", t.muted})
	}
	room := m.width - 1 - spansWidth(after) - spansWidth([]span{mark, {what, t.text}})
	return append([]span{mark, {what + ansi.Truncate(name, max(1, room), "…"), t.text}}, after...)
}
