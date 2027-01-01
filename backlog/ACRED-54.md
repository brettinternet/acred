---
id: ACRED-54
title: Rename an account
status: done
type: feature
priority: high
labels: [cli, security]
parent: ACRED-51
blocked_by: [ACRED-53]
files:
  - internal/vault/
  - internal/cli/
  - internal/totp/
  - internal/confirm/
  - docs/
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T00:29:02Z
---

Rename an account without entering its secrets again.

### Intent
A name is suggested from the site, so the first GitHub account is `github` and the second is `github-2`. Once a person has both, they want `work` and `personal`. Today that means deleting the account and typing everything again, the TOTP secret included.

### Found so far
- The alias is the key of an item in every store, so a rename is a `Put` under the new alias and a `Delete` of the old one, both under `Store.Lock`. Write first: if the second step fails, there are two accounts and none is lost.
- The file store seals the alias into the item, so the item must be encoded again and not copied.
- `Queue.dir` in `internal/totp/queue.go` keeps the markers of used codes under the hash of the alias. Under a new name the same code could be given out twice in one period. Move the directory as part of the rename.
- A fill that is running holds the old alias. `Service.Reveal` reads the account again, and refuses if it is gone, so nothing is filled under a name that no longer exists.
- `vault.ValidateNewAlias` and `aliasRules` are the rules for a name.

### Requirements
- `acred account edit <name> --name <new>`. A name that is taken is refused, and nothing changes. A change of only upper and lower case is a rename like any other.
- Everything else stays: values, commands, sites, `created_via`, the setting for agents, and `http` sites.
- `operations` has the rename as one operation, so that ACRED-46 and ACRED-49 can offer the name as a field of their forms. In the extension it takes the approval of a save, and the line is `rename the account "github" to "work"`.
- The operation takes the `saved_at` that the client was shown, and refuses if the account changed since.
- The MCP server cannot rename.
- An error of the second step says that both names exist and which to remove.

### Tests
- A renamed account keeps its password, TOTP secret, both kinds of named field, a command, and its setting for agents.
- With the in-memory and the file store: a name that is taken is refused, and both accounts are as they were.
- After a rename, a code of the current period is not given out again.

### Out of scope
Keeping the old name as an alias, and renaming a named field.

## Acceptance criteria

- [x] acred account edit github --name work renames the account, and it signs in under the new name with everything it had
  Evidence: ran d6a4c09e33d3: mise exec -- go test -count=1 ./internal/cli -run TestRenameKeepsTheAccount
- [x] A name that is taken or breaks the rules is refused, and changes nothing
  Evidence: ran d6a4c09e33d3: mise exec -- go test -count=1 ./internal/cli -run TestRenameRefused
- [x] A one-time code used under the old name is not given out again under the new one
  Evidence: ran d6a4c09e33d3: mise exec -- go test -count=1 ./internal/cli -run 'TestRenameGivesNoCodeAgain|TestRenameDuringAFill'
- [x] A rename that fails halfway loses no account and says what is left
  Evidence: ran d6a4c09e33d3: mise exec -- go test -count=1 ./internal/cli -run TestRenameFailingHalfway

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran d6a4c09e33d3: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran d6a4c09e33d3: sh -c 'base="$(git merge-base main HEAD)"; test -z "$(git diff --diff-filter=D --name-only "$base" HEAD -- "*_test.go")" && test -z "$(git diff "$base" HEAD -- "*_test.go" | grep -E "^-[^-]|^\+.*\.Skip")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed d6a4c09e33d3: Independent check: ran fills with a password command, a TOTP command, an approval, and a turn wait across a rename against the design.md sentences; a half-finished rename with --store file; a same-name rename; searched README, docs, and help for the old statements.
