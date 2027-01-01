package tui

// The view of a file that accounts are read from: an export of another password
// manager, or a backup. What is compared, asked, and written is the client's;
// the view holds no value of the file.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// File is a file that was read. Whoever drops it drops what it holds.
type File interface {
	// Backup reports a backup, whose entries take its passphrase.
	Backup() bool
	// Entries says what the file holds beside the store, and writes nothing. A
	// wrong passphrase is a *PassphraseError.
	Entries(ctx context.Context, passphrase string) (Entries, error)
	// Write writes the taken entries, by their place in Entries, and says what it
	// did. agents is the setting for agents of those that an import adds. It may
	// ask the person a question. Once ctx ends it writes no further account.
	Write(ctx context.Context, taken []int, agents string, ask Ask) (string, error)
}

// PassphraseError is a passphrase that did not open a backup.
type PassphraseError struct{ Err error }

func (e *PassphraseError) Error() string { return e.Err.Error() }
func (e *PassphraseError) Unwrap() error { return e.Err }

// State is what an entry of a file is beside the store.
type State int

// The states, in the order they are listed: the ones that need a decision first.
const (
	StateDifferent State = iota
	StateNew
	StateHere
	StateSkipped
)

var stateWords = map[State]string{
	StateDifferent: "different",
	StateNew:       "new",
	StateHere:      "already here",
	StateSkipped:   "skipped",
}

// Entry is an account of a file. It holds no value.
type Entry struct {
	Name, Username string
	Sites          []string
	State          State
	// Notes say which values differ, why it is skipped, and what else there is to
	// know.
	Notes        []string
	Commands     bool   // it runs commands on this computer
	LosesPasskey string // the relying party of the passkey here that taking it loses
}

// takeable reports whether the person decides if the entry is written.
func (e Entry) takeable() bool { return e.State == StateNew || e.State == StateDifferent }

// Entries are what a file holds.
type Entries struct {
	Entries []Entry
	LeftOut string // what of the file is no entry
	// Agents is the setting for agents of what an import adds, empty where each
	// account keeps its own.
	Agents string
}

// listed is the entries of a file as they are listed, and what was chosen.
type listed struct {
	entries []Entry // sorted by state
	places  []int   // of each in what the client gave
	search  []string
	taken   []bool
	shown   []int // what the filter keeps
	widths  []int // of the columns, to hold every row
	leftOut string
	agents  string // empty for a backup
	first   string // agents at first
}

// newListed prepares the entries, off the update loop, since there may be many.
func newListed(in Entries) *listed {
	l := &listed{places: make([]int, len(in.Entries)), leftOut: in.LeftOut, agents: in.Agents, first: in.Agents}
	for i := range l.places {
		l.places[i] = i
	}
	slices.SortStableFunc(l.places, func(a, b int) int { return int(in.Entries[a].State - in.Entries[b].State) })
	l.widths = make([]int, len(entryColumns))
	for i, c := range entryColumns {
		l.widths[i] = ansi.StringWidth(c.title)
	}
	for _, at := range l.places {
		e := in.Entries[at]
		l.entries = append(l.entries, e)
		l.search = append(l.search, strings.ToLower(e.Name+"\x00"+e.Username+"\x00"+strings.Join(e.Sites, "\x00")))
		l.taken = append(l.taken, e.State == StateNew)
		for i, cell := range l.cells(len(l.entries)-1, theme{}) {
			l.widths[i] = max(l.widths[i], min(spansWidth(cell), entryColumns[i].max))
		}
	}
	// Room for what a row can come to say.
	l.widths[takeColumn] = 3
	l.filtered("")
	return l
}

func (l *listed) filtered(text string) {
	text = strings.ToLower(text)
	l.shown = l.shown[:0]
	for i, s := range l.search {
		if strings.Contains(s, text) {
			l.shown = append(l.shown, i)
		}
	}
}

// changed reports that a choice is not what it was at first.
func (l *listed) changed() bool {
	if l.agents != l.first {
		return true
	}
	for i, e := range l.entries {
		if l.taken[i] != (e.State == StateNew) {
			return true
		}
	}
	return false
}

// count is the entries that are taken, new ones and different ones.
func (l *listed) count() (added, changed int) {
	for i, e := range l.entries {
		switch {
		case !l.taken[i]:
		case e.State == StateNew:
			added++
		default:
			changed++
		}
	}
	return added, changed
}

