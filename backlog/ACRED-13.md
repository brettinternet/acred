---
id: ACRED-13
title: Verify signed macOS bundle against live Data Protection keychain
status: todo
type: test
priority: high
labels: [keychain, security, release]
milestone: m1
blocked_by: [ACRED-10, ACRED-11, ACRED-12]
refs: [docs/design.md]
files: [docs/design.md]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T22:47:57Z
---

Exercise the signed macOS `acred.app` bundle end-to-end against the real macOS Data Protection keychain once Apple Developer provisioning (ACRED-10) is in place.

### Design reference
See `docs/design.md` sections **Platforms → macOS**, **First milestone**, and **Verified**.

### Requirements
1. Run `task cli:build` on macOS with the committed `packaging/macos/embedded.provisionprofile` and Developer ID Application certificate; verify `bin/acred` is a symlink to `../acred.app/Contents/MacOS/acred` and passes `codesign --verify --deep --strict`.
2. Using a dedicated temporary test alias (cleaned up via `acred account rm` afterward), verify `bin/acred account add`, `bin/acred account list`, filling the password and the code with `bin/acred fill` against the E2E test app, one login through `bin/acred mcp`, and `bin/acred account rm` store, read, and delete items in the Data Protection keychain with zero OS access prompt. Replace the account with different origins and confirm that `account list` shows the new ones and a single entry.
3. Verify a plain unsigned `go build -o /tmp/acred-unsigned ./cmd/acred` reports `store_unavailable` and never touches or falls back to the legacy login keychain.
4. Verify copying `acred.app/Contents/MacOS/acred` outside the bundle is refused by macOS.
5. Update the **Verified** / **Not verified** section of `docs/design.md` to record the verified macOS Data Protection keychain behavior.

### Verification
- Record command evidence for every criterion and verify `task ci` passes.

## Acceptance criteria

- [ ] Signed acred.app bundle built via task cli:build and invoked through bin/acred symlink stores, lists, fills, and removes a test account in the macOS Data Protection keychain without an access prompt
- [ ] Unsigned plain go build binary returns store_unavailable and does not fall back to the legacy login keychain
- [ ] Copying the binary out of acred.app is refused by macOS as documented
- [ ] docs/design.md Verified section is updated with the verified macOS Data Protection keychain results and task ci passes

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
