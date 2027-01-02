// Package tui is acred's terminal UI, a client for the person at the terminal.
package tui

import (
	"context"
	"errors"
	"image/color"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/clipboard"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/managers"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// Client is acred's operations, as the person at the terminal may use them.
// Any call may wait a long time, as a locked keyring does for a person.
type Client interface {
	Accounts(ctx context.Context) (vault.Listing, error) // no secret is read
	Tabs(ctx context.Context) (Browser, error)           // name, and pages with URLs for a person
	// Checks is doctor's. readErr, if set, is why Accounts just failed, and the
	// store is then not asked again.
	Checks(ctx context.Context, readErr error) []Check
	// Fill fills as a person. When ctx is cancelled, a fill that has not ended
	// returns only once it has tried to clear the secrets it wrote.
	Fill(ctx context.Context, options fill.Options) (fill.Result, error)
	// View says what an account holds, without any secret, and names the tokens
	// that its commands get.
	View(ctx context.Context, alias string) (values []Value, tokens []string, err error)
	// Reveal returns one value of an account, to be shown or else copied. It may
	// wait for the person's approval or for a TOTP period.
	// A previous that is not zero is of the previous password replaced then.
	Reveal(ctx context.Context, alias, field string, previous time.Time, show bool) (Revealed, error)
	// UseAgain makes a previous password of the account, as it was saved at
	// savedAt, its password. It may ask the person a question.
	UseAgain(ctx context.Context, alias string, savedAt, replaced time.Time, ask Ask) error
	// Writable reports why no account can be saved.
	Writable(ctx context.Context) error
	// Site is what a typed site is saved as. It is ErrSiteHTTP for one that takes
	// allowHTTP, and no error repeats the input.
	Site(input string, allowHTTP bool) (string, error)
	// Name is a name for a new account of the site, which no account has.
	Name(ctx context.Context, site string) (string, error)
	// Save adds or edits an account, and returns its name. It may ask the person a
	// question, and wait. A refusal of one thing typed is a *FieldError.
	Save(ctx context.Context, form Form, ask Ask) (string, error)
	// Managers is the other password managers whose command is installed.
	Managers() []string
	// Items lists the logins of one of them, without any value.
	Items(ctx context.Context, manager string) ([]managers.Item, error)
	// Pick is what choosing an item puts into a new account.
	Pick(ctx context.Context, item managers.Item) (Picked, error)
	// Activity is the record of what clients did, newest first.
	Activity(ctx context.Context) ([]activity.Entry, error)
	// Remove removes the account, if it is still as summary shows it.
	Remove(ctx context.Context, summary vault.AccountSummary) error
	// OpenFile reads the export of another manager, or a backup, at path.
	OpenFile(ctx context.Context, path string) (File, error)
	// NewBackup refuses a path that takes no backup, and has the person approve
	// one where Asks. It may wait.
	NewBackup(ctx context.Context, path string) (Backup, error)
	// Asks reports that the person is asked before a password or secret field is
	// revealed, or a backup made. It reads nothing.
	Asks() bool
}

// Browser is the bound browser and its open tabs.
type Browser struct {
	Name  string
	Pages []fill.Page
}

// Check is one finding of doctor.
type Check struct {
	Name, Status, Code, Message, Fix string
}

// Statuses of a Check.
const (
	StatusOK   = "ok"
	StatusWarn = "warn"
	StatusFail = "fail"
)

// Options is what the terminal UI is started with.
type Options struct {
	Client  Client
	Store   string // the store's name
	SSHHost string // this machine's name in an SSH session, else empty
	// Resume reopens the TUI after a terminal restarts, from the directory Dir.
	Resume []string
	Dir    string
	Input  io.Reader
	Output io.Writer
}

const tabsInterval = 5 * time.Second

// Run shows the terminal UI until the person quits or ctx is cancelled.
func Run(ctx context.Context, options Options) error {
	// Bubble Tea logs everything typed to the file this names.
	if err := os.Unsetenv("TEA_TRACE"); err != nil {
		return err
	}
	running, cancel := context.WithCancel(ctx)
	m := newModel(running, options)
	m.clipboard = clipboard.New(os.Getenv, runtime.GOOS)
	// However the program ends, what runs is cancelled. acred waits for a fill to
	// clear the page and for a question to be withdrawn, and takes what it copied
	// off the clipboard, before it exits. Only here is that done for an end: the
	// program drops what it has not written when it stops, so it sends nothing
	// that has to arrive.
	defer func() {
		cancel()
		m.awaitRunning()
		// One that was approved and not written when acred ends.
		if m.backup != nil && m.backup.target != nil {
			m.backup.target.Abandon()
		}
		if m.clipboard.Clear(0) {
			_, _ = io.WriteString(options.Output, ansi.SetSystemClipboard(" "))
		}
	}()
	program := tea.NewProgram(m,
		// The caller's context is how a signal stops acred.
		tea.WithContext(ctx), tea.WithoutSignalHandler(),
		tea.WithInput(options.Input), tea.WithOutput(options.Output),
		// Until the output says its size, which one that is not a terminal never does.
		tea.WithWindowSize(80, 24))
	_, err := program.Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

type screen int

const (
	listScreen screen = iota
	statusScreen
	accountScreen
	formScreen
	activityScreen
	fileScreen
	backupScreen
)

type (
	accountsMsg struct {
		generation int
		listing    vault.Listing
		err        error
	}
	checksMsg struct {
		generation int
		checks     []Check
	}
	tabsMsg struct {
		browser Browser
		err     error
	}
	tabsTickMsg struct{}
)

type model struct {
	ctx     context.Context
	options Options
	client  Client

	width, height int
	theme         theme
	profile       colorprofile.Profile
	dark          bool
	background    color.Color

	screen  screen
	scroll  int         // of the status screen and of a detail
	actions *actionList // over the screen
	prefix  string      // the first key of a sequence

	// The store's answers. A list stays in view after a later read fails.
	accounts   []vault.AccountSummary // in the order of the list
	open       int                    // how many of them, the first, are the part with open tabs
	unreadable []vault.Unreadable     // what the list leaves out
	loaded     bool
	answered   bool
	storeErr   error
	reading    bool
	generation int
	cancelRead context.CancelFunc

	checks      []Check
	checking    bool
	checkRun    int
	cancelCheck context.CancelFunc

	browser     Browser
	tabsSeen    bool
	tabsErr     error
	readingTabs bool
	tabsStale   bool // read again when the running read ends
	tabsFresh   bool // read since the list was last to be put in order
	arranging   bool // the list is to be put in order
	chosen      bool // the selection is the person's, and not where it starts

	filling *filling
	done    string // what the last fill or copy did, until the next key
	failed  error  // or why it, or reading an account, failed
	panel   *panel
	running sync.RWMutex // read-held by what acred waits for before it ends

	account   *account
	reads     int // of accounts that were opened
	form      *form
	forms     int // that were opened
	picks     int // lists of another manager that were opened
	fileView  *fileView
	backup    *backupView
	files     int       // views of a file that were opened
	whole     bool      // what was done or failed is read whole
	ask       *question // which y or n answers
	revealing *revealing
	shown     *shown
	copied    *copied
	clipboard *clipboard.Clipboard
	now       func() time.Time
	ticking   bool
	clearing  int // the secret a space was just sent for, else 0
	spinning  bool
	frame     int // of the spinner

	log activityLog

	alias     string // of the selected account, kept across reads
	cursor    int
	offset    int
	filter    lineInput
	filtering bool

	message  string
	quitting bool
}

func newModel(ctx context.Context, options Options) *model {
	m := &model{ctx: ctx, options: options, client: options.Client, width: 80, height: 24, dark: true, arranging: true}
	// The wall clock alone: the other one stops while the computer sleeps, and
	// what is shown or copied must not stay that much longer.
	m.now = func() time.Time { return time.Now().Round(0) }
	// Until Run says where it runs: OSC 52, which touches nothing of this computer.
	m.clipboard = clipboard.New(func(string) string { return "" }, "")
	m.theme = newTheme(m.profile, m.dark, nil)
	return m
}

// Init reads the store, the tabs, and the record of activity.
func (m *model) Init() tea.Cmd {
	return tea.Batch(m.loadAccounts(), m.loadTabs(), m.loadActivity(), tabsTick())
}

func tabsTick() tea.Cmd {
	return tea.Tick(tabsInterval, func(time.Time) tea.Msg { return tabsTickMsg{} })
}

// loadAccounts reads the store, one read at a time. The checks follow it, so
// that a locked keyring is not asked twice at once.
func (m *model) loadAccounts() tea.Cmd {
	if m.reading {
		return nil
	}
	m.stopChecks()
	m.reading = true
	m.generation++
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelRead = cancel
	generation, client := m.generation, m.client
	return func() tea.Msg {
		listing, err := client.Accounts(ctx)
		return accountsMsg{generation, listing, err}
	}
}

func (m *model) loadChecks() tea.Cmd {
	m.stopChecks()
	m.checking = true
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelCheck = cancel
	run, client := m.checkRun, m.client
	readErr := m.storeErr
	return func() tea.Msg { return checksMsg{run, client.Checks(ctx, readErr)} }
}

// stopChecks cancels running checks, whose answer is then out of date.
func (m *model) stopChecks() {
	if m.cancelCheck != nil {
		m.cancelCheck()
		m.cancelCheck = nil
	}
	m.checking = false
	m.checkRun++
}

func (m *model) stopRead() {
	m.cancelRead()
	m.reading, m.arranging = false, false
	m.generation++
}

func (m *model) loadTabs() tea.Cmd {
	if m.readingTabs {
		return nil
	}
	m.readingTabs = true
	ctx, client := m.ctx, m.client
	return func() tea.Msg {
		browser, err := client.Tabs(ctx)
		return tabsMsg{browser, err}
	}
}

// reloadTabs reads the tabs afresh, after a running read if there is one.
func (m *model) reloadTabs() tea.Cmd {
	if m.readingTabs {
		m.tabsStale = true
		return nil
	}
	return m.loadTabs()
}

// rearrange reads the tabs afresh, and then puts the list in order.
func (m *model) rearrange() tea.Cmd {
	m.arranging, m.tabsFresh = true, false
	return m.reloadTabs()
}

// Update handles one message. It calls nothing that may wait.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Once quitting, nothing starts or is shown.
	if m.quitting {
		return m, nil
	}
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(1, msg.Width), max(1, msg.Height)
	case tea.ColorProfileMsg:
		m.profile = msg.Profile
		m.theme = newTheme(m.profile, m.dark, m.background)
		if !m.theme.mono {
			// Ask once the terminal can show color, so palettes match its background.
			cmd = tea.RequestBackgroundColor
		}
	case tea.BackgroundColorMsg:
		m.dark, m.background = msg.IsDark(), msg.Color
		m.theme = newTheme(m.profile, m.dark, m.background)
	case accountsMsg:
		if msg.generation != m.generation {
			return m, nil
		}
		m.cancelRead()
		m.reading, m.storeErr = false, msg.err
		if msg.err == nil {
			m.takeAccounts(msg.listing.Accounts)
			m.unreadable, m.loaded = msg.listing.Unreadable, true
			m.reselect()
			cmd = m.accountsRead()
		} else if !m.answered && m.screen != formScreen && m.screen != fileScreen && m.screen != backupScreen {
			m.screen, m.filtering, m.scroll = statusScreen, false, 0
		}
		m.answered = true
		m.arrange()
		cmd = tea.Batch(cmd, m.loadChecks())
	case checksMsg:
		if msg.generation != m.checkRun {
			return m, nil
		}
		m.cancelCheck()
		m.checks, m.checking = msg.checks, false
	case tabsMsg:
		m.readingTabs, m.tabsSeen, m.tabsErr = false, true, msg.err
		if msg.err == nil {
			m.browser = msg.browser
		}
		if m.tabsStale {
			m.tabsStale = false
			cmd = m.loadTabs()
		} else {
			m.tabsFresh = true
			m.arrange()
		}
	case fillMsg:
		cmd = m.filled(msg)
	case spinnerMsg:
		m.spinning = false
		if m.filling != nil || m.revealing != nil ||
			m.form != nil && (m.form.saving || m.form.picker != nil && m.form.picker.waiting()) ||
			m.busy() != "" {
			m.frame++
			cmd = m.spin()
		}
	case activityMsg:
		m.activityRead(msg)
	case openedMsg:
		cmd = m.opened(msg)
	case nameMsg:
		if f := m.form; f != nil && f.run == msg.run && f.suggestFor == msg.site {
			f.suggestion = msg.name
		}
	case itemsMsg:
		m.listed(msg)
	case pickedMsg:
		cmd = m.picked(msg)
	case askedMsg:
		cmd = m.asked(msg)
	case savedMsg:
		cmd = m.saved(msg)
	case usedMsg:
		cmd = m.used(msg)
	case removedMsg:
		cmd = m.removed(msg)
	case fileOpenedMsg:
		m.fileOpened(msg)
	case fileListedMsg:
		m.fileListed(msg)
	case fileWrittenMsg:
		cmd = m.written(msg)
	case backupOpenedMsg:
		cmd = m.backupOpened(msg)
	case backupWrittenMsg:
		cmd = m.backupWritten(msg)
	case copiedMsg:
		if msg.err != nil {
			m.failed = msg.err
		} else {
			cmd = m.copiedAs("the passphrase", Revealed{Value: msg.passphrase, Secret: true}, msg.copy)
		}
	case viewMsg:
		m.viewed(msg)
	case revealedMsg:
		cmd = m.revealed(msg)
	case secondMsg:
		cmd = m.second()
	case clearedMsg:
		if msg.send {
			cmd = m.sendSpace(msg.id)
		}
	case tabsTickMsg:
		cmd = tea.Batch(tabsTick(), m.loadTabs())
	case tea.PasteMsg:
		switch {
		case m.ask != nil:
		case m.actions != nil:
			line, _, _ := strings.Cut(msg.Content, "\n")
			m.actionsKey(doNothing, "", strings.TrimSuffix(line, "\r"))
		case m.screen == formScreen:
			m.message, m.failed = "", nil
			cmd = m.paste(msg.Content)
		case m.screen == fileScreen:
			m.message, m.failed = "", nil
			m.pasteFile(msg.Content)
		case m.screen == backupScreen:
			m.message, m.failed = "", nil
			m.pasteBackup(msg.Content)
		case m.filtering:
			line, _, _ := strings.Cut(msg.Content, "\n")
			m.editFilter("", strings.TrimSuffix(line, "\r"))
		}
	case tea.KeyPressMsg:
		cmd = m.key(msg)
	}
	if m.quitting {
		return m, cmd
	}
	m.conceal()
	// However the person came to it, they see the entries there.
	if m.screen == activityScreen {
		m.log.unseen = 0
	}
	if tick := m.tick(); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	m.clampScroll()
	return m, cmd
}

