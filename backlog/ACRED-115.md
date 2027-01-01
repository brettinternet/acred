---
id: ACRED-115
title: Say in doctor when the browser may not read the file with extension.save
status: in-progress
type: bug
priority: low
created: 2027-01-01T03:22:12Z
updated: 2027-01-01T04:20:41Z
---

`acred doctor` reads `ACRED_CONFIG` and `XDG_CONFIG_HOME`. The browser starts the host with none of the variables of the shell, so the host may read another file, and doctor then reports a value of `extension.save` that is not in effect.

### Found so far
- By the worker of ACRED-67, which warns of this for `extension.fill` in `checkExtension` (`internal/cli/extension.go`). Use the same check for both.
- It is safe for `save`: without the file the host asks. A person who set `deny` or `allow` in another file wonders why it has no effect.

## Acceptance criteria

- [x] acred doctor warns when extension.save comes from a file that the browser does not read, as it does for extension.fill
  Evidence: ran 373fef88a161: mise exec -- go test ./internal/cli -run '^TestDoctorSettingsTheHostMayNotRead$' -count=1 -v

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 373fef88a161: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 373fef88a161: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $base HEAD)" && ! git diff $base HEAD -- "*_test.go" | grep -E "^-[^-]|^\+.*Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 373fef88a161: sh -c 'grep -q "says what .~/.config/acred/config.yaml. gives" docs/design.md && mise exec -- task check:format' # docs/design.md: doctor table row and paragraph, and the extension.fill bullet, describe the implemented warning; no help text mentions it; README unaffected. Command checks the new sentence and formatting.
