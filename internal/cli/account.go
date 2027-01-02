package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// accountView is what the CLI prints about an account.
type accountView struct {
	Alias   string   `json:"alias"`
	Origins []string `json:"origins"`
	Fields  []string `json:"fields"` // names of the values it has
	// Values holds the named fields that are not secret, if there are any.
	Values     map[string]string `json:"values,omitempty"`
	CreatedVia string            `json:"created_via"`
	// Agents is the setting for agents, absent for allow.
	Agents string `json:"agents,omitempty"`
	// Match is the choice of each site that is not website, by site.
	Match map[string]string `json:"match,omitempty"`
	// agentSites is what an agent is shown as the sites.
	agentSites []string
	// username is what a person is shown as the username. It is unexported so
	// that no JSON document holds it: an agent is not given it.
	username string
	// opens is the page that a person is shown, and no JSON document holds, as a
	// path can say what an agent need not know.
	opens string
}

func viewOf(s vault.AccountSummary) accountView {
	// An account saved by an earlier build names none, and lists as [].
	fields := append([]string{}, s.Fields...)
	username := s.Username
	if s.UsernameFromCommand {
		username = "from a command"
	}
	agents := s.Agents
	if agents == vault.AgentsAllow {
		agents = ""
	}
	return accountView{
		Agents: agents,
		Match:  s.Match, agentSites: s.AgentSites(),
		Alias: s.Alias, Origins: s.Origins, Fields: fields, Values: s.Values, CreatedVia: s.CreatedVia,
		username: username, opens: s.SavedPage(),
	}
}

// forAgent is the view as an agent has it, whose sites say on their own where it
// may use the account.
func (v accountView) forAgent() accountView {
	v.Origins, v.Match = v.agentSites, nil
	return v
}

// listedSites is the sites of an account as account list shows them, each with
// its choice where that is not website.
func listedSites(v accountView) string {
	sites := slices.Clone(v.Origins)
	for i, site := range sites {
		if choice := v.Match[site]; choice != "" {
			sites[i] += " (" + choice + ")"
		}
	}
	return strings.Join(sites, ",")
}

