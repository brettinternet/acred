---
id: ACRED-104
title: Give the whole command where the popup sends a person to the terminal for an http site
status: in-progress
type: bug
priority: low
created: 2027-01-01T00:50:10Z
updated: 2027-01-01T03:22:36Z
---

For a site over http on another computer, the popup says to use `acred account add`. That command refuses too without `--allow-http`, and says so only then.

### Found so far
- From the second verification of ACRED-69 at e0605e7. The rules for failures in `docs/extension-ui.md` allow a command that the person needs, and forbid advice that needs an option.

### Requirements
- Recommended: let the popup name the command with its option here, since it is the one way to do it, and say in the rules why this is the exception.

## Acceptance criteria

- [ ] Following what the popup says for an http site on another computer saves the account without a second refusal

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
