package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/clipboard"
	"github.com/brettinternet/acred/internal/vault"
)

// Value is one value of an account, without what is secret.
type Value struct {
	Name    string
	Value   string // the username, or a further field that is not secret
	Secret  bool   // a password, TOTP code, or secret field
	Command bool   // a command prints it
	Asks    bool   // showing or copying it asks the person first
	Off     bool   // it cannot be had; Reveal says why
	// Previous, if set, is when this previous password was replaced.
	Previous time.Time
}

// Revealed is one value, as a fill would enter it.
type Revealed struct {
	Value  string
	Secret bool      // it is cleared from the clipboard again
	Until  time.Time // when a TOTP code ends, else zero
}

const (
	shownFor     = 45 * time.Second // a shown value hides after this
	clearedAfter = 45 * time.Second // a copied secret is cleared after this
)

// account is the one that is open.
type account struct {
	alias   string
	from    screen    // that it was opened from
	savedAt time.Time // of the account that values is of
	values  []Value
	loaded  bool
	err     error // why values were not read
	cursor  int
	read    int // of values; an earlier one is out of date
	cancel  context.CancelFunc
	opened  bool // the previous passwords are in view
	using   bool // one of them is being made the password
	// seek is the value that the cursor goes to once they are read.
	seek string
	// declined says that the person answered no to that.
	declined bool
}

// rows are what the account draws: its values, with the previous passwords
// under one line, which has no name and opens them.
func (a *account) rows() []Value {
	var rows []Value
	headed := false
	for _, v := range a.values {
		if !v.Previous.IsZero() {
			if !headed {
				rows, headed = append(rows, Value{}), true
			}
			if !a.opened {
				continue
			}
		}
		rows = append(rows, v)
	}
	return rows
}

// selected is the row under the cursor.
func (a *account) selected() (Value, bool) {
	rows := a.rows()
	if a.cursor >= len(rows) {
		return Value{}, false
	}
	return rows[a.cursor], true
}

// revealing is the value that is being shown or copied. There is at most one.
type revealing struct {
	alias, field string
	previous     time.Time
	show         bool
	started      time.Time
	cancel       context.CancelFunc
	cancelled    bool
}

// shown is the value that is drawn. Nothing else of the model holds it.
type shown struct {
	field, value string
	previous     time.Time // of a previous password
	until        time.Time // when it hides
	codeEnds     time.Time // of a TOTP code
}

// copied is the secret on the clipboard. It holds no value.
type copied struct {
	text     string
	until    time.Time // when it is cleared
	id       int
	terminal bool // the program clears it, with OSC 52
}

type (
	viewMsg struct {
		read   int
		values []Value
		err    error
	}
	revealedMsg struct {
		revealed Revealed // the value, only if it is to be shown or sent
		copy     clipboard.Copy
		err      error
	}
	clearedMsg struct {
		id   int
		send bool
	}
	secondMsg struct{}
	usedMsg   struct {
		account *account
		err     error
	}
)

// awaited runs f off the update loop. acred does not end while it runs.
func (m *model) awaited(f func() tea.Msg) tea.Cmd {
	return func() tea.Msg {
		m.running.RLock()
		defer m.running.RUnlock()
		return f()
	}
}

// openAccount shows the account of a.
func (m *model) openAccount(a vault.AccountSummary) tea.Cmd {
	from := m.screen
	m.screen, m.scroll = accountScreen, 0
	m.dropAccount()
	m.account = &account{alias: a.Alias, from: from, savedAt: a.SavedAt}
	return m.loadAccount()
}

// dropAccount forgets the open account.
func (m *model) dropAccount() {
	if m.account != nil && m.account.cancel != nil {
		m.account.cancel()
	}
	m.account, m.shown = nil, nil
}

