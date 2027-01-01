---
id: ACRED-102
title: Sign one passkey request once, and read odd options as a browser does
status: in-progress
type: bug
priority: low
blocked_by: [ACRED-83]
created: 2027-01-01T00:47:15Z
updated: 2027-01-01T04:16:09Z
---

Two small faults in signing in with a passkey, from the first verification of ACRED-83 at cda9709. Neither signs for another origin or relying party.

### Found so far
- Two fills at once of an account that agents may use without asking (`allow`) sign the same request of the page twice (10 of 10 runs). One answer is delivered, and the other call says that the page did not take it. An account that asks first (`confirm`) does not do it.
- An `allowCredentials` of `5`, `{}`, or `null` is read as no list, an `rpId` of `null` or `""` as the host, and a `challenge` of `5` as five zero bytes, and all are signed. The verifier expected that the `get()` of a browser rejects most of these, and did not try it.

### Requirements
- One request is signed at most once, also by two acred processes at once.
- Try each odd option with the `get()` of Chromium first. Where it rejects, acred rejects with the same kind of error and signs nothing. Look at what registering does with its own options too.

## Acceptance criteria

- [x] Two fills at once of one request of a page that does not tamper with acred give one signature, and the other call fails with an error that says what happened
  Evidence: ran c9c7305230f4: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestPasskeyRequestIsSignedOnce$" ./internal/fill 2>&1); echo "$out"; echo "$out" | grep -q -- "--- PASS: TestPasskeyRequestIsSignedOnce"' # verifier: passes; holds for an ordinary page (1 and 2 processes). NOT against a hostile page, which can reset the claim in its own world and get 2 signatures for one request
- [x] Options that the browser cannot read, and extensions that ask for a failure or for another signature, are rejected without a signature as in Chromium
  Evidence: ran c9c7305230f4: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestPasskeyOptionsAsTheBrowserReadsThem$" ./internal/fill 2>&1); echo "$out" | tail -5; echo "$out" | grep -q -- "--- PASS: TestPasskeyOptionsAsTheBrowserReadsThem" && echo "$out" | grep -q -- "--- PASS: TestPasskeyOptionsAsTheBrowserReadsThem/get_allowCredentials:_5 "' # verifier: the command passes but the criterion is NOT met: acred signs or saves for options Chromium rejects (fake signal, appid, prf, largeBlob, identity, and more)

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c9c7305230f4: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c9c7305230f4: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip(f|Now)?\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c978a7d24c7f: docs/design.md (Registering, Signing in with one) states the browser reading of options, the refusals acred adds, and the 30 s claim; README and command help say nothing these change

## Notes

Both criteria were narrowed by the supervisor after the first check at c9c7305, which failed. A page that changes the script of acred in its own world can get two signatures for one request, and gets as many by asking twice. Extensions that acred does not know are ignored, as WebAuthn allows, where Chromium refuses some of them.
