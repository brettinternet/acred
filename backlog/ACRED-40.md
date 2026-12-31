---
id: ACRED-40
title: Design the extension interface and change accounts in the popup
status: todo
type: feature
priority: medium
labels: [extension]
refs: [docs/extension-ui.md]
files:
  - extension/
  - internal/e2e/
  - internal/chrometest/
  - Taskfile.dist.yaml
  - docs/
created: 2026-12-31T16:27:26Z
updated: 2026-12-31T16:27:32Z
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

- [ ] Opening the popup on a site focuses its first account, and Enter fills it; arrow keys move between accounts, success closes the popup, and a failure stays with its message and code
- [ ] Adding, replacing, and removing an account work in the toolbar popup with no tab opened, and "Open in window" gives the same form in a small window
- [ ] A save or removal whose popup closed still ends, and how it ended is shown on the toolbar button and, if it failed, when the popup next opens
- [ ] What is typed as a username, password, or TOTP secret is emptied when sent and is never in an address, the worker's kept state, or extension storage, including through "Open in window"
- [ ] Only the site checkbox asks for site access, and clearing it revokes that access
- [ ] With no native host the popup shows how to set acred up, and any other failed connection shows its reason and a retry
- [ ] Every state in docs/extension-ui.png is compared with the built extension in light and dark, by keyboard alone, at 200% zoom, and with a long alias and host
- [ ] The manifest and the build carry the icon at 16, 32, 48, and 128 pixels, and it is legible on a light and a dark toolbar
- [ ] Checked by hand in Chrome on macOS and recorded in docs/design.md: save an account from the popup with Touch ID, clear and check the site checkbox, and use "Open in window" while switching to another application and with the browser fullscreen

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