// keyName normalizes terminals that report shifted letters as modifiers.
func keyName(msg tea.KeyPressMsg) string {
	name := msg.String()
	if rest, ok := strings.CutPrefix(name, "shift+"); ok && len(rest) == 1 && rest[0] >= 'a' && rest[0] <= 'z' {
		return strings.ToUpper(rest)
	}
	return name
}

func (m *model) quit() tea.Cmd {
	m.quitting = true
	return tea.Quit
}

func (m *model) key(msg tea.KeyPressMsg) tea.Cmd {
	m.message, m.done, m.failed, m.whole = "", "", nil, false
	key, at := keyName(msg), m.place()
	id := m.press(at, key)
	switch {
	case id == doQuitNow:
		return m.interrupt()
	case at == onQuestion:
		return m.answer(id)
	case at == onActions:
		return m.actionsKey(id, key, msg.Text)
	}
	return m.run(id, key, msg.Text)
}

// run does an action of the screen. One that is doNothing is of a key that is
// typed there, if it takes text.
func (m *model) run(id actionID, key, text string) tea.Cmd {
	switch id {
	case doQuit, doQuitNow:
		return m.interrupt()
	case doActions:
		m.openActions()
		return nil
	}
	switch {
	case m.screen == formScreen:
		return m.formKey(id, key, text)
	case m.screen == fileScreen:
		return m.fileKey(id, key, text)
	case m.screen == backupScreen:
		return m.backupKey(id, key, text)
	case m.panel != nil:
		return m.panelKey(id)
	case m.filtering:
		m.filterKey(id, key, text)
		return nil
	}
	if m.screen == accountScreen {
		switch id {
		case doFilter, doAccounts, doActivity, doStatus, doNextScreen, doPreviousScreen:
			// While a password is put back, which may ask, nothing else starts.
			if m.account.using {
				return nil
			}
			m.leaveAccount()
			if id == doFilter {
				// That of the accounts, also from an entry of the activity.
				m.openTab(listScreen)
			}
		}
	}
	switch id {
	case doRead:
		// An open account that was not read is read again after the store.
		return tea.Batch(m.loadAccounts(), m.rearrange(), m.loadActivity())
	case doAccounts, doActivity, doStatus:
		return m.openTab(tabScreens[id])
	case doNextScreen, doPreviousScreen:
		step := 1
		if id == doPreviousScreen {
			step = len(tabs) - 1
		}
		at := slices.IndexFunc(tabs[:], func(tab actionID) bool { return tabScreens[tab] == m.screen })
		return m.openTab(tabScreens[tabs[(at+step)%len(tabs)]])
	case doBack:
		m.back()
		return nil
	}
	switch m.screen {
	case accountScreen:
		return m.accountKey(id)
	case activityScreen:
		return m.activityKey(id)
	case statusScreen:
		if delta, ok := moves(id, m.bodyRows()); ok {
			m.scroll = clamp(clamp(m.scroll, 0, m.maxScroll())+delta, 0, m.maxScroll())
		}
		return nil
	}
	return m.listKey(id)
}

