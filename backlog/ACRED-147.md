---
id: ACRED-147
title: Show what agents may do in the terminal UI's account list
status: in-progress
type: feature
priority: medium
labels: [cli]
parent: ACRED-141
refs: [docs/tui.md]
files: [internal/tui/view.go, internal/tui/tui.go, docs/tui.md, docs/design.md]
created: 2027-01-02T03:55:07Z
updated: 2027-01-02T04:41:06Z
---

Replace the FIELDS column with AGENTS: `allow`, `confirm`, or `deny`.

### Intent
Which accounts an agent may use is what sets acred apart from another password manager, and the list does not say it. `acred account list` does. The fields are in the two lines below the list, and in the account.

### Requirements
- The setting is `AccountSummary.Agents`, which the list already has. `allow`, the default, is faint, and the other two are plain text. None is drawn as a failure.
- As the window narrows, SITE shrinks first, then USERNAME goes, and then AGENTS, which is still there at 80 columns. NAME stays.
- `/` finds an account by it too: `deny` leaves those that agents may not use.
- The fields of the selected account are still named below the list.

## Acceptance criteria

- [x] The list shows allow, confirm, or deny for each account at 80 columns and wider
  Evidence: ran e07b63416eec: mise exec go -- go test ./internal/tui -count=1 -run 'TestListSaysWhatAgentsMayDo|TestEveryRowFits'
- [x] Filtering by deny leaves the accounts that agents may not use
  Evidence: ran e07b63416eec: mise exec go -- go test ./internal/tui -count=1 -run TestListSaysWhatAgentsMayDo
- [x] docs/tui.md and docs/design.md describe the columns
  Evidence: ran e07b63416eec: sh -c 'grep -q '\''^- AGENTS is what'\'' docs/tui.md && grep -q '\''then USERNAME goes, and then AGENTS'\'' docs/tui.md && grep -q '\''username, sites, \[setting for agents\]'\'' docs/design.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e07b63416eec: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e07b63416eec: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"' # verifier read the test diff
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran e07b63416eec: sh -c 'mise exec -- task check:format && grep -q "^- AGENTS is what" docs/tui.md' # verifier read the docs diff against the code and the drawn list

## Notes

Ready to integrate: e07b634 on acred-147-agents-column. AGENTS replaces FIELDS in the list; SITE is cut first, then USERNAME goes, then AGENTS, which fits at 80 columns even with the widest NAME and TAB. The filter takes allow, confirm, or deny as a whole word, since a part of allow would keep nearly all accounts. Self-review of the diff found nothing to fix. task ci passes, and so do the browser TUI tests (go test -tags browser -run TestTUI ./internal/e2e). Keys and help untouched.
