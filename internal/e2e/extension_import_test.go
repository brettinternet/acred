//go:build browser

// Importing in the extension's settings page.
package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// largest is the largest file the settings page sends.
const largest = 6<<20 - 1024

type settings struct {
	person
	page string
}

func (p person) settings(t *testing.T) settings {
	t.Helper()
	s := settings{p, p.x.OpenTab(t, extension.Origin+"options.html")}
	s.until(t, "the settings", `document.getElementById("name").value !== ""`)
	return s
}

func (s settings) until(t *testing.T, what, condition string) {
	t.Helper()
	eventually(t, what, func() bool {
		return s.x.Eval(t, s.page, `function () { return !!(`+condition+`) }`) == "true"
	})
}

// says waits for the message of the settings page, and returns it.
func (s settings) says(t *testing.T, part string) (said string) {
	t.Helper()
	eventually(t, "the settings to say "+part, func() bool {
		raw := s.x.Eval(t, s.page, `function () { return document.querySelector("[role=status]").innerText }`)
		return json.Unmarshal([]byte(raw), &said) == nil && strings.Contains(said, part)
	})
	return said
}

// text is what the part of the page at selector shows.
func (s settings) text(t *testing.T, selector string) (shown string) {
	t.Helper()
	raw := s.x.Eval(t, s.page, `function () { return document.querySelector("`+selector+`").innerText }`)
	if err := json.Unmarshal([]byte(raw), &shown); err != nil {
		t.Fatal(err)
	}
	return shown
}

// choose picks the file at path, as the system's file dialog does.
func (s settings) choose(t *testing.T, path string) {
	t.Helper()
	type node struct {
		BackendNodeID int
		Attributes    []string
		Children      []node
	}
	var document struct{ Root node }
	if err := json.Unmarshal(s.x.Command(t, s.page, "DOM.getDocument", map[string]any{"depth": -1}), &document); err != nil {
		t.Fatal(err)
	}
	var find func(node) int
	find = func(n node) int {
		if i := slices.Index(n.Attributes, "id"); i >= 0 && n.Attributes[i+1] == "file" {
			return n.BackendNodeID
		}
		for _, child := range n.Children {
			if id := find(child); id != 0 {
				return id
			}
		}
		return 0
	}
	s.x.Command(t, s.page, "DOM.setFileInputFiles",
		map[string]any{"backendNodeId": find(document.Root), "files": []string{path}})
}

func exported(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "passwords.csv")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPersonImportsFromTheSettings(t *testing.T) {
	p := newEditor(t)
	saving(t, "confirm")
	login := p.approved + "/login"
	file := exported(t, "name,url,username,password,note\n"+
		"imported,"+p.approved+","+username+","+password+",words\n"+
		alias+","+p.approved+",seeded,another-password,words\n"+
		"plain,http://plain.example,u,another-password,\n")
	s := p.settings(t)

	// The button opens the system's file dialog.
	p.x.EvalMain(t, s.page, `(document.getElementById("file").click = () => (document.title = "chooser"),
		document.getElementById("import").click())`)
	s.until(t, "the file dialog", `document.title === "chooser"`)

	s.choose(t, file)
	if change := question(t); change.Operation != "import" || change.Accounts != 1 {
		t.Fatalf("asked %+v", change)
	}
	s.until(t, "the wait", `document.getElementById("import").disabled &&
		document.getElementById("import").textContent === "Importing…" &&
		document.querySelector("[role=status]").textContent === "Importing…" &&
		document.getElementById("name").disabled && document.getElementById("file").value === ""`)
	if p.stored(t, "imported") != nil {
		t.Fatal("stored before the answer")
	}
	// A second one is refused while the question is open, and so is one that is
	// not from the settings page, which another page of the settings joins.
	second := p.x.InPage(t, `chrome.runtime.sendMessage({op: "import", file: {data: "bmFtZQ=="}})`)
	if !strings.Contains(second, "waiting to be confirmed") {
		t.Fatalf("second = %s", second)
	}
	popup := p.x.OpenTab(t, extension.Origin+"popup.html")
	eventually(t, "the refusal of the popup", func() bool {
		return strings.Contains(p.x.EvalMain(t, popup,
			`chrome.runtime.sendMessage({op: "import", file: {data: "bmFtZQ=="}})`), "only the settings page imports")
	})
	p.x.EvalMain(t, popup, `window.close()`)
	reopened := p.settings(t)
	reopened.until(t, "the wait, opened anew", `document.getElementById("import").disabled`)
	answer(t, true)
	p.badge(t, "✓")
	for _, page := range []settings{s, reopened} {
		page.says(t, "Added 1, already here 1, skipped 1.")
		page.until(t, "the heading", `!document.getElementById("left").hidden`)
		said := page.text(t, "main")
		for _, want := range []string{"still holds every password", "need nothing more from it", "plain: ", "acred import --allow-http", "imported: left out: "} {
			if !strings.Contains(said, want) {
				t.Fatalf("said %q", said)
			}
		}
		page.until(t, "the button", `!document.getElementById("import").disabled`)
	}
	p.noSecrets(t, p.x.Eval(t, s.page, `function () { return [document.body.innerHTML, location.href] }`))
	p.noSecrets(t, p.x.Worker(t, `chrome.storage.local.get(null)`))
	if got := p.stored(t, "imported"); got == nil || got.Agents != vault.AgentsDeny || got.CreatedVia != vault.CreatedViaExtension {
		t.Fatalf("stored = %+v", got)
	}
	if got := p.stored(t, alias); got.Password != password {
		t.Fatal("an account was changed")
	}

	// The popup fills it, and agents are not told of it.
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.choose(t, "imported")
	p.closes(t)
	p.at(t, id, p.approved+"/totp")
	p.deps.OpenStore = func(vault.Options) (vault.Store, error) { return p.store.Store, nil }
	listed := p.mcp(t).call(t, "", "list_accounts", nil).raw
	if !strings.Contains(listed, alias) || strings.Contains(listed, "imported") {
		t.Fatalf("list_accounts = %s", listed)
	}
}

