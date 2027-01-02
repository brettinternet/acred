---
id: ACRED-114
title: Do not name a field that was given again when replacing an account
status: done
type: bug
priority: low
created: 2027-01-01T02:56:40Z
updated: 2027-01-02T03:37:07Z
---

Two small things about the questions of `account add`, found by the last verifier of ACRED-56.

### Found so far
- `account add work --site URL --field tenant=acme2` asks `Everything you do not give again is removed, including the field "tenant"`, and y saves the new `tenant`. True by the rule, but it reads as if it were lost. The same may hold for `--totp-command`.
- `docs/design.md` says that declining exits with status 1 and changes nothing. That holds for a replacement by name. Declining the offer of a second copy goes on to save the second one.

## Acceptance criteria

- [x] The question of account add leaves out what the command line gives again, and docs/design.md says what declining the offer of a second copy does
  Evidence: ran cefc2e503962: sh -c 'mise exec -- go test -count=1 -v -run "^TestAddOffersTheSameUsername$" ./internal/cli | grep -q -- "--- PASS: TestAddOffersTheSameUsername" && grep -q "Of these it leaves out what the command line gives" docs/design.md && grep -q "declining the offer of a second copy goes on to save the second one" docs/design.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: sh -c 'd=$(git diff c75edb1^1 c75edb1 -- "*_test.go") && test -n "$d" && ! printf "%s\n" "$d" | grep -qE "^-([^-]|$)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed cefc2e503962: Read by the supervisor: the changed paragraph of docs/design.md matches replaceQuestion and what declining each question does.
