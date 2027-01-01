---
id: ACRED-61
title: Open a site and sign in from the terminal UI
status: in-progress
type: feature
priority: low
labels: [cli, cdp, extension]
parent: ACRED-51
blocked_by: [ACRED-44, ACRED-55]
files:
  - internal/tui/
  - internal/cli/
  - internal/cdp/
  - internal/extension/
  - internal/fill/
  - internal/vault/
  - extension/
  - docs/
created: 2026-12-31T18:05:40Z
updated: 2027-01-01T16:16:45Z
---

`enter` on an account that no open tab fits opens its site and signs in.

### Intent
In the terminal UI, `enter` on such an account can only fail. "Open and fill" is what other password managers do when a person starts from the account and not from the page.

### Decided
- The page to open is kept with the account. It is the URL that a person gave when adding it, or that of the tab the popup was on, without its query and fragment. Without one, it is the root of the account's first exact site.
- It says only where to go. What may be filled is decided by the sites, as ever.

### Found so far
- `Browser` in `internal/fill/browser.go` lists pages and opens realms. It cannot open a tab. CDP has `Target.createTarget`, and the extension has `chrome.tabs.create`.
- `account add` reduces a URL to its origin (`siteOrigin` in `internal/cli/site.go`) and drops the rest.
- Over the extension, the terminal UI is a client of the socket, which reaches granted sites only. A tab may be opened there only on a granted site, or any local process could open pages.
- `open` on macOS and `xdg-open` on Linux start the default browser. That helps where the extension is in it, and not over CDP, which needs flags and a profile.
- **Do not take a command that starts a browser from the configuration file.** `docs/design.md` says that an agent on the debugging port can overwrite that file by a download, which would let it run anything.

### Requirements
- `enter` opens the page only if no tab fits. If one does, it fills there as before. The key's help says "sign in".
- After the page has loaded, look for a form for up to 10 seconds, and then sign in as any fill does. If there is none, leave the tab and say `Opened github.com · no sign-in form there`.
- If the bound browser is the one with the extension and is not running, open the page with the system's command, and wait up to 20 seconds for the extension to connect. Over SSH, do not.
- If nothing answers over CDP, say what `acred doctor` says.
- `acred account edit <name> --page <url>` changes the page. It must be on one of the account's sites.
- The page is metadata, and is shown in the account's view when it is not the root. Agents are not given it.

### Tests
- Opening, loading, and signing in, over CDP and the extension, with the test application.
- A page that leads to another site gets nothing.
- A saved page on a site that the account no longer has is not opened.
- The query and the fragment of a URL are not stored.

### Out of scope
Starting a browser with a debugging port, opening pages for agents, and doing this from the popup or `acred fill`.

## Acceptance criteria

- [x] With no tab open on the site, enter opens the account's page in the bound browser and signs in
  Evidence: ran ada682ffa8eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 ./internal/e2e -run TestTUIOpensAndSignsIn
- [x] With the extension's browser not running, enter starts it on the page and signs in once it has connected
  Evidence: ran ada682ffa8eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 ./internal/e2e -run TestTUIStartsTheBrowser
- [x] The page to open is where the account was saved, without query or fragment, and can be changed
  Evidence: ran ada682ffa8eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 ./internal/vault ./internal/cli ./internal/e2e -run 'TestTakenPage|TestSiteOrigin|TestPageToOpen|TestExportIsReadBackByImport|TestPersonAddsFields'
- [x] Nothing is filled on a page of a site that the account does not have
  Evidence: ran ada682ffa8eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 ./internal/cli ./internal/e2e -run '^(TestPageToOpen|TestTUIOpensAndSignsIn)$/another_site'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran ada682ffa8eb: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran ada682ffa8eb: bash -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^-.*t\.Run\(|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed ada682ffa8eb: Read by the supervisor on the landed commit: README, docs/design.md (Opening the page, Import, Export, the socket), docs/tui.md, docs/extension-ui.md, and command help say what the code does.
