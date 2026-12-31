---
id: ACRED-34
title: Add the extension transport with a native host, a socket, and a Chromium extension
status: done
type: feature
priority: medium
labels: [extension, security, cli]
milestone: m3
blocked_by: [ACRED-14, ACRED-30, ACRED-31, ACRED-33]
refs: [docs/design.md]
files:
  - extension/
  - internal/fill/
  - internal/cdp/
  - internal/cli/
  - internal/e2e/
  - .taskfiles/
  - .github/workflows/ci.yaml
  - docs/design.md
  - docs/development.md
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T04:09:38Z
---

Add a second transport that reaches a browser through an extension, so that acred can fill where there is no debugging port: a person's everyday profile now, and browsers outside the Chromium family later.

### Intent
acred reaches a page only over CDP, which needs a browser started with a debugging port. The everyday profile of Chrome has none, and Firefox and Safari do not speak CDP at all. A content script is the same kind of realm as the isolated world acred uses over CDP, so the fill code does not change: this task adds the way in. It is also the second transport, so it is the occasion to make the transport contract independent of CDP in fact, with one suite of tests that both pass.

### Found so far
With a throwaway unpacked extension in headless ungoogled Chromium 159.0.8154.107 on macOS:
- `--load-extension` is honored, and Chrome 159 ignores it.
- A script injected with `scripting.executeScript` into the isolated world reads `self.origin`, and what it keeps in its global object is invisible to the page. Evaluating a string there is refused by the content security policy, so the page script must ship inside the extension.
- A port the content script opens to the worker is closed, as the worker sees it, on a same-origin navigation, a cross-origin navigation, and when the tab closes. The browser gives the worker the port's origin, URL, tab, and frame.
- Tab IDs are not CDP target IDs.
- A native messaging host named by a manifest in `<user-data-dir>/NativeMessagingHosts` is started on connect and receives the extension's origin as its first argument.
- The extension's worker is a CDP target that a second client can attach to and run code in.

### Design reference
See `docs/design.md` sections **Planned: stores, transports, and clients** and **Planned: browser extension**, and **Transport**, **Fill and submit**, and **Trust boundaries**.

### Requirements
- Change `fill.Browser` and `fill.Realm` so that the page script is part of the contract and not an argument: `Open` returns a realm that runs the page script in the page's current document, and `Call` takes an operation name and one JSON argument. The CDP transport embeds the script itself. Behavior over CDP does not change.
- A transport reports the SHA-256 digest of the page script it runs. A fill refuses with `browser_unavailable`, naming both digests and the fix, when it differs from the script acred was built with.
- Run the page script tests and the end-to-end sign-in against every transport from one suite.
- `extension/`: a Manifest V3 extension whose content script is `internal/fill/page.js`, the same file, copied at build time. Its ID is fixed by a key in the manifest. It stores nothing but its own name.
- `acred native-host`: started by the browser, speaks native messaging on stdio, and exits when the browser closes the connection. It refuses a caller whose extension ID is not the pinned one. The first exchange carries a protocol version and the page script digest.
- Messages in both directions are `{"id", "op", "args"}` answered by `{"id", "result"}` or `{"id", "error"}`, where the error is the same document the CLI prints with `--json`.
- The host listens on a Unix socket named for the extension instance, in a directory only the user can enter, and checks the peer's user ID. The socket carries the transport's calls and nothing else: list pages, open a realm, call it, close it. Page URLs are given redacted, as tab selection gives them.
- An instance's name defaults to the browser's product and can be changed in the extension. A second instance cannot take a name that is in use. A socket left behind by a browser that exited fails with `browser_unavailable`.
- The binding gains a third form: `--extension <name>`, `ACRED_EXTENSION`, and `browser.extension`, with the precedence and conflict rules of the other two.
- The extension holds site access only for origins it was granted, as optional host permissions. A fill on an origin it has no access to refuses with `not_permitted` and says where to grant it.
- `acred extension install [--browser <name>]` and `acred extension uninstall` write and remove the native messaging host manifest for the Chromium-family browsers installed, on macOS and Linux. `acred doctor` reports the manifests, the connected instances, and a digest that differs.
- No secret is logged by the host, written to the extension's storage, or returned over the socket.
- End-to-end tests run in Chromium with `--load-extension` and a host manifest inside the test profile, never the user's own. CI runs them on Linux.

### Out of scope
The extension's account list and fills started by a person (ACRED-35), account changes (ACRED-36), Firefox, Safari, publication in a browser's store, Windows, cross-origin iframes, and closed shadow roots.

### Verification
- The transport suite for CDP and for the extension, including a navigation that lands between the origin check and the fill.
- Tests of the socket: another user ID, an operation outside the transport's, a stale socket, and a name in use.
- `task ci` and `task test:browser`.

## Acceptance criteria

- [x] acred fill --extension NAME completes a two-step sign-in in a Chromium profile through the extension, with no call over CDP
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run TestExtensionWithoutCDP ./internal/e2e/
- [x] The page script is part of the transport contract, and one suite of page script and sign-in tests passes for the CDP transport and the extension transport
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run 'TestPageScript|TestTransports' ./internal/fill/ ./internal/e2e/
- [x] A navigation between the origin check and the fill stops the fill through the extension, as it does over CDP
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run 'TestTransports/.*/navigation' ./internal/e2e/
- [x] The socket refuses another user and any operation outside the transport's, a stale socket is browser_unavailable, and two instances cannot share a name
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run 'TestSocket|TestInstanceNames' ./internal/extension/
- [x] The host refuses an extension ID other than the pinned one, and a page script digest that differs is browser_unavailable naming both
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run 'TestHostRefusesAnotherExtension|TestFillRefusesAnotherPageScript' ./internal/extension/
- [x] A fill on an origin the extension has no site access to refuses with not_permitted
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run TestExtensionSiteAccessAndName ./internal/e2e/
- [x] acred extension install and uninstall manage the host manifests for the installed Chromium-family browsers, and doctor reports manifests and connected instances
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run 'TestInstall|TestExtensionSiteAccessAndName' ./internal/extension/ ./internal/e2e/
- [x] No secret appears in the host's output, the extension's storage, or anything returned over the socket
  Evidence: ran 5f878e264c9e: mise exec -- env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 -tags browser -run 'TestExtensionWithoutCDP|TestHost|TestSocket' ./internal/e2e/ ./internal/extension/

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 5f878e264c9e: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 5f878e264c9e: git diff main -- *_test.go at 5f878e2: Call/Binding/OpenStore signature updates, the page suite wrapped per transport, TestConfigRefused unknown-key samples changed to plugin and browser.profile because extension and browser.extension are unknown or known differently now. New extension tests skip in Google Chrome, which ignores --load-extension; no existing test is skipped.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 5f878e264c9e: At 5f878e2: README (one section, Fill your everyday browser), docs/design.md (Transport, Browser extension, binding, doctor, trust boundaries), docs/development.md, and command help describe what is built; ACRED-35/36 stay in planned sections.
