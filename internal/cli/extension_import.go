package cli

// The extension's adapter over import. The file is read, compared, and written as
// import.go does, for a client that only adds.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/importer"
	"github.com/brettinternet/acred/internal/vault"
)

// maxAnswer is how large the answer to an import gets, as JSON: half of what the
// browser takes of one message.
const maxAnswer = 512 << 10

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

// name names what it can of left, in that order, within maxAnswer, and counts
// the rest. None is cut.
func (r *importResult) name(left []notImported) error {
	base, err := json.Marshal(r)
	if err != nil {
		return err
	}
	// With room for what is not in it yet: the counts and what goes around it.
	size := len(base) + 1024
	for _, one := range left {
		data, err := json.Marshal(one)
		if err != nil {
			return err
		}
		if size+len(data)+1 > maxAnswer {
			r.More++
			continue
		}
		size += len(data) + 1
		r.Left = append(r.Left, one)
	}
	return nil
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
	// Of what is not imported, the logins that are skipped are named first, then
	// what the added ones lack, then what is no login.
	var skipped, lacking []notImported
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
		one := notImported{cmp.Or(row.name, site, row.username, "a login"), outsideCommand(strings.Join(why, "; "))}
		if row.skip != "" {
			skipped = append(skipped, one)
		} else {
			lacking = append(lacking, one)
		}
	}
	others := make([]notImported, len(plan.other))
	for i, other := range plan.other {
		others[i] = notImported{cmp.Or(cut(other.Title), "an entry"), notLogin(other)}
	}
	if err := result.name(slices.Concat(skipped, lacking, others)); err != nil {
		return nil, err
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
