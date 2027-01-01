---
id: ACRED-132
title: Have the passkey options test pass in Google Chrome on a Mac
status: todo
type: bug
priority: low
labels: [tests]
created: 2027-01-01T12:03:06Z
updated: 2027-01-01T12:03:06Z
---

`task test:browser` fails on a Mac with the installed Google Chrome 159.0.8154.113 and passes with Chromium 159.0.8154.107.

`TestPasskeyOptionsAsTheBrowserReadsThem/cdp` in `internal/fill/passkey_browser_test.go` has one case that ends otherwise: `create()` with `authenticatorSelection: {authenticatorAttachment: "platform", residentKey: "required", userVerification: "required"}` and `extensions: {payment: {isPayment: true}}`. The test expects the browser to accept it, and Chrome ends it with `NotAllowedError`. This is the browser's own answer, without acred in the page. It fails on main, each time it was run.

`docs/design.md` says that the suite passed with Google Chrome 159.0.8154.112 in a Debian container, so the cause may be the version, the platform, or the authenticators of this Mac. Not looked into.

### To settle
- Why Chrome refuses it here, and whether what acred does with a payment passkey should change for it.
- If it is the browser's own difference, the test says which browser does which, and still checks the case in both.

## Acceptance criteria

- [ ] task test:browser passes on a Mac with CHROME_PATH unset and Google Chrome installed, and with Chromium
- [ ] docs/design.md says how the browsers differ on a payment passkey, if they do

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
