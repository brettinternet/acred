---
id: ACRED-10
title: Provision Apple Developer App ID, Developer ID profile, and signing secrets
status: done
type: task
priority: high
labels: [human, keychain, release, security]
milestone: m1
refs: [docs/design.md]
files: [packaging/macos/embedded.provisionprofile]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T21:37:51Z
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

- [x] Human: Register explicit App ID cloud.brett.acred in the Apple Developer portal
  Evidence: ran 9414657b3b89: codesign --verify --deep --strict .worktrees/acred-10-provisioning-profile/acred.app # Apple-issued profile Acred authorizes application-identifier 4NQM9EVPZ3.cloud.brett.acred (explicit App ID)
- [x] Human: Ensure a valid Developer ID Application certificate is installed locally for development builds and exported for CI
  Evidence: ran 9414657b3b89: sh -c 'security find-identity -v -p codesigning | grep -q 796B22EA652F18763517EC139B4D7A5024C5E5B8' # Developer ID Application identity 796B22EA…E5B8 is valid locally; owner exported it as .p12 and uploaded it. It expires 2027-02-01, so the shared certificate, this profile, and the secrets need replacing by then. The uploaded .p12 has not been exercised in CI.
- [x] Human: Issue a Developer ID provisioning profile for cloud.brett.acred bound to that certificate and commit it at packaging/macos/embedded.provisionprofile
  Evidence: ran 9414657b3b89: .worktrees/acred-10-provisioning-profile/bin/acred --version # Profile lists certificate 796B22EA…E5B8, expires 2044-12-25; the bundle signed with it launches
- [x] Human: Configure GitHub Actions repository secrets for macOS release signing and notarization (Developer ID certificate .p12 + passphrase, Team ID, and notarytool API key credentials)
  Evidence: ran 9414657b3b89: sh -c 'test "$(gh secret list --repo brettinternet/acred --env release --json name --jq length)" = 5' # Stored in the GitHub environment release (main and v* tags only), not as repository-level secrets, matching tell: DEVELOPER_ID_P12_BASE64, DEVELOPER_ID_P12_PASSWORD, NOTARY_KEY_P8_BASE64, NOTARY_KEY_ID, NOTARY_ISSUER_ID. Names checked only; values untested until ACRED-17 uses them. Team ID 4NQM9EVPZ3 is not secret and goes in the workflow.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 9414657b3b89: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 9414657b3b89: git diff --exit-code 05c1ea7 9414657 -- '*_test.go' scripts/smoke.sh
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 9414657b3b89: docs/development.md no longer says the profile is missing; README and design.md still correctly say the live keychain is unverified (ACRED-13)
