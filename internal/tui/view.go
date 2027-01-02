package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// View draws the screen, no row wider than the window.
func (m *model) View() tea.View {
	var body, notice []string
	over := false // the notice covers the status line
	left, height := m.statusLeft(), m.bodyRows()
	// What the account says is read whole: where it was copied, and why not. The
	// account is drawn above it, so that it covers no part of a shown value.
	long := m.screen == accountScreen && !m.filtering && m.revealing == nil &&
		(m.failed != nil || m.done != "" || m.copied != nil) ||
		m.screen == formScreen && (m.failed != nil || m.message != "") ||
		(m.screen == fileScreen || m.screen == backupScreen) && (m.failed != nil || m.message != "") ||
		m.whole && (m.failed != nil || m.done != "")
	if (long || m.ask != nil) && spansWidth(left) > m.width-1 {
		// A result takes the status line too, where the rows above it are too few.
		room := height
		if m.whole && m.ask == nil {
			room = m.height - len(m.aboveBody())
		}
		notice, left = m.notice(room, left), nil
		over = len(notice) > height
		height = max(0, height-len(notice))
		// The question is cut, and takes no yes.
		if m.ask != nil && !m.readable() {
			left = []span{{" ▲ ", m.theme.warning}, {"Window too small · ", m.theme.text}, {"n", m.theme.key}}
		}
	}
	switch m.screen {
	case statusScreen:
		body = m.pageBody("status", m.statusLines())
	case helpScreen:
		body = m.pageBody("keyboard shortcuts", m.helpLines())
	case accountScreen:
		if m.panel == nil {
			body = m.accountBody(height)
			break
		}
		// Above the panel, so that it covers no part of a shown value.
		body = m.overPanel(m.accountBody(height-len(m.panelLines(height))-1), height)
	case formScreen:
		body = m.formBody(height)
	case activityScreen:
		body = m.activityBody()
	case fileScreen:
		body = m.fileBody()
	case backupScreen:
		body = m.backupBody()
	default:
		body = m.listBody()
		if m.panel != nil {
			body = m.overPanel(body, m.bodyRows())
		}
	}
	if notice != nil {
		for len(body) < height {
			body = append(body, "")
		}
		body = append(body[:height], notice...)
	}
	rows := append(m.aboveBody(), body...)
	height = max(1, m.height-1)
	if over {
		height = m.height
	}
	rows = rows[:min(len(rows), height)]
	for len(rows) < height {
		rows = append(rows, "")
	}
	if m.height > 1 && !over {
		rows = append(rows, m.statusRow(left))
	}
	view := tea.NewView(strings.Join(rows, "\n"))
	view.AltScreen = true
	if !m.quitting && len(m.options.Resume) > 0 {
		view.ProgramResume = &tea.ProgramResume{Args: m.options.Resume, Dir: m.options.Dir}
	}
	return view
}

// aboveBody is the title, and the blank row below it in a window with room.
func (m *model) aboveBody() []string {
	rows := []string{m.titleRow()}
	if m.gap() {
		rows = append(rows, "")
	}
	return rows
}

func (m *model) gap() bool { return m.height >= 16 }

// bodyRows is the rows between the title and the status line.
func (m *model) bodyRows() int {
	rows := m.height - 2
	if m.gap() {
		rows--
	}
	return max(1, rows)
}

// notice is a status that is wider than its line, wrapped, in at most height
// rows.
func (m *model) notice(height int, status []span) []string {
	var text strings.Builder
	for _, part := range status[1:] {
		text.WriteString(part.text)
	}
	var lines []string
	for i, line := range wrapWords(displayText(text.String()), max(1, m.width-4)) {
		mark := span{"   ", style{}}
		if i == 0 {
			mark = status[0]
		}
		lines = append(lines, fitSpans([]span{mark, {line, m.theme.text}}, m.width, style{}))
	}
	return lines[:min(len(lines), height)]
}

// readable reports that the whole question is drawn.
func (m *model) readable() bool {
	left := m.statusLeft()
	return spansWidth(left) <= m.width-1 || len(m.notice(1<<20, left)) <= m.bodyRows()
}

// listLayout describes the rows of the list below its title.
type listLayout struct {
	gap    bool // blank row between the screen title and the table
	rows   int  // visible table rows
	detail bool // a blank row and two detail rows follow the table
}

