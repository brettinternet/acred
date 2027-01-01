---
id: ACRED-49
title: View and edit an account in the extension
status: in-progress
type: feature
priority: medium
labels: [extension, security]
parent: ACRED-47
blocked_by: [ACRED-48, ACRED-54, ACRED-56, ACRED-46]
refs: [docs/extension-accounts.md]
files:
  - extension/
  - internal/cli/
  - internal/vault/
  - internal/confirm/
  - internal/extension/
  - internal/e2e/
  - docs/
created: 2026-12-31T17:33:18Z
updated: 2027-01-01T07:22:35Z
---

Open a stored account in the popup, see what it holds, and change only what needs changing.

### Intent
Replacing an account whole is the one thing in the extension that no password manager does. It costs the most when a password expires, which is the usual reason to open an account. Design: `docs/extension-accounts.md`, sections The account, Edit and add, What the person approves, and Messages. The parent item holds the shared decisions.

### Found so far
Go code as of `61269fc`. The extension's is described before ACRED-41.
- A replacement loses data today: `saveFromExtension` builds an account from what was sent, so named fields, secret or not, and commands are dropped, and the form does not mention them.
- Adding an account under a name that is taken replaces that account. Under `extension.save: allow` nothing says so.
- `Service.SaveIf` in `internal/vault/service.go` gives its check a summary only. An edit must read the whole stored account, merge, and write under one lock, or a save in between is lost.
- `Service.Reveal` reads a whole account and refuses if it was replaced since the summary was read.
- `Account.Validate` refuses commands unless `created_via` is `cli`, and refuses `http` origins without `allowHTTP`.
- Whether a value comes from a command is in the secret and not in the metadata, so `view` reads the whole item.
- `confirm.Change` holds the operation, alias, origins, and whether it replaces, and `Text` makes the line. `operations.save` compares the account again after the approval with `unchanged`.
- `savePolicy` and `operations.save` are shared with MCP, which must not be able to keep a value.
- ACRED-45 built `view`, and ACRED-46 the edit: `replaces`, `keep`, the merge under the save lock, and the approval for a new site, in `internal/cli/operations.go` and `vault.Service`. Use them, and add what is the extension's: its messages, its line of approval, and `created_via`. The notes above on `Service.SaveIf` and on `view` describe the code before those items, and the username is in the metadata since ACRED-52.
- The password input that looks filled in was tried in Chromium. `keep` holds through focus, arrows, and select-all, and any edit starts from empty:

```js
input.value = "••••••••"; // not its value, which the page never has
let saved = true;
input.addEventListener("beforeinput", () => {
  if (!saved) return;
  saved = false;
  input.value = "";
});
// saved: keep. Otherwise empty: removed. Otherwise: the new value.
```

  Undo does not bring the bullets back, so an input that was emptied needs "Restore".

### Requirements
- The form has the account's name, its setting for agents, and for each site whether it is only this host, the whole website, or the whole website for agents too. ACRED-54, ACRED-53, and ACRED-56 built what is under them. A changed name is a rename and then the save, under one approval or question.
- Changing only these keeps every secret. Letting agents do more is approved as ACRED-53 says.
- `⋯` opens the account. The view, the edit form, and the messages are as the document says, except "Show" and "Copy" beside secrets, which come with the next child. The username and the fields that are not secret can be copied here, by the page itself.
- `view` returns the username and the named fields that are not secret, and of a secret only that it is there. It runs no command. `list` stays as it is, and so do MCP's `list_accounts` and `save_account`.
- `save` takes `replaces` and `keep`. The host merges after the approval and under the save lock, and only if the account is the one that was viewed. What is neither given nor kept is removed. A kept name the account does not have is refused.
- The bullets are never sent as a value.
- Without `replaces`, a name that is taken is refused.
- Keeping any value while adding a site takes the approval even under `extension.save: allow`, and the line names the new sites. Compare the canonical origins as strings, so a wider or narrower pattern is new. With no way to ask, it is refused with what to do instead. `deny` still refuses everything.
- The approval names each value that changes and each that is removed, comparing with what is stored, and never a value. The names of named fields are escaped as the alias is.
- `created_via` stays `cli` for an account made there, and any other becomes `extension`.
- An `http` origin that is stored can stay, and none can be added.
- "Open in window" passes the account's name only, and the window asks for the rest.
- "Remove account" moves to the end of the edit form and works as today.
- The help text "Enter everything again. What is left empty is removed." goes.