var entryColumns = []column{
	{title: "TAKE", max: 4},
	{title: "NAME", max: 32, soft: 24},
	{title: "USERNAME", min: 10, max: 24, rank: 1},
	{title: "SITE", min: 8, max: 40, soft: 22, rank: 2, stays: true},
	{title: "STATE", max: 12},
	{title: "RUNS", max: 10, rank: 3},
}

const (
	takeColumn       = 0
	entrySiteColumn  = 3
	narrowList       = 40 // below, a row is its mark, name, and state
	commandsMark     = "▲ "
	detailNoteLines  = 2
	detailWhoAndGaps = 2 // the blank line above the detail, and who it is
)

func (l *listed) cells(i int, t theme) [][]span {
	e := l.entries[i]
	mark := ""
	switch {
	case l.taken != nil && i < len(l.taken) && l.taken[i]:
		mark = "[x]"
	case e.takeable():
		mark = "[ ]"
	}
	var runs []span
	if e.Commands {
		runs = []span{{commandsMark, t.warning}, {"commands", t.muted}}
	}
	return [][]span{
		{{mark, t.text}},
		{{e.Name, t.text}},
		{{e.Username, t.text}},
		{{strings.Join(e.Sites, ", "), t.muted}},
		{{stateWords[e.State], t.text}},
		runs,
	}
}

type filePhase int

const (
	filePath filePhase = iota
	fileReading
	filePassphrase
	fileOpening
	fileList
	fileWriting
)

// fileView reads a file, lists it, and writes what is taken. It holds the only
// typed passphrase and the only reference to the file, and is dropped when it is
// left.
type fileView struct {
	run        int
	phase      filePhase
	path       lineInput
	passphrase lineInput
	file       File
	list       *listed
	cancel     context.CancelFunc

	cursor, offset    int // of the list
	filter            lineInput
	filtering, detail bool
	stopping          bool
}

type (
	fileOpenedMsg struct {
		run  int
		file File
		list *listed // nil for a backup, which takes its passphrase first
		err  error
	}
	fileListedMsg struct {
		run  int
		list *listed
		err  error
	}
	fileWrittenMsg struct {
		run  int
		line string
		err  error
	}
)

func (m *model) openFile() {
	m.files++
	m.fileView, m.screen, m.scroll = &fileView{run: m.files}, fileScreen, 0
}

// leaveFile drops the view, with its passphrase and the contents of the file.
func (m *model) leaveFile() {
	f := m.fileView
	if f == nil {
		return
	}
	if f.cancel != nil {
		f.cancel()
	}
	m.fileView, m.ask = nil, nil
	if m.screen == fileScreen || m.screen == helpScreen {
		m.screen, m.scroll = listScreen, 0
	}
}

// fileFor is the view that waits for the answer numbered run, in phase.
func (m *model) fileFor(run int, phase filePhase) *fileView {
	if f := m.fileView; f != nil && f.run == run && f.phase == phase {
		return f
	}
	return nil
}

// begin gives the view a context for what it now waits for.
func (f *fileView) begin(parent context.Context, phase filePhase) context.Context {
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	f.phase, f.cancel = phase, cancel
	return ctx
}

func (m *model) readFile() tea.Cmd {
	f := m.fileView
	ctx, client, run, path := f.begin(m.ctx, fileReading), m.client, f.run, f.path.text
	// Not awaited: a pipe that nothing writes to must not keep acred from ending.
	return tea.Batch(func() tea.Msg {
		file, err := client.OpenFile(ctx, path)
		msg := fileOpenedMsg{run: run, file: file, err: err}
		if err == nil && !file.Backup() {
			var entries Entries
			if entries, msg.err = file.Entries(ctx, ""); msg.err == nil {
				msg.list = newListed(entries)
			}
		}
		return msg
	}, m.spin())
}

func (m *model) fileOpened(msg fileOpenedMsg) {
	f := m.fileFor(msg.run, fileReading)
	switch {
	case f == nil:
	case msg.err != nil:
		f.phase, m.failed = filePath, msg.err
	case msg.list == nil:
		f.phase, f.file = filePassphrase, msg.file
	default:
		f.phase, f.file, f.list = fileList, msg.file, msg.list
	}
}

