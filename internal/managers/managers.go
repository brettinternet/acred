// Package managers lists the logins of another password manager through its
// command line, and makes the commands that print the values of one. The values
// stay with the manager.
package managers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/vault"
)

// The managers.
const (
	OnePassword = "1Password" // gitleaks:allow (a manager's name)
	Bitwarden   = "Bitwarden"
)

var programs = map[string]string{OnePassword: "op", Bitwarden: "bw"}

// timeout leaves a person time to approve in the manager's app.
const timeout = time.Minute

// outputLimit is far above the logins of a large vault.
const outputLimit = 256 << 20

// Installed is the managers whose command is installed.
func Installed() []string {
	return slices.DeleteFunc([]string{OnePassword, Bitwarden}, func(manager string) bool {
		_, err := exec.LookPath(programs[manager])
		return err != nil
	})
}

// Item is a login of a manager: what is listed of it, and no value.
type Item struct {
	Manager, Name, Username string
	Sites                   []string
	Refused                 int // sites that were left out

	vault, id string // vault is 1Password's
	// What a Bitwarden item has, which its listing tells.
	username, password, totp bool
}

// SiteFunc is what a site is saved as, or why it is refused.
type SiteFunc func(string) (string, error)

// List is the logins of manager, by name. No error holds anything the manager's
// command printed.
func List(ctx context.Context, manager string, site SiteFunc) ([]Item, error) {
	var items []Item
	var err error
	switch manager {
	case OnePassword:
		items, err = listOnePassword(ctx, site)
	case Bitwarden:
		items, err = listBitwarden(ctx, site)
	default:
		return nil, errors.New("no such password manager")
	}
	if err != nil {
		return nil, explain(ctx, manager, err)
	}
	slices.SortStableFunc(items, func(a, b Item) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return items, nil
}

func (i *Item) addSite(site SiteFunc, url string) {
	if url == "" {
		return
	}
	switch saved, err := site(url); {
	case err != nil:
		i.Refused++
	case !slices.Contains(i.Sites, saved):
		i.Sites = append(i.Sites, saved)
	}
}

func listOnePassword(ctx context.Context, site SiteFunc) ([]Item, error) {
	var items []Item
	err := run(ctx, OnePassword, func(d *json.Decoder) error {
		return each(d, func(listed struct {
			ID, Title string
			Username  string `json:"additional_information"`
			Vault     struct{ ID string }
			URLs      []struct{ Href string }
		}) {
			item := Item{Manager: OnePassword, Name: listed.Title, Username: listed.Username, vault: listed.Vault.ID, id: listed.ID}
			// What op puts there for a login without a username.
			if item.Username == "—" {
				item.Username = ""
			}
			for _, u := range listed.URLs {
				item.addSite(site, u.Href)
			}
			items = append(items, item)
		})
	}, "item", "list", "--categories", "Login", "--format", "json")
	return items, err
}

// present is whether a JSON value is there and not blank. It keeps nothing of it.
type present bool

func (p *present) UnmarshalJSON(value []byte) error {
	*p = string(value) != "null" && len(bytes.Trim(value, `" `)) > 0
	return nil
}

// bw's numbers for a login among its items, and for a URI that is never to be
// matched.
const (
	bitwardenLogin = 1
	bitwardenNever = 5
)

func listBitwarden(ctx context.Context, site SiteFunc) ([]Item, error) {
	var items []Item
	// bw prints whole items, passwords included: only what is named here is
	// decoded, straight from the pipe.
	err := run(ctx, Bitwarden, func(d *json.Decoder) error {
		return each(d, func(listed struct {
			ID, Name string
			Type     int
			Login    struct {
				Username       string
				Password, TOTP present
				URIs           []struct {
					URI   string
					Match *int
				}
			}
		}) {
			if listed.Type != bitwardenLogin {
				return
			}
			item := Item{
				Manager: Bitwarden, Name: listed.Name, Username: listed.Login.Username, id: listed.ID,
				username: strings.TrimSpace(listed.Login.Username) != "",
				password: bool(listed.Login.Password), totp: bool(listed.Login.TOTP),
			}
			for _, u := range listed.Login.URIs {
				// The person told Bitwarden not to fill there.
				if u.Match != nil && *u.Match == bitwardenNever {
					item.Refused++
					continue
				}
				item.addSite(site, u.URI)
			}
			items = append(items, item)
		})
	}, "list", "items", "--nointeraction")
	return items, err
}

// Commands print the values of an item at each fill. One is empty where the item
// has no such value.
type Commands struct{ Username, Password, TOTP string }

// safeID is what can be part of a command, which a shell runs: no character that
// the shell reads, no start that a program takes for an option, and no more than
// a real ID needs.
var safeID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)

