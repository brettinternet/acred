---
id: ACRED-10
title: Provision Apple Developer App ID, Developer ID profile, and signing secrets
status: todo
type: task
priority: high
labels: [human, keychain, release, security]
milestone: m1
refs: [docs/design.md]
files: [packaging/macos/embedded.provisionprofile]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T19:34:02Z
---

Human-only Apple Developer portal and repository secret setup required to sign the macOS `acred.app` bundle for Data Protection keychain access and notarized releases.

### Design reference
See `docs/design.md` sections **Platforms → macOS** and **First milestone**.

### Why this needs a human
macOS only grants `kSecUseDataProtectionKeychain` to binaries whose code signature carries an `application-identifier` and `keychain-access-groups` entitlement authorized by an Apple-issued Developer ID provisioning profile inside an `.app` bundle. Creating the App ID, certificate, provisioning profile, and GitHub Actions signing/notarization secrets requires Apple Developer Portal credentials.

### Details
- The provisioning profile (`packaging/macos/embedded.provisionprofile`) is NOT secret (it ships inside every distributed `acred.app` bundle) and should be committed to the repository. Verify `task security` (Betterleaks) passes after committing it.
- The Developer ID Application certificate (`.p12`), certificate password, and App Store Connect notarization API key MUST remain secrets (local Keychain for dev builds, GitHub Actions repository secrets for releases).

## Acceptance criteria

- [ ] Human: Register explicit App ID cloud.brett.acred in the Apple Developer portal
- [ ] Human: Ensure a valid Developer ID Application certificate is installed locally for development builds and exported for CI
- [ ] Human: Issue a Developer ID provisioning profile for cloud.brett.acred bound to that certificate and commit it at packaging/macos/embedded.provisionprofile
- [ ] Human: Configure GitHub Actions repository secrets for macOS release signing and notarization (Developer ID certificate .p12 + passphrase, Team ID, and notarytool API key credentials)

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