func (m *model) openBackupFile() tea.Cmd {
	f := m.fileView
	ctx, run, file, passphrase := f.begin(m.ctx, fileOpening), f.run, f.file, f.passphrase.text
	f.passphrase = lineInput{}
	return tea.Batch(func() tea.Msg {
		entries, err := file.Entries(ctx, passphrase)
		msg := fileListedMsg{run: run, err: err}
		if err == nil {
			msg.list = newListed(entries)
		}
		return msg
	}, m.spin())
}

func (m *model) fileListed(msg fileListedMsg) {
	f := m.fileFor(msg.run, fileOpening)
	if f == nil {
		return
	}
	var wrong *PassphraseError
	switch {
	case errors.As(msg.err, &wrong):
		f.phase, m.failed = filePassphrase, msg.err
	case msg.err != nil:
		f.phase, f.file, m.failed = filePath, nil, msg.err
	default:
		f.phase, f.list = fileList, msg.list
	}
}

// askWrite asks the one question before anything is written.
func (m *model) askWrite() {
	l := m.fileView.list
	added, changed := l.count()
	if added+changed == 0 {
		m.message = "Nothing is taken"
		return
	}
	var does []string
	if added > 0 {
		word := "accounts"
		if added == 1 {
			word = "account"
		}
		does = append(does, fmt.Sprintf("Add %d %s", added, word))
	}
	switch {
	case changed == 0:
	case added > 0:
		does = append(does, fmt.Sprintf("change %d", changed))
	case changed == 1:
		does = append(does, "Change 1 account")
	default:
		does = append(does, fmt.Sprintf("Change %d accounts", changed))
	}
	text := strings.Join(does, " and ") + "?"
	var lost []string
	for i, e := range l.entries {
		if l.taken[i] && e.LosesPasskey != "" {
			lost = append(lost, " The passkey of "+e.Name+" for "+e.LosesPasskey+" here is lost.")
		}
	}
	// So many names would leave a question that no window shows whole.
	if len(lost) > 3 {
		lost = []string{fmt.Sprintf(" %d passkeys here are lost.", len(lost))}
	}
	text += strings.Join(lost, "")
	m.ask = &question{text: text, yes: m.writeFile}
}

func (m *model) writeFile() tea.Cmd {
	f := m.fileView
	var taken []int
	for i, yes := range f.list.taken {
		if yes {
			taken = append(taken, f.list.places[i])
		}
	}
	slices.Sort(taken)
	ctx, run, file, agents := f.begin(m.ctx, fileWriting), f.run, f.file, f.list.agents
	f.detail, f.filtering = false, false
	live := func() bool { return m.fileView == f && f.phase == fileWriting }
	return tea.Batch(m.asking(live, func() {}, func(ask Ask) tea.Msg {
		line, err := file.Write(ctx, taken, agents, ask)
		return fileWrittenMsg{run, line, err}
	}), m.spin())
}

// written leaves the view for the accounts, which are read again.
func (m *model) written(msg fileWrittenMsg) tea.Cmd {
	if m.fileFor(msg.run, fileWriting) == nil {
		return nil
	}
	m.leaveFile()
	m.done, m.failed, m.whole = msg.line, msg.err, true
	m.filter = lineInput{}
	return m.readAgain()
}

// fileRows is the entries that are in view, and whether the detail is drawn
// below them and the line of what is left out above.
func (m *model) fileRows() (rows int, detail, leftOut bool) {
	rows = m.bodyRows() - 2 // the title and the table header
	if m.gap() {
		rows--
	}
	if l := m.fileView.list; l != nil && l.leftOut != "" && rows > 3 {
		rows, leftOut = rows-1, true
	}
	if rows >= 9 {
		rows, detail = rows-detailWhoAndGaps-detailNoteLines, true
	}
	return max(1, rows), detail, leftOut
}

func (m *model) moveFile(delta int) {
	f := m.fileView
	f.cursor = clamp(f.cursor+delta, 0, max(0, len(f.list.shown)-1))
	rows, _, _ := m.fileRows()
	f.offset = scrollOffset(f.offset, f.cursor, len(f.list.shown), rows)
}

