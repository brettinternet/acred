---
id: ACRED-60
title: Scan a TOTP QR code from the page
status: in-progress
type: feature
priority: low
labels: [extension, totp, security]
parent: ACRED-51
blocked_by: [ACRED-49]
files: [extension/, internal/e2e/, docs/]
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T09:11:58Z
---

Read the QR code that a site shows when a person turns on two-factor sign-in, and put it in the account's form.

### Intent
Sites show a QR code and hide the text behind "Can't scan it?", if they have it at all. A person at a computer has nothing to scan with.

### Found so far
- Chrome 159 on macOS has `BarcodeDetector` and lists `qr_code` among its formats, as tried in a page on 2026-12-31. It is documented as missing on some systems, so ask `getSupportedFormats()` and do not assume. No library is needed.
- Not tried: `BarcodeDetector` in a page of the extension.
- `chrome.tabs.captureVisibleTab` gives a picture of what is on the screen. The click on the toolbar button should allow it through `activeTab`. Check that it does, and whether it still works from "Open in window".
- The host already takes an `otpauth://` URI and refuses types and values that it does not support.

### Decided
- Take a picture of the visible part of the tab. Do not look through the page's images: what counts is what the person sees.
- The picture and the text are secrets. They stay in the popup's memory, and are dropped once the input is filled.

### Requirements
- The form has "Scan" beside the TOTP secret, only where the browser can read QR codes.
- Exactly one code that starts with `otpauth://totp/` is put into the input as if it was pasted: masked, and with "Show". Other QR codes on the page are ignored.
- None: "No QR code in view." Several different ones: "More than one QR code in view." Neither repeats what was read.
- Nothing is saved by scanning. The person saves, and then the popup can fill the code that the site asks for to finish.
- `docs/design.md` no longer lists capturing a TOTP secret as deferred, and says that a page decides what its QR code holds.

### Tests
- In the browser: a page with one code, with none, with two, and with one that is no `otpauth://` URI.
- After a scan the secret is in no address, storage, or state that the worker keeps.

### Out of scope
Scanning with a camera or from a file, codes that move several accounts at once (`otpauth-migration://`), a library for systems without `BarcodeDetector`, and agents.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] With the site's QR code in view, Scan fills the TOTP secret, and the saved account signs in with codes from it
  Evidence: ran 65e2bb32e789: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestPersonScans(TOTP|InAWindow|AQRCode)$" ./internal/e2e/ | tee /dev/stderr | grep -c -- "^--- PASS: TestPersonScans" | grep -qx 3'
- [x] With no code, or several, the form says so and is not changed
  Evidence: ran 65e2bb32e789: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestPersonScansTOTP$" ./internal/e2e/ | tee /dev/stderr | grep -q -- "^--- PASS: TestPersonScansTOTP"'
- [x] Scan is left out where the browser cannot read QR codes
  Evidence: ran 65e2bb32e789: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestScanIsLeftOut$" ./internal/e2e/ | tee /dev/stderr | grep -q -- "^--- PASS: TestScanIsLeftOut"'
- [x] The picture and what was read leave memory with the form, and are never sent, logged, or stored
  Evidence: ran 65e2bb32e789: sh -c '! grep -nE "sendMessage|storage|console|connect|fetch|postMessage" extension/scan.ts && test "$(grep -c "codes(" extension/form.ts)" = 1 && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestPersonScans(TOTP|InAWindow)$" ./internal/e2e/ | tee /dev/stderr | grep -c -- "^--- PASS: TestPersonScans" | grep -qx 2' # Tests assert the URI and secret are in no address, storage, or worker state, and the form is emptied on leaving; scan.ts has no message, storage, or log call, and form.ts's Scan press is its only caller.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 65e2bb32e789: mise exec -- bl heartbeat --session sup-01a2cd58-acred-60 -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 65e2bb32e789: sh -c 'test -z "$(git diff --diff-filter=D --name-only "$(git merge-base main HEAD)" HEAD)" && ! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test"' # No test removed; popup_test.go's Tab count to Save now starts at the TOTP input, past Scan, and keeps its assertions. The one new t.Skip is the real-QR test where the browser has no BarcodeDetector.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 65e2bb32e789: sh -c 'grep -q "A page decides what its QR code holds" docs/design.md && ! grep -q "Capturing a TOTP secret" docs/design.md && mise exec -- task check:format' # Read README, docs/design.md, docs/extension-ui.md, docs/development.md: they describe Scan as built; capture is off design.md's Deferred list, which now says a page decides what its QR code holds.
