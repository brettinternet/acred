---
id: ACRED-124
title: Refuse many passkey requests of a page at once
status: done
type: bug
priority: low
created: 2027-01-01T04:34:30Z
updated: 2027-01-02T03:54:27Z
---

A page that makes very many passkey requests at once keeps a call of acred busy far past the 5 seconds that a page is given.

### Found so far
- By the verifier of ACRED-84, by trying it: `hold` in `internal/fill/passkey.go` refuses the requests of a page one by one, each with a call of its own. With 20,000 of them a call took 5 seconds over CDP and 49 over the extension. Nothing is signed.

### Requirements
- Refuse them all in one operation of `passkey.js`, and have the page's script report no more than what acred needs to tell that there are several.

## Acceptance criteria

- [x] A page with thousands of waiting passkey requests is refused within the time limit of one call, over CDP and the extension
  Evidence: ran c7723d2804b9: bash -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestPasskeyManyRequestsAreRefused\$" ./internal/fill/ 2>&1); code=$?; echo "$out"; test $code = 0 && test "$(echo "$out" | grep -c -- "--- PASS: TestPasskeyManyRequestsAreRefused/")" = 6'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: bash -c 'd=$(git diff 5d5cd84^1 5d5cd84 -- "*_test.go"); test -n "$d" && ! echo "$d" | grep -E "^-func Test|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed ca3d2d7afa56: Read by the supervisor at 2202f8f: the two bullets on one waiting request in docs/design.md against passkey.go and passkey.js.