// loadAccount reads what the open account holds.
func (m *model) loadAccount() tea.Cmd {
	a := m.account
	if a.cancel != nil {
		a.cancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.reads++
	a.read, a.cancel, a.err = m.reads, cancel, nil
	read, alias, client := a.read, a.alias, m.client
	return func() tea.Msg {
		values, _, err := client.View(ctx, alias)
		return viewMsg{read, values, err}
	}
}

func (m *model) viewed(msg viewMsg) {
	a := m.account
	if a == nil || msg.read != a.read {
		return
	}
	a.cancel()
	a.err = msg.err
	if msg.err != nil {
		m.failed = msg.err
		return
	}
	a.values, a.loaded = msg.values, true
	a.cursor = clamp(a.cursor, 0, max(0, len(a.rows())-1))
	if a.seek != "" {
		a.goTo(a.seek)
		a.seek = ""
	}
}

// goTo puts the cursor on a value that is not a previous one, now or once it is
// read.
func (a *account) goTo(field string) {
	if !a.loaded {
		a.seek = field
		return
	}
	i := slices.IndexFunc(a.rows(), func(v Value) bool { return v.Name == field && v.Previous.IsZero() })
	if i >= 0 {
		a.cursor = i
	}
}

// previousLine is the row that opens the previous passwords, or -1.
func (a *account) previousLine() int {
	return slices.IndexFunc(a.rows(), func(v Value) bool { return v.Name == "" })
}

// accountsRead keeps the open account in step with the store.
func (m *model) accountsRead() tea.Cmd {
	a := m.account
	if a == nil {
		return nil
	}
	i := slices.IndexFunc(m.accounts, func(s vault.AccountSummary) bool { return s.Alias == a.alias })
	if i < 0 {
		m.dropAccount()
		if m.screen == accountScreen {
			m.screen = listScreen
		}
		return nil
	}
	if m.accounts[i].SavedAt.Equal(a.savedAt) && a.err == nil {
		return nil
	}
	a.savedAt, m.shown = m.accounts[i].SavedAt, nil
	return m.loadAccount()
}

// summaryOf is the listing of the open account.
func (m *model) summaryOf(alias string) vault.AccountSummary {
	i := slices.IndexFunc(m.accounts, func(s vault.AccountSummary) bool { return s.Alias == alias })
	if i < 0 {
		return vault.AccountSummary{Alias: alias}
	}
	return m.accounts[i]
}

func (m *model) accountKey(id actionID) tea.Cmd {
	a := m.account
	// While a password is put back, which may ask, nothing else starts.
	if a.using {
		return nil
	}
	if delta, ok := moves(id, m.pageRows()); ok {
		a.cursor = clamp(a.cursor+delta, 0, max(0, len(a.rows())-1))
		return nil
	}
	switch id {
	case doEdit, doRemove:
		// Not one that the store has not been read to have.
		s := m.summaryOf(a.alias)
		if s.SavedAt.IsZero() {
			return nil
		}
		if id == doEdit {
			return m.openForm(&s)
		}
		m.askRemove(s)
		return nil
	case doSignIn, doFillOptions:
		return m.fillKey(id, m.summaryOf(a.alias))
	case doCopyUsername:
		return m.reveal(vault.FieldUsername, time.Time{}, false)
	case doCopyPassword:
		return m.reveal(vault.FieldPassword, time.Time{}, false)
	case doCopyCode:
		return m.reveal(vault.FieldTOTP, time.Time{}, false)
	case doShowPassword:
		a.goTo(vault.FieldPassword)
		return m.reveal(vault.FieldPassword, time.Time{}, true)
	case doShowCode:
		a.goTo(vault.FieldTOTP)
		return m.reveal(vault.FieldTOTP, time.Time{}, true)
	case doPrevious:
		if i := a.previousLine(); i >= 0 {
			a.cursor, a.opened = i, !a.opened
			if !a.opened && m.shown != nil && !m.shown.previous.IsZero() {
				m.shown = nil
			}
		}
		return nil
	}
	v, ok := a.selected()
	if !ok || v.Name == "" {
		return nil
	}
	switch id {
	case doCopy:
		return m.reveal(v.Name, v.Previous, false)
	case doShow:
		if m.shown.is(v) {
			m.shown = nil
			return nil
		}
		return m.reveal(v.Name, v.Previous, true)
	case doUseAgain:
		if a.usable(v) {
			return m.useAgain(v.Previous)
		}
	}
	return nil
}

// usable reports that v is a previous password that can be used again: not where
// a command prints the password, which that would drop.
func (a *account) usable(v Value) bool {
	return !v.Previous.IsZero() && !slices.ContainsFunc(a.values, func(v Value) bool {
		return v.Name == vault.FieldPassword && v.Command
	})
}

// is reports that the value shown is that of v.
func (s *shown) is(v Value) bool {
	return s != nil && s.field == v.Name && s.previous.Equal(v.Previous)
}

// useAgain makes the previous password replaced at that time the password of
// the open account.
func (m *model) useAgain(replaced time.Time) tea.Cmd {
	a := m.account
	a.using, a.declined, m.shown = true, false, nil
	client, ctx, alias, savedAt := m.client, m.ctx, a.alias, a.savedAt
	live := func() bool { return m.account == a && a.using }
	return m.asking(live, func() { a.declined = true }, func(ask Ask) tea.Msg {
		return usedMsg{a, client.UseAgain(ctx, alias, savedAt, replaced, ask)}
	})
}

// used says how putting a previous password back ended.
func (m *model) used(msg usedMsg) tea.Cmd {
	msg.account.using = false
	switch {
	case msg.account.declined:
		m.message = "Not saved"
		return nil
	case msg.err != nil:
		m.failed = msg.err
		if !errors.Is(msg.err, vault.ErrChanged) {
			return nil
		}
	default:
		m.done = "Old password restored"
	}
	return m.readAgain()
}

// reveal shows or copies one value of the open account. Both may wait for an
// approval or for a TOTP period.
func (m *model) reveal(field string, previous time.Time, show bool) tea.Cmd {
	if m.revealing != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	alias := m.account.alias
	m.revealing = &revealing{
		alias: alias, field: field, previous: previous, show: show, started: m.now(), cancel: cancel,
	}
	if show {
		m.shown = nil
	}
	client, board := m.client, m.clipboard
	run := m.awaited(func() tea.Msg {
		// Cancelled or quit before it began.
		if ctx.Err() != nil {
			return revealedMsg{err: ctx.Err()}
		}
		got, err := client.Reveal(ctx, alias, field, previous, show)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return revealedMsg{err: err}
		}
		msg := revealedMsg{revealed: got}
		if !show {
			msg.copy, msg.err = board.Copy(got.Value, got.Secret)
			if !msg.copy.Send {
				msg.revealed.Value = ""
			}
		}
		return msg
	})
	return tea.Batch(run, m.spin())
}

