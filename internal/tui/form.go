package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// Source is how a value that a form saves is had.
type Source int

// The sources of a value.
const (
	Typed     Source = iota
	Command          // a command prints it at each fill
	Generated        // a password that the save makes
)

// Input is a username, password, or TOTP secret as a form saves it. One that is
// empty, typed, and not kept is none.
type Input struct {
	Text   string // what was typed: the value, or the command
	Source Source
	Keep   bool // the saved one stays
}

// SiteInput is a site as typed, and how much of its website it stands for, empty
// where nothing was chosen.
type SiteInput struct{ Text, Match string }

// FieldInput is a further field.
type FieldInput struct {
	Name, Value  string
	Secret, Keep bool
}

// Form is what is saved: a whole account.
type Form struct {
	// Alias and SavedAt are of the account that is edited, and empty to add one.
	Alias     string
	SavedAt   time.Time
	Name      string // empty for a new account takes the suggested one
	Sites     []SiteInput
	AllowHTTP bool

	Username, Password, TOTP Input

	Fields []FieldInput
	Agents string

	// Anyway adds an account for a username that one of the website has.
	Anyway bool
}

// Place is where in a form something was typed.
type Place int

// The places a save can refuse.
const (
	PlaceName Place = iota
	PlaceSite
	PlaceUsername
	PlacePassword
	PlaceTOTP
	PlaceFieldName
	PlaceFieldValue
)

// FieldError is the refusal of what was typed at one place. It does not repeat
// it. Index is that of the site or further field in the Form.
type FieldError struct {
	Place   Place
	Index   int
	Message string
}

func (e *FieldError) Error() string { return e.Message }

// SecondCopy is the refusal of a new account whose username Account, of the same
// website, has already.
type SecondCopy struct{ Account vault.AccountSummary }

func (e *SecondCopy) Error() string { return "this website has an account with this username" }

// ErrSiteHTTP is an http site that takes "allow http".
var ErrSiteHTTP = errors.New(`http on a host that is not this machine needs "allow http"`)

// Ask puts a question to the person and waits for the answer.
type Ask func(ctx context.Context, question string) (bool, error)

type rowKind int

const (
	rowName rowKind = iota
	rowSite
	rowAddSite
	rowAllowHTTP
	rowUsername
	rowPassword
	rowTOTP
	rowField
	rowAddField
	rowAgents
	rowPasskey // which is kept, and cannot be typed
	rowTokens  // drawn where the save removes them, and cannot be typed
)

// formRow is one line of the form.
type formRow struct {
	kind   rowKind
	input  lineInput // the value
	name   lineInput // of a new further field
	source Source
	from   string // the manager an item is to be chosen from, else empty
	picked bool   // a chosen item put it there
	secret bool   // it is masked when typed
	choice string // of a site, or the setting for agents
	err    string

	// What was saved. A secret and a command are not in savedText.
	saved       bool
	savedText   string
	site        string // the saved site of the row, whose text may be a page of it
	savedSource Source
	savedChoice string

	edited bool // what a saved one holds replaces it
	show   bool // a typed secret is drawn
}

// kept reports whether a save leaves the saved value as it is.
func (r *formRow) kept() bool { return r.saved && !r.edited && r.source != Generated }

// asSaved reports whether the row is drawn with what was saved.
func (r *formRow) asSaved() bool { return r.kept() && r.source == r.savedSource }

func (r *formRow) restore() {
	r.input = lineInput{text: r.savedText, cursor: len(r.savedText)}
	r.source, r.choice, r.edited, r.show, r.err = r.savedSource, r.savedChoice, false, false, ""
}

// edit applies a key or a paste to the value, and reports whether the input
// took it.
func (r *formRow) edit(key, text string) bool {
	// The first key that changes a saved value that is not in the form replaces
	// all of it, and one that deletes clears it.
	if r.asSaved() && r.savedText == "" {
		probe := lineInput{text: "x x", cursor: 1}
		handled, changed := probe.edit(key, text)
		if changed {
			r.input = lineInput{}
			r.input.edit(key, text)
			r.edited, r.err = true, ""
		}
		return handled
	}
	handled, changed := r.input.edit(key, text)
	if changed {
		// What an item put there, once edited, is the person's.
		r.err, r.picked = "", false
		// Typed back to what it was is not a change.
		r.edited = r.source != r.savedSource || r.savedText == "" || r.input.text != r.savedText
		if r.kind == rowSite {
			// A choice is for a site, so another one has none.
			r.choice = ""
			if !r.edited {
				r.choice = r.savedChoice
			}
		}
	}
	return handled
}

// input is what the row of a username, password, or TOTP secret saves.
func (r *formRow) saves() Input {
	switch {
	case r.kept():
		return Input{Keep: true}
	case r.source == Generated:
		return Input{Source: Generated}
	case r.input.text == "":
		return Input{}
	}
	return Input{Text: r.input.text, Source: r.source}
}

