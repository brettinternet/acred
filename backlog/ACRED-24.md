---
id: ACRED-24
title: Renew Developer ID signing certificate before 2027-02-01
status: todo
type: chore
priority: high
labels: [release, human]
due: "2027-01-25"
created: 2026-12-30T21:44:52Z
updated: 2026-12-30T21:44:52Z
---

The Developer ID Application certificate used for releases expires on 2027-02-01, together with the Apple intermediate that issued it. After that, new releases cannot be signed. Existing releases carry a secure timestamp and keep working.

Human-only: agents must not create, export, read, or upload the private key, the `.p12`, or its password. Never record them in this repository. Agents may check secret names and run the credential check.

## Steps

1. If a replacement does not exist yet, create a Developer ID Application certificate for the same team, choosing the G2 Sub-CA. Do not revoke the old certificate.
2. Export it with its private key as a password-protected `.p12` outside the checkout.
3. Reissue the Developer ID provisioning profile for `cloud.brett.acred` with the new certificate and commit it at `packaging/macos/embedded.provisionprofile`. The old profile does not authorize the new certificate.
4. Replace `DEVELOPER_ID_P12_BASE64` and `DEVELOPER_ID_P12_PASSWORD` in the `release` environment. The notary secrets do not change.

The same certificate signs tell, DisplayPanel, unsound, HyperWindow, and linkding-extension. The first three have their own backlog task. HyperWindow (`docs/releasing.md`) and linkding-extension (`safari/README.md`) have no backlog, so they are tracked here.

## Acceptance criteria

- [ ] New certificate is a Developer ID Application certificate for the same team, issued by the G2 intermediate
- [ ] The reissued profile is committed, and task cli:build produces an acred.app signed with the new certificate that passes codesign --verify --strict and launches
- [ ] Both DEVELOPER_ID_P12_* secrets in the release environment are updated (names and dates only recorded)
- [ ] HyperWindow release environment secrets DEVELOPER_ID_P12_BASE64 and DEVELOPER_ID_P12_PASSWORD are updated
- [ ] linkding-extension repository secrets DEVELOPER_ID_P12 and DEVELOPER_ID_P12_PASSWORD are updated

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
