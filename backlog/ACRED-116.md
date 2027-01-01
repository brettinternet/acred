---
id: ACRED-116
title: Say what the Linux keyring holds after an interrupted write
status: in-progress
type: bug
priority: low
created: 2027-01-01T03:32:45Z
updated: 2027-01-01T05:11:06Z
---

Three cases on Linux in which an error does not say, or says wrongly, what the keyring holds afterward.

### Found so far
- By the worker of ACRED-94, from reading `internal/vault/store_linux.go`, not run: a removal that is cancelled partway keeps the account, or a part of its older items, and reports only "context canceled". ACRED-94 made a save end once it has begun to write; a removal does not yet.
- The same: a `CreateItem` that is not answered within its time may still have saved. The error does not say that the new item may be in use.
- By the verifier of ACRED-94: if a passkey is put back and the older item cannot then be removed, the error says that the old passkey is lost and then that the new item is in use. The old passkey is in fact in use.

### Requirements
- The same rule for a removal as for a save: once it has begun to write, it ends.
- For the second, look at what is there after the failure, and say that, or say that it is not known and how to find out.

## Acceptance criteria

- [x] A removal that is cancelled after it began to write ends, and one cancelled before says that nothing changed
  Evidence: ran 70c4b722c6e9: sh -c 'out=$(sh scripts/test-linux-keyring.sh) && echo "$out" | grep -e "--- PASS: TestSecretServiceCancelledDelete " && echo "$out" | grep -e "--- PASS: TestSecretServiceInterruptedPut " && mise exec -- go test -count=1 -v ./internal/fill -run "^TestPasskeyPutBackStoreFailure$" | grep -e "--- PASS: TestPasskeyPutBackStoreFailure"'
- [x] After a save that the keyring did not answer in time, the error says which item is in use, or how to find out
  Evidence: ran 90b81c0db1d2: sh -c 'out=$(sh scripts/test-linux-keyring.sh) && for t in UnansweredPut EarlierPut/unanswered_create "EarlierPut/unanswered_removal,_carried_out" "EarlierPut/unanswered_removal,_not_carried_out"; do echo "$out" | grep -e "--- PASS: TestSecretService$t " || exit 1; done'
- [x] When a put-back passkey is in use and an older item could not be removed, the error says so
  Evidence: ran 70c4b722c6e9: sh -c 'out=$(sh scripts/test-linux-keyring.sh) && echo "$out" | grep -e "--- PASS: TestSecretServiceCancelledDelete " && echo "$out" | grep -e "--- PASS: TestSecretServiceInterruptedPut " && mise exec -- go test -count=1 -v ./internal/fill -run "^TestPasskeyPutBackStoreFailure$" | grep -e "--- PASS: TestPasskeyPutBackStoreFailure"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 70c4b722c6e9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 70c4b722c6e9: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $base HEAD -- "*_test.go")" && test "$(git diff $base HEAD -- "*_test.go" | grep -c "^-[^-]")" = 2 && ! git diff $base HEAD -- "*_test.go" | grep "^+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 90b81c0db1d2: Read at 90b81c0: the Linux store paragraph of design.md follows the refused and unanswered removal; README, docs, and help say nothing else about it
