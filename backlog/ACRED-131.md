---
id: ACRED-131
title: Say when an edit drops an account's tokens
status: in-progress
type: bug
priority: low
blocked_by: [ACRED-126, ACRED-49]
created: 2027-01-01T06:14:07Z
updated: 2027-01-01T08:11:06Z
---

An edit says of every value what a save does with it, but not of the account's tokens.

### Found so far
- By the verifier of ACRED-126, from reading: in the terminal UI, where a typed value replaces an account's last command, the tokens that the account names (`--token`) go with it, and no row says so. The same with `e` and with the offer of the existing account.

### Requirements
- "Each row says what a save does with it, so nothing is removed unsaid", as `docs/design.md` has it, holds for tokens too. Show the tokens only where the save removes them, or as the edit in the popup (ACRED-49) does if it shows them. No new helper text.

## Acceptance criteria

- [x] An edit that removes the tokens an account names says so before it is saved, in the terminal UI and, where it can happen there, in the popup
  Evidence: ran 7370cf780550: bash -c 'set -o pipefail; mise exec -- go test ./internal/tui ./internal/cli -count=1 -v -run "^(TestFormSaysRemovedTokens|TestTokenReachesOnlyItsAccountsCommand)$" | grep -c -- "^--- PASS" | grep -x 2 && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser ./internal/e2e -count=1 -v -run "^TestPersonEditsAccount$" | grep -- "^--- PASS: TestPersonEditsAccount"' # TUI: TestFormSaysRemovedTokens (Tokens row, 'removed when saved', only with no command left) and TestTokenReachesOnlyItsAccountsCommand (real client passes the names). Popup cannot remove a command, so no edit there drops tokens: TestPersonEditsAccount keeps it; CHROME_PATH run ran and passed.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7370cf780550: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7370cf780550: bash -c 'set -o pipefail; git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | awk "/^-.*func Test/ || /^[+].*t[.]Skip/ {bad=1} END {exit bad}"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 7370cf780550: bash -c 'grep -q "names them where a save would remove them" docs/design.md && grep -q "a .Tokens. row names them" docs/tui.md' # docs/design.md and docs/tui.md say what the form now does; no command help or README statement changed.
