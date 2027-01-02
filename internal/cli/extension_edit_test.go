package cli

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// typedPassword is made up.
const typedPassword = "typed-password" // gitleaks:allow

// hold saves the account that the edit tests change, made at the terminal with
// one of everything an edit may keep.
func (h *browserHost) hold() {
	h.t.Helper()
	seed, err := parseSeed(fakeSeed)
	if err != nil {
		h.t.Fatal(err)
	}
	err = (&vault.Service{Store: h.store}).Save(h.t.Context(), vault.Account{
		Alias: "work", Origins: []string{"https://bank.example", "http://intranet.example"}, TOTP: seed,
		UsernameCommand: "echo ann", Password: "kept-password", CreatedVia: vault.CreatedViaCLI, // gitleaks:allow (made up)
		Values: map[string]string{"company": "initech"}, SecretValues: map[string]string{"pin": fakePassword},
	}, true)
	if err != nil {
		h.t.Fatal(err)
	}
}

// edit is an edit of "work" as the popup sends it when nothing was touched.
func (h *browserHost) edit(change map[string]any) map[string]any {
	h.t.Helper()
	viewed := h.viewed("work")
	args := map[string]any{
		"alias": "work", "origins": viewed.Origins, "agents": viewed.Agents,
		"replaces": map[string]any{"alias": "work", "saved_at": viewed.SavedAt},
		"keep":     []string{"username", "password", "totp", "pin"},
		"fields":   map[string]string{"company": "initech"},
	}
	for k, v := range change {
		args[k] = v
	}
	return args
}

func (h *browserHost) viewed(alias string) viewedAccount {
	h.t.Helper()
	r := h.wants(h.send("view", map[string]any{"alias": alias}), "")
	var viewed viewedAccount
	if err := json.Unmarshal(r.Result, &viewed); err != nil {
		h.t.Fatal(err)
	}
	return viewed
}

// reply fails the test on any answer that holds a secret of the account.
func TestExtensionViewSendsNoSecret(t *testing.T) {
	// Seeing an account changes nothing, so deny leaves it.
	h := startBrowserHost(t, "deny", false)
	h.hold()
	viewed := h.viewed("work")
	want := []viewedValue{
		{Name: "username", Command: true},
		{Name: "password", Secret: true},
		{Name: "totp", Secret: true},
		{Name: "company", Value: "initech"},
		{Name: "pin", Secret: true},
	}
	if !reflect.DeepEqual(viewed.Fields, want) || viewed.Agents != vault.AgentsAllow {
		t.Fatalf("view = %+v", viewed)
	}
}

func TestExtensionEditKeepsWhatItKeeps(t *testing.T) {
	h := startBrowserHost(t, "", true)
	h.hold()
	before := h.account("work")
	id := h.send("save", h.edit(map[string]any{"password": typedPassword, "keep": []string{"username", "totp", "pin"}}))
	q := h.question()
	want := confirm.Change{
		Operation: confirm.Edit, Alias: "work", Origins: before.Origins, Changed: []string{"password"}, Fixed: true,
	}
	if !reflect.DeepEqual(q.change, want) {
		t.Fatalf("asked %+v, want %+v", q.change, want)
	}
	q.answer <- true
	h.wants(id, "")
	after := h.account("work")
	expected := *before
	expected.Password, expected.SavedAt = typedPassword, after.SavedAt
	expected.Previous = []vault.PreviousPassword{{Password: before.Password, Replaced: after.SavedAt, Origins: before.Origins}}
	if !reflect.DeepEqual(*after, expected) {
		t.Fatalf("after = %+v %v, want %+v %v", after, after.SecretValues, expected, expected.SecretValues)
	}
}

// One question says all that the edit does, and names no value.
func TestExtensionEditAsksOnce(t *testing.T) {
	h := startBrowserHost(t, "", true)
	h.hold()
	id := h.send("save", h.edit(map[string]any{
		"alias":    "job",
		"origins":  []string{"https://bank.example", "https://other.example"},
		"password": typedPassword, "keep": []string{"username", "pin"},
		"fields": map[string]string{"office": "north"},
		"agents": "confirm", "match": map[string]string{"https://bank.example": "website-agents"},
	}))
	q := h.question()
	text, err := q.change.Text()
	const want = `let the account "work" also be filled on https://other.example, change its password, ` +
		`remove its TOTP secret and "company", add "office" to it, remove the site http://intranet.example from it, ` +
		`rename it to "job", let agents use it, asking you each time, and let agents use it anywhere on bank.example`
	if err != nil || text != want {
		t.Fatalf("asked %q, %v; want %q", text, err, want)
	}
	q.answer <- false
	h.wants(id, acrederr.NotPermitted)
	if a := h.account("work"); a.Password != "kept-password" || h.account("job") != nil {
		t.Fatal("a declined edit changed the account")
	}
}

