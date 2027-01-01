---
id: ACRED-121
title: Say what happened in the page when an account is withheld
status: in-progress
type: bug
priority: low
created: 2027-01-01T04:05:18Z
updated: 2027-01-01T05:23:37Z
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

- [ ] The message for a withheld account says that the form was submitted or that values may be in the page only where that may be so

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
