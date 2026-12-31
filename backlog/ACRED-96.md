---
id: ACRED-96
title: Fix a race in the browser tests that read a stored account
status: done
type: bug
priority: low
labels: [ci]
created: 2026-12-31T23:10:52Z
updated: 2026-12-31T23:25:02Z
---

`stored` in `internal/e2e/account_test.go` looks an account up and then reveals it. If the extension removes or replaces the account in between, `Reveal` fails and so does the test.

### Found so far
- Seen once by the worker of ACRED-88 in `TestUnexpectedFailure`, as `no account "made"`; three runs alone passed. Several browser runs shared the machine.
- An account that is gone at the second read is gone, and one that was replaced has to be read again.

## Acceptance criteria

- [x] A test that polls stored() while the account is removed or replaced does not fail for it, and still fails for any other error of the store
  Evidence: ran 69356081f801: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -run '^(TestPersonChangesAccounts|TestPersonAddsFields|TestUnexpectedFailure|TestChangeOutlivesItsPopup|TestFormInAWindow|TestWorkerChangesNothingUnconfirmed)$' ./internal/e2e # the tests that poll stored(); the race itself was shown by the verifier at 6935608 with a probe that is not in the repository: main fails each case, this passes, and faults of the store still fail

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 69356081f801: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 69356081f801: sh -c 'base="$(git merge-base main HEAD)"; test -z "$(git diff --diff-filter=D --name-only "$base" HEAD)" && ! git diff -U0 "$base" HEAD -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 69356081f801: sh -c 'test -z "$(git diff --name-only "$(git merge-base main HEAD)" HEAD | grep -v "_test\.go$")"'
