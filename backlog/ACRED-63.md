---
id: ACRED-63
title: Pick 1Password and Bitwarden items from a list
status: done
type: feature
priority: low
labels: [cli, security]
parent: ACRED-51
blocked_by: [ACRED-46]
files: [internal/tui/, internal/cli/, internal/managers/, docs/]
created: 2026-12-31T18:05:40Z
updated: 2027-01-01T06:34:50Z
---

In the terminal UI, make an account from an item of 1Password or Bitwarden by choosing it from a list.

### Intent
acred can take its values from another manager through commands, such as `op read "op://Work/GitHub/password"`. Writing three of those by hand, with the right names of vaults and fields, is the hardest part of setting acred up. The values stay in the other manager, so a password that is changed there is right here too.

### Decided
- The result is an ordinary account with commands. Nothing new is stored, and nothing keeps the two in step.
- 1Password through `op`, and Bitwarden through `bw`. No others until someone asks.
- In the terminal UI only, since only accounts made at the terminal may hold commands.

### To check first
From memory, and not tried. Check each against the installed version and write down what was found.
- `op item list --categories Login --format json` gives titles, IDs, vaults, usernames, and URLs, and no passwords.
- `op read "op://<vault-id>/<item-id>/password"` works with IDs, which have no spaces and survive a rename. A TOTP code is the field with `?attribute=otp`.
- `bw list items` gives **whole items, passwords included**. Decode only the ID, name, username, and URIs, and drop the rest at once. `bw get password <id>` and `bw get totp <id>` print one value.
- `bw` needs `BW_SESSION`. An MCP server that an agent started may not have it, and a fill then fails with `source_failed`.

### Requirements
- In the form for a new account, `ctrl+t` on any value offers "From 1Password…" and "From Bitwarden…", for those whose command is installed. The list filters as the person types.
- Choosing an item fills in the name, its sites, and a command each for the username, the password, and the TOTP code, for what the item has. The person sees all of it before saving.
- Sites go through the same check as typed ones. One that is refused is left out, and the form says how many were.
- IDs go into a command only if they have nothing but letters, digits, `-`, and `_`, since the command is run by a shell.
- If the other manager is locked, say so, with the command that unlocks it. Its error text is not shown, since it can hold anything.
- The item is not read again to list accounts, and no value is fetched until a fill.

### Tests
- With a stand-in for each command: the account that results, an item without a TOTP secret, an ID with a quote or `$(`, and a locked manager.
- A password in the output of `bw list items` is in no view, error, or log.

### Out of scope
Importing values, keeping accounts in step, the extension, and choosing fields other than these three.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] Choosing an item from the list makes an account that signs in with values from 1Password or Bitwarden, without typing a command
  Evidence: ran c138b80caf69: mise exec -- go test ./internal/cli -run '^TestTUIMakesAnAccountFromAnItem$' -count=1
- [x] Nothing of the item but its name, sites, username, and ID is kept while listing, and no value is stored in acred
  Evidence: ran c138b80caf69: mise exec -- go test ./internal/cli -run '^(TestManagerListingKeepsNoValue|TestTUIMakesAnAccountFromAnItem)$' -count=1
- [x] No text from an item can change what the shell runs
  Evidence: ran c138b80caf69: mise exec -- go test ./internal/cli -run '^TestManagerIDsThatAreNotPlain$' -count=1
- [x] A manager that is missing is not offered, and one that is locked is explained
  Evidence: ran c138b80caf69: mise exec -- go test ./internal/cli -run '^TestManagerListingKeepsNoValue$' -count=1

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c138b80caf69: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c138b80caf69: sh -c 'base=$(git merge-base main HEAD) && test -z "$(git diff --diff-filter=D --name-only "$base" HEAD)" && ! git diff "$base" HEAD -- "*_test.go" | grep -E "^-([^-]|$)|\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c138b80caf69: Judged by the verifier at 2815458, whose one finding (an item without a name over a typed one) is fixed in the commit after it; README, docs/tui.md, and Choosing an item in docs/design.md read by the supervisor against managers.go and pick.go. Not tried with a real op or bw, which is a check by hand under ACRED-51.
