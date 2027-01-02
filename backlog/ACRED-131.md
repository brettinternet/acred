---
id: ACRED-131
title: Say when an edit drops an account's tokens
status: done
type: bug
priority: low
blocked_by: [ACRED-126, ACRED-49]
created: 2027-01-01T06:14:07Z
updated: 2027-01-02T04:09:12Z
---

An edit says of every value what a save does with it, but not of the account's tokens.

### Found so far
- By the verifier of ACRED-126, from reading: in the terminal UI, where a typed value replaces an account's last command, the tokens that the account names (`--token`) go with it, and no row says so. The same with `e` and with the offer of the existing account.

### Requirements
- "Each row says what a save does with it, so nothing is removed unsaid", as `docs/design.md` has it, holds for tokens too. Show the tokens only where the save removes them, or as the edit in the popup (ACRED-49) does if it shows them. No new helper text.

## Acceptance criteria

- [x] An edit that removes the tokens an account names says so before it is saved, in the terminal UI and, where it can happen there, in the popup
  Evidence: ran c7723d2804b9: sh -c 'out=$(mise exec -- go test ./internal/tui ./internal/cli -count=1 -v -run "^(TestFormSaysRemovedTokens|TestTokenReachesOnlyItsAccountsCommand)\$" 2>&1); code=$?; echo "$out"; test $code = 0 && test "$(echo "$out" | grep -c -- "^--- PASS")" = 2'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: sh -c 'd=$(git diff 52f4e5a^1 52f4e5a -- "*_test.go"); test -n "$d" && ! echo "$d" | grep -E "^-func Test|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 0cec72580cb9: bash -c 'grep -q "names them where a save would remove them" docs/design.md && grep -q "a .Tokens. row names them" docs/tui.md' # docs/design.md and docs/tui.md say what the form now does; no command help or README statement changed.
