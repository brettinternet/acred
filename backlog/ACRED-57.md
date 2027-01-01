---
id: ACRED-57
title: Keep an account's previous passwords
status: in-progress
type: feature
priority: medium
labels: [security, cli, extension]
parent: ACRED-51
blocked_by: [ACRED-46, ACRED-50]
files: [internal/vault/, internal/cli/, internal/tui/, extension/, docs/]
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T10:57:44Z
---

Keep the last passwords of an account when its password changes, so that a person can get back in when a site did not take the new one.

### Intent
A new password is saved before the site has accepted it. That order is right, since a password that the site has and nobody saved is lost. But if the site then refuses the new one, the old one is gone from acred while the site still wants it.

### Decided
- The last five, newest first, each with the time it was replaced and the sites the account had then. They are kept in the encrypted part of the item.
- Never filled by a sign-in and never given to an agent. A person can show, copy, or put one back.
- They go when the account is removed. There is no other way to clear them and no setting.

### Found so far
- `secret` in `internal/vault/account.go` is the document to extend, and `Service.SaveIf` in `internal/vault/service.go` is the one place that writes an account. Add to the list there, under the lock, so that every client does it: both forms, `account add`, and `save_account` with `--allow-overwrite`.
- ACRED-45 and ACRED-50 have `view` and `reveal`, with the approval and the timing. A previous password is one more field of these.
- An account is limited by what a keychain item and a Secret Service item can hold. Five passwords are at most 20 KB.

### Requirements
- Saving the same password again adds nothing. A password that comes from a command is never kept, and one that is replaced by a command is.
- `view` gives the times and not the values. Both clients list them under the password, closed until opened, and leave the line out when there are none.
- Show and copy follow `extension.reveal` and `tui.reveal`, as for the password.
- "Use again" is an edit that makes it the password and puts the current one on the list.
- Putting one back on an account that has gained a site since then keeps a secret for a new site, and takes the approval that names the site, as in ACRED-49.
- The approval of a change says nothing more than it does now.
- `docs/design.md` says that replacing a password does not erase the old one from the store.

### Tests
- Six changes leave five, in order. The same password twice leaves the list alone.
- A replacement through each of the save paths keeps the old one.
- No answer over MCP, no list, and no `--json` output says that there are any.

### Out of scope
The history of usernames, TOTP secrets, and named fields.

## Acceptance criteria

- [x] After a password is changed by a form, by account add, or by save_account, the old one can be shown, copied, and put back in the popup and the terminal UI
  Evidence: ran b7b0b5858e3f: mise exec go bun -- go test -tags browser -count=1 -run PreviousPassword ./internal/e2e/ ./internal/cli/ ./internal/tui/
- [x] At most five are kept, in the encrypted part of the item, and they are removed with the account
  Evidence: ran b7b0b5858e3f: mise exec go -- go test -count=1 -run PreviousPassword ./internal/vault/
- [x] A sign-in never fills one, and no agent is told of them
  Evidence: ran b7b0b5858e3f: mise exec go -- go test -count=1 -run 'PreviousPasswordsStayFromAgents|PreviousPasswords$' ./internal/cli/ ./internal/vault/
- [x] Showing and copying one takes the approval that the current password takes
  Evidence: ran b7b0b5858e3f: mise exec go -- go test -count=1 -run 'ExtensionPreviousPasswords|TUIPreviousPasswords' ./internal/cli/

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran b7b0b5858e3f: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran b7b0b5858e3f: sh -c '! git diff main -- '\''*_test.go'\'' | grep -E '\''^-func Test|^[+].*t[.]Skip'\''' # no test removed or skipped; existing tests changed only for new signatures, expected output, and protocol 10
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed b7b0b5858e3f: docs/design.md and extension-accounts.md list use and replaced_at and say when Use again is not offered; tui.md, extension-ui.md and README describe what is built; no command help changed
