package cli

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// The values of the made-up exports, which no output may hold.
const (
	importSeed   = "KRSXG5CTMVRXEZLUKRSXG5CTMVRXEZLU" // gitleaks:allow (test fixture)
	importQuoted = `Quoted"pass,word`                 // gitleaks:allow (test fixture)
	importBroken = "Broken-line-pass"                 // gitleaks:allow (test fixture)
	importPIN    = "Field-value-4711"
	importNote   = "Note-content-0815"
	importSteam  = "STEAMSEEDSTEAMSEED"
	importUserPw = "Userinfo-pass-1"
)

var importValues = []string{
	importSeed, "Quoted", importBroken, "Line-break-pass", importPIN, importNote, importSteam, importUserPw, "Second-pass",
}

// importHarness is a harness at a terminal.
func importHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.deps.IsTerminal = func(io.Writer) bool { return true }
	return h
}

// exportFile writes a made-up export.
func exportFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func onePUX(t *testing.T, data string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range map[string]string{"export.data": data, "files/x___y": importNote} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return exportFile(t, b.String())
}

// importRun runs import and checks that no value of the file is in the output.
func (h *harness) importRun(t *testing.T, wantCode int, answers []string, args ...string) string {
	t.Helper()
	h.prompt.answers, h.prompt.prompts = answers, nil
	out, errOut := h.run(t, wantCode, append([]string{"import"}, args...)...)
	all := out + errOut + strings.Join(h.prompt.prompts, "\n") + strings.Join(h.prompt.said, "\n")
	for _, value := range importValues {
		if strings.Contains(all, value) {
			t.Fatalf("output holds the value %q: %s", value, all)
		}
	}
	if wantCode == ExitOK && len(h.prompt.answers) > 0 {
		t.Fatalf("not asked for %q: %s", h.prompt.answers, all)
	}
	return all
}

// whole is an account of the store, with its secret.
func (h *harness) whole(t *testing.T, name string) vault.Account {
	t.Helper()
	accounts := &vault.Service{Store: h.store}
	summary, err := accounts.Lookup(t.Context(), name)
	if err != nil {
		t.Fatalf("%q: %v", name, err)
	}
	a, err := accounts.Reveal(t.Context(), summary)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (h *harness) names(t *testing.T) []string {
	t.Helper()
	return slices.Sorted(maps.Keys(snapshot(t, h.store)))
}

func mustContain(t *testing.T, all string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(all, want) {
			t.Errorf("output lacks %q:\n%s", want, all)
		}
	}
}

