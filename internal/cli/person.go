package cli

import (
	"context"
	"errors"
	"slices"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// The extension's grant: a person at the browser lists and fills.
var extensionGrant = grant{list: true, fill: true}

// listedAccount is what the extension shows of an account. Nothing else of it is
// sent to the browser.
type listedAccount struct {
	Alias   string   `json:"alias"`
	Origins []string `json:"origins"`
	TOTP    bool     `json:"totp"`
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
	ops := operations{d, extensionGrant}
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
			listed[i] = listedAccount{v.Alias, v.Origins, slices.Contains(v.Fields, vault.FieldTOTP)}
		}
		return map[string][]listedAccount{"accounts": listed}, nil
	case "fill":
		return ops.fill(ctx, func(ctx context.Context) (Browser, error) { return opened(connect(ctx)) },
			fill.Options{Alias: request.Alias, TargetID: request.Tab})
	case "save":
		_, err := ops.save(ctx, vault.Account{}, false)
		return nil, err
	case "remove":
		return nil, ops.remove(ctx, request.Alias)
	}
	return nil, errors.New("the extension asked for an operation acred does not have")
}
