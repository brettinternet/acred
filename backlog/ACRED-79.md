---
id: ACRED-79
title: Import accounts in the extension
status: in-progress
type: feature
priority: low
labels: [extension, security]
parent: ACRED-51
blocked_by: [ACRED-41, ACRED-76]
files:
  - extension/
  - internal/extension/
  - internal/cli/
  - internal/confirm/
  - internal/e2e/
  - docs/
created: 2026-12-31T18:42:34Z
updated: 2027-01-01T08:55:20Z
---

Choose a file that another password manager exported in the extension's settings, and add its logins to acred after one approval.

### Intent
Someone who lives in the browser exports their passwords from the browser, and should not need a terminal to bring them along.

### Decided
- **On the settings page, not in the popup.** A popup closes when the system's file dialog opens.
- **It only adds.** A login that matches an account that is here is left alone and counted. Changing accounts by the hundred needs a look at each, which `acred import` and the terminal UI have.
- **Imported accounts are always `deny` for agents**, with no choice here. The account's form changes it later (ACRED-49).
- **No backup, restore, or export in the extension.** An agent that debugs the browser would see the passphrase or the secrets, for every account at once. The passwords of an import pass through the browser too, but those are the person's own file, and nothing that is in acred comes out.
- Reading the file and comparing it are done in the host, by the operation of ACRED-76. The extension has no parser.

### Found so far
- `fromBrowserLimit` in `internal/extension/protocol.go` is 8 MiB for one message, and `toBrowserLimit` is 1 MiB. Base64 takes a third more. A 1PUX file has attachments in it and can be larger. Refuse such a file in the page before it is read, and name `acred import`.
- `confirm.Change` names one alias and its origins, and `Text` refuses a line over 400 characters. Hundreds of sites do not fit, so this needs an operation of its own, whose line has the number only: `add 42 accounts from a file`.
- The worker owns a save, so that it goes on without the page. An import is one more change of that kind.

### Requirements
- One button, "Import accounts…", which opens the system's file dialog. The host gets the file, reads and compares it, and asks. Nothing is written before the answer.
- It follows `extension.save` as a save does: `confirm` asks outside the browser, `allow` does not ask, and `deny` refuses. The setting is read again after the answer. Where acred cannot ask, as on Linux, `confirm` refuses, and the message names `acred import`.
- An account that was added while the question was open is left alone, and is not counted as added.
- Afterwards the page says how many were added, were already here, and were skipped, with the names and reasons of the skipped ones, cut to what fits a message with the number of the rest. It says that the file still holds every password in the clear.
- **"Already here" is said without whether the password is the same.** Otherwise a page of the extension, driven by an agent, could try passwords against the store.
- If every login is here already or skipped, nothing is asked.
- `http` sites are left out, as the extension saves none.
- The page and the worker drop the file as soon as it is sent. It is in no storage, address, log, or error.
- Neither the socket for local processes nor MCP can import.
- `created_via` is `extension`.
- `docs/design.md` says what the approval does not show: the sites and the values. An agent that debugs the browser can put logins of its own into the file, or send one of its own and hope for a yes. What it gains is an account that agents cannot use, beside those that are there, which the person might then sign in with.
- `docs/extension-ui.md` has the button and the result. The page keeps still, as it says under Keeping still.

### Tests
- Declined, under `deny`, and with no way to ask: the store is as it was.
- An account that is here with another password is left alone, and the answer is the same as for one with the same password.
- After an import in a browser: the popup fills with one of the accounts, and `list_accounts` gives none.
- The socket is refused the operation.

### Out of scope
Changing accounts that are here, choosing logins, dropping a file on the page, and reading the browser's own passwords, for which there is no API.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [ ] A file chosen on the settings page adds its new logins after one approval outside the browser, which says how many, and extension.save governs it as it does a save
- [ ] No account that is here is changed, and the answer does not say whether its password is the one in the file
- [ ] Imported accounts are set to deny for agents, and the popup fills them
- [ ] The page says how many were added, already here, and skipped, and why, and that the file still holds every password
- [ ] A file that is too large, or that cannot be approved here, is refused with a message that names acred import
- [ ] The file is in no storage, address, log, or error, and the socket for local processes and MCP cannot import
- [ ] docs/design.md says what the approval does not show, and why the extension has no backup, restore, or export

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