func TestImportOfEachFormat(t *testing.T) {
	quoted := `"Quoted""pass,word"`
	type account struct {
		name, username, password string
		sites                    []string
		totp                     bool
	}
	github := account{"github", "ann", importQuoted, []string{"https://github.com"}, true}
	for _, c := range []struct {
		manager string
		path    func(*testing.T) string
		want    []account
		output  []string
	}{
		{
			// Chrome writes a row for each site of a credential, and so do Edge and Brave.
			manager: "Chrome",
			path: func(t *testing.T) string {
				return exportFile(t, "\ufeffname,url,username,password,note\r\n"+
					"github,https://github.com/login,ann,"+quoted+",\r\n"+
					"github,https://gist.github.com/,ann,"+quoted+",\r\n"+
					"github,https://github.com/session,ann,"+quoted+","+importNote+"\r\n"+
					"app,android://"+importUserPw+"@com.example.app/,ann,x,\r\n"+
					"lines,https://lines.example,ann,\"Line-break-pass\nmore\",\r\n"+
					"short,https://short.example,ann,"+importBroken+"\r\n")
			},
			want: []account{
				{"github", "ann", importQuoted, []string{"https://github.com"}, false},
				{"github-2", "ann", importQuoted, []string{"https://gist.github.com"}, false},
			},
			output: []string{
				"skipped: the file has it twice", "skipped: it has no site that acred can use",
				"skipped: a password has no control characters", "skipped: line 8 has 4 columns, and the first line 5",
				"notes (1): github", "Added 2, changed 0, already here 0, skipped 4", "still holds every password",
			},
		},
		{
			manager: "Firefox",
			path: func(t *testing.T) string {
				return exportFile(t, `"url","username","password","httpRealm","formActionOrigin","guid"`+"\r\n"+
					`"https://www.mozilla.example","ann",`+quoted+`,,"https://www.mozilla.example","{1}"`+"\r\n"+
					`"http://intranet.example","ann","x",,,"{2}"`+"\r\n")
			},
			want: []account{{"mozilla.example", "ann", importQuoted, []string{"https://www.mozilla.example"}, false}},
			output: []string{
				"skipped: http on a host that is not this machine needs --allow-http",
				"columns that acred does not read: formActionOrigin, guid",
			},
		},
		{
			manager: "Apple Passwords",
			path: func(t *testing.T) string {
				return exportFile(t, "Title,URL,Username,Password,Notes,OTPAuth\n"+
					"github (ann),https://github.com/,ann,"+quoted+",,otpauth://totp/x?secret="+importSeed+"\n"+
					"steam,https://steam.example/,ann,x,,otpauth://totp/x?secret="+importSteam+"&encoder=steam\n")
			},
			want:   []account{github, {"steam", "ann", "x", []string{"https://steam.example"}, false}},
			output: []string{"the TOTP secret: an otpauth URI with an encoder"},
		},
		{
			manager: "LastPass",
			path: func(t *testing.T) string {
				return exportFile(t, "url,username,password,totp,extra,name,grouping,fav\n"+
					"https://github.com,ann,"+quoted+","+importSeed+",\""+importNote+"\nsecond\",github,Work,0\n"+
					"http://sn,,,,"+importNote+",wifi,,0\n"+
					"http://,ann,x,,,nowhere,,0\n")
			},
			want:   []account{github},
			output: []string{"secure note, which is not a login (1): wifi", "skipped: it has no site", "grouping"},
		},
		{
			manager: "KeePassXC",
			path: func(t *testing.T) string {
				return exportFile(t, `"Group","Title","Username","Password","URL","Notes","TOTP","Icon"`+"\n"+
					`"Root","github","ann",`+quoted+`,"github.com","","otpauth://totp/g?secret=`+importSeed+`&period=30&digits=6","0"`+"\n"+
					`"Root/Recycle Bin","old","ann","x","old.example","","","0"`+"\n")
			},
			want:   []account{github},
			output: []string{"skipped: it is in the recycle bin"},
		},
		{
			manager: "Bitwarden",
			path: func(t *testing.T) string {
				return exportFile(t, `{"encrypted":false,"folders":[],"items":[
{"type":1,"name":"github","notes":"`+importNote+`","fields":[
{"name":"pin","value":"`+importPIN+`","type":1},{"name":"team","value":"`+importPIN+`","type":0},
{"name":"username","value":"`+importPIN+`","type":0},{"name":"flag","value":"true","type":2}],
"login":{"username":"ann","pass`+`word":"Quoted\"pass,word","totp":"`+importSeed+`","fido2Credentials":[{}],"uris":[
{"uri":"https://github.com/login"},{"uri":"https://example.org/","match":1},
{"uri":"^https://.*\\.github\\.com$","match":4},{"uri":"https://never.example","match":5},
{"uri":"https://user:`+importUserPw+`@github.com/?token=`+importUserPw+`"},
{"uri":"https://ann:4711#`+importUserPw+`@a.example/"},{"uri":"https://ann:`+importUserPw+`/x@a.example/"},{"uri":"https://*.preview.example.com"}]}},
{"type":2,"name":"diary"},{"type":3,"name":"visa"},{"type":4,"name":"me"},
{"type":1,"name":"gone","deletedDate":"2026-01-01T00:00:00Z","login":{"password":"x","uris":[{"uri":"gone.example"}]}}]}`)
			},
			want: []account{{"github", "ann", importQuoted, []string{"https://github.com", "https://example.org"}, true}},
			output: []string{
				"secure note, which is not a login (1): diary", "card, which is not a login (1): visa",
				"identity, which is not a login (1): me", "a passkey (1): github", "notes (1): github",
				`the field "flag", which is not text`, `the field "username": `, "a pattern", "set never to be filled there",
				"skipped: it is in the trash",
			},
		},
		{
			manager: "1Password",
			path: func(t *testing.T) string {
				return onePUX(t, `{"accounts":[{"vaults":[{"items":[
{"state":"active","categoryUuid":"001","overview":{"title":"github","url":"https://github.com/","urls":[{"url":"https://github.com/"},{"url":"https://example.org"}]},
"details":{"loginFields":[{"value":"ann","designation":"username"},{"value":"Quoted\"pass,word","designation":"password"}],
"notesPlain":"`+importNote+`","sections":[{"fields":[{"title":"one-time password","value":{"totp":"`+importSeed+`"}},
{"title":"recovery","value":{"concealed":"`+importPIN+`"}},{"title":"empty","value":{"string":""}}]}]}},
{"categoryUuid":"005","overview":{"title":"router"},"details":{"pass`+`word":"`+importPIN+`"}},
{"state":"archived","categoryUuid":"001","overview":{"title":"old","url":"old.example"}}]}]}]}`)
			},
			want: []account{{"github", "ann", importQuoted, []string{"https://github.com", "https://example.org"}, true}},
			output: []string{
				"password without a login, which is not a login (1): router", `the field "recovery" (1): github`,
				"skipped: it is archived or deleted",
			},
		},
	} {
		t.Run(c.manager, func(t *testing.T) {
			h := importHarness(t)
			path := c.path(t)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			all := h.importRun(t, ExitOK, []string{"y"}, path)
			mustContain(t, all, c.output...)
			var names []string
			for _, want := range c.want {
				names = append(names, want.name)
				a := h.whole(t, want.name)
				if a.Username != want.username || a.Password != want.password || !slices.Equal(a.Origins, want.sites) ||
					(a.TOTP != nil) != want.totp {
					t.Errorf("%s: %q %q sites %q TOTP %v", want.name, a.Username, a.Password, a.Origins, a.TOTP)
				}
				if a.Agents != vault.AgentsDeny || a.CreatedVia != vault.CreatedViaCLI || a.HasCommand() {
					t.Errorf("%s: agents %q, via %q", want.name, a.Agents, a.CreatedVia)
				}
			}
			if got := h.names(t); !slices.Equal(got, slices.Sorted(slices.Values(names))) {
				t.Errorf("accounts = %q, want %q", got, names)
			}
			if c.manager == "Bitwarden" {
				a := h.whole(t, "github")
				if !maps.Equal(a.SecretValues, map[string]string{"pin": importPIN, "team": importPIN}) || len(a.Values) != 0 {
					t.Errorf("fields = %d and %d", len(a.Values), len(a.SecretValues))
				}
			}
			// The same file adds nothing, and is only read.
			saved := snapshot(t, h.store)
			all = h.importRun(t, ExitOK, nil, path)
			mustContain(t, all, "Added 0, changed 0, already here")
			if len(h.prompt.prompts) != 0 {
				t.Errorf("the second import asked %q", h.prompt.prompts)
			}
			if !maps.Equal(snapshot(t, h.store), saved) {
				t.Error("the second import changed the store")
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Errorf("the file changed: %v", err)
			}
		})
	}
}

