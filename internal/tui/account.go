package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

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
	values  []Value   // of the listing, until they are read
	loaded  bool
	err     error // why values were not read
	cursor  int
	read    int // of values; an earlier one is out of date
	cancel  context.CancelFunc
	opened  bool // the previous passwords are in view
	using   bool // one of them is being made the password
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
	opened       bool // the keys were in the account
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

// openAccount shows the account of a, and selects it in the list.
func (m *model) openAccount(a vault.AccountSummary) tea.Cmd {
	from := m.screen
	if m.screen == accountScreen {
		from = m.account.from
	}
	m.dropAccount()
	m.screen, m.scroll = accountScreen, 0
	m.account = &account{alias: a.Alias, from: from, savedAt: a.SavedAt, values: m.listedValues(a)}
	m.alias, m.chosen = a.Alias, true
	m.reselect()
	// Who used it may have changed since the record was read.
	return tea.Batch(m.loadAccount(), m.loadActivity())
}

// stepAccount opens the account delta rows from the open one in the list.
func (m *model) stepAccount(delta int) tea.Cmd {
	shown := m.visible()
	at := slices.IndexFunc(shown, func(a vault.AccountSummary) bool { return a.Alias == m.account.alias })
	to := at + delta
	// One that was just renamed is not listed until the store is read.
	if at < 0 || to < 0 || to >= len(shown) {
		return nil
	}
	m.moved()
	return m.openAccount(shown[to])
}

// leaveAccount goes back to where the account was opened from.
func (m *model) leaveAccount() {
	m.screen = m.account.from
	m.dropAccount()
}

// listedValues are the values of a as far as the list knows them, for which the
// store is not read.
func (m *model) listedValues(a vault.AccountSummary) []Value {
	values := make([]Value, len(a.Fields))
	for i, name := range a.Fields {
		v := Value{Name: name}
		switch {
		case name == vault.FieldUsername:
			v.Value, v.Command = a.Username, a.UsernameFromCommand
		case name == vault.FieldTOTP:
			v.Secret = true
		case name == vault.FieldPasskey:
			v.Secret, v.Off = true, true
		case name == vault.FieldPassword || slices.Contains(a.SecretFields, name):
			v.Secret, v.Asks = true, m.client.Asks()
		default:
			v.Value = a.Values[name]
		}
		values[i] = v
	}
	return values
}

// dropAccount forgets the open account.
func (m *model) dropAccount() {
	if m.account != nil && m.account.cancel != nil {
		m.account.cancel()
	}
	m.account, m.shown = nil, nil
	// The filter may have kept it only while it was open.
	m.reselect()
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
	// The cursor stays on its value.
	on, ok := a.selected()
	a.values, a.loaded = msg.values, true
	a.cursor = clamp(a.cursor, 0, max(0, len(a.rows())-1))
	if ok {
		a.goTo(on.Name, on.Previous)
	}
}

// goTo puts the cursor on a value, if the account has it.
func (a *account) goTo(field string, previous time.Time) {
	i := slices.IndexFunc(a.rows(), func(v Value) bool { return v.Name == field && v.Previous.Equal(previous) })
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
	if !a.loaded {
		a.values = m.listedValues(m.accounts[i])
	}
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
	case doNextAccount:
		return m.stepAccount(1)
	case doPreviousAccount:
		return m.stepAccount(-1)
	case doLeave:
		m.leaveAccount()
		return nil
	case doCopyUsername, doCopyPassword, doCopyCode:
		return m.reveal(a.alias, copies[id], time.Time{}, false)
	case doShowPassword:
		a.goTo(vault.FieldPassword, time.Time{})
		return m.reveal(a.alias, vault.FieldPassword, time.Time{}, true)
	case doShowCode:
		a.goTo(vault.FieldTOTP, time.Time{})
		return m.reveal(a.alias, vault.FieldTOTP, time.Time{}, true)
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
		return m.reveal(a.alias, v.Name, v.Previous, false)
	case doShow:
		if m.shown.is(v) {
			m.shown = nil
			return nil
		}
		return m.reveal(a.alias, v.Name, v.Previous, true)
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

// reveal shows or copies one value of the account alias, which is open or
// selected. Both may wait for an approval or for a TOTP period.
func (m *model) reveal(alias, field string, previous time.Time, show bool) tea.Cmd {
	if m.revealing != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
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
	return tea.Batch(m.ended(ran, msg), m.loadActivity())
}

// ended shows how showing or copying a value ended.
func (m *model) ended(ran *revealing, msg revealedMsg) tea.Cmd {
	// What is already on the clipboard is reported, however late a cancel came.
	held := !ran.show && msg.err == nil && !msg.copy.Send
	switch {
	case ran.cancelled && !held:
		m.message = "Cancelled"
		return nil
	case msg.err != nil:
		// Why not is read whole, on the list too.
		m.failed, m.whole = msg.err, true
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

// conceal hides a shown value, and cancels one that is waited for, once the
// person has left the account, of which the list of actions is a way.
func (m *model) conceal() {
	at := ""
	opened := m.screen == accountScreen && m.actions == nil
	switch shown := m.visible(); {
	case opened:
		at = m.account.alias
	case m.screen == listScreen && m.actions == nil && len(shown) > 0:
		at = shown[m.cursor].Alias
	}
	if !opened {
		m.shown = nil
	}
	r := m.revealing
	if r == nil || r.cancelled {
		return
	}
	if at != r.alias || r.opened && !opened {
		r.cancelled = true
		r.cancel()
	}
	// One that the list began is the account's once that is opened.
	r.opened = opened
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
	values := m.listedValues(m.summaryOf(r.alias))
	if m.account != nil && m.account.alias == r.alias {
		values = m.account.values
	}
	asks := slices.ContainsFunc(values, func(v Value) bool {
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
	if !r.cancelled && m.escCancels() {
		spans = append(spans, span{"  ", style{}}, span{keyOf(doBack), t.key}, span{" cancel", t.muted})
	}
	return spans
}

// grouped splits a code in two, as it is read.
func grouped(code string) string {
	if len(code) == 6 || len(code) == 8 {
		return code[:len(code)/2] + " " + code[len(code)/2:]
	}
	return code
}