func TestSettingsImportRefusals(t *testing.T) {
	p := newEditor(t)
	saving(t, "confirm")
	row := "name,url,username,password,note\nbig," + p.approved + ",u,p,"
	s := p.settings(t)

	s.choose(t, exported(t, row+strings.Repeat("n", largest+1-len(row))))
	s.says(t, "This file is too large for the extension; run acred import <file> in a terminal.")

	s.choose(t, exported(t, row+strings.Repeat("n", largest-len(row))))
	question(t)
	answer(t, false)
	s.says(t, "The change was not confirmed")

	s.choose(t, exported(t, ""))
	s.says(t, "cannot import this file")

	s.choose(t, exported(t, "acred-backup-1\n\x00"))
	s.says(t, "acred restore")

	s.choose(t, filepath.Join(t.TempDir(), "gone.csv"))
	s.says(t, "Cannot read the file; choose it again.")
	s.until(t, "the button", `!document.getElementById("import").disabled`)

	// A worker that is restarted ends the host, which withdraws the question.
	long := strings.Repeat("W", 64)
	small := exported(t, strings.Replace(row, "big,", long+",", 1)+"n\n")
	s.choose(t, small)
	question(t)
	p.x.StopWorker(t)
	s.says(t, "import the file again")
	eventually(t, "the question to be withdrawn", func() bool {
		_, err := os.Stat(filepath.Join(os.Getenv("HOME"), "confirm", "withdrawn"))
		return err == nil
	})
	if p.stored(t, long) != nil {
		t.Fatal("imported without an approval")
	}

	// The page may be closed meanwhile; the toolbar button says how it ended.
	s = p.settings(t)
	s.choose(t, small)
	question(t)
	p.x.EvalMain(t, s.page, `window.close()`)
	answer(t, true)
	p.badge(t, "✓")
	if p.stored(t, long) == nil {
		t.Fatal("not imported")
	}

	// What it left out is shown by the settings opened next, and by no later ones.
	s = p.settings(t)
	s.says(t, "Added 1")
	s.until(t, "what was left out", `document.getElementById("left-list").innerText.includes("notes") &&
		document.documentElement.scrollWidth <= document.documentElement.clientWidth`)
	p.x.EvalMain(t, s.page, `window.close()`)
	later := p.settings(t)
	later.until(t, "the button", `!document.getElementById("import").disabled`)
	if said := later.text(t, "main"); strings.Contains(said, "Added") {
		t.Fatalf("shown again: %q", said)
	}
}