func TestImportedAccountsAreDeniedToAgents(t *testing.T) {
	const export = "name,url,username,password\ngithub,https://example.com,ann,Second-pass\n"
	h := importHarness(t)
	h.importRun(t, ExitOK, []string{"y"}, exportFile(t, export))
	server := serveMCP(t, h.deps)
	if listed := server.call(t, false, "list_accounts", nil); strings.Contains(listed, "github") {
		t.Errorf("list_accounts = %s", listed)
	}
	if refused := server.fail(t, "fill", map[string]any{"alias": "github"}); refused.Code != acrederr.NotPermitted {
		t.Errorf("fill = %+v", refused)
	}

	for _, setting := range []string{vault.AgentsAllow, vault.AgentsConfirm} {
		h := importHarness(t)
		h.importRun(t, ExitOK, []string{"y"}, exportFile(t, export), "--agents", setting)
		if got := h.whole(t, "github").Agents; got != setting {
			t.Errorf("--agents %s saved %q", setting, got)
		}
	}
}

func TestImportChangesAnAccountOnlyOnItsYes(t *testing.T) {
	h := importHarness(t)
	accounts := &vault.Service{Store: h.store}
	seed, err := parseSeed(testSeed)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []vault.Account{
		{
			Alias: "work", Origins: []string{"https://github.com", "https://work.example"}, Username: "ann",
			Password: testPassword, TOTP: seed, Agents: vault.AgentsConfirm, SecretValues: map[string]string{"pin": "kept-pin"},
			Values: map[string]string{"company": "initech"}, CreatedVia: vault.CreatedViaMCP,
		},
		{
			Alias: "tool", Origins: []string{"https://tool.example"}, Username: "ann", PasswordCommand: "echo x",
			CreatedVia: vault.CreatedViaCLI,
		},
		{
			Alias: "shell", Origins: []string{"https://shell.example"}, UsernameCommand: "echo ann",
			Password: testPassword, CreatedVia: vault.CreatedViaCLI,
		},
		// It has the name that the new one of the file would get.
		{Alias: "fresh", Origins: []string{"https://elsewhere.example"}, Password: testPassword, CreatedVia: vault.CreatedViaCLI},
	} {
		if err := accounts.Save(t.Context(), a, false); err != nil {
			t.Fatal(err)
		}
	}
	path := exportFile(t, "name,url,username,password,totp\n"+
		"GitHub,https://github.com/login,Ann,Second-pass,"+importSeed+"\n"+
		"GitHub old,https://github.com,ann,"+importBroken+",\n"+
		"tool,https://tool.example,ann,Second-pass,\n"+
		"fresh,https://fresh.example,ann,Second-pass,\n"+
		"shell,https://shell.example,,"+testPassword+",\n")
	before := snapshot(t, h.store)
	all := h.importRun(t, ExitOK, []string{"n", "n"}, path)
	mustContain(t, all, "different: password and TOTP secret", `Take the password and TOTP secret of the file into account "work"? [y/N]`,
		"GitHub-old", "fresh-2", "left as you said 4")
	if !maps.Equal(snapshot(t, h.store), before) {
		t.Fatal("the store changed on a no")
	}

	// One account differs from one login, and the other of the file is new.
	all = h.importRun(t, ExitOK, []string{"y", "y"}, path)
	mustContain(t, all, "Added 3, changed 1, already here 1, skipped 0")
	work := h.whole(t, "work")
	seed, err = parseSeed(importSeed)
	if err != nil {
		t.Fatal(err)
	}
	if work.Password != "Second-pass" || !bytes.Equal(work.TOTP.Secret(), seed.Secret()) || work.Username != "ann" ||
		work.Agents != vault.AgentsConfirm || !slices.Equal(work.Origins, []string{"https://github.com", "https://work.example"}) ||
		work.SecretValues["pin"] != "kept-pin" || work.Values["company"] != "initech" {
		t.Errorf("work = %v, %v, agents %q", work, work.Values, work.Agents)
	}
	if got := h.whole(t, "tool"); got.PasswordCommand != "echo x" || got.Password != "" {
		t.Error("the account with a command changed")
	}
	mustContain(t, h.importRun(t, ExitOK, nil, path), "Added 0, changed 0, already here 5")
	// An account whose username a command prints is not known to be this login.
	if got := h.whole(t, "shell-2"); got.Password != testPassword {
		t.Error("no account was added beside the one with a username command")
	}
}