// revealed shows the value, or says where it was copied.
func (m *model) revealed(msg revealedMsg) tea.Cmd {
	ran := m.revealing
	if ran == nil {
		return nil
	}
	ran.cancel()
	// How a fill ended meanwhile stays.
	m.revealing, m.message = nil, ""
	// What is already on the clipboard is reported, however late a cancel came.
	held := !ran.show && msg.err == nil && !msg.copy.Send
	switch {
	case ran.cancelled && !held:
		m.message = "Cancelled"
		return nil
	case msg.err != nil:
		m.failed = msg.err
		return nil
	}
	got := msg.revealed
	if ran.show {
		until := m.now().Add(shownFor)
		if !got.Until.IsZero() && got.Until.Before(until) {
			until = got.Until
		}
		if m.screen == accountScreen && m.account != nil && m.account.alias == ran.alias && m.now().Before(until) {
			m.shown = &shown{
				field: ran.field, previous: ran.previous, value: got.Value, until: until, codeEnds: got.Until,
			}
		}
		return nil
	}
	return m.copiedAs(whatOf(ran.field, ran.previous), got, msg.copy)
}

// copiedAs says where what was copied, sends it to the terminal where that is
// the way, and times the clearing of a secret.
func (m *model) copiedAs(what string, got Revealed, to clipboard.Copy) tea.Cmd {
	var cmd tea.Cmd
	id := to.ID
	if to.Send {
		// A terminal does not answer, so acred only knows that it sent it.
		cmd, id = tea.SetClipboard(got.Value), m.clipboard.Sent(got.Secret)
	}
	text := "Sent " + what + " to the terminal's clipboard"
	if to.Known {
		text = "Copied " + what
	}
	if !got.Secret {
		m.copied, m.done = nil, text
		return cmd
	}
	m.copied = &copied{text: text, until: m.now().Add(clearedAfter), id: id, terminal: to.Send}
	return cmd
}