func (m *model) filterKey(id actionID, key, text string) {
	if delta, ok := moves(id, 1); ok {
		m.move(delta)
		return
	}
	switch id {
	case doKeepFilter:
		m.filtering = false
	case doBack:
		m.filtering = false
		m.setFilter(lineInput{})
	case doNothing:
		m.editFilter(key, text)
	}
}

func (m *model) listKey(id actionID) tea.Cmd {
	if delta, ok := moves(id, m.listLayout().rows); ok {
		m.move(delta)
		return nil
	}
	switch id {
	case doPreviousPart, doNextPart:
		m.stepPart(id)
		return nil
	case doFilter:
		m.filtering = true
	case doAdd:
		return m.openForm(nil)
	case doImport:
		m.openFile()
	case doBackup:
		m.openBackup()
	}
	shown := m.visible()
	if len(shown) == 0 {
		return nil
	}
	a := shown[m.cursor]
	m.chosen = m.chosen || catalog[id].item
	switch id {
	case doEdit:
		return m.openForm(&a)
	case doRemove:
		m.askRemove(a)
	case doOpen:
		return m.openAccount(a)
	case doSignIn, doFillOptions:
		return m.fillKey(id, a)
	case doCopyUsername, doCopyPassword, doCopyCode:
		return m.reveal(a.Alias, copies[id], time.Time{}, false)
	}
	return nil
}

