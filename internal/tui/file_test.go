package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
)

// heldFile is a file whose answers can be held back.
type heldFile struct {
	entries    Entries
	backup     bool
	passphrase string
	written    [][]int
	hold       chan struct{}
}

func (f *heldFile) Backup() bool { return f.backup }

func (f *heldFile) Entries(_ context.Context, passphrase string) (Entries, error) {
	if f.hold != nil {
		<-f.hold
	}
	f.passphrase = passphrase
	return f.entries, nil
}

func (f *heldFile) Write(_ context.Context, taken []int, _ string, _ Ask) (string, error) {
	f.written = append(f.written, taken)
	return "Done", nil
}

type heldBackup struct{ passphrase string }

func (b *heldBackup) Abandon()                       {}
func (b *heldBackup) Check(string) error             { return nil }
func (b *heldBackup) NewPassphrase() (string, error) { return "made up words", nil }
func (b *heldBackup) Write(_ context.Context, passphrase string) (string, error) {
	b.passphrase = passphrase
	return "Backed up", nil
}

// A typed passphrase is eight bullets whatever its length, and goes with the
// view, however it is left.
func TestPassphraseIsNotDrawnOrKept(t *testing.T) {
	file := &heldFile{backup: true, entries: Entries{Entries: []Entry{{Name: "bank", State: StateNew}}}}
	made := &heldBackup{}
	m := start(t, &fakeClient{file: file, backup: made})
	const typed = "zq"
	bulletsOnly := func(what string) {
		t.Helper()
		text := screenText(m)
		if strings.Contains(text, typed) || !strings.Contains(text, "••••••••▏") || strings.Contains(text, "•••••••••") {
			t.Fatalf("%s:\n%s", what, text)
		}
	}

	press(t, m, "i", "f", "enter", "z", "q")
	bulletsOnly("restore")
	press(t, m, "enter")
	if file.passphrase != typed || m.fileView.passphrase.text != "" {
		t.Fatalf("passphrase %q, kept %q", file.passphrase, m.fileView.passphrase.text)
	}
	press(t, m, "esc")
	if m.fileView != nil {
		t.Fatal("the view is kept")
	}

	press(t, m, "b", "f", "enter", "z", "q")
	bulletsOnly("backup")
	press(t, m, "enter", "z", "q")
	bulletsOnly("again")
	press(t, m, "esc")
	if m.backup != nil || made.passphrase != "" {
		t.Fatal("esc kept the view, or wrote")
	}
	press(t, m, "b", "f", "enter", "z", "q", "enter", "z", "q", "enter")
	if made.passphrase != typed || m.backup != nil {
		t.Fatalf("written with %q", made.passphrase)
	}
}

// A choice is asked about before it is discarded, and nothing is written
// without the question.
func TestFileChoicesAreAskedAbout(t *testing.T) {
	file := &heldFile{entries: Entries{Agents: "deny", Entries: []Entry{
		{Name: "a", State: StateNew}, {Name: "b", State: StateDifferent}, {Name: "c", State: StateHere},
	}}}
	m := start(t, &fakeClient{file: file})
	press(t, m, "i", "f", "enter", "ctrl+s")
	if got := screenText(m); !strings.Contains(got, "Add 1 account? y/n") {
		t.Fatalf("question:\n%s", got)
	}
	press(t, m, "n")
	// The different one is first, and one that is here cannot be taken.
	for _, key := range []string{"j", "j", " ", "k", "k"} {
		if key == " " {
			_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			drive(t, m, cmd)
			continue
		}
		press(t, m, key)
	}
	if m.fileView.list.changed() {
		t.Fatal("an account that is here was taken")
	}
	press(t, m, "ctrl+t", "esc")
	if got := screenText(m); !strings.Contains(got, "Discard the choices? y/n") {
		t.Fatalf("esc:\n%s", got)
	}
	press(t, m, "y")
	if m.fileView != nil || len(file.written) != 0 {
		t.Fatalf("written %v", file.written)
	}
}

// A fill that finds several tabs while a passphrase is typed does not take the
// keys, which would fill a tab nobody chose.
func TestFillDoesNotLeaveTheBackup(t *testing.T) {
	m := start(t, &fakeClient{backup: &heldBackup{}})
	press(t, m, "b", "f", "enter", "z")
	m.filling = &filling{cancel: func() {}}
	m.Update(fillMsg{err: &acrederr.Error{Code: acrederr.AmbiguousTab, Message: "two tabs",
		Details: map[string]any{"candidates": []fill.Page{{ID: "a"}, {ID: "b"}}}}})
	press(t, m, "q")
	if m.screen != backupScreen || m.panel != nil || m.quitting || m.backup.input.text != "zq" {
		t.Fatalf("screen %v, panel %v:\n%s", m.screen, m.panel, screenText(m))
	}
}

// A large file is read off the update loop, and moving in its list stays quick.
func TestLargeFile(t *testing.T) {
	const count = 20000
	entries := make([]Entry, count)
	for i := range entries {
		entries[i] = Entry{Name: fmt.Sprintf("account-%05d", i), Username: "ann",
			Sites: []string{"https://" + strings.Repeat("long-", 20) + ".example"}, State: StateNew}
	}
	hold := make(chan struct{})
	file := &heldFile{backup: true, entries: Entries{Entries: entries}, hold: hold}
	m := start(t, &fakeClient{file: file})
	press(t, m, "i", "f", "enter")
	press(t, m, "x")
	// drive leaves a command that does not return, as the program would run it.
	press(t, m, "enter")
	if !strings.Contains(screenText(m), "Opening the backup…") {
		t.Fatalf("while opening:\n%s", screenText(m))
	}
	run := m.fileView.run
	close(hold)
	m.Update(fileListedMsg{run: run, list: newListed(file.entries)})

	begun := time.Now()
	for range 200 {
		m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
		m.View()
	}
	// A frame that goes through every row takes tens of milliseconds.
	if each := time.Since(begun) / 200; each > 10*time.Millisecond {
		t.Fatalf("%v for each move", each)
	}
	press(t, m, "G")
	if !strings.Contains(screenText(m), "account-19999") {
		t.Fatalf("the end:\n%s", screenText(m))
	}
}
