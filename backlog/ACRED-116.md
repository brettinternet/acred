---
id: ACRED-116
title: Say what the Linux keyring holds after an interrupted write
status: todo
type: bug
priority: low
created: 2027-01-01T03:32:45Z
updated: 2027-01-01T03:32:45Z
---

Two cases on Linux in which an error does not say what the keyring holds afterward. Both by the worker of ACRED-94, from reading `internal/vault/store_linux.go`, not run.

### Found so far
- A removal that is cancelled partway keeps the account, or a part of its older items, and reports only "context canceled". ACRED-94 made a save end once it has begun to write; a removal does not yet.
- A `CreateItem` that is not answered within its time may still have saved. The error does not say that the new item may be in use.

### Requirements
- The same rule for a removal as for a save: once it has begun to write, it ends.
- For the second, look at what is there after the failure, and say that, or say that it is not known and how to find out.

## Acceptance criteria

- [ ] A removal that is cancelled after it began to write ends, and one cancelled before says that nothing changed
- [ ] After a save that the keyring did not answer in time, the error says which item is in use, or how to find out

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
