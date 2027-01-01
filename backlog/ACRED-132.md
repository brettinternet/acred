---
id: ACRED-132
title: Have the passkey options test pass in Google Chrome on a Mac
status: in-progress
type: bug
priority: low
labels: [tests]
created: 2027-01-01T12:03:06Z
updated: 2027-01-01T12:33:46Z
---

`task test:browser` fails on a Mac with the installed Google Chrome 159.0.8154.113 and passes with Chromium 159.0.8154.107.

`TestPasskeyOptionsAsTheBrowserReadsThem/cdp` in `internal/fill/passkey_browser_test.go` has one case that ends otherwise: `create()` with `authenticatorSelection: {authenticatorAttachment: "platform", residentKey: "required", userVerification: "required"}` and `extensions: {payment: {isPayment: true}}`. The test expects the browser to accept it, and Chrome ends it with `NotAllowedError`. This is the browser's own answer, without acred in the page. It fails on main, each time it was run.

`docs/design.md` says that the suite passed with Google Chrome 159.0.8154.112 in a Debian container, so the cause may be the version, the platform, or the authenticators of this Mac. Not looked into.

### To settle
- Why Chrome refuses it here, and whether what acred does with a payment passkey should change for it.
- If it is the browser's own difference, the test says which browser does which, and still checks the case in both.

## Acceptance criteria

- [x] task test:browser passes on a Mac with CHROME_PATH unset and Google Chrome installed, and with Chromium
  Evidence: ran 8e3142f9d808: sh -c 'env -u CHROME_PATH mise exec -- task test:browser && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task test:browser'
- [x] docs/design.md says how the browsers differ on a payment passkey, if they do
  Evidence: ran 8e3142f9d808: rg -n 'Browsers differ on a payment passkey' docs/design.md

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 8e3142f9d808: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 8e3142f9d808: git diff main -- internal/fill/passkey_browser_test.go: the one case is still asserted in both browsers, native answer chosen by isUserVerifyingPlatformAuthenticatorAvailable() (true: NotAllowedError, false: accepted) and acred's answer NotSupportedError with nothing signed; nothing deleted or skipped
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 8e3142f9d808: docs/design.md states the measured browser difference and the macOS Chrome run; no behavior or command changed, so README and help are untouched