func TestBackupTakesWhatWasImported(t *testing.T) {
	h, _ := backupHarness(t)
	var sites, fields []string
	for i := range 150 {
		sites = append(sites, `{"uri":"https://a-rather-long-host-name-`+strings.Repeat("x", i%40)+`.example-`+
			strings.Repeat("y", i/40)+`.com"}`)
	}
	for i := range 20 {
		fields = append(fields, `{"name":"field `+strings.Repeat("f", i)+`","value":"v","type":1}`)
	}
	item := `{"type":1,"name":"` + strings.Repeat("A very long title, ", 100) + `","fields":[` + strings.Join(fields, ",") +
		`],"login":{"username":"` + strings.Repeat("u", 512) + `","password":"` + strings.Repeat("p", 4096) +
		`","uris":[` + strings.Join(sites, ",") + `]}}`
	odd := `{"type":1,"name":"-. Ünïcode ☃","login":{"password":"x","uris":[{"uri":"localhost:3000"}]}}`
	all := h.importRun(t, ExitOK, []string{"y"}, exportFile(t, `{"encrypted":false,"items":[`+item+`,`+item+`,`+odd+`]}`))
	mustContain(t, all, "Added 2", "the sites after the first 100", "at most 16 further fields")
	h.backUp(t)
}

// An import that stopped after the first of two logins of one site and username
// adds the second, and offers to overwrite nothing.
func TestImportResumes(t *testing.T) {
	h := importHarness(t)
	const header = "name,url,username,password\n"
	first := "github,https://github.com,ann,Second-pass\n"
	h.importRun(t, ExitOK, []string{"y"}, exportFile(t, header+first))
	all := h.importRun(t, ExitOK, []string{"y"}, exportFile(t, header+first+"github,https://github.com,ann,"+importBroken+"\n"))
	mustContain(t, all, "Added 1, changed 0, already here 1")
	if h.whole(t, "github").Password != "Second-pass" || h.whole(t, "github-2").Password != importBroken {
		t.Error("the logins are not both here")
	}
}

