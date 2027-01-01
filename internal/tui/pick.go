package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/managers"
)

// Picked is what an item of another manager puts into a form.
type Picked struct {
	Name     string // which no account has, empty where the item gives none
	Commands managers.Commands
}

// picker is the list of another manager's logins, over a form for a new account.
type picker struct {
	run     int
	manager string
	ctx     context.Context
	cancel  context.CancelFunc

	items          []managers.Item
	loaded, taking bool
	filter         lineInput
	cursor, offset int
}

type (
	itemsMsg struct {
		run   int
		items []managers.Item
		err   error
	}
	pickedMsg struct {
		run    int
		item   managers.Item
		picked Picked
		err    error
	}
)

// waiting reports that the manager is being asked.
func (p *picker) waiting() bool { return !p.loaded || p.taking }

func (m *model) openPicker(manager string) tea.Cmd {
	m.picks++
	ctx, cancel := context.WithCancel(m.ctx)
	p := &picker{run: m.picks, manager: manager, ctx: ctx, cancel: cancel}
	m.form.picker = p
	run, client := p.run, m.client
	return tea.Batch(m.awaited(func() tea.Msg {
		items, err := client.Items(ctx, manager)
		return itemsMsg{run, items, err}
	}), m.spin())
}

func (m *model) closePicker() {
	m.form.picker.cancel()
	m.form.picker = nil
}

// pickerFor is the picker that waits for the answer numbered run.
func (m *model) pickerFor(run int) *picker {
	if m.form == nil || m.form.picker == nil || m.form.picker.run != run {
		return nil
	}
	return m.form.picker
}

func (m *model) listed(msg itemsMsg) {
	p := m.pickerFor(msg.run)
	if p == nil {
		return
	}
	if msg.err != nil {
		m.closePicker()
		m.failed = msg.err
		return
	}
	p.items, p.loaded = msg.items, true
}

// shownItems is the items that the filter keeps, by name, username, and site.
func (p *picker) shownItems() []managers.Item {
	want := strings.ToLower(p.filter.text)
	if want == "" {
		return p.items
	}
	var kept []managers.Item
	for _, item := range p.items {
		if slices.ContainsFunc(append([]string{item.Name, item.Username}, item.Sites...), func(text string) bool {
			return strings.Contains(strings.ToLower(text), want)
		}) {
			kept = append(kept, item)
		}
	}
	return kept
}

func (m *model) pickerKey(key, text string) tea.Cmd {
	p := m.form.picker
	if key == "esc" {
		m.closePicker()
		return nil
	}
	if p.waiting() {
		return nil
	}
	shown := p.shownItems()
	page := max(1, m.pickerRows())
	move := map[string]int{"up": -1, "ctrl+p": -1, "down": 1, "ctrl+n": 1, "pgup": -page, "pgdown": page}
	switch delta, moves := move[key]; {
	case moves:
		p.cursor = clamp(p.cursor+delta, 0, max(0, len(shown)-1))
	case key == "enter":
		if len(shown) == 0 {
			return nil
		}
		p.taking = true
		run, client, ctx, item := p.run, m.client, p.ctx, shown[p.cursor]
		return tea.Batch(m.awaited(func() tea.Msg {
			picked, err := client.Pick(ctx, item)
			return pickedMsg{run, item, picked, err}
		}), m.spin())
	default:
		m.filterItems(key, text)
	}
	p.offset = scrollOffset(p.offset, p.cursor, len(p.shownItems()), m.pickerRows())
	return nil
}

func (m *model) filterItems(key, text string) {
	p := m.form.picker
	line := p.filter
	_, changed := line.edit(key, text)
	p.filter = line
	if changed {
		p.cursor, p.offset = 0, 0
	}
}

// picked fills the form with an item: its name, its sites, and the commands for
// the values it has.
func (m *model) picked(msg pickedMsg) tea.Cmd {
	p := m.pickerFor(msg.run)
	if p == nil {
		return nil
	}
	m.closePicker()
	if msg.err != nil {
		m.failed = msg.err
		return nil
	}
	f := m.form
	// What the item does not have stays as typed or edited, and what an earlier
	// item put there goes.
	if name := msg.picked.Name; name != "" || f.name.picked {
		f.name.input, f.name.picked = typed(name), name != ""
	}
	if len(msg.item.Sites) > 0 {
		f.sites = nil
	}
	f.sites = slices.DeleteFunc(f.sites, func(r *formRow) bool { return r.picked })
	for _, site := range msg.item.Sites {
		f.sites = append(f.sites, &formRow{kind: rowSite, input: typed(site), picked: true})
	}
	if len(f.sites) == 0 {
		f.sites = []*formRow{{kind: rowSite}}
	}
	f.refused = msg.item.Refused
	commands := msg.picked.Commands
	for r, command := range map[*formRow]string{
		f.username: commands.Username, f.password: commands.Password, f.totp: commands.TOTP,
	} {
		if command != "" || r.picked || r.from != "" {
			r.source, r.input, r.picked = Typed, lineInput{}, command != ""
		}
		if command != "" {
			r.source, r.input = Command, typed(command)
		}
		r.from, r.err, r.show, r.edited = "", "", false, false
	}
	f.focus, f.onName = f.name, false
	return nil
}

func typed(text string) lineInput { return lineInput{text: text, cursor: len(text)} }

// pickerRows is the items that are in view.
func (m *model) pickerRows() int {
	rows := m.bodyRows() - 2 // the title and the table header
	if m.gap() {
		rows--
	}
	return max(1, rows)
}

var itemColumns = []column{
	{title: "NAME", max: 40, soft: 24},
	{title: "USERNAME", min: 10, max: 32, soft: 20, rank: 1},
	{title: "SITE", min: 8, max: 40, soft: 22, rank: 2, stays: true},
}

func (m *model) pickerBody() []string {
	t, p := m.theme, m.form.picker
	shown := p.shownItems()
	title := []span{{" ", style{}}, {p.manager, t.strong}}
	switch {
	case p.filter.text != "":
		title = append(title, span{fmt.Sprintf("  %d/%d  /%s", len(shown), len(p.items), p.filter.text), t.muted})
	case p.loaded:
		title = append(title, span{fmt.Sprintf("  %d", len(shown)), t.muted})
	}
	rows := []string{fitSpans(title, m.width, style{})}
	if m.gap() {
		rows = append(rows, "")
	}
	switch {
	case !p.loaded:
		return rows
	case len(p.items) == 0:
		return append(rows, m.emptyRow(span{"No logins", t.muted}))
	case len(shown) == 0:
		return append(rows, m.emptyRow(span{"No item matches", t.muted}))
	}
	cells := make([][][]span, len(shown))
	for i, item := range shown {
		cells[i] = [][]span{
			{{item.Name, t.text}},
			{{item.Username, t.text}},
			{{strings.Join(item.Sites, ", "), t.muted}},
		}
	}
	tb := newTable(itemColumns, cells, m.width)
	tb.shortenSites(cells, siteColumn)
	rows = append(rows, tb.header(t, m.width))
	offset := scrollOffset(p.offset, p.cursor, len(cells), m.pickerRows())
	for i := offset; i < min(len(cells), offset+m.pickerRows()); i++ {
		fill, marker := style{}, span{" ", style{}}
		if i == p.cursor {
			fill, marker = t.selected, span{"▎", t.marker}
		}
		rows = append(rows, tb.row(cells[i], fill, marker, m.width))
	}
	return rows
}