func accountCommand(deps Dependencies, out, errOut io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "account",
		Usage: "Add, list, check, change, and remove saved accounts",
		Description: `An account is the sign-in details for a site, saved under a short name, with
the sites it may be filled on.

   acred account add        save an account; acred asks for each detail
   acred account list       show the accounts, without their secrets
   acred account check      try the accounts' commands
   acred account edit github --name work     rename one
   acred account edit github --page https://github.com/login   change the page it opens
   acred account edit github --agents deny   keep agents from using one
   acred account rm github  remove one`,
		Commands: []*urfave.Command{
			{
				Name:      "add",
				Usage:     "Save a new account, or replace one",
				ArgsUsage: "[name]",
				// A name that starts with a hyphen is read as an option.
				OnUsageError: func(_ context.Context, _ *urfave.Command, err error, _ bool) error {
					message := err.Error()
					if strings.HasPrefix(message, "flag provided but not defined: ") {
						message += "; if that is the account's name, " + vault.NameRule
					}
					return &usageError{msg: message}
				},
				Description: `Run it in a terminal. It asks for the site and name you leave out, then for the
username, password, and TOTP secret (what makes the TOTP codes). Press Enter
to skip any of those three; an account needs one of them, or a field (below).
The password and TOTP secret are not shown as you type.

A name is 1 to 64 ASCII letters, digits, ".", "_", "-", "@", or "+", and
starts with a letter or digit, such as github or work@example.com.

A site can be a host (github.com, localhost:3000), a page address copied from the
browser, or a pattern (below). A single word needs a port unless it names this machine. A
host without "http://" or "https://" gets https, or http if it names this machine.

   acred account add
   acred account add github --site github.com
   acred account add stripe --site https://dashboard.stripe.com \
     --password-command 'bw get password stripe'

For subdomains that cannot be listed ahead of time, start an https host with "*.":

   acred account add staging --site 'https://*.preview.example.com'

Use the narrowest wildcard that works: any subdomain it covers, including an
abandoned one, can receive the password.

To register a user, save the account with a generated password, then fill the
form. The account is saved first, so a failed registration leaves one to retry
with, replace, or remove:

   acred account add dev-user --site 'http://localhost:*' --generate-password
   acred fill dev-user --only username,new-password --submit

A site may ask for more than a username and password. Name each further field
as the page does, by an input's name, ID, label, or placeholder:

   acred account add aws --site https://signin.aws.amazon.com \
     --field account=123456789012 --secret-field pin

A command prints a value from another credential manager at fill time. Saving
an account that has one takes your approval, or where acred cannot ask for it,
as on Linux and over SSH, your yes at the terminal. What opens that manager can
be a token that acred keeps, so that it is not in the environment of an agent;
see acred token.

   acred token add op-work
   acred account add github --site github.com \
     --token OP_SERVICE_ACCOUNT_TOKEN=op-work \
     --password-command 'op read op://dev/github/password'

--agents says what agents, meaning acred fill and acred mcp, may do with the
account: allow, the default; confirm, which asks you before each fill; or deny.
An agent with a shell, or one that debugs the browser, can get around it.
Replacing an account keeps the setting unless you give --agents. See acred
account edit.

--match sets the choice for every site given: host, website, the default, or
website-agents, which lets agents use the account anywhere on the website and
takes your approval. A site that you keep when you replace an account keeps its
choice unless you give --match. See acred account edit.

At the username, acred says if an account of the same website has it already, and
offers to replace that one.`,
				Flags: append(namedFieldFlags(),
					storeFlag(),
					agentsFlag(),
					matchFlag(),
					&urfave.StringSliceFlag{Name: "site", Usage: "site the account may be filled on (repeatable; asked for if left out)"},
					&urfave.BoolFlag{Name: "allow-http", Usage: "permit an http site that is not on this machine"},
					&urfave.BoolFlag{Name: "generate-password", Usage: "store a random password, never printed, instead of prompting for one"},
					&urfave.StringFlag{Name: "username-command", Usage: "shell command that prints the username at fill time"},
					&urfave.StringFlag{Name: "password-command", Usage: "shell command that prints the password at fill time"},
					&urfave.StringFlag{Name: "totp-command", Usage: "shell command that prints the current 6-digit TOTP code at fill time"},
					&urfave.StringSliceFlag{Name: "token", Usage: "variable=name: give the commands a saved token in that variable (repeatable)"},
				),
				// A page address or a field's value may hold a comma, which must not
				// start another one.
				DisableSliceFlagSeparator: true,
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return addAccount(ctx, cmd, deps, out)
				},
			},
			{
				Name:      "edit",
				Usage:     "Rename an account, or change where and whether it is used",
				ArgsUsage: "<name>",
				Description: `It asks for no secret. Give --name, --agents, --page, or --site with --match, one
at a time.

--name renames the account and keeps everything else. A name that another account
has is refused, as is one that account add does not take. Agents have to use the new name, which is also what
acred mcp --account and --allow-save-alias are matched against.

--agents says what agents, meaning acred fill and acred mcp, may do with the
account:

   allow    fill it without asking, the default
   confirm  ask you before each fill, with Touch ID or your login password;
            where acred cannot ask, as on Linux and over SSH, it is refused
   deny     nothing: acred mcp does not list it, and no agent may fill it

--site with --match sets how much of its website one of the account's https
sites stands for, such as github.com for https://gist.github.com:

   host            only that host, for you and for agents
   website         for you, the whole website, the default. An agent on another
                   host of it asks you, where acred can ask, and on your yes that
                   host is added to the account
   website-agents  the whole website, for you and for agents

--agents does not affect the popup and the terminal UI. Letting agents do more
takes your approval, or where acred cannot ask for it, as on Linux and over SSH,
your yes at the terminal. An agent with a shell, or one that debugs the browser,
can get around both settings.

--page sets the page that f in acred tui opens to sign in, where no open tab
fits the account or the one that does has no sign-in form, and that the popup
opens. It says where to go, not where the account may be filled. It must be on one of the account's sites, and its query and
fragment are not kept. Without one, it is the page named when the account was
saved, or else the root of its first exact site. From a browser tab or an
imported login, a page is kept only where its path says it is for signing in.
account list at a terminal shows it.

   acred account edit github --name work
   acred account edit github --page https://github.com/login
   acred account edit github --agents confirm
   acred account edit github --site github.com --match host`,
				Flags: []urfave.Flag{
					storeFlag(), agentsFlag(), matchFlag(),
					&urfave.StringFlag{Name: "name", Usage: "the account's new name"},
					&urfave.StringFlag{Name: "page", Usage: "the page that acred tui and the popup open to sign in"},
					&urfave.StringFlag{Name: "site", Usage: "with --match, the site of the account to set"},
				},
				DisableSliceFlagSeparator: true,
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return editAccount(ctx, cmd, deps, out)
				},
			},
			{
				Name:    "list",
				Aliases: []string{"ls"},
				Usage:   "Show the saved accounts, without their secrets",
				Description: `   acred account list
   acred account ls --url https://github.com/login    only those for this page

--url lists what an agent may fill on the page without asking. SITES says the
choice for a site where it is not website (see acred account edit).

Usernames are listed only when the output is a terminal, and not with --json.

An account or token that cannot be read is reported after the others, with what
to do, and the exit status is 1. With --json it is in "unreadable".`,
				Flags: []urfave.Flag{
					storeFlag(),
					&urfave.StringFlag{Name: "url", Usage: "only accounts that may be filled on this page"},
				},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return listAccounts(ctx, cmd, deps, out, errOut)
				},
			},
			{
				Name:      "check",
				Usage:     "Run an account's commands and say which gave a value",
				ArgsUsage: "[name]",
				Description: `Try the commands that print an account's username, password, or TOTP code,
without a browser. Without a name it checks every account that has a command.
Run it in a terminal. It shows "ok" or why a fill would fail, never a value or
a command's stdout or stderr, and exits with status 1 if a command failed. A
command that opens /dev/tty itself can still write to the terminal.

Without a name, an account whose secret or token does not open is reported after
the others, which are still checked, and the exit status is 1. With --json it is
in "unreadable".

   acred account check
   acred account check github`,
				Flags: []urfave.Flag{storeFlag()},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return checkAccounts(ctx, cmd, deps, out, errOut)
				},
			},
			{
				Name:      "rm",
				Aliases:   []string{"remove"},
				Usage:     "Remove an account",
				ArgsUsage: "<name>",
				Description: `It asks before removing. In a script, or with --json, pass --yes.

   acred account rm github
   acred account remove github --yes`,
				Flags: []urfave.Flag{
					storeFlag(),
					&urfave.BoolFlag{Name: "yes", Usage: "remove without asking"},
				},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return removeAccount(ctx, cmd, deps, out)
				},
			},
		},
	}
}

