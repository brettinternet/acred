package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// opUse is the extension's request to make a previous password the password.
const opUse = "use"

// The values of extension.save.
const (
	saveConfirm = "confirm"
	saveAllow   = "allow"
	saveDeny    = "deny"
)

// The values of extension.fill.
const (
	fillAllow   = "allow"
	fillConfirm = "confirm"
)

// fillAsks says in a refusal why the person was asked about a fill.
const fillAsks = "extension.fill is confirm"

// confirmTimeout is how long the person has to answer.
const confirmTimeout = 2 * time.Minute

// An agent's fill that asks the person writes nothing after agentDeadline from
// its start, within the 60 seconds that MCP clients built on the TypeScript SDK
// wait, and the person has agentAskTimeout of it to answer.
const agentAskTimeout = 45 * time.Second

// agentDeadline is a variable for the tests.
var agentDeadline = 55 * time.Second

// saveSetting is what a save, removal, or import from the extension takes.
func saveSetting(file configFile) (value, selectedBy string) {
	if value, set := file.values[saveKey]; set {
		return value, "file"
	}
	return saveConfirm, "default"
}

// extensionRevealSetting is what showing or copying a secret in the extension
// takes.
func extensionRevealSetting(file configFile) (value, selectedBy string) {
	if value, set := file.values[extensionRevealKey]; set {
		return value, "file"
	}
	return revealConfirm, "default"
}

// fillSetting is what a fill that a person starts in the browser takes.
func fillSetting(file configFile) (value, selectedBy string) {
	if value, set := file.values[fillKey]; set {
		return value, "file"
	}
	return fillAllow, "default"
}

// listedAccount is what the extension shows of an account. Nothing else of it is
// sent to the browser.
type listedAccount struct {
	Alias    string   `json:"alias"`
	Username string   `json:"username,omitempty"`
	Origins  []string `json:"origins"`
	TOTP     bool     `json:"totp"`
	// Site is the host the account was saved for, if the page is another.
	Site string `json:"site,omitempty"`
}

// otherAccount is what the popup is told of an account that may not be filled on
// the page: no username, which a view of it gives.
type otherAccount struct {
	Alias   string   `json:"alias"`
	Origins []string `json:"origins"`
}

// unreadItem is what the extension is told of an account or token that cannot be
// read: enough to name it, and no path or reason.
type unreadItem struct {
	Name  string `json:"name,omitempty"`
	Token bool   `json:"token,omitempty"`
}

// listResult is what the host answers a list with.
type listResult struct {
	Accounts []listedAccount `json:"accounts"`
	Others   []otherAccount  `json:"others"`
	// Omitted counts the other accounts that did not fit in the answer.
	Omitted int `json:"omitted,omitempty"`
	// Add says that the page's origin could be saved as a site.
	Add bool `json:"add,omitempty"`
	// Opens is the page to keep with an account that is added here.
	Opens      string       `json:"opens,omitempty"`
	Unreadable []unreadItem `json:"unreadable,omitempty"`
	Refused    *refusedHere `json:"refused,omitempty"`
}

// savedAccount is what the host answers a save with.
type savedAccount struct {
	Alias   string   `json:"alias"`
	Origins []string `json:"origins"`
	// Filled says that a fill followed, of a form that sets or changes a password.
	Filled bool `json:"filled,omitempty"`
}

// person answers the extension in the native host. The browser starts the host
// with no flags and none of acred's variables, so the store and the rest come
// from the configuration file, which is read for each request.
func (d Dependencies) person(cmd *urfave.Command) func(
	context.Context, extension.Request, func(context.Context) (*extension.Client, error),
) (any, error) {
	return func(
		ctx context.Context, request extension.Request, connect func(context.Context) (*extension.Client, error),
	) (any, error) {
		answer, err := d.answer(ctx, cmd, request, connect)
		if err != nil {
			// The code and message the CLI would print.
			p := payloadOf(err)
			return nil, &acrederr.Error{Code: p.Code, Message: p.Message, Details: p.Details}
		}
		return answer, nil
	}
}

