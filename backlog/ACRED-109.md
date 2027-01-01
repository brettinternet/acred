---
id: ACRED-109
title: Say in the help of account edit who gets around --agents
status: todo
type: docs
priority: low
labels: [security]
blocked_by: [ACRED-71]
created: 2027-01-01T01:33:05Z
updated: 2027-01-01T01:33:05Z
---

The help of `acred account edit` says of `--agents` that none of it stops an agent with a shell. It leaves out an agent that debugs a browser with the acred extension, which can work the popup as a person, as `docs/design.md` says and as the verification of ACRED-71 reproduced for `acred mcp --account`.

### Requirements
- One sentence, in the words of `docs/design.md`. Look at the help of `account add --agents` and the README for the same.

## Acceptance criteria

- [ ] The help of every command that takes --agents names both kinds of agent that get around it

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