// form adds an account, or edits one. It holds the only typed secrets, and is
// dropped when it is saved or discarded.
type form struct {
	run     int
	from    screen // to go back to
	alias   string // of the account edited, empty to add
	summary vault.AccountSummary
	savedAt time.Time
	loading bool
	typed   *form  // to add what it holds to the account, until that is read
	site    string // to offer, or to add to the account that is edited

	name, addSite, allow, username, password, totp, addField, agents *formRow

	passkey *formRow // nil without one, and else its relying party
	tokens  *formRow // nil without any, and else their names

	sites, fields []*formRow
	managers      []string // installed, for a new account
	picker        *picker  // of one of them, else nil
	refused       int      // sites of a chosen item that were left out
	focus         *formRow
	onName        bool // the focus is on the name of a new field
	allowHTTP     bool

	initial    Form
	suggestion string // of a name, for suggestFor
	suggestFor string

	saving    bool
	declined  bool // a question of the save was answered no
	cancelled bool // the save was cancelled, whatever it then says
	cancel    context.CancelFunc
}

// question is answered with y or n.
type question struct {
	text    string
	yes, no func() tea.Cmd
	n       func() tea.Cmd // where n does not do what esc does
	quit    bool           // ctrl+c again quits
}

type (
	openedMsg struct {
		run      int
		values   []Value
		tokens   []string
		managers []string
		err      error
	}
	nameMsg struct {
		run        int
		site, name string
	}
	askedMsg struct {
		text     string
		answer   chan<- bool // buffered
		next     tea.Cmd
		live     func() bool // whether who asks is still waited for
		declined func()
	}
	savedMsg struct {
		run  int
		name string
		err  error
	}
	removedMsg struct {
		name string
		err  error
	}
)

// openForm opens the form to add an account, or to edit a.
func (m *model) openForm(a *vault.AccountSummary) tea.Cmd {
	m.forms++
	ctx, cancel := context.WithCancel(m.ctx)
	f := &form{run: m.forms, from: m.screen, loading: true, cancel: cancel}
	var alias string
	if a != nil {
		alias = a.Alias
		f.alias, f.summary, f.savedAt = a.Alias, *a, a.SavedAt
	}
	m.form, m.screen = f, formScreen
	run, client := f.run, m.client
	return func() tea.Msg {
		// Before anything is typed for a save that would fail.
		err := client.Writable(ctx)
		var values []Value
		var tokens, installed []string
		switch {
		case err != nil:
		case alias != "":
			values, tokens, err = client.View(ctx, alias)
		default:
			installed = client.Managers()
		}
		return openedMsg{run, values, tokens, installed, err}
	}
}

// opened fills the form, which was waiting to be read.
func (m *model) opened(msg openedMsg) tea.Cmd {
	f := m.form
	if f == nil || msg.run != f.run || !f.loading {
		return nil
	}
	f.cancel()
	if msg.err != nil {
		m.stopLoading()
		m.failed = msg.err
		return nil
	}
	f.loading, f.managers = false, msg.managers
	row := func(kind rowKind) *formRow { return &formRow{kind: kind} }
	f.name, f.addSite, f.allow = row(rowName), row(rowAddSite), row(rowAllowHTTP)
	f.username, f.password, f.totp = row(rowUsername), row(rowPassword), row(rowTOTP)
	f.addField, f.agents = row(rowAddField), row(rowAgents)
	f.password.secret, f.totp.secret = true, true
	f.agents.choice, f.agents.savedChoice = vault.AgentsAllow, vault.AgentsAllow
	f.focus = f.name

	if f.alias == "" {
		site := &formRow{kind: rowSite}
		offered := f.site
		if offered == "" {
			offered = m.offeredSite()
		}
		if offered != "" {
			site.input = lineInput{text: offered, cursor: len(offered)}
		}
		f.sites = []*formRow{site}
		f.focus = site
		f.initial = f.build()
		return m.suggestName()
	}

	s := f.summary
	saved := func(r *formRow, text string, source Source) {
		r.saved, r.savedText, r.savedSource, r.savedChoice = true, text, source, r.choice
		r.restore()
	}
	saved(f.name, f.alias, Typed)
	for _, o := range s.Origins {
		site, text := &formRow{kind: rowSite, choice: s.Choice(o), site: o}, o
		if page := s.FormPage(); vault.NamesSite(page, o) {
			text = page
		}
		saved(site, text, Typed)
		f.sites = append(f.sites, site)
	}
	f.agents.savedChoice, f.agents.choice = s.Agents, s.Agents
	if s.Passkey != nil {
		f.passkey = &formRow{kind: rowPasskey, input: lineInput{text: s.Passkey.RPID}}
	}
	if len(msg.tokens) > 0 {
		f.tokens = &formRow{kind: rowTokens, input: lineInput{text: strings.Join(msg.tokens, ", ")}}
	}
	for _, v := range msg.values {
		// The form is of what the account has now.
		if !v.Previous.IsZero() {
			continue
		}
		var r *formRow
		switch v.Name {
		case vault.FieldUsername:
			r = f.username
		case vault.FieldPassword:
			r = f.password
		case vault.FieldTOTP:
			r = f.totp
		case vault.FieldPasskey:
			continue
		default:
			r = &formRow{kind: rowField, secret: v.Secret}
			r.name = lineInput{text: v.Name}
			f.fields = append(f.fields, r)
		}
		switch {
		case v.Command:
			saved(r, "", Command)
		case v.Secret:
			saved(r, "", Typed)
		default:
			saved(r, v.Value, Typed)
		}
	}
	f.initial = f.build()
	if f.typed != nil {
		m.addTyped(f.typed)
		f.typed = nil
	}
	if f.site != "" && !slices.Contains(s.Origins, f.site) {
		added := &formRow{kind: rowSite, input: lineInput{text: f.site, cursor: len(f.site)}}
		f.sites, f.focus = append(f.sites, added), added
	}
	return nil
}