func agentsFlag() urfave.Flag {
	return &urfave.StringFlag{Name: "agents", Usage: "what agents may do with the account: allow, confirm, or deny"}
}

func matchFlag() urfave.Flag {
	return &urfave.StringFlag{Name: "match", Usage: "how much of its website a site stands for: host, website, or website-agents"}
}

// matchValue reads --match, which is empty if it was not given. Its error does
// not repeat what was.
func matchValue(cmd *urfave.Command) (string, error) {
	value := cmd.String("match")
	if cmd.IsSet("match") && !vault.ValidMatch(value) {
		return "", &usageError{msg: "--match is host, website, or website-agents"}
	}
	return value, nil
}

// agentsValue reads --agents, which is empty if it was not given. Its error does
// not repeat what was.
func agentsValue(cmd *urfave.Command) (string, error) {
	value := cmd.String("agents")
	if cmd.IsSet("agents") && !vault.ValidAgents(value) {
		return "", &usageError{msg: "--agents is allow, confirm, or deny"}
	}
	return value, nil
}

// editAccount changes an account without asking for any of its secrets.
func editAccount(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	if cmd.Args().Len() != 1 {
		return &usageError{msg: "expected exactly one <name> argument"}
	}
	agents, err := agentsValue(cmd)
	if err != nil {
		return err
	}
	match, err := matchValue(cmd)
	if err != nil {
		return err
	}
	var changes int
	for _, given := range []bool{cmd.IsSet("name"), cmd.IsSet("page"), agents != "", cmd.IsSet("site") || match != ""} {
		if given {
			changes++
		}
	}
	if changes != 1 || cmd.IsSet("site") != (match != "") {
		return &usageError{msg: "account edit needs --name, --page, --agents allow, confirm, or deny, or --site with " +
			"--match, and takes one at a time"}
	}
	var page string
	if cmd.IsSet("page") {
		// A host without a scheme is read as a site is. Neither error repeats what
		// was typed.
		typed := strings.TrimSpace(cmd.String("page"))
		site, err := siteOrigin(typed, true)
		if err != nil || strings.Contains(site, "*") {
			return &usageError{msg: "--page: give the address of a page, such as https://github.com/login"}
		}
		page, err = sitePage(typed, site)
		if err != nil {
			return &usageError{msg: "--page: " + err.Error()}
		}
		page = cmp.Or(page, site+"/")
	}
	var site string
	if match != "" {
		if site, err = siteOrigin(cmd.String("site"), true); err != nil {
			return &usageError{msg: "--site: " + err.Error()}
		}
	}
	if deps, err = deps.selectStore(ctx, cmd); err != nil {
		return err
	}
	if cmd.IsSet("name") {
		return renameAccount(ctx, cmd, deps, out)
	}
	granted := terminalGrant
	granted.loosen = deps.approveMore(cmd)
	var saved accountView
	if ops := (recorded{operations{deps, granted}}); page != "" {
		saved, err = ops.setPage(ctx, cmd.Args().First(), page)
	} else if match != "" {
		saved, err = ops.setMatch(ctx, cmd.Args().First(), site, match)
	} else {
		saved, err = ops.setAgents(ctx, cmd.Args().First(), agents)
	}
	if acrederr.IsCode(err, acrederr.UnknownAccount) {
		return unknownAlias()
	}
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, saved)
	}
	if page != "" {
		_, err = fmt.Fprintf(out, "Account %q now opens %s\n", saved.Alias, page)
		return err
	}
	if match != "" {
		_, err = fmt.Fprintf(out, "Account %q is now %s for %s\n", saved.Alias, match, site)
		return err
	}
	_, err = fmt.Fprintf(out, "Account %q is now %s for agents\n", saved.Alias, agents)
	return err
}

