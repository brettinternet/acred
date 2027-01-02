//go:build unix

package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/managers"
	"github.com/brettinternet/acred/internal/vault"
)

// Made up: what a manager holds, which acred must not take.
const (
	managedPassword = "managed-password-7d1f" // gitleaks:allow (made up)
	managedSeed     = "JBSWY3DPMANAGEDSEED"
)

// passwordJSON is a password among an item's members.
const passwordJSON = `"password":"` + managedPassword + `"` // gitleaks:allow (made up)

// standIns puts a stand-in for each named command on an otherwise bare PATH.
// Each prints the files of the returned directory.
func standIns(t *testing.T, programs ...string) string {
	t.Helper()
	dir := t.TempDir()
	scripts := map[string]string{
		"op": `case "$1 $2" in
"item list") cat "$d/op-list.json" ;;
"item get") if [ "$6" = --otp ]; then echo 123456; else cat "$d/op-item.json"; fi ;;
"read op://vault1/item1/username") echo ann ;;
"read op://vault1/item1/password") echo '` + managedPassword + `' ;;
*) exit 2 ;;
esac`,
		"bw": `case "$1 $2" in
"list items") [ -f "$d/locked" ] && { echo '` + managedPassword + `'; echo '` + managedPassword + `' >&2; exit 1; }
	cat "$d/bw-list.json" ;;
"status --nointeraction") echo '{"userEmail":"ann@example.com","status":"locked"}' ;;
"get username") echo ann ;;
"get password") echo '` + managedPassword + `' ;;
"get totp") echo 654321 ;;
*) exit 2 ;;
esac`,
	}
	for _, program := range programs {
		script := "#!/bin/sh\nd='" + dir + "'\n" + scripts[program] + "\n"
		if err := os.WriteFile(filepath.Join(dir, program), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	put(t, dir, "op-list.json", `[{"id":"item1","title":"Git Hub","additional_information":"ann",
		"vault":{"id":"vault1"},"urls":[{"href":"https://github.com/login"},{"href":"androidapp://com.github"}]}]`)
	put(t, dir, "op-item.json", opItem("item1", "password"))
	put(t, dir, "bw-list.json", `[{"type":2,"id":"note","name":"A note","notes":"`+managedPassword+`"},
		{"type":1,"id":"2f1c-9","name":"GitLab","notes":"`+managedPassword+`","login":{"username":"ann",
		`+passwordJSON+`,"totp":"`+managedSeed+`","uris":[{"uri":"gitlab.com"}]}},
		{"type":1,"id":"bare","name":"Bare","login":{`+passwordJSON+`,"totp":null,
		"uris":[{"match":5,"uri":"https://never.example.com"}]}}]`)
	return dir
}

func put(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func opItem(username, password string) string {
	quoted := func(s string) string { return fmt.Sprintf("%q", s) }
	return `{"fields":[
		{"id":` + quoted("username") + `,"purpose":"USERNAME","value":` + quoted(username) + `},
		{"id":` + quoted(password) + `,"purpose":"PASSWORD",` + strings.Replace(passwordJSON, "password", "value", 1) + `},
		{"id":"TOTP_9","type":"OTP","value":"otpauth://totp/x?secret=` + managedSeed + `","section":{"id":"add more"}}]}`
}

func holdsValue(s string) bool {
	return strings.Contains(s, managedPassword) || strings.Contains(s, managedSeed)
}

// The terminal UI makes an account from a chosen item, whose commands give the
// manager's values, and draws and stores none of them.
func TestTUIMakesAnAccountFromAnItem(t *testing.T) {
	for _, tt := range []struct {
		manager, filter, name, site string
		ctrlT                       int
		commands                    [3]string
		values                      [3]string
	}{
		{"1Password", "git h", "Git-Hub", "https://github.com", 2, [3]string{
			`op read "op://vault1/item1/username"`,
			`op read "op://vault1/item1/password"`,
			"op item get item1 --vault vault1 --otp",
		}, [3]string{"ann", managedPassword, "123456"}},
		{"Bitwarden", "gitlab", "GitLab", "https://gitlab.com", 3, [3]string{
			"bw get username 2f1c-9 --nointeraction",
			"bw get password 2f1c-9 --nointeraction",
			"bw get totp 2f1c-9 --nointeraction",
		}, [3]string{"ann", managedPassword, "654321"}},
	} {
		t.Run(tt.manager, func(t *testing.T) {
			h := newHarness(t)
			t.Chdir(t.TempDir())
			standIns(t, "op", "bw")
			h.approveSaves()
			h.deps.ProbeBrowser = func(context.Context, Binding) (ProbedBrowser, error) { return fakeProbed{}, nil }
			h.deps.IsTerminal = func(io.Writer) bool { return true }
			h.prompt.noTerminal = false
			input, keys := io.Pipe()
			defer keys.Close()
			h.deps.Stdin = input
			drawn, errOut := &drawing{}, &drawing{}
			done := make(chan int, 1)
			go func() { done <- RunWithDeps(t.Context(), []string{"acred", "tui"}, BuildInfo{}, h.deps, drawn, errOut) }()
			send := func(await string, keysSent ...string) {
				t.Helper()
				for _, key := range keysSent {
					if _, err := keys.Write([]byte(key)); err != nil {
						t.Fatal(err)
					}
					// Apart, so that an escape sequence is not read into the next key.
					time.Sleep(30 * time.Millisecond)
				}
				for deadline := time.Now().Add(10 * time.Second); !drawn.contains(await); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("no %q:\n%q", await, drawn.drawn.String())
					}
				}
			}
			send("Accounts")
			send("TOTP", "a")
			// To the username, then past its own sources to the manager.
			send("Password", "\t", "\t")
			send(tt.manager, slices.Repeat([]string{"\x14"}, tt.ctrlT)...)
			send("choose", "\r")
			send("USERNAME")
			send("/"+tt.filter[:1], strings.Split(tt.filter, "")...)
			send(tt.commands[1], "\r")
			send("Saved", "\x13")
			send("", "q")
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("acred did not end")
			}
			if holdsValue(drawn.drawn.String() + errOut.drawn.String()) {
				t.Error("a value is drawn")
			}
			account := whole(t, h.store, tt.name)
			got := [3]string{account.UsernameCommand, account.PasswordCommand, account.TOTPCommand}
			if got != tt.commands || !slices.Equal(account.Origins, []string{tt.site}) ||
				account.Username != "" || account.Password != "" || account.TOTP != nil {
				t.Fatalf("account = %q %+v", got, account)
			}
			for i, command := range got {
				value, err := vault.RunCommand(t.Context(), "password", command)
				if err != nil || value != tt.values[i] {
					t.Errorf("%s = %q, %v", command, value, err)
				}
			}
		})
	}
}

