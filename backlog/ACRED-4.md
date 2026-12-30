---
id: ACRED-4
title: Implement macOS Data Protection keychain backend
status: done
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
updated: 2026-12-30T20:47:42Z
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
  - `kSecAttrGeneric = <metadata JSON>`, and the secret JSON in `kSecValueData`. Never put `kSecAttrGeneric` in a lookup query: it is not part of the item's identity, and a mismatch hides the item.
  - `kSecAttrAccessible = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly` (never syncs to iCloud; readable after first unlock following restart).
  - Verify Apple TN3137 access group behavior: omit `kSecAttrAccessGroup` (using the signed bundle's default primary `keychain-access-groups` entitlement) or match the bundle's group cleanly, and document the exact choice in code comments.
- Implement full `vault.Store` operations:
  - `Metadata(ctx, alias)`: `SecItemCopyMatching` with `kSecReturnAttributes` and without `kSecReturnData`.
  - `Get(ctx, alias)`: one `SecItemCopyMatching` with both `kSecReturnAttributes` and `kSecReturnData`.
  - `Put(ctx, alias, metadata, secret)`: add via `SecItemAdd`, or update whole item via `SecItemUpdate` on `errSecDuplicateItem` (-25299) setting `kSecAttrGeneric` and `kSecValueData` in the same call so replacement is atomic.
  - `Delete(ctx, alias)`: `SecItemDelete`.
  - `List(ctx)`: `SecItemCopyMatching` with `kSecMatchLimit = kSecMatchLimitAll` and `kSecReturnAttributes = kCFBooleanTrue` (fetching aliases and metadata, never `kSecReturnData`).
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

- [x] store_darwin.go calls Security.framework and CoreFoundation.framework in-process with CGO_ENABLED=0 and never invokes /usr/bin/security
  Evidence: ran 3dc53b8bd0a6: sh -c '! grep -rnE "/usr/bin/security|import .C." --include="*.go" . && ! grep -rn "os/exec" internal/vault && for t in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do GOOS=${t%/*} GOARCH=${t#*/} CGO_ENABLED=0 mise exec -- go build ./... || exit 1; done && CGO_ENABLED=0 mise exec -- go test -count=1 -run "CoreFoundation|UnsignedBuild" ./internal/vault'
- [x] All queries set kSecUseDataProtectionKeychain=true and kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly with zero fallback to the legacy login keychain
  Evidence: ran 3dc53b8bd0a6: mise exec -- go test -count=1 -v -run 'TestKeychainStore|TestUnsignedBuildHasNoStore' ./internal/vault
- [x] Put handles new items and replaces metadata and secret in one call on errSecDuplicateItem; List and Metadata never request secret data
  Evidence: ran 3dc53b8bd0a6: mise exec -- go test -count=1 -v -overlay=/tmp/acred4-verify-01a2c8b2/overlay.json -run 'TestVerifyNoSecretRequested|TestKeychainStore' ./internal/vault
- [x] OSStatus codes map cleanly to unknown_account, store_unavailable (including errSecMissingEntitlement on unsigned builds), and store_denied
  Evidence: ran 3dc53b8bd0a6: mise exec -- go test -count=1 -v -run 'TestKeychainErrorCodes|TestKeychainStore|TestUnsignedBuildHasNoStore' ./internal/vault
- [x] Unit tests pass without touching the real keychain, unsigned macOS builds report store_unavailable, and CGO_ENABLED=0 cross-compilation passes task ci and task release:snapshot
  Evidence: ran 3dc53b8bd0a6: sh -c 'mise exec -- task ci && mise exec -- task release:snapshot'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 3dc53b8bd0a6: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3dc53b8bd0a6: sh -c 'git diff --exit-code --diff-filter=DMR main...HEAD -- "*_test.go" && ! grep -n "t\.Skip" internal/vault/store_darwin_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 12000adb9064: git diff --exit-code 56a31ebc330886ba35c8d6bf940b9e17eadf4898 HEAD -- README.md docs cmd internal/cli # Landed diff touches only go.mod, go.sum, and internal/vault/store_darwin{,_test}.go; docs/design.md Platforms/macOS already states unsigned builds report store_unavailable with no login keychain fallback (verifier read both).