// renameAccount is account edit --name.
func renameAccount(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	alias, name := cmd.Args().First(), cmd.String("name")
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	// The terminal was shown no account, so it names the one that is there now.
	old, err := accounts.Lookup(ctx, alias)
	if acrederr.IsCode(err, acrederr.UnknownAccount) {
		return unknownAlias()
	}
	if err != nil {
		return err
	}
	renamed, err := recorded{operations{deps, terminalGrant}}.rename(ctx, alias, name, old.SavedAt)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, renamed)
	}
	if renamed.Alias == alias {
		_, err = fmt.Fprintf(out, "Account %q has that name already\n", alias)
		return err
	}
	_, err = fmt.Fprintf(out, "Renamed account %q to %q\n", alias, renamed.Alias)
	return err
}

// addAccount saves a whole account, asking for what the command line leaves
// out. Its secrets are only ever read from the terminal, never from arguments or
// the environment; a field may instead name a command that prints it. The
// terminal is required even when nothing is prompted for, so commands are
// registered only there. No refusal repeats a typed site or alias, which may be
// a secret put in the wrong place.
func addAccount(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	if cmd.Args().Len() > 1 {
		return &usageError{msg: "account add takes at most one <name> argument"}
	}
	alias, hasAlias := cmd.Args().First(), cmd.Args().Present()
	if hasAlias && vault.ValidateNewAlias(alias) != nil {
		return &usageError{msg: vault.NameRule}
	}
	allowHTTP := cmd.Bool("allow-http")
	var origins []string
	var page string
	for _, site := range cmd.StringSlice("site") {
		o, err := siteOrigin(site, allowHTTP)
		if err != nil {
			return &usageError{msg: "--site: " + err.Error()}
		}
		origins = append(origins, o)
		named, err := sitePage(site, o)
		if err != nil {
			return &usageError{msg: "--site: " + err.Error()}
		}
		// The page to open is the first that was given.
		page = cmp.Or(page, named)
	}
	account := vault.Account{Page: page, CreatedVia: vault.CreatedViaCLI}
	var err error
	if account.Agents, err = agentsValue(cmd); err != nil {
		return err
	}
	match, err := matchValue(cmd)
	if err != nil {
		return err
	}
	values, secretNames, err := parseNamedFields(cmd)
	if err != nil {
		return err
	}
	account.Values = values
	generate := cmd.Bool("generate-password")
	if generate && cmd.IsSet("password-command") {
		return &usageError{msg: "give --generate-password or --password-command, not both"}
	}
	for flag, command := range map[string]*string{
		"username-command": &account.UsernameCommand,
		"password-command": &account.PasswordCommand,
		"totp-command":     &account.TOTPCommand,
	} {
		if !cmd.IsSet(flag) {
			continue
		}
		if *command = cmd.String(flag); strings.TrimSpace(*command) == "" {
			return &usageError{msg: "--" + flag + " is empty"}
		}
	}
	if account.Tokens, err = parseTokens(cmd); err != nil {
		return err
	}
	if len(account.Tokens) > 0 && !account.HasCommand() {
		return &usageError{msg: "--token is for a command; give --username-command, --password-command, or --totp-command"}
	}
	deps, err = deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	if !deps.Prompter.Terminal() {
		return &usageError{msg: "account add needs a terminal, and stdin is not one"}
	}
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	// Before anything is typed for a save that would fail.
	if err := accounts.CheckKey(); err != nil {
		return err
	}
	if err := checkTokens(ctx, accounts, account.Tokens); err != nil {
		return err
	}
	defer deps.Prompter.Close()

	// The sites and the name come first, so that the question of a replacement
	// can say which sites it leaves out, before any secret is typed.
	if len(origins) == 0 {
		o, page, err := askSite(ctx, deps.Prompter, allowHTTP)
		if err != nil {
			return err
		}
		origins, account.Page = []string{o}, page
	}
	if !hasAlias {
		if alias, err = askAlias(ctx, deps.Prompter, accounts, origins[0]); err != nil {
			return err
		}
	}
	account.Alias, account.Origins = alias, origins
	// The account that the person agreed to replace, or nil if there was none.
	replaced, err := confirmReplace(ctx, deps.Prompter, accounts, account, secretNames)
	if err != nil {
		return err
	}
	if match != "" {
		account.Match = map[string]string{}
		for _, o := range origins {
			if err := vault.CheckSiteMatch(o, match); err != nil {
				return &usageError{msg: "--match: " + err.Error()}
			}
			account.Match[o] = match
		}
	}
	// offerSame offers to replace the account of the same website that has the
	// username, in place of saving another.
	offerSame := func() error {
		if replaced != nil {
			return nil
		}
		// One account that cannot be read does not stop a save of another.
		saved, err := accounts.List(ctx, "")
		if err != nil {
			return ctx.Err()
		}
		same, ok := vault.SameUsername(saved.Accounts, account.Username, account.Origins)
		if !ok {
			return nil
		}
		// A save takes no such name, so there is nothing to offer but a rename.
		if vault.ValidateAlias(same.Alias) != nil {
			deps.Prompter.Say(fmt.Sprintf("Account %q has this username on this website; %s", same.Alias, vault.NoCommand))
			return nil
		}
		if vault.ValidateNewAlias(same.Alias) != nil {
			deps.Prompter.Say(fmt.Sprintf("Account %q has this username on this website. To replace it, stop here and "+
				"rename it first, since %s: %s", same.Alias, vault.NameRule,
				vault.AccountCommand("acred account edit", same.Alias, " --name <new name>"+deps.reach)))
			return nil
		}
		yes, err := askYesNo(ctx, deps.Prompter, replaceQuestion(same, account, secretNames, true))
		if err != nil || !yes {
			return err
		}
		// It keeps its sites, and gets the new ones.
		sites := slices.Clone(same.Origins)
		for _, o := range account.Origins {
			if !slices.Contains(sites, o) {
				sites = append(sites, o)
			}
		}
		for _, o := range same.Origins {
			// An http site that was allowed when it was saved stays allowed.
			if _, err := origin.ParseAccountOrigin(o, false); err != nil {
				allowHTTP = true
			}
		}
		alias, replaced = same.Alias, &same
		account.Alias, account.Origins = same.Alias, sites
		return nil
	}
	if generate {
		if account.Password, err = vault.GeneratePassword(vault.GeneratedLength); err != nil {
			return err
		}
	}
	removes := func(field string) bool {
		if replaced == nil {
			return false
		}
		_, ok := replaced.Values[field]
		return ok || slices.Contains(replaced.SecretFields, field)
	}
	if err := askValues(ctx, deps.Prompter, &account, secretNames, offerSame, removes); err != nil {
		return err
	}

	// Output needs the terminal restored.
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	// The view has the canonical origins.
	granted := terminalGrant
	granted.dropPasskey = replaced != nil && replaced.Passkey != nil
	// A rename or save during the questions must not be lost under this one.
	granted.shown = &shownAccount{replaced}
	granted.loosen = deps.approveMore(cmd)
	saved, err := recorded{operations{deps, granted}}.save(ctx, account, allowHTTP)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, saved)
	}
	setting := ""
	if saved.Agents != "" {
		setting = "; " + saved.Agents + " for agents"
	}
	_, err = fmt.Fprintf(out, "Saved account %q for %s with %s%s\n",
		alias, strings.Join(saved.Origins, ", "), strings.Join(saved.Fields, ", "), setting)
	return err
}