// A listing keeps no value, and neither does an item without a TOTP secret or a
// username, a manager that fails, or output that cannot be read.
func TestManagerListingKeepsNoValue(t *testing.T) {
	h := newHarness(t)
	dir := standIns(t, "op", "bw")
	client := tuiClient{deps: h.deps}
	if got := client.Managers(); !slices.Equal(got, []string{"1Password", "Bitwarden"}) {
		t.Fatalf("installed = %v", got)
	}
	items := map[string]managers.Item{}
	for _, manager := range client.Managers() {
		listed, err := client.Items(t.Context(), manager)
		if err != nil || holdsValue(fmt.Sprintf("%+v", listed)) {
			t.Fatalf("%s: %+v, %v", manager, listed, err)
		}
		for _, item := range listed {
			items[item.Name] = item
		}
	}
	if len(items) != 3 || items["Git Hub"].Refused != 1 {
		t.Errorf("items = %+v", items)
	}
	if bare := items["Bare"]; len(bare.Sites) != 0 || bare.Refused != 1 {
		t.Errorf("a URI never to be matched = %+v", bare)
	}
	picked, err := client.Pick(t.Context(), items["Bare"])
	if err != nil || picked.Name != "Bare" ||
		picked.Commands != (managers.Commands{Password: "bw get password bare --nointeraction"}) { // gitleaks:allow (a command)
		t.Errorf("without a TOTP secret = %+v, %v", picked, err)
	}

	// Neither its name nor a site gives the account a name.
	put(t, dir, "bw-list.json", `[{"type":1,"id":"n1","name":"Банк"}]`)
	listed, err := client.Items(t.Context(), "Bitwarden")
	if err != nil {
		t.Fatal(err)
	}
	if unnamed, err := client.Pick(t.Context(), listed[0]); err != nil || unnamed.Name != "" {
		t.Errorf("without a name = %+v, %v", unnamed, err)
	}

	for name, output := range map[string]string{
		"cut short":   `[{"type":1,"id":"a","login":{` + strings.TrimSuffix(passwordJSON, `"`),
		"wrong shape": `[{"type":1,"id":"a","name":{"` + managedPassword + `":1}}]`,
		"not a list":  managedPassword,
	} {
		put(t, dir, "bw-list.json", output)
		if listed, err := client.Items(t.Context(), "Bitwarden"); err == nil || holdsValue(err.Error()) || listed != nil {
			t.Errorf("%s: %+v, %v", name, listed, err)
		}
	}

	put(t, dir, "locked", "")
	_, err = client.Items(t.Context(), "Bitwarden")
	if err == nil || !strings.Contains(err.Error(), `export BW_SESSION="$(bw unlock --raw)"`) || holdsValue(err.Error()) {
		t.Errorf("locked Bitwarden: %v", err)
	}
	put(t, dir, "op-list.json", "")
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte("#!/bin/sh\necho "+managedPassword+" >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = client.Items(t.Context(), "1Password")
	if err == nil || !strings.Contains(err.Error(), "eval $(op signin)") || holdsValue(err.Error()) {
		t.Errorf("locked 1Password: %v", err)
	}

	standIns(t, "bw")
	if got := client.Managers(); !slices.Equal(got, []string{"Bitwarden"}) {
		t.Errorf("without op = %v", got)
	}
}

// No ID that a shell or the command would read as more than an ID goes into a
// command.
func TestManagerIDsThatAreNotPlain(t *testing.T) {
	h := newHarness(t)
	dir := standIns(t, "op", "bw")
	client := tuiClient{deps: h.deps}
	for _, id := range []string{`a"b`, "a'b", "a$(touch x)", "a`x`", "a\nb", "-help", "a b", "a;b", "", strings.Repeat("a", 65)} {
		quoted := fmt.Sprintf("%q", id)
		put(t, dir, "bw-list.json", `[{"type":1,"id":`+quoted+`,"name":"x","login":{"password":"p"}}]`)
		listed := []string{`{"id":` + quoted + `,"vault":{"id":"vault1"}}`, `{"id":"item1","vault":{"id":` + quoted + `}}`}
		for _, manager := range []string{"Bitwarden", "1Password", "1Password"} {
			if manager == "1Password" {
				put(t, dir, "op-list.json", "["+listed[0]+"]")
				listed = listed[1:]
			}
			items, err := client.Items(t.Context(), manager)
			if err != nil || len(items) != 1 {
				t.Fatalf("%s %q: %v, %v", manager, id, items, err)
			}
			if picked, err := client.Pick(t.Context(), items[0]); err == nil {
				t.Errorf("%s %q: %+v", manager, id, picked)
			}
		}
		// A field's ID.
		put(t, dir, "op-list.json", `[{"id":"item1","vault":{"id":"vault1"}}]`)
		items, err := client.Items(t.Context(), "1Password")
		if err != nil {
			t.Fatal(err)
		}
		put(t, dir, "op-item.json", opItem("u", id))
		if picked, err := client.Pick(t.Context(), items[0]); err == nil {
			t.Errorf("field %q: %+v", id, picked)
		}
	}
}
