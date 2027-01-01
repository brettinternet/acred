---
id: ACRED-70
title: Keep another manager's token where agents cannot read it
status: in-progress
type: feature
priority: high
labels: [security, cli, keychain]
blocked_by: [ACRED-53]
related: [ACRED-63]
files: [internal/vault/, internal/cli/, internal/confirm/, docs/]
created: 2026-12-31T18:37:39Z
updated: 2027-01-01T01:01:15Z
---

Let a field's command take the other manager's token from acred's store, so that the token is not in the environment of an agent.

### Intent
A command such as `op read …` runs with acred's environment. So the token that opens the other manager, such as `OP_SERVICE_ACCOUNT_TOKEN` or `BW_SESSION`, has to be in the environment of `acred mcp`, which the agent's harness starts. An agent with a shell reads it there and reaches every item that the token reaches, on any site or none. acred then limits nothing: the limit is how narrowly the person scoped the token in the other manager, which `docs/design.md` now tells them to do.

The aim is that the accounts saved in acred are the only items of the other manager that an agent can use, and only on their sites, without the person rearranging their vault.

### Decided
The owner confirmed these on 2026-12-31.
- A token is an item in the store, apart from the accounts, saved at the terminal without echo. An account names the tokens its commands get. The commands and flags are designed while it is built, and written into `docs/design.md`.
- Saving or replacing an account that has a command takes an approval outside the browser, as ACRED-51 has it for a change that lets more happen. Otherwise an agent in a pseudo-terminal runs `acred account add` with a command for any item and a site of its own, such as `http://localhost:*`, fills it in a page that it serves, and reads the value there.
- This holds only where the store keeps an item from other processes of the user, which is the macOS keychain. With Secret Service and the file store any process of the user can read the token, and the advice to scope it stays.

### Found so far
- `RunCommand` in `internal/vault/command.go` runs `sh -c` with `cmd.Env = os.Environ()`.
- `SameUserAccess` in `internal/vault/store_darwin.go` is `denied`. In `store_linux.go` it is `allowed while the keyring is unlocked`, and in `store_file.go` `allowed to any process that can read the key file`. `acred doctor` prints it.
- `vault.Store` keeps two opaque values for each alias. A token needs a place there that no listing of accounts shows.
- `account add` needs a terminal and not a person: ACRED-51 says that many agents run commands in a pseudo-terminal.
- ACRED-53 builds the approval for a change that lets more happen, and the yes at a terminal where acred cannot ask. Use both.
- The saves that can hold a command are `acred account add` and, once they are built, the terminal UI's form (ACRED-46, ACRED-63) and a restore (ACRED-64). Cover those that exist.
- `confirm.Change` in `internal/confirm` holds the operation, the alias, the origins, and whether an account is replaced. Its text is limited to 400 characters, and a command can hold anything, so the question cannot show the command. It asks on macOS only.

### Requirements
- The token is read after the page has passed every check, as the secret is, and is given to the command's process alone. It is in no argument, log, error, listing, or `--json` document.
- A variable from the store replaces one of the same name in acred's environment.
- Several tokens can be kept, for more than one account of another manager or for more than one manager. A command gets the ones that its account names, and no other.
- A backup (ACRED-64) and an export (ACRED-77) hold no token, since one can be made again in the other manager. A restored account with a command says which token it wants. Whichever of these items is done later says so in `docs/design.md`.
- Where acred cannot ask, a save with a command takes a yes at a terminal, as ACRED-51 has it.
- `acred doctor` says whether the selected store keeps a token from other processes of the user.
- `docs/design.md`, under Other credential managers and Trust boundaries, says what this stops and what it does not: an agent that debugs the browser still reads what is filled.

### Tests
- A command sees the variable. A command of an account that does not name it does not, and neither does acred's own environment.
- Without the approval an account with a command is neither saved nor replaced, and the account that was there is unchanged.
- A recognizable token is in no output, error, or log.

### Out of scope
Asking on Linux, calling another manager without a shell, and changing a token in the other manager.

