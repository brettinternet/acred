---
id: ACRED-160
title: Say in design.md when a sign-in that succeeds may leave the password in the page
status: draft
created: 2027-01-02T08:00:53Z
updated: 2027-01-02T08:00:53Z
---

Left over from ACRED-106, whose first criterion and docs entry still fail. The security section of docs/design.md says that a fill that submits and succeeds returns only after the password has left its field or was cleared. A sign-in that goes on to a later page succeeds and may leave it there: where that page stops answering, the connection is lost, its site is revoked, or the page puts the password back. Two fixes that listed the causes each left one out, and did not land; the branch fix-acred-106-later-page @ 1b18625 has the second. Recommended: rest the sentence on the result and not on causes, such as that a sign-in of several pages that ended failed, no_access, or out_of_time may leave the password in the last page. Probes that reproduced each case are named in the handoffs of ACRED-106.

## Acceptance criteria

- [ ] docs/design.md says the same as Cleanup about a later page that stops answering, is lost, is revoked, or puts the password back

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
