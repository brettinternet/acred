---
id: ACRED-46
title: Add, replace, and delete accounts in the terminal UI
status: todo
type: feature
priority: medium
labels: [cli, security]
parent: ACRED-42
blocked_by: [ACRED-44]
refs: [docs/tui.md]
files:
  - internal/tui/
  - internal/cli/tui.go
  - internal/cli/account.go
  - internal/cli/site.go
created: 2026-12-31T16:47:20Z
updated: 2026-12-31T16:47:20Z
---

Add, replace, and delete accounts in the terminal UI.

### Intent
`acred account add` asks one question after another, and a mistake noticed late means starting again. A form shows everything at once. Design: `docs/tui.md`, section Changing accounts. The parent item holds the shared decisions and where the sibling projects are.

### Found so far
- The rules exist in `internal/cli`, and the form must use them and not repeat them: `siteOrigin` and its refusals and `suggestedAlias` (`site.go`), `parseSeed`, `aliasRules`, and the numbering in `askAlias` (`account.go`), and `vault.CheckFieldNames`, `vault.CheckFields`, `vault.ValidateNewAlias`, and `vault.GeneratePassword`. `internal/tui` cannot import `internal/cli`, so they reach it through the adapter's interface. Split the choice of a free alias out of `askAlias`.
- `errSiteHTTP` is the refusal that makes "allow http" appear. `errSiteHTTP` and `errSiteSeveral` name a flag of the command line; the form needs words of its own for these two.
- `accounts.CheckKey()` runs before the form opens, as in `addAccount`, so that nobody types into a form that cannot be saved.
- Saving goes through `operations.save` with `CreatedVia: vault.CreatedViaCLI`, which is what permits commands.
- The refusal of a change to an account that changed meanwhile exists: with `grant.approve` set, `save` and `remove` ask, and then `unchanged` compares under the save lock. The TUI's grant is `terminalGrant` with an `approve` that waits for the answer in the interface:

```go
// question is sent to the program, which shows it and answers once.
type question struct {
	change confirm.Change
	answer chan<- bool // buffered
}

approve := func(ctx context.Context, change confirm.Change) error {
	answer := make(chan bool, 1)
	send(question{change, answer}) // tea.Program.Send
	select {
	case yes := <-answer:
		if yes {
			return nil
		}
		return errDeclined // the form stays, with what was typed
	case <-ctx.Done():
		return ctx.Err()
	}
}
```

  A save that replaces nothing (`change.Replaces` is false) needs no question. `change` holds the canonical origins, which are what to show. Do not use `change.Text()`: its limits are those of the macOS dialog.
- One gap: `approve` sees the account as it is when the save is sent, not as it was when the replace form opened. Compare the summary the form opened with, and refuse if it differs.
- An account this build cannot read fails the whole listing (`Service.List`), so it cannot be selected here. `acred account rm` stays the way to delete it.

### Borrow
- `lineInput`, which the first item copied from backlog, for every field. Give it a masked view: eight bullets when it holds anything, whatever the length, with the cursor after them.
- The list of fields with one cursor over them: `captureState` and `captureField` in backlog `internal/tui/create.go` 18-49. Take the shape, not the file, which is mostly about sources.
- Pasting: noon `internal/tui/tui.go` 259-264 keeps the first line of a `tea.PasteMsg`. An `otpauth://` URI and a password are pasted, so refuse a paste of several lines with a message instead of cutting it without saying so.
- The question names what will change and the change is checked again when it is applied: worklease `internal/claimsui/claims_view.go` 100-126, as an idea.

### Requirements
- As `docs/tui.md` says.
- While a form is open, letters are text. Only `ctrl+c` quits, and it asks first if anything was typed, as `esc` does.
- Named fields can be added, removed, and marked secret. Their values are masked when secret.
- After a save or a removal the store is read again, and a new account is selected.
- The form drops its values when it is saved or discarded, and keeps them when the save fails.
- No refusal, message, or view holds a secret, or repeats a site, alias, or name that was refused.

### Tests
- After typing and pasting a password, a TOTP secret, and a secret named field, no view holds any of them or shows their length, through a failed save and a successful one.
- A replacement and a removal are refused when the account was replaced after it was shown.
- Replacing an account and leaving TOTP empty removes its TOTP, and the form says so before.

### Out of scope
Changing one value and keeping the others, revealing what was typed, several accounts at once, importing.

## Acceptance criteria

- [ ] An account with typed values, a generated password, commands, and named fields can be saved, and is the same as one saved by acred account add
- [ ] A refused site, alias, name, or value is explained at its field without being repeated, and the rest of what was typed is kept
- [ ] Replacing prefills only what is not secret, and says before saving what will be removed
- [ ] A replacement or removal is refused if the account is no longer the one that was shown
- [ ] No view holds a typed secret or shows its length, whether it was typed or pasted and whether the save succeeds or fails

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