// interrupt quits, and asks first where a form would lose what was typed, or a
// list of a file what was chosen.
func (m *model) interrupt() tea.Cmd {
	f := m.form
	discard := ""
	switch {
	case f != nil && f.changed():
		discard = "the form"
	case m.fileView != nil && m.fileView.phase == fileList && m.fileView.list.changed():
		discard = "the choices"
	}
	if discard == "" || m.ask != nil && m.ask.quit {
		return m.quit()
	}
	var cmd tea.Cmd
	// A question of a save is answered no, so that nothing is saved unasked.
	if m.ask != nil && m.ask.no != nil {
		cmd = m.ask.no()
	}
	if f != nil && f.saving {
		f.cancel()
	}
	m.ask = &question{text: "Quit and discard " + discard + "?", yes: m.quit, quit: true}
	return cmd
}

// answer takes y or n for the question. A question that is not all in view is
// not answered yes, and n then does what esc does.
func (m *model) answer(id actionID) tea.Cmd {
	q := m.ask
	switch {
	case id == doYes && m.readable():
		m.ask = nil
		return q.yes()
	case id == doNo && q.n != nil && m.readable():
		m.ask = nil
		return q.n()
	case id == doNo || id == doBack:
		m.ask = nil
		if q.no != nil {
			return q.no()
		}
	}
	return nil
}