func (m *model) listLayout() listLayout {
	available := m.height - 4 // title, status, screen title, and table header
	if m.gap() {
		available--
	}
	layout := listLayout{}
	if len(m.unreadable) > 0 {
		available--
	}
	if available >= 10 {
		layout.gap = true
		available--
	}
	if available >= 11 {
		layout.detail = true
		available -= 3
	}
	layout.rows = max(1, available)
	return layout
}

// titleRow names the store and the bound browser on every screen, so that
// nothing goes to one the person cannot see.
func (m *model) titleRow() string {
	t := m.theme
	left := []span{{" ", style{}}, {"acred", t.key}, {"  ", style{}}}
	if m.storeErr != nil {
		left = append(left, span{"✗ ", t.failure})
	}
	left = append(left, span{m.options.Store, t.strong})
	switch {
	case m.tabsErr != nil:
		left = append(left, span{"   ", style{}}, span{"✗ ", t.failure}, span{"browser", t.strong})
	case m.browser.Name != "":
		left = append(left, span{"   ", style{}}, span{m.browser.Name, t.muted})
	}
	var right []span
	if host := m.options.SSHHost; host != "" {
		right = []span{{"ssh " + host, t.muted}, {" ", style{}}}
	}
	return justify(m.width, style{}, left, right)
}

// column describes one table column. When a table is too wide, ranked
// columns give up room, highest rank first: each shrinks to its minimum and
// is then hidden, unless it stays. Unranked columns identify the row and
// shrink last. A column with a soft width is first cut down to it.
type column struct {
	title    string
	min, max int
	soft     int
	rank     int
	stays    bool
}

const columnGap = 3

type table struct {
	columns []column
	widths  []int
}

// newTable sizes columns to their content within width, after the two-cell
// selection marker and the margins on both sides.
func newTable(columns []column, cells [][][]span, width int) table {
	available := width - 4
	widths := make([]int, len(columns))
	for i, c := range columns {
		widths[i] = ansi.StringWidth(c.title)
		for _, row := range cells {
			widths[i] = max(widths[i], spansWidth(row[i]))
		}
		widths[i] = min(widths[i], c.max)
	}
	total := func() int {
		sum, count := 0, 0
		for _, w := range widths {
			if w > 0 {
				sum += w
				count++
			}
		}
		return sum + columnGap*max(0, count-1)
	}
	for i, c := range columns {
		if c.soft > 0 && total() > available {
			widths[i] = max(min(widths[i], c.soft), widths[i]-(total()-available))
		}
	}
	for total() > available {
		pick := -1
		for i, c := range columns {
			if widths[i] > 0 && c.rank > 0 && (!c.stays || widths[i] > c.min) && (pick < 0 || c.rank > columns[pick].rank) {
				pick = i
			}
		}
		if pick < 0 {
			break
		}
		if widths[pick] > columns[pick].min {
			widths[pick] = max(columns[pick].min, widths[pick]-(total()-available))
		} else {
			widths[pick] = 0
		}
	}
	for total() > available {
		widest := 0
		for i, w := range widths {
			if w > widths[widest] {
				widest = i
			}
		}
		if widths[widest] <= 1 {
			break
		}
		widths[widest]--
	}
	return table{columns: columns, widths: widths}
}

// shortenSites takes from each site that is cut the scheme that nearly all have,
// which gives up its room.
func (tb table) shortenSites(cells [][][]span, column int) {
	for _, row := range cells {
		if spansWidth(row[column]) > tb.widths[column] {
			row[column][0].text = strings.ReplaceAll(row[column][0].text, "https://", "")
		}
	}
}

func (tb table) header(t theme, width int) string {
	cells := make([][]span, len(tb.columns))
	for i, c := range tb.columns {
		cells[i] = []span{{c.title, t.faint}}
	}
	return tb.row(cells, style{}, span{" ", style{}}, width)
}

func (tb table) row(cells [][]span, fill style, marker span, width int) string {
	spans := []span{{" ", style{}}, marker, {" ", style{}}}
	var out strings.Builder
	text, used := clipSpans(spans, width, fill)
	out.WriteString(text)
	first := true
	for i, w := range tb.widths {
		if w == 0 {
			continue
		}
		if !first {
			gap := min(columnGap, max(0, width-used))
			out.WriteString(fill.render(strings.Repeat(" ", gap)))
			used += gap
		}
		first = false
		w = min(w, max(0, width-used))
		out.WriteString(fitSpans(cells[i], w, fill))
		used += w
	}
	if used < width {
		out.WriteString(fill.render(strings.Repeat(" ", width-used)))
	}
	return out.String()
}