func (d Dependencies) answer(
	ctx context.Context, cmd *urfave.Command, request extension.Request,
	connect func(context.Context) (*extension.Client, error),
) (any, error) {
	file := loadConfig()
	if file.problem != nil {
		return nil, &usageError{msg: file.problem.message}
	}
	d, err := d.selectStore(context.WithValue(ctx, configContextKey{}, file), cmd)
	if err != nil {
		return nil, err
	}
	setting, _ := saveSetting(file)
	ops := recorded{operations{d, d.extensionGrant(setting)}}
	switch request.Op {
	case "view", confirm.Show, confirm.Copy:
		secrets, _ := extensionRevealSetting(file)
		ops.grant = d.extensionRevealGrant(setting, secrets)
		if request.Op == "view" {
			return viewForExtension(ctx, ops.operations, request.Args)
		}
		return revealForExtension(ctx, ops, request.Op, request.Args)
	case "list":
		return listForExtension(ctx, ops, request.URL, request.Path, setting != saveDeny)
	case "fill":
		open := func(ctx context.Context) (Browser, error) { return opened(connect(ctx)) }
		// The file alone says whether the person is asked: nothing that the
		// extension sends does.
		asks, _ := fillSetting(file)
		opts := fill.Options{
			Alias: request.Alias, TargetID: request.Tab, Opened: request.Opened, AskPerson: asks == fillConfirm,
		}
		return ops.fill(ctx, open, opts)
	case opRefill:
		if setting == saveDeny {
			return nil, notPermitted("the configuration file sets extension.save to deny, "+
				"so no new password is filled", nil)
		}
		return refillFromExtension(ctx, ops, request.Args, connect)
	case confirm.Save, confirm.Remove, confirm.Import, opUse, opChange:
		if setting == saveDeny {
			return nil, deniedBySetting()
		}
		if request.Op == confirm.Import {
			return importFromExtension(ctx, ops.operations, request.Args)
		}
		if request.Op == confirm.Remove {
			return removeFromExtension(ctx, ops, request.Args)
		}
		if request.Op == opUse {
			return useFromExtension(ctx, ops, request.Args)
		}
		if request.Op == opChange {
			return changeFromExtension(ctx, ops, request.Args, connect)
		}
		return saveFromExtension(ctx, ops, request.Args, connect)
	}
	return nil, errors.New("the extension asked for an operation acred does not have")
}

// listForExtension is the popup's list, from one read of the store: the accounts
// that may be filled on the page, and the name and sites of all the others. With
// no page, as in a tab that shows no website, all are others, of which the
// answer holds as many as fit it. saves says that extension.save lets something
// be saved.
func listForExtension(ctx context.Context, ops recorded, address, path string, saves bool) (any, error) {
	var page string
	if address != "" {
		// The refusal of an address repeats it.
		var err error
		if page, err = origin.Normalize(address); err != nil {
			return nil, &usageError{msg: "acred cannot use the address of this site"}
		}
	}
	listing, err := ops.summaries(ctx, "")
	if err != nil {
		return nil, err
	}
	var fitting []vault.AccountSummary
	if page != "" {
		fitting = vault.Fitting(listing.Accounts, page, true)
	}
	others := []otherAccount{}
	for _, a := range listing.Accounts {
		if page == "" || !a.Fit(page, true).Allowed() {
			others = append(others, otherAccount{a.Alias, a.Origins})
		}
	}
	listed := make([]listedAccount, len(fitting))
	for i, a := range fitting {
		v := viewOf(a)
		listed[i] = listedAccount{
			v.Alias, v.username, v.Origins, slices.Contains(v.Fields, vault.FieldTOTP), a.SavedFor(page),
		}
	}
	unread := make([]unreadItem, len(listing.Unreadable))
	for i, u := range listing.Unreadable {
		unread[i] = unreadItem{u.Name, u.Token}
	}
	result := listResult{
		Accounts: listed, Others: others, Unreadable: unread,
		Add: saves && page != "" && checkSites("", []string{page}, vault.AccountSummary{}) == nil,
	}
	if result.Add {
		result.Opens = vault.TakenPage(page + path)
	}
	if page != "" {
		result.Refused = ops.refusal(ctx, page)
	}
	if err := result.cut(extension.AnswerRoom); err != nil {
		return nil, err
	}
	return result, nil
}