// selected is the entry at the cursor, by its place in the list, or -1.
func (f *fileView) selected() int {
	if f.cursor >= len(f.list.shown) {
		return -1
	}
	return f.list.shown[f.cursor]
}

func (m *model) filterFile(key, text string) {
	f := m.fileView
	line := f.filter
	_, changed := line.edit(key, text)
	f.filter = line
	if changed {
		f.list.filtered(line.text)
		f.cursor, f.offset = 0, 0
	}
}

func (m *model) fileKey(key, text string) tea.Cmd {
	f := m.fileView
	switch f.phase {
	case filePath, filePassphrase:
		input := &f.path
		if f.phase == filePassphrase {
			input = &f.passphrase
		}
		switch {
		case key == "esc":
			m.leaveFile()
		case key != "enter":
			input.edit(key, text)
		case f.phase == filePassphrase:
			return m.openBackupFile()
		case f.path.text != "":
			return m.readFile()
		}
		return nil
	case fileReading, fileOpening:
		if key == "esc" {
			m.leaveFile()
			m.message = "Cancelled"
		}
		return nil
	case fileWriting:
		if key == "esc" {
			f.stopping = true
			f.cancel()
		}
		return nil
	}
	return m.fileListKey(key, text)
}

func (m *model) fileListKey(key, text string) tea.Cmd {
	f := m.fileView
	if f.filtering {
		switch key {
		case "enter":
			f.filtering = false
		case "esc":
			f.filtering = false
			f.filter, f.cursor, f.offset = lineInput{}, 0, 0
			f.list.filtered("")
		case "down", "ctrl+n":
			m.moveFile(1)
		case "up", "ctrl+p":
			m.moveFile(-1)
		default:
			m.filterFile(key, text)
		}
		return nil
	}
	if f.detail {
		if delta, ok := listMove(key, m.pageRows()); ok {
			limit := max(0, len(m.detailLines())-m.pageRows())
			m.scroll = clamp(clamp(m.scroll, 0, limit)+delta, 0, limit)
			return nil
		}
		switch key {
		case "esc", "enter":
			f.detail, m.scroll = false, 0
			return nil
		case "space", "ctrl+t", "ctrl+s", "q", "?":
		default:
			return nil
		}
	}
	rows, _, _ := m.fileRows()
	if delta, ok := listMove(key, rows); ok {
		m.moveFile(delta)
		return nil
	}
	switch key {
	case "space":
		if i := f.selected(); i >= 0 && f.list.entries[i].takeable() {
			f.list.taken[i] = !f.list.taken[i]
		}
	case "ctrl+t":
		if f.list.agents != "" {
			f.list.agents = after([]string{"deny", "confirm", "allow"}, f.list.agents)
		}
	case "ctrl+s":
		m.askWrite()
	case "enter":
		if f.selected() >= 0 {
			f.detail, m.scroll = true, 0
		}
	case "/":
		f.filtering = true
	case "?":
		m.helpFrom, m.screen, m.scroll = fileScreen, helpScreen, 0
	case "q":
		return m.interrupt()
	case "esc":
		switch {
		case f.filter.text != "":
			f.filter, f.cursor, f.offset = lineInput{}, 0, 0
			f.list.filtered("")
		case f.list.changed():
			m.ask = &question{text: "Discard the choices?", yes: func() tea.Cmd { m.leaveFile(); return nil }}
		default:
			m.leaveFile()
		}
	}
	return nil
}

func (m *model) pasteFile(content string) {
	f := m.fileView
	line, single := oneLine(content)
	input := &f.path
	switch {
	case f.phase == filePassphrase:
		input = &f.passphrase
	case f.phase == fileList && f.filtering:
		line, _, _ = strings.Cut(line, "\n")
		m.filterFile("", line)
		return
	case f.phase != filePath:
		return
	}
	if !single {
		m.message = "Nothing pasted: it has several lines"
		return
	}
	input.edit("", line)
}

// bullets is a typed passphrase as it is drawn, whatever its length.
func bullets(l lineInput) string {
	if l.text == "" {
		return cursorMark
	}
	return "••••••••" + cursorMark
}

