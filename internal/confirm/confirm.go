// Package confirm asks the person at the computer, outside the browser and the
// agent, whether to apply a change, to let an agent use an account, to fill one
// they chose in the browser, to show or copy a secret value, or to write every
// account to a backup or an export.
package confirm

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// The operations of a Change. Show and Copy change nothing, and hand one value
// of an account to the person.
const (
	Save   = "save"
	Remove = "remove"
	// Edit is a save over an account by a client that asks once about all of it.
	Edit   = "edit"
	Rename = "rename"
	// SignIn and AddPasskey are an agent's use of an account set to confirm, on
	// the one page of Origins.
	SignIn     = "sign-in"
	AddPasskey = "add-passkey"
	// Fill is a person's own fill from the browser, on the one page of Origins.
	Fill = "fill"
	// SetAgents lets agents do more with an account, up to Agents.
	SetAgents = "set-agents"
	// AddSite lets agents use an account on one more site, the one of Origins,
	// which is another host of its website. With Passkey, a passkey is added
	// there too.
	AddSite = "add-site"
	// SetWebsite lets agents use an account anywhere on the websites of Origins,
	// which are domains.
	SetWebsite = "set-website"
	// SaveToken saves a token, which the commands of accounts get. It names no
	// site, and its Alias is the token's name.
	SaveToken = "save-token"
	// Show and Copy change nothing, and hand one value of an account to the
	// person.
	Show = "show"
	Copy = "copy"
	// Backup writes every account, secrets and all, to one file.
	Backup = "backup"
	// Export writes the accounts to one file that is not encrypted.
	Export = "export"
	// Import adds the logins of a file as new accounts. It names no account and
	// no site, which may be hundreds.
	Import = "import"
)

// Change is the whole of what is decided: it holds no value of the account.
type Change struct {
	Operation string   `json:"operation"` // one of the operations above
	Alias     string   `json:"alias"`
	NewAlias  string   `json:"new_alias,omitempty"` // the name that a Rename, or a Save, gives
	Origins   []string `json:"origins"`             // none of a Show, Copy, Backup, Export, or Import
	// Frame is the site of the frame that a SignIn or Fill writes to, where it is
	// another than the page's.
	Frame string `json:"frame,omitempty"`
	// Added are those of Origins that a Save or Edit adds to an account while it
	// keeps a stored secret.
	Added []string `json:"added,omitempty"`
	// Changed, Given, and Removed name the values that an Edit changes, adds, and
	// removes: username, password, totp, and further fields.
	Changed []string `json:"changed,omitempty"`
	Given   []string `json:"given,omitempty"`
	Removed []string `json:"removed,omitempty"`
	// Sites are those an Edit adds while it keeps no secret, and Dropped those it
	// removes.
	Sites   []string `json:"sites,omitempty"`
	Dropped []string `json:"dropped,omitempty"`
	// Websites are the domains that a Save or Edit newly lets agents use the
	// account anywhere on.
	Websites []string `json:"websites,omitempty"`
	// ToHost and ToWebsite are the sites that stay whose choice an Edit sets to
	// "Only this host" or to "Whole website".
	ToHost    []string `json:"to_host,omitempty"`
	ToWebsite []string `json:"to_website,omitempty"`
	// Page says that an Edit changes the page that is opened to sign in.
	Page bool `json:"page,omitempty"`
	// Exposed names the further fields that are no longer secret.
	Exposed []string `json:"exposed,omitempty"`
	// Fixed says that a value an Edit keeps cannot be typed again: a passkey or
	// what a command prints.
	Fixed bool `json:"fixed,omitempty"`
	// Replaces says that a save is of an alias that has an account, or of a token
	// that is saved or that accounts name.
	Replaces bool `json:"replaces"`
	// Agents is the new setting of SetAgents, allow or confirm, and of an Edit
	// that changes it, which may also be deny.
	Agents string `json:"agents,omitempty"`
	Field  string `json:"field,omitempty"` // of a Show or Copy
	// Previous says that a Show or Copy is of a previous password, that a Fill
	// writes the previous password too, and Restored
	// that a save makes one the password again.
	Previous bool `json:"previous,omitempty"`
	Restored bool `json:"restored,omitempty"`
	// Passkey says that an AddSite adds a passkey.
	Passkey bool `json:"passkey,omitempty"`
	// Command says that a Save's account runs a command, and Tokens names the
	// tokens it gets. The command is not shown.
	Command  bool     `json:"command,omitempty"`
	Tokens   []string `json:"tokens,omitempty"`
	Accounts int      `json:"accounts,omitempty"` // how many a Backup or Export writes, or an Import adds
}

