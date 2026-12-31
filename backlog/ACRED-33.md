---
id: ACRED-33
title: Test and document Chromium-family browsers beyond Chrome
status: todo
type: test
priority: medium
labels: [cdp, tooling, docs]
milestone: m2
blocked_by: [ACRED-14]
refs: [docs/design.md]
files:
  - internal/chrometest/
  - .taskfiles/cli.yaml
  - .github/workflows/ci.yaml
  - docs/design.md
  - docs/development.md
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T00:04:18Z
---

Test acred against Chromium-family browsers other than Google Chrome, starting with ungoogled Chromium, and say in the documentation which ones are tested.

### Intent
The design claims that any Chromium-based browser honoring `--user-data-dir` and `--remote-debugging-port` fits, but only Chrome is tested routinely. Chromium matters beyond that claim: Chrome-branded builds ignore `--load-extension` (checked on Chrome 159), so Chromium is the browser the extension tasks will be tested in.

### Found so far
On macOS 27.2.1 (arm64) with ungoogled Chromium 159.0.8154.107, `CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task test:browser` passes: the page script tests and the end-to-end sign-ins through Chrome DevTools MCP 1.17.0 and Playwright MCP 0.0.88, both headless. Nothing had to change.

### Design reference
See `docs/design.md` sections **Platforms** and **Verified**.

### Requirements
- Browser discovery in `internal/chrometest` finds Chromium at its standard locations on macOS (`/Applications/Chromium.app`) and Linux after it has looked for Chrome. `CHROME_PATH` still overrides it.
- CI runs the browser tests against Chrome and against Chromium on Linux.
- By hand, with ungoogled Chromium started headed with a fixed debugging port and driven by Chrome DevTools MCP through `--browserUrl`: the CLI and `acred mcp` sign in to the test application through `--cdp-endpoint` (ACRED-14).
- `acred doctor` (ACRED-30) reports the product and version the browser gives, with no list of supported products: the contract is the two flags.
- `docs/design.md` names the browsers and versions tested under **Platforms** and **Verified**, and `docs/development.md` says how to run the browser tests against another browser.
- Test Edge or Brave when one is at hand, and record the result. Neither is required.

### Out of scope
Electron applications, Chrome on Android, Chrome's approval-based debugging of the everyday profile, and browsers that do not speak CDP.

### Verification
- `task test:browser` with and without `CHROME_PATH`, on a machine with both browsers and with Chromium alone.
- The CI run for both browsers.

## Acceptance criteria

- [ ] The browser tests find Chromium at its standard macOS and Linux locations when Chrome is absent, and CHROME_PATH still overrides discovery
- [ ] CI runs the browser tests against Chrome and against Chromium on Linux
- [ ] The CLI and acred mcp sign in through --cdp-endpoint to a headed ungoogled Chromium started by hand and driven by Chrome DevTools MCP
- [ ] docs/design.md names the browsers and versions tested, and docs/development.md says how to test against another browser

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
