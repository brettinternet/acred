---
id: ACRED-94
title: Tell the truth about a passkey in rare interruptions
status: in-progress
type: bug
priority: low
labels: [security, cdp]
created: 2026-12-31T22:21:42Z
updated: 2027-01-01T03:58:45Z
---

Three rare cases that ACRED-82 leaves, in which the error says something untrue or too little about which passkey an account holds.

### Found so far
Seen by the verifier of ACRED-82 at 3b1858a, in `internal/fill/passkey.go` and `internal/vault/store_linux.go`.
- Two registrations for one account overlap, the second running whole between the first's save and its answer, and neither is confirmed. The second says that the old passkey was kept, but it puts back the first one's key, which no site confirmed. The first says that the old one is lost, which is true. If the second is confirmed, the first says that the passkey is lost and to add another, though the account holds one that works. The window is milliseconds, and at most the 5 seconds of a call.
- A first registration whose page stopped waiting, and whose key could not be taken out again: the error names nothing to do. If the account was deleted meanwhile, "run the command again" is not enough either.
- On Linux, by reading and not run: a cancel between `CreateItem` and `deleteItems` in `Put` leaves the new item as the newest and reports only "context canceled". For a replaced passkey that is the loss that ACRED-82 prevents elsewhere. It holds for any save.

### Requirements
- The smallest change that makes each message true. Prefer one registration per account at a time to following who saved what, if the store's lock or another existing one can give that.
- A save on Linux that has begun to write ends, whether or not its call was cancelled.

## Acceptance criteria

- [x] After two overlapping registrations of one account, the account holds a passkey that the site confirmed or the one it had, and each error says which
  Evidence: ran 2e60ad21820f: sh -c 'mise exec -- go test -count=1 -v ./internal/fill -run "^TestOverlappingRegistrations$" | grep -e "--- PASS: TestOverlappingRegistrations"'
- [x] Every error about a passkey that could not be taken out or put back says what to do
  Evidence: ran 2e60ad21820f: sh -c 'mise exec -- go test -count=1 -v ./internal/fill -run "^TestPasskeyNotUndone$" | grep -e "--- PASS: TestPasskeyNotUndone"'
- [x] On Linux, a save that is cancelled while it writes leaves either the old item or the new one, and says which
  Evidence: ran 2e60ad21820f: sh -c 'sh scripts/test-linux-keyring.sh | grep -e "--- PASS: TestSecretServiceCancelledPut"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 2e60ad21820f: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 2e60ad21820f: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $base HEAD -- "*_test.go")" && test "$(git diff $base HEAD -- "*_test.go" | grep -c "^-[^-]")" = 2'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 2e60ad21820f: docs/design.md (registration lock and what it does not cover, cache directory, Linux save, errors) and schema/config.schema.json match the implemented behavior; README and command help need no change