// Confirmer asks the person about one change.
type Confirmer interface {
	// Confirm returns nil only if the person approved the change. It withdraws
	// the question and returns an error when ctx ends.
	Confirm(ctx context.Context, change Change) error
}

// ErrUnavailable is a Confirm on a computer with no way to ask.
var ErrUnavailable = errors.New("there is no way to ask for a confirmation")

// ErrTooLong is a change that cannot be shown whole.
var ErrTooLong = errors.New("the confirmation cannot show all of this change")

const (
	// macOS cuts a longer reason, at about 510 characters, without saying so.
	textLimit  = 400
	aliasLimit = 64
)

// Text is the change as a phrase that completes "acred is trying to". It is one
// line of printable ASCII, with everything else in a name escaped, so that no
// part of it can pose as another, or reorder or hide what follows. A change that
// does not fit is refused rather than cut.
func (c Change) Text() (string, error) {
	// Quotes, and escapes invisible, lookalike, and right-to-left characters.
	alias, newAlias := strconv.QuoteToASCII(c.Alias), strconv.QuoteToASCII(c.NewAlias)
	if max(len(alias), len(newAlias)) > aliasLimit+2 {
		return "", ErrTooLong
	}
	unshowable := func(r rune) bool { return r <= ' ' || r > '~' || r == ',' || r == '"' }
	if c.Operation != Show && c.Operation != Copy && c.Operation != SaveToken && c.Operation != Backup &&
		c.Operation != Export && c.Operation != Import && len(c.Origins) == 0 {
		return "", errors.New("a change names no site")
	}
	for _, o := range slices.Concat(c.Origins, c.Added, c.Sites, c.Dropped, c.Websites, c.ToHost, c.ToWebsite) {
		if o == "" || strings.ContainsFunc(o, unshowable) {
			return "", errors.New("a site cannot be shown")
		}
	}
	if strings.ContainsFunc(c.Frame, unshowable) {
		return "", errors.New("a site cannot be shown")
	}
	origins := strings.Join(c.Origins, ", ")
	var text string
	switch {
	case c.Operation == SaveToken && c.Replaces:
		text = "replace the token " + alias + " that account commands get"
	case c.Operation == SaveToken:
		text = "save the token " + alias + " for account commands"
	case c.Operation == Backup && c.Accounts == 1:
		text = "write 1 account to a backup"
	case c.Operation == Backup && c.Accounts > 1:
		text = "write all " + strconv.Itoa(c.Accounts) + " accounts to a backup"
	case c.Operation == Export && c.Accounts == 1:
		text = "write 1 account to a file that is not encrypted"
	case c.Operation == Export && c.Accounts > 1:
		text = "write all " + strconv.Itoa(c.Accounts) + " accounts to a file that is not encrypted"
	case c.Operation == Import && c.Accounts == 1:
		text = "add 1 account from a file"
	case c.Operation == Import && c.Accounts > 1:
		text = "add " + strconv.Itoa(c.Accounts) + " accounts from a file"
	case (c.Operation == Show || c.Operation == Copy) && c.Field != "":
		// A further field's name is quoted and escaped, as the alias is.
		var what string
		switch {
		case c.Previous:
			what = "a previous password"
		case c.Field == "password":
			what = "the password"
		case c.Field == "totp":
			what = "a TOTP code"
		default:
			what = strconv.QuoteToASCII(c.Field)
		}
		text = c.Operation + " " + what + " of the account " + alias
	case c.Operation == Rename:
		text = "rename the account " + alias + " to " + newAlias
	case c.Operation == Remove:
		text = "remove the account " + alias + " of " + origins
	case c.Operation == Save && c.Replaces && c.NewAlias != "":
		text = "replace the account " + alias + " with one named " + newAlias + " for " + origins
	case c.Operation == Save && c.Replaces:
		text = "replace the account " + alias + " with one for " + origins
	case c.Operation == Save:
		text = "save a new account " + alias + " for " + origins
		if len(c.Websites) > 0 {
			text += ", and let agents use it anywhere on " + strings.Join(c.Websites, ", ")
		}
	case c.Operation == Edit:
		text = c.edit(alias, newAlias, origins)
	case c.Operation == Fill:
		text = "fill the account " + alias + " on " + origins
		if c.Previous {
			text += ", with the password it had before too"
		}
	case c.Operation == SignIn:
		text = "let an agent sign in to " + origins + " with the account " + alias
	case c.Operation == AddPasskey:
		text = "let an agent add a passkey on " + origins + " to the account " + alias
	case c.Operation == SetAgents && c.Agents == "allow":
		text = "let agents use the account " + alias + " of " + origins + " without asking you"
	case c.Operation == SetAgents && c.Agents == "confirm":
		text = "let agents use the account " + alias + " of " + origins + ", asking you each time"
	case c.Operation == AddSite:
		text = "let agents also use the account " + alias + " on " + origins
		if c.Passkey {
			text += ", and add a passkey there"
		}
	case c.Operation == SetWebsite:
		text = "let agents use the account " + alias + " anywhere on " + origins
	default:
		return "", errors.New("unknown operation")
	}
	if c.Frame != "" {
		text += ", in a frame of " + c.Frame
	}
	if c.Command {
		text += ", which runs a command on this computer"
		for i, token := range c.Tokens {
			switch {
			case i > 0:
				text += ", "
			case len(c.Tokens) == 1:
				text += " with the token "
			default:
				text += " with the tokens "
			}
			text += strconv.QuoteToASCII(token)
		}
	}
	if len(text) > textLimit {
		return "", ErrTooLong
	}
	return text, nil
}

