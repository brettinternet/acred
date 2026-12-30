---
id: ACRED-21
title: Report blocked submits and clear secrets when the submit script fails
status: done
priority: high
milestone: m1
created: 2026-12-30T20:46:06Z
updated: 2026-12-30T22:08:40Z
---

Found while verifying ACRED-6 (1ab27f9), confirmed by reading internal/fill/fill.go and page.js.

1. A form that browser validation blocks (for example an unchecked required checkbox) fires no submit event. fill sets result.Submitted = true before the submit call and never revisits it, so the result says submitted although nothing was posted. The password is cleared after the timeout.
2. If the submit call throws a script error, fill returns before awaitSecretGone, so the password stays in the page. One trigger is a field named getRootNode or isConnected, which shadows the form property that page.js reads.

## Acceptance criteria

- [x] A submit that browser validation blocks does not report submitted: true, and a browser test covers it
  Evidence: ran 453736c26794: mise exec -- task test:browser # second verification
- [x] A script error from the submit or later calls clears the secret fields before returning, and a test covers it
  Evidence: ran 453736c26794: mise exec go -- go test -count=1 -run 'TestScriptErrorClears|TestAfterDetection' ./internal/fill/ # second verification

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 453736c26794: mise exec -- task ci # second verification
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 453736c26794: sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-([^-]|$)|t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 909a53a9fba3: docs/design.md states the invalid-at-click and prevented-click conditions and both remaining undecidable cases [Confirmed by the independent verifier at fbbdd6a; landed as 453736c267941425c231a4ef325de37d57f8b211, unchanged apart from a rebase.]
