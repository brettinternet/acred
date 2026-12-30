---
id: ACRED-4
title: Implement macOS Data Protection keychain backend
status: todo
type: feature
priority: high
labels: [keychain, security]
milestone: m1
blocked_by: [ACRED-3]
refs: [docs/design.md]
files:
  - internal/vault/store_darwin.go
  - internal/vault/store_darwin_test.go
  - go.mod
  - go.sum
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T19:34:32Z
---

Implement the macOS Data Protection keychain backend in `internal/vault/store_darwin.go` with `CGO_ENABLED=0` and no `/usr/bin/security` subprocess calls.

### Design reference
See `docs/design.md` sections **Platforms → macOS**, **Cryptography**, and **Implementation**.

### Requirements
- Build-tagged `//go:build darwin`, compiling with `CGO_ENABLED=0` (and preserving cross-compilation from Linux and macOS for all four release targets).
- Invoke `Security.framework` and `CoreFoundation.framework` in-process without cgo (e.g. via `github.com/ebitengine/purego`); NEVER shell out to `/usr/bin/security`.
- Store generic password items (`kSecClassGenericPassword`) with:
  - `kSecUseDataProtectionKeychain = kCFBooleanTrue` — NEVER fall back to the legacy file-based login keychain!
  - `kSecAttrService = "cloud.brett.acred"`
  - `kSecAttrAccount = <alias>`
  - `kSecAttrAccessible = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly` (never syncs to iCloud; readable after first unlock following restart).
  - Verify Apple TN3137 access group behavior: omit `kSecAttrAccessGroup` (using the signed bundle's default primary `keychain-access-groups` entitlement) or match the bundle's group cleanly, and document the exact choice in code comments.
- Implement full `vault.Store` operations:
  - `Get(ctx, alias)`: `SecItemCopyMatching` returning item `kSecValueData`.
  - `Put(ctx, alias, data)`: add via `SecItemAdd`, or update whole item via `SecItemUpdate` on `errSecDuplicateItem` (-25299) so replacement is atomic.
  - `Delete(ctx, alias)`: `SecItemDelete`.
  - `List(ctx)`: `SecItemCopyMatching` with `kSecMatchLimit = kSecMatchLimitAll` and `kSecReturnAttributes = kCFBooleanTrue` (fetching only account aliases, not secret data!).
- Properly release all CoreFoundation objects (`CFRelease`) on every code path.
- Map Apple `OSStatus` codes accurately to `internal/acrederr`:
  - `errSecItemNotFound` (-25300) → `unknown_account`
  - `errSecMissingEntitlement` (-34018), `errSecNotAvailable` (-25291), `errSecInteractionNotAllowed` (-25308) → `store_unavailable` (for `-34018`, include actionable message noting that macOS Data Protection keychain requires the signed `acred.app` bundle)
  - `errSecAuthFailed` (-25293) / `errSecUserCanceled` (-128) → `store_denied`

### Verification
- Unit tests via an internal low-level Security ops seam testing Get/Put/Update/Delete/List and all `OSStatus` error mappings without touching the real keychain.
- On macOS, a test verifying an unsigned `go test` invocation against the real `Security.framework` fails cleanly with `store_unavailable` (confirming zero fallback to login keychain).
- Verify `task release:snapshot` (cross-compiling all 4 `CGO_ENABLED=0` targets) and `task ci` pass.

## Acceptance criteria

- [ ] store_darwin.go calls Security.framework and CoreFoundation.framework in-process with CGO_ENABLED=0 and never invokes /usr/bin/security
- [ ] All queries set kSecUseDataProtectionKeychain=true and kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly with zero fallback to the legacy login keychain
- [ ] Put handles both new items and whole-item replacement on errSecDuplicateItem; List returns aliases via attributes without fetching secret data
- [ ] OSStatus codes map cleanly to unknown_account, store_unavailable (including errSecMissingEntitlement on unsigned builds), and store_denied
- [ ] Unit tests pass without touching the real keychain, unsigned macOS builds report store_unavailable, and CGO_ENABLED=0 cross-compilation passes task ci and task release:snapshot

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
