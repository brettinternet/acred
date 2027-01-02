package tui

import (
	"fmt"
	"slices"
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
			left = []span{{" ▲ ", m.theme.warning}, {"Window too small · ", m.theme.text}, {keyOf(doNo), m.theme.key}}
		}
	}
	switch m.screen {
	case statusScreen:
		body = m.scrolled(m.statusLines(), m.bodyRows())
	case formScreen:
		body = m.formBody(height)
	case activityScreen:
		body = m.activityBody()
	case fileScreen:
		body = m.fileBody()
	case backupScreen:
		body = m.backupBody()
	default:
		rows := height
		if m.panel != nil && m.screen == accountScreen {
			// Above the panel, so that it covers no part of a shown value.
			rows -= len(m.panelLines(height)) + 1
		}
		body = m.accountsBody(rows)
		if m.panel != nil {
			body = m.overPanel(body, height)
		}
	}
	if m.actions != nil {
		body = m.overActions(body, height)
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
	title, _ := m.titleRow()
	rows := []string{title}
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

// listLayout describes the rows of the list below the title.
type listLayout struct {
	rows   int  // visible table rows
	detail bool // a blank row and two detail rows follow the table
}

// listLayout is that of the accounts, whose detail is the pane where there is one.
func (m *model) listLayout() listLayout { return m.tableLayout(m.width < paneFrom) }

func (m *model) activityLayout() listLayout { return m.tableLayout(true) }

func (m *model) tableLayout(detail bool) listLayout {
	available := m.height - 3 // title, status, and table header
	if m.gap() {
		available--
	}
	layout := listLayout{}
	if len(m.unreadable) > 0 {
		available--
	}
	if detail && available >= 11 {
		layout.detail = true
		available -= 3
	}
	layout.rows = max(1, available)
	return layout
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
	return tb.row(tb.titles(t), style{}, span{" ", style{}}, width)
}

func (tb table) titles(t theme) [][]span {
	cells := make([][]span, len(tb.columns))
	for i, c := range tb.columns {
		cells[i] = []span{{c.title, t.faint}}
	}
	return cells
}

func (tb table) row(cells [][]span, fill style, marker span, width int) string {
	return tb.rowAfter([]span{{" ", style{}}, marker, {" ", style{}}}, cells, fill, width)
}

// rowAfter is a row whose cells follow lead.
func (tb table) rowAfter(lead []span, cells [][]span, fill style, width int) string {
	var out strings.Builder
	text, used := clipSpans(lead, width, fill)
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

func emptyRow(width int, spans ...span) string {
	return fitSpans(append([]span{{"   ", style{}}}, spans...), width, style{})
}

var accountColumns = []column{
	{title: "NAME", max: 32},
	{title: "USERNAME", min: 10, max: 24, rank: 3},
	// At 18, the widest NAME leaves room for AGENTS in 80 columns.
	{title: "SITE", min: 8, max: 40, soft: 18, rank: 1, stays: true},
	{title: "AGENTS", min: 7, max: 7, rank: 2},
}

const siteColumn = 2 // of accountColumns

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

// listBody draws the list in width cells.
func (m *model) listBody(width int) []string {
	t := m.theme
	layout := m.listLayout()
	shown := m.visible()

	var rows []string
	if len(m.unreadable) > 0 {
		mark := []span{{" ", style{}}, {"▲ ", t.warning}}
		why := []span{{" · ", t.faint}, {keyOf(doStatus), t.key}, {" says why", t.muted}}
		// A long name gives up its room, not the way to what it says.
		what := ansi.Truncate(unreadableText(m.unreadable), max(1, width-spansWidth(mark)-spansWidth(why)), "…")
		rows = append(rows, fitSpans(append(append(mark, span{what, t.text}), why...), width, style{}))
	}

	switch {
	case !m.loaded && m.reading:
		return append(rows, emptyRow(width, span{"Reading accounts…", t.muted}))
	case !m.loaded:
		return append(rows, emptyRow(width, span{"Accounts not read · ", t.muted}, span{keyOf(doRead), t.key}, span{" to try again", t.muted}))
	case len(m.accounts) == 0 && len(m.unreadable) > 0:
		return rows
	case len(m.accounts) == 0:
		return append(rows, emptyRow(width, span{"No accounts · ", t.muted}, span{keyOf(doAdd), t.key}, span{" to add", t.muted}))
	case len(shown) == 0:
		return append(rows, emptyRow(width, span{"No account matches", t.muted}))
	}

	cells := make([][][]span, len(shown))
	marks, counts, digits := make([]span, len(shown)), make([]string, len(shown)), 1
	for i, a := range shown {
		cells[i] = [][]span{
			{{a.Alias, t.text}},
			{{username(a), t.text}},
			{{strings.Join(a.Origins, ", "), t.muted}},
			m.agentsCell(a),
		}
		marks[i], counts[i] = m.openMark(a)
		digits = max(digits, len(counts[i]))
	}
	// Sized for every row, so that columns do not move while scrolling.
	tb := newTable(accountColumns, cells, width-digits)
	tb.shortenSites(cells, siteColumn)
	rows = append(rows, tb.rowAfter([]span{{strings.Repeat(" ", 3+digits), style{}}}, tb.titles(t), style{}, width))
	lines := m.listLines()
	for _, i := range lines[m.offset:min(len(lines), m.offset+layout.rows)] {
		if i < 0 {
			rows = append(rows, fitSpans([]span{{" ", style{}}, {m.headingText(i), t.muted}}, width, style{}))
			continue
		}
		fill, marker := style{}, span{" ", style{}}
		switch {
		case i == m.cursor && m.screen == accountScreen:
			// The keys are in the pane, which has the other mark.
			marker = span{"›", t.muted}
			cells[i][0][0].style = t.strong
		case i == m.cursor:
			fill, marker = t.selected, span{"▎", t.marker}
		}
		count := span{fmt.Sprintf("%-*s ", digits, counts[i]), t.muted}
		rows = append(rows, tb.rowAfter([]span{marker, marks[i], count}, cells[i], fill, width))
	}
	if !layout.detail {
		return rows
	}
	for range layout.rows - min(layout.rows, len(lines)-m.offset) {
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
	return append(rows, "", fitSpans(who, width, style{}),
		fitSpans(append(about, span{saved, t.faint}), width, style{}))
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

// pageRows is the lines in view of a page that has a title of its own.
func (m *model) pageRows() int {
	rows := m.height - 4 // title, status, screen title, and the blank below it
	if m.gap() {
		rows--
	}
	return max(1, rows)
}

func (m *model) maxScroll() int {
	return max(0, len(m.statusLines())-m.bodyRows())
}

func (m *model) pageBody(name string, lines []string) []string {
	title := []span{{" ", style{}}, {name, m.theme.strong}}
	rows := []string{fitSpans(title, m.width, style{}), ""}
	return append(rows, m.scrolled(lines, m.pageRows())...)
}

// scrolled is the lines in view of a page that shows rows of them.
func (m *model) scrolled(lines []string, rows int) []string {
	scroll := clamp(m.scroll, 0, max(0, len(lines)-rows))
	return lines[scroll:min(len(lines), scroll+rows)]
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
		return []string{emptyRow(m.width, span{"Checking…", t.muted})}
	case m.checks == nil:
		return []string{emptyRow(m.width, span{"Not checked · ", t.muted}, span{keyOf(doRead), t.key}, span{" to check", t.muted})}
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
		return []span{{" ? ", t.accent}, {m.ask.text + " " + keyOf(doYes) + "/" + keyOf(doNo), t.text}}
	case m.screen == formScreen && m.form.saving:
		return []span{{" " + spinnerFrames[m.frame%len(spinnerFrames)] + " ", t.accent}, {"Saving…", t.text},
			{"  ", style{}}, {keyOf(doBack), t.key}, {" cancel", t.muted}}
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
	case m.revealing != nil && (m.screen == accountScreen || m.screen == listScreen):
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
		spans := []span{{" Reading the store… ", t.muted}}
		if m.escCancels() {
			spans = append(spans, m.keys(keyOf(doBack), "cancel")...)
		}
		return spans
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
	// What the title has no room for is said here.
	_, untold := m.titleRow()
	if m.filtering {
		var right []span
		if untold != "" {
			count, _, _ := strings.Cut(untold, " ")
			right = []span{{count, t.muted}, {" ", style{}}}
		}
		text := truncateLeft(m.currentFilter().view("▏"), max(1, m.width-4-spansWidth(right)))
		return justify(m.width, style{}, []span{{" /", t.key}, {text, t.text}}, right)
	}
	var right []span
	switch {
	case untold != "":
		// As much as justify leaves it beside what the left says.
		count, filter, _ := strings.Cut(untold, " ")
		if filter != "" {
			count += " /" + truncateLeft(displayText(filter[1:]), m.width/2-5-len(count))
		}
		right = []span{{count, t.muted}}
	case m.screen == formScreen || m.screen == backupScreen:
	case m.screen == fileScreen:
		if f := m.fileView; f.phase == fileList && !f.detail {
			if rows, _, _ := m.fileRows(); len(f.list.shown) > rows && m.width >= narrowList {
				right = []span{{fmt.Sprintf("%d/%d", f.cursor+1, len(f.list.shown)), t.faint}}
			}
		}
	case m.screen == listScreen && len(m.listLines()) > m.listLayout().rows:
		right = []span{{fmt.Sprintf("%d/%d", m.cursor+1, len(m.visible())), t.faint}}
	case m.screen == activityScreen && len(m.visibleActivity()) > m.activityLayout().rows:
		right = []span{{fmt.Sprintf("%d/%d", m.log.cursor+1, len(m.visibleActivity())), t.faint}}
	case m.screen == statusScreen && m.maxScroll() > 0:
		position := fmt.Sprintf("%d%%", (clamp(m.scroll, 0, m.maxScroll())+m.bodyRows())*100/len(m.statusLines()))
		right = []span{{position, t.faint}}
	}
	help := m.keys(keyOf(doActions), "help")
	// What esc does, which the left may say already.
	back := []string{keyOf(doBack), "back"}
	if m.escCancels() {
		back[1] = "cancel"
		if slices.ContainsFunc(left, func(s span) bool { return s.text == keyOf(doBack) }) {
			back = nil
		}
	}
	switch {
	case m.ask != nil:
		help, right = nil, nil
	case m.actions != nil:
		help, right = m.keys(keyOf(doRunAction), "run", keyOf(doBack), "close"), nil
	case m.screen == formScreen && m.form.saving:
		help = nil
	case m.screen == formScreen:
		help = m.formHelp()
	case m.screen == fileScreen:
		help = m.fileHelp()
	case m.screen == backupScreen:
		help = m.backupHelp()
	case m.panel != nil:
		pairs := []string{keyOf(doFill), "fill", keyOf(doBack), "back"}
		if m.panel.form {
			pairs = append([]string{keyOf(doToggle), "change"}, pairs...)
		}
		help, right = m.keys(pairs...), nil
	case m.screen == accountScreen && (m.revealing != nil || m.filling != nil):
		help = nil
	case m.screen == accountScreen:
		pairs := []string{keyOf(doCopy), "copy", keyOf(doShow), "show"}
		v, ok := m.account.selected()
		switch {
		case ok && v.Name == "":
			does := "open"
			if m.account.opened {
				does = "close"
			}
			pairs = []string{keyOf(doPrevious), does}
		case ok && m.account.usable(v):
			pairs = append([]string{keyOf(doUseAgain), "use again"}, pairs...)
			// Where they do not all fit, esc, which goes back everywhere, is left out.
			if spansWidth(m.keys(append(pairs, back...)...))+4 > m.width {
				back = nil
			}
		}
		help = m.keys(append(pairs, back...)...)
	case m.filling != nil:
		if m.screen != listScreen {
			help = nil
		}
	case m.screen == listScreen:
		// Where they do not both fit, the help stays.
		with := m.keys(keyOf(doSignIn), "sign in", keyOf(doActions), "help")
		if len(m.visible()) > 0 && spansWidth(left)+spansWidth(right)+spansWidth(with)+7 <= m.width {
			help = with
		}
	case m.screen == activityScreen:
		help = m.keys(back...)
		if shown := m.visibleActivity(); len(shown) > 0 {
			if account, site := m.fix(shown[m.log.cursor]); account != nil || site != "" {
				help = m.keys(append([]string{keyOf(doFix), "open"}, back...)...)
			}
		}
	default:
		help = m.keys(back...)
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
