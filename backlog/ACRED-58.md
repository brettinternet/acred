---
id: ACRED-58
title: Show what agents signed in to and were refused
status: done
type: feature
priority: medium
labels: [security, cli, mcp, extension]
parent: ACRED-51
blocked_by: [ACRED-53, ACRED-41, ACRED-46]
files: [internal/activity/, internal/cli/, internal/tui/, extension/, docs/]
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T08:28:03Z
---

Keep a short record of sign-ins, refusals, and changes, and show it to the person.

### Intent
When an agent signs in, nothing tells the person, and when it is refused, only the agent hears why. The usual fix is to add an account or a site, which is a click away if the person knows about it.

### Decided
- One file on this machine, `$XDG_STATE_HOME/acred/activity.jsonl`, else `~/.local/state/acred/activity.jsonl`, with mode 0600. It keeps the last 1000 entries.
- An entry has the time, the client, the operation, the account's name, the origin, the names of the fields, and the result's code. **Never** a value, a username, a path or query of a URL, or a page's title.
- It is a convenience and not an audit log: an agent with a shell can change it.

### Found so far
- Every client goes through `operations` in `internal/cli/operations.go`, so that is where to record. Record after the operation has ended, whatever the outcome.
- `ServerSession.InitializeParams()` of the MCP SDK has the name that the client gives itself, such as `claude-code`. It is only a claim, and it is text from outside: limit its length and escape it before it is drawn.
- `no_matching_account` has no origin when the fill named no tab and several are open. Record the origin only if one tab was named or only one was open.
- `RedactURL` in `internal/fill` is for URLs. Here `origin.Normalize` gives all that is wanted.
- Several processes write at once. One `write` of a short line to a file opened with `O_APPEND` keeps lines whole. Shorten the file under a lock and by renaming.

### Requirements
- A failure to record never fails or delays the operation. `acred doctor` reports a file that cannot be written.
- Recorded: fills, saves, renames, removals, and showing and copying a value, by any client. Listing is not. An import, a backup, a restore, and an export are one entry each, with the number of accounts and no names, so that an import does not fill the record with saves. Whichever of this item and theirs (ACRED-64, ACRED-76, ACRED-77) is done second builds it.
- `acred activity`, newest first, with `--json`. There is no MCP tool for it.
- **Terminal UI:** `l` opens it, with the same columns, and `/` filters. `enter` on a refusal opens what fixes it: the form for a new account with the site filled in, or the account.
- **Popup:** when an agent was refused on this site in the last 10 minutes, one line says so with the reason, and "Add account" or "Open". It goes after a successful sign-in there.
- An account that was renamed or removed keeps its old name in old entries.
- `docs/design.md` says what is recorded, where, and that it shows which sites a person uses to whoever can read their files.

### Tests
- A fill, a refusal, and a save with recognizable secrets, usernames, and a URL with a query: none of them is in the file.
- With the directory not writable, a fill succeeds.
- Many writers at once, with the file at its limit, leave only whole lines.

### Out of scope
Notifications of the operating system, sending the record anywhere, and a setting to turn it off.

## Acceptance criteria

- [x] acred activity, the terminal UI, and the popup show recent sign-ins and refusals with the client, account, site, and result
  Evidence: ran 88bf8958fe0e: sh -c 'mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run "TestPopupSaysThatAnAgentWasRefused|TestPopupAddsAHost" | grep -c -e "^--- PASS" | grep -qx 2 && mise exec -- go test -count=1 ./internal/cli ./internal/tui -run "TestActivity|TestRefusedOn|TestEnterOnARefusal"'
- [x] A refusal leads to the form that fixes it, with the site filled in
  Evidence: ran 88bf8958fe0e: sh -c 'mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run "TestPopupSaysThatAnAgentWasRefused|TestPopupAddsAHost" | grep -c -e "^--- PASS" | grep -qx 2 && mise exec -- go test -count=1 ./internal/cli ./internal/tui -run "TestActivity|TestRefusedOn|TestEnterOnARefusal"'
- [x] The file holds no value, username, URL path, or title, is readable by its owner only, and stays at 1000 entries
  Evidence: ran 88bf8958fe0e: mise exec -- go test -count=1 ./internal/activity ./internal/cli -run 'TestManyWritersAtTheLimit|TestActivityHoldsNoValue'
- [x] An operation succeeds when nothing can be recorded, and acred doctor says so
  Evidence: ran 88bf8958fe0e: mise exec -- go test -count=1 -v ./internal/cli -run TestActivityThatCannotBeRecorded
- [x] docs/design.md says what is recorded and that an agent with a shell can change it
  Evidence: ran 88bf8958fe0e: sh -c 'grep -q "^## Activity" docs/design.md && grep -q "whoever can write the file, such as an agent with a shell, can change" docs/design.md && grep -q "It never has a value, a username" docs/design.md && grep -qF "An import, a backup, a restore, and an [export](#export) are one entry each" docs/design.md && grep -q "declined or had nothing to do records none" docs/design.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 88bf8958fe0e: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 88bf8958fe0e: sh -c 'b="$(git merge-base main HEAD)"; ! git diff "$b" -- "*_test.go" | grep -qE "^-func Test|^\+.*t\.Skip" && test -z "$(git diff --diff-filter=D --name-only "$b" -- "*_test.go")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 88bf8958fe0e: Read by independent checkers at 579693a and 6bd7318; what they found false was mended, and the supervisor read those sentences against the code at 55c7f2b.
