package tui

// The view that makes a backup.

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/clipboard"
)

// Backup is an approved backup, to a path that takes one.
type Backup interface {
	// Check refuses a passphrase that a backup does not take.
	Check(passphrase string) error
	// NewPassphrase makes one.
	NewPassphrase() (string, error)
	// Write writes the backup and says what it did. Once ctx ends before the file
	// is written, none is.
	Write(ctx context.Context, passphrase string) (string, error)
	// Abandon is told that the backup was left without Write.
	Abandon()
}

type backupPhase int

const (
	backupPath backupPhase = iota
	backupApproving
	backupPassphrase
	backupAgain
	backupMade // a generated passphrase is shown
	backupWriting
)

// backupView makes a backup. It holds the only typed or made passphrase, and is
// dropped when it is left.
type backupView struct {
	run       int
	phase     backupPhase
	path      lineInput
	input     lineInput // the passphrase being typed
	first     string    // the passphrase, typed once
	made      string
	target    Backup
	cancel    context.CancelFunc
	cancelled bool
}

type (
	backupOpenedMsg struct {
		run    int
		target Backup
		err    error
	}
	backupWrittenMsg struct {
		run  int
		line string
		err  error
	}
	copiedMsg struct {
		passphrase string // only if it is to be sent
		copy       clipboard.Copy
		err        error
	}
)

func (m *model) openBackup() {
	m.files++
	m.backup, m.screen = &backupView{run: m.files}, backupScreen
}

// leaveBackup drops the view, with its passphrase.
func (m *model) leaveBackup() tea.Cmd {
	b := m.backup
	if b == nil {
		return nil
	}
	if b.cancel != nil {
		b.cancel()
	}
	m.backup = nil
	if m.screen == backupScreen || m.screen == helpScreen {
		m.screen, m.scroll = listScreen, 0
	}
	return m.abandon(b.target)
}

// abandon tells an approved backup that it will not be written.
func (m *model) abandon(target Backup) tea.Cmd {
	if target == nil {
		return nil
	}
	return m.awaited(func() tea.Msg { target.Abandon(); return nil })
}

// backupFor is the view that waits for the answer numbered run, in phase.
func (m *model) backupFor(run int, phase backupPhase) *backupView {
	if b := m.backup; b != nil && b.run == run && b.phase == phase {
		return b
	}
	return nil
}

func (m *model) approveBackup() tea.Cmd {
	b := m.backup
	ctx, cancel := context.WithCancel(m.ctx)
	b.phase, b.cancel = backupApproving, cancel
	run, client, path := b.run, m.client, b.path.text
	// Awaited, so that acred does not end before a question is withdrawn.
	return tea.Batch(m.awaited(func() tea.Msg {
		target, err := client.NewBackup(ctx, path)
		return backupOpenedMsg{run, target, err}
	}), m.spin())
}

func (m *model) backupOpened(msg backupOpenedMsg) tea.Cmd {
	b := m.backupFor(msg.run, backupApproving)
	switch {
	case b == nil:
		return m.abandon(msg.target)
	case msg.err != nil:
		b.phase, m.failed = backupPath, msg.err
	default:
		b.phase, b.target = backupPassphrase, msg.target
	}
	return nil
}

func (m *model) writeBackup(passphrase string) tea.Cmd {
	b := m.backup
	ctx, cancel := context.WithCancel(m.ctx)
	b.phase, b.cancel = backupWriting, cancel
	b.input, b.first, b.made = lineInput{}, "", ""
	run, target := b.run, b.target
	b.target = nil // it is written, or records why not
	return tea.Batch(m.awaited(func() tea.Msg {
		line, err := target.Write(ctx, passphrase)
		return backupWrittenMsg{run, line, err}
	}), m.spin())
}

func (m *model) backupWritten(msg backupWrittenMsg) tea.Cmd {
	b := m.backupFor(msg.run, backupWriting)
	if b == nil {
		return nil
	}
	m.leaveBackup()
	m.done, m.failed, m.whole = msg.line, msg.err, true
	if msg.err != nil && b.cancelled {
		m.done, m.failed = "Cancelled · no backup was written", nil
	}
	return nil
}

// madeInView reports that the whole of a generated passphrase is drawn, without
// which it cannot have been written down.
func (m *model) madeInView() bool { return len(m.backupBody()) <= m.bodyRows() }

// copyMade copies the generated passphrase as a password is copied.
func (m *model) copyMade() tea.Cmd {
	passphrase, board := m.backup.made, m.clipboard
	return m.awaited(func() tea.Msg {
		msg := copiedMsg{passphrase: passphrase}
		msg.copy, msg.err = board.Copy(passphrase, true)
		if !msg.copy.Send {
			msg.passphrase = ""
		}
		return msg
	})
}

