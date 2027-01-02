package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/importer"
	"github.com/brettinternet/acred/internal/vault"
)

func importCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      "import",
		Usage:     "Add the logins that another password manager exported",
		ArgsUsage: "<file>",
		Description: `The file is a CSV export (Chrome, Edge, Brave, Firefox, Apple Passwords,
LastPass, KeePassXC), a Bitwarden JSON export that is not encrypted
(Bitwarden, Vaultwarden), or a 1Password 1PUX file. acred finds which from
what the file holds. Only logins are taken.

Run it in a terminal. It lists each login as new, already here, different, or
skipped, and what it leaves out of the file. It asks once before adding the
new ones, and for each different one before taking the password and TOTP
secret of the file; the default keeps what is here. Imported accounts are deny
for agents unless --agents says otherwise. An agent with a shell, or one that
debugs the browser, can get around it.

The file holds every password in the clear. acred only reads it; delete it
when you are done.

   acred import passwords.csv
   acred import <(bw export --format json --raw)`,
		Flags: []urfave.Flag{
			storeFlag(),
			&urfave.StringFlag{Name: "agents", Usage: "what agents may do with the added accounts: deny (default), confirm, or allow"},
			&urfave.BoolFlag{Name: "allow-http", Usage: "permit an http site that is not on this machine"},
		},
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			return importFile(ctx, cmd, deps, out)
		},
	}
}

func importFile(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) (err error) {
	if cmd.Args().Len() != 1 || cmd.Args().First() == "" {
		return &usageError{msg: "expected exactly one <file> argument"}
	}
	if cmd.Bool("json") {
		return &usageError{msg: "import does not take --json"}
	}
	// It lists usernames, which are for a person.
	if !deps.atTerminal(out) {
		return &usageError{msg: "import needs a terminal, and stdin or stdout is not one"}
	}
	agents, err := agentsValue(cmd)
	if err != nil {
		return err
	}
	if agents == "" {
		agents = importAgents
	}
	if deps, err = deps.selectStore(ctx, cmd); err != nil {
		return err
	}
	ops := operations{deps, terminalGrant}
	// One entry for the import, unless it was asked for nothing.
	written := 0
	defer func() {
		if written > 0 || err != nil {
			ops.recordBulk(ctx, "import", written, err)
		}
	}()
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	// Before anything is typed for an import that would fail.
	if err := accounts.CheckKey(); err != nil {
		return err
	}
	path := cmd.Args().First()
	file, err := readImport(ctx, path)
	if err != nil {
		return err
	}
	allowHTTP := cmd.Bool("allow-http")
	plan, err := ops.compareImport(ctx, file, agents, allowHTTP)
	if err != nil {
		return vault.Explain(noImport, err)
	}
	if err := listImport(out, plan); err != nil {
		return err
	}
	defer deps.Prompter.Close()
	chosen, declined, err := chooseImport(ctx, deps.Prompter, plan)
	if err != nil {
		return err
	}
	// Output needs the terminal restored.
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	added, changed, failed := ops.importLogins(ctx, chosen, allowHTTP)
	written = added + changed
	// The account that the import stopped at is in use all the same.
	if errors.Is(failed, vault.ErrSaved) {
		written++
	}

	here, skipped := plan.counts()
	end := strings.Join(importEnd(added, changed, here, skipped, declined, file.OnDisk, path), "\n")
	_, err = fmt.Fprintln(out, end)
	if failed != nil {
		return importStopped(failed)
	}
	return err
}

// importAgents is what agents may do with an imported account that nothing else
// was said of.
const importAgents = vault.AgentsDeny

const noImport = "nothing was imported"

// readImport reads an export of which at least something was read.
func readImport(ctx context.Context, path string) (importer.File, error) {
	file, err := importer.ReadFile(ctx, path)
	if err != nil {
		return importer.File{}, err
	}
	return someLogins(file)
}

// someLogins is file, if at least something of it was read.
func someLogins(file importer.File) (importer.File, error) {
	// A file of which nothing was read may still hold passwords.
	if len(file.Logins)+len(file.Other) == 0 {
		return importer.File{}, errors.New("no login was found in the file; nothing was imported")
	}
	return file, nil
}

// importEnd is what an import says at its end, a line for each thing.
func importEnd(added, changed, here, skipped, declined int, onDisk bool, path string) []string {
	end := fmt.Sprintf("Added %d, changed %d, already here %d, skipped %d", added, changed, here, skipped)
	if declined > 0 {
		end += fmt.Sprintf(", left as you said %d", declined)
	}
	lines := []string{end}
	if onDisk {
		lines = append(lines, shown(path)+" still holds every password in the clear; delete it")
	}
	return lines
}

// importStopped is a failure partway through an import.
func importStopped(err error) error {
	return vault.Explain("the import stopped; import the file again for the rest", err)
}

