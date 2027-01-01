---
id: ACRED-46
title: Add, edit, and remove accounts in the terminal UI
status: in-progress
type: feature
priority: high
labels: [cli, security]
parent: ACRED-42
blocked_by: [ACRED-45, ACRED-54, ACRED-56, ACRED-62]
refs: [docs/tui.md]
files:
  - internal/tui/
  - internal/cli/tui.go
  - internal/cli/account.go
  - internal/cli/site.go
  - internal/cli/operations.go
  - internal/vault/
created: 2026-12-31T16:47:20Z
updated: 2027-01-01T05:20:59Z
---

Add, edit, and remove accounts in the terminal UI.

### Intent
`acred account add` asks one question after another, and a mistake noticed late means starting again. To change a password it asks for everything else again too. A form shows everything at once, and an edit keeps what is not touched. Design: `docs/tui.md`, section Changing accounts. The parent item holds the shared decisions and where the sibling projects are.

### Found so far
- The rules exist in `internal/cli`, and the form must use them and not repeat them: `siteOrigin` and its refusals and `suggestedAlias` (`site.go`), `parseSeed`, `aliasRules`, and the numbering in `askAlias` (`account.go`), and `vault.CheckFieldNames`, `vault.CheckFields`, `vault.ValidateNewAlias`, and `vault.GeneratePassword`. `internal/tui` cannot import `internal/cli`, so they reach it through the adapter's interface. Split the choice of a free alias out of `askAlias`.
- `errSiteHTTP` is the refusal that makes "allow http" appear. `errSiteHTTP` and `errSiteSeveral` name a flag of the command line; the form needs words of its own for these two.
- `accounts.CheckKey()` runs before the form opens, as in `addAccount`, so that nobody types into a form that cannot be saved.
- Saving goes through `operations.save` with `CreatedVia: vault.CreatedViaCLI`, which is what permits commands.

### Editing
The edit is a save of the whole account that names the version it replaces and the values to keep, as `docs/extension-accounts.md` has it under Messages. This item builds it in `operations` and `vault.Service`, with nothing in it of one client, and ACRED-49 uses it for the extension.

- The form opens on the answer of `view`, and never gets a stored secret. It sends every value it holds, `replaces`, which is the `saved_at` that `view` gave, and `keep`, the names of the values marked `saved`. What is neither given nor kept is removed.
- `Service.SaveIf` gives its check a summary only. An edit must read the whole stored account, merge, and write under one lock, or a save in between is lost.
- An account that was saved again since `view` is refused, whether that happened before the save was sent or while a question was open.
- A save without `replaces` refuses an alias that is taken. `acred account add` keeps replacing after its question.
- Here an edited account becomes `cli`, whatever it was. In the extension it does not.
- A new site with a kept value is refused by the operation unless the grant's `approve` accepts it. The TUI's `approve` asks in the status row and waits. With nothing kept, or no new site, it answers yes without asking, since the form has shown the change:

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

  `change` holds the canonical origins, which are what to show. Do not use `change.Text()`: its limits are those of the macOS dialog.
- An account this build cannot read fails the whole listing (`Service.List`), so it cannot be selected here. `acred account rm` stays the way to delete it.

### Borrow
- `lineInput`, which the first item copied from backlog, for every field. Give it a masked view: eight bullets when it holds anything, whatever the length, with the cursor after them. A saved secret has the same eight and an empty input behind them: the first key that changes text starts from empty, and moving the cursor does not. `lineInput` uses `ctrl+a`, `b`, `d`, `e`, `f`, `h`, `k`, `u`, and `w`, so `ctrl+o`, `r`, `s`, `t`, and `x` are free.
- The list of fields with one cursor over them: `captureState` and `captureField` in backlog `internal/tui/create.go` 18-49. Take the shape, not the file, which is mostly about sources.
- Pasting: noon `internal/tui/tui.go` 259-264 keeps the first line of a `tea.PasteMsg`. An `otpauth://` URI and a password are pasted, so refuse a paste of several lines with a message instead of cutting it without saying so.
- The question names what will change and the change is checked again when it is applied: worklease `internal/claimsui/claims_view.go` 100-126, as an idea.

### Requirements
- The form has the account's name, its setting for agents, and for each site whether it is only this host, the whole website, or the whole website for agents too. ACRED-54, ACRED-53, and ACRED-56 built what is under them. A changed name is a rename and then the save, under one approval or question.
- Changing only these keeps every secret. Letting agents do more is approved as ACRED-53 says.
- As `docs/tui.md` says. `e` works from the list and from the account.
- While a form is open, letters are text. Only `ctrl+c` quits, and it asks first if anything was changed, as `esc` does.
- A new named field starts as secret. Its value is masked while it is.
- After a save or a removal the store is read again, and a new account is selected.
- The form drops its values when it is saved or discarded, and keeps them when the save fails.
- No refusal or message holds a secret, or repeats a site, alias, or name that was refused. A view holds a typed secret only after `ctrl+o`, and never a saved one.

### Tests
- After typing and pasting a password, a TOTP secret, and a secret named field, no view holds any of them or shows their length, through a failed save and a successful one.
- Changing only the password keeps the TOTP secret, both kinds of named field, a command, and an `http` site.
- A secret that is cleared is removed, and is kept after `ctrl+r`.
- Adding a site with a kept secret asks, and changes nothing when declined. The operation refuses it for a grant without `approve`.
- An edit and a removal are refused when the account was saved again after it was shown.

### Out of scope
Renaming a field, editing secrets at the command line, several accounts at once, importing.

## Acceptance criteria

- [x] An account with typed values, a generated password, commands, and named fields can be saved, and is the same as one saved by acred account add
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/cli -run '^TestTUISavesAsAccountAddDoes$'
- [x] A refused site, alias, name, or value is explained at its field without being repeated, and the rest of what was typed is kept
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/cli ./internal/tui -run '^(TestTUISavesAsAccountAddDoes|TestFormDrawsNoSecret|TestEditStaysAskable|TestEditKeepsWhatASaveWouldRefuse)$'
- [x] Editing opens filled in, keeps every value that is not touched, including secrets and commands, and says of each value whether it stays, changes, or is removed
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/cli ./internal/tui -run '^(TestEditKeepsWhatItKeeps|TestEditKeepsWhatASaveWouldRefuse|TestFormClearsAndRestores|TestTUISavesAsAccountAddDoes)$'
- [x] An edit or removal is refused if the account is no longer the one that was shown, and adding under an alias that is taken is refused
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/cli -run '^TestEditAsksAndRefuses$'
- [x] No view holds a typed secret or shows its length unless ctrl+o was pressed, whether it was typed or pasted and whether the save succeeds or fails, and none holds a saved one
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/tui -run '^(TestFormDrawsNoSecret|TestFormClearsAndRestores)$'
- [x] Adding a site while keeping a stored secret asks first and names the site, and no other edit asks
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/cli -run '^(TestEditAsksAndRefuses|TestEditKeepsWhatItKeeps|TestTUISavesAsAccountAddDoes)$'
- [x] The name, the setting for agents, and how much of a website each site covers can be changed in the form without entering a secret
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 ./internal/cli -run '^TestTUISavesAsAccountAddDoes$'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 004e88c840a6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 004e88c840a6: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip(Now|f)?\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 3d9592eeed28: docs/design.md Names and Editing an account give the name rule and that an edit keeping an older name saves; no sentence of the old rule is left; README, docs/tui.md, and acred tui --help describe the built add, edit, and remove; prettier check in task ci passes
