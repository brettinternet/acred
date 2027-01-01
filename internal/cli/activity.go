package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// activityPath is where the record is kept, or empty if nowhere is known.
func activityPath() string { return xdgPath("XDG_STATE_HOME", ".local/state", "activity.jsonl") }

// recorded is operations as every client calls them: a sign-in, a change, and a
// showing or copying is recorded once it has ended, whatever the outcome. A
// failure to record is no failure of the operation, and says nothing.
type recorded struct{ operations }

// mcpClientKey is the context key of the name an MCP client gives itself.
type mcpClientKey struct{}

func (o operations) record(ctx context.Context, e activity.Entry) {
	e.Client = o.grant.name
	e.ClientName, _ = ctx.Value(mcpClientKey{}).(string)
	// The file is the person's, and no error about it reaches a client.
	_ = o.deps.Activity.Append(e)
}

// recordBulk records an import, a backup, a restore, or an export as one entry,
// with how many accounts and none of their names.
func (o operations) recordBulk(ctx context.Context, operation string, accounts int, err error) {
	o.record(ctx, activity.Entry{Operation: operation, Accounts: accounts, Result: resultOf(err)})
}

const resultCancelled = "cancelled"

// resultOf is the code of err. Its message may hold text of a page or a store.
func resultOf(err error) string {
	switch {
	case err == nil:
		return activity.OK
	case errors.Is(err, context.Canceled):
		return resultCancelled
	}
	return payloadOf(err).Code
}

// watched is o, and whether an operation of it has opened the store.
func (o operations) watched() (operations, *bool) {
	opened, open := new(bool), o.deps.OpenStore
	o.deps.OpenStore = func(options vault.Options) (vault.Store, error) {
		*opened = true
		return open(options)
	}
	return o, opened
}

// has reports whether an account of this name is stored, and whether it can be
// read.
func (o operations) has(ctx context.Context, alias string) (stored, readable bool) {
	accounts, err := o.deps.accounts()
	if err != nil {
		return false, false
	}
	listing, err := accounts.ListOf(ctx, "", func(name string) bool { return name == alias })
	if err != nil {
		return false, false
	}
	if len(listing.Accounts) > 0 {
		return true, true
	}
	return slices.ContainsFunc(listing.Unreadable, func(u vault.Unreadable) bool {
		return !u.Token && u.Name == alias
	}), false
}

// knownWait bounds the look for the account of a name.
const knownWait = 100 * time.Millisecond

// known is the name to record of an account that a client named. After a failure
// it is kept only if an account has it, since what was typed as a name may be a
// username or a secret. An operation refused before it opened the store is not
// a reason to open it, which might prompt.
func (o operations) known(ctx context.Context, alias string, opened bool, err error) string {
	// What was written, or may have been, is an account's name.
	if err == nil || vault.MayBeWritten(err) {
		return alias
	}
	// A store that did not open is not asked again, which might prompt.
	if alias == "" || !opened || o.deps.Activity == nil ||
		acrederr.IsCode(err, acrederr.StoreUnavailable) || acrederr.IsCode(err, acrederr.StoreDenied) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), knownWait)
	defer cancel()
	found := make(chan bool, 1)
	go func() {
		stored, _ := o.has(ctx, alias)
		found <- stored
	}()
	select {
	case ok := <-found:
		if ok {
			return alias
		}
	case <-ctx.Done():
	}
	return ""
}

// recordAccount records an operation on one account, of which origins holds the
// sites as the client gave them.
func (o operations) recordAccount(
	ctx context.Context, operation, alias string, opened bool, origins, fields []string, err error,
) {
	// A save that failed although the account was written and is in use is a save.
	if errors.Is(err, vault.ErrSaved) {
		err = nil
	}
	e := activity.Entry{
		Operation: operation, Alias: o.known(ctx, alias, opened, err), Fields: fields, Result: resultOf(err),
	}
	if len(origins) > 0 {
		e.Origin = origins[0] // the record keeps only an origin of it
	}
	// A refusal of one site among several says which.
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		if refused, ok := coded.Details["origin"].(string); ok {
			e.Origin = refused
		}
	}
	o.record(ctx, e)
}

