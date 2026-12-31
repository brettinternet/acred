---
id: ACRED-38
title: Prepare the extension for the Chrome Web Store
status: todo
type: feature
priority: medium
labels: [extension, release]
blocked_by: [ACRED-40, ACRED-41, ACRED-47]
created: 2026-12-31T16:07:54Z
updated: 2026-12-31T17:45:20Z
---

Make everything about the extension ready for a store listing, short of uploading it.

### Intent
The extension can only be installed from a checkout with `task extension:build`, loaded unpacked in developer mode, and it never updates. A store listing fixes that, but the store and Homebrew then update separate halves at separate times, which acred does not tolerate today.

### Found so far
- `checkScript` in `internal/fill/fill.go` refuses a fill unless the extension's page script digest equals the one acred was built with. `internal/extension/host.go` and `client.go` also require an equal `protocolVersion`. Any release that changes either breaks fills until both halves are updated, and store review adds a delay that acred does not control.
- `extension/manifest.json` has a hardcoded version of `0.1.0`. ACRED-40 adds the icons and the finished interface.
- `extension:build` copies files to `bin/extension`; nothing makes a zip.
- `docs/design.md`, the README, and the help of `acred extension` say to load the extension unpacked.

### Requirements
- Settle a compatibility rule for the page script and the protocol, and record it in `docs/design.md`. One candidate is that acred accepts the digests of a short, explicit list of released page scripts whose operations it still speaks. Cover both an older extension with a newer acred and a newer extension with an older acred, which cannot know a later digest. Do not simply drop the digest check.
- Add a task target that builds the store zip, with the manifest version taken from the release version. Unpacked builds keep working.
- Check whether the store accepts a manifest with `key`, and leave it out of the zip if not. The pinned ID itself is settled in the publishing task.
- Draft the listing: description, screenshots of the interface with the accounts of ACRED-47, a single-purpose statement, a justification for each of `activeTab`, `nativeMessaging`, `scripting`, `storage`, and the optional host permissions, data-use answers, and a privacy policy that can be linked publicly. The answers must cover what ACRED-47 sends to the browser: a username when an account is opened, and a stored secret when the person shows it. State that the extension needs acred installed.
- Keep the docs saying unpacked until a listing is live.

### Out of scope
Uploading or submitting, changing the pinned ID, uploads from CI, Firefox, Safari, and a separate Edge listing.

## Acceptance criteria

- [ ] A fill works between an acred and an extension of different releases within the documented compatibility rule, in both directions, and outside it is refused with a message naming the fix
- [ ] A page script outside the compatibility rule is still refused with browser_unavailable
- [ ] One task target builds a store zip with the release version in its manifest, with icons and nothing beyond the files the extension needs
- [ ] The contents of the zip load unpacked and pass the browser tests of the extension transport
- [ ] Listing text, a justification for each permission, screenshots, and a privacy policy are committed and match what the extension does

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