// cut leaves of the other accounts, in their order, as many as the encoded
// result has room for, and counts the rest. All else of it stays whole.
func (r *listResult) cut(room int) error {
	others := r.Others
	// Without them, and with the longest count there can be.
	r.Others, r.Omitted = []otherAccount{}, len(others)
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	size, fit := len(data), 0
	for ; fit < len(others); fit++ {
		data, err := json.Marshal(others[fit])
		if err != nil {
			return err
		}
		if fit > 0 {
			size++ // the comma
		}
		if size += len(data); size > room {
			break
		}
	}
	r.Others, r.Omitted = others[:fit], len(others)-fit
	return nil
}

// extensionGrant is that of a person at the browser, who lists, fills, and views,
// and saves, edits, removes, renames, and imports as extension.save says.
func (d Dependencies) extensionGrant(setting string) grant {
	g := grant{name: clientExtension, list: true, fill: true, view: true, person: true, addsOnly: true}
	if setting == saveDeny {
		return g
	}
	g.edit, g.remove, g.rename, g.imports, g.save = true, true, true, true, savePolicy{unrestricted: true}
	// What lets more happen is asked about under allow too.
	g.oneQuestion, g.loosen = true, d.approve
	if setting != saveAllow {
		g.approve = d.approve
	}
	return g
}

// extensionRevealGrant is extensionGrant with what shows and copies a value, as
// extension.reveal says in secrets. Its approve is of that alone, so no save or
// removal is done with it.
func (d Dependencies) extensionRevealGrant(setting, secrets string) grant {
	g := d.extensionGrant(setting)
	g.reveal, g.inBrowser, g.secrets, g.secretsSetting = true, true, secrets, extensionRevealKey
	g.approve = func(ctx context.Context, change confirm.Change) error {
		return d.ask(ctx, change, confirmTimeout)
	}
	g.reread = func() error {
		file := loadConfig()
		if file.problem != nil {
			return &usageError{msg: file.problem.message}
		}
		if now, _ := extensionRevealSetting(file); now == revealDeny {
			return operations{d, grant{secrets: now, secretsSetting: extensionRevealKey}}.withheld()
		}
		return nil
	}
	return g
}

func deniedBySetting() error {
	return notPermitted("the configuration file sets extension.save to deny, so nothing is saved or removed", nil)
}

// The refusals of ask that are about the answer.
var (
	errDeclined   = errors.New("the person declined")
	errUnanswered = errors.New("the person did not answer in time")
)

