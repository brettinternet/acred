---
id: ACRED-113
title: Refuse an account name that later gets in the way
status: in-progress
type: bug
priority: low
created: 2027-01-01T02:56:40Z
updated: 2027-01-01T04:48:11Z
---

Two names are taken that make trouble later. Both found by the last verifier of ACRED-64.

### Found so far
- `account add` takes a name that starts with `-`, such as `-work`. A command that acred prints for it, such as `acred account edit '-...' --name short`, fails with "flag provided but not defined".
- `account edit --name` takes a long or non-ASCII name for an account that agents may use on a whole website. The next `acred backup` stops at it and says what to do, which works. The same rename is refused for an account with a command.

### Requirements
- One rule for what a name can be, in one place, for every way to give one. The file of a backup too.
- An account that already has such a name stays usable and can be renamed.

## Acceptance criteria

- [x] add, rename, save, and restore refuse a name that starts with a hyphen, saying what a name can be, and every command that acred prints for an account runs as printed
  Evidence: ran 78e1f31aae64: mise exec -- go test -count=1 ./internal/cli -run 'TestNameThatASaveRefuses|TestRenameRefused|TestSiteOrigin|TestHiddenNameIsPrintedEscaped|TestAccountAddAsks' # Add, rename and restore refusals and the rename that backup prints for -work and a hidden-character name run in these tests, and a suggested name past 999 saves; other printed account commands are built by vault.AccountCommand. The independent check at 1cc6e10 ran the printed commands
- [x] A rename to a name that stops the next backup is refused, or docs/design.md says why not
  Evidence: ran 78e1f31aae64: mise exec -- go test -count=1 ./internal/cli -run 'TestNameThatASaveRefuses|TestRestoreAsksBeforeAgentsGetAWholeWebsite|TestNoBackupHoldsACommandThatCannotBeApproved' # Refused: a name the rule rejects, and one too long for the command or whole-website question where a shorter one would fit

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 78e1f31aae64: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 78e1f31aae64: sh -c '! git diff "$(git merge-base main HEAD)" -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip\("' # No Test func removed and no Skip added. Expectations changed with the contract: [::1] suggests localhost; long and zero-width names in backup tests are replaced by many sites and covered as refused names; fill advice for a hidden-character name is the rename command
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 78e1f31aae64: sh -c 'grep -q "^### Names" docs/design.md && mise exec prettier -- prettier --check docs README.md' # The two sentences found untrue at 1cc6e10 are fixed: the suggested name is cut with its number, and Names says which messages repeat a name