func (o recorded) fill(
	ctx context.Context, connect func(context.Context) (Browser, error), opts fill.Options,
) (fill.Result, error) {
	// The account and the page, which a refusal or a result may leave out.
	var alias, page string
	opts.Found = func(a, p string) { alias, page = a, p }
	ops, opened := o.watched()
	result, err := ops.fill(ctx, connect, opts)
	// A passkey fill that waits for the page has signed nothing yet.
	if err == nil && result.Passkey != nil && result.Passkey.Status == fill.PasskeyWaiting {
		return result, nil
	}
	if alias == "" {
		alias = o.known(ctx, opts.Alias, *opened, err)
	}
	fields := result.Filled
	if err != nil {
		// Of what was listed, only the names that every account has.
		fields = slices.DeleteFunc(slices.Clone(opts.Only), func(f string) bool {
			return !slices.Contains(fill.OnlyNames(), f)
		})
		if coded, ok := errors.AsType[*acrederr.Error](err); ok && page == "" {
			page, _ = coded.Details["origin"].(string)
		}
	}
	o.record(ctx, activity.Entry{
		Operation: "fill", Alias: alias, Origin: page, Fields: fields, Result: resultOf(err),
	})
	return result, err
}

func (o recorded) save(ctx context.Context, account vault.Account, allowHTTP bool) (accountView, error) {
	ops, opened := o.watched()
	view, err := ops.save(ctx, account, allowHTTP)
	o.recordAccount(ctx, "save", account.Alias, *opened, account.Origins, view.Fields, err)
	return view, err
}

func (o recorded) edit(ctx context.Context, alias string, replaces time.Time, edit vault.Edit) (accountView, error) {
	ops, opened := o.watched()
	view, err := ops.edit(ctx, alias, replaces, edit)
	operation, name := "edit", alias
	if alias == "" {
		operation, name = "save", edit.Account.Alias
	}
	o.recordAccount(ctx, operation, name, *opened, edit.Account.Origins, view.Fields, err)
	return view, err
}

func (o recorded) setMatch(ctx context.Context, alias, site, match string) (accountView, error) {
	ops, opened := o.watched()
	view, err := ops.setMatch(ctx, alias, site, match)
	// A site that the account does not have may be anything typed.
	var sites []string
	if err == nil {
		sites = []string{site}
	}
	o.recordAccount(ctx, "edit", alias, *opened, sites, nil, err)
	return view, err
}

func (o recorded) setAgents(ctx context.Context, alias, agents string) (accountView, error) {
	ops, opened := o.watched()
	view, err := ops.setAgents(ctx, alias, agents)
	o.recordAccount(ctx, "edit", alias, *opened, view.Origins, nil, err)
	return view, err
}

func (o recorded) remove(ctx context.Context, alias string) error {
	ops, opened := o.watched()
	err := ops.remove(ctx, alias)
	o.recordAccount(ctx, "remove", alias, *opened, nil, nil, err)
	return err
}

// rename records the name the account had.
func (o recorded) rename(ctx context.Context, alias, newAlias string, savedAt time.Time) (accountView, error) {
	ops, opened := o.watched()
	view, err := ops.rename(ctx, alias, newAlias, savedAt)
	o.recordAccount(ctx, "rename", alias, *opened, view.Origins, nil, err)
	return view, err
}

// reveal records a showing or a copying, as operation says.
func (o recorded) reveal(ctx context.Context, operation, alias, field string) (revealed, error) {
	ops, opened := o.watched()
	got, err := ops.reveal(ctx, operation, alias, field)
	var fields []string
	if err == nil || slices.Contains(fill.OnlyNames(), field) {
		fields = []string{field}
	}
	o.recordAccount(ctx, operation, alias, *opened, nil, fields, err)
	return got, err
}

// agentRefusal reports that e is a sign-in or a save that an agent was refused.
func agentRefusal(e activity.Entry) bool {
	return (e.Client == clientMCP || e.Client == clientCLI) && (e.Operation == "fill" || e.Operation == "save") &&
		e.Result != activity.OK && e.Result != resultCancelled && e.Result != "usage"
}

// recentRefusal is how long the popup says that an agent was refused.
const recentRefusal = 10 * time.Minute

// refusedOn is the latest refusal of an agent on site that no sign-in there has
// followed.
func refusedOn(entries []activity.Entry, site string, now time.Time) (activity.Entry, bool) {
	for _, e := range entries { // newest first
		if now.Sub(e.Time) > recentRefusal {
			break
		}
		if e.Origin != site {
			continue
		}
		if e.Operation == "fill" && e.Result == activity.OK {
			break
		}
		if agentRefusal(e) {
			return e, true
		}
	}
	return activity.Entry{}, false
}

