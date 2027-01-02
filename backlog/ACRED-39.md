---
id: ACRED-39
title: Publish the extension to the Chrome Web Store
status: todo
type: chore
priority: medium
labels: [extension, release, human]
blocked_by: [ACRED-38, ACRED-153]
created: 2026-12-31T16:07:57Z
updated: 2027-01-02T04:12:18Z
---

Publish the extension to the Chrome Web Store, which Edge and Brave can also install from, and point the docs at the listing.

Human-only: the developer account, the upload, the declarations, and the submission. Agents may make the repository changes in steps 3, 4, 5, and 7. Never record account credentials or an extension private key in this repository.

### Steps

1. Register or choose the Chrome Web Store developer account.
2. Upload the zip as a draft, without submitting it, and note the ID the store gives it. The host accepts only the ID pinned as `ID` in `internal/extension/protocol.go`, which comes from `key` in `extension/manifest.json`.
3. If the store's ID differs, either keep the current one, if the store allows it and its private key still exists, or adopt the store's: copy the item's public key from the developer dashboard into `key`, and update `ID`. Unpacked and store builds then share one ID, so acred still accepts only one.
4. If the ID changed, release acred with it before the listing goes public. Reload your own unpacked extension and run `acred extension install` again.
5. Decide whether releases must work together from here on. The store and Homebrew update the two halves at different times, and a mismatch refuses to fill. If they must, change the note on backward compatibility in `AGENTS.md`, and settle a rule before the listing is public, such as a short list of released page scripts that acred still accepts.
6. Fill in the listing from the prepared text, answer the privacy questions, and submit for review.
7. Once it is live, install it from the store in an ordinary Chrome profile, fill a sign-in, and update the README, `docs/design.md`, `docs/development.md`, and the help of `acred extension`.

### Out of scope
Uploads from CI, a separate Edge listing, Firefox, and Safari.

## Acceptance criteria

- [ ] The listing is public, and its extension ID is the one acred pins and the one an unpacked build has
- [ ] A released acred accepts the store extension: installed from the store in an ordinary Chrome profile, it fills a sign-in
- [ ] The README, docs, and acred extension help give the store listing as the way to install, and unpacked loading as the way to develop

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