// overSSH says that the person is at another computer's screen.
func overSSH() bool { return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" }

// errOverSSH is why nobody can be asked over SSH: the system may say that it can
// ask, but the dialog would open on this computer.
var errOverSSH = fmt.Errorf("%w over SSH", confirm.ErrUnavailable)

// unaskable is why the person cannot be asked here, found without asking, or
// nil. It is a confirm.ErrUnavailable.
func (d Dependencies) unaskable() error {
	if overSSH() {
		return errOverSSH
	}
	if d.Confirmer == nil {
		return confirm.ErrUnavailable
	}
	if c, ok := d.Confirmer.(interface{ Available() error }); ok && c.Available() != nil {
		return confirm.ErrUnavailable
	}
	return nil
}

// atScreen reports that the system says this process's session is one at the
// computer's screen.
func (d Dependencies) atScreen() bool {
	c, ok := d.Confirmer.(interface{ AtScreen() bool })
	return ok && c.AtScreen()
}

// ask puts one question to the person, one at a time among all of this user's
// acreds, and returns nil only if they approved it within wait. The caller has
// checked that the change can be shown.
func (d Dependencies) ask(ctx context.Context, change confirm.Change, wait time.Duration) error {
	if err := d.unaskable(); err != nil {
		return err
	}
	release, err := extension.HoldQuestion()
	if err != nil {
		return err
	}
	defer release()
	asking, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	switch err := d.Confirmer.Confirm(asking, change); {
	case errors.Is(err, confirm.ErrUnavailable):
		return err
	// An approval that comes after the time, or after the caller is gone, is none.
	case asking.Err() != nil:
		return errUnanswered
	case err != nil:
		return errDeclined
	}
	return nil
}

// cannotAsk is the refusal of a change where nobody can be asked about it,
// which says what to do instead.
func cannotAsk(change confirm.Change) error {
	const nothing = "acred cannot ask you here, so nothing changed; "
	// The setting is confirm, or the change lets more happen, which is asked
	// about whatever it says.
	setting, _ := saveSetting(loadConfig())
	switch {
	case change.Operation == confirm.Import:
		return notPermitted(
			"acred cannot ask you here, so nothing was imported; run acred import <file> in a terminal", nil)
	case setting != saveAllow:
		return notPermitted("acred cannot ask you to confirm here, so nothing changed; extension.save is confirm", nil)
	case len(change.Added) > 0 && change.Restored:
		return notPermitted(nothing+"put it back with acred tui in a terminal", nil)
	case len(change.Added) > 0 && change.Fixed:
		return notPermitted(nothing+"a passkey or command stays, so add the site with acred tui in a terminal", nil)
	case len(change.Added) > 0:
		return notPermitted(nothing+"type every secret again, or add the site with acred in a terminal", nil)
	}
	return notPermitted(nothing+"let agents do more with acred account edit in a terminal", nil)
}

// approve asks the person about one change from the extension.
func (d Dependencies) approve(ctx context.Context, change confirm.Change) error {
	unavailable := cannotAsk(change)
	if d.Confirmer == nil {
		return unavailable
	}
	if _, err := change.Text(); err != nil {
		instead := "use a shorter name or fewer sites"
		if change.Operation == confirm.Edit {
			instead = "change less at once"
		}
		// Nothing of a password put back can be left out.
		if change.Restored {
			return notPermitted(err.Error()+"; put it back with acred tui in a terminal", nil)
		}
		return notPermitted(err.Error()+"; "+instead+", or use acred at the terminal", nil)
	}
	switch err := d.ask(ctx, change, confirmTimeout); {
	case errors.Is(err, confirm.ErrUnavailable):
		return unavailable
	case errors.Is(err, errDeclined), errors.Is(err, errUnanswered):
		// With the answer, which the record of an import goes by.
		return &acrederr.Error{
			Code: acrederr.NotPermitted, Message: "the change was not confirmed; nothing was changed", Err: err,
		}
	case errors.Is(err, extension.ErrQuestionOpen):
		return notPermitted("another question is waiting to be confirmed; answer it, then ask again", nil)
	case err != nil:
		return notPermitted("acred cannot ask for a confirmation: "+err.Error(), nil)
	}
	// The setting may have been changed while the person was asked.
	file := loadConfig()
	if file.problem != nil {
		return &usageError{msg: file.problem.message}
	}
	if setting, _ := saveSetting(file); setting == saveDeny {
		return deniedBySetting()
	}
	return nil
}

// approveOwnFill asks the person before a fill that they started in the
// browser, under extension.fill confirm.
// because names the setting that has them asked.
func (d Dependencies) approveOwnFill(ctx context.Context, change confirm.Change, because string) error {
	_, err := change.Text()
	shown := err == nil
	if shown {
		err = d.ask(ctx, change, confirmTimeout)
	}
	if err == nil {
		return nil
	}
	var why string
	switch {
	case !shown:
		why = "the question cannot be shown: " + err.Error() + "; use a shorter name, or acred at the terminal"
	case errors.Is(err, confirm.ErrUnavailable):
		why = "acred has no way to ask you here"
	case errors.Is(err, errDeclined), errors.Is(err, errUnanswered):
		why = "the fill was not approved"
	case errors.Is(err, extension.ErrQuestionOpen):
		why = "another question is waiting for your answer"
	default:
		why = "acred cannot ask you: " + err.Error()
	}
	// The popup starts it with a capital, so the setting's name comes last.
	return notPermitted(why+", so nothing was filled; "+because,
		map[string]any{"alias": change.Alias})
}

// approveFill asks the person before an agent uses an account set to confirm.
// signsPasskey says that it is to sign in with the account's passkey.
func (d Dependencies) approveFill(ctx context.Context, change confirm.Change, signsPasskey bool) error {
	_, err := change.Text()
	if err == nil {
		err = d.ask(ctx, change, agentAskTimeout)
	}
	if err == nil {
		return nil
	}
	var why string
	switch {
	case errors.Is(err, confirm.ErrUnavailable):
		why = "acred has no way to ask the person here; the person can sign in from the popup or the terminal UI"
		// Under extension.fill confirm the popup asks, so where there is no dialog
		// it refuses too. Over SSH it may still ask, on the screen.
		if asks, _ := fillSetting(loadConfig()); asks == fillConfirm && !overSSH() {
			why = "acred has no way to ask the person here; the person can sign in from the terminal UI"
		}
		// Neither of those adds a passkey, or signs in with one.
		switch {
		case change.Operation == confirm.AddPasskey:
			why = "acred has no way to ask the person here, so no agent can add a passkey to it here"
		case signsPasskey:
			why = "acred has no way to ask the person here, so no agent can sign in with its passkey here"
		}
	case errors.Is(err, errDeclined), errors.Is(err, errUnanswered):
		why = err.Error()
	case errors.Is(err, extension.ErrQuestionOpen):
		why = "another question is waiting for the person; try again once it is answered"
	default:
		why = "acred cannot ask the person: " + err.Error()
	}
	return notPermitted(fmt.Sprintf("account %q is set to confirm for agents, and %s; nothing was filled", change.Alias, why),
		map[string]any{"alias": change.Alias})
}

// approveMore asks before a change that lets more happen, which is agents doing
// more with an account, or saving a command or a token: outside the terminal
// where acred can, and else with a yes at the terminal.
func (d Dependencies) approveMore(cmd *urfave.Command) func(context.Context, confirm.Change) error {
	return d.approveMoreOr(func(ctx context.Context, question string, refused func(string) error) (bool, error) {
		if cmd.Bool("json") || !d.Prompter.Terminal() {
			err := refused("here it is a yes at a terminal")
			if coded, ok := errors.AsType[*acrederr.Error](err); ok && cmd.Bool("json") {
				coded.Details["advice"] = "run it without --json"
			}
			return false, err
		}
		defer d.Prompter.Close()
		yes, err := askYesNo(ctx, d.Prompter, question+" [y/N] ")
		if err != nil {
			return false, err
		}
		// Output needs the terminal restored.
		return yes, d.Prompter.Close()
	})
}

// approveMoreOr is approveMore of a client that takes the yes at the terminal
// with yes, where it comes to that.
func (d Dependencies) approveMoreOr(
	yes func(ctx context.Context, question string, refused func(string) error) (bool, error),
) func(context.Context, confirm.Change) error {
	return func(ctx context.Context, change confirm.Change) error {
		what := "letting agents do more"
		switch change.Operation {
		case confirm.Save:
			what = "saving an account with a command"
		case confirm.SaveToken:
			what = "saving a token"
		}
		refused := func(why string) error {
			return notPermitted(what+" takes your approval, and "+why+"; nothing was changed",
				map[string]any{"alias": change.Alias})
		}
		text, err := change.Text()
		if err != nil {
			shorter := "use a shorter name or fewer sites"
			if len(change.Tokens) > 0 {
				shorter = "use a shorter name, fewer sites, or fewer tokens"
			}
			return refused("it cannot be shown: " + err.Error() + "; " + shorter)
		}
		err = d.ask(ctx, change, confirmTimeout)
		if !errors.Is(err, confirm.ErrUnavailable) {
			if err != nil {
				return refused(err.Error())
			}
			return nil
		}
		// A caller can keep acred from asking, by the variables that say SSH or by
		// cutting it off from the dialog, and then answer at the terminal itself.
		if d.atScreen() {
			why := "the dialog cannot be shown to this session, which is logged in at this computer's screen"
			if errors.Is(err, errOverSSH) {
				why = "SSH_CONNECTION or SSH_TTY is set in a session logged in at this computer's screen; " +
					"unset them, or run acred from a session of the SSH connection"
			}
			return refused(why)
		}
		approved, err := yes(ctx, strings.ToUpper(text[:1])+text[1:]+"?", refused)
		if err != nil {
			return err
		}
		if !approved {
			return refused(errDeclined.Error())
		}
		return nil
	}
}

// decodeArgs reads exactly the arguments an operation takes: anything else, such
// as a command, or a key given twice, is refused and not ignored. The refusal
// repeats no part of them.
func decodeArgs(args json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(args))
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil {
		_, err = d.Token()
	}
	// The end is the only thing that may follow the arguments.
	if err != io.EOF || !uniqueKeys(args) {
		return &usageError{msg: "the extension saves alias, origins, username, password, totp, fields, " +
			"secret_fields, agents, match, opens, replaces, keep, anyway, generate_password, and tab, " +
			"views and removes by alias, changes a password by alias, saved_at, and tab, " +
			"shows and copies by alias, field, saved_at, and replaced_at, uses a previous password " +
			"again by alias, saved_at, and replaced_at, and imports data; it takes nothing else"}
	}
	return nil
}