// What an account that has the login is not given is listed.
func TestImportListsWhatIsNotTaken(t *testing.T) {
	h := importHarness(t)
	accounts := &vault.Service{Store: h.store}
	for _, a := range []vault.Account{
		{Alias: "pin", Origins: []string{"https://a.example"}, Username: "ann", Password: "Second-pass", // gitleaks:allow (test fixture)
			SecretValues: map[string]string{"pin": "1111"}, CreatedVia: vault.CreatedViaCLI},
		{Alias: "cmd", Origins: []string{"https://b.example"}, Username: "ann", PasswordCommand: "echo x", // gitleaks:allow (test fixture)
			CreatedVia: vault.CreatedViaCLI},
	} {
		if err := accounts.Save(t.Context(), a, false); err != nil {
			t.Fatal(err)
		}
	}
	all := h.importRun(t, ExitOK, nil, exportFile(t, `{"encrypted":false,"items":[
{"type":1,"name":"a","fields":[{"name":"pin","value":"`+importPIN+`","type":1}],
"login":{"username":"ann","pass`+`word":"Second-pass","uris":[{"uri":"a.example"}]}},
{"type":1,"name":"b","login":{"username":"ann","password":"x","totp":"`+importSeed+`","uris":[{"uri":"b.example"}]}}]}`))
	mustContain(t, all, `the field "pin", which the account here is not given (1): pin`,
		"the TOTP secret, which the account here is not given (1): cmd", "already here 2")

	// Nothing that is dropped is dropped without a word.
	all = h.importRun(t, ExitOK, []string{""}, exportFile(t,
		"name,title,url,url,username,username,password,password,totp,otpauth\n"+
			"c,d,c.example,c2.example,ann,bo,x,Second-pass,"+importSeed+","+importSteam+"\n"))
	mustContain(t, all, "another name column (1): c", "another address column (1): c", "another username column (1): c",
		"another password column (1): c", "another TOTP column (1): c")

	var sites []string
	for i := range 101 {
		sites = append(sites, fmt.Sprintf(`{"uri":"s%d.example"}`, i))
	}
	item := func(uris []string) string {
		return `{"type":1,"name":"many","fields":[{"name":"odd","value":"` + importPIN + `","type":7}],` +
			`"login":{"password":"x","uris":[` + strings.Join(uris, ",") + `]}}`
	}
	all = h.importRun(t, ExitOK, []string{""}, exportFile(t,
		`{"encrypted":false,"items":[`+item(sites[:100])+`,`+item([]string{sites[0], sites[100]})+`,{"type":8,"name":"id"}]}`))
	mustContain(t, all, `the field "odd", which is of an unknown type`, "the sites after the first 100 (1): many",
		"passport, which is not a login (1): id")

	all = h.importRun(t, ExitOK, []string{""}, onePUX(t, `{"accounts":[{"vaults":[{"items":[
{"categoryUuid":"001","overview":{"title":"bad","url":"bad.example"},"details":{"loginFields":[
{"value":["`+importPIN+`"],"designation":"password"}]}},
{"categoryUuid":"001","overview":{"title":"odd","url":"odd.example"},"details":{"loginFields":[
{"value":{"a":"`+importPIN+`"},"designation":"username"},{"value":"x","designation":"password"},
{"value":"Second-pass","designation":"password"}],
"sections":[{"fields":[{"title":"code","value":{"totp":{"a":"`+importSeed+`"}}}]}]}},
{"categoryUuid":"001","overview":{"title":"js","url":"javascript:`+importUserPw+`"},"details":{}},
{"categoryUuid":"001","overview":{"title":"semi","url":"a.example;`+importUserPw+`"},"details":{}},
{"categoryUuid":"001","overview":{"title":"port","url":"a.example:`+importUserPw+`"},"details":{}}]}]}]}`))
	mustContain(t, all, "skipped: its password cannot be read", "a username that is not text (1): odd",
		"a second password (1): odd", "a TOTP secret that is not text (1): odd")
}