// askSite asks until the answer names a site, and returns it with the page of it
// that the answer names, if any.
func askSite(ctx context.Context, prompter Prompter, allowHTTP bool) (site, page string, err error) {
	for {
		answer, err := prompter.Line(ctx, "Site: ")
		if err != nil {
			return "", "", err
		}
		o, err := siteOrigin(answer, allowHTTP)
		if err == nil {
			if page, err = sitePage(answer, o); err == nil {
				return o, page, nil
			}
		}
		prompter.Say(err.Error())
	}
}

// freeAlias is a name for an account of site that no account has.
func freeAlias(ctx context.Context, accounts *vault.Service, site string) (string, error) {
	return freeName(ctx, accounts, suggestedAlias(site))
}

// freeName is base, or else base with a number, which no account has.
func freeName(ctx context.Context, accounts *vault.Service, base string) (string, error) {
	suggestion := base
	for n := 2; ; n++ {
		_, err := accounts.Lookup(ctx, suggestion)
		if acrederr.IsCode(err, acrederr.UnknownAccount) {
			return suggestion, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// An account this build cannot read has no coded error, and is taken.
		if _, coded := errors.AsType[*acrederr.Error](err); coded {
			return "", err
		}
		suggestion = vault.NumberName(base, n)
	}
}

// askAlias asks for a name, suggesting one named for site that no account has.
func askAlias(ctx context.Context, prompter Prompter, accounts *vault.Service, site string) (string, error) {
	suggestion, err := freeAlias(ctx, accounts, site)
	if err != nil {
		return "", err
	}
	for {
		answer, err := prompter.Line(ctx, fmt.Sprintf("Name [%s]: ", suggestion))
		if err != nil {
			return "", err
		}
		alias := strings.TrimSpace(answer)
		if alias == "" {
			return suggestion, nil
		}
		if vault.ValidateNewAlias(alias) == nil {
			return alias, nil
		}
		prompter.Say(vault.NameRule)
	}
}

// confirmReplace asks before an existing account is replaced by account, and
// returns the one the person agreed to replace, or nil if there is none.
func confirmReplace(
	ctx context.Context, prompter Prompter, accounts *vault.Service, account vault.Account, secretNames []string,
) (*vault.AccountSummary, error) {
	old, err := accounts.Lookup(ctx, account.Alias)
	switch {
	case acrederr.IsCode(err, acrederr.UnknownAccount):
		return nil, nil
	case err != nil:
		return nil, err
	}
	yes, err := askYesNo(ctx, prompter, replaceQuestion(old, account, secretNames, false))
	if err == nil && !yes {
		err = fmt.Errorf("account %q was not changed", account.Alias)
	}
	return &old, err
}

// replaceQuestion asks about replacing old with account, or, as an offer of a
// second copy, with one that also keeps old's sites. It says the rule, which
// holds for whatever old has, and names what the metadata shows of that and the
// command line does not give, never a value. account holds what is given before
// any secret is asked for, and secretNames the secret fields still to be asked
// for. The secret of old is not read, as it may not be readable.
func replaceQuestion(old vault.AccountSummary, account vault.Account, secretNames []string, offer bool) string {
	question := fmt.Sprintf("Account %q exists. Everything you do not give again is removed", old.Alias)
	sites, ask := account.Origins, "Replace it?"
	if offer {
		question = fmt.Sprintf("Account %q has this username on this website. "+
			"It keeps its sites; everything else you do not give again is removed", old.Alias)
		sites, ask = old.Origins, "Replace it instead?"
	}
	var named []string
	if old.TOTPDigits > 0 && account.TOTPCommand == "" {
		named = append(named, "TOTP")
	}
	var fields []string
	for _, name := range slices.Sorted(slices.Values(slices.Concat(slices.Collect(maps.Keys(old.Values)), old.SecretFields))) {
		if _, ok := account.Values[name]; !ok && !slices.Contains(secretNames, name) {
			fields = append(fields, strconv.Quote(name))
		}
	}
	switch {
	case len(fields) == 1:
		named = append(named, "the field "+fields[0])
	case len(fields) > 1:
		named = append(named, "the fields "+andList(fields))
	}
	// Last, since a list of sites has commas of its own.
	left := slices.DeleteFunc(slices.Clone(old.Origins), func(o string) bool { return slices.Contains(sites, o) })
	const few = 3
	switch {
	case len(left) == 1:
		named = append(named, "the site "+left[0])
	case len(left) > few:
		named = append(named, fmt.Sprintf("the sites %s, and %d more", strings.Join(left[:few], ", "), len(left)-few))
	case len(left) > 1:
		named = append(named, "the sites "+andList(left))
	}
	if len(named) > 0 {
		question += ", including " + andList(named)
	}
	question += "."
	if old.Passkey != nil {
		question += fmt.Sprintf(" Its passkey for %s is lost.", old.Passkey.RPID)
	}
	return question + " " + ask + " [y/N] "
}

// andList joins items as a sentence has them.
func andList(items []string) string {
	switch n := len(items); n {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:n-1], ", ") + ", and " + items[n-1]
	}
}

