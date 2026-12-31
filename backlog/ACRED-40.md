---
id: ACRED-40
title: Design the extension interface and change accounts in the popup
status: done
type: feature
priority: high
labels: [extension]
refs: [docs/extension-ui.md]
files:
  - extension/
  - internal/e2e/
  - internal/chrometest/
  - Taskfile.dist.yaml
  - docs/
created: 2026-12-31T16:27:26Z
updated: 2026-12-31T19:13:38Z
---

Give the extension the interface designed in `docs/extension-ui.md`, and let a person add, replace, and remove accounts in the popup instead of a tab.

### Intent
The popup works but is unstyled, gives one-time setup the same weight as filling, and does not say which site it is about. Changing an account opens a tab and leaves the page. The store listing needs screenshots, and people should first meet the finished interface.

### Design reference
`docs/extension-ui.md` settles the views, wording, tokens, icon, and the changes to the contract, with a picture of every state in `docs/extension-ui.png`. Follow it. Where it proves wrong in a real browser, change the document in the same commit and say why.

### Found so far
- The popup can navigate to `account.html` and keep its access to the tab, and a save completes after the popup that sent it has closed. Both were checked headless in Chromium.
- `worker.js` keeps `filling` and `outcome` for a fill only. The answer to a save or removal goes to the page that asked, and is lost if that closed.
- `task extension:build` copies `*.js`, `*.html`, and the manifest by pattern, so a stylesheet and icons must be added to it. The browser tests copy the whole directory.
- `internal/chrometest/pipe.go` finds the popup by the address `popup.html`, which changes when it shows the form.

### Requirements
- Three views on one shared stylesheet: accounts, the form, and settings as the options page, with every state in the design, including acred not found.
- The worker owns saves and removals as it does fills, and keeps how one ended, without secrets, until it is shown.
- "Open in window" passes only the site and the name.
- Site access is asked for by the checkbox alone, and no longer by a save.
- Icons at 16, 32, 48, and 128 pixels from the SVG in the design, in the manifest and the build.
- Move the contract changes into `docs/design.md`, and reduce `docs/extension-ui.md` to what is implemented.

### Tests
Some browser tests assert behavior that the design replaces: the words after a successful fill, the form in a tab, the site access asked for by a save, the separate removal form, and renaming in the popup. Change those to the new behavior, and keep what they guard: no secret shown or kept, no native submit, no change without the confirmation, and no fill of a tab that moved. Add a test for a change whose popup closes before it ends.

### Out of scope
Icons or prompts in pages, a password generator, showing or copying a secret, listing accounts of other sites, editing part of an account, keeping drafts, new host operations, and the store listing (ACRED-38).

## Acceptance criteria

- [x] Opening the popup on a site focuses its first account, and Enter fills it; arrow keys move between accounts, success closes the popup, and a failure stays with its message and code
  Evidence: ran e212d2646383: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run 'TestPersonFillsFromThePopup|TestPersonShortcutAndRefusal' ./internal/e2e
- [x] Adding, replacing, and removing an account work in the toolbar popup with no tab opened, and "Open in window" gives the same form in a small window
  Evidence: ran e212d2646383: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run 'TestPersonChangesAccounts|TestFormInAWindow' ./internal/e2e
- [x] A save or removal whose popup closed still ends, and how it ended is shown on the toolbar button and, if it failed, when the popup next opens
  Evidence: ran e212d2646383: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run TestChangeOutlivesItsPopup ./internal/e2e
- [x] What is typed as a username, password, or TOTP secret is emptied when sent and is never in an address, the worker's kept state, or extension storage, including through "Open in window"
  Evidence: ran e212d2646383: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run 'TestPersonChangesAccounts|TestFormInAWindow|TestChangeOutlivesItsPopup|TestFormNeverSubmitsNatively' ./internal/e2e