func TestImportRefusals(t *testing.T) {
	h := importHarness(t)
	path := exportFile(t, "url,password\nhttps://a.example,Second-pass\n")
	h.importRun(t, ExitUsage, nil, path, "--json")
	h.prompt.noTerminal = true
	h.importRun(t, ExitUsage, nil, path)
	h.prompt.noTerminal = false
	h.deps.IsTerminal = func(io.Writer) bool { return false }
	h.importRun(t, ExitUsage, nil, path)
	h.deps.IsTerminal = func(io.Writer) bool { return true }
	h.importRun(t, ExitError, nil, exportFile(t, "url,password\n\"https://a.example\",\""+importBroken+"\"x\n"))
	// A CR alone ends no line: not one after another, where a value would be
	// read as the name of a column, nor all of them, where nothing would be.
	const header = "name,url,username,password,note"
	row := func(password string) string { return "one,https://a.example,ann," + password + ",x" }
	for _, export := range []string{
		header + "\r" + row("Second-pass") + "\n" + row(importBroken) + "\r" + row("Second-pass") + "\n",
		header + "\r" + row("Second-pass") + "\r",
	} {
		mustContain(t, h.importRun(t, ExitError, nil, exportFile(t, export)), "line 1 of the file has a CR")
	}
	all := h.importRun(t, ExitError, nil, exportFile(t, "url,password,Second-pass\n"))
	mustContain(t, all, "no login was found")
	if strings.Contains(all, "delete") {
		t.Errorf("a file of which nothing was read is said to be done with: %s", all)
	}
	// A CR inside quotes is a part of the value.
	mustContain(t, h.importRun(t, ExitOK, nil, exportFile(t, "url,password\nhttps://a.example,\"Second-pass\rx\"\n")),
		"a password has no control characters")
	// A first line may hold values, so only known names of columns are printed.
	mustContain(t, h.importRun(t, ExitOK, []string{""}, exportFile(t, "url,password,GUID,Second-pass\nhttps://a.example,x,1,y\n")),
		"columns that acred does not read: guid and 1 other\n")
	// A no to the one question adds nothing.
	h.importRun(t, ExitOK, []string{""}, path)
	if got := h.names(t); len(got) != 0 {
		t.Errorf("saved %q", got)
	}
}
