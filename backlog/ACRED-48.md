---
id: ACRED-48
title: Add named fields in the extension's form
status: done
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
updated: 2026-12-31T22:58:10Z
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
  Evidence: ran 689e8053d6b7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run '^(TestExtensionSaveFields|TestPersonAddsFields)$' ./internal/cli/ ./internal/e2e/
- [x] A new field starts as secret, and its value is masked until the person unchecks Secret or presses Show
  Evidence: ran 689e8053d6b7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run '^(TestPersonAddsFields)$' ./internal/cli/ ./internal/e2e/
- [x] A name or value that breaks the rules for named fields is refused without being repeated, and the form keeps what was typed
  Evidence: ran 689e8053d6b7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run '^(TestExtensionSaveRefusesArguments|TestPersonAddsFields)$' ./internal/cli/ ./internal/e2e/
- [x] A save that is declined or fails leaves the form as it was, and one that succeeds or a form that is left empties it
  Evidence: ran 689e8053d6b7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run '^(TestPersonAddsFields|TestPersonChangesAccounts|TestFormInAWindow)$' ./internal/cli/ ./internal/e2e/
- [x] No name or value of a field is in an address, the worker's kept state, or extension storage
  Evidence: ran 689e8053d6b7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run '^(TestPersonAddsFields|TestFormInAWindow|TestChangeOutlivesItsPopup)$' ./internal/cli/ ./internal/e2e/ # Tests assert the values; that field names are absent too rests on the round 1 probes (handoff at 7f60174) and unchanged worker code.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 689e8053d6b7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 689e8053d6b7: sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip\("' # Verifier also read the test diff in round 1; no Go or test file changed in the rebase (range-diff). Old refusal and empty-input assertions are replaced as the item names.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 689e8053d6b7: mise exec -- task check:format # Verifier read the docs/design.md diff against main: passkey and further-field statements both kept.