// edit is the text of an Edit: one clause for each thing it does, the first of
// which names the account.
func (c Change) edit(alias, newAlias, origins string) string {
	account := "the account " + alias
	// A further field's name is quoted and escaped, so that it cannot pose as
	// another clause. the, before the built-in values, is "the" or "its".
	named := func(names []string, the string) string {
		items := make([]string, len(names))
		for i, name := range names {
			switch name {
			case "username", "password":
				items[i] = the + " " + name
			case "totp":
				items[i] = the + " TOTP secret"
			default:
				items[i] = strconv.QuoteToASCII(name)
			}
		}
		return phrase(items)
	}
	// values says which values are changed and which are removed.
	values := func(the string) []string {
		var clauses []string
		if len(c.Changed) > 0 {
			clauses = append(clauses, "change "+named(c.Changed, the))
		}
		if len(c.Removed) > 0 {
			clauses = append(clauses, "remove "+named(c.Removed, the))
		}
		return clauses
	}
	var clauses []string
	switch {
	case len(c.Added) > 0:
		clauses = append([]string{"let " + account + " also be filled on " + strings.Join(c.Added, ", ")},
			values("its")...)
	case len(c.Changed)+len(c.Removed) > 0:
		clauses = []string{strings.Join(values("the"), " and ") + " of " + account + " for " + origins}
	}
	// add appends a clause about the account, which the first one names.
	add := func(before, after string) {
		object := "it"
		if len(clauses) == 0 {
			object = account + " of " + origins
		}
		clauses = append(clauses, before+object+after)
	}
	sites := func(s []string) string {
		if len(s) == 1 {
			return "the site " + s[0]
		}
		return "the sites " + strings.Join(s, ", ")
	}
	if len(c.Given) > 0 {
		add("add "+named(c.Given, "the")+" to ", "")
	}
	if len(c.Exposed) > 0 {
		them := "it"
		if len(c.Exposed) > 1 {
			them = "them"
		}
		add("stop keeping "+named(c.Exposed, "the")+" secret in ", ", so agents can list "+them)
	}
	if len(c.Sites) > 0 {
		add("add "+sites(c.Sites)+" to ", "")
	}
	if len(c.Dropped) > 0 {
		add("remove "+sites(c.Dropped)+" from ", "")
	}
	if c.NewAlias != "" {
		add("rename ", " to "+newAlias)
	}
	switch c.Agents {
	case "allow":
		add("let agents use ", " without asking you")
	case "confirm":
		add("let agents use ", ", asking you each time")
	case "deny":
		add("stop agents using ", "")
	}
	if len(c.Websites) > 0 {
		add("let agents use ", " anywhere on "+strings.Join(c.Websites, ", "))
	}
	// A choice is said by its name in the form, and not by what it changes, which
	// depends on the account's other sites.
	for _, choice := range []struct {
		name  string
		sites []string
	}{{"Only this host", c.ToHost}, {"Whole website", c.ToWebsite}} {
		if len(choice.sites) == 0 {
			continue
		}
		object := "it"
		if len(clauses) == 0 {
			object = account
		}
		clauses = append(clauses, "set "+strings.Join(choice.sites, ", ")+` to "`+choice.name+`" in `+object)
	}
	if c.Page {
		add("change the sign-in page of ", "")
	}
	switch len(clauses) {
	case 0:
		return "save " + account + " for " + origins + " as it is"
	case 1:
		return clauses[0]
	}
	last := len(clauses) - 1
	return strings.Join(clauses[:last], ", ") + ", and " + clauses[last]
}

// phrase is the items in a sentence.
func phrase(items []string) string {
	last := len(items) - 1
	switch last {
	case 0:
		return items[0]
	case 1:
		return items[0] + " and " + items[1]
	}
	return strings.Join(items[:last], ", ") + ", and " + items[last]
}