// conceal drops what only the open account may draw or wait for.
func (m *model) conceal() {
	m.shown = nil
	if r := m.revealing; r != nil && !r.cancelled {
		r.cancelled = true
		r.cancel()
	}
}

// tick asks for the next second while something is timed.
func (m *model) tick() tea.Cmd {
	if m.ticking || m.shown == nil && m.copied == nil && m.clearing == 0 {
		return nil
	}
	m.ticking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return secondMsg{} })
}

// second hides and clears what has had its time.
func (m *model) second() tea.Cmd {
	m.ticking = false
	// A second is many frames, so the space sent then is written by now.
	if m.clearing != 0 {
		m.clipboard.Cleared(m.clearing)
		m.clearing = 0
	}
	now := m.now()
	if m.shown != nil && !now.Before(m.shown.until) {
		m.shown = nil
	}
	c := m.copied
	if c == nil || now.Before(c.until) {
		return nil
	}
	m.copied = nil
	// Clearing with OSC 52 does not wait; the others do.
	if c.terminal {
		if m.clipboard.Clear(c.id) {
			return m.sendSpace(c.id)
		}
		return nil
	}
	board := m.clipboard
	return m.awaited(func() tea.Msg { return clearedMsg{c.id, board.Clear(c.id)} })
}

// sendSpace clears the secret of id on the terminal's clipboard.
func (m *model) sendSpace(id int) tea.Cmd {
	m.clearing = id
	return tea.SetClipboard(" ")
}

func secondsUntil(now, t time.Time) int {
	return max(0, int(math.Ceil(t.Sub(now).Seconds())))
}

// labelOf is the name of a value as it is drawn.
func labelOf(field string) string {
	switch field {
	case vault.FieldUsername:
		return "Username"
	case vault.FieldPassword:
		return "Password"
	case vault.FieldTOTP:
		return "TOTP code"
	}
	return field
}

// replacedOn is when a previous password was replaced: the time of day, or the
// year where that is not this one, in the same width.
func replacedOn(replaced, now time.Time) string {
	replaced = replaced.Local()
	if replaced.Year() != now.Local().Year() {
		return replaced.Format("Jan _2  2006")
	}
	return replaced.Format("Jan _2 15:04")
}

// whatOf names a value in a sentence.
func whatOf(field string, previous time.Time) string {
	if !previous.IsZero() {
		return "the previous password"
	}
	switch field {
	case vault.FieldUsername:
		return "the username"
	case vault.FieldPassword:
		return "the password"
	case vault.FieldTOTP:
		return "the TOTP code"
	}
	return field
}

func (m *model) revealingSpans() []span {
	t, r := m.theme, m.revealing
	asks := m.account != nil && slices.ContainsFunc(m.account.values, func(v Value) bool {
		return v.Name == r.field && v.Previous.Equal(r.previous) && v.Asks
	})
	what := whatOf(r.field, r.previous)
	text := "Copying " + what + "…"
	switch {
	case r.cancelled:
		text = "Cancelling…"
	case r.field == vault.FieldTOTP:
		text = fmt.Sprintf("Waiting for a TOTP code · %ds", int(m.now().Sub(r.started).Seconds()))
	case asks:
		text = "Waiting for approval…"
	case r.show:
		text = "Reading " + what + "…"
	}
	spans := []span{{" " + spinnerFrames[m.frame%len(spinnerFrames)] + " ", t.accent}, {text, t.text}}
	// With the panel open, esc closes that first.
	if !r.cancelled && m.panel == nil {
		spans = append(spans, span{"  ", style{}}, span{keyOf(doBack), t.key}, span{" cancel", t.muted})
	}
	return spans
}

