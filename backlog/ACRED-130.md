---
id: ACRED-130
title: Say whether the form was submitted when the connection is lost
status: done
type: bug
priority: low
created: 2027-01-01T05:38:50Z
updated: 2027-01-02T05:56:32Z
---

Since ACRED-98 and ACRED-122, a fill whose connection is lost says what may be left in the page. Two messages about it are still not right.

### Found so far
- By the worker of ACRED-122, from reading: `unconfirmedSignIn` in `internal/fill/passkey.go` says that its error does not tell what a failed fill says of the page, but `leaves` in `internal/fill/fill.go` adds "; nothing secret was put in the page" to it where the cause wraps `ErrLost`, over CDP and the extension.
- By the supervisor, from reading: a connection that is lost at or after the submit gives `browser_unavailable` without `details.submitted` and without a word on whether the form was submitted, where `page_unresponsive` says so. An agent may sign in a second time.

### Requirements
- ACRED-121 gives the session what is known of the submit (`pressed`, `submitted`). Use that, in the words that it settled.

## Acceptance criteria

- [x] A fill whose connection is lost at or after the submit says whether the form was or may have been submitted
  Evidence: ran 72affa85ff59: bash -c 'set -o pipefail; CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v ./internal/fill -run "^(TestAfterDetection|TestScriptErrorClears|TestConnectionLost)$" | grep -c "^--- PASS" | grep -qx 3'
- [x] A passkey sign-in that could not be confirmed says nothing else of the page
  Evidence: ran c7723d2804b9: mise exec -- go test -count=1 ./internal/fill -run '^TestSignInWithPasskey$' -v

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran a91614e74250: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed a91614e74250: Read by the supervisor: Fill and submit and Transport in docs/design.md against leaves and withheld in fill.go.
