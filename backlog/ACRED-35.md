---
id: ACRED-35
title: Let a person list accounts and fill from the extension
status: done
type: feature
priority: medium
labels: [extension, security, mcp]
milestone: m3
blocked_by: [ACRED-25, ACRED-34]
refs: [docs/design.md]
files: [extension/, internal/cli/, internal/e2e/, docs/design.md]
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T05:00:14Z
---

Let a person see which accounts fit the page they are on and fill one from the extension, with the same fill an agent starts over MCP.

### Intent
With the extension installed, the person at the browser is one click from the same operation the agent uses. Offering it makes acred useful in the everyday profile without an agent, and it exercises the extension as a client and not only as a transport. It is the third client after the terminal and MCP, so it is the occasion to put every client behind one set of operations with one grant each, instead of each client carrying its own checks.

### Design reference
See `docs/design.md` sections **Planned: stores, transports, and clients**, **Planned: browser extension**, and **Planned: one fill command**.

### Requirements
- One operations layer (`list`, `fill`, `save`, `remove`) that every client calls through. A client is an adapter that decodes a request, applies its grant, and encodes the same result and error documents. An operation outside a client's grant refuses with `not_permitted`. The MCP server moves onto it with no change in behavior, its `--allow-save` flags becoming its grant.
- The extension's grant in this task is `list` and `fill`.
- The toolbar button opens a list of the accounts that may be filled on the active tab's origin: alias, origins, whether TOTP is configured. It shows no value of any field that is secret.
- Choosing an account fills it in that tab. A keyboard shortcut fills at once when exactly one account fits, and otherwise opens the list. This is `fill` with the tab as its target and the alias optional, as in ACRED-25: the origin check, field detection, the TOTP queue, submitting, and the wait for the secret to leave are the same code.
- The fill runs in the native host over the extension's own connection and needs no socket. The click grants access to the tab, so it needs no standing site access.
- The extension shows the result: which fields were filled and whether the form was submitted, or the failure's code and message.
- Nothing a page can do starts a fill or reads the list. The content script takes messages only from the worker, and the worker takes requests only from the extension's own pages.

### Out of scope
Saving and removing accounts (ACRED-36), showing any secret, and filling cross-origin iframes.

### Verification
- End-to-end in Chromium: the list for a page with one, several, and no accounts; a two-step sign-in with a code; a refusal on an origin that is not allowed.
- A test page that posts messages and dispatches events at the content script and the extension, and neither starts a fill nor learns an alias.
- The existing MCP tests pass unchanged.
- `task ci` and `task test:browser`.

## Acceptance criteria

- [x] The toolbar list shows only the accounts that may be filled on the active tab's origin, with no secret value
  Evidence: ran e9417e541568: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -run 'TestPersonFillsFromThePopup|TestPersonShortcutAndRefusal' ./internal/e2e
- [x] Choosing an account, or the shortcut when exactly one fits, completes a two-step sign-in with a code and shows the same result and failure codes as a fill over MCP
  Evidence: ran e9417e541568: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -run 'TestPersonFillsFromThePopup|TestPersonShortcutAndRefusal' ./internal/e2e
- [x] Nothing a page can do starts a fill or learns an alias
  Evidence: ran e9417e541568: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -run 'TestPageCannotFillOrList|TestContentScriptAsksNothing' ./internal/e2e
- [x] The MCP server and the extension call one operations layer, an operation outside a client's grant refuses with not_permitted, and the MCP tests pass unchanged
  Evidence: ran e9417e541568: mise exec -- go test -count=1 ./internal/cli ./internal/extension

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e9417e541568: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e9417e541568: git diff --exit-code --diff-filter=DM main HEAD -- '*_test.go' ':!internal/extension/host_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 62c5ddb0275f: Read git diff ca879b6 42ba1ca in full: README, docs/design.md, and command help describe only what is implemented; ACRED-36 (save/remove, extension.save) stays planned; design Verified says a real key press and a headed fill are not verified [Confirmed by the independent verifier at ea5feea; landed as e9417e5415686add23f38d9d63b568ee76897d82, rebased onto main; the verifier's findings fixed in the last commit and read by the supervisor.]