func (m *model) backupKey(key, text string) tea.Cmd {
	b := m.backup
	if key == "esc" {
		if b.phase == backupWriting {
			b.cancelled = true
			b.cancel()
			return nil
		}
		return m.leaveBackup()
	}
	switch b.phase {
	case backupPath:
		switch {
		case key != "enter":
			b.path.edit(key, text)
		case b.path.text != "":
			return m.approveBackup()
		}
	case backupPassphrase:
		if key != "enter" {
			b.input.edit(key, text)
			return nil
		}
		if b.input.text == "" {
			made, err := b.target.NewPassphrase()
			if err != nil {
				m.failed = err
				return nil
			}
			b.phase, b.made = backupMade, made
			return nil
		}
		if err := b.target.Check(b.input.text); err != nil {
			b.input, m.failed = lineInput{}, err
			return nil
		}
		b.phase, b.first, b.input = backupAgain, b.input.text, lineInput{}
	case backupAgain:
		switch {
		case key != "enter":
			b.input.edit(key, text)
		case b.input.text == b.first:
			return m.writeBackup(b.first)
		default:
			b.phase, b.first, b.input = backupPassphrase, "", lineInput{}
			m.message = "The two passphrases differ"
		}
	case backupMade:
		switch {
		case key == "y" && m.madeInView():
			return m.writeBackup(b.made)
		case key == "c":
			return m.copyMade()
		// Where the line has no room for esc, the help names it.
		case key == "?":
			m.helpFrom, m.screen, m.scroll = backupScreen, helpScreen, 0
		}
	}
	return nil
}

func (m *model) pasteBackup(content string) {
	b := m.backup
	input := &b.path
	switch b.phase {
	case backupPath:
	case backupPassphrase, backupAgain:
		input = &b.input
	default:
		return
	}
	if line, ok := oneLine(content); ok {
		input.edit("", line)
	} else {
		m.message = "Nothing pasted: it has several lines"
	}
}

func (m *model) backupBody() []string {
	t, b := m.theme, m.backup
	switch b.phase {
	case backupPath, backupApproving:
		return m.promptRows("back up", m.pathLabel(), b.path.view(cursorMark))
	case backupPassphrase:
		rows := m.promptRows("back up", "Passphrase", bullets(b.input))
		if b.input.text == "" {
			rows = append(rows, m.wrapped(3, "empty to have one made", t.faint)...)
		}
		return rows
	case backupAgain:
		return m.promptRows("back up", "Again", bullets(b.input))
	case backupMade:
		title := []span{{" ", style{}}, {"write it down", t.strong}}
		if m.copiedUnsaid(m.statusLeft()) {
			how := "sent"
			if strings.HasPrefix(m.copied.text, "Copied") {
				how = "copied"
			}
			title = append(title, span{" · " + how, t.muted})
		}
		rows := []string{fitSpans(title, m.width, style{})}
		if m.gap() {
			rows = append(rows, "")
		}
		rows = append(rows, m.wrapped(3, b.made, t.accent)...)
		return rows
	}
	return []string{fitSpans([]span{{" ", style{}}, {"back up", t.strong}}, m.width, style{})}
}

// copiedUnsaid reports that the status line of a made passphrase has no room to
// say that it was copied beside the keys.
func (m *model) copiedUnsaid(status []span) bool {
	return m.backup.phase == backupMade && m.copied != nil && m.failed == nil && m.message == "" &&
		spansWidth(status)+spansWidth(m.madeKeys())+4 > m.width
}

// backupBusy is what the view waits for, if anything.
func (m *model) backupBusy() string {
	b := m.backup
	switch {
	case m.screen != backupScreen:
	case b.phase == backupApproving && m.client.BackupAsks():
		return "Waiting for approval…"
	case b.phase == backupApproving:
		return "Reading the accounts…"
	case b.phase == backupWriting && b.cancelled:
		return "Cancelling…"
	case b.phase == backupWriting:
		return "Writing the backup…"
	}
	return ""
}

func (m *model) backupHelp() []span {
	switch m.backup.phase {
	case backupApproving, backupWriting:
		return m.keys("esc", "cancel")
	case backupMade:
		if !m.madeInView() {
			return m.keys("esc", "back")
		}
		return m.madeKeys()
	}
	return m.keys("enter", "next", "esc", "back")
}

// madeKeys are the keys of a made passphrase, without esc where the line has no
// room for it.
func (m *model) madeKeys() []span {
	if keys := m.keys("y", "written down", "c", "copy", "esc", "back"); spansWidth(keys) <= m.width-2 {
		return keys
	}
	return m.keys("y", "wrote it", "c", "copy")
}
