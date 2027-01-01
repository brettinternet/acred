---
id: ACRED-103
title: Do not name an account that was just denied to agents
status: in-progress
type: bug
priority: low
labels: [security]
blocked_by: [ACRED-83]
created: 2027-01-01T00:50:10Z
updated: 2027-01-01T03:24:23Z
---

An agent can be told the name of an account that the person denied to agents while the question was open.

### Found so far
- By reading, in the second verification of ACRED-69 at e0605e7, and not tried: an agent fills without a name, a `confirm` account matches, the person sets it to `deny` while the question is open and then approves. The fill fails with "the account changed while you were asked", and `details.alias` names the account, which an agent is otherwise not told about. See the deferred `ofAccount` in `internal/fill/fill.go`.

### Requirements
- Try it first. If it holds, such a failure does not name the account over MCP or the CLI, unless the caller named it. Check the sign-in with a passkey too, which names the account the same way.

## Acceptance criteria

- [ ] A fill without a name, of an account set to deny during the question, fails without the name of the account in its message or details

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
