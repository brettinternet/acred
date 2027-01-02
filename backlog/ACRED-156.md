---
id: ACRED-156
title: Do not answer a late tab menu over another selected account
status: done
created: 2027-01-02T04:22:43Z
updated: 2027-01-02T04:35:00Z
---

Found by the verifier of ACRED-142 at c8d7b5c; older than that change. On the list of the terminal UI, f on one account and then a move to another before the fill finds several tabs: the menu of tabs comes up for the first account while the second is selected, and enter, which opens an account on the list since ACRED-142, fills the first. filled in internal/tui/fill.go.

## Acceptance criteria

- [x] After the selection has moved, enter never fills the account that was left without the menu saying plainly which account it is for
  Evidence: ran f12c39f7a46d: mise exec go -- go test ./internal/tui -count=1 -run TestLateTabMenuIsNotAnsweredFromAnotherAccount/another_selected # fixed with ACRED-142 by 18529eb

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran f12c39f7a46d: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran f12c39f7a46d: sh -c '! git diff 2113d85^1 2113d85 -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran f12c39f7a46d: grep -q 'If another account was selected or opened meanwhile, the error is shown instead' docs/tui.md # docs/tui.md says what a late menu does
