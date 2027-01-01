---
id: ACRED-50
title: Show and copy stored values in the extension
status: in-progress
type: feature
priority: medium
labels: [extension, security, config]
parent: ACRED-47
blocked_by: [ACRED-49]
refs: [docs/extension-accounts.md]
files:
  - extension/
  - internal/cli/
  - internal/clipboard/
  - internal/confirm/
  - internal/extension/
  - schema/config.schema.json
  - internal/e2e/
  - docs/
created: 2026-12-31T17:33:18Z
updated: 2027-01-01T09:13:54Z
---

Show and copy the password, the one-time code, and the secret named fields of an account in the popup, approved outside the browser each time by default.

### Intent
People expect to get at their own password, to type it into another device or a native application. Today the extension cannot, and nothing says why. This reverses the rule that no grant reads a secret back, for the extension only, so the contract changes with it. Design: `docs/extension-accounts.md`, sections The account, Settings, Copying, When the popup closes, and Changes to the contract. The parent item holds the shared decisions.

### Found so far
Go code as of `61269fc`. The extension's is described before ACRED-41.
- ACRED-45 built the same operation for the terminal UI: `operations.reveal(ctx, alias, field)`, a grant that carries `confirm`, `allow`, or `deny`, the approval of showing and copying, the reserved TOTP code with 10 seconds left, and `internal/clipboard` with the concealed macOS pasteboard and the clear that spares a later copy. Use them, and give the extension's grant the word of `extension.reveal`.
- `d.approve` in `internal/cli/person.go` asks one question at a time, for two minutes, and reads the setting again after the answer. It takes a `confirm.Change`, whose `Text` knows `save` and `remove`.
- `saveSetting` and `saveKey` are the pattern for the setting: `internal/cli/config.go`, `schema/config.schema.json`, which a test compares with it, and the line of `acred doctor` in `internal/cli/extension.go`.
- The host ends when the browser closes its connection, which is when a copied secret must be cleared if its time has not come.
- The worker owns a save so that it outlives the popup. It opens the popup with `chrome.action.openPopup()` for the shortcut.
- ACRED-40's check by hand, in Chrome on macOS on 2026-12-31, found that the popup stays open behind the Touch ID dialog. So the reopening is left out. A popup can still close while the person is asked, when they click elsewhere.

### Requirements
- `extension.reveal` is `confirm`, the default, `allow`, or `deny`. It resolves and is reported as `extension.save` is, with no flag or variable, and is read for each request and again after an approval.
- `show` returns one value. `copy` puts one on the clipboard from the host and returns no value. Both take the `saved_at` that `view` gave, and refuse if the account changed.
- `view` says which of the two are possible: neither under `deny`, and `copy` only where the host can. The popup leaves out the others.
- The approval names the operation, the field, and the account. The secret is read, a code reserved, and a command run only after it.
- A code comes from the TOTP queue, with at least 10 seconds left. The seed is in no answer, and asking for one is refused.
- A copied secret is cleared after 45 seconds and when the host ends, unless something else was copied since.
- A shown value hides after 45 seconds, or when its code ends, when the view is left, and when "Hide" is pressed. The page then no longer holds it.
- A value to show goes once to the page that asked, and to a page of the extension only. If that page closed meanwhile, the worker drops the value and marks `!`, and does not open the popup again. Change `docs/extension-accounts.md` under When the popup closes to say so. The value is never in the worker's kept state, storage, an address, a log, or an error.
- The socket for local processes and MCP can do neither.
- `docs/design.md` says what the document lists under Changes to the contract, the paragraph on an agent that debugs the browser in full.

### Tests
- The setting: `confirm` without any, each value, a change to `deny` while the person is asked, and a bad value refused without being repeated.
- Under `deny`, and when an approval is declined, no secret is read, no command runs, and no code is reserved.
- `copy` answers without the value. Test the clipboard on a pasteboard of its own, never the person's: a clear spares a later copy.
- A code shown or copied, and one filled for the same account, are of different periods.
- MCP's grant and the socket are refused both operations.
- In the browser: a value is shown, and is gone from the page after "Hide" and after its time.

### Out of scope
Copying a secret from the host on Linux, an approval on Linux, showing the TOTP secret, one approval that lasts for several reveals, and the terminal UI (ACRED-45).

## Acceptance criteria

