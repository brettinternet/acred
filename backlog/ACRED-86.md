---
id: ACRED-86
title: Stop the end-to-end secret check from failing by chance
status: in-progress
type: bug
priority: low
labels: [tooling]
created: 2026-12-31T20:45:31Z
updated: 2026-12-31T20:51:10Z
---

The tests can fail when a TOTP code happens to occur in a target ID.

### Found so far
- `noSecrets` in `internal/e2e/harness_test.go` looks for the codes of 13 periods as plain substrings of an answer, and the answer holds a target ID of 32 hex digits. The worker of ACRED-80 saw `TestAppPages/identifier_first` fail for this once.
- The worker of ACRED-68 saw another failure in `internal/e2e` in a full `task test:browser`, and lost its name. It did not come back in 5 full runs with logs. Whether it was the same is not known.

### Requirements
- Keep the check as strict as it is for real leaks: a code in any other place of an answer still fails.

## Acceptance criteria

- [x] An answer whose target ID holds the digits of a current code passes, and the same code anywhere else in the answer fails
  Evidence: ran e49c0689219d: mise exec -- go test -tags browser ./internal/e2e -run '^TestSecretCheck$' -count=1 -v # TestSecretCheck: codes inside a target ID pass, the same code elsewhere fails; full test:browser and test:compiled passed

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e49c0689219d: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e49c0689219d: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip"' # No Test func removed and no skip added. noSecrets moved to secrets_test.go; its only narrowing is emptying target ID values, which the item asks for
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e49c0689219d: Test-only change: git diff from merge-base touches internal/e2e/*_test.go only; no README, docs, help, or design contract changed or made false
