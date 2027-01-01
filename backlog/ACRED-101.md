---
id: ACRED-101
title: Tell sites truthfully whether a passkey can be backed up
status: in-progress
type: bug
priority: medium
labels: [security]
blocked_by: [ACRED-64, ACRED-83]
created: 2027-01-01T00:44:11Z
updated: 2027-01-01T03:18:23Z
---

acred tells a site that its passkey is not eligible for backup (WebAuthn BE=0), and with `acred backup` (ACRED-64) its private key can be copied to another machine.

### Found so far
- Raised by the worker of ACRED-64. `docs/design.md` says so under Passkeys, and that a sign-in has to say the same as the registration did, since a site compares the two. So a passkey keeps what it was registered with.
- BE says that the key can be copied, and BS that it is now. BE=1 with BS=0 is allowed. BE=0 with BS=1 is not.
- acred has no users yet, so passkeys registered before the change need no support beyond being refused or going on to say what they said.

### Requirements
- Recommended: register with BE=1, and keep what was said in the account, so that each sign-in says the same. Decide what BS says: acred knows of a backup that it made, and not of whether the file still exists.
- Say in `docs/design.md` what a site may do with it, such as one that accepts only passkeys that stay on a device. If such a site exists among the large ones, name it.
- The README and the help stay true.

## Acceptance criteria

- [x] A passkey registered by acred says that it can be backed up, and every sign-in with it says the same as its registration
  Evidence: ran 7f337d89e480: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestPasskey(Registration|SignIn)\$" ./internal/e2e 2>&1); code=$?; echo "$out"; [ $code = 0 ] && echo "$out" | grep -q -- "--- PASS: TestPasskeyRegistration" && echo "$out" | grep -q -- "--- PASS: TestPasskeySignIn" && mise exec -- go test -count=1 -run "^TestSignInWithPasskey\$" ./internal/fill' # Verifier also read the flags with its own relying party in headless Chromium: -48 -49 -50 -8 -7 -257 register 0x49, sign in 0x09 (0x0d with UV)
- [x] docs/design.md says what BE and BS tell a site, and why
  Evidence: ran 7f337d89e480: sh -c 'd=docs/design.md; rg -q "^### Backup flags" $d && rg -q -F -- "**BE** (backup eligible) is 1" $d && rg -q -F -- "**BS** (backed up) is always 0" $d && rg -q -F "not to set BS when that is uncertain" $d && rg -q -F "NIST SP 800-63B lets a verifier do" $d && rg -q -F "Microsoft Entra ID lets an organization" $d' # Verifier read the section and the cited WebAuthn, NIST SP 800-63B-4 and Microsoft Entra pages; they say what it says

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7f337d89e480: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7f337d89e480: sh -c 'b=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $b HEAD)" && ! git diff $b HEAD -- "*_test.go" internal/e2e/passkey.go | grep -E "^-func |^\+.*\.Skip(Now|f)?\("' # Verifier read the test diff: assertions only tightened or added
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 7f337d89e480: sh -c '! rg -n "not eligible for backup" README.md docs internal && rg -q "backup_eligible" docs/design.md && rg -q -F "can be backed up, not that it is" README.md && mise exec -- task check:format' # Verifier read the README and design.md diff against observed behavior; no command help speaks of backup