- [x] Only the site checkbox asks for site access, and clearing it revokes that access
  Evidence: claimed e212d2646383: Step 2 of the check by hand (criterion 9), by the owner in Chrome on macOS, 2026-12-31: the checkbox asked for site access, and clearing it took the site off the list in Settings. A save asked for none. No extension file has changed since.
- [x] With no native host the popup shows how to set acred up, and any other failed connection shows its reason and a retry
  Evidence: ran e212d2646383: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -run TestPopupWithoutAHost ./internal/e2e
- [x] Every state in docs/extension-ui.png is compared with the built extension in light and dark, by keyboard alone, at 200% zoom, and with a long alias and host
  Evidence: claimed e212d2646383: Drawn again at this commit from bin/extension after task extension:build, in headless Chromium with a stand-in for the extension API, in light and dark: accounts, filling, failed, no accounts, acred not found, not connected, no site, settings, add, and replace. Each is as docs/extension-ui.png shows it, which 8f62c3c drew last and no extension file has changed since. With 18 accounts, a 68-character alias, and a long host, the heading and the row wrap and the heading and footer stay. After a key press the focused row and input have the ring, and without one only the gray row. The form's window at 200 CSS pixels wide, which is its 400 at 200% zoom, does not scroll sideways, with the long alias too. The browser tests under criteria 1 to 4 drive the real popup by keyboard and pass.
- [x] The manifest and the build carry the icon at 16, 32, 48, and 128 pixels, and it is legible on a light and a dark toolbar
  Evidence: claimed e212d2646383: task extension:build at this commit puts icon16, icon32, icon48, and icon128 in bin/extension, byte for byte those of extension/, at 16, 32, 48, and 128 pixels, and the manifest names them. The icon of 9c5d038 was drawn at each size on white, light gray, and two dark toolbar colors in Chromium: the keyhole is legible on each, at 16 pixels too.
- [x] Human: load bin/extension unpacked in Chrome on macOS (or reload it), run `task extension:dev` and open its sign-in page. (1) Save an account from the popup and approve with Touch ID. (2) Check "Allow agents on this site", accept the prompt, reopen the popup, and clear it: the site must leave the list in Settings. (3) Use "Open in window", copy something from another application, and save; repeat with the browser fullscreen. Note whether the popup stays open behind Touch ID and how the window opens in fullscreen
  Evidence: claimed f4600390be83: By hand by the owner in Chrome on macOS, 2026-12-31: all three steps passed. (1) Saved from the popup and approved with Touch ID; the popup stays open behind the Touch ID dialog. (2) The site checkbox asked for site access, and clearing it took the site off the list in Settings. (3) Open in window saved after a copy from another application. With the browser fullscreen (ctrl+cmd+F) the window opens as a new fullscreen window, not a small one, and the save still worked.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e212d2646383: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed e212d2646383: No test was deleted or skipped: since d78c7dc the test files only gained 18 lines, in internal/e2e/popup_test.go. Tests of behavior the design replaced assert the new behavior and keep what they guard.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e212d2646383: docs/design.md, docs/extension-ui.md, docs/development.md, and the README describe the popup as built, and none of them marks it proposed. As of 2581425, docs/design.md under Verified has what the owner's check by hand found, and what is left unverified: an approval with an Apple Watch.

## Notes

2026-12-31: the owner did the check by hand, and it passed; what was seen is under criteria 5 and 9. Left for whoever closes this: in docs/design.md, move from 'Not verified' to 'Checked' that the popup stays open behind the Touch ID dialog, and that with the browser fullscreen 'Open in window' opens a new fullscreen window; renew the evidence, which is older than d934463, e2e06d2, and 8f62c3c; then bl done. ACRED-81 holds the idea that came out of the check.

2026-12-31, later: the findings of the check by hand are in docs/design.md under Verified, docs/extension-ui.md, and docs/extension-accounts.md, as of 2581425. Left: renew the evidence, then bl done.
