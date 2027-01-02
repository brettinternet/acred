package cli

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// client is the terminal UI's adapter, and asked what it put to the person.
func (h *harness) client(asked *[]string) (tuiClient, tui.Ask) {
	return tuiClient{deps: h.deps, reveals: revealDeny}, func(_ context.Context, question string) (bool, error) {
		*asked = append(*asked, question)
		return true, nil
	}
}

// The form saves what account add saves, and changes a name and what agents may
// do without a secret.
func TestTUISavesAsAccountAddDoes(t *testing.T) {
	h := newHarness(t)
	restore := h.approveSaves()
	h.prompt.answers = []string{"ann", testSeed, "4321"}
	h.run(t, ExitOK, "account", "add", "added", "--site", "example.com", "--agents", "confirm", "--match", "host",
		"--password-command", "echo from-command", "--field", "company=initech", "--secret-field", "pin")
	var asked []string
	client, ask := h.client(&asked)
	form := tui.Form{
		Name: "formed", Agents: vault.AgentsConfirm,
		Sites:    []tui.SiteInput{{Text: "example.com", Match: vault.MatchHost}},
		Username: tui.Input{Text: "ann"},
		Password: tui.Input{Text: "echo from-command", Source: tui.Command},
		TOTP:     tui.Input{Text: testSeed},
		Fields:   []tui.FieldInput{{Name: "company", Value: "initech"}, {Name: "pin", Value: "4321", Secret: true}},
	}
	client.deps = h.deps
	// The username is taken on the website, so the account that has it is offered.
	var second *tui.SecondCopy
	if _, err := client.Save(t.Context(), form, ask); !errors.As(err, &second) || second.Account.Alias != "added" {
		t.Fatalf("second copy: %v", err)
	}
	form.Anyway = true
	if name, err := client.Save(t.Context(), form, ask); err != nil || name != "formed" {
		t.Fatalf("save: %q, %v", name, err)
	}
	restore()
	added, formed := whole(t, h.store, "added"), whole(t, h.store, "formed")
	added.Alias, added.SavedAt = formed.Alias, formed.SavedAt
	if !reflect.DeepEqual(added, formed) {
		t.Errorf("formed = %+v %v, want %+v %v", formed, formed.SecretValues, added, added.SecretValues)
	}

	// Without a dialog, letting agents do more takes a yes in the terminal UI.
	client, ask = h.client(&asked)
	client.deps.Confirmer = nil
	keep := tui.Input{Keep: true}
	edit := tui.Form{
		Alias: "formed", SavedAt: formed.SavedAt, Name: "renamed", Agents: vault.AgentsAllow,
		Sites:    []tui.SiteInput{{Text: "https://example.com", Match: vault.MatchWebsite}},
		Username: keep, Password: keep, TOTP: keep,
		Fields: []tui.FieldInput{{Name: "company", Keep: true}, {Name: "pin", Secret: true, Keep: true}},
	}
	asked = nil
	if _, err := client.Save(t.Context(), edit, ask); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "Let agents use") {
		t.Errorf("asked %q", asked)
	}
	renamed := whole(t, h.store, "renamed")
	formed.Alias, formed.SavedAt, formed.Agents, formed.Match = "renamed", renamed.SavedAt, renamed.Agents, renamed.Match
	if !reflect.DeepEqual(renamed, formed) || renamed.Agents != vault.AgentsAllow || len(renamed.Match) != 0 {
		t.Errorf("renamed = %+v", renamed)
	}

	// A site added to it is named in a question, which nothing above was, and a
	// generated password is one of account add's.
	asked = nil
	more := edit
	more.Alias, more.Name, more.SavedAt = "renamed", "renamed", renamed.SavedAt
	more.Sites = []tui.SiteInput{edit.Sites[0], {Text: "other.example"}}
	more.Password = tui.Input{Source: tui.Generated}
	if _, err := client.Save(t.Context(), more, ask); err != nil {
		t.Fatalf("another site: %v", err)
	}
	if !reflect.DeepEqual(asked, []string{"Also fill renamed on https://other.example?"}) {
		t.Errorf("asked %q", asked)
	}
	renamed = whole(t, h.store, "renamed")
	if len(renamed.Password) != 24 || renamed.PasswordCommand != "" {
		t.Errorf("generated %d characters, command %q", len(renamed.Password), renamed.PasswordCommand)
	}

	// A blank TOTP secret does not remove the saved one unsaid.
	blank := edit
	blank.Alias, blank.Name, blank.SavedAt, blank.TOTP = "renamed", "renamed", renamed.SavedAt, tui.Input{Text: " "}
	var refusal *tui.FieldError
	if _, err := client.Save(t.Context(), blank, ask); !errors.As(err, &refusal) || refusal.Place != tui.PlaceTOTP {
		t.Errorf("blank TOTP secret: %v", err)
	}
	if got := whole(t, h.store, "renamed"); got.TOTP == nil {
		t.Error("the TOTP secret is gone")
	}

	// A refusal is of its place, and repeats nothing.
	const typed = "zqx-1890-refused!"
	for place, refused := range map[tui.Place]func(*tui.Form){
		tui.PlaceSite:       func(f *tui.Form) { f.Sites[0].Text = typed },
		tui.PlaceName:       func(f *tui.Form) { f.Name = typed + " two words" },
		tui.PlaceTOTP:       func(f *tui.Form) { f.TOTP.Text = typed },
		tui.PlacePassword:   func(f *tui.Form) { f.Password = tui.Input{Text: typed + "\t"} },
		tui.PlaceFieldName:  func(f *tui.Form) { f.Fields[0].Name = typed + "=" },
		tui.PlaceFieldValue: func(f *tui.Form) { f.Fields[1].Value = typed + "\t" },
	} {
		bad := form
		bad.Name, bad.Sites = "other", []tui.SiteInput{{Text: "example.com"}}
		bad.Fields = []tui.FieldInput{form.Fields[0], form.Fields[1]}
		refused(&bad)
		_, err := client.Save(t.Context(), bad, ask)
		var at *tui.FieldError
		if !errors.As(err, &at) || at.Place != place || strings.Contains(at.Message, "zqx") {
			t.Errorf("place %d: %#v", place, err)
		}
	}
}

