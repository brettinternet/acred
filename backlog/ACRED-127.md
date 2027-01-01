---
id: ACRED-127
title: List the accounts that can be read when one cannot
status: in-progress
type: bug
priority: medium
created: 2027-01-01T05:04:11Z
updated: 2027-01-01T05:10:23Z
---

One account or token that cannot be read makes `acred account list` and `list_accounts` fail for all the others, and with them a fill that names no account.

### Found so far
- By the worker of ACRED-125, in its tests: a damaged file of an account or a token in the file store does so. `docs/design.md` says that the whole listing fails.
- By the worker of ACRED-117, by running it: a stored account with a further field named `passkey` does so too.

### Requirements
- The accounts that can be read are listed. A person is told of each that cannot be: its name or file, why, and how to remove or mend it, and the command still ends with an error, so that a script does not take the list for the whole.
- An agent is told that there is one that cannot be read, in the words of ACRED-125, beside the list. A fill that names no account goes on only if leaving it out cannot hide that the choice is ambiguous; otherwise it is refused as now.
- A key that is missing or wrong, a store that does not answer, and a directory that is refused still fail the whole.
- No account is dropped from a list without a word. A backup still refuses.

## Acceptance criteria

- [ ] With one account or token that cannot be read, acred account list shows all the others, says which cannot be read and what to do, and ends with an error
- [ ] list_accounts gives an agent the others and says that one cannot be read, without its name
- [ ] A fill that names no account is not made where the account that cannot be read might also have fitted

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