// promptRows is a label and what is typed at it, its end in view.
func (m *model) promptRows(title, label, value string) []string {
	t := m.theme
	rows := []string{fitSpans([]span{{" ", style{}}, {title, t.strong}}, m.width, style{})}
	if m.gap() {
		rows = append(rows, "")
	}
	room := max(1, m.width-len(label)-6)
	return append(rows, fitSpans([]span{{" ", style{}}, {"▎", t.marker}, {" ", style{}}, {label, t.muted},
		{"  ", style{}}, {truncateLeft(value, room), t.text}}, m.width, t.selected))
}

// pathLabel says whose computer a path is on.
func (m *model) pathLabel() string {
	if host := m.options.SSHHost; host != "" && m.width >= narrowList {
		return "File on " + host
	}
	return "File"
}

func (m *model) fileBody() []string {
	f := m.fileView
	switch f.phase {
	case filePath, fileReading:
		return m.promptRows("import or restore", m.pathLabel(), f.path.view(cursorMark))
	case filePassphrase, fileOpening:
		return m.promptRows("restore", "Passphrase", bullets(f.passphrase))
	}
	if f.detail {
		return m.pageBody(f.list.entries[f.selected()].Name, m.detailLines())
	}
	return m.entryList()
}

func (m *model) entryList() []string {
	t, f := m.theme, m.fileView
	l := f.list
	rowsInView, detail, leftOut := m.fileRows()
	verb := "restore"
	if l.agents != "" {
		verb = "import"
	}
	added, changed := l.count()
	title := []span{{" ", style{}}, {verb, t.strong}, {fmt.Sprintf("  %d/%d taken", added+changed, len(l.entries)), t.muted}}
	if m.width < narrowList {
		// The setting that ctrl+t changes stays in view.
		title = []span{{" ", style{}}, {fmt.Sprintf("%d/%d", added+changed, len(l.entries)), t.muted}}
		if l.agents == "" {
			title = append(title, span{" taken", t.muted})
		}
	}
	if l.agents != "" {
		title = append(title, span{" · agents " + l.agents, t.text})
	}
	if f.filter.text != "" {
		title = append(title, span{fmt.Sprintf("  %d/%d  /%s", len(l.shown), len(l.entries), f.filter.text), t.muted})
	}
	title = append(title, span{"  " + f.path.text, t.faint})
	rows := []string{fitSpans(title, m.width, style{})}
	if m.gap() {
		rows = append(rows, "")
	}
	if leftOut {
		rows = append(rows, fitSpans([]span{{" ", style{}}, {"▲ ", t.warning}, {l.leftOut, t.text}}, m.width, style{}))
	}
	switch {
	case len(l.entries) == 0:
		return append(rows, m.emptyRow(span{"No logins", t.muted}))
	case len(l.shown) == 0:
		return append(rows, m.emptyRow(span{"No account matches", t.muted}))
	}

	// Sized for every row, without going through them again.
	widest := make([][]span, len(l.widths))
	for i, w := range l.widths {
		widest[i] = []span{{strings.Repeat("x", w), style{}}}
	}
	columns := entryColumns
	if !slices.ContainsFunc(l.entries, func(e Entry) bool { return e.Commands }) {
		columns = columns[:len(columns)-1]
		widest = widest[:len(columns)]
	}
	tb := newTable(columns, [][][]span{widest}, m.width)
	narrow := m.width < narrowList
	if !narrow {
		rows = append(rows, tb.header(t, m.width))
	} else {
		rowsInView++
	}
	offset := scrollOffset(f.offset, f.cursor, len(l.shown), rowsInView)
	for n := offset; n < min(len(l.shown), offset+rowsInView); n++ {
		i := l.shown[n]
		fill, marker := style{}, span{" ", style{}}
		if n == f.cursor {
			fill, marker = t.selected, span{"▎", t.marker}
		}
		cells := l.cells(i, t)
		if narrow {
			rows = append(rows, m.narrowRow(l, i, cells, marker, fill))
			continue
		}
		tb.shortenSites([][][]span{cells}, entrySiteColumn)
		rows = append(rows, tb.row(cells[:len(columns)], fill, marker, m.width))
	}
	if !detail {
		return rows
	}
	for range rowsInView - min(rowsInView, len(l.shown)-offset) {
		rows = append(rows, "")
	}
	e := l.entries[f.selected()]
	who := []span{{" ", style{}}, {e.Name, t.strong}, {"  ", style{}}}
	if e.Username != "" {
		who = append(who, span{e.Username + " · ", t.muted})
	}
	who = append(who, span{strings.Join(e.Sites, ", "), t.muted})
	rows = append(rows, "", fitSpans(who, m.width, style{}))
	var notes []string
	for _, note := range e.Notes {
		// A file may give an entry very many, and no more than these are drawn.
		if len(notes) > detailNoteLines {
			break
		}
		notes = append(notes, m.wrapped(1, note, t.muted)...)
	}
	if len(notes) > detailNoteLines {
		notes = append(notes[:detailNoteLines-1], fitSpans([]span{{" … ", t.muted}, {"enter", t.key},
			{" shows all", t.muted}}, m.width, style{}))
	}
	return append(rows, notes...)
}