- [x] A password, a secret named field, and a one-time code can be shown and, on macOS, copied from the account view, stored or from a command, and a TOTP secret never can
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''Reveal|TestKeptCodeEnds|TestExtensionRunsNoUsernameCommand|TestExtensionCopy|TestExtensionView'\'' ./internal/cli && mise exec -- go test -count=1 -run TestSocketCarriesOnlyTheTransport ./internal/extension && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^(TestPersonShowsAndCopies|TestRevealOutlivesItsPopup)$'\'' ./internal/e2e'
- [x] extension.reveal is confirm by default and takes allow and deny; the published schema, docs/design.md, and acred doctor say what it is
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''TestExtensionReveal|TestExtensionViewSaysWhatMayBeDone|TestConfigSchema'\'' ./internal/cli && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^TestExtensionSiteAccessAndName$'\'' ./internal/e2e && grep -q '\''extension.reveal'\'' docs/design.md && grep -q '\''"reveal"'\'' schema/config.schema.json'
- [x] Under confirm each one is approved outside the browser first, and without the approval no secret is read, no command runs, and no code is reserved
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''Reveal|TestKeptCodeEnds|TestExtensionRunsNoUsernameCommand|TestExtensionCopy|TestExtensionView'\'' ./internal/cli && mise exec -- go test -count=1 -run TestSocketCarriesOnlyTheTransport ./internal/extension && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^(TestPersonShowsAndCopies|TestRevealOutlivesItsPopup)$'\'' ./internal/e2e'
- [x] A copied secret never enters the browser, is marked concealed on the macOS pasteboard, and is cleared after 45 seconds or when the host ends unless something else was copied since
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''TestExtensionCopy|TestKeptCodeEnds'\'' ./internal/cli && mise exec -- go test -count=1 ./internal/clipboard && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^(TestPersonShowsAndCopies|TestRevealOutlivesItsPopup)$'\'' ./internal/e2e'
- [x] A shown value leaves the page after 45 seconds, when its code ends, on Hide, and when the view is left, and is dropped, with ! on the toolbar button, if the popup closed before it came
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''TestExtensionCopy|TestKeptCodeEnds'\'' ./internal/cli && mise exec -- go test -count=1 ./internal/clipboard && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^(TestPersonShowsAndCopies|TestRevealOutlivesItsPopup)$'\'' ./internal/e2e'
- [x] A code has at least 10 seconds left when it is first given, is the same again while it is valid, and is never of a period that a fill was given
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''Reveal|TestKeptCodeEnds|TestExtensionRunsNoUsernameCommand|TestExtensionCopy|TestExtensionView'\'' ./internal/cli && mise exec -- go test -count=1 -run TestSocketCarriesOnlyTheTransport ./internal/extension && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^(TestPersonShowsAndCopies|TestRevealOutlivesItsPopup)$'\'' ./internal/e2e'
- [x] MCP and the extension's socket are refused both operations, and no log, error, address, or kept state holds a value
  Evidence: ran 04b5478ba1dd: sh -c 'mise exec -- go test -count=1 -run '\''Reveal|TestKeptCodeEnds|TestExtensionRunsNoUsernameCommand|TestExtensionCopy|TestExtensionView'\'' ./internal/cli && mise exec -- go test -count=1 -run TestSocketCarriesOnlyTheTransport ./internal/extension && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run '\''^(TestPersonShowsAndCopies|TestRevealOutlivesItsPopup)$'\'' ./internal/e2e'
- [x] docs/design.md says what an agent that debugs the browser can reach under each setting
  Evidence: ran 04b5478ba1dd: sh -c 'grep -q '\''What an agent that debugs a browser with the extension can reach goes by'\'' docs/design.md && mise exec -- go test -count=1 -run TestExtensionRunsNoUsernameCommand ./internal/cli' # the debugger paragraph of docs/design.md says what confirm, allow, and deny each reach, command values and usernames included; the username command case is tested

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 04b5478ba1dd: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 04b5478ba1dd: No test removed or skipped; existing ones changed only for protocol 7, the new doctor key, the new arguments of reveal, and view/show/copy added to the refused lists
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 04b5478ba1dd: README, docs/design.md, extension-accounts.md, extension-ui.md, and tui.md read against the implementation after the rebase onto ACRED-78
