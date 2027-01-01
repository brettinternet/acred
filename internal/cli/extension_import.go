package cli

// The extension's adapter over import. The file is read, compared, and written as
// import.go does, for a client that only adds.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/importer"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	// An answer names at most maxNamed of what was not imported, each with at most
	// maxWhy characters of why: with names and reasons as long as they get, far
	// under what the browser takes of one message.
	maxNamed = 100
	maxWhy   = 300
)

// notImported is a login or other entry of the file, of which not all was taken.
type notImported struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// importResult is what the host answers an import with. Nothing of it depends on
// a secret of an account that is here.
type importResult struct {
	Added   int `json:"added"`
	Here    int `json:"here"`
	Skipped int `json:"skipped"`
	// Left are the skipped logins, the added ones that lack something of theirs,
	// and what is no login; More counts those it does not name.
	Left    []notImported `json:"left,omitempty"`
	More    int           `json:"more,omitempty"`
	Columns string        `json:"columns,omitempty"` // those that are not read
}

func (r *importResult) name(name, why string) {
	if len(r.Left) < maxNamed {
		r.Left = append(r.Left, notImported{name, cutTo(why, maxWhy)})
	} else {
		r.More++
	}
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

	result := importResult{Columns: plan.columnsNotRead()}
	var chosen []vault.Imported
	for i, first := range plan.rows {
		// Either look may skip a login, and neither writes it then.
		row, second := first, now.rows[i]
		if row.skip == "" {
			row = second
		}
		// What of it is not taken, which for one that is here was not looked into.
		var why []string
		switch {
		case row.skip != "":
			result.Skipped++
			why = []string{row.skip}
		case first.isHere() || second.isHere():
			result.Here++
			continue
		default:
			// Of those the person was asked about, and no more.
			in := second.Imported
			in.Account.CreatedVia = vault.CreatedViaExtension
			chosen = append(chosen, in)
		}
		if len(row.left) > 0 {
			why = append(why, "left out: "+strings.Join(row.left, ", "))
		}
		if len(why) == 0 {
			continue
		}
		var site string
		if len(row.sites) > 0 {
			site = row.sites[0]
		}
		result.name(cmp.Or(row.name, site, row.username, "a login"), outsideCommand(strings.Join(why, "; ")))
	}
	for _, other := range plan.other {
		result.name(cmp.Or(cut(other.Title), "an entry"), notLogin(other))
	}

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