// viewedAccount is what the host answers a view with: nothing of it is a stored
// secret.
type viewedAccount struct {
	Alias   string    `json:"alias"`
	Origins []string  `json:"origins"`
	SavedAt time.Time `json:"saved_at"`
	Agents  string    `json:"agents"`
	// Match is the choice of each site that is not website, by site.
	Match map[string]string `json:"match,omitempty"`
	// Opens is the page that is opened to sign in, and none where no site names
	// one host. Page is that page where a form shows it in the row of its site.
	Opens  string        `json:"opens,omitempty"`
	Page   string        `json:"page,omitempty"`
	Fields []viewedValue `json:"fields"`
	// Previous are when the previous passwords were replaced, newest first.
	Previous []time.Time `json:"previous,omitempty"`
	// May are those of show and copy that are possible for a secret, and Asks
	// says that the person is asked first.
	May  []string `json:"may"`
	Asks bool     `json:"asks,omitempty"`
}

type viewedValue struct {
	Name string `json:"name"`
	// Value is the username, or a further field that is not secret.
	Value   string `json:"value,omitempty"`
	Secret  bool   `json:"secret,omitempty"`
	Command bool   `json:"command,omitempty"`
}

// aliasArgs is the arguments of a view and of a removal.
type aliasArgs struct {
	Alias string `json:"alias"`
}