var errID = errors.New("this item's ID cannot go into a command")

// Commands makes the commands of an item of List. Of a 1Password item it reads
// what fields it has, and keeps their IDs alone.
func (i Item) Commands(ctx context.Context) (Commands, error) {
	if !safeID.MatchString(i.id) || i.Manager == OnePassword && !safeID.MatchString(i.vault) {
		return Commands{}, errID
	}
	if i.Manager == Bitwarden {
		command := func(has bool, value string) string {
			if !has {
				return ""
			}
			return "bw get " + value + " " + i.id + " --nointeraction"
		}
		return Commands{command(i.username, "username"), command(i.password, "password"), command(i.totp, "totp")}, nil
	}

	var got struct {
		Fields []struct {
			ID, Type, Purpose string
			Value             present
		}
	}
	err := run(ctx, OnePassword, func(d *json.Decoder) error { return d.Decode(&got) },
		"item", "get", i.id, "--vault", i.vault, "--format", "json")
	if err != nil {
		return Commands{}, explain(ctx, OnePassword, err)
	}
	var out Commands
	for _, f := range got.Fields {
		var command *string
		switch {
		case f.Purpose == "USERNAME":
			command = &out.Username
		case f.Purpose == "PASSWORD":
			command = &out.Password
		// The code is asked of the item, so that no field or section is named.
		case f.Type == "OTP" && bool(f.Value):
			out.TOTP = "op item get " + i.id + " --vault " + i.vault + " --otp"
		}
		// The first of each, which is the item's own.
		if command == nil || *command != "" || !bool(f.Value) {
			continue
		}
		if !safeID.MatchString(f.ID) {
			return Commands{}, errID
		}
		*command = `op read "op://` + i.vault + "/" + i.id + "/" + f.ID + `"`
	}
	return out, nil
}

// each decodes a JSON array one element at a time.
func each[T any](d *json.Decoder, take func(T)) error {
	if start, err := d.Token(); err != nil || start != json.Delim('[') {
		return errors.New("not an array")
	}
	for d.More() {
		var element T
		if err := d.Decode(&element); err != nil {
			return err
		}
		take(element)
	}
	_, err := d.Token()
	return err
}

// failed is how a manager's command ended, with nothing that it printed.
type failed struct{ program, status string }

func (e *failed) Error() string { return e.program + ": " + e.status }

// run runs the command of manager, and decodes its output as it comes, so that
// it is held nowhere. Its stdin and stderr are the null device.
func run(ctx context.Context, manager string, decode func(*json.Decoder) error, args ...string) error {
	program := programs[manager]
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, program, args...)
	cmd.WaitDelay = time.Second
	// As for an account's command, so that one that reads the terminal stops.
	vault.KillGroup(cmd)
	// Through a pipe of its own, so that WaitDelay also ends the decoding where
	// a process that outlives the command holds its stdout open.
	stdout, output := io.Pipe()
	cmd.Stdout = output
	if err := cmd.Start(); err != nil {
		return &failed{program, "did not start"}
	}
	ended := make(chan error, 1)
	go func() {
		ended <- cmd.Wait()
		_ = output.Close()
	}()
	decoded := decode(json.NewDecoder(io.LimitReader(stdout, outputLimit)))
	// So that the command ends as it would, whatever was not decoded.
	_, _ = io.Copy(io.Discard, stdout)
	err := <-ended
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case runCtx.Err() != nil:
		return &failed{program, fmt.Sprintf("no answer in %s", timeout)}
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return &failed{program, cmd.ProcessState.String()}
	case decoded != nil:
		// Not decoded, whose message may quote the output.
		return &failed{program, "output that acred does not understand"}
	}
	return nil
}

// explain says what to do about a manager that did not answer, which is most
// often locked.
func explain(ctx context.Context, manager string, err error) error {
	var how *failed
	if !errors.As(err, &how) {
		return err
	}
	if manager == OnePassword {
		return fmt.Errorf("1Password may be locked: unlock its app, or run eval $(op signin) and start acred again (%w)", how)
	}
	var status struct{ Status string }
	if run(ctx, Bitwarden, func(d *json.Decoder) error { return d.Decode(&status) }, "status", "--nointeraction") == nil {
		const unlock = `export BW_SESSION="$(bw unlock --raw)"`
		switch status.Status {
		case "locked":
			return fmt.Errorf("your Bitwarden vault is locked: run %s and start acred again", unlock)
		case "unauthenticated":
			return fmt.Errorf("the bw command is not signed in: run bw login, then %s, and start acred again", unlock)
		}
	}
	return fmt.Errorf("the bw command did not answer (%w)", how)
}