// awaitingChecks reports that the screen waits for the checks, which run
// unwatched elsewhere.
func (m *model) awaitingChecks() bool { return m.checking && m.screen == statusScreen }

// escCancels reports that esc cancels what runs, as back does, and neither goes
// back nor closes what is over the screen.
func (m *model) escCancels() bool {
	return m.place()&onScreens != 0 && (m.revealing != nil && !m.revealing.cancelled ||
		m.filling != nil && !m.filling.cancelled || m.reading || m.awaitingChecks())
}

// back cancels what runs and is waited for, else goes back, else clears the
// filter.
func (m *model) back() {
	switch {
	case m.revealing != nil && !m.revealing.cancelled:
		m.revealing.cancelled = true
		m.revealing.cancel()
	case m.filling != nil && !m.filling.cancelled:
		m.filling.cancelled = true
		m.filling.cancel()
	case m.reading:
		m.stopRead()
		m.message = "Cancelled"
	case m.awaitingChecks():
		m.stopChecks()
		m.message = "Cancelled"
	case m.screen == statusScreen:
		m.screen, m.scroll = listScreen, 0
	case m.screen == accountScreen:
		m.leaveAccount()
	case m.screen == activityScreen && m.log.filter.text == "":
		m.screen = listScreen
	default:
		m.setFilter(lineInput{})
	}
}

