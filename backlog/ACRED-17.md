---
id: ACRED-17
title: Package signed and notarized macOS app bundles in release workflow
status: in-progress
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
updated: 2026-12-31T03:06:57Z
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

- [x] macOS release archives package acred.app and relative symlink bin/acred -> ../acred.app/Contents/MacOS/acred while Linux archives package bin/acred
  Evidence: ran 80a92c487878: task release:snapshot
- [x] .github/workflows/release.yaml builds, signs with hardened runtime and entitlements, notarizes, and staples macOS bundles on a macOS runner before assembling checksums.txt
  Evidence: claimed 3be7904d3926: Never run on GitHub and nothing submitted to Apple. Checked: actionlint and shellcheck clean; keychain import, early certificate failure, and cleanup run with a self-signed cert under an isolated HOME; notarize script run with a stub xcrun (Accepted, Invalid, network, timeout).
- [x] Native macOS smoke tests in release.yaml verify codesign, stapler validation, and symlink invocation
  Evidence: claimed 3be7904d3926: Read only on the runners. Locally: codesign verify/display output of a signed cli:build matches the patterns; mise http backend installed and ran a signed bundle through its symlink with a temporary HOME.
- [x] task release:snapshot remains credential-free locally and passes along with task check:scripts and task ci
  Evidence: ran 80a92c487878: task release:snapshot check:scripts ci
- [x] docs/development.md documents the updated macOS archive layout and release secrets
  Evidence: claimed 3be7904d3926: docs/development.md Releases section: archive layout, release environment secrets, 2027-02-01 certificate renewal; task check:format passes.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 80a92c487878: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 80a92c487878: git diff --exit-code main...HEAD -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 3be7904d3926: docs/development.md and the docs/design.md bundle layout updated to the implemented pipeline; design.md still says a notarized release build is not verified.