// refusalReasons says what a code means to a person who sees no code.
var refusalReasons = map[string]string{
	acrederr.NoMatchingAccount:  "no account here",
	acrederr.OriginNotAllowed:   "not for this site",
	acrederr.NotPermitted:       "not permitted",
	acrederr.AmbiguousAccount:   "several accounts fit",
	acrederr.AmbiguousTab:       "several tabs fit",
	acrederr.NoMatchingTab:      "account is for another site",
	acrederr.NoValue:            "a value is missing",
	acrederr.NoField:            "no field to fill",
	acrederr.AmbiguousField:     "unclear fields",
	acrederr.NoSubmitControl:    "no button to submit",
	acrederr.SubmitBlocked:      "submit was blocked",
	acrederr.Navigated:          "page changed",
	acrederr.PageUnresponsive:   "page did not answer",
	acrederr.TOTPBusy:           "no TOTP code was free",
	acrederr.StoreUnavailable:   "store is unavailable",
	acrederr.StoreDenied:        "store was refused",
	acrederr.SourceFailed:       "a command failed",
	acrederr.PasskeyRefused:     "passkey was refused",
	acrederr.OutOfTime:          "out of time",
	acrederr.BrowserUnavailable: "browser did not answer",
}

// refusedHere is what the popup is told of a refusal on its site.
type refusedHere struct {
	Reason string `json:"reason"`
	// Alias names the account to open, if there is one.
	Alias string `json:"alias,omitempty"`
	// Unreadable is an account that is there and cannot be read, which nothing
	// here can fix and the list names.
	Unreadable bool `json:"unreadable,omitempty"`
}

// refusal is what the popup says about site, or nil. No failure to read the
// record or the account is one of the list.
func (o operations) refusal(ctx context.Context, site string) *refusedHere {
	entries, err := o.deps.Activity.Entries()
	if err != nil {
		return nil
	}
	e, ok := refusedOn(entries, site, time.Now())
	if !ok {
		return nil
	}
	found := &refusedHere{Reason: refusalReasons[e.Result]}
	if found.Reason == "" {
		found.Reason = "sign-in failed"
	}
	if e.Alias == "" {
		return found
	}
	switch stored, readable := o.has(ctx, e.Alias); {
	case readable:
		found.Alias = e.Alias
	case stored:
		found.Unreadable = true
	}
	return found
}

func activityCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "activity",
		Usage: "Show recent sign-ins, refusals, and changes, newest first",
		Description: `The record is $XDG_STATE_HOME/acred/activity.jsonl, else
~/.local/state/acred/activity.jsonl, and keeps the last 1000 entries: the time,
client, operation, account name, site, field names, and result. It holds no
value, username, or address past the site. It is not an audit log, since whoever
can write the file can change it.`,
		Action: func(_ context.Context, cmd *urfave.Command) error {
			if cmd.Args().Present() {
				return &usageError{msg: "activity takes no arguments"}
			}
			entries, err := deps.Activity.Entries()
			if err != nil {
				return fmt.Errorf("cannot read the record: %w", err)
			}
			if cmd.Bool("json") {
				return writeJSON(out, map[string]any{"activity": append([]activity.Entry{}, entries...)})
			}
			if len(entries) == 0 {
				_, err := fmt.Fprintln(out, "No activity recorded")
				return err
			}
			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "TIME\tCLIENT\tOPERATION\tNAME\tSITE\tFIELDS\tRESULT")
			for _, e := range entries {
				client := e.Client
				if e.ClientName != "" {
					client += " (" + e.ClientName + ")"
				}
				name := shown(e.Alias)
				if e.Accounts > 0 {
					name = accountCount(e.Accounts)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					e.Time.Local().Format("2006-01-02 15:04:05"), shown(client), shown(e.Operation), name,
					e.Origin, shown(strings.Join(e.Fields, ",")), e.Result)
			}
			return w.Flush()
		},
	}
}

// checkActivity warns if nothing can be recorded, and is nil otherwise.
func checkActivity(log *activity.Log) *check {
	if log == nil {
		return nil
	}
	err := log.Writable()
	if err == nil {
		return nil
	}
	return &check{
		Name: "activity", Status: statusWarn,
		Message: "activity is not recorded: " + err.Error(),
		Fix:     "let your user write there, or set XDG_STATE_HOME to a directory of your own",
	}
}
