---
id: ACRED-130
title: Say whether the form was submitted when the connection is lost
status: in-progress
type: bug
priority: low
created: 2027-01-01T05:38:50Z
updated: 2027-01-01T06:09:59Z
---

Since ACRED-98 and ACRED-122, a fill whose connection is lost says what may be left in the page. Two messages about it are still not right.

### Found so far
- By the worker of ACRED-122, from reading: `unconfirmedSignIn` in `internal/fill/passkey.go` says that its error does not tell what a failed fill says of the page, but `leaves` in `internal/fill/fill.go` adds "; nothing secret was put in the page" to it where the cause wraps `ErrLost`, over CDP and the extension.
- By the supervisor, from reading: a connection that is lost at or after the submit gives `browser_unavailable` without `details.submitted` and without a word on whether the form was submitted, where `page_unresponsive` says so. An agent may sign in a second time.

### Requirements
- ACRED-121 gives the session what is known of the submit (`pressed`, `submitted`). Use that, in the words that it settled.

## Acceptance criteria

- [x] A fill whose connection is lost at or after the submit says whether the form was or may have been submitted
  Evidence: ran e14a6fead612: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser ./internal/fill ./internal/cdp -run '^(TestAfterDetection|TestScriptErrorClears|TestFillConnectionLost|TestConnectionLost)$'
- [x] A passkey sign-in that could not be confirmed says nothing else of the page
  Evidence: ran e14a6fead612: mise exec -- go test -count=1 ./internal/fill -run '^TestSignInWithPasskey$'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e14a6fead612: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e14a6fead612: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e14a6fead612: Read README, docs/ and comments for statements on submitted/lost connection; docs/design.md 'Fill and submit' and 'Transport' updated to e14a6fe behavior; no help text mentions it.
