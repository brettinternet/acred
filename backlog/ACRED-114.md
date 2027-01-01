---
id: ACRED-114
title: Do not name a field that was given again when replacing an account
status: in-progress
type: bug
priority: low
created: 2027-01-01T02:56:40Z
updated: 2027-01-01T03:27:11Z
---

Two small things about the questions of `account add`, found by the last verifier of ACRED-56.

### Found so far
- `account add work --site URL --field tenant=acme2` asks `Everything you do not give again is removed, including the field "tenant"`, and y saves the new `tenant`. True by the rule, but it reads as if it were lost. The same may hold for `--totp-command`.
- `docs/design.md` says that declining exits with status 1 and changes nothing. That holds for a replacement by name. Declining the offer of a second copy goes on to save the second one.

## Acceptance criteria

- [x] The question of account add leaves out what the command line gives again, and docs/design.md says what declining the offer of a second copy does
  Evidence: ran 5933dbc97e2f: sh -c 'mise exec -- go test -count=1 -v -run "^TestAddOffersTheSameUsername$" ./internal/cli | grep -q -- "--- PASS: TestAddOffersTheSameUsername" && grep -q "Of these it leaves out what the command line gives" docs/design.md && grep -q "declining the offer of a second copy goes on to save the second one" docs/design.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 5933dbc97e2f: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 5933dbc97e2f: sh -c 'test "$(git diff --numstat "$(git merge-base main HEAD)" HEAD -- "*_test.go" | awk "{d+=\$2} END {print d+0}")" = 0'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 5933dbc97e2f: Read README, docs, and account add help for statements about the question: only docs/design.md 'Adding an account' describes it, and it is updated to match.