// askYesNo asks a question whose default answer is no.
func askYesNo(ctx context.Context, prompter Prompter, question string) (bool, error) {
	answer, err := prompter.Line(ctx, question)
	a := strings.TrimSpace(answer)
	return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes"), err
}

// askValues prompts for the values that have no command, and for the password if
// it was not generated, until the account has at least one. named is called once
// the username is typed, before any secret is asked for, and removes then says
// whether the account being replaced has a field.
func askValues(
	ctx context.Context, prompter Prompter, account *vault.Account, secretNames []string, named func() error,
	removes func(field string) bool,
) error {
	askPassword := account.PasswordCommand == "" && account.Password == ""
	for {
		var err error
		for account.UsernameCommand == "" {
			username, err := prompter.Line(ctx, "Username (empty to skip): ")
			if err != nil {
				return err
			}
			if err = vault.CheckUsername(username); err == nil {
				account.Username = username
				break
			}
			prompter.Say(err.Error())
		}
		if err := named(); err != nil {
			return err
		}
		if askPassword {
			for {
				if account.Password, err = prompter.Secret(ctx, "Password (empty to skip): "); err != nil {
					return err
				}
				if err = vault.CheckPassword(account.Password); err == nil {
					break
				}
				prompter.Say(err.Error())
			}
		}
		for account.TOTPCommand == "" {
			seed, err := prompter.Secret(ctx, "TOTP secret or otpauth URI (empty to skip): ")
			if err != nil {
				return err
			}
			// Before parseSeed, which would skip a line break.
			if strings.ContainsFunc(seed, unicode.IsControl) {
				prompter.Say("a TOTP secret has no control characters, such as a tab or a line break")
				continue
			}
			// parseSeed's errors never hold the seed.
			if account.TOTP, err = parseSeed(seed); err == nil {
				break
			}
			prompter.Say(err.Error())
		}
		if account.SecretValues, err = promptSecretFields(ctx, prompter, secretNames, removes); err != nil {
			return err
		}
		if len(account.Values)+len(account.SecretValues) > 0 || account.Username != "" || account.Password != "" || account.TOTP != nil ||
			account.HasCommand() {
			return nil
		}
		needs := "an account needs a username, password, or TOTP secret"
		if len(secretNames) > 0 {
			needs = "an account needs a username, password, TOTP secret, or field"
		}
		prompter.Say(needs)
	}
}

