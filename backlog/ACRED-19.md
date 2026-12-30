---
id: ACRED-19
title: Implement Windows Credential Manager backend and release target
status: draft
type: feature
priority: low
labels: [keychain, release]
milestone: m3
blocked_by: [ACRED-3]
refs: [docs/design.md]
files:
  - internal/vault/store_windows.go
  - internal/vault/store_windows_test.go
  - scripts/release-check.sh
  - .github/workflows/release.yaml
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T19:58:58Z
---

Draft post-v0.1.0 task to add Windows support via Windows Credential Manager and Windows release archives.

### Design reference
See `docs/design.md` section **Platforms** ("Windows needs its backend and a release target, and nothing else.").

### Requirements
- Build-tagged `//go:build windows` implementation of `vault.Store` calling Windows Credential Manager (`advapi32.dll`: `CredReadW`, `CredWriteW`, `CredDeleteW`, `CredEnumerateW`) via `golang.org/x/sys/windows` with `CGO_ENABLED=0`.
- Target name convention `acred:<alias>` with `CRED_TYPE_GENERIC` and `CRED_PERSIST_LOCAL_MACHINE` or `CRED_PERSIST_ENTERPRISE` (local-only preference where supported).
- Update `store_other.go` build tag to `!darwin && !linux && !windows`.
- Keep the metadata and secret JSON together in the credential blob. `CredReadW` and `CredEnumerateW` return the blob anyway, and attribute values are limited to 256 bytes. Discard the secret part in `List` and `Metadata`. The blob itself is limited to 2560 bytes, so refuse a larger account clearly.
- Map missing entries to `unknown_account`, denied access to `store_denied`, unavailable store to `store_unavailable`.
- Add Windows release archive targets (`windows-x64`, `windows-arm64`) and native smoke tests to `scripts/release-check.sh` and `.github/workflows/release.yaml`.
- Promote from `draft` to `todo` when ready to target Windows releases.

## Acceptance criteria

- [ ] store_windows.go implements vault.Store over Windows Credential Manager with CGO_ENABLED=0
- [ ] Unit tests cover CRUD and error mapping without touching the host Credential Manager
- [ ] Release scripts and workflow package and smoke-test Windows archives cleanly
- [ ] task ci passes

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
