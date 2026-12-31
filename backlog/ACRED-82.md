---
id: ACRED-82
title: Add a passkey for acred to an account
status: done
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-73]
created: 2026-12-31T19:42:38Z
updated: 2026-12-31T22:40:34Z
---

Let a person add to an account a passkey whose private key acred makes and keeps.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73). An account can hold a passkey only if acred made it, so this comes before signing in with one.

### Decided
The owner decided this on 2026-12-31. acred tells the site that a user was present, and verified where the site requires it, although nobody is there at that moment. Adding the passkey to acred is the consent, as saving a password is, so that an agent can sign in unattended. No question is asked for each use. `docs/design.md` and the help say plainly that the site is told this.

## Acceptance criteria

- [x] A passkey is added to an account over CDP with the two calls of the design, and the test application accepts the registration
  Evidence: ran b1abeef3a457: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestPasskeyRegistration$'\'' ./internal/e2e/'
- [x] The private key is made in acred, kept in the store's secret part, and is in no output, argument, log, tool response, or message to the browser
  Evidence: ran b1abeef3a457: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestRegisterPasskey$'\'' ./internal/fill/ && mise exec go -- go test -count=1 -run NoVerbPrintsAPrivateKey ./internal/passkey/ && env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestPasskeyRegistration$'\'' ./internal/e2e/'
- [x] The origin and the relying party ID are checked against the account before anything is saved or answered
  Evidence: ran b1abeef3a457: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestRelyingPartyID|TestRegisterPasskey|TestPasskeyRegistration)$'\'' ./internal/origin/ ./internal/fill/ ./internal/e2e/'
- [x] A replacement of a passkey is asked about, and no other save drops one without saying so
  Evidence: ran b1abeef3a457: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestNoClientDropsAPasskey|TestPasskeyIsNamedBeforeItIsLost|TestPasskeyRegistration|TestPasskeyAnswerNotConfirmed)$'\'' ./internal/cli/ ./internal/e2e/'
- [x] The result names the algorithm and says when it is classical, and ML-DSA is chosen when the site offers it
  Evidence: ran b1abeef3a457: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestRegisterKeeps.*|TestPasskeyRegistration)$'\'' ./internal/passkey/ ./internal/e2e/'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran b1abeef3a457: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran b1abeef3a457: sh -c 'b=$(git merge-base 1d7eb58 HEAD); test -z "$(git diff --diff-filter=D --name-only $b HEAD)" && test -z "$(git diff --numstat $b HEAD -- "*_test.go" | awk "\$2 != 0")" && test -z "$(git diff $b HEAD -- "*_test.go" | grep "^+.*t[.]Skip")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed b1abeef3a457: Verifier read on b1abeef: docs/design.md Passkeys matches passkey.go and operations.go (registration implemented, sign-in proposed; put-back holds while acred runs, SIGINT/TERM/HUP handled), design.md and tui.md diffs against main remove nothing of main beyond what the feature replaces; tui.md F sentence matches tui/fill.go; development.md matches tsconfig.page.json; README and fill/mcp/tui help describe only implemented behavior

## Notes

From the verification of ACRED-73, to settle here or in ACRED-83: the design does not say that a secure context is required (an --allow-http site passes its checks); it does not name the command that registers, or the relying party ID when the request leaves it out; it does not say when the replacement of get() is removed if the page never calls it; and on an answer built in the page, the inherited toJSON() and getClientExtensionResults() throw TypeError, so acred has to define its own.
