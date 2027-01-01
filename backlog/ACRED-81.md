---
id: ACRED-81
title: Open in window from every view of the popup
status: in-progress
type: feature
priority: low
labels: [extension]
blocked_by: [ACRED-41, ACRED-49]
related: [ACRED-40, ACRED-49]
files: [extension/, internal/e2e/, docs/]
created: 2026-12-31T18:44:03Z
updated: 2027-01-01T10:50:46Z
---

Put "Open in window" in the popup's header on every view, as a small icon button, in place of the button in the form.

### Intent
The popup closes when it loses the focus, and what was typed goes with it. "Open in window" avoids that, but it is offered in the form only, where a person finds it after they needed it. Bitwarden has a button for it in the header of every view. The owner raised this on 2026-12-31, after ACRED-40's check by hand.

### Decided
The owner confirmed these on 2026-12-31.
- One icon button in the header, with a name for screen readers, on the list, the account, the form, and each view that a later item adds.
- The window opens on the view that the popup showed. It is given what "Open in window" passes today and no more: the site and the name, never a value.

### Found so far
- ACRED-40's check by hand: with the browser fullscreen (ctrl+cmd+F), the window opens as a new fullscreen window and not as a small one. Find out whether a small window can be had there, or say that it cannot.
- `docs/extension-ui.md`, under Add, replace, and remove, has the button at the top of the form, and keeps the header in sight. ACRED-65 puts a search under the header.
- ACRED-48 and ACRED-49 say what "Open in window" passes for the form and for an account.
- ACRED-41 moves the extension to TypeScript, and ACRED-49 builds the account's view. This comes after both.

### Out of scope
Keeping drafts, and a window that stays on top.

## Acceptance criteria

- [x] The header of every view of the popup has a button that opens the same view in a window, by mouse and by keyboard
  Evidence: ran 298efa0a5cf6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run 'TestOpenInWindow|TestFormInAWindow|TestWindowOutlives|Scan|Popup' -v ./internal/e2e/
- [x] The window is given the site and the name only, and nothing that was typed in the popup
  Evidence: ran 7af6901c78c0: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run 'TestOpenInWindow|TestFormInAWindow|TestWindowOutlives|Scan|Popup' -v ./internal/e2e/
- [x] docs/extension-ui.md shows the button and says what happens with the browser fullscreen
  Evidence: ran 7af6901c78c0: rg -q 'Open in window|With the browser fullscreen' docs/extension-ui.md # docs/extension-ui.md "Open in window" section shows the icon button, its picture is taken from the built extension; fullscreen: opens as a fullscreen window of its own (hand check 2026-12-31; not re-checked by hand)

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7af6901c78c0: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7af6901c78c0: git diff --exit-code --diff-filter=DMR main...HEAD -- '*_test.go' # no existing test file modified, renamed, or deleted
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 7af6901c78c0: rg -q 'open any view of the popup in a window' docs/design.md # docs/extension-ui.md and docs/design.md describe the built behavior; docs/extension-accounts.png and extension-all-accounts.png are as on main, for ACRED-89; README and command help do not mention it
