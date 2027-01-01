---
id: ACRED-115
title: Say in doctor when the browser may not read the file with extension.save
status: todo
type: bug
priority: low
created: 2027-01-01T03:22:12Z
updated: 2027-01-01T03:22:12Z
---

`acred doctor` reads `ACRED_CONFIG` and `XDG_CONFIG_HOME`. The browser starts the host with none of the variables of the shell, so the host may read another file, and doctor then reports a value of `extension.save` that is not in effect.

### Found so far
- By the worker of ACRED-67, which warns of this for `extension.fill` in `checkExtension` (`internal/cli/extension.go`). Use the same check for both.
- It is safe for `save`: without the file the host asks. A person who set `deny` or `allow` in another file wonders why it has no effect.

## Acceptance criteria

- [ ] acred doctor warns when extension.save comes from a file that the browser does not read, as it does for extension.fill

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
