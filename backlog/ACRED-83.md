---
id: ACRED-83
title: Sign in with an account's passkey
status: in-progress
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-82]
created: 2026-12-31T19:42:41Z
updated: 2027-01-01T01:02:22Z
---

Answer a site's request for a passkey on the account's sites, with a signature made outside the browser.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73).

## Acceptance criteria

- [x] acred fill --only passkey, and the same over MCP, signs in to the test application with the two calls of the design, and the application verifies the signature
  Evidence: ran d94352acbd54: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestPasskeySignIn$'\'' ./internal/e2e/'
- [x] A request from an origin the account does not allow, for another relying party ID, or in a document that replaced the one checked, is not signed
  Evidence: ran d94352acbd54: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestPasskeySignIn|TestSignInWithPasskey)$'\'' ./internal/e2e/ ./internal/fill/'
- [x] No operation returns the private key, and it is never sent to the browser
  Evidence: ran d94352acbd54: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestPasskeySignIn|TestSignInWithPasskey|TestNoVerbPrintsAPrivateKey)$'\'' ./internal/e2e/ ./internal/fill/ ./internal/passkey/'
- [x] The browser's get() is back once the request is answered, aborted, or timed out
  Evidence: ran d94352acbd54: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestPasskeySignIn$'\'' ./internal/e2e/'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran d94352acbd54: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran d94352acbd54: sh -c 'b=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only "$b" HEAD)" && ! git diff "$b" HEAD -- "*_test.go" | grep -E "^(\+.*t\.Skip|\+//go:build|-func Test)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed d94352acbd54: Read README, docs/, CLI and MCP help, and comments for statements the change makes false, and docs/design.md "Signing in with one" and "Renaming an account" against passkey.go after the rebase; compare the change with git diff "$(git merge-base main HEAD)" HEAD
