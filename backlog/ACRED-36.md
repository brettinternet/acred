---
id: ACRED-36
title: Save and remove accounts from the extension behind a confirmation outside the browser
status: in-progress
type: feature
priority: medium
labels: [extension, security, config]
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
updated: 2026-12-31T05:00:21Z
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

- [ ] The extension creates, replaces, and removes whole accounts, takes no commands, and records created_via as extension
- [ ] No message from the host carries a stored secret except a fill argument, and no operation reads one
- [ ] Under the default, a change is applied only after approval outside the browser that shows the operation, alias, origins, and whether it replaces, and a save driven through the worker over CDP is not applied without it
- [ ] extension.save set to allow applies changes without asking, deny refuses them, and confirm with no confirmer on the platform refuses
- [ ] The confirmation is verified by hand on macOS with Touch ID and the password, and on GNOME or recorded as refusing there
- [ ] A rejected or failed change repeats no username, password, or seed

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