// The popup changes the page to open, which the question says and which is only
// on a site of the account.
func TestExtensionEditSetsThePage(t *testing.T) {
	h := startBrowserHost(t, "", true)
	h.hold()
	edit := func(opens string) {
		t.Helper()
		change := map[string]any{}
		if opens != "" {
			change["opens"] = opens
		}
		id := h.send("save", h.edit(change))
		q := h.question()
		want := confirm.Change{Operation: confirm.Edit, Alias: "work", Origins: h.account("work").Origins, Page: true, Fixed: true}
		if !reflect.DeepEqual(q.change, want) {
			t.Fatalf("asked %+v, want %+v", q.change, want)
		}
		q.answer <- true
		h.wants(id, "")
	}
	const page = "https://bank.example/login"
	edit(page)
	if got := h.viewed("work"); got.Opens != page || got.Page != page {
		t.Fatalf("view opens %q and shows %q", got.Opens, got.Page)
	}
	h.wants(h.send("save", h.edit(map[string]any{"opens": "https://evil.example/login"})), "usage")
	edit("") // the path was removed from its site
	if got := h.viewed("work"); got.Opens != "https://bank.example/" || got.Page != "" {
		t.Fatalf("view opens %q and shows %q", got.Opens, got.Page)
	}
}

// A kept secret reaches a new site, and agents get more, only by asking, under
// allow too.
func TestExtensionEditAsksUnderAllow(t *testing.T) {
	sites := []string{"https://bank.example", "http://intranet.example", "https://other.example"}
	adding := map[string]any{"origins": sites}
	t.Run("asks", func(t *testing.T) {
		h := startBrowserHost(t, "allow", true)
		h.hold()
		asked := map[string]map[string]any{
			"site":  adding,
			"agent": {"match": map[string]string{"https://bank.example": "website-agents"}},
		}
		for change, asked := range asked {
			id := h.send("save", h.edit(asked))
			q := h.question()
			q.answer <- false
			h.wants(id, acrederr.NotPermitted)
			if a := h.account("work"); len(a.Origins) != 2 || len(a.Match) != 0 {
				t.Fatalf("%s: a declined edit changed the account", change)
			}
		}
		// Nothing more happens, so nothing is asked.
		h.wants(h.send("save", h.edit(map[string]any{"agents": "deny"})), "")
		id := h.send("save", h.edit(map[string]any{"agents": "allow"}))
		h.question().answer <- true
		h.wants(id, "")
		// Agents let do more again are asked about with the whole website that
		// the account has for them already.
		id = h.send("save", h.edit(asked["agent"]))
		h.question().answer <- true
		h.wants(id, "")
		h.wants(h.send("save", h.edit(map[string]any{"agents": "deny"})), "")
		id = h.send("save", h.edit(map[string]any{"agents": "allow"}))
		q := h.question()
		if !slices.Equal(q.change.Websites, []string{"bank.example"}) {
			t.Fatalf("asked %+v", q.change)
		}
		q.answer <- true
		h.wants(id, "")
	})
	t.Run("nobody to ask", func(t *testing.T) {
		h := startBrowserHost(t, "allow", false)
		h.hold()
		// The account has a command, which cannot be typed again.
		said := h.wants(h.send("save", h.edit(adding)), acrederr.NotPermitted).Error.Message
		if !strings.Contains(said, "acred tui") {
			t.Fatalf("advised %q", said)
		}
		if len(h.account("work").Origins) != 2 {
			t.Fatal("added with no way to ask")
		}
	})
	t.Run("every secret again", func(t *testing.T) {
		h := startBrowserHost(t, "allow", true)
		h.keep("work", "kept-password")
		args := extensionArgs("work")
		args["origins"] = []string{"https://bank.example", "https://other.example"}
		args["replaces"] = map[string]any{"alias": "work", "saved_at": h.viewed("work").SavedAt}
		h.wants(h.send("save", args), "")
		if a := h.account("work"); len(a.Origins) != 2 || a.Password != fakePassword {
			t.Fatalf("saved %+v", a)
		}
	})
}

// A request that says one thing twice is refused before anyone is asked, so that
// what is written cannot differ from what would have been asked about.
func TestExtensionRefusesWhatIsGivenTwice(t *testing.T) {
	h := startBrowserHost(t, "allow", true)
	h.hold()
	// Two spellings of one site, which the order of a map would choose between.
	twice := map[string]string{"https://bank.example": "host", "https://bank.example:443": "website-agents"}
	h.wants(h.send("save", h.edit(map[string]any{"match": twice})), "error")
	added := extensionArgs("new")
	added["match"] = twice
	h.wants(h.send("save", added), "error")
	// encoding/json takes either of two keys that differ in case.
	h.wants(h.send("save", h.edit(map[string]any{"Keep": []string{"username"}})), "usage")
	// A field's name is data, which the account's rule for names judges.
	added = extensionArgs("new")
	added["fields"] = map[string]string{"Pin": "1", "pin": "2"}
	if said := h.wants(h.send("save", added), "usage").Error.Message; !strings.Contains(said, "ignoring case") {
		t.Fatalf("said %q", said)
	}
	if a := h.account("work"); len(a.Match) != 0 || a.Password != "kept-password" || h.account("new") != nil {
		t.Fatalf("saved: %+v", a)
	}
}