// addTyped puts what was typed to add an account into the form of the one that
// has its username. That one's name, and what was not typed, stay.
func (m *model) addTyped(typed *form) {
	f := m.form
	f.allowHTTP, f.focus = typed.allowHTTP, f.password
	sites, _ := typed.filledSites()
	for _, r := range sites {
		site, err := m.siteOf(r)
		if err != nil {
			site = r.input.text
		}
		s := m.savedSite(site)
		switch {
		case s == nil:
			f.sites = append(f.sites, r)
			if f.focus == f.password {
				f.focus = r
			}
		default:
			if namesPage(r.input.text) && r.input.text != s.savedText {
				s.input, s.edited = r.input, true
			}
			if r.choice != "" {
				s.choice = r.choice
			}
		}
	}
	take := func(to, from *formRow) {
		same := to.saved && to.savedSource == from.source && to.savedText == from.input.text
		if !same && (from.input.text != "" || from.source == Generated) {
			to.source, to.input, to.edited = from.source, from.input, true
		}
	}
	take(f.username, typed.username)
	take(f.password, typed.password)
	take(f.totp, typed.totp)
	for _, r := range typed.filledFields() {
		name := strings.TrimSpace(r.name.text)
		i := slices.IndexFunc(f.fields, func(s *formRow) bool { return strings.EqualFold(s.name.text, name) })
		switch {
		case i < 0:
			f.fields = append(f.fields, r)
		case f.fields[i].secret == r.secret:
			take(f.fields[i], r)
		// A saved field stays as secret as it is, so one typed as the other takes
		// its place.
		case r.input.text != "":
			f.fields[i].input, f.fields[i].edited = lineInput{}, true
			f.fields = append(f.fields, r)
		}
	}
	if typed.agents.choice != vault.AgentsAllow {
		f.agents.choice = typed.agents.choice
	}
}

// offerExisting asks whether to edit a, which has the typed username, in place
// of adding another account.
func (m *model) offerExisting(a vault.AccountSummary) {
	f := m.form
	m.ask = &question{
		text: a.Alias + " has this username on this website. Edit it instead?",
		yes: func() tea.Cmd {
			m.closeForm()
			// As after an add, so that the saved account is in view.
			m.filter = lineInput{}
			cmd := m.openForm(&a)
			m.form.typed = f
			return cmd
		},
		n:  func() tea.Cmd { return m.save(true) },
		no: func() tea.Cmd { m.message = "Not saved"; return nil },
	}
}