### Tests
- Changing only the password keeps the TOTP secret, both kinds of named field, a command, and an `http` site, and the account still signs in.
- An edit is refused when the account was saved again after it was viewed, both before and during the approval.
- Adding a site with kept secrets under `allow` asks, and changes nothing when declined or when there is no way to ask. Giving every secret again does not ask.
- An MCP save that names `keep` or `replaces` is refused.
- No answer of `view` or `save`, nothing the worker keeps, and no address holds a stored secret.
- In the browser: a saved secret that is left alone stays, one that is typed over is replaced, and one that is cleared is removed and can be restored before saving.

### Out of scope
Showing and copying secrets, renaming a field, setting a command, editing over MCP or at the command line, and the form of the terminal UI (ACRED-46).

## Acceptance criteria

- [x] Opening an account shows its username, its named fields that are not secret, and its sites, and of each secret only that it is there or comes from a command
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionViewSendsNoSecret)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionViewSendsNoSecret; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done && out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -v -tags browser ./internal/e2e -run '\''^(TestPersonEditsAccount)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestPersonEditsAccount; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'
- [x] Changing one value keeps every other one, including the TOTP secret, secret named fields, commands, and http sites allowed at the terminal, without any being sent to the browser
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionEditKeepsWhatItKeeps)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionEditKeepsWhatItKeeps; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done && out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -v -tags browser ./internal/e2e -run '\''^(TestPersonEditsAccount)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestPersonEditsAccount; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'
- [x] A saved secret that is left alone is kept, one typed over is replaced, and one that is cleared is marked as removed and can be restored before saving
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -v -tags browser ./internal/e2e -run '\''^(TestPersonEditsAccount|TestPersonEditsSecretsByScript)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestPersonEditsAccount TestPersonEditsSecretsByScript; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'
- [x] Adding a site while keeping a stored secret takes an approval outside the browser that names the site, under confirm and allow alike, and is refused where acred cannot ask
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionEditAsksUnderAllow|TestExtensionEditAsksOnce)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionEditAsksUnderAllow TestExtensionEditAsksOnce; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'
- [x] The approval of an edit names every value that changes or is removed, and no value
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionEditAsksOnce|TestEditQuestionSaysTheChoice)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionEditAsksOnce TestEditQuestionSaysTheChoice; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done && mise exec -- go test ./internal/confirm -count=1'
- [x] An edit is refused if the account changed since it was opened, and adding an account under a name that is taken is refused
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionEditRefusesAChangedAccount)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionEditRefusesAChangedAccount; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'
- [x] MCP cannot keep a stored value or replace an account that was edited in the extension without --allow-overwrite
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionEditFromMCP)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionEditFromMCP; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'
- [x] The name, the setting for agents, and how much of a website each site covers can be changed in the form without entering a secret
  Evidence: ran 9bb3ecdfed50: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -v -tags browser ./internal/e2e -run '\''^(TestPersonEditsAccount)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestPersonEditsAccount; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done && out=$(mise exec -- go test -v ./internal/cli -run '\''^(TestExtensionEditAsksUnderAllow|TestExtensionRefusesWhatIsGivenTwice)$'\'' -count=1) || { echo "$out"; exit 1; }; for t in TestExtensionEditAsksUnderAllow TestExtensionRefusesWhatIsGivenTwice; do echo "$out" | grep -q -- "--- PASS: $t " || exit 1; done'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 9bb3ecdfed50: sh -c 'mise exec -- task ci'
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 9bb3ecdfed50: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip(f|Now)?\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 9bb3ecdfed50: Updated README.md, docs/design.md, docs/extension-ui.md, docs/extension-accounts.md and schema/config.schema.json; an independent review and the verifier listed false statements, each made true in the fix(extension) commits
