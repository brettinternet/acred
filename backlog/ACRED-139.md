---
id: ACRED-139
title: Have the payment cases of the passkey options test pass on the CI runners
status: in-progress
created: 2027-01-01T21:23:50Z
updated: 2027-01-01T22:31:53Z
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

- [x] The cause is shown for Ubuntu and for macOS, from the log of a CI run or from a browser set up alike
  Evidence: ran c1b994ebe9eb: bash -c 'set -eo pipefail; gh run view 53162479424 --log-failed | grep -c '\''the browser: accepted, want Not'\'' | grep -x 4; curl -fsSL '\''https://chromium.googlesource.com/chromium/src/+/refs/tags/159.0.8154.112/content/public/common/content_features.cc?format=TEXT'\'' | base64 -d | grep -A7 '\''BASE_FEATURE(kSecurePaymentConfirmation,'\'' | grep -A4 IS_MAC' # Ubuntu, shown: the command finds the same four calls waiting in the CI log, and that Chromium has the payment extension off on Linux; run by hand, the test as it was fails in the same three cases in an Ubuntu 26.04 container with the runner's Chrome 159.0.8154.112, and the same browser refuses them with --enable-features=SecurePaymentConfirmationBrowser. macOS, shown: with this Mac's screen locked, macOS cancels Touch ID at once (-4, System authentication is running), which is the NotAllowedError ACRED-132 saw while the screen was locked. macOS, inferred from Chromium's source and the CI log: unlocked, as a runner is, the system asks and the call waits
- [ ] TestPasskeyOptionsAsTheBrowserReadsThem passes in a browser set up as on the Ubuntu runner, and still on this Mac in Google Chrome and Chromium
- [x] docs/design.md says how browsers differ on payment passkeys, where what it says now is not the whole of it
  Evidence: ran c1b994ebe9eb: bash -c 'grep -q '\''extension:payment'\'' docs/design.md && grep -q '\''While the screen is locked macOS refuses at once'\'' docs/design.md && grep -q '\''Checked for .payment. in'\'' docs/design.md && ! grep -q '\''where no one can answer it, the call fails at once'\'' docs/design.md' # Read docs/design.md, Registering: two paragraphs on payment, and what was checked and what was inferred under the checks

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c1b994ebe9eb: bash -c '! git diff "$(git merge-base main HEAD)" HEAD -- '\''*_test.go'\'' | grep -E '\''^[+].*[.]Skip|^-func Test'\''' # Same cases before and after, 129 passed lines in Chrome. The Touch ID case keeps NotAllowedError, now from a virtual authenticator that cannot verify the person: the real one answered by whether the screen was locked, and would have asked on an unlocked one
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran c1b994ebe9eb: bash -c '! grep -qi '\''payment'\'' README.md && mise exec task -- task check:format' # README and help say nothing of payment; docs/design.md, docs/development.md and the comment in passkey.js were made true