func (m *model) emptyRow(spans ...span) string {
	return fitSpans(append([]span{{"   ", style{}}}, spans...), m.width, style{})
}

var accountColumns = []column{
	{title: "NAME", max: 32},
	{title: "USERNAME", min: 10, max: 24, rank: 3},
	// At 18, the widest NAME and TAB leave room for AGENTS in 80 columns.
	{title: "SITE", min: 8, max: 40, soft: 18, rank: 1, stays: true},
	{title: "AGENTS", min: 7, max: 7, rank: 2},
	{title: "TAB", max: 10},
}

const siteColumn = 2 // of accountColumns

// tabCell says how many open tabs the account may be filled on.
func (m *model) tabCell(a vault.AccountSummary) []span {
	t := m.theme
	switch {
	case m.tabsErr != nil:
		return []span{{"—", t.faint}}
	case !m.tabsSeen:
		return []span{{"…", t.faint}}
	}
	switch n := len(m.tabsFor(a)); n {
	case 0:
		return nil
	case 1:
		return []span{{"● ", t.success}, {"open", t.muted}}
	default:
		return []span{{"● ", t.success}, {strconv.Itoa(n) + " tabs", t.muted}}
	}
}

// agentsCell is what agents may do with a. The default is faint, so that the
// others stand out.
func (m *model) agentsCell(a vault.AccountSummary) []span {
	if a.Agents == vault.AgentsAllow {
		return []span{{a.Agents, m.theme.faint}}
	}
	return []span{{a.Agents, m.theme.text}}
}