// A path typed for a site is the page to open, one that is removed opens the
// root, and one that the form could not show stays.
func TestTUIFormSetsThePage(t *testing.T) {
	h := newHarness(t)
	var asked []string
	client, ask := h.client(&asked)
	keep := tui.Input{Keep: true}
	save := func(alias string, sites ...string) error {
		t.Helper()
		form := tui.Form{Name: "work", Username: tui.Input{Text: "ann"}, Password: tui.Input{Text: "typed-password"}}
		if alias != "" {
			form.Alias, form.SavedAt = alias, whole(t, h.store, alias).SavedAt
			form.Username, form.Password = keep, keep
		}
		for _, site := range sites {
			form.Sites = append(form.Sites, tui.SiteInput{Text: site})
		}
		_, err := client.Save(t.Context(), form, ask)
		return err
	}
	opens := func(want string) {
		t.Helper()
		got := whole(t, h.store, "work")
		if got.Page != want || !reflect.DeepEqual(got.Origins, []string{"https://example.com"}) {
			t.Fatalf("opens %q on %v, want %q", got.Page, got.Origins, want)
		}
	}
	for _, step := range []struct{ alias, site, want string }{
		{"", "example.com/login?next=x", "https://example.com/login"},
		{"work", "https://example.com/login", "https://example.com/login"},
		{"work", "https://example.com/signin#top", "https://example.com/signin"},
		{"work", "https://example.com", "https://example.com/"},
	} {
		if err := save(step.alias, step.site); err != nil {
			t.Fatalf("%s: %v", step.site, err)
		}
		opens(step.want)
	}
	if len(asked) != 0 {
		t.Errorf("a page of a saved site asked %q", asked)
	}
	var refusal *tui.FieldError
	err := save("work", "https://example.com/a", "https://other.example/b")
	if !errors.As(err, &refusal) || refusal.Place != tui.PlaceSite || refusal.Index != 1 {
		t.Errorf("two pages: %#v", err)
	}

	// The form shows no page of a pattern.
	err = (&vault.Service{Store: h.store}).Save(t.Context(), vault.Account{
		Alias: "wild", Origins: []string{"https://*.example.com"}, Username: "ann", Password: "kept",
		Page: "https://id.example.com/login", CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	form := tui.Form{
		Alias: "wild", Name: "wild", SavedAt: whole(t, h.store, "wild").SavedAt,
		Sites: []tui.SiteInput{{Text: "https://*.example.com"}}, Username: tui.Input{Text: "bob"}, Password: keep,
	}
	if _, err := client.Save(t.Context(), form, ask); err != nil {
		t.Fatal(err)
	}
	if got := whole(t, h.store, "wild"); got.Username != "bob" || got.Page != "https://id.example.com/login" {
		t.Errorf("wild = %q opens %q", got.Username, got.Page)
	}
}

// An edit that keeps what reading permits and saving refuses still saves: an
// old name, a wildcard at what is now a public suffix, and values with control
// characters.
func TestEditKeepsWhatASaveWouldRefuse(t *testing.T) {
	h := newHarness(t)
	const name = "zero\u200bwidth"
	meta := `{"origins":["https://*.github.io"],"fields":["username","password"],"username":"a\tb",` +
		`"values":{"company":"c\td"},"created_via":"cli","saved_at":"2026-01-02T03:04:05Z"}`
	if err := h.store.Put(t.Context(), name, []byte(meta), []byte(`{"password":"e\tf"}`)); err != nil {
		t.Fatal(err)
	}
	before := whole(t, h.store, name)
	var asked []string
	client, ask := h.client(&asked)
	keep := tui.Input{Keep: true}
	form := tui.Form{
		Alias: name, SavedAt: before.SavedAt, Name: name, Agents: vault.AgentsDeny,
		Sites:    []tui.SiteInput{{Text: "https://*.github.io", Match: vault.MatchWebsite}},
		Username: keep, Password: keep,
		Fields: []tui.FieldInput{{Name: "company", Keep: true}},
	}
	if _, err := client.Save(t.Context(), form, ask); err != nil {
		t.Fatalf("edit: %v", err)
	}
	after := whole(t, h.store, name)
	before.Agents, before.SavedAt = vault.AgentsDeny, after.SavedAt
	if !reflect.DeepEqual(after, before) {
		t.Errorf("after = %+v", after)
	}
	// A name that is changed is held to the rule for one.
	form.Name, form.SavedAt = "café", after.SavedAt
	var at *tui.FieldError
	if _, err := client.Save(t.Context(), form, ask); !errors.As(err, &at) || at.Place != tui.PlaceName ||
		at.Message != vault.NameRule {
		t.Errorf("new name: %v", err)
	}
}

// No edit leaves a command that could not be approved again, which a backup of
// the whole store refuses.
func TestEditStaysAskable(t *testing.T) {
	h, _ := backupHarness(t)
	long := func(i int) string { return "https://" + strings.Repeat("h", 50) + strconv.Itoa(i) + ".example" }
	// Sites that leave room for the question with a short name, and not one of 64.
	origins := []string{long(0), long(1), long(2), long(3)}
	meta := `{"origins":["` + strings.Join(origins, `","`) +
		`"],"fields":["password"],"created_via":"cli","saved_at":"2026-01-02T03:04:05Z"}`
	if err := h.store.Put(t.Context(), "c", []byte(meta), []byte(`{"password_command":"echo p"}`)); err != nil {
		t.Fatal(err)
	}
	before := whole(t, h.store, "c")
	var asked []string
	client, ask := h.client(&asked)
	client.deps.Confirmer = nil
	form := tui.Form{
		Alias: "c", SavedAt: before.SavedAt, Name: "c", Agents: vault.AgentsAllow,
		Password: tui.Input{Keep: true},
	}
	for _, o := range origins {
		form.Sites = append(form.Sites, tui.SiteInput{Text: o})
	}
	renamed, sites := form, form
	renamed.Name = strings.Repeat("n", 64)
	sites.Sites = slices.Clone(form.Sites)
	for i := range 8 {
		sites.Sites = append(sites.Sites, tui.SiteInput{Text: long(4 + i)})
	}
	for place, edit := range map[tui.Place]tui.Form{tui.PlaceName: renamed, tui.PlaceSite: sites} {
		var at *tui.FieldError
		if _, err := client.Save(t.Context(), edit, ask); !errors.As(err, &at) || at.Place != place {
			t.Errorf("place %d: %v", place, err)
		}
	}
	if got := whole(t, h.store, "c"); len(asked) != 0 || !reflect.DeepEqual(got, before) {
		t.Errorf("asked %q, account %+v", asked, got)
	}

	// Agents' websites, set one save or one command at a time, stop at the limit.
	var wide []string
	for i := range 8 {
		wide = append(wide, long(i))
	}
	for _, name := range []string{"w", "m"} {
		meta := `{"origins":["` + strings.Join(wide, `","`) +
			`"],"fields":["password"],"created_via":"cli","saved_at":"2026-01-02T03:04:05Z"}`
		if err := h.store.Put(t.Context(), name, []byte(meta), []byte(`{"password":"<password>"}`)); err != nil {
			t.Fatal(err)
		}
	}
	each := tui.Form{Alias: "w", Name: "w", Agents: vault.AgentsAllow, Password: tui.Input{Keep: true}}
	for _, o := range wide {
		each.Sites = append(each.Sites, tui.SiteInput{Text: o})
	}
	var refused *tui.FieldError
	set := 0
	for ; set < len(wide) && refused == nil; set++ {
		each.SavedAt, each.Sites[set].Match = whole(t, h.store, "w").SavedAt, vault.MatchWebsiteAgents
		if _, err := client.Save(t.Context(), each, ask); err != nil && !errors.As(err, &refused) {
			t.Fatal(err)
		}
	}
	if refused == nil || refused.Place != tui.PlaceSite || refused.Index != set-1 {
		t.Errorf("a choice at a time: %d saved, %+v", set, refused)
	}

	questions := 0
	grant := terminalGrant
	grant.loosen = func(context.Context, confirm.Change) error { questions++; return nil }
	var err error
	set = 0
	for ; set < len(wide) && err == nil; set++ {
		_, err = (operations{h.deps, grant}).setMatch(t.Context(), "m", wide[set], vault.MatchWebsiteAgents)
	}
	if !acrederr.IsCode(err, acrederr.NotPermitted) || questions != set-1 {
		t.Errorf("--match: %d asked of %d, %v", questions, set, err)
	}
	h.backUp(t)

	// A new command under a new name is asked about by both.
	asked = nil
	form.Name, form.Password = "d", tui.Input{Text: "echo q", Source: tui.Command}
	if _, err := client.Save(t.Context(), form, ask); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], `"c" with one named "d"`) {
		t.Errorf("asked %q", asked)
	}
}