// parseAccountOrigins parses the origins given for an account. On failure it
// also returns the index of the bad one; the error quotes it.
func parseAccountOrigins(origins []string, allowHTTP bool) ([]origin.Rule, int, error) {
	rules := make([]origin.Rule, len(origins))
	for i, o := range origins {
		var err error
		if rules[i], err = origin.ParseAccountOrigin(o, allowHTTP); err != nil {
			return nil, i, err
		}
	}
	return rules, 0, nil
}

// validateNewOrigins refuses origins that parse but may not be saved.
func validateNewOrigins(rules []origin.Rule) error {
	for _, r := range rules {
		if err := r.ValidateNew(); err != nil {
			return &usageError{msg: err.Error()}
		}
	}
	return nil
}

// parseSeed reads a TOTP seed as entered; a blank one means no TOTP.
func parseSeed(seed string) (*totp.Config, error) {
	if strings.TrimSpace(seed) == "" {
		return nil, nil
	}
	config, err := totp.Parse(seed)
	if err != nil {
		return nil, err
	}
	if err := vault.CheckTOTP(&config); err != nil {
		return nil, err
	}
	return &config, nil
}

// unreadableView is how --json gives an account or token that cannot be read.
type unreadableView struct {
	Kind    string `json:"kind"`           // account or token
	Name    string `json:"name,omitempty"` // if the item shows it
	File    string `json:"file,omitempty"` // of the file store, if the file cannot be read
	Code    string `json:"code"`
	Message string `json:"message"` // why, and what to do
}

func unreadableViews(unreadable []vault.Unreadable) []unreadableView {
	views := make([]unreadableView, len(unreadable))
	for i, u := range unreadable {
		kind, why := "account", payloadOf(u.Err)
		if u.Token {
			kind = "token"
		}
		views[i] = unreadableView{kind, u.Name, u.File, why.Code, why.Message}
	}
	return views
}

