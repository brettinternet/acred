---
id: ACRED-86
title: Stop the end-to-end secret check from failing by chance
status: done
type: bug
priority: low
labels: [tooling]
created: 2026-12-31T20:45:31Z
updated: 2026-12-31T21:28:22Z
---

The tests can fail when a TOTP code happens to occur in a target ID.

### Found so far
- `noSecrets` in `internal/e2e/harness_test.go` looks for the codes of 13 periods as plain substrings of an answer, and the answer holds a target ID of 32 hex digits. The worker of ACRED-80 saw `TestAppPages/identifier_first` fail for this once.
- The worker of ACRED-68 saw another failure in `internal/e2e` in a full `task test:browser`, and lost its name. It did not come back in 5 full runs with logs. Whether it was the same is not known.

### Requirements
- Keep the check as strict as it is for real leaks: a code in any other place of an answer still fails.

## Acceptance criteria

- [x] An answer whose target ID holds the digits of a current code passes, and the same code anywhere else in the answer fails
  Evidence: ran 8be0ad19e6de: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser ./internal/e2e -run '^TestSecretCheck$' -count=1 -v # round 2 verifier run

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 8be0ad19e6de: mise exec -- task ci # round 2 verifier run
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 8be0ad19e6de: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && test -n "$d" && ! printf "%s\n" "$d" | grep -E "^-func Test|^\+.*\.Skip" && GOOS=linux CGO_ENABLED=0 mise exec -- go vet -tags browser,compiled,handcheck ./... && CGO_ENABLED=0 mise exec -- go vet -tags browser,compiled,handcheck ./... && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task test:browser && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task test:compiled'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 8be0ad19e6de: sh -c 'files=$(git diff --name-only main...HEAD) && test -n "$files" && ! printf "%s\n" "$files" | grep -Ev "^internal/e2e/[^/]+_test\.go$"' # round 2 verifier run
