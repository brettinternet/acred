package cli

// The extension's adapter over import. The file is read, compared, and written as
// import.go does, for a client that only adds.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/importer"
	"github.com/brettinternet/acred/internal/vault"
)

// maxSkips is how many skipped logins an answer names: with names and reasons as
// long as they get, far under what the browser takes of one message.
const maxSkips = 100

type skippedLogin struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// importResult is what the host answers an import with. Nothing of it depends on
// a secret of an account that is here.
type importResult struct {
	Added   int            `json:"added"`
	Here    int            `json:"here"`
	Skipped int            `json:"skipped"`
	Skips   []skippedLogin `json:"skips,omitempty"`
	More    int            `json:"more,omitempty"` // skipped, and not in Skips
}

// importFromExtension adds the new logins of the file that the extension sends,
// after one approval. No refusal repeats a value of the file.
func importFromExtension(ctx context.Context, ops operations, args json.RawMessage) (_ any, err error) {
	var in struct {
		Data []byte `json:"data"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	// One entry for the import, unless it was declined or asked for nothing.
	written := 0
	defer func() {
		if written > 0 || err != nil && !errors.Is(err, errDeclined) {
			ops.recordBulk(ctx, "import", written, err)
		}
	}()
	accounts, err := ops.deps.accounts()
	if err != nil {
		return nil, err
	}
	// Before anything is asked for an import that would fail.
	if err := accounts.CheckKey(); err != nil {
		return nil, err
	}
	file, err := importer.Parse(in.Data)
	if err == nil {
		file, err = someLogins(file)
	}
	if err != nil {
		return nil, err
	}
	compare := func() (importPlan, error) {
		plan, err := ops.compareImport(ctx, file, importAgents, false)
		if err != nil {
			return plan, vault.Explain(noImport, err)
		}
		return plan, nil
	}
	plan, err := compare()
	if err != nil {
		return nil, err
	}
	asked := 0
	for _, row := range plan.rows {
		if row.takeable() {
			asked++
		}
	}
	// Nil under extension.save allow.
	if asked > 0 && ops.grant.approve != nil {
		if err := ops.grant.approve(ctx, confirm.Change{Operation: confirm.Import, Accounts: asked}); err != nil {
			return nil, err
		}
	}
	// The store as it is after the answer: what came meanwhile is left alone.
	now, err := compare()
	if err != nil {
		return nil, err
	}

	var result importResult
	var chosen []vault.Imported
	for i, row := range plan.rows {
		switch {
		case row.skip != "":
			result.Skipped++
			if len(result.Skips) < maxSkips {
				var site string
				if len(row.sites) > 0 {
					site = row.sites[0]
				}
				result.Skips = append(result.Skips, skippedLogin{
					cmp.Or(row.name, site, row.username, "a login"), outsideCommand(row.skip),
				})
			}
		case row.isHere() || now.rows[i].isHere():
			result.Here++
		default:
			// Of those the person was asked about, and no more.
			in := now.rows[i].Imported
			in.Account.CreatedVia = vault.CreatedViaExtension
			chosen = append(chosen, in)
		}
	}
	result.More = result.Skipped - len(result.Skips)

	added, _, failed := ops.importLogins(ctx, chosen, false)
	result.Added, written = added, added
	// The account that the import stopped at is in use all the same.
	if errors.Is(failed, vault.ErrSaved) {
		written++
	}
	if failed != nil {
		return nil, followed(importStopped(failed), "added "+accountCount(added)+" before it")
	}
	return result, nil
}
