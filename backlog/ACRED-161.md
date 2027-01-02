---
id: ACRED-161
title: Decide whether a stored name that is also a flag gets the hint to use --
status: done
created: 2027-01-02T08:00:53Z
updated: 2027-01-02T15:29:21Z
---

Left over from ACRED-128, whose criterion fails as worded. An account or token stored under the name of a real flag of the command, such as --yes, given without --, gets no hint: acred account rm --yes says expected exactly one <name> argument. docs/design.md leaves this out on purpose, since the option is valid and acred cannot tell that a name was meant, and no name that acred saves starts with a hyphen. Recommended: reword the criterion of ACRED-128 to a name that is not an option of the command. Otherwise handleUsage in internal/cli/root.go needs the hint for a missing argument too.

## Acceptance criteria

- [x] The owner has chosen, and the criterion of ACRED-128 and the behavior agree
  Evidence: ran 07abe157b944: bash -c 'mise exec -- go test -count=1 -v ./internal/cli -run "^TestHyphenNameHint$" | grep -- "^--- PASS: TestHyphenNameHint"' # The owner chose to reword the criterion of ACRED-128, 2027-01-02

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 07abe157b944: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 07abe157b944: No code, test, or document changed: only the text of a criterion
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 07abe157b944: No code, test, or document changed: only the text of a criterion
