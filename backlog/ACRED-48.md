---
id: ACRED-48
title: Add named fields in the extension's form
status: in-progress
type: feature
priority: medium
labels: [extension]
parent: ACRED-47
blocked_by: [ACRED-41]
refs: [docs/extension-accounts.md]
files:
  - extension/
  - internal/cli/person.go
  - internal/cli/mcp_save.go
  - internal/e2e/
  - docs/
created: 2026-12-31T17:33:18Z
updated: 2026-12-31T22:48:42Z
---

Let a person add named fields, secret or not, when saving an account in the extension, and stop the form from losing what was typed when a save fails.

### Intent
Some sign-ins ask for an account ID or a PIN. acred stores and fills those, but they can be added only at the terminal. Design: `docs/extension-accounts.md`, section Edit and add. The parent item holds the shared decisions.

### Found so far
These describe the code before ACRED-41, which moves the extension to TypeScript. Check each against what it leaves.
- `saveFromExtension` in `internal/cli/person.go` takes `alias`, `origins`, `username`, `password`, and `totp`, and `decodeArgs` refuses anything else with a message that lists them.
- `save_account` over MCP already takes `fields` and `secret_fields` as objects of names to values, trims the names, and refuses a key given twice and names that differ only in case (`internal/cli/mcp_save.go`). Use the same names and share that code. The rules are `vault.CheckFieldNames` and `vault.CheckFields`, whose errors repeat neither names nor values.
- `change()` in `extension/form.js` empties the username, password, and TOTP inputs when it sends them, so a declined approval means typing everything again.
- `TestExtensionSaveRefusesArguments` in `internal/cli/extension_save_test.go` expects `fields` and `secret_fields` to be refused. `TestPersonChangesAccounts` and `TestChangeOutlivesItsPopup` in `internal/e2e/account_test.go` expect the inputs to be empty while the person is asked and after a refusal.
- The rows in the picture were drawn with this, on top of `style.css`:

```css
.added {
  display: grid;
  grid-template-columns: 116px 1fr auto 32px;
  align-items: center;
  gap: 4px 8px;
}
.added > input:first-of-type { grid-column: 1; }
.added > input + input { grid-column: 2 / 4; }
.added .check { display: flex; grid-column: 3 / 5; align-items: center; gap: 6px; }
```

### Requirements
- "Add field" adds a row with a name, a value, "Secret", and `✕`, and focuses the name. "Secret" starts checked, and the value is masked while it is. An empty row is ignored, and a row with only a name or only a value is refused with the reason.
- "Show" beside the label of a password or a secret field shows and hides what was typed. It is there only while something is, and a sent or closed form is masked again.
- A save that fails leaves the form as it was. While the person is asked, the inputs are disabled and keep their values. They are emptied when the save succeeds and when the form is left.
- The worker keeps none of the names or values, as today for a password.
- "Open in window" passes the name and the sites, and nothing of the fields.
- Until the next child is done, replacing still works as it does today.

### Tests
- An account saved in the popup with one field of each kind is stored as `account add` would store it, and fills both.
- The host refuses a name that is reserved, taken twice, or malformed, and a value that is too long, without repeating either.
- After a declined approval the form holds what was typed, and saving again works without typing.

### Out of scope
Editing an account that exists, changing a field's name, and importing.

## Acceptance criteria

- [x] An account saved in the popup can hold named fields, secret or not, which are stored as account add stores them and are filled
  Evidence: ran bb72e220630a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestExtensionSaveFields|TestPersonAddsFields)$' ./internal/cli/ ./internal/e2e/
- [x] A new field starts as secret, and its value is masked until the person unchecks Secret or presses Show
  Evidence: ran bb72e220630a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^TestPersonAddsFields$' ./internal/e2e/
- [x] A name or value that breaks the rules for named fields is refused without being repeated, and the form keeps what was typed
  Evidence: ran bb72e220630a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestExtensionSaveRefusesArguments|TestPersonAddsFields)$' ./internal/cli/ ./internal/e2e/
- [x] A save that is declined or fails leaves the form as it was, and one that succeeds or a form that is left empties it
  Evidence: ran bb72e220630a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestPersonAddsFields|TestPersonChangesAccounts|TestFormInAWindow)$' ./internal/e2e/
- [x] No name or value of a field is in an address, the worker's kept state, or extension storage
  Evidence: ran bb72e220630a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestPersonAddsFields|TestFormInAWindow|TestChangeOutlivesItsPopup)$' ./internal/e2e/ # Test checks password, PIN and account ID are not in the address, worker state or storage, and that a window gets no rows; by code, the worker keeps only the alias and 'Open in window' passes name and sites.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran bb72e220630a: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran bb72e220630a: sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip\("' # No test deleted or skipped. Replaced by the new behavior, as the item names: two refusal cases for fields/secret_fields (now refusals of bad names and values), and 'inputs are empty' after a declined or denied save (now 'inputs hold what was typed, kept nowhere else').
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran bb72e220630a: mise exec -- task check:format # Read docs diff after the rebase: design.md keeps both the passkey and the further-field statements; extension-ui.md describes the built form; extension-accounts.md keeps only what is unbuilt. No command help changed. Command checks formatting.
