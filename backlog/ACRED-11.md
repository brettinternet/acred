---
id: ACRED-11
title: Assemble and sign macOS app bundle in local builds
status: todo
type: feature
priority: high
labels: [tooling, keychain, release]
milestone: m1
blocked_by: [ACRED-4]
refs: [docs/design.md]
files:
  - packaging/macos/Info.plist
  - packaging/macos/entitlements.plist.tmpl
  - scripts/build-macos-bundle.sh
  - .taskfiles/cli.yaml
  - .gitignore
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T19:34:02Z
---

Update `task cli:build` and add macOS bundle packaging metadata so local macOS builds assemble and sign `acred.app` with a `bin/acred` symlink when a Developer ID signing identity and provisioning profile are present.

### Design reference
See `docs/design.md` sections **Platforms → macOS** and **First milestone**.

### Requirements
- Bundle layout matching `docs/design.md`:
```
acred.app/Contents/
  Info.plist                   bundle identifier cloud.brett.acred
  MacOS/acred                  the Go binary
  embedded.provisionprofile    Developer ID profile for that identifier
  _CodeSignature/
bin/acred -> ../acred.app/Contents/MacOS/acred
```
- Add `packaging/macos/Info.plist` (or template) with `CFBundleIdentifier` = `cloud.brett.acred`, `CFBundleExecutable` = `acred`, `CFBundlePackageType` = `APPL`, and build version metadata.
- Add `packaging/macos/entitlements.plist.tmpl` declaring `com.apple.application-identifier` (`<TEAM_ID>.cloud.brett.acred`) and `keychain-access-groups` (`<TEAM_ID>.cloud.brett.acred`). Extract Team ID from the embedded provisioning profile (via `security cms -D` + `plutil` at build time — never at runtime) or env override.
- Add POSIX/ShellCheck-clean `scripts/build-macos-bundle.sh` invoked by `task cli:build`:
  - On macOS when `packaging/macos/embedded.provisionprofile` exists AND a matching Developer ID Application identity is available (via `ACRED_CODESIGN_IDENTITY` or discovered via `security find-identity -v -p codesigning`): assemble `acred.app`, sign with `codesign --force --options runtime --timestamp --entitlements ...`, verify with `codesign --verify --strict`, and symlink `bin/acred -> ../acred.app/Contents/MacOS/acred`.
  - On non-macOS hosts, or on macOS when the provisioning profile or signing identity is absent: build a plain unsigned `bin/acred` (removing any stale symlink/bundle first) so local development and CI continue to work cleanly and unsigned macOS binaries report `store_unavailable` as designed.
- Add `acred.app/` to `.gitignore`.

### Verification
- Verify `task check:scripts` (ShellCheck), `task cli:build`, `task smoke`, and `task ci` pass in both unsigned mode and (if a signing identity is present) signed bundle mode.

## Acceptance criteria

- [ ] packaging/macos/Info.plist and entitlements template declare bundle identifier cloud.brett.acred and Data Protection keychain access group entitlements
- [ ] scripts/build-macos-bundle.sh passes ShellCheck (task check:scripts) and produces acred.app + bin/acred -> ../acred.app/Contents/MacOS/acred with hardened runtime signature when profile and signing identity are present
- [ ] task cli:build falls back cleanly to a plain unsigned bin/acred when running on Linux or without a signing identity/profile
- [ ] acred.app/ is ignored in .gitignore and task smoke + task ci pass

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
