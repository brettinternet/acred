---
id: ACRED-124
title: Refuse many passkey requests of a page at once
status: in-progress
type: bug
priority: low
created: 2027-01-01T04:34:30Z
updated: 2027-01-01T05:20:34Z
---

A page that makes very many passkey requests at once keeps a call of acred busy far past the 5 seconds that a page is given.

### Found so far
- By the verifier of ACRED-84, by trying it: `hold` in `internal/fill/passkey.go` refuses the requests of a page one by one, each with a call of its own. With 20,000 of them a call took 5 seconds over CDP and 49 over the extension. Nothing is signed.

### Requirements
- Refuse them all in one operation of `passkey.js`, and have the page's script report no more than what acred needs to tell that there are several.

## Acceptance criteria

- [x] A page with thousands of waiting passkey requests is refused within the time limit of one call, over CDP and the extension
  Evidence: ran 2202f8fe7456: bash -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestPasskeyManyRequestsAreRefused\$" ./internal/fill/ 2>&1); code=$?; echo "$out"; test $code = 0 && test "$(echo "$out" | grep -c -- "--- PASS: TestPasskeyManyRequestsAreRefused/")" = 6'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 2202f8fe7456: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 2202f8fe7456: bash -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go"); test -n "$d" && ! echo "$d" | grep -E "^-func Test|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 2202f8fe7456: Reviewed README, docs/, help and comments for passkey requests made at once: only the two 'one waiting request' bullets in docs/design.md (Registering, Signing in) and held.refuse's comment spoke of it, and all are updated; no command help or README statement changed
