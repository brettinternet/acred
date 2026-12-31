---
id: ACRED-36
title: Save and remove accounts from the extension behind a confirmation outside the browser
status: done
type: feature
priority: medium
labels: [extension, security, config, needs-human]
milestone: m3
blocked_by: [ACRED-31, ACRED-35]
refs: [docs/design.md]
files:
  - extension/
  - internal/cli/
  - internal/vault/
  - internal/e2e/
  - docs/design.md
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T09:17:34Z
---

Let a person create, replace, and remove accounts from the extension without ever being able to read one back, with each change confirmed outside the browser unless they turn that off.

### Intent
Typing a new account where it is used is more convenient than a terminal, and it is safe to offer because accounts change only as a whole: nothing that can write an account can aim a stored secret at another origin or read it. What a write path can do is plant an attacker's credentials for a real site or delete an account. An agent with a debugger in the same browser can drive the extension's pages and call the native host from its worker, so by default a change needs an approval that such an agent cannot give.

### Design reference
See `docs/design.md` section **Planned: browser extension**, and **Account changes over MCP**, **Accounts and secrets**, and **Trust boundaries**.

### Requirements
- The extension's grant gains `save` and `remove`, governed by `extension.save` in the configuration file: `confirm` (the default), `allow`, or `deny`. Any other value is a usage error.
- `save` creates or replaces a whole account from its arguments: alias, origins, username, password, and optionally a TOTP secret or `otpauth://` URI. It takes no commands, and replacing an account means entering all of it again. `created_via` is `extension`, and the MCP `save_account` tool cannot replace such an account without `--allow-overwrite`.
- No message from the host carries a stored secret, except the argument of a fill into a realm whose origin acred checked. There is no operation that reads one.
- The form is a page of the extension, never markup injected into a site. It offers the active tab's origin as the site, shows the exact origin that will be saved, and lets the person change it. Saving asks the browser for site access to the account's origins.
- Under `confirm`, the host asks through a `Confirmer` before it changes anything, showing the operation, the alias, every origin, and whether an account is being replaced. A refusal, or no answer within two minutes, is `not_permitted` and changes nothing. With no confirmer on the platform, the change is refused and the message names the setting.
- macOS: LocalAuthentication, by Touch ID or the login password, reached without cgo.
- Linux: a desktop notification with Allow and Deny actions. Establish first that the notification service reports the `actions` capability and that a process confined to the browser cannot answer it. Where that does not hold, Linux refuses under `confirm`.
- The confirmation comes before the store's save lock, which is never held while a person answers. Under the lock the host checks that the account is still as the person was told: absent, or the one saved at that time. If it is not, the change is refused and has to be asked for again.
- Errors never repeat a username, password, or seed. The extension keeps none of them after the request is sent.

### Out of scope
Reading or revealing a secret, editing part of an account, importing from another manager, and scanning a QR code for a TOTP secret.

### Verification
- End-to-end in Chromium with a test confirmer: a save, a replacement, and a removal under each of the three settings; a save driven through the extension's worker over CDP is not applied without the confirmation.
- Tests that no host message contains a stored secret, and that a rejected save's error contains none of its arguments.
- By hand on macOS with Touch ID and with the password, and on GNOME, recorded in `docs/design.md`.
- `task ci` and `task test:browser`.

## Acceptance criteria

- [x] The extension creates, replaces, and removes whole accounts, takes no commands, and records created_via as extension
  Evidence: ran ede0db77ddbc: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run 'TestPersonChangesAccounts|TestFormNeverSubmitsNatively' ./internal/e2e
- [x] No message from the host carries a stored secret except a fill argument, and no operation reads one
  Evidence: ran ede0db77ddbc: go test -count=1 -run 'TestExtension(Save|Account)' ./internal/cli
- [x] Under the default, a change is applied only after approval outside the browser that shows the operation, alias, origins, and whether it replaces, and a save driven through the worker over CDP is not applied without it
  Evidence: ran ede0db77ddbc: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run 'TestPersonChangesAccounts|TestWorkerChangesNothingUnconfirmed' ./internal/e2e
- [x] extension.save set to allow applies changes without asking, deny refuses them, and confirm with no confirmer on the platform refuses
  Evidence: ran ede0db77ddbc: go test -count=1 -run 'TestExtensionSaveSettings|TestExtensionSaveWithoutConfirmer|TestLateApproval' ./internal/cli
- [x] The confirmation is verified by hand on macOS with Touch ID and the password, and on GNOME or recorded as refusing there
  Evidence: claimed ede0db77ddbc: The user ran bin/handcheck bin/acred (signed bundle, macOS 27.2) on 2026-12-31: approved with Touch ID, approved with the login password, two cancels refused, the unanswered one closed after two minutes. The system log shows the same answers. The user confirmed that each dialog named acred and showed the operation, alias, and every origin, the long one whole. internal/confirm is unchanged since. Linux refuses under confirm, recorded in docs/design.md.
- [x] A rejected or failed change repeats no username, password, or seed
  Evidence: ran ede0db77ddbc: go test -count=1 -run 'TestExtensionSaveRefusesArguments|TestExtensionSaveNotConfirmed|TestExtensionSaveSettings' ./internal/cli

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran ede0db77ddbc: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 43eb3479b54d: git diff main -- "*_test.go": none deleted or skipped; operations_test uses the deny grant, vault_test adapts to the SaveIf signature, extension_test expects the new doctor text [Confirmed by the independent verifier at dd0a3b2; landed as ede0db77ddbc2ca82ec04b3c0754d442ba63eac8, the verifier's findings fixed and read by the supervisor; two races in the tests fixed and shown gone in 1120 loaded runs; the check by hand recorded.]
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 43eb3479b54d: design.md re-read over the diff; planned sections removed; limits of the confirmation and unverified macOS dialog stated [Confirmed by the independent verifier at dd0a3b2; landed as ede0db77ddbc2ca82ec04b3c0754d442ba63eac8, the verifier's findings fixed and read by the supervisor; two races in the tests fixed and shown gone in 1120 loaded runs; the check by hand recorded.]
- [x] Human: on the Mac, in /Users/brett/dev/me/acred/.worktrees/acred-36-extension-save (or main after merge) run: task cli:build && go run -tags handcheck ./internal/confirm/handcheck bin/acred . Step 1 approve with Touch ID; step 2 click Use Password and type the login password; steps 3 and 4 Cancel; step 5 wait two minutes. Pass: approved, approved, refused x3; each dialog names acred and shows operation, alias, every origin; step 4 ends with https://the-end.example uncut; step 5 dialog closes by itself. Then record the result under Verified in docs/design.md and check acceptance criterion 5.
  Evidence: claimed ede0db77ddbc: The user ran bin/handcheck bin/acred (signed bundle, macOS 27.2) on 2026-12-31: approved with Touch ID, approved with the login password, two cancels refused, the unanswered one closed after two minutes. The system log shows the same answers. The user confirmed that each dialog named acred and showed the operation, alias, and every origin, the long one whole. internal/confirm is unchanged since. Linux refuses under confirm, recorded in docs/design.md.