// offeredSite is the site of an open tab that no account fits, if there is
// exactly one.
func (m *model) offeredSite() string {
	var found []string
	for _, page := range m.browser.Pages {
		o, err := origin.Normalize(page.URL)
		if err != nil || slices.Contains(found, o) || slices.ContainsFunc(m.accounts, func(a vault.AccountSummary) bool {
			return a.Fit(o, true).Allowed()
		}) {
			continue
		}
		if saved, err := m.client.Site(o, false); err == nil && saved == o {
			found = append(found, o)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// suggestName asks for the name of a new account once its first site is one.
func (m *model) suggestName() tea.Cmd {
	f := m.form
	if f == nil || f.loading || f.alias != "" {
		return nil
	}
	var site string
	for _, r := range f.sites {
		if r.input.text == "" {
			continue
		}
		site, _ = m.client.Site(r.input.text, f.allowHTTP)
		break
	}
	if site == f.suggestFor {
		return nil
	}
	f.suggestFor, f.suggestion = site, ""
	if site == "" {
		return nil
	}
	ctx, client, run := m.ctx, m.client, f.run
	return func() tea.Msg {
		name, err := client.Name(ctx, site)
		if err != nil {
			name = ""
		}
		return nameMsg{run, site, name}
	}
}

// build is the account that the form holds.
func (f *form) build() Form {
	out := Form{Alias: f.alias, SavedAt: f.savedAt, Name: f.name.input.text, Agents: f.agents.choice}
	sites, _ := f.filledSites()
	for _, r := range sites {
		out.Sites = append(out.Sites, SiteInput{r.input.text, r.choice})
	}
	out.AllowHTTP = f.allowHTTP
	out.Username, out.Password, out.TOTP = f.username.saves(), f.password.saves(), f.totp.saves()
	for _, r := range f.filledFields() {
		field := FieldInput{Name: r.name.text, Secret: r.secret, Keep: r.kept()}
		if !field.Keep {
			field.Value = r.input.text
		}
		out.Fields = append(out.Fields, field)
	}
	return out
}

// filledSites are the site rows that a save has, and their places among all.
func (f *form) filledSites() (rows []*formRow, places []int) {
	for i, r := range f.sites {
		if r.input.text != "" {
			rows, places = append(rows, r), append(places, i)
		}
	}
	return rows, places
}

// filledFields are the field rows that a save has: not one that was cleared, nor
// a new one with nothing in it.
func (f *form) filledFields() []*formRow {
	return slices.DeleteFunc(slices.Clone(f.fields), func(r *formRow) bool {
		if r.saved {
			return !r.kept() && r.input.text == ""
		}
		return r.name.text == "" && r.input.text == ""
	})
}

func (f *form) changed() bool {
	if f.loading {
		return f.typed != nil
	}
	return !reflect.DeepEqual(f.build(), f.initial)
}

// runsCommand reports whether the account that a save makes has a command,
// without which it has no tokens.
func (f *form) runsCommand() bool {
	return slices.ContainsFunc([]*formRow{f.username, f.password, f.totp}, func(r *formRow) bool {
		if r.kept() {
			return r.savedSource == Command
		}
		return r.source == Command && r.input.text != ""
	})
}

// stop is a place the focus can be.
type stop struct {
	row    *formRow
	onName bool
}

// showAllow reports whether a typed site takes "allow http".
func (m *model) showAllow() bool {
	f := m.form
	return f.allowHTTP || slices.ContainsFunc(f.sites, func(r *formRow) bool {
		if r.input.text == "" || m.savedSite(r.input.text) != nil {
			return false
		}
		_, err := m.client.Site(r.input.text, false)
		return errors.Is(err, ErrSiteHTTP)
	})
}

// rows are the form's rows as drawn.
func (m *model) rows() []*formRow {
	f := m.form
	rows := append([]*formRow{f.name}, f.sites...)
	rows = append(rows, f.addSite)
	if m.showAllow() {
		rows = append(rows, f.allow)
	}
	rows = append(rows, f.username, f.password, f.totp)
	if f.passkey != nil {
		rows = append(rows, f.passkey)
	}
	if f.tokens != nil && !f.runsCommand() {
		rows = append(rows, f.tokens)
	}
	rows = append(rows, f.fields...)
	return append(rows, f.addField, f.agents)
}

func (m *model) stops() []stop {
	var stops []stop
	for _, r := range m.rows() {
		if r.kind == rowPasskey || r.kind == rowTokens {
			continue
		}
		if r.kind == rowField && !r.saved {
			stops = append(stops, stop{r, true})
		}
		stops = append(stops, stop{r, false})
	}
	return stops
}

func (m *model) focusOn(r *formRow, onName bool) {
	f := m.form
	if f.focus != r {
		f.focus.show = false
	}
	f.focus, f.onName = r, onName
}

func (m *model) moveFocus(delta int) {
	stops := m.stops()
	i := slices.Index(stops, stop{m.form.focus, m.form.onName})
	next := stops[clamp(i+delta, 0, len(stops)-1)]
	m.focusOn(next.row, next.onName)
}

func (m *model) formKey(id actionID, key, text string) tea.Cmd {
	f := m.form
	if f.picker != nil {
		return m.pickerKey(id, key, text)
	}
	if id == doBack {
		switch {
		case f.loading:
			m.stopLoading()
		case f.saving:
			f.cancelled = true
			f.cancel()
		case f.changed():
			m.ask = &question{text: "Discard changes?", yes: func() tea.Cmd { m.closeForm(); return nil }}
		default:
			m.closeForm()
		}
		return nil
	}
	if f.loading || f.saving {
		return nil
	}
	r := f.focus
	switch id {
	case doNextField, doDown, doEnterField:
		m.moveFocus(1)
	case doPreviousField, doUp:
		m.moveFocus(-1)
	case doSave:
		return m.save(false)
	case doChoose:
		return m.openPicker(r.from)
	case doAddLine:
		m.addRow(r.kind)
	case doChange:
		m.cycle(r)
	case doShowTyped:
		if r.masked() {
			r.show = !r.show
		}
	case doRestore:
		if r.saved || r.kind == rowAgents {
			if r.saved {
				r.restore()
			}
			r.choice = r.savedChoice
		}
	case doRemoveLine:
		m.removeRow(r)
	case doNothing:
		switch r.kind {
		case rowAddSite, rowAddField, rowAllowHTTP, rowAgents:
		default:
			if f.onName {
				if _, changed := r.name.edit(key, text); changed {
					r.err = ""
				}
				return nil
			}
			if r.source != Generated && r.from == "" {
				r.edit(key, text)
			}
		}
	}
	return m.suggestName()
}

// paste puts one line into the focused input.
func (m *model) paste(content string) tea.Cmd {
	f := m.form
	if f.loading || f.saving {
		return nil
	}
	line := strings.TrimSuffix(strings.TrimSuffix(content, "\n"), "\r")
	if f.picker != nil {
		if !f.picker.waiting() {
			line, _, _ = strings.Cut(line, "\n")
			m.filterItems("", line)
		}
		return nil
	}
	if strings.ContainsAny(line, "\r\n") {
		m.message = "Nothing pasted: it has several lines"
		return nil
	}
	r := f.focus
	var taken bool
	switch {
	case f.onName:
		taken, _ = r.name.edit("", line)
	case r.kind == rowAddSite || r.kind == rowAddField || r.kind == rowAllowHTTP || r.kind == rowAgents ||
		r.source == Generated || r.from != "":
		return nil
	default:
		taken = r.edit("", line)
	}
	if !taken && line != "" {
		m.message = "Nothing pasted: it has characters that no value holds"
	}
	return m.suggestName()
}

func (m *model) addRow(kind rowKind) {
	f := m.form
	if kind == rowAddSite {
		r := &formRow{kind: rowSite}
		f.sites = append(f.sites, r)
		m.focusOn(r, false)
		return
	}
	r := &formRow{kind: rowField, secret: true}
	f.fields = append(f.fields, r)
	m.focusOn(r, true)
}

// removeRow clears a saved site or field, which ctrl+r puts back, and drops a
// new one.
func (m *model) removeRow(r *formRow) {
	f := m.form
	switch {
	case r.kind != rowSite && r.kind != rowField:
	case r.saved:
		r.input, r.source, r.edited, r.show, r.err = lineInput{}, Typed, true, false, ""
	case r.kind == rowSite && len(f.sites) == 1:
		r.input, r.choice, r.err = lineInput{}, "", ""
	default:
		m.moveFocus(1)
		if f.focus == r {
			m.moveFocus(1)
		}
		same := func(other *formRow) bool { return other == r }
		f.sites, f.fields = slices.DeleteFunc(f.sites, same), slices.DeleteFunc(f.fields, same)
	}
}

// sources of the value of a row, in the order ctrl+t goes through them.
func sources(kind rowKind) []Source {
	switch kind {
	case rowPassword:
		return []Source{Typed, Command, Generated}
	case rowUsername, rowTOTP:
		return []Source{Typed, Command}
	}
	return nil
}

// savedSite is the row of the saved site that an address is on, or nil.
func (m *model) savedSite(address string) *formRow {
	i := slices.IndexFunc(m.form.sites, func(s *formRow) bool { return s.saved && vault.NamesSite(address, s.site) })
	if i < 0 {
		return nil
	}
	return m.form.sites[i]
}

// siteOf is the site that a row names. One that is saved stays as it is.
func (m *model) siteOf(r *formRow) (string, error) {
	if s := m.savedSite(r.input.text); s != nil {
		return s.site, nil
	}
	return m.client.Site(r.input.text, m.form.allowHTTP)
}

// namesPage reports whether a site as typed has a path, the page to open.
func namesPage(address string) bool {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		address = rest
	}
	_, path, _ := strings.Cut(address, "/")
	return path != ""
}

// matches are the choices for the site of a row, none where it stands for no
// website.
func (m *model) matches(r *formRow) []string {
	site, err := m.siteOf(r)
	if err != nil {
		return nil
	}
	if _, ok := origin.Website(site); !ok {
		return nil
	}
	return []string{vault.MatchHost, vault.MatchWebsite, vault.MatchWebsiteAgents}
}

// after is the value that follows now in values.
func after[T comparable](values []T, now T) T {
	return values[(slices.Index(values, now)+1)%len(values)]
}

// cycle changes what ctrl+t changes on a row.
func (m *model) cycle(r *formRow) {
	f := m.form
	switch r.kind {
	case rowAllowHTTP:
		f.allowHTTP = !f.allowHTTP
		for _, site := range f.sites {
			site.err = ""
		}
	case rowAgents:
		r.choice = after([]string{vault.AgentsAllow, vault.AgentsConfirm, vault.AgentsDeny}, r.choice)
	case rowSite:
		if choices := m.matches(r); choices != nil {
			r.choice, r.picked = after(choices, m.choiceOf(r)), false
		}
	case rowField:
		if !r.saved {
			// A typed secret is not drawn for being made a field that is not one.
			if r.secret {
				r.input = lineInput{}
			}
			r.secret, r.show = !r.secret, false
		}
	default:
		if sources(r.kind) == nil {
			return
		}
		next, from := after(sources(r.kind), r.source), ""
		// After the sources of a new account come the managers, and then typing.
		switch i := slices.Index(f.managers, r.from); {
		case r.from != "" && i+1 < len(f.managers):
			next, from = Typed, f.managers[i+1]
		case r.from != "":
			next = Typed
		case next == Typed && len(f.managers) > 0:
			from = f.managers[0]
		}
		r.from, r.picked = from, false
		// What was typed as one thing is not taken for, or drawn as, another.
		r.source, r.input, r.edited, r.show, r.err = next, lineInput{}, false, false, ""
		if r.saved && next == r.savedSource {
			r.restore()
		}
	}
}

// masked reports whether the row holds a typed secret.
func (r *formRow) masked() bool { return r.secret && r.source == Typed && !r.asSaved() }

// save sends the form to be saved, anyway as a second account for its username.
// The save may ask a question, and wait.
func (m *model) save(anyway bool) tea.Cmd {
	f := m.form
	for _, r := range m.rows() {
		r.err, r.show = "", false
	}
	// A manager that is shown and no item of it chosen is not saved as no value.
	for _, r := range []*formRow{f.username, f.password, f.totp} {
		if r.from != "" {
			r.err = "no item is chosen"
			m.focusOn(r, false)
			m.message = "Not saved"
			return nil
		}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	f.saving, f.declined, f.cancelled, f.cancel = true, false, false, cancel
	run, client, built := f.run, m.client, f.build()
	built.Anyway = anyway
	live := func() bool { return m.form == f && f.saving }
	work := m.asking(live, func() { f.declined = true }, func(ask Ask) tea.Msg {
		name, err := client.Save(ctx, built, ask)
		return savedMsg{run, name, err}
	})
	return tea.Batch(work, m.spin())
}

// asking runs work, which may put questions to the person with ask, off the
// update loop. Each comes as an askedMsg, and what work returns after them.
func (m *model) asking(live func() bool, declined func(), work func(ask Ask) tea.Msg) tea.Cmd {
	// Room for a question and the end, so that nothing waits for a program that
	// has quit.
	events := make(chan tea.Msg, 2)
	var next tea.Cmd = func() tea.Msg { return <-events }
	ask := func(ctx context.Context, text string) (bool, error) {
		answer := make(chan bool, 1)
		events <- askedMsg{text, answer, next, live, declined}
		select {
		case yes := <-answer:
			return yes, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	return tea.Batch(m.awaited(func() tea.Msg {
		events <- work(ask)
		return nil
	}), next)
}

// asked shows a question of a save or a restore, which waits for the answer.
func (m *model) asked(msg askedMsg) tea.Cmd {
	if !msg.live() || m.ask != nil && m.ask.quit {
		msg.answer <- false
		return msg.next
	}
	answer := func(yes bool) func() tea.Cmd {
		return func() tea.Cmd {
			msg.answer <- yes
			if !yes {
				msg.declined()
			}
			return msg.next
		}
	}
	m.ask = &question{text: msg.text, yes: answer(true), no: answer(false)}
	return nil
}

func (m *model) saved(msg savedMsg) tea.Cmd {
	f := m.form
	if f == nil || msg.run != f.run {
		return nil
	}
	f.cancel()
	f.saving = false
	// Not the question of ctrl+c, which is still open after a save that failed.
	if m.ask != nil && !m.ask.quit {
		m.ask = nil
	}
	if msg.err != nil {
		var refused *FieldError
		var unfinished *vault.UnfinishedRename
		var second *SecondCopy
		switch {
		// It says what is in the store now, however the save was stopped.
		case errors.As(msg.err, &unfinished):
			m.failed = msg.err
			return m.readAgain()
		case f.declined:
			m.message = "Not saved"
		case errors.As(msg.err, &refused):
			m.refused(refused)
		case f.cancelled || errors.Is(msg.err, context.Canceled):
			m.message = "Cancelled"
		// Not over the question of ctrl+c.
		case errors.As(msg.err, &second) && m.ask == nil:
			m.offerExisting(second.Account)
		default:
			m.failed = msg.err
		}
		if errors.Is(msg.err, vault.ErrChanged) {
			return m.readAgain()
		}
		return nil
	}
	old := f.alias
	m.closeForm()
	m.done = "Saved " + msg.name
	if m.screen == accountScreen {
		// Read again, under the name it has now.
		m.dropAccount()
		m.account = &account{alias: msg.name}
	}
	if old == "" {
		m.filter = lineInput{}
	}
	m.alias, m.chosen = msg.name, true
	return m.readAgain()
}

// refused shows a refusal at its field, and goes there.
func (m *model) refused(e *FieldError) {
	f := m.form
	var r *formRow
	onName := false
	switch e.Place {
	case PlaceName:
		r = f.name
	case PlaceSite:
		r = f.sites[0]
		if _, places := f.filledSites(); e.Index < len(places) {
			r = f.sites[places[e.Index]]
		}
	case PlaceUsername:
		r = f.username
	case PlacePassword:
		r = f.password
	case PlaceTOTP:
		r = f.totp
	default:
		fields := f.filledFields()
		if e.Index >= len(fields) {
			return
		}
		r = fields[e.Index]
		onName = e.Place == PlaceFieldName && !r.saved
	}
	r.err = e.Message
	m.focusOn(r, onName)
	m.message = "Not saved"
}

// stopLoading leaves a form that is not read: for the one whose values it was to
// take, if there is one.
func (m *model) stopLoading() {
	typed := m.form.typed
	if typed == nil {
		m.closeForm()
		return
	}
	m.form.cancel()
	// A question of ctrl+c stays, so that its answer is not typed.
	m.form = typed
}

func (m *model) closeForm() {
	m.form.cancel()
	m.screen, m.form, m.ask = m.form.from, nil, nil
	// The account it was opened on may be gone meanwhile.
	if m.screen == accountScreen && m.account == nil {
		m.screen = listScreen
	}
}

// readAgain reads the store afresh, since a running read may be out of date.
func (m *model) readAgain() tea.Cmd {
	if m.reading {
		m.stopRead()
	}
	return tea.Batch(m.loadAccounts(), m.loadTabs(), m.loadActivity())
}

// askRemove asks before an account is removed.
func (m *model) askRemove(a vault.AccountSummary) {
	text := "Remove " + a.Alias + " (" + strings.Join(a.Origins, ", ") + ")"
	if a.Passkey != nil {
		text += " and its passkey for " + a.Passkey.RPID
	}
	m.ask = &question{text: text + "?", yes: func() tea.Cmd {
		ctx, client := m.ctx, m.client
		return m.awaited(func() tea.Msg { return removedMsg{a.Alias, client.Remove(ctx, a)} })
	}}
}

func (m *model) removed(msg removedMsg) tea.Cmd {
	if msg.err != nil {
		m.failed = msg.err
		if errors.Is(msg.err, vault.ErrChanged) {
			return m.readAgain()
		}
		return nil
	}
	m.done = "Removed " + msg.name
	if m.screen == accountScreen && m.account != nil && m.account.alias == msg.name {
		m.screen = listScreen
		m.dropAccount()
	}
	return m.readAgain()
}

var matchWords = map[string]string{
	vault.MatchHost:          "only this host",
	vault.MatchWebsite:       "whole website",
	vault.MatchWebsiteAgents: "whole website, agents too",
}

func (m *model) label(r *formRow) string {
	switch r.kind {
	case rowName:
		return "Name"
	case rowSite:
		return "Site"
	case rowAddSite:
		return "+ site"
	case rowAllowHTTP:
		return "allow http"
	case rowUsername:
		return "Username"
	case rowPassword:
		return "Password"
	case rowTOTP:
		return "TOTP secret"
	case rowAddField:
		return "+ field"
	case rowAgents:
		return "Agents"
	case rowPasskey:
		return "Passkey"
	case rowTokens:
		return "Tokens"
	}
	return displayText(r.name.text)
}

// noteOf says what a save will do with the row.
func (m *model) noteOf(r *formRow) string {
	f := m.form
	editing := f.alias != ""
	var notes []string
	switch r.kind {
	case rowAgents:
		if editing && r.choice != r.savedChoice {
			return "changed"
		}
		if editing {
			return "saved"
		}
		return ""
	case rowPasskey:
		return "kept"
	case rowTokens:
		return "removed when saved"
	case rowAddSite:
		switch f.refused {
		case 0:
			return ""
		case 1:
			return "1 site left out"
		}
		return strconv.Itoa(f.refused) + " sites left out"
	case rowAddField, rowAllowHTTP:
		return ""
	}
	switch {
	case r.kind == rowName && r.input.text == "":
		return ""
	case r.kind == rowSite && r.kept() && r.choice != r.savedChoice:
		notes = []string{"changed"}
	// Another source is chosen and nothing is typed for it.
	case r.kept() && !r.asSaved() && r.savedSource == Command:
		notes = []string{"saved command stays"}
	case r.kept() && !r.asSaved():
		notes = []string{"saved value stays"}
	case r.kept():
		notes = []string{"saved"}
		if r.savedSource == Command {
			notes = append(notes, "command")
		}
	case r.source == Generated:
		notes = []string{"generated"}
	case r.input.text == "" && r.saved:
		return "removed when saved"
	case r.input.text == "":
	case r.source == Command:
		notes = []string{"command"}
	case r.kind == rowSite:
		if editing {
			notes = []string{"new"}
			// Typed in another way, it may still be one that is saved.
			if site, err := m.siteOf(r); err == nil && m.savedSite(site) != nil {
				notes = nil
			}
		}
	case editing:
		notes = []string{"typed"}
	}
	switch {
	case r.kind == rowSite && m.matches(r) != nil:
		notes = append(notes, matchWords[m.choiceOf(r)])
	case r.kind == rowField && !r.saved && r.secret:
		notes = append(notes, "secret")
	case r.kind == rowField && !r.saved:
		notes = append(notes, "not secret")
	}
	return strings.Join(notes, " · ")
}

// choiceOf is the choice that a save gives the site of a row. One that nobody
// chose is that of the saved site it names, and else the whole website.
func (m *model) choiceOf(r *formRow) string {
	if r.choice != "" {
		return r.choice
	}
	if site, err := m.siteOf(r); err == nil {
		if s := m.savedSite(site); s != nil {
			return s.savedChoice
		}
	}
	return vault.MatchWebsite
}

// cursorMark is where what is typed goes.
const cursorMark = "▏"

// valueOf is the value column of a row.
func (m *model) valueOf(r *formRow, focused bool) []span {
	t := m.theme
	mark := ""
	if focused && !m.form.onName && r.kind != rowAddSite && r.kind != rowAddField && r.kind != rowAllowHTTP && r.kind != rowAgents {
		mark = cursorMark
	}
	plain := func(text string) []span { return []span{{text + mark, t.text}} }
	switch r.kind {
	case rowAddSite, rowAddField:
		return plain("")
	case rowAllowHTTP:
		if m.form.allowHTTP {
			return plain("[x]")
		}
		return plain("[ ]")
	case rowAgents:
		return plain(r.choice)
	case rowPasskey, rowTokens:
		return plain(r.input.text)
	}
	switch {
	case r.from != "":
		return []span{{"From " + r.from + "…", t.text}}
	case r.source == Generated:
		return []span{{"••••••••", t.muted}, {mark, t.text}}
	case r.asSaved() && r.savedText == "":
		return []span{{"••••••••", t.muted}, {mark, t.text}}
	case r.input.text == "" && r.source == Command:
		return []span{{mark, t.text}, {"command", t.faint}}
	case r.masked() && !r.show:
		if r.input.text == "" {
			return plain("")
		}
		return []span{{"••••••••", t.muted}, {mark, t.text}}
	case mark != "":
		return []span{{r.input.view(mark), t.text}}
	}
	return []span{{r.input.text, t.text}}
}

// formBody draws the form in at most height rows, the focused row in view.
func (m *model) formBody(height int) []string {
	t, f := m.theme, m.form
	if f.picker != nil {
		return m.pickerBody()
	}
	title := "add account"
	if f.alias != "" {
		title = "edit " + f.alias
	}
	rows := []string{fitSpans([]span{{" ", style{}}, {title, t.strong}}, m.width, style{})}
	if m.gap() {
		rows = append(rows, "")
	}
	if f.loading {
		return append(rows, emptyRow(m.width, span{"Reading the account…", t.muted}))
	}

	formRows := m.rows()
	labels := ansi.StringWidth("TOTP secret")
	for _, r := range formRows {
		labels = max(labels, ansi.StringWidth(m.label(r)))
	}
	labels = min(labels, max(11, m.width/3)) + 2
	indent := 3 + labels

	var lines []string
	first, cursor := 0, 0 // of the focused row, and of what is typed in it
	for _, r := range formRows {
		focused := r == f.focus
		fill, marker := style{}, span{" ", style{}}
		if focused {
			fill, marker, first = t.selected, span{"▎", t.marker}, len(lines)
			cursor = first
		}
		label, labelStyle := m.label(r), t.muted
		if r.kind == rowField && !r.saved {
			switch {
			case focused && f.onName:
				label, labelStyle = truncateLeft(r.name.view(cursorMark), labels-1), t.text
			case r.name.text == "":
				label, labelStyle = "name", t.faint
			default:
				labelStyle = t.text
			}
		}
		value := m.valueOf(r, focused)
		if r == f.name && r.input.text == "" && f.suggestion != "" {
			value = append(value, span{f.suggestion, t.faint})
		}
		var text strings.Builder
		for _, part := range value {
			text.WriteString(part.text)
		}
		note, refusal := m.noteOf(r), r.err
		if r.kind == rowSite && r.input.text != "" && !(r.saved && !r.edited) {
			saved, err := m.client.Site(r.input.text, f.allowHTTP)
			switch {
			case err == nil && saved != r.input.text:
				note = strings.TrimSuffix("→ "+saved+" · "+note, " · ")
			case err != nil && !focused && refusal == "":
				refusal = err.Error()
			}
		}
		room := max(1, m.width-indent-1)
		noted := ansi.StringWidth(displayText(note))
		// A note that would leave no room for the value has a line of its own.
		below := noted > 0 && (room-noted-2 < 16 || room-noted-2 < ansi.StringWidth(displayText(text.String())))
		if noted > 0 && !below {
			room -= noted + 2
		}
		// A value of one style is wrapped. One with parts of several, which are
		// short, is not.
		parts := []string{text.String()}
		valueStyle := t.text
		if len(value) == 1 {
			valueStyle = value[0].style
		}
		wraps := len(value) == 1 || ansi.StringWidth(displayText(text.String())) > room
		if wraps {
			parts = strings.Split(ansi.Hardwrap(displayText(text.String()), room, true), "\n")
		}
		// line draws one line of the row: a label, a value, and a note at the right.
		line := func(head span, name string, nameStyle style, drawn []span, right string) {
			out, used := clipSpans([]span{{" ", style{}}, head, {" ", style{}}}, m.width, fill)
			w := min(labels, max(0, m.width-used))
			out += fitSpans([]span{{name, nameStyle}}, max(0, w-1), fill) + fill.render(strings.Repeat(" ", min(1, w)))
			used += w
			w = max(0, m.width-used)
			width := ansi.StringWidth(displayText(right))
			if right != "" {
				w = max(0, w-width-2)
			}
			out += fitSpans(drawn, w, fill)
			used += w
			if right != "" {
				out += fitSpans([]span{{" ", style{}}, {right, t.faint}, {" ", style{}}}, max(0, m.width-used), fill)
			}
			lines = append(lines, out)
		}
		for i, part := range parts {
			head, name, right, drawn := marker, label, note, []span{{part, valueStyle}}
			if !wraps {
				drawn = value
			}
			if i > 0 {
				head, name, right = span{" ", style{}}, "", ""
			}
			if below {
				right = ""
			}
			if focused && strings.Contains(part, cursorMark) {
				cursor = len(lines)
			}
			line(head, name, labelStyle, drawn, right)
		}
		if below {
			for _, part := range wrapWords(displayText(note), max(1, m.width-indent-1)) {
				line(span{" ", style{}}, "", style{}, []span{{part, t.faint}}, "")
			}
		}
		if refusal != "" {
			for _, part := range wrapWords(displayText(refusal), max(1, m.width-indent-1)) {
				line(span{" ", style{}}, "", style{}, []span{{part, t.failure}}, "")
			}
		}
	}

	room := max(1, height-len(rows))
	start := 0
	if len(lines) > room {
		// The focused row and what follows it, with a line above for context, and
		// what is typed whatever the row's height.
		start = clamp(first-room/2, 0, len(lines)-room)
		start = clamp(start, cursor-room+1, cursor)
	}
	return append(rows, lines[start:min(len(lines), start+room)]...)
}

// formHelp is the keys that do something on the focused row.
func (m *model) formHelp() []span {
	f := m.form
	var pairs []string
	hint := func(id actionID, does string) { pairs = append(pairs, keyOf(id), does) }
	if f.loading {
		hint(doBack, "back")
		return m.keys(pairs...)
	}
	if p := f.picker; p != nil {
		if !p.waiting() {
			hint(doChoose, "choose")
		}
		hint(doBack, "back")
		return m.keys(pairs...)
	}
	r := f.focus
	if r.from != "" {
		hint(doChoose, "choose")
	}
	hint(doSave, "save")
	switch {
	case sources(r.kind) != nil:
		hint(doChange, "source")
	case r.kind == rowSite && m.matches(r) != nil:
		hint(doChange, "website")
	case r.kind == rowAgents || r.kind == rowAllowHTTP:
		hint(doChange, "change")
	case r.kind == rowField && !r.saved:
		hint(doChange, "secret")
	case r.kind == rowAddSite || r.kind == rowAddField:
		hint(doAddLine, "add")
	}
	if r.masked() && r.input.text != "" {
		hint(doShowTyped, "show")
	}
	if r.saved && !r.asSaved() || (r.saved || r.kind == rowAgents) && r.choice != r.savedChoice {
		hint(doRestore, "restore")
	}
	if r.kind == rowSite || r.kind == rowField {
		hint(doRemoveLine, "remove")
	}
	if f.changed() {
		hint(doBack, "discard")
	} else {
		hint(doBack, "back")
	}
	return m.keys(pairs...)
}