// The line says each changed choice by its name in the form, which is true
// whatever the account's other sites cover.
func TestEditQuestionSaysTheChoice(t *testing.T) {
	const (
		apex, gist, bank   = "https://github.com", "https://gist.github.com", "https://bank.example"
		host, web, agents  = vault.MatchHost, vault.MatchWebsite, vault.MatchWebsiteAgents
		onlyThis, theWhole = ` to "Only this host" in `, ` to "Whole website" in `
	)
	for name, test := range map[string]struct {
		was, is map[string]string
		want    string
	}{
		"one site no longer the website for agents": {
			map[string]string{apex: agents, bank: agents}, map[string]string{apex: agents, bank: web},
			"set " + bank + theWhole + `the account "work"`,
		},
		"one of two websites narrowed": {
			map[string]string{apex: web, bank: web}, map[string]string{apex: web, bank: host},
			"set " + bank + onlyThis + `the account "work"`,
		},
		"one of two hosts of a website narrowed": {
			map[string]string{apex: web, gist: web}, map[string]string{apex: web, gist: host},
			"set " + gist + onlyThis + `the account "work"`,
		},
		"agents off one, another narrowed": {
			map[string]string{apex: agents, bank: web}, map[string]string{apex: web, bank: host},
			"set " + bank + onlyThis + `the account "work", and set ` + apex + theWhole + "it",
		},
		"both hosts of a website widened": {
			map[string]string{apex: host, gist: host}, map[string]string{apex: web, gist: web},
			"set " + apex + ", " + gist + theWhole + `the account "work"`,
		},
	} {
		sites := slices.Sorted(maps.Keys(test.is))
		// In the account's order, which is the apex first.
		if i := slices.Index(sites, apex); i > 0 {
			sites[0], sites[i] = sites[i], sites[0]
		}
		old := vault.Account{Alias: "work", Origins: sites, Match: test.was, Password: typedPassword}
		account := old
		account.Match = test.is
		text, err := editQuestion(old, account, confirm.Change{Alias: "work", Origins: sites}).Text()
		if err != nil || text != test.want {
			t.Errorf("%s: asked %q, %v; want %q", name, text, err, test.want)
		}
	}
}

// An edit lands only over the account that was viewed, and an added account
// over none.
func TestExtensionEditRefusesAChangedAccount(t *testing.T) {
	h := startBrowserHost(t, "", true)
	h.hold()
	stale := h.edit(nil)
	h.hold() // saved again
	r := h.wants(h.send("save", stale), "error")
	if len(h.asks) != 0 {
		t.Fatalf("asked about a stale edit: %s", r.raw)
	}
	id := h.send("save", h.edit(map[string]any{"password": typedPassword, "keep": []string{"username"}}))
	q := h.question()
	h.hold()
	q.answer <- true
	h.wants(id, "error")
	// Without replaces, a name that is taken is refused.
	h.wants(h.send("save", extensionArgs("work")), "error")
	kept := extensionArgs("new")
	kept["keep"] = []string{"password"}
	h.wants(h.send("save", kept), "usage")
	h.wants(h.send("save", h.edit(map[string]any{"keep": []string{"nothing"}})), "error")
	if a := h.account("work"); a.Password != "kept-password" || !slices.Equal(a.Origins,
		[]string{"https://bank.example", "http://intranet.example"}) {
		t.Fatalf("changed: %+v", a)
	}
}

// An account saved over MCP that a person edits is no longer MCP's to replace,
// and MCP cannot keep a value.
func TestExtensionEditFromMCP(t *testing.T) {
	h := startBrowserHost(t, "allow", false)
	deps := Dependencies{OpenStore: func(vault.Options) (vault.Store, error) { return h.store, nil }}
	s := serveMCP(t, deps, "--allow-save", "*")
	s.call(t, false, "save_account", saveArgs("work", "https://bank.example"))
	viewed := h.viewed("work")
	h.wants(h.send("save", map[string]any{
		"alias": "work", "origins": viewed.Origins, "keep": []string{"username", "password"},
		"replaces": map[string]any{"alias": "work", "saved_at": viewed.SavedAt},
	}), "")
	if a := h.account("work"); a.CreatedVia != vault.CreatedViaExtension {
		t.Fatalf("created via %s", a.CreatedVia)
	}
	if e := s.fail(t, "save_account", saveArgs("work", "https://bank.example")); e.Code != acrederr.NotPermitted {
		t.Fatalf("save_account = %+v", e)
	}
	for _, name := range []string{"keep", "replaces"} {
		args := saveArgs("new", "https://bank.example")
		args[name] = []string{"password"}
		if e := s.fail(t, "save_account", args); e.Code != "usage" {
			t.Fatalf("save_account with %s = %+v", name, e)
		}
	}
}
