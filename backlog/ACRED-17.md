---
id: ACRED-17
title: Package signed and notarized macOS app bundles in release workflow
status: todo
type: feature
priority: medium
labels: [release, tooling, keychain]
milestone: m3
blocked_by: [ACRED-10, ACRED-11, ACRED-13, ACRED-25, ACRED-27]
refs: [docs/design.md, docs/development.md]
files:
  - scripts/release-check.sh
  - .github/workflows/release.yaml
  - .taskfiles/release.yaml
  - docs/development.md
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T22:52:48Z
---

Update the release pipeline so macOS release archives ship a signed, notarized, and stapled `acred.app` bundle with a `bin/acred` symlink while keeping Linux archives cross-compiled and `task release:snapshot` credential-free.

### Design reference
See `docs/design.md` section **Platforms → macOS** and `docs/development.md` section **Releases and Homebrew**.

### Requirements
- macOS release archives (`acred-v<VERSION>-macos-arm64.tar.gz`, `acred-v<VERSION>-macos-x64.tar.gz`) must contain:
  - `acred.app/Contents/Info.plist`
  - `acred.app/Contents/MacOS/acred`
  - `acred.app/Contents/embedded.provisionprofile`
  - `acred.app/Contents/_CodeSignature/...` (when signed)
  - `bin/acred -> ../acred.app/Contents/MacOS/acred` (relative symlink preserving bundle execution for `mise` and Homebrew).
- Linux release archives (`linux-arm64`, `linux-x64`) continue containing `bin/acred` (`CGO_ENABLED=0`).
- Update `.github/workflows/release.yaml`:
  - Build, bundle, sign (Developer ID Application certificate + hardened runtime + entitlements), notarize (`xcrun notarytool submit --wait`), and staple (`xcrun stapler staple`) both macOS architectures on a macOS runner using repository secrets.
  - Merge Linux and macOS archives to generate the single 4-entry `checksums.txt`.
  - Extend `platform-smoke` on macOS runners to verify `codesign --verify --deep --strict`, `xcrun stapler validate`, symlink execution via `bin/acred --version`, and `mise` installation compatibility.
- Keep `task release:snapshot` (`scripts/release-check.sh`) working locally without Apple credentials (verifying archive structure, symlink, metadata, and checksums).
- Update `docs/development.md` to document the macOS bundle archive contents and signing/notarization release secrets.

### Verification
- Verify `task check:scripts`, `task release:snapshot`, `task check:format`, and `task ci` pass locally; validate workflow YAML syntax.

## Acceptance criteria

- [ ] macOS release archives package acred.app and relative symlink bin/acred -> ../acred.app/Contents/MacOS/acred while Linux archives package bin/acred
- [ ] .github/workflows/release.yaml builds, signs with hardened runtime and entitlements, notarizes, and staples macOS bundles on a macOS runner before assembling checksums.txt
- [ ] Native macOS smoke tests in release.yaml verify codesign, stapler validation, and symlink invocation
- [ ] task release:snapshot remains credential-free locally and passes along with task check:scripts and task ci
- [ ] docs/development.md documents the updated macOS archive layout and release secrets

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
