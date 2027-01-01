---
id: ACRED-123
title: Act on a save that failed after it was written
status: in-progress
type: bug
priority: medium
created: 2027-01-01T04:32:31Z
updated: 2027-01-01T06:21:42Z
---

What calls a store does not yet use what ACRED-116 lets it say: `vault.ErrSaved`, a save that failed after the item was written and is in use, and `vault.ErrUnsettled`, one of which that is not known. Both come from the Linux keyring. The second case below can cost a passkey that works.

### Found so far
By the worker of ACRED-116, from reading, not run:
- `register` in `internal/fill/passkey.go`: when the first save of the key fails after the 55 seconds, the error of the store is replaced by "nothing was filled, so try again", also when the key was saved or may be. The wait of 25 seconds for an answer makes this reachable.
- `register`: when that first save replaces a passkey and returns `ErrSaved`, the page is not answered and the old passkey is not put back. The account then uses a key that no site has. The one that works is only in the older item, which the next save deletes.
- A failed restore can be reported as "nothing was restored" while the message inside says that the item was saved.
- A rename after a save that was not answered does not say that the account still has its old name.
- On Linux, a removal whose call is not answered does not say whether the account is still there. One cancelled while it waits for the save lock says only "lock accounts: context canceled".

### Requirements
- A key that was saved goes on to the page, since the save has taken. One of which it is not known is treated like an answer that was not confirmed: the old passkey is put back.
- Reproduce the first two with a store that fails so, before changing them.

## Acceptance criteria

- [x] A passkey whose first save was written although the store failed is given to the page, and one of which that is not known leaves the old passkey in use or says that it may be lost
  Evidence: ran db43786be51c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -v ./internal/fill -run 'TestPasskeyFirstSaveStoreFailure|TestPasskeyPutBackStoreFailure|TestPasskeyNotUndone'
- [x] A registration, restore, or rename whose save was written or may have been does not say that nothing was saved
  Evidence: ran db43786be51c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -v ./internal/fill ./internal/cli ./internal/vault -run 'TestPasskeyFirstSaveStoreFailure|TestRestoreStoppedAtAWrittenSave|TestRenameFailingHalfway|TestFileStoreChangeThatCannotBeSynced'
- [x] On Linux, a removal that was not answered says whether the account is still there, or how to find out
  Evidence: ran db43786be51c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c './scripts/test-linux-keyring.sh vault 2>&1 | grep -e "--- PASS: TestSecretServiceUnansweredDelete " -e "--- PASS: TestSecretServiceUnansweredBeforeDelete " -e "^ok " | wc -l | grep -qw 3'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran db43786be51c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran db43786be51c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -e "^-func Test" -e "^-.*t\.Skip" -e "^-.*t\.Error" -e "^-.*t\.Fatal" | wc -l | grep -qw 0'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran db43786be51c: mise exec -- task check:format # Verifier read each changed sentence of docs/design.md against the code and probed them; task check:format run at HEAD; no README or help text names these failures
