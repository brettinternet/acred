---
id: ACRED-52
title: Show usernames in account lists
status: done
type: feature
priority: high
labels: [cli, extension, security]
parent: ACRED-51
blocked_by: [ACRED-62]
files: [internal/vault/, internal/cli/, internal/fill/, extension/, docs/]
created: 2026-12-31T18:05:38Z
updated: 2026-12-31T20:27:50Z
---

Show the username of each account wherever a person picks one, without reading a secret.

### Intent
Two GitHub accounts can be told apart only by the names a person happened to give them. Every other password manager shows the username. ACRED-43 builds the terminal UI's list, so this comes first.

### Decided
- The username moves from the secret to the metadata. It is kept in one place, not copied. A username command stays in the secret.
- Agents are not given it. `list_accounts`, the answer of `save_account`, and `acred account list --json` leave it out.

### Found so far
- `metadata` and `secret` in `internal/vault/account.go` are the stored documents, and `AccountSummary` is what a listing gives. The comment on `AccountSummary` says that it never holds a username.
- `accountView` in `internal/cli/account.go` is shared by the CLI's list, the MCP server, and `operations.save`. Keep the username out of it, and give it to people separately.
- `FieldUsername` is in `AccountSummary.Fields` whether the value is stored or comes from a command. A summary that has the field and no username therefore has a command, or was saved by an earlier build.
- `listedAccount` in `internal/cli/person.go` is what the popup gets: alias, origins, and whether there is TOTP. `docs/design.md`, under Filling as a person, says that no username is sent to the browser.
- The file store authenticates the metadata with the secret, but a listing does not open the seal, so it shows changed metadata as it stands. A fill does open it. Keep reading the whole item before a username is filled.
- Metadata goes into keychain and Secret Service attributes. Named fields that are not secret are limited to 512 bytes for that reason.

### Requirements
- A username over 512 bytes, or one with control characters, is refused on saving with the reason, and without being repeated.
- The popup's row shows the username under or beside the name, in the quiet color. If it equals the name, it is shown once. The row keeps its height when there is none.
- `acred account list` has a USERNAME column when it writes to a terminal, and not otherwise.
- A username from a command is shown as `from a command`, and no command runs to list.
- Text is escaped before it is drawn, as aliases are.
- An account saved by an earlier build lists without a username, and still fills. Do not migrate it.
- `docs/design.md` says where the username is kept, who is shown it, and that it is readable on disk with some stores.

### Tests
- No answer of the MCP server, and no `--json` output, holds a username. This is the boundary that is easy to break later.
- A listing reads no secret.
- An account whose metadata has no username still fills the one in its secret.

### Out of scope
The terminal UI's own list (ACRED-43), and hiding usernames from an agent with a shell.

## Acceptance criteria

- [x] The popup and acred account list at a terminal show each account's username without reading a secret or running a command
  Evidence: ran 6ef033ba1c43: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; mise exec -- go test -count=1 -v -run '\''^TestUsernamesAreForPeople$'\'' ./internal/cli | grep -e '\''--- PASS: TestUsernamesAreForPeople'\'' && mise exec -- task test:compiled && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^TestPopupUsernames$'\'' ./internal/e2e/ | grep -e '\''--- PASS: TestPopupUsernames'\''' # Verifier re-run.
- [x] list_accounts, save_account, and every --json output leave the username out
  Evidence: ran 6ef033ba1c43: sh -c 'out="$(mise exec -- go test -count=1 -v -run '\''^(TestUsernamesAreForPeople|TestMCPListAccounts|TestMCPSaveAccount|TestAccountCommands|TestAccountCheck)$'\'' ./internal/cli)" || { echo "$out"; exit 1; }; echo "$out" | grep -e '\''^--- PASS'\''; test "$(echo "$out" | grep -c '\''^--- PASS: '\'')" -eq 5' # Verifier: all 5 named CLI/MCP tests counted as passing (adds TestAccountCheck for that --json output).
- [x] An account saved before this change still lists, fills, and can be removed
  Evidence: ran 6ef033ba1c43: sh -c 'mise exec -- go test -count=1 -v -run '\''^TestUsernamesAreForPeople$'\'' ./internal/cli | grep -e '\''--- PASS: TestUsernamesAreForPeople'\''' # Verifier re-run.
- [x] docs/design.md says that usernames are metadata, that some stores keep them readable on disk, and which clients are shown them
  Evidence: ran 6ef033ba1c43: sh -c 'grep -q '\''The username is in the metadata, and only there'\'' docs/design.md && grep -q '\''so usernames and the list of origins can be readable on disk'\'' docs/design.md && grep -q '\''People are shown it, in the \[popup\]'\'' docs/design.md && grep -q '\''Agents are not given it'\'' docs/design.md && mise exec -- task check:format' # Verifier re-run.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 6ef033ba1c43: sh -c 'mise exec -- task ci' # Verifier re-run.
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 6ef033ba1c43: sh -c 'base="$(git merge-base main HEAD)"; test -z "$(git diff --diff-filter=D --name-only "$base" HEAD)" && ! git diff "$base" HEAD -- '\''*_test.go'\'' | grep -E '\''^-func Test|^\+.*\.Skip'\'' && mise exec -- task test' # Verifier re-run.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 6ef033ba1c43: sh -c '! rg -n '\''recorded only in the secret|Only the secret says|without further fields is unchanged|read only to fill|every row is the same height'\'' README.md docs internal && grep -q '\''The command strings are kept only in the secret, so the check reads'\'' docs/design.md && grep -q '\''A long name wraps'\'' docs/extension-ui.md && mise exec -- task check:format && mise exec -- go run ./cmd/acred account list --help | grep -q '\''only when the output is a terminal'\''' # Verifier: the command only guards earlier stale sentences and help text; the pass rests on reading the diff, README, docs, help, and comments. docs/demo.gif still shows account ls without USERNAME.