func viewForExtension(ctx context.Context, ops operations, args json.RawMessage) (any, error) {
	var in aliasArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	detail, err := ops.view(ctx, in.Alias)
	if err != nil {
		return nil, err
	}
	viewed := viewedAccount{
		Alias: detail.Alias, Origins: detail.Origins, SavedAt: detail.SavedAt, Agents: detail.Agents,
		Match: detail.Match, Fields: make([]viewedValue, len(detail.Values)), May: []string{},
		Previous: detail.Previous, Opens: detail.OpenURL(), Page: detail.FormPage(),
	}
	if ops.withheld() == nil {
		viewed.May = append(viewed.May, confirm.Show)
		if ops.deps.copies != nil {
			viewed.May = append(viewed.May, confirm.Copy)
		}
		viewed.Asks = ops.grant.secrets == revealConfirm
	}
	for i, v := range detail.Values {
		viewed.Fields[i] = viewedValue{v.Name, v.Value, v.Secret, v.Command}
	}
	return viewed, nil
}

// savedAs is the account that an edit saves over: the one that was viewed.
type savedAs struct {
	Alias   string    `json:"alias"`
	SavedAt time.Time `json:"saved_at"`
}

// saveFromExtension creates an account, or with replaces edits the one that was
// viewed.
func saveFromExtension(
	ctx context.Context, ops recorded, args json.RawMessage,
	connect func(context.Context) (*extension.Client, error),
) (any, error) {
	var in struct {
		Alias    string   `json:"alias"`
		Origins  []string `json:"origins"`
		Username string   `json:"username"`
		Password string   `json:"password"`
		TOTP     string   `json:"totp"`

		Fields       map[string]string `json:"fields"`
		SecretFields map[string]string `json:"secret_fields"`
		Agents       string            `json:"agents"`
		Match        map[string]string `json:"match"`
		// Replaces and Keep are an edit's: see vault.Edit.
		Replaces *savedAs `json:"replaces"`
		Keep     []string `json:"keep"`
		// Anyway saves a second account for a username of the same website.
		Anyway bool `json:"anyway"`
		// Opens is the page to open that the form had in the row of its site.
		Opens string `json:"opens"`
		// GeneratePassword has acred make the password of a new account, and fill
		// it into the form of Tab that sets one, if there is one.
		GeneratePassword bool   `json:"generate_password"`
		Tab              string `json:"tab"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	var old vault.AccountSummary
	var from savedAs
	if in.Replaces != nil {
		from = *in.Replaces
		accounts, err := ops.deps.accounts()
		if err != nil {
			return nil, err
		}
		old, err = accounts.Lookup(ctx, from.Alias)
		if acrederr.IsCode(err, acrederr.UnknownAccount) {
			return nil, vault.ErrChanged
		}
		if err != nil {
			return nil, err
		}
	} else if len(in.Keep) > 0 {
		return nil, &usageError{msg: "a new account has nothing to keep"}
	}
	switch {
	case in.GeneratePassword && in.Replaces != nil:
		return nil, &usageError{msg: "a password is generated for a new account"}
	case in.GeneratePassword && in.Password != "":
		return nil, &usageError{msg: "a password is typed or generated, not both"}
	case in.Tab != "" && !in.GeneratePassword:
		return nil, &usageError{msg: "only a save with a generated password fills a tab"}
	}
	if err := checkSites(in.Alias, in.Origins, old); err != nil {
		return nil, err
	}
	account := vault.Account{
		Alias: in.Alias, Origins: in.Origins, Username: in.Username, Password: in.Password,
		Agents: in.Agents, Match: in.Match, CreatedVia: vault.CreatedViaExtension,
	}
	if in.Replaces != nil {
		account.CreatedVia = editedVia(old)
	}
	if err := addFields(&account, in.Fields, in.SecretFields); err != nil {
		return nil, &usageError{msg: err.Error()}
	}
	var err error
	if in.Opens != "" {
		if account.Page, err = vault.PageURL(in.Opens); err != nil {
			return nil, &usageError{msg: err.Error()}
		}
		if !vault.OnSites(account.Origins, account.Page) {
			return nil, &usageError{msg: "the page to open is not on a site of the account"}
		}
	}
	if in.Replaces != nil {
		account.Page = old.EditedPage(account.Origins, account.Page)
	}
	if account.TOTP, err = parseSeed(in.TOTP); err != nil {
		return nil, err
	}
	if in.Replaces == nil && !in.Anyway {
		if err := ops.secondCopy(ctx, account); err != nil {
			return nil, err
		}
	}
	// write saves the account as o, with a password of that length made for it
	// where one is to be generated.
	write := func(ctx context.Context, o operations, length int) (accountView, error) {
		if in.GeneratePassword {
			var err error
			if account.Password, err = vault.GeneratePassword(length); err != nil {
				return accountView{}, err
			}
		}
		saved, err := recorded{o}.edit(ctx, from.Alias, from.SavedAt, vault.Edit{Account: account, Keep: in.Keep})
		// Its own words are about a rename.
		if in.Replaces == nil && errors.Is(err, vault.ErrNameTaken) {
			return saved, errNameTaken
		}
		return saved, err
	}
	if in.Tab != "" {
		// The sites as they will be stored, and a name that is free, before the
		// page is read or anything is asked.
		normalized, err := vault.Edit{Account: account}.Normalized()
		if err != nil {
			return nil, err
		}
		account = normalized.Account
		accounts, err := ops.deps.accounts()
		if err != nil {
			return nil, err
		}
		if err := accounts.Free(ctx, account.Alias); errors.Is(err, vault.ErrNameTaken) {
			return nil, errNameTaken
		} else if err != nil {
			return nil, err
		}
		unsaved, err := vault.Unsaved(account.Alias, account.Origins, account.Match, newAccountFields(account.Username))
		if err != nil {
			return nil, err
		}
		return passwordFill{ops, connect, in.Tab, false}.saveAndFill(ctx, unsaved, write)
	}
	saved, err := write(ctx, ops.operations, vault.GeneratedLength)
	if err != nil {
		return nil, err
	}
	return savedAccount{Alias: saved.Alias, Origins: saved.Origins}, nil
}

// errNameTaken is a save of a new account under a name that another has.
var errNameTaken = errors.New("another account has this name; nothing was saved")

// secondCopy refuses a new account whose username an account of the same website
// has already, and says which, so that the person can replace that one instead.
func (o operations) secondCopy(ctx context.Context, account vault.Account) error {
	accounts, err := o.deps.accounts()
	if err != nil {
		return err
	}
	if old, err := accounts.Current(ctx, account.Alias); err != nil || old != nil {
		return err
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
	return &acrederr.Error{
		Code:    acrederr.DuplicateAccount,
		Message: "this website already has an account with this username: " + shown(same.Alias),
		Details: map[string]any{"alias": same.Alias, "origins": same.Origins},
	}
}

// checkSites refuses a name or sites that may not be saved, in the words of the
// popup, which shows the refusal. It repeats no name, and no more of a site than
// its origin. The name and sites that old has already are not checked: they stay
// as they are.
func checkSites(name string, sites []string, old vault.AccountSummary) error {
	if name != old.Alias && vault.ValidateNewAlias(name) != nil {
		return &usageError{msg: vault.NameRule}
	}
	if len(sites) == 0 {
		return &usageError{msg: "an account needs at least one site"}
	}
	for i, site := range sites {
		if slices.Contains(old.Origins, site) {
			continue
		}
		rules, _, err := parseAccountOrigins([]string{site}, false)
		if err != nil {
			if site, err := origin.ParseAccountOrigin(site, true); err == nil {
				return &usageError{msg: httpSite(i+1, site, len(sites) == 1)}
			}
			return &usageError{msg: fmt.Sprintf("site %d: want https://host; "+
				"for http, run acred account add --allow-http in a terminal", i+1)}
		}
		if rules[0].ValidateNew() != nil {
			return &usageError{msg: fmt.Sprintf("site %d: %s", i+1, errSiteSuffix)}
		}
	}
	return nil
}

// messageRoom is about what the two lines that the popup keeps for a message
// hold.
const messageRoom = 90

// httpSite refuses site n, which is http on another computer. The popup cannot
// add it, and account add does only with an option that it asks for when
// refusing. So the refusal gives the command with it, and with the site where
// that is the only one, since an account of the others too takes more, and
// where it fits.
func httpSite(n int, site origin.Rule, only bool) string {
	const command = "acred account add --allow-http"
	message := fmt.Sprintf("site %d is http; run %s --site %s", n, command, vault.ShellQuote(site.String()))
	if only && len(message) <= messageRoom {
		return message
	}
	return fmt.Sprintf("site %d is http; run %s in a terminal", n, command)
}

// useFromExtension makes a previous password of the account that was viewed its
// password again.
func useFromExtension(ctx context.Context, ops recorded, args json.RawMessage) (any, error) {
	var in struct {
		Alias      string    `json:"alias"`
		SavedAt    time.Time `json:"saved_at"`
		ReplacedAt time.Time `json:"replaced_at"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if in.SavedAt.IsZero() || in.ReplacedAt.IsZero() {
		return nil, &usageError{msg: "a previous password is used again by the saved_at and replaced_at that were viewed"}
	}
	saved, err := ops.useAgain(ctx, in.Alias, in.SavedAt, in.ReplacedAt)
	if err != nil {
		return nil, err
	}
	return savedAccount{Alias: saved.Alias, Origins: saved.Origins}, nil
}

func removeFromExtension(ctx context.Context, ops recorded, args json.RawMessage) (any, error) {
	var in aliasArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if err := ops.remove(ctx, in.Alias); err != nil {
		return nil, err
	}
	return map[string]string{"removed": in.Alias}, nil
}
