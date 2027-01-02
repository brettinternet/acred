---
id: ACRED-121
title: Say what happened in the page when an account is withheld
status: done
type: bug
priority: low
created: 2027-01-01T04:05:18Z
updated: 2027-01-02T03:55:36Z
---

When an account is withheld from an agent because it changed during the call, the message that takes the place of the error says less than acred knows, or something that did not happen.

### Found so far
By the verifier of ACRED-103, by trying it, with `withheld` in `internal/fill/fill.go`:
- After a disabled button or a changed field, and even for `--only username,password`, it says that the form may have been submitted and that the values may still be in the page, when nothing was submitted and the password was cleared.
- Where the page aborted the request of a sign-in with a passkey, it says that acred answered the request. An account that did not change is told that the page did not take the passkey.
- When the account is removed while a passkey is added, it says that a new passkey was saved or could not be taken out, though it went with the account. This wording is older than ACRED-103.
- From reading, not run: if the lookup of the account itself fails, because the store is unavailable or slow, an account that did not change is withheld too, and what the store advises is lost.

### Requirements
- Say what is known of the page: submitted or not, cleared or not. That does not name the account.
- ACRED-106 and ACRED-98 work on the words for a page that keeps what was filled. Use theirs.

## Acceptance criteria

- [x] The message for a withheld account says that the form was submitted or that values may be in the page only where that may be so
  Evidence: ran c7723d2804b9: sh -c 'mise exec -- go test -count=1 -run "Withheld|AccountGone|DeniedAccount|PasskeyNotUndone|PasskeyAccountDenied|PasskeyPutBack|AfterDetection" ./internal/fill/ && mise exec -- go test -overlay /tmp/acred-audit/epcZi7/overlay.json -count=1 -run "^(TestAssertPage|TestAssertSlow)\$" ./internal/cli/'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3b0345940ce8: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip(Now|f)?\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 3b0345940ce8: Read by the supervisor at c228faa: the failure contract, Fill and submit, and Registering in docs/design.md against fill.go and passkey.go. a18af0a changes two expected messages of ACRED-122.