### Check by hand
When everything else is done, add this as an acceptance criterion and park the item, as `bl instructions workflow` says. It is not one from the start, because an unchecked `Human:` entry keeps an item from being started.

> Human: on a Mac, with a real 1Password service account whose token is only in acred's store, have an agent sign in, and check that the agent's shell cannot read the token or another item

## Acceptance criteria

- [x] A command reads another manager with a token that is in acred's store and is not in the environment of acred or of the agent
  Evidence: ran 9cc183e72f65: mise exec -- go test -count=1 ./internal/cli -run TestTokenReachesOnlyItsAccountsCommand
- [x] The token is given to the command's process alone, after the page has passed every check, and is in no argument, log, error, or listing
  Evidence: ran 9cc183e72f65: mise exec -- go test -count=1 ./internal/cli ./internal/fill ./internal/vault # Verifier: also probed with the built acred (file store): no token in output, --json, errors, argv, environment of acred or acred mcp, other commands or store files, on success, exit, timeout, kill and oversize; a wrong-site or tab-left fill neither reads the token nor runs the command (no repo test asserts the read timing)
- [x] Saving or replacing an account that has a command takes an approval outside the browser, or a yes at a terminal where acred cannot ask
  Evidence: ran 9cc183e72f65: mise exec -- go test -count=1 ./internal/cli -run TestSavingACommandOrTokenTakesApproval
- [x] acred doctor and docs/design.md say on which stores a token is kept from other processes of the user, and that an agent that debugs the browser still reads what is filled
  Evidence: ran 9cc183e72f65: sh -c 'mise exec -- go build -o /tmp/acred70-ev/acred ./cmd/acred && openssl rand -base64 -out /tmp/acred70-ev/key 32 && chmod 600 /tmp/acred70-ev/key && env -i PATH=/usr/bin:/bin HOME=/tmp/acred70-ev ACRED_STORE=file ACRED_STORE_PATH=/tmp/acred70-ev/vault ACRED_STORE_KEY_FILE=/tmp/acred70-ev/key /tmp/acred70-ev/acred doctor --user-data-dir=/tmp/acred70-ev/none | grep -q "any process that can read it can read a token" && grep -q "With the macOS keychain no other process can read the stored item" docs/design.md && grep -q "An agent that debugs the browser still reads what is filled" docs/design.md && grep -q "keeps a stored token from other processes of your user" internal/cli/doctor.go && mise exec -- go test -count=1 ./internal/cli -run Doctor' # Verifier: runs doctor on a temporary file store; the keychain and Secret Service wording was read, not run
- [x] Several tokens can be kept, a command gets only the ones that its account names, and no backup or export holds one
  Evidence: ran 9cc183e72f65: mise exec -- go test -count=1 ./internal/cli -run TestTokenReachesOnlyItsAccountsCommand # Two tokens for one variable, each account given only its own. Backup and export are not implemented; docs/design.md says they hold no token
- [ ] Human: on a Mac, with a real 1Password service account whose token is only in acred's store, have an agent sign in, and check that the agent's shell cannot read the token or another item

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 9cc183e72f65: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 9cc183e72f65: sh -c 'base="$(git merge-base main HEAD)"; test -z "$(git diff --diff-filter=D --name-only "$base" HEAD -- "*_test.go")" && ! git diff "$base" HEAD -- "*_test.go" | grep -qE "^\+.*\.Skip|^-func (Test|Fuzz)"' # Only existing test edited is the rename test, which now gives its account a token
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 9cc183e72f65: Verifier read the README, design, extension-ui and example diffs and the token help against the built behavior: nothing proposed is stated as implemented

## Notes

From ACRED-75 (finding 1, tried on 2026-12-31): an agent with a shell can start a browser of its own, serve a made-up page as the account's site, and have acred fill it there, since the agent chooses the browser that acred is pointed at. So a limit here guards against mistakes and a misled agent, and does not contain an agent with a shell. Word the docs and any question to a person accordingly.
