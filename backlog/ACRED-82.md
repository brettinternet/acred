---
id: ACRED-82
title: Add a passkey for acred to an account
status: in-progress
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-73]
created: 2026-12-31T19:42:38Z
updated: 2026-12-31T22:16:01Z
---

Let a person add to an account a passkey whose private key acred makes and keeps.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73). An account can hold a passkey only if acred made it, so this comes before signing in with one.

### Decided
The owner decided this on 2026-12-31. acred tells the site that a user was present, and verified where the site requires it, although nobody is there at that moment. Adding the passkey to acred is the consent, as saving a password is, so that an agent can sign in unattended. No question is asked for each use. `docs/design.md` and the help say plainly that the site is told this.

## Acceptance criteria

- [x] A passkey is added to an account over CDP with the two calls of the design, and the test application accepts the registration
  Evidence: ran 3b1858ac286e: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestPasskeyRegistration$'\'' ./internal/e2e/'
- [x] The private key is made in acred, kept in the store's secret part, and is in no output, argument, log, tool response, or message to the browser
  Evidence: ran 3b1858ac286e: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestRegisterPasskey$'\'' ./internal/fill/ && mise exec go -- go test -count=1 -run NoVerbPrintsAPrivateKey ./internal/passkey/ && env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^TestPasskeyRegistration$'\'' ./internal/e2e/'
- [x] The origin and the relying party ID are checked against the account before anything is saved or answered
  Evidence: ran 3b1858ac286e: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestRelyingPartyID|TestRegisterPasskey|TestPasskeyRegistration)$'\'' ./internal/origin/ ./internal/fill/ ./internal/e2e/'
- [x] A replacement of a passkey is asked about, and no other save drops one without saying so
  Evidence: ran 3b1858ac286e: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestNoClientDropsAPasskey|TestPasskeyIsNamedBeforeItIsLost|TestPasskeyRegistration|TestPasskeyAnswerNotConfirmed)$'\'' ./internal/cli/ ./internal/e2e/'
- [x] The result names the algorithm and says when it is classical, and ML-DSA is chosen when the site offers it
  Evidence: ran 3b1858ac286e: sh -c 'env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser -run '\''^(TestRegisterKeeps.*|TestPasskeyRegistration)$'\'' ./internal/passkey/ ./internal/e2e/'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 3b1858ac286e: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3b1858ac286e: sh -c 'b=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $b HEAD)" && test -z "$(git diff $b HEAD -- "*_test.go" | grep "^-[^-]")" && test -z "$(git diff $b HEAD -- "*_test.go" | grep "^+.*t[.]Skip")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 0fba7648d786: Read docs/design.md Passkeys after the fix: the rule for an unconfirmed answer and the public suffix sentence match internal/fill/passkey.go and internal/origin/rpid.go; README, docs, and help describe registration as implemented and sign-in with a passkey as proposed or not implemented

## Notes

From the verification of ACRED-73, to settle here or in ACRED-83: the design does not say that a secure context is required (an --allow-http site passes its checks); it does not name the command that registers, or the relying party ID when the request leaves it out; it does not say when the replacement of get() is removed if the page never calls it; and on an answer built in the page, the inherited toJSON() and getClientExtensionResults() throw TypeError, so acred has to define its own.