// narrowRow is an entry where a window has no room for columns: the commands
// mark, the name, and what it is.
func (m *model) narrowRow(l *listed, i int, cells [][]span, marker span, fill style) string {
	t := m.theme
	e := l.entries[i]
	state := stateWords[e.State]
	head := []span{{" ", style{}}, marker, {fmt.Sprintf("%-3s ", cells[takeColumn][0].text), t.text}}
	if e.Commands {
		head = append(head, span{"▲", t.warning})
	}
	room := max(1, m.width-spansWidth(head)-len(state)-1)
	name := ansi.Truncate(displayText(e.Name), room, "…")
	head = append(head, span{name, t.text}, span{strings.Repeat(" ", max(0, room-ansi.StringWidth(name))+1), style{}})
	return fitSpans(append(head, span{state, t.muted}), m.width, fill)
}

// detailLines is all that is known of the selected entry.
func (m *model) detailLines() []string {
	t, f := m.theme, m.fileView
	i := f.selected()
	e := f.list.entries[i]
	state := stateWords[e.State]
	switch {
	case f.list.taken[i]:
		state += " · taken"
	case e.takeable():
		state += " · left"
	}
	// What there is to know first, which a small window shows.
	rows := m.wrapped(3, state, t.strong)
	for _, note := range e.Notes {
		rows = append(rows, m.wrapped(3, note, t.text)...)
	}
	if e.Username != "" {
		rows = append(rows, m.wrapped(3, e.Username, t.text)...)
	}
	for _, site := range e.Sites {
		rows = append(rows, m.wrapped(3, site, t.muted)...)
	}
	if e.Commands && !slices.Contains(e.Notes, "runs commands on this computer") {
		rows = append(rows, m.wrapped(3, "runs commands on this computer", t.text)...)
	}
	return rows
}

// fileBusy is what the view waits for, if anything.
func (m *model) fileBusy() string {
	f := m.fileView
	switch {
	case m.screen != fileScreen:
	case f.phase == fileReading:
		return "Reading the file…"
	case f.phase == fileOpening:
		return "Opening the backup…"
	case f.phase == fileWriting && f.stopping:
		return "Stopping…"
	case f.phase == fileWriting:
		return "Saving…"
	}
	return ""
}

func (m *model) fileHelp() []span {
	f := m.fileView
	switch {
	case f.phase == filePath || f.phase == filePassphrase:
		return m.keys("enter", "read", "esc", "back")
	case f.phase == fileReading || f.phase == fileOpening:
		return m.keys("esc", "cancel")
	case f.phase == fileWriting:
		return m.keys("esc", "stop")
	case f.detail:
		return m.keys("space", "take", "esc", "back")
	}
	pairs := []string{"space", "take"}
	if f.list.agents != "" {
		pairs = append(pairs, "ctrl+t", "agents")
	}
	pairs = append(pairs, "ctrl+s", "write", "enter", "detail", "esc", "back")
	if spansWidth(m.keys(pairs...)) > m.width-2 {
		return m.keys("ctrl+s", "write", "?", "help")
	}
	return m.keys(pairs...)
}

// keys draws keys and what they do, by pairs.
func (m *model) keys(pairs ...string) []span {
	t := m.theme
	var spans []span
	for i := 0; i+1 < len(pairs); i += 2 {
		if spans != nil {
			spans = append(spans, span{"  ", style{}})
		}
		spans = append(spans, span{pairs[i], t.key}, span{" " + pairs[i+1], t.muted})
	}
	return spans
}
