---
id: ACRED-139
title: Have the payment cases of the passkey options test pass on the CI runners
status: in-progress
created: 2027-01-01T21:23:50Z
updated: 2027-01-01T21:41:16Z
---

The last CI run on GitHub, 53162479424 on 6582bc6, failed on ubuntu-latest and macos-latest in `task test:browser`, each only in `TestPasskeyOptionsAsTheBrowserReadsThem/cdp` (internal/fill/passkey_browser_test.go). That commit has ACRED-132. In each failed case the browser's own call, without acred in the page, was still waiting after 10 seconds where the test wants an error:

- Ubuntu: get() with `extensions: {payment: {}}` and with `{payment: {isPayment: true}}`, want NotAllowedError; create() with `{payment: {isPayment: true}}`, want NotSupportedError.
- macOS: create() with the platform authenticator and `{payment: {isPayment: true}}`, want NotAllowedError, which the test expects where isUserVerifyingPlatformAuthenticatorAvailable() is true. On a Mac with Touch ID it passes.

Main is red for this alone. The suite was seen to pass with Google Chrome 159.0.8154.112 in a Debian container, so first find what differs: the version on the runner, a feature of Chrome that is on or off there, headless, no Touch ID enrolled, or time.

### To settle

- Whether the browser on a runner really leaves these calls waiting, or needs longer than 10 seconds.
- What tells the two apart in the page or the browser, so that each case is still checked with the one right answer. Not a list of accepted answers, and no skip.
- Whether what acred refuses for payment is still right where the browser does not refuse it.

## Acceptance criteria

- [ ] The cause is shown for Ubuntu and for macOS, from the log of a CI run or from a browser set up alike
- [ ] TestPasskeyOptionsAsTheBrowserReadsThem passes in a browser set up as on the Ubuntu runner, and still on this Mac in Google Chrome and Chromium
- [ ] docs/design.md says how browsers differ on payment passkeys, where what it says now is not the whole of it

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran: mise exec task -- task ci
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
