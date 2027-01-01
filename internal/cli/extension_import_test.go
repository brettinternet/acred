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
			if got.Added != 2 || got.Here != 0 || got.Skipped != 1 || len(got.Skips) != 1 || got.Skips[0].Name != "plain" ||
				!strings.Contains(got.Skips[0].Reason, "acred import --allow-http") {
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
		"nothing of them": login("", "", ""),
	}
	answer := func(file string) string {
		t.Helper()
		id := h.imports(importHeader + file)
		got := h.wants(id, "")
		return string(got.Result)
	}
	want := answer(same)
	if want != `{"added":0,"here":1,"skipped":0}` {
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

// The worst names and counts of a file stay within a message the browser takes.
func TestExtensionImportAnswerFits(t *testing.T) {
	h := startBrowserHost(t, "", true)
	hostile := strings.Repeat("\x1b\u202e<&", 2000) // escape codes and right-to-left text
	var file strings.Builder
	file.WriteString(importHeader)
	for i := range 20000 {
		name := fmt.Sprint(i)
		if i < maxSkips {
			name = hostile[:600] // 20000 of 10 kB would be over what a file may be
		}
		file.WriteString(name + ",,,,,\n")
	}
	r := h.wants(h.imports(file.String()), "")
	var got importResult
	if err := json.Unmarshal(r.Result, &got); err != nil {
		t.Fatal(err)
	}
	if got.Skipped != 20000 || len(got.Skips) != maxSkips || got.More != 20000-maxSkips || len(r.raw) >= 1<<20 {
		t.Fatalf("skipped %d, named %d, more %d, %d bytes", got.Skipped, len(got.Skips), got.More, len(r.raw))
	}
	one := h.wants(h.imports(importHeader+strings.Repeat("\x1b\u202e", 5000)+",,,,,\n"), "")
	if len(one.raw) > 2000 {
		t.Fatalf("a 10 kB name makes %d bytes", len(one.raw))
	}
}
