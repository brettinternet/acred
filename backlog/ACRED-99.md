---
id: ACRED-99
title: Draw the popup at the text size of its design
status: in-progress
type: bug
priority: low
labels: [extension]
parent: ACRED-51
blocked_by: [ACRED-69]
created: 2026-12-31T23:43:23Z
updated: 2027-01-01T02:29:38Z
---

The popup draws its text at 11.25px, and `docs/extension-ui.md` says 15px on a 20px line.

### Found so far
- Measured by the worker of ACRED-69 in headless Chromium: Chrome gives the body of an extension popup `font-size: 75%`, and `extension/style.css` sets the size where that still applies. The settings page and the form in a window may not have it. Measure them too, and a real Chrome.

### Requirements
- One size everywhere, set so that the browser cannot change it. If 15px does not suit the 380px wide popup, choose the size that does and correct the document.
- Look at the list, the form, and a message of two lines, in light and dark.

## Acceptance criteria

- [x] The popup, the form in a window, and the settings draw text at the size that docs/extension-ui.md names, in Chrome and in Chromium
  Evidence: ran cc2ec6567c3f: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -run 'TestPopupTextSize$' ./internal/e2e/ # TestPopupTextSize covers Chromium; Google Chrome 159 measured by the verifier's uncommitted probe at this commit: 15px/20px in popup, window and settings.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran cc2ec6567c3f: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran cc2ec6567c3f: sh -c 'test -z "$(git diff --diff-filter=D --name-only acred-56-whole-website...HEAD -- "*_test.go")" && git diff --numstat acred-56-whole-website...HEAD -- "*_test.go" | awk "\$2 != 0 { bad = 1 } END { exit bad }" && ! git diff acred-56-whole-website...HEAD -- "*_test.go" | grep -E "^\+.*(Skip|//go:build)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed cc2ec6567c3f: docs/extension-ui.md read against both changes; the Size line now covers saved-for hosts and the Replace offer. design.md states no text size; no command help concerns it.