// sayUnreadable tells the person of each item that a listing left out.
func sayUnreadable(errOut io.Writer, unreadable []vault.Unreadable) {
	for _, u := range unreadable {
		writeError(errOut, errOut, false, payloadOf(u.Err))
	}
}

// incomplete is the error of a command whose list leaves something out, which it
// says, so that a script does not take the list for the whole.
func incomplete(unreadable []vault.Unreadable, err error) error {
	if err == nil && len(unreadable) > 0 {
		return errReported
	}
	return err
}

func listAccounts(ctx context.Context, cmd *urfave.Command, deps Dependencies, out, errOut io.Writer) error {
	if cmd.Args().Present() {
		return &usageError{msg: "account list takes no arguments"}
	}
	pageURL := cmd.String("url")
	if cmd.IsSet("url") {
		if _, err := origin.Normalize(pageURL); err != nil {
			// Not err, which quotes a URL that may carry a password.
			return &usageError{msg: "--url must be an http or https URL"}
		}
	}
	deps, err := deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	views, unreadable, err := operations{deps, terminalGrant}.list(ctx, pageURL)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return incomplete(unreadable, writeJSON(out, struct {
			Accounts   []accountView    `json:"accounts"`
			Unreadable []unreadableView `json:"unreadable,omitempty"`
		}{views, unreadableViews(unreadable)}))
	}
	defer sayUnreadable(errOut, unreadable) // after the table, where it is seen
	if len(views) == 0 {
		if len(unreadable) > 0 {
			return errReported
		}
		msg := "No accounts. Add one with: acred account add"
		if cmd.IsSet("url") {
			msg = "No accounts match that URL."
		}
		_, err = fmt.Fprintln(errOut, msg)
		return err
	}
	// Usernames are for a person, so a pipe, such as an agent reads, gets none.
	usernames := deps.IsTerminal != nil && deps.IsTerminal(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	// The page to open is for a person too, and has a column where one has it.
	opens := usernames && slices.ContainsFunc(views, func(v accountView) bool { return v.opens != "" })
	row := func(name, username, sites, fields, agents, via, page string) {
		if usernames {
			name += "\t" + username
		}
		if opens {
			via += "\t" + page
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", name, sites, fields, agents, via)
	}
	row("NAME", "USERNAME", "SITES", "FIELDS", "AGENTS", "CREATED_VIA", "OPENS")
	for _, v := range views {
		agents := cmp.Or(v.Agents, vault.AgentsAllow)
		row(shown(v.Alias), shown(v.username), listedSites(v), listedFields(v), agents, v.CreatedVia, shown(v.opens))
	}
	return incomplete(unreadable, w.Flush())
}

// removeAccount removes an account once the person agrees, or --yes says so.
func removeAccount(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	if cmd.Args().Len() != 1 {
		return &usageError{msg: "expected exactly one <name> argument"}
	}
	alias := cmd.Args().First()
	deps, err := deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	// An account this build cannot read has no coded error, and may still be removed.
	old, err := accounts.Lookup(ctx, alias)
	if acrederr.IsCode(err, acrederr.UnknownAccount) {
		return unknownAlias()
	}
	if _, coded := errors.AsType[*acrederr.Error](err); coded && !errors.Is(err, vault.ErrDamaged) {
		return err
	}
	if !cmd.Bool("yes") {
		if cmd.Bool("json") || !deps.Prompter.Terminal() {
			return &usageError{msg: "account rm needs --yes without a terminal or with --json"}
		}
		defer deps.Prompter.Close()
		question := fmt.Sprintf("Remove account %q? [y/N] ", alias)
		if old.Passkey != nil {
			question = fmt.Sprintf("Remove account %q and its passkey for %s? [y/N] ", alias, old.Passkey.RPID)
		}
		yes, err := askYesNo(ctx, deps.Prompter, question)
		if err != nil {
			return err
		}
		if !yes {
			return fmt.Errorf("account %q was not removed", alias)
		}
		// Output needs the terminal restored.
		if err := deps.Prompter.Close(); err != nil {
			return fmt.Errorf("restore terminal: %w", err)
		}
	}
	granted := terminalGrant
	granted.dropPasskey = true
	if err := (recorded{operations{deps, granted}}).remove(ctx, alias); err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, map[string]string{"removed": alias})
	}
	_, err = fmt.Fprintf(out, "Removed account %q\n", alias)
	return err
}

// unknownAlias is unknown_account without the name, which may be a secret typed
// in the wrong place.
func unknownAlias() error {
	return &acrederr.Error{Code: acrederr.UnknownAccount, Message: "no account has that name; see acred account list"}
}
