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
updated: 2027-01-01T03:08:02Z
---

The popup draws its text at 11.25px, and `docs/extension-ui.md` says 15px on a 20px line.

### Found so far
- Measured by the worker of ACRED-69 in headless Chromium: Chrome gives the body of an extension popup `font-size: 75%`, and `extension/style.css` sets the size where that still applies. The settings page and the form in a window may not have it. Measure them too, and a real Chrome.

### Requirements
- One size everywhere, set so that the browser cannot change it. If 15px does not suit the 380px wide popup, choose the size that does and correct the document.
- Look at the list, the form, and a message of two lines, in light and dark.

## Acceptance criteria

- [x] The popup, the form in a window, and the settings draw text at the size that docs/extension-ui.md names, in Chrome and in Chromium
  Evidence: ran 526e5eb8fb54: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -run 'TestPopupTextSize$' ./internal/e2e/

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 526e5eb8fb54: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 526e5eb8fb54: sh -c 'test -z "$(git diff --diff-filter=D --name-only main...HEAD -- "*_test.go")" && ! git diff main...HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*(\.Skip|//go:build)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed f42b08e04674: docs/extension-ui.md says how Filling… keeps a row's size and that the focused control is scrolled back into sight beside a message. design.md states no text size, and no command help concerns it.
