---
id: ACRED-84
title: Use passkeys through the extension
status: in-progress
type: feature
priority: low
labels: [security]
blocked_by: [ACRED-83]
created: 2026-12-31T19:42:41Z
updated: 2027-01-01T04:52:43Z
---

Add and use an account's passkey in a browser reached through the extension.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73). A MAIN world script, shipped as a file, does it with no new permission.

## Acceptance criteria

- [x] A passkey is added and signs in to the test application through the extension transport, with no new permission in the manifest
  Evidence: ran 7119a50e318e: sh -c 'git diff --quiet "$(git merge-base main HEAD)" HEAD -- extension/manifest.json && out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -v -tags browser ./internal/e2e -run "TestPasskey(Registration|SignIn)\$" 2>&1) && echo "$out" | grep -q -- "--- PASS: TestPasskeyRegistration/extension" && echo "$out" | grep -q -- "--- PASS: TestPasskeySignIn/extension"'
- [x] The refusals of the CDP transport hold, and the extension answers only in the document that was checked
  Evidence: ran 7119a50e318e: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec -- go test -count=1 -v -tags browser ./internal/e2e -run "TestPasskey|TestPageWords" 2>&1 && mise exec -- go test -count=1 -v -tags browser ./internal/fill -run "TestPasskeyOptions|TestPasskeyRequestIsSignedOnce" 2>&1) && ! echo "$out" | grep -q -- "--- SKIP" && for t in Registration SignIn Document Successor AnswerNotConfirmed OptionsAsTheBrowserReadsThem RequestIsSignedOnce; do echo "$out" | grep -q -- "--- PASS: TestPasskey$t/extension" || exit 1; done && echo "$out" | grep -q -- "--- PASS: TestPageWordsStayOutOfExtensionErrors"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7119a50e318e: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7119a50e318e: sh -c 'b=$(git merge-base main HEAD); names() { git grep -hoE "^func Test[A-Za-z0-9_]+" "$1" -- "*_test.go" | sed "s/.*func //" | sort; }; gone=$(names "$b" | while read -r n; do names HEAD | grep -qx "$n" || echo "$n"; done); test -z "$gone" && ! git diff "$b" HEAD -- "*_test.go" | grep -E "^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 7119a50e318e: docs/design.md (Passkeys, The script in the page's world incl. claims and cyclic replies, Browser extension, Verification, Not done) and docs/development.md describe what is implemented, on main with ACRED-102; popup and terminal UI offer no passkeys and design.md says so