// counts are the logins that are here already and those that are skipped.
func (p importPlan) counts() (here, skipped int) {
	for _, row := range p.rows {
		switch {
		case row.skip != "":
			skipped++
		case row.isHere():
			here++
		}
	}
	return here, skipped
}

const (
	// maxShown is how much of a title, username, or field name of a file is
	// printed.
	maxShown = 80
)

// importRow is a login of a file as it is listed.
type importRow struct {
	vault.Imported
	// skip says why the login is not imported, if it is not.
	skip string
	// name, username, and sites are what is listed of it.
	name, username string
	sites          []string
	left           []string // what of it no account here gets
}

func (r importRow) isHere() bool { return r.Here != nil && len(r.Differs) == 0 }

// takeable reports whether the person decides if the login is written.
func (r importRow) takeable() bool { return r.skip == "" && !r.isHere() }

// importPlan is what importing a file would do.
type importPlan struct {
	rows    []importRow // one for each login, in the order of the file
	other   []importer.Other
	columns []string
	// otherColumns counts the columns not read whose names are not printed.
	otherColumns int
}

// compareImport is what importing file would do. It writes nothing.
func (o operations) compareImport(
	ctx context.Context, file importer.File, agents string, allowHTTP bool,
) (importPlan, error) {
	var none importPlan
	if !o.grant.imports {
		return none, refuse("import")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	plan := importPlan{rows: make([]importRow, len(file.Logins)), other: file.Other,
		columns: file.Columns, otherColumns: file.OtherColumns}
	var made []vault.Account
	var at []int // the row of each of made
	for i, login := range file.Logins {
		account, left, skip := importedAccount(login, agents, allowHTTP)
		row := &plan.rows[i]
		row.skip, row.left = skip, left
		row.name, row.username, row.sites = cut(login.Title), cut(login.Username), account.Origins
		if len(row.sites) == 0 {
			for _, site := range login.Sites[:min(len(login.Sites), vault.MaxSites)] {
				if shownSite := siteShown(site.URL); shownSite != "" {
					row.sites = append(row.sites, shownSite)
				}
			}
		}
		if skip == "" {
			made, at = append(made, account), append(at, i)
		}
	}
	imported, err := accounts.CompareImport(ctx, made, o.grant.addsOnly)
	if err != nil {
		return none, err
	}
	for n, in := range imported {
		row := &plan.rows[at[n]]
		row.Imported = in
		row.name, row.sites = in.Account.Alias, in.Account.Origins
		over := fmt.Sprintf("the sites after the first %d", vault.MaxSites)
		if in.SitesOver && !slices.Contains(row.left, over) {
			row.left = append(row.left, over)
		}
		switch {
		case in.Twice:
			row.skip = "the file has it twice"
		case in.Here != nil:
			row.name = in.Here.Alias
			for _, what := range in.NotGiven {
				row.left = append(row.left, what+", which the account here is not given")
			}
		}
	}
	return plan, nil
}

// importedAccount is the account that a login of a file makes, before the store
// is looked at, and what of the login it leaves out, or else why there is none.
// The sites of the account are set even then, as far as they were read. No error
// of it holds a value.
func importedAccount(login importer.Login, agents string, allowHTTP bool) (vault.Account, []string, string) {
	account := vault.Account{Username: login.Username, Password: login.Password, Agents: agents, CreatedVia: vault.CreatedViaCLI}
	var left []string
	// needsHTTP says that a site would be taken with --allow-http.
	needsHTTP := false
	for _, site := range login.Sites[:min(len(login.Sites), vault.MaxSites)] {
		reason := site.Refuse
		var o string
		if reason == "" {
			var err error
			switch o, err = siteOrigin(site.URL, allowHTTP); {
			case err != nil:
				reason = "not a site that acred can use"
				if errors.Is(err, errSiteHTTP) {
					reason, needsHTTP = err.Error(), true
				}
			case strings.Contains(o, "*"):
				reason = "a pattern"
			case len(o) > vault.MaxSite:
				reason = "too long for a site"
			case splitsPassword(site.URL):
				reason = `not a site that acred can use, with an "@" after its first "/", "?", or "#"`
			}
		}
		if reason != "" {
			name := "a site"
			if s := siteShown(site.URL); s != "" {
				name = "the site " + s
			}
			left = append(left, name+": "+reason)
		} else {
			if !slices.Contains(account.Origins, o) {
				account.Origins = append(account.Origins, o)
			}
			if account.Page == "" {
				account.Page = vault.TakenPage(site.URL)
			}
		}
	}
	// The page that acred exported, or another set never to be filled for, which
	// is kept as it is.
	if login.Page != "" {
		if page, err := vault.PageURL(login.Page); err == nil && vault.OnSites(account.Origins, page) {
			account.Page = page
		} else {
			name := "a site"
			if s := siteShown(login.Page); s != "" {
				name = "the site " + s
			}
			left = append(left, name+": set never to be filled there")
		}
	}
	if len(login.Sites) > vault.MaxSites {
		left = append(left, fmt.Sprintf("the sites after the first %d", vault.MaxSites))
	}
	switch {
	case login.Skip != "":
		return account, nil, login.Skip
	case len(login.Sites) == 0 && login.Page == "":
		return account, nil, "it has no site"
	case len(account.Origins) == 0 && needsHTTP:
		return account, nil, errSiteHTTP.Error()
	case len(account.Origins) == 0:
		return account, nil, "it has no site that acred can use"
	case len(account.Password) > vault.MaxSecretLength:
		return account, nil, fmt.Sprintf("its password is over %d bytes", vault.MaxSecretLength)
	}
	if len(login.TOTP) > vault.MaxSecretLength {
		left = append(left, "the TOTP secret, which is too long")
	} else if seed, err := parseSeed(login.TOTP); err != nil {
		left = append(left, "the TOTP secret: "+err.Error())
	} else {
		account.TOTP = seed
	}
	for _, f := range login.Fields {
		if account.SecretValues == nil {
			account.SecretValues = map[string]string{}
		}
		_, taken := account.SecretValues[f.Name]
		if !taken {
			account.SecretValues[f.Name] = f.Value
			// Its error quotes neither.
			if err := vault.CheckFields(nil, account.SecretValues); err != nil {
				delete(account.SecretValues, f.Name)
				left = append(left, fmt.Sprintf("the field %q: %v", cut(f.Name), err))
			}
		} else {
			left = append(left, fmt.Sprintf("another field %q", cut(f.Name)))
		}
	}
	for _, what := range login.Left {
		left = append(left, cut(what))
	}

	// A title that Apple Passwords writes ends with the username.
	title := strings.TrimSuffix(login.Title, " ("+login.Username+")")
	if !strings.Contains(title, "://") {
		account.Alias = vault.NameFromTitle(title)
	}
	if account.Alias == "" {
		account.Alias = suggestedAlias(account.Origins[0])
	}
	valid, err := account.Validate(allowHTTP)
	if err != nil {
		return account, nil, err.Error()
	}
	return valid, left, ""
}

// authority splits the address of a file into its scheme, what is before the
// first "/", "?", or "#", and the rest.
func authority(url string) (scheme, before, after string) {
	before = strings.TrimSpace(url)
	if s, rest, ok := strings.Cut(before, "://"); ok && !strings.ContainsAny(s, "/?#") {
		scheme, before = s+"://", rest
	}
	if i := strings.IndexAny(before, "/?#"); i >= 0 {
		before, after = before[:i], before[i:]
	}
	return scheme, before, after
}

// splitsPassword reports whether what reads as a host and port may be a user and
// part of a password that holds a "/", "?", or "#".
func splitsPassword(url string) bool {
	_, before, after := authority(url)
	return strings.Contains(before, ":") && strings.Contains(after, "@")
}

// A scheme, and a host with a port if any, of which an address of a file may be
// printed.
var (
	shownScheme = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*://)?$`)
	shownHost   = regexp.MustCompile(`^(\[[0-9A-Fa-f:.]+\]|[\p{L}\p{M}\p{N}._*-]+)(:[0-9]{1,5})?$`)
)

// siteShown is what may be printed of a site of a file: its scheme and host, and
// not what can hold a secret, as user info, a path, and a query can. It is "" if
// that is not clear: where an "@" follows the host, which then may be part of a
// password, and where what stands for the host is not one.
func siteShown(url string) string {
	scheme, host, after := authority(url)
	if strings.Contains(after, "@") {
		return ""
	}
	host = host[strings.LastIndexByte(host, '@')+1:]
	if !shownScheme.MatchString(scheme) || !shownHost.MatchString(host) || len(scheme)+len(host) > maxShown {
		return ""
	}
	return scheme + host
}

// cut is the start of a text of a file, short enough to print.
func cut(text string) string {
	n := 0
	for i := range text {
		if n++; n > maxShown {
			return text[:i] + "..."
		}
	}
	return text
}

// listImport prints what an import would do. It holds no password, TOTP secret,
// or field value.
func listImport(out io.Writer, plan importPlan) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tUSERNAME\tSITES\tIMPORT")
	var left omissions
	for _, row := range plan.rows {
		status := "new"
		switch {
		case row.skip != "":
			status = "skipped: " + row.skip
		case row.isHere():
			status = "already here"
		case row.Here != nil:
			status = "different: " + differing(row.Differs)
		}
		// A line for each site, so that many of one login do not widen every line.
		sites := row.sites
		if len(sites) == 0 {
			sites = []string{""}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", shown(row.name), shown(row.username), sites[0], status)
		for _, site := range sites[1:] {
			fmt.Fprintf(w, "\t\t%s\t\n", site)
		}
		for _, thing := range row.left {
			left.add(thing, row.name)
		}
	}
	for _, other := range plan.other {
		left.add(notLogin(other), cut(other.Title))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(left.what) == 0 && len(plan.columns) == 0 && plan.otherColumns == 0 {
		return nil
	}
	fmt.Fprintln(out, "Left out of the file:")
	left.print(out)
	if columns := plan.columnsNotRead(); columns != "" {
		fmt.Fprintf(out, "  %s\n", columns)
	}
	return nil
}

// columnsNotRead says which columns of the file are not read, if any.
func (p importPlan) columnsNotRead() string {
	switch named, n := strings.Join(p.columns, ", "), p.otherColumns; {
	case named != "" && n > 0:
		return fmt.Sprintf("columns that acred does not read: %s and %s", named, counted(n, "other"))
	case named != "":
		return "columns that acred does not read: " + named
	case n > 0:
		return counted(n, "column") + " that acred does not read"
	}
	return ""
}

// notLogin says why an entry of a file that is no login is left out.
func notLogin(other importer.Other) string { return other.Kind + ", which is not a login" }

// omissions is what an import or an export leaves out: each thing, with the
// names that have it, in the order first met.
type omissions struct {
	what []string
	of   map[string][]string
}

func (o *omissions) add(thing, name string) {
	if _, ok := o.of[thing]; !ok {
		if o.of == nil {
			o.of = map[string][]string{}
		}
		o.what = append(o.what, thing)
	}
	o.of[thing] = append(o.of[thing], shown(name))
}

func (o omissions) print(out io.Writer) {
	for _, thing := range o.what {
		fmt.Fprintf(out, "  %s (%d): %s\n", shown(thing), len(o.of[thing]), strings.Join(o.of[thing], ", "))
	}
}

// differing names the values that differ.
func differing(values []string) string {
	words := make([]string, len(values))
	for i, v := range values {
		words[i] = v
		if v == vault.FieldTOTP {
			words[i] = "TOTP secret"
		}
	}
	return andList(words)
}

// chooseImport asks which logins to import: one question for the new ones, and
// one for each that differs. All of it comes before anything is written. declined
// is how many logins the answers left.
func chooseImport(ctx context.Context, prompter Prompter, plan importPlan) (chosen []vault.Imported, declined int, err error) {
	var added []vault.Imported
	for _, row := range plan.rows {
		if row.takeable() && row.Here == nil {
			added = append(added, row.Imported)
		}
	}
	if len(added) > 0 {
		yes, err := askYesNo(ctx, prompter, "Add "+accountCount(len(added))+" marked new? [y/N] ")
		if err != nil {
			return nil, 0, err
		}
		if yes {
			chosen = added
		} else {
			declined = len(added)
		}
	}
	for _, row := range plan.rows {
		if !row.takeable() || row.Here == nil {
			continue
		}
		yes, err := askYesNo(ctx, prompter, fmt.Sprintf("Take the %s of the file into account %q? [y/N] ",
			differing(row.Differs), row.name))
		if err != nil {
			return nil, 0, err
		}
		if yes {
			chosen = append(chosen, row.Imported)
		} else {
			declined++
		}
	}
	return chosen, declined, nil
}

// importLogins writes the chosen logins, one account at a time, until one fails
// or ctx ends. It returns how many it added and changed.
func (o operations) importLogins(
	ctx context.Context, chosen []vault.Imported, allowHTTP bool,
) (added, changed int, err error) {
	if !o.grant.imports {
		return 0, 0, refuse("import")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return 0, 0, err
	}
	for _, in := range chosen {
		if err := ctx.Err(); err != nil {
			return added, changed, err
		}
		// What is begun is finished, whoever stops waiting.
		if err := accounts.Import(context.WithoutCancel(ctx), in, allowHTTP); err != nil {
			if errors.Is(err, vault.ErrChanged) {
				err = changedMeanwhile(added)
			}
			return added, changed, vault.OfAccount(in.Account.Alias, err)
		}
		if in.Here == nil {
			added++
		} else {
			changed++
		}
	}
	return added, changed, nil
}

// changedMeanwhile is vault.ErrChanged of an import that had added that many
// accounts, which ErrChanged's "nothing was changed" would deny.
type changedMeanwhile int

func (n changedMeanwhile) Error() string {
	return "it changed since it was listed and was not changed; " + accountCount(int(n)) + " added before it"
}

func (changedMeanwhile) Is(target error) bool { return target == vault.ErrChanged }

// counted is n of a word.
func counted(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return fmt.Sprintf("%d %s", n, word)
}
