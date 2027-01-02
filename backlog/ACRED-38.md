---
id: ACRED-38
title: Prepare the extension for the Chrome Web Store
status: in-progress
type: feature
priority: medium
labels: [extension, release]
blocked_by: [ACRED-40, ACRED-41, ACRED-47, ACRED-66]
created: 2026-12-31T16:07:54Z
updated: 2027-01-02T05:03:08Z
---

Make everything about the extension ready for a store listing, short of uploading it.

### Intent
The extension can only be installed from a checkout with `task extension:build`, loaded unpacked in developer mode, and it never updates. A store listing fixes that.

### Found so far
- `checkScript` in `internal/fill/fill.go` refuses a fill unless the extension's page script digest equals the one acred was built with. `internal/extension/host.go` and `client.go` also require an equal `protocolVersion`. Any release that changes either breaks fills until both halves are updated, and store review adds a delay that acred does not control. With no users that is accepted, and nothing here makes releases work together. ACRED-39 asks again before the listing is public.
- `extension/manifest.json` has a hardcoded version of `0.1.0`. ACRED-40 adds the icons and the finished interface.
- `extension:build` copies files to `bin/extension`; nothing makes a zip.
- `docs/design.md`, the README, and the help of `acred extension` say to load the extension unpacked.

### Requirements
- Keep refusing an extension and an acred that do not match. The message says which releases they are and how to update each, whether the extension came from the store or a checkout.
- Add a task target that builds the store zip, with the manifest version taken from the release version. Unpacked builds keep working.
- Check whether the store accepts a manifest with `key`, and leave it out of the zip if not. The pinned ID itself is settled in the publishing task.
- Draft the listing: description, screenshots of the interface with the accounts of ACRED-47, a single-purpose statement, a justification for each permission that the manifest then has, data-use answers, and a privacy policy that can be linked publicly. Today the permissions are `activeTab`, `nativeMessaging`, `scripting`, `storage`, and the optional host permissions, and ACRED-66 adds `contextMenus`. The answers must cover everything that then passes through the extension: a file of passwords that the person imports (ACRED-79), and what acred sends to the browser, which is the usernames of a site's accounts (ACRED-52), the names and sites of all accounts (ACRED-65), the plain values of an account that is opened, and a stored secret when the person shows it. State that the extension needs acred installed.
- Keep the docs saying unpacked until a listing is live.

### Out of scope
Uploading or submitting, changing the pinned ID, uploads from CI, Firefox, Safari, and a separate Edge listing.

## Acceptance criteria

- [x] An extension and an acred of different releases that do not match are refused with browser_unavailable and a message that names both releases and how to update each
  Evidence: ran 3aec63ca96aa: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestHostRefusesAnotherProtocol|TestHostAfterARefusedOne|TestDialRefusesAnotherHost|TestFillRefusesAnotherPageScript|TestExtensionOfAnotherRelease|TestExtensionOfAnotherProtocol|TestExtensionConnectsToAnUpdatedAcred)$' ./internal/extension ./internal/e2e # Each way the two can differ: the host refusing the extension's protocol, at a terminal, over MCP, and after the browser closed or acred was updated; acred refusing another host; and other scripts
- [x] One task target builds a store zip with the release version in its manifest, with icons and nothing beyond the files the extension needs
  Evidence: ran 3aec63ca96aa: mise exec -- task extension:package VERSION=0.2.0
- [x] The contents of the zip load unpacked and pass the browser tests of the extension transport
  Evidence: ran 3aec63ca96aa: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestTransports|TestExtension.*)$' ./internal/e2e # The tests unpack the zip of extension:package, adding only the key and their sites. All of task test:browser passed at this commit too
- [x] Listing text, a justification for each permission, screenshots, and a privacy policy are committed and match what the extension does
  Evidence: ran 3aec63ca96aa: sh -c 'set -e; for p in $(jq -r ".permissions[], .optional_host_permissions[]" extension/manifest.json); do grep -qF "$p" docs/store/listing.md; done; test -s docs/privacy.md; test "$(file docs/store/*.png | grep -c "1280 x 800")" = 5' # Checked against messages.ts, realms.ts, and person.ts, which did not change since. The command finds each permission of the manifest justified, and five pictures of 1280x800

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 3aec63ca96aa: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3aec63ca96aa: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -U0 -- "*_test.go" | grep -E "^\+.*\.Skip(f|Now)?\(|^-func Test"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 3aec63ca96aa: sh -c 'set -e; grep -q "load .bin/extension. unpacked" README.md; grep -q "Load .bin/extension. unpacked" docs/development.md; grep -q "load bin/extension unpacked" internal/cli/extension.go; grep -q "answers each connection to its socket with the refusal and both releases" docs/design.md' # The three still say to load unpacked, and design.md says what a host that refuses the extension does and that acred writes the message. Read against the code
