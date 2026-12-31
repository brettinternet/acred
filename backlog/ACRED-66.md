---
id: ACRED-66
title: Sign in from the right-click menu
status: done
type: feature
priority: medium
labels: [extension]
parent: ACRED-51
blocked_by: [ACRED-41]
files: [extension/, internal/e2e/, README.md, docs/]
created: 2026-12-31T18:15:21Z
updated: 2026-12-31T22:49:07Z
---

Right-click a field and sign in, without going to the toolbar.

### Intent
Other password managers have this in the menu of the page, where the hand already is. Icons inside pages do the same job, but need access to every site. A menu item needs none.

### Decided
- One item, "Sign in with acred", which does exactly what the shortcut does: it fills when one account fits, and opens the popup otherwise.
- It is there on inputs only, so that it is not in the way elsewhere.

### Found so far
Code as of `8f62c3c`, before ACRED-41.
- Choosing an item of an extension's menu gives it `activeTab`, as a click on the toolbar button does: https://developer.chrome.com/docs/extensions/develop/concepts/activeTab
- The `contextMenus` permission has no warning when installing: https://developer.chrome.com/docs/extensions/reference/permissions-list
- `fill("", true)` in `extension/worker.js` is the shortcut, and its listener opens the popup if a fill already runs. Share it.
- How a fill ended is marked on the toolbar button, and a failure is shown when the popup next opens. That is enough here too.
- Every client is a person or an agent (ACRED-51). This is a person.

### Requirements
- `contexts: ["editable"]` and `documentUrlPatterns` for `http` and `https`. The item is made in `runtime.onInstalled`, and the listener is at the top level of the worker, which may have been stopped.
- A click in a frame signs in to the page, as every fill does, and never to the frame.
- The popup of a click that finds no one account can list and fill, so check that `action.openPopup` works from it.
- README and `docs/extension-ui.md` name it beside the shortcut. The store listing (ACRED-38) has to give a reason for each permission.

### Tests
A headless browser cannot open the menu, as it cannot press the shortcut. Dispatch to the listener as the test of the shortcut does, and check only what is not shared with it.

### Out of scope
A submenu of accounts, which would need the site before the click; copying from the menu; and generating a password there.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] Right-clicking an input of a web page offers "Sign in with acred", which fills when one account fits and opens the popup otherwise
  Evidence: ran a5ed2e042145: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser ./internal/e2e -count=1 -v -run '\''TestPersonSignsInFromTheMenu$|TestPersonShortcutAndRefusal$'\'' 2>&1); rc=$?; echo "$out" | tail -12; [ $rc = 0 ] && echo "$out" | grep -q -- "--- PASS: TestPersonSignsInFromTheMenu " && echo "$out" | grep -q -- "--- PASS: TestPersonShortcutAndRefusal " && ! echo "$out" | grep -q -- "--- SKIP"'
- [x] It needs no access to sites and adds no warning when the extension is installed
  Evidence: ran a5ed2e042145: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser ./internal/e2e -count=1 -v -run '\''TestPersonSignsInFromTheMenu$'\'' 2>&1); rc=$?; echo "$out" | tail -8; [ $rc = 0 ] && echo "$out" | grep -q -- "--- PASS: TestPersonSignsInFromTheMenu "'
- [x] README and docs/extension-ui.md describe it beside the shortcut
  Evidence: ran a5ed2e042145: sh -c 'grep -q '\''Alt+Shift+F`, or "Sign in with acred" in the right-click menu'\'' README.md && grep -q '\''Alt+Shift+F`, and "Sign in with acred" in the right-click menu'\'' docs/extension-ui.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran a5ed2e042145: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran a5ed2e042145: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") || exit 1; ! echo "$d" | grep -E "^-[^-]" | grep -vE "^-[[:space:]]*//" && ! echo "$d" | grep -E "^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed a5ed2e042145: Verify: PASS @ 5bf3e78 by an independent verifier, by reading; since then two phrases in docs/extension-ui.md and docs/design.md were corrected on its note, that the item is also on textareas