// fieldNames is the fields of a, without the username, which is shown beside them.
func fieldNames(a vault.AccountSummary) string {
	var names []string
	for _, name := range a.Fields {
		if name != "username" {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

var savedBy = map[string]string{
	vault.CreatedViaCLI:       "saved at the terminal",
	vault.CreatedViaMCP:       "saved by an agent",
	vault.CreatedViaExtension: "saved in the browser",
}

// savedText says who saved a, and when.
func savedText(a vault.AccountSummary) string {
	saved := savedBy[a.CreatedVia]
	if saved == "" {
		saved = "saved"
	}
	if !a.SavedAt.IsZero() {
		saved += " · " + a.SavedAt.Local().Format("Jan 2 15:04")
	}
	return saved
}

func (m *model) listBody() []string {
	t := m.theme
	layout := m.listLayout()
	shown := m.visible()

	title := []span{{" ", style{}}, {"accounts", t.strong}}
	switch {
	case m.filter.text != "":
		title = append(title, span{fmt.Sprintf("  %d/%d  /%s", len(shown), len(m.accounts), m.filter.text), t.muted})
	case m.loaded:
		title = append(title, span{fmt.Sprintf("  %d", len(shown)), t.muted})
	}
	rows := []string{fitSpans(title, m.width, style{})}
	if layout.gap {
		rows = append(rows, "")
	}
	if len(m.unreadable) > 0 {
		mark := []span{{" ", style{}}, {"▲ ", t.warning}}
		why := []span{{" · ", t.faint}, {"s", t.key}, {" says why", t.muted}}
		// A long name gives up its room, not the way to what it says.
		what := ansi.Truncate(unreadableText(m.unreadable), max(1, m.width-spansWidth(mark)-spansWidth(why)), "…")
		rows = append(rows, fitSpans(append(append(mark, span{what, t.text}), why...), m.width, style{}))
	}

	switch {
	case !m.loaded && m.reading:
		return append(rows, m.emptyRow(span{"Reading accounts…", t.muted}))
	case !m.loaded:
		return append(rows, m.emptyRow(span{"Accounts not read · ", t.muted}, span{"r", t.key}, span{" to try again", t.muted}))
	case len(m.accounts) == 0 && len(m.unreadable) > 0:
		return rows
	case len(m.accounts) == 0:
		return append(rows, m.emptyRow(span{"No accounts · ", t.muted}, span{"a", t.key}, span{" to add", t.muted}))
	case len(shown) == 0:
		return append(rows, m.emptyRow(span{"No account matches", t.muted}))
	}

	cells := make([][][]span, len(shown))
	for i, a := range shown {
		cells[i] = [][]span{
			{{a.Alias, t.text}},
			{{username(a), t.text}},
			{{strings.Join(a.Origins, ", "), t.muted}},
			m.agentsCell(a),
			m.tabCell(a),
		}
	}
	// Sized for every row, so that columns do not move while scrolling.
	tb := newTable(accountColumns, cells, m.width)
	tb.shortenSites(cells, siteColumn)
	rows = append(rows, tb.header(t, m.width))
	for i := m.offset; i < min(len(cells), m.offset+layout.rows); i++ {
		if i == m.cursor {
			rows = append(rows, tb.row(cells[i], t.selected, span{"▎", t.marker}, m.width))
		} else {
			rows = append(rows, tb.row(cells[i], style{}, span{" ", style{}}, m.width))
		}
	}
	if !layout.detail {
		return rows
	}
	for range layout.rows - min(layout.rows, len(cells)-m.offset) {
		rows = append(rows, "")
	}
	a := shown[m.cursor]
	who := []span{{" ", style{}}, {a.Alias, t.strong}, {"  ", style{}}}
	if name := username(a); name != "" {
		who = append(who, span{name + " · ", t.muted})
	}
	who = append(who, span{strings.Join(a.Origins, ", "), t.muted})
	saved := savedText(a)
	about := []span{{" ", style{}}}
	if fields := fieldNames(a); fields != "" {
		about = append(about, span{fields, t.muted}, span{" · ", t.faint})
	}
	return append(rows, "", fitSpans(who, m.width, style{}),
		fitSpans(append(about, span{saved, t.faint}), m.width, style{}))
}

// unreadableText names what the list leaves out.
func unreadableText(unreadable []vault.Unreadable) string {
	names := make([]string, len(unreadable))
	for i, u := range unreadable {
		switch {
		case u.Token && u.Name != "":
			names[i] = "token " + displayText(u.Name)
		case u.Token:
			names[i] = "a token"
		case u.Name != "":
			names[i] = displayText(u.Name)
		default:
			names[i] = "an account"
		}
	}
	return "cannot read " + strings.Join(names, ", ")
}

// pageRows is the lines of the status or help screen that are in view.
func (m *model) pageRows() int {
	rows := m.height - 4 // title, status, screen title, and the blank below it
	if m.gap() {
		rows--
	}
	return max(1, rows)
}

func (m *model) pageLines() []string {
	switch m.screen {
	case statusScreen:
		return m.statusLines()
	case helpScreen:
		return m.helpLines()
	}
	return nil
}

func (m *model) maxScroll() int {
	return max(0, len(m.pageLines())-m.pageRows())
}

func (m *model) pageBody(name string, lines []string) []string {
	title := []span{{" ", style{}}, {name, m.theme.strong}}
	scroll := clamp(m.scroll, 0, max(0, len(lines)-m.pageRows()))
	rows := []string{fitSpans(title, m.width, style{}), ""}
	return append(rows, lines[scroll:min(len(lines), scroll+m.pageRows())]...)
}

// wrapWords splits text into rows no wider than width cells, after a space or
// else inside a word too long for a row, so that a command in a fix is not
// broken at its hyphens. A space where it splits is dropped.
func wrapWords(text string, width int) []string {
	var rows []string
	for ansi.StringWidth(text) > width {
		end, used := 0, 0
		for end < len(text) {
			cluster, cells := ansi.FirstGraphemeCluster(text[end:], ansi.GraphemeWidth)
			if used+cells > width && end > 0 {
				break
			}
			end, used = end+len(cluster), used+cells
		}
		if space := strings.LastIndexByte(text[:min(end+1, len(text))], ' '); space > 0 && ansi.StringWidth(text[:space]) >= width/2 {
			end = space
		}
		rows = append(rows, text[:end])
		text = strings.TrimPrefix(text[end:], " ")
	}
	return append(rows, text)
}

// wrapped is text in as many rows as it takes, behind indent cells.
func (m *model) wrapped(indent int, text string, s style) []string {
	var rows []string
	for _, line := range wrapWords(displayText(text), max(1, m.width-indent-1)) {
		rows = append(rows, fitSpans([]span{{strings.Repeat(" ", indent), style{}}, {line, s}}, m.width, style{}))
	}
	return rows
}

func (m *model) statusLines() []string {
	t := m.theme
	switch {
	case m.checks == nil && (m.checking || m.reading):
		return []string{m.emptyRow(span{"Checking…", t.muted})}
	case m.checks == nil:
		return []string{m.emptyRow(span{"Not checked · ", t.muted}, span{"r", t.key}, span{" to check", t.muted})}
	}
	var rows []string
	for _, c := range m.checks {
		mark := span{"✓ ", t.success}
		switch c.Status {
		case StatusWarn:
			mark = span{"▲ ", t.warning}
		case StatusFail:
			mark = span{"✗ ", t.failure}
		}
		head := []span{{" ", style{}}, mark, {c.Name, t.strong}}
		if c.Code != "" {
			head = append(head, span{"  " + c.Code, mark.style})
		}
		rows = append(rows, fitSpans(head, m.width, style{}))
		rows = append(rows, m.wrapped(3, c.Message, t.text)...)
		if c.Fix != "" {
			rows = append(rows, m.wrapped(3, "fix: "+c.Fix, t.muted)...)
		}
	}
	return rows
}

type helpEntry struct{ keys, text string }

type helpSection struct {
	title   string
	entries []helpEntry
}

// helpColumns lists every key; the status line only offers "? help".
var helpColumns = [2][]helpSection{{
	{"Move", []helpEntry{
		{"j k  ↓ ↑", "down / up"},
		{"g G", "first / last"},
		{"ctrl+d ctrl+u", "half page down / up"},
	}},
	{"Fill", []helpEntry{
		{"f", "sign in"},
		{"F", "fill with options"},
	}},
	{"Account", []helpEntry{
		{"enter y", "copy"},
		{"u p", "copy user, pass"},
		{"t", "copy TOTP code"},
		{"v", "show, hide"},
		{"U", "use previous"},
	}},
}, {
	{"Accounts", []helpEntry{
		{"enter", "open"},
		{"a e d", "add, edit, remove"},
		{"i b", "import, back up"},
		{"/", "filter"},
		{"l", "activity"},
		{"s", "status"},
		{"r", "read again"},
		{"?", "help"},
		{"esc", "cancel, back, clear"},
		{"q ctrl+c", "quit"},
	}},
	{"Import, restore", []helpEntry{
		{"space", "take, leave"},
		{"ctrl+t", "agents"},
		{"ctrl+s", "write"},
		{"enter", "detail"},
	}},
	{"Form", []helpEntry{
		{"tab enter ↓ ↑", "move"},
		{"ctrl+s", "save"},
		{"ctrl+t", "source, choice"},
		{"ctrl+o", "show, hide"},
		{"ctrl+r", "restore"},
		{"ctrl+x", "remove line"},
		{"esc", "discard"},
	}},
}}

const (
	helpKeyWidth    = 15
	helpColumnWidth = 34
)

// helpLines lays out the keys, in two columns when the window fits them.
func (m *model) helpLines() []string {
	t := m.theme
	width := helpColumnWidth
	twoColumns := m.width >= 2*helpColumnWidth+6
	if !twoColumns {
		width = max(1, m.width-3)
	}
	var columns [2][]string
	for i, sections := range helpColumns {
		for _, section := range sections {
			columns[i] = append(columns[i], fitSpans([]span{{section.title, t.strong}}, width, style{}))
			for _, entry := range section.entries {
				columns[i] = append(columns[i], fitSpans([]span{{entry.keys, t.key}}, min(helpKeyWidth, width), style{})+
					fitSpans([]span{{entry.text, t.text}}, max(0, width-helpKeyWidth), style{}))
			}
		}
	}
	var rows []string
	if !twoColumns {
		for _, row := range append(append(columns[0], ""), columns[1]...) {
			rows = append(rows, fitSpans([]span{{"   ", style{}}}, min(3, m.width), style{})+row)
		}
		return rows
	}
	blank := strings.Repeat(" ", width)
	for i := range max(len(columns[0]), len(columns[1])) {
		left, right := blank, ""
		if i < len(columns[0]) {
			left = columns[0][i]
		}
		if i < len(columns[1]) {
			right = columns[1][i]
		}
		rows = append(rows, "   "+left+"   "+right)
	}
	return rows
}

// failureSpans puts the code first, so that a narrow window keeps it.
func (m *model) failureSpans(err error) []span {
	t := m.theme
	spans := []span{{" ✗ ", t.failure}}
	if code := acrederr.CodeOf(err); code != "" {
		spans = append(spans, span{code + " · ", t.failure})
	}
	return append(spans, span{err.Error(), t.text})
}

// statusLeft is what the status line says.
func (m *model) statusLeft() []span {
	t := m.theme
	switch {
	case m.ask != nil:
		return []span{{" ? ", t.accent}, {m.ask.text + " y/n", t.text}}
	case m.screen == formScreen && m.form.saving:
		return []span{{" " + spinnerFrames[m.frame%len(spinnerFrames)] + " ", t.accent}, {"Saving…", t.text},
			{"  ", style{}}, {"esc", t.key}, {" cancel", t.muted}}
	case m.screen == formScreen && m.form.picker != nil && m.form.picker.waiting():
		p := m.form.picker
		what := "Reading " + p.manager + "…"
		if p.taking {
			what = "Reading the item…"
		}
		return []span{{" " + spinnerFrames[m.frame%len(spinnerFrames)] + " ", t.accent}, {what, t.text}}
	// The keys of the form matter more than a store or browser that the title
	// already marks.
	case m.screen == formScreen && m.failed == nil && m.done == "" && m.message == "":
		return nil
	case m.busy() != "":
		return []span{{" " + spinnerFrames[m.frame%len(spinnerFrames)] + " ", t.accent}, {m.busy(), t.text}}
	case (m.screen == fileScreen || m.screen == backupScreen) &&
		m.failed == nil && m.done == "" && m.message == "" && m.copied == nil:
		return nil
	case m.revealing != nil && m.screen == accountScreen:
		return m.revealingSpans()
	// What has ended since the last key comes before a fill that still runs.
	case m.failed != nil:
		return m.failureSpans(m.failed)
	case m.done != "":
		return []span{{" ✓ ", t.success}, {m.done, t.text}}
	case m.filling != nil:
		return m.fillingSpans()
	case m.message != "":
		return []span{{" • ", t.accent}, {m.message, t.text}}
	case m.copied != nil:
		left := fmt.Sprintf(" · clears in %ds", secondsUntil(m.now(), m.copied.until))
		return []span{{" ✓ ", t.success}, {m.copied.text + left, t.text}}
	case m.reading:
		return []span{{" Reading the store… ", t.muted}, {"esc", t.key}, {" cancel", t.muted}}
	case m.storeErr != nil:
		return m.failureSpans(m.storeErr)
	case m.tabsErr != nil:
		return m.failureSpans(m.tabsErr)
	case m.awaitingChecks():
		return []span{{" Checking…", t.muted}}
	}
	return nil
}

// busy is what a view of a file or of a backup waits for, if anything.
func (m *model) busy() string {
	switch {
	case m.fileView != nil:
		return m.fileBusy()
	case m.backup != nil:
		return m.backupBusy()
	}
	return ""
}

// pickerInView is the list of another manager that takes what is typed, if any.
func (m *model) pickerInView() *picker {
	if m.screen != formScreen || m.ask != nil || m.failed != nil || m.message != "" ||
		m.form.picker == nil || m.form.picker.waiting() {
		return nil
	}
	return m.form.picker
}

func (m *model) statusRow(left []span) string {
	t := m.theme
	if p := m.pickerInView(); p != nil {
		text := truncateLeft(p.filter.view("▏"), max(1, m.width/2))
		return justify(m.width, style{}, []span{{" /", t.key}, {text, t.text}}, append(m.formHelp(), span{" ", style{}}))
	}
	if f := m.fileView; f != nil && m.screen == fileScreen && f.filtering && m.ask == nil {
		text := truncateLeft(f.filter.view("▏"), max(1, m.width-2))
		return fitSpans([]span{{" /", t.key}, {text, t.text}}, m.width, style{})
	}
	if m.filtering {
		text := truncateLeft(m.currentFilter().view("▏"), max(1, m.width-2))
		return fitSpans([]span{{" /", t.key}, {text, t.text}}, m.width, style{})
	}
	var right []span
	switch {
	case m.screen == formScreen || m.screen == backupScreen:
	case m.screen == fileScreen:
		if f := m.fileView; f.phase == fileList && !f.detail {
			if rows, _, _ := m.fileRows(); len(f.list.shown) > rows && m.width >= narrowList {
				right = []span{{fmt.Sprintf("%d/%d", f.cursor+1, len(f.list.shown)), t.faint}}
			}
		}
	case m.screen == listScreen && len(m.visible()) > m.listLayout().rows:
		right = []span{{fmt.Sprintf("%d/%d", m.cursor+1, len(m.visible())), t.faint}}
	case m.screen == activityScreen && len(m.visibleActivity()) > m.listLayout().rows:
		right = []span{{fmt.Sprintf("%d/%d", m.log.cursor+1, len(m.visibleActivity())), t.faint}}
	case m.screen != listScreen && m.screen != accountScreen && m.maxScroll() > 0:
		position := fmt.Sprintf("%d%%", (clamp(m.scroll, 0, m.maxScroll())+m.pageRows())*100/len(m.pageLines()))
		right = []span{{position, t.faint}}
	}
	help := []span{{"?", t.key}, {" help", t.muted}}
	// What esc does. While a fill or a read of the store runs, the line says so
	// on the left.
	switch {
	case m.ask != nil:
		help, right = nil, nil
	case m.screen == formScreen && m.form.saving:
		help = nil
	case m.screen == formScreen:
		help = m.formHelp()
	case m.screen == fileScreen:
		help = m.fileHelp()
	case m.screen == backupScreen:
		help = m.backupHelp()
	case m.panel != nil:
		help = []span{{"enter", t.key}, {" fill  ", t.muted}, {"esc", t.key}, {" back", t.muted}}
		if m.panel.form {
			help = append([]span{{"space", t.key}, {" change  ", t.muted}}, help...)
		}
		right = nil
	case m.screen == accountScreen && (m.revealing != nil || m.filling != nil):
		help = nil
	case m.screen == accountScreen:
		help = []span{{"enter", t.key}, {" copy  ", t.muted}, {"v", t.key}, {" show  ", t.muted},
			{"esc", t.key}, {" back", t.muted}}
		v, ok := m.account.selected()
		switch {
		case ok && v.Name == "":
			does := " open  "
			if m.account.opened {
				does = " close  "
			}
			help = []span{{"enter", t.key}, {does, t.muted}, {"esc", t.key}, {" back", t.muted}}
		case ok && m.account.usable(v):
			help = append([]span{{"U", t.key}, {" use again  ", t.muted}}, help...)
			// Where they do not all fit, esc, which goes back everywhere, is left out.
			if spansWidth(help)+4 > m.width {
				help = append(help[:len(help)-3], span{" show", t.muted})
			}
		}
	case m.filling != nil:
		help = nil
		if m.screen == listScreen {
			help = []span{{"?", t.key}, {" help", t.muted}}
		}
	case m.screen == listScreen:
		// Where they do not both fit, the help stays.
		with := append([]span{{"f", t.key}, {" sign in  ", t.muted}}, help...)
		if len(m.visible()) > 0 && spansWidth(left)+spansWidth(right)+spansWidth(with)+7 <= m.width {
			help = with
		}
	case m.screen == activityScreen:
		help = []span{{"esc", t.key}, {" back", t.muted}}
		if shown := m.visibleActivity(); len(shown) > 0 {
			if account, site := m.fix(shown[m.log.cursor]); account != nil || site != "" {
				help = append([]span{{"enter", t.key}, {" open  ", t.muted}}, help...)
			}
		}
	case m.reading:
		help = nil
	case m.awaitingChecks():
		help = []span{{"esc", t.key}, {" cancel", t.muted}}
	default:
		help = []span{{"esc", t.key}, {" back", t.muted}}
	}
	if len(right) > 0 && help != nil {
		help = append([]span{{"   ", style{}}}, help...)
	}
	// On a made passphrase the keys stay, and its title says that it was copied.
	if m.screen == backupScreen && m.copiedUnsaid(left) {
		left = nil
	}
	// The help entry point yields when a message needs the room.
	if with := append(right[:len(right):len(right)], help...); spansWidth(left)+spansWidth(with)+4 <= m.width {
		right = with
	}
	if len(right) > 0 {
		right = append(right, span{" ", style{}})
	}
	return justify(m.width, style{}, left, right)
}
