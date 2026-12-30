---
id: ACRED-22
title: Keep earlier prompt answers out of the password and TOTP prompts
status: in-progress
priority: high
milestone: m1
created: 2026-12-30T21:09:42Z
updated: 2026-12-30T22:09:48Z
---

Found while verifying ACRED-8 (239c9b7).

1. internal/cli/prompt.go leaves golang.org/x/term line history on. At the password prompt of `acred account add`, Up then Enter recalls the previous answer (the username, or "y") and saves it as the password with no sign that anything went wrong. The verifier reproduced it: the stored password was the username. Nothing leaks, but the account is wrong.
2. docs/design.md says a failure without --json prints its code and details. Usage errors and generic errors print only the message, and the generic "error" code is not in the documented list. Make the code and the document agree.

## Acceptance criteria

- [x] Up and Down at the username, password, TOTP, and confirmation prompts never recall an earlier answer, and a test covers it
  Evidence: ran 1595430252bc: mise exec -- go test ./internal/cli -run TestPromptsRecallNoEarlierAnswer -count=1
- [x] docs/design.md matches what usage and generic failures print with and without --json
  Evidence: ran 1595430252bc: sh -c 'rg -qF "usage error or generic failure prints only the message" docs/design.md && mise exec -- go run ./cmd/acred version extra 2>&1 | rg -qx "acred: version takes no arguments" && mise exec -- go run ./cmd/acred --json version extra 2>/dev/null | rg -qF usage' # Doc changed, not code. Command checks the doc sentence and usage output with and without --json; generic error message-only output is writeError in internal/cli/root.go (code usage or error), code "error" from payloadOf.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 1595430252bc: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 1595430252bc: git diff --exit-code --diff-filter=DMR main...HEAD -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 1595430252bc: mise exec -- task check:format # Reviewed diff: only docs/design.md failure paragraph changed, matching root.go; no help or README text concerns prompt history.
