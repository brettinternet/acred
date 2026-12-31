package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// The values of extension.save.
const (
	saveConfirm = "confirm"
	saveAllow   = "allow"
	saveDeny    = "deny"
)

// confirmTimeout is how long the person has to answer.
const confirmTimeout = 2 * time.Minute

// saveSetting is what a save or removal from the extension takes.
func saveSetting(file configFile) (value, selectedBy string) {
	if value, set := file.values[saveKey]; set {
		return value, "file"
	}
	return saveConfirm, "default"
}

// listedAccount is what the extension shows of an account. Nothing else of it is
// sent to the browser.
type listedAccount struct {
	Alias    string   `json:"alias"`
	Username string   `json:"username,omitempty"`
	Origins  []string `json:"origins"`
	TOTP     bool     `json:"totp"`
}

// savedAccount is what the host answers a save with.
type savedAccount struct {
	Alias   string   `json:"alias"`
	Origins []string `json:"origins"`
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
	ops := operations{d, d.extensionGrant(setting)}
	switch request.Op {
	case "list":
		// No page means no accounts, never all of them.
		if request.URL == "" {
			return nil, &usageError{msg: "list names no page"}
		}
		views, err := ops.list(ctx, request.URL)
		if err != nil {
			return nil, err
		}
		listed := make([]listedAccount, len(views))
		for i, v := range views {
			listed[i] = listedAccount{v.Alias, v.username, v.Origins, slices.Contains(v.Fields, vault.FieldTOTP)}
		}
		return map[string][]listedAccount{"accounts": listed}, nil
	case "fill":
		open := func(ctx context.Context) (Browser, error) { return opened(connect(ctx)) }
		opts := fill.Options{Alias: request.Alias, TargetID: request.Tab}
		return ops.fill(ctx, open, opts)
	case confirm.Save, confirm.Remove:
		if setting == saveDeny {
			return nil, deniedBySetting()
		}
		if request.Op == confirm.Remove {
			return removeFromExtension(ctx, ops, request.Args)
		}
		return saveFromExtension(ctx, ops, request.Args)
	}
	return nil, errors.New("the extension asked for an operation acred does not have")
}

// extensionGrant is that of a person at the browser, who lists and fills, and
// saves and removes as extension.save says.
func (d Dependencies) extensionGrant(setting string) grant {
	g := grant{list: true, fill: true, person: true}
	if setting == saveDeny {
		return g
	}
	g.remove, g.save = true, savePolicy{unrestricted: true}
	if setting != saveAllow {
		g.approve = d.approve
	}
	return g
}

func deniedBySetting() error {
	return notPermitted("extension.save in the configuration file is deny, so the extension saves and removes nothing", nil)
}

// approve asks the person about one change, one at a time among all the hosts of
// this user, and returns nil only if they approved it in time.
func (d Dependencies) approve(ctx context.Context, change confirm.Change) error {
	unavailable := notPermitted("acred has no way to ask you for a confirmation here, so nothing was changed; "+
		"extension.save in the configuration file is confirm", nil)
	if d.Confirmer == nil {
		return unavailable
	}
	if _, err := change.Text(); err != nil {
		return notPermitted(err.Error()+"; use a shorter name or fewer sites, or acred at the terminal", nil)
	}
	release, err := extension.HoldQuestion()
	if errors.Is(err, extension.ErrQuestionOpen) {
		return notPermitted("another change is waiting to be confirmed; answer it, then ask again", nil)
	}
	if err != nil {
		return notPermitted("acred cannot ask for a confirmation: "+err.Error(), nil)
	}
	defer release()
	asking, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	switch err := d.Confirmer.Confirm(asking, change); {
	case errors.Is(err, confirm.ErrUnavailable):
		return unavailable
	// An approval that comes after the time, or after the browser is gone, is none.
	case err != nil || asking.Err() != nil:
		return notPermitted("the change was not confirmed; nothing was changed", nil)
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
			"and secret_fields, and removes by alias; it takes nothing else"}
	}
	return nil
}

func saveFromExtension(ctx context.Context, ops operations, args json.RawMessage) (any, error) {
	var in struct {
		Alias    string   `json:"alias"`
		Origins  []string `json:"origins"`
		Username string   `json:"username"`
		Password string   `json:"password"`
		TOTP     string   `json:"totp"`

		Fields       map[string]string `json:"fields"`
		SecretFields map[string]string `json:"secret_fields"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if err := checkSites(in.Alias, in.Origins); err != nil {
		return nil, err
	}
	account := vault.Account{
		Alias: in.Alias, Origins: in.Origins, Username: in.Username, Password: in.Password,
		CreatedVia: vault.CreatedViaExtension,
	}
	if err := addFields(&account, in.Fields, in.SecretFields); err != nil {
		return nil, &usageError{msg: err.Error()}
	}
	var err error
	if account.TOTP, err = parseSeed(in.TOTP); err != nil {
		return nil, err
	}
	saved, err := ops.save(ctx, account, false)
	if err != nil {
		return nil, err
	}
	return savedAccount{saved.Alias, saved.Origins}, nil
}

// checkSites refuses a name or sites that may not be saved, in the words of the
// popup, which shows the refusal. It repeats neither.
func checkSites(name string, sites []string) error {
	if vault.ValidateNewAlias(name) != nil {
		return &usageError{msg: aliasRules}
	}
	if len(sites) == 0 {
		return &usageError{msg: "an account needs at least one site"}
	}
	rules, bad, err := parseAccountOrigins(sites, false)
	if err != nil {
		return &usageError{msg: fmt.Sprintf("site %d: want scheme://host[:port] with no path, query, or user info; "+
			"http on a host that is not this machine is added with acred account add --allow-http", bad+1)}
	}
	for i, r := range rules {
		if r.ValidateNew() != nil {
			return &usageError{msg: fmt.Sprintf("site %d: %s", i+1, errSiteSuffix)}
		}
	}
	return nil
}

func removeFromExtension(ctx context.Context, ops operations, args json.RawMessage) (any, error) {
	var in struct {
		Alias string `json:"alias"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if err := ops.remove(ctx, in.Alias); err != nil {
		return nil, err
	}
	return map[string]string{"removed": in.Alias}, nil
}
