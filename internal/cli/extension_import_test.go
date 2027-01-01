package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const importHeader = "name,url,username,password,totp,pin\n"

// line is one login of a CSV file.
func line(name, site, password string) string {
	return name + "," + site + "," + fakeUser + "," + password + ",,\n"
}

func (h *browserHost) imports(file string) int64 {
	return h.send("import", map[string]any{"data": []byte(file)})
}

func (h *browserHost) imported(id int64) importResult {
	h.t.Helper()
	r := h.wants(id, "")
	var got importResult
	if err := json.Unmarshal(r.Result, &got); err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h *browserHost) stored() []string {
	h.t.Helper()
	records, err := h.store.List(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	names := []string{}
	for _, r := range records {
		names = append(names, r.Alias)
	}
	return names
}

func TestExtensionImportIsApproved(t *testing.T) {
	file := importHeader + line("bank", "https://bank.example", fakePassword) +
		line("shop", "https://shop.example", fakePassword) + line("plain", "http://plain.example", fakePassword)
	for _, setting := range []string{"", "allow", "deny"} {
		t.Run(setting, func(t *testing.T) {
			h := startBrowserHost(t, setting, true)
			id := h.imports(file)
			if setting == "deny" {
				h.wants(id, acrederr.NotPermitted)
				if got := h.stored(); len(got) != 0 {
					t.Fatalf("deny stored %v", got)
				}
				return
			}
			if setting == "" {
				q := h.question()
				text, err := q.change.Text()
				if q.change.Operation != confirm.Import || err != nil || text != "add 2 accounts from a file" {
					t.Fatalf("asked %+v: %q, %v", q.change, text, err)
				}
				if got := h.stored(); len(got) != 0 {
					t.Fatalf("stored %v before the answer", got)
				}
				q.answer <- true
			}
			got := h.imported(id)
			if got.Added != 2 || got.Here != 0 || got.Skipped != 1 || len(got.Left) != 1 || got.Left[0].Name != "plain" ||
				!strings.Contains(got.Left[0].Why, "acred import --allow-http") {
				t.Fatalf("result = %+v", got)
			}
			account := h.account("bank")
			if account == nil || account.Agents != vault.AgentsDeny || account.CreatedVia != vault.CreatedViaExtension {
				t.Fatalf("account = %+v", account)
			}
			entries, err := h.log.Entries()
			if err != nil || len(entries) != 1 || entries[0].Operation != "import" || entries[0].Accounts != 2 ||
				entries[0].Alias != "" {
				t.Fatalf("activity = %+v, %v", entries, err)
			}
		})
	}
}

func TestExtensionImportRefused(t *testing.T) {
	file := importHeader + line("bank", "https://bank.example", fakePassword)
	t.Run("declined", func(t *testing.T) {
		h := startBrowserHost(t, "", true)
		id := h.imports(file)
		h.question().answer <- false
		h.wants(id, acrederr.NotPermitted)
		entries, err := h.log.Entries()
		if got := h.stored(); len(got) != 0 || len(entries) != 0 || err != nil {
			t.Fatalf("stored %v, recorded %+v, %v", got, entries, err)
		}
	})
	t.Run("denied while asked", func(t *testing.T) {
		h := startBrowserHost(t, "", true)
		id := h.imports(file)
		q := h.question()
		h.setting("deny")
		q.answer <- true
		h.wants(id, acrederr.NotPermitted)
		if got := h.stored(); len(got) != 0 {
			t.Fatalf("stored %v", got)
		}
	})
	t.Run("nobody to ask", func(t *testing.T) {
		h := startBrowserHost(t, "", false)
		r := h.wants(h.imports(file), acrederr.NotPermitted)
		if !strings.Contains(r.Error.Message, "acred import") || len(h.stored()) != 0 {
			t.Fatalf("refusal = %s, stored %v", r.raw, h.stored())
		}
	})
	t.Run("hostile files", func(t *testing.T) {
		h := startBrowserHost(t, "", true)
		for name, c := range map[string]struct{ file, says string }{
			"empty":    {"", "cannot import"},
			"cut off":  {`{"encrypted": false, "items": [{"type": 1, "login": {"password": "` + fakePassword, "cannot be read"},
			"backup":   {"acred-backup-1\n\x00\x00", "acred restore"},
			"not utf8": {"\xff\xfe\x00", "cannot import"},
		} {
			r := h.wants(h.imports(c.file), "error")
			if !strings.Contains(r.Error.Message, c.says) {
				t.Errorf("%s: %s", name, r.raw)
			}
		}
		if got := h.stored(); len(got) != 0 {
			t.Fatalf("stored %v", got)
		}
	})
}

// An agent can send files of its own, so the answer to one must not tell what an
// account here holds, and no secret is read that it could time.
func TestExtensionImportTellsNothingOfAccounts(t *testing.T) {
	h := startBrowserHost(t, "", true)
	seed, err := totp.Parse(fakeSeed)
	if err != nil {
		t.Fatal(err)
	}
	err = (&vault.Service{Store: h.store}).Save(t.Context(), vault.Account{
		Alias: "bank", Origins: []string{"https://bank.example"}, Username: fakeUser, Password: fakePassword,
		TOTP: &seed, SecretValues: map[string]string{"pin": "2468"}, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	reads := h.reads.Load()

	login := func(password, secret, pin string) string {
		return "bank,https://bank.example," + fakeUser + "," + password + "," + secret + "," + pin + "\n"
	}
	same := login(fakePassword, fakeSeed, "2468")
	files := map[string]string{
		"same":            same,
		"other password":  login("guess", fakeSeed, "2468"),
		"other TOTP":      login(fakePassword, "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "2468"),
		"other field":     login(fakePassword, fakeSeed, "0000"),
		"nothing of them": login("", "", "1111"),
		// What an account would not get is not listed for one that is here.
		"a Steam secret": login(fakePassword, "steam://JBSWY3DPEHPK3PXP", "2468"),
	}
	answer := func(file string) string {
		t.Helper()
		id := h.imports(importHeader + file)
		got := h.wants(id, "")
		return string(got.Result)
	}
	want := answer(same)
	if want != `{"added":0,"here":1,"skipped":0,"columns":"1 column that acred does not read"}` {
		t.Fatalf("result = %s", want)
	}
	for name, file := range files {
		if got := answer(file); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	// Nor do the question and the counts, beside a new login.
	var questions []confirm.Change
	var answers []string
	for _, file := range files {
		id := h.imports(importHeader + file + line("shop", "https://shop.example", fakePassword))
		q := h.question()
		questions = append(questions, q.change)
		q.answer <- false
		answers = append(answers, h.wants(id, acrederr.NotPermitted).Error.Message)
	}
	for i := range questions {
		if questions[i].Accounts != 1 || answers[i] != answers[0] {
			t.Errorf("asked %+v and answered %q", questions[i], answers[i])
		}
	}
	if got := h.reads.Load() - reads; got != 0 {
		t.Fatalf("%d secrets read", got)
	}
}

// An account stands for one login of the file, so that importing again after a
// stop adds the rest.
func TestExtensionImportResumes(t *testing.T) {
	h := startBrowserHost(t, "allow", true)
	first := line("bank", "https://bank.example", fakePassword)
	h.imported(h.imports(importHeader + first))
	both := importHeader + first + line("bank", "https://bank.example", "second-password")
	if got := h.imported(h.imports(both)); got.Added != 1 || got.Here != 1 {
		t.Fatalf("result = %+v", got)
	}
	if got := h.imported(h.imports(both)); got.Added != 0 || got.Here != 2 {
		t.Fatalf("again = %+v", got)
	}
}

// What comes while the question is open is left alone.
func TestExtensionImportOnlyAdds(t *testing.T) {
	h := startBrowserHost(t, "", true)
	id := h.imports(importHeader + line("bank", "https://bank.example", fakePassword) +
		line("shop", "https://shop.example", fakePassword))
	q := h.question()
	// One with the login of the first, and one with the name of the second.
	for _, account := range []vault.Account{
		{Alias: "mine", Origins: []string{"https://bank.example"}, Username: fakeUser, Password: "kept-password"}, // gitleaks:allow (made up)
		{Alias: "shop", Origins: []string{"https://other.example"}, Password: "kept-password"},                    // gitleaks:allow (made up)
	} {
		account.CreatedVia = vault.CreatedViaCLI
		if err := (&vault.Service{Store: h.store}).Save(t.Context(), account, false); err != nil {
			t.Fatal(err)
		}
	}
	q.answer <- true
	if got := h.imported(id); got.Added != 1 || got.Here != 1 {
		t.Fatalf("result = %+v", got)
	}
	if h.account("bank") != nil || h.account("shop").Password != "kept-password" ||
		h.account("mine").Password != "kept-password" || h.account("shop-2") == nil {
		t.Fatalf("stored %v", h.stored())
	}
}

// The page says to delete the file once nothing more is needed from it, so the
// answer names what of it no account got.
func TestExtensionImportNamesWhatIsLeft(t *testing.T) {
	h := startBrowserHost(t, "allow", true)
	h.keep("here", "kept-password")
	file := `{"encrypted": false, "items": [
		{"type": 1, "name": "game", "notes": "words", "login": {"uris": [{"uri": "https://game.example"}],
			"username": "u", "password": "p", "totp": "steam://JBSWY3DPEHPK3PXP"}},
		{"type": 1, "name": "here", "notes": "words", "login": {"uris": [{"uri": "https://bank.example"}],
			"password": "p", "totp": "steam://JBSWY3DPEHPK3PXP"}},
		{"type": 2, "name": "recovery codes", "notes": "words"}]}`
	got := h.imported(h.imports(file))
	if got.Added != 1 || got.Here != 1 || got.Skipped != 0 || len(got.Left) != 2 {
		t.Fatalf("result = %+v", got)
	}
	if game := got.Left[0]; game.Name != "game" || !strings.Contains(game.Why, "left out: ") ||
		!strings.Contains(game.Why, "TOTP secret") || !strings.Contains(game.Why, "notes") {
		t.Fatalf("game = %+v", game)
	}
	if note := got.Left[1]; note.Name != "recovery codes" || !strings.Contains(note.Why, "not a login") {
		t.Fatalf("note = %+v", note)
	}
}

// The same file again adds nothing, though its logins share sites.
func TestExtensionImportAgainAddsNothing(t *testing.T) {
	h := startBrowserHost(t, "allow", true)
	login := func(name, password string, sites ...string) string {
		uris := make([]string, len(sites))
		for i, site := range sites {
			uris[i] = `{"uri": "https://` + site + `.example"}`
		}
		return `{"type": 1, "name": "` + name + `", "login": {"uris": [` + strings.Join(uris, ",") +
			`], "username": "u", "password": "` + password + `"}}` // gitleaks:allow (made up)
	}
	file := `{"encrypted": false, "items": [` +
		login("zz", "one", "a", "b") + "," + login("aa", "two", "a", "t") + "," + login("bb", "three", "t") + `]}`
	if got := h.imported(h.imports(file)); got.Added != 3 {
		t.Fatalf("result = %+v", got)
	}
	if got := h.imported(h.imports(file)); got.Added != 0 || got.Here != 3 {
		t.Fatalf("again = %+v", got)
	}
}

// A skipped login is named, however many added ones before it lack something.
func TestExtensionImportNamesSkippedFirst(t *testing.T) {
	h := startBrowserHost(t, "allow", true)
	file := "name,url,username,password,note\n"
	for i := range 150 {
		file += fmt.Sprintf("n%d,https://%d.example,u,p,words\n", i, i)
	}
	got := h.imported(h.imports(file + "plain,http://plain.example,u,p,\n"))
	if got.Added != 150 || got.Skipped != 1 || len(got.Left) != 151 || got.More != 0 || got.Left[0].Name != "plain" {
		t.Fatalf("added %d, skipped %d, named %d, more %d", got.Added, got.Skipped, len(got.Left), got.More)
	}
}

// The worst names, reasons, and counts of a file stay within a message the
// browser takes, and no entry is cut to fit.
func TestExtensionImportAnswerFits(t *testing.T) {
	h := startBrowserHost(t, "allow", true)
	// Escape codes and right-to-left text, of which JSON takes the most room.
	hostile := strings.Repeat("\x1b\u202e<&", 100)
	var items []map[string]any
	var fields []map[string]any
	for i := range 20 {
		fields = append(fields, map[string]any{"type": 2, "name": fmt.Sprint(i, hostile), "value": "true"})
	}
	const logins = 100 // whose reasons alone are more than an answer holds
	for i := range 20000 {
		item := map[string]any{"type": 2, "name": fmt.Sprint(i)}
		if i < logins {
			item = map[string]any{"type": 1, "name": hostile, "fields": fields, "login": map[string]any{
				"uris": []map[string]any{{"uri": fmt.Sprintf("https://%d.example", i)}}, "password": "p",
			}}
		}
		items = append(items, item)
	}
	file, err := json.Marshal(map[string]any{"encrypted": false, "items": items})
	if err != nil {
		t.Fatal(err)
	}
	r := h.wants(h.imports(string(file)), "")
	var got importResult
	if err := json.Unmarshal(r.Result, &got); err != nil {
		t.Fatal(err)
	}
	if got.Added != logins || len(got.Left) == 0 || len(got.Left)+got.More != 20000 || len(r.raw) > maxAnswer {
		t.Fatalf("added %d, named %d, more %d, %d bytes", got.Added, len(got.Left), got.More, len(r.raw))
	}
	for _, left := range got.Left {
		if strings.HasPrefix(left.Why, "left out: ") && strings.Count(left.Why, "the field ") != len(fields) {
			t.Fatalf("an entry was cut: %q, %q", left.Name, left.Why)
		}
	}
}
