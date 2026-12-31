---
id: ACRED-72
title: Test an account's commands without a browser
status: draft
type: feature
priority: low
labels: [cli]
blocked_by: [ACRED-62]
related: [ACRED-63]
files: [internal/cli/, internal/vault/, docs/]
created: 2026-12-31T18:37:50Z
updated: 2026-12-31T18:57:08Z
---

Run an account's commands once at the terminal and say for each whether it gave a value, without showing it.

### Intent
A command is first run during a fill, after a page has passed every check. A mistyped reference, a locked manager, or a missing session is then `source_failed` with an exit status, told to an agent that cannot mend it. The person has no way to try a command except to open a sign-in page and fill it. `docs/design.md` also lists the commands of real credential managers as not verified.

### Proposed
Nothing here is decided. The owner confirms or changes it before work starts.
- `acred account check [<name>]`, at a terminal. Without a name it checks every account that has a command.
- For each field with a command it prints `ok` or the status that a fill would report. It never prints a value, or anything that the command printed.
- A TOTP command passes only if it prints a code of 6 digits, as in a fill. No step of the queue is reserved.
- It is not an MCP tool, and `acred doctor` goes on reading no secret.

### Found so far
- `RunCommand` and `CommandFailed` in `internal/vault/command.go` give the status and keep the output out of the error.
- The commands are in the secret part of an item, so the check reads the secret of each account it runs.

### Requirements
- The exit status is 1 if any command failed, and `--json` prints the alias, the field, and the status of each.
- A command's own error text is not shown, since it can hold anything.

### Tests
- With stand-in commands: one that prints a value, one that fails, one that prints nothing, one that times out, and a TOTP command that prints something other than a code.
- A recognizable value is in no output.

### Out of scope
Saying why another manager failed, such as that it is locked, and running the check from the extension.

### Check by hand
When everything else is done, add this as an acceptance criterion and park the item, as `bl instructions workflow` says. It is not one from the start, because an unchecked `Human:` entry keeps an item from being started.

> Human: check an account whose commands read a real 1Password item and one that reads a real Bitwarden item, locked and unlocked, and record the results under Verified in docs/design.md

## Acceptance criteria

- [ ] acred account check says for each command of an account whether it gave a value, with the status a fill would report, and never shows a value or what a command printed
- [ ] It exits with status 1 when a command failed, and --json gives the alias, field, and status of each
- [ ] A TOTP command passes only with a code of 6 digits, and no step of the queue is reserved

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