// accountBody draws the open account in at most height rows, its cursor in view.
func (m *model) accountBody(height int) []string {
	t, a := m.theme, m.account
	s := m.summaryOf(a.alias)
	rows := []string{fitSpans([]span{{" ", style{}}, {a.alias, t.strong}}, m.width, style{})}
	if m.gap() {
		rows = append(rows, "")
	}
	switch {
	case !a.loaded && a.err != nil:
		return append(rows, m.emptyRow(span{"Account not read · ", t.muted}, span{keyOf(doRead), t.key}, span{" to try again", t.muted}))
	case !a.loaded:
		return append(rows, m.emptyRow(span{"Reading the account…", t.muted}))
	}

	labels := ansi.StringWidth("Sites")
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
	labels = min(labels, max(9, m.width/3)) + 2

	var lines []string
	first, last := 0, 0 // of the selected value
	top, end := 0, 0    // of the shown value
	// add draws one value, wrapped, with its note at the right.
	add := func(selected bool, label, value string, valueStyle style, note string) {
		fill, marker := style{}, span{" ", style{}}
		if selected {
			fill, marker, first = t.selected, span{"▎", t.marker}, len(lines)
		}
		noted := ansi.StringWidth(note)
		room := m.width - 3 - labels - 1
		if noted > 0 {
			room -= noted + 2
		}
		room = max(1, room)
		// Cut anywhere, and keeping every space of a value.
		for i, part := range strings.Split(ansi.Hardwrap(displayText(value), room, true), "\n") {
			head := []span{{" ", style{}}, marker, {" ", style{}}}
			name, right := label, note
			if i > 0 {
				head[1], name, right = span{" ", style{}}, "", ""
			}
			line, used := clipSpans(head, m.width, fill)
			w := min(labels, max(0, m.width-used))
			line += fitSpans([]span{{name, t.muted}}, max(0, w-1), fill) + fill.render(strings.Repeat(" ", min(1, w)))
			used += w
			w = max(0, m.width-used)
			if right != "" {
				w = max(0, w-noted-1)
			}
			line += fitSpans([]span{{part, valueStyle}}, w, fill)
			used += w
			if right != "" {
				line += fitSpans([]span{{right, t.faint}, {" ", style{}}}, max(0, m.width-used), fill)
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
		from := len(lines)
		add(i == a.cursor, rowLabel(v), value, valueStyle, note)
		if sh.is(v) {
			top, end = from, len(lines)
		}
	}
	for i, site := range s.Origins {
		label := ""
		if i == 0 {
			label = "Sites"
		}
		add(false, label, site, t.muted, "")
	}
	if page := s.SavedPage(); page != "" {
		add(false, "Page", page, t.muted, "")
	}
	saved := savedText(s)
	lines = append(lines, "", fitSpans([]span{{" ", style{}}, {saved, t.faint}}, m.width, style{}))

	room := max(1, height-len(rows))
	start := 0
	if len(lines) > room {
		// The selected value whole, or else its start.
		start = clamp(last-room+1, 0, first)
	}
	stop := min(len(lines), start+room)
	visible := slices.Clone(lines[start:stop])
	// A part of a value must not pass for all of it.
	if top < stop && end > start {
		cut := fitSpans([]span{{"   … cut off", t.warning}}, m.width, style{})
		if top < start {
			visible[0] = cut
		}
		if end > stop {
			visible[len(visible)-1] = cut
		}
	}
	return append(rows, visible...)
}

// grouped splits a code in two, as it is read.
func grouped(code string) string {
	if len(code) == 6 || len(code) == 8 {
		return code[:len(code)/2] + " " + code[len(code)/2:]
	}
	return code
}