// visible is the accounts that the filter keeps, by name, username, and site,
// and by the setting for agents as a whole word, since a part of "allow" would
// keep nearly all.
func (m *model) visible() []vault.AccountSummary {
	if m.filter.text == "" {
		return m.accounts
	}
	var kept []vault.AccountSummary
	for _, a := range m.accounts {
		if m.keeps(a) {
			kept = append(kept, a)
		}
	}
	return kept
}

// keeps reports that the filter keeps a. It keeps the open account, whose row
// the list must have beside it.
func (m *model) keeps(a vault.AccountSummary) bool {
	if m.account != nil && m.account.alias == a.Alias {
		return true
	}
	want := strings.ToLower(m.filter.text)
	return want == a.Agents || slices.ContainsFunc(append([]string{a.Alias, username(a)}, a.Origins...), func(text string) bool {
		return strings.Contains(strings.ToLower(text), want)
	})
}

func (m *model) editFilter(key, text string) {
	line := m.currentFilter()
	if _, changed := line.edit(key, text); changed {
		m.setFilter(line)
	} else if m.screen == activityScreen {
		m.log.filter = line
	} else {
		m.filter = line
	}
}

func (m *model) setFilter(line lineInput) {
	if m.screen == activityScreen {
		m.log.filter = line
		m.moveActivity(0)
		return
	}
	if line.text != m.filter.text {
		m.moved()
	}
	m.filter = line
	m.reselect()
}

// reselect keeps the selection on the same account, or near its row if the
// account is not shown.
func (m *model) reselect() {
	shown := m.visible()
	if i := slices.IndexFunc(shown, func(a vault.AccountSummary) bool { return a.Alias == m.alias }); i >= 0 {
		m.cursor = i
		return
	}
	m.cursor = clamp(m.cursor, 0, max(0, len(shown)-1))
	if len(shown) > 0 {
		m.alias = shown[m.cursor].Alias
	}
}

func (m *model) move(delta int) {
	if m.screen == activityScreen {
		m.moveActivity(delta)
		return
	}
	if len(m.visible()) > 0 {
		m.selectRow(m.stepLines(delta))
	}
}

// tabsFor is the open tabs a person may fill a on.
func (m *model) tabsFor(a vault.AccountSummary) []fill.Page {
	var fit []fill.Page
	for _, page := range m.browser.Pages {
		if o, err := origin.Normalize(page.URL); err == nil && a.Fit(o, true).Allowed() {
			fit = append(fit, page)
		}
	}
	return fit
}

func username(a vault.AccountSummary) string {
	if a.UsernameFromCommand {
		return "from a command"
	}
	return a.Username
}

// scrollOffset keeps a selection visible with a little context, moving the
// window only when the selection approaches an edge.
func scrollOffset(offset, selected, total, rows int) int {
	rows = max(1, rows)
	if total <= rows {
		return 0
	}
	margin := min(2, (rows-1)/2)
	if selected-margin < offset {
		offset = selected - margin
	}
	if selected+margin >= offset+rows {
		offset = selected + margin - rows + 1
	}
	return clamp(offset, 0, total-rows)
}

func (m *model) clampScroll() {
	rows := m.listLayout().rows
	lines := m.listLines()
	m.offset = scrollOffset(m.offset, slices.Index(lines, m.cursor), len(lines), rows)
	m.log.offset = scrollOffset(m.log.offset, m.log.cursor, len(m.visibleActivity()), m.activityLayout().rows)
}

func clamp(value, low, high int) int {
	return min(max(value, low), high)
}
