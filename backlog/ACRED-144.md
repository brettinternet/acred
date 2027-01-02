---
id: ACRED-144
title: Show Accounts, Activity, and Status as tabs in the terminal UI
status: in-progress
type: feature
priority: medium
labels: [cli]
parent: ACRED-141
blocked_by: [ACRED-143]
refs: [docs/tui.md]
files:
  - internal/tui/
  - internal/cli/activity.go
  - internal/cli/tui.go
  - docs/tui.md
created: 2027-01-02T03:55:06Z
updated: 2027-01-02T08:20:50Z
---

Put the three screens in the title row as tabs, with a mark on those that need a look.

```text
 acred  [Accounts]  Activity ▲ 1  Status ✗                   keychain  Chrome 159
```

### Intent
Activity and Status are behind `l` and `s`, and nothing says that an agent was just refused or that a check fails until the person looks.

### Requirements
- `1` `2` `3` and `g t` `g T` change tabs. `l` and `s` are then free: ACRED-145 uses `l`. The line that says why an account cannot be read names the new key.
- The chosen tab is marked by more than color, also under `NO_COLOR`. The row replaces the title of each screen, such as `accounts  9`; the count and the filter stay in view.
- Activity has `▲` and the number of refusals of agents in the last 10 minutes, until a sign-in there succeeds or the tab is opened. Use the rule that the popup has, `refusedOn` in `internal/cli/activity.go`, not a second one. The record is read at the start, on `R`, and after a fill, and no store is read for it.
- Status has `▲` where a check warns and `✗` where one fails. The checks already run after each read of the store.
- **The store and the bound browser stay in view in every width where they are now**, with their `✗` and the SSH host, so that a fill never goes to one the person cannot see. The tabs that are not chosen give up their room first.
- An open account, a form, a file, and a backup show no chosen tab to leave by: a number there is typed or does nothing, so that nothing typed is lost.
- Each tab keeps its selection and filter.

## Acceptance criteria

- [x] 1 2 3 and gt gT change between Accounts, Activity, and Status, and each keeps its selection and filter
  Evidence: ran 3ec715c30118: mise exec go -- go test -count=1 ./internal/tui -run 'TestTabsKeepTheirSelectionAndFilter|TestKeysOfAPlaceAreApart|TestSequencesAndTheKeysOfBl'
- [x] An agent's refusal in the last 10 minutes marks Activity, and a check that fails or warns marks Status, without color too
  Evidence: ran 3ec715c30118: mise exec go -- go test -count=1 ./internal/tui ./internal/cli -run 'TestTabsAreMarkedWithoutColor|TestRefusedOn'
- [x] The store, the browser, their failures, and the SSH host stay in the title row at every width where they are now
  Evidence: ran 3ec715c30118: mise exec go -- go test -count=1 ./internal/tui -run 'TestTabsLeaveTheStoreAndTheBrowserInView|TestEveryRowFits'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 3ec715c30118: mise exec -- task ci # run by the supervisor outside the sandbox
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3ec715c30118: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && ! echo "$d" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 3ec715c30118: sh -c 'mise exec -- task check:format && grep -q "^## The title row" docs/tui.md && grep -q "tui.md#the-title-row" docs/design.md && grep -q "1, 2, and 3 show the accounts" internal/cli/tui.go && ! grep -q "shows it under .l." docs/design.md'

## Notes

Ready for supervisor verification at 3ec715c on acred-144-tui-tabs, with one Definition of Done entry open: task ci.
task ci: not passed here. It stops in `security`, where govulncheck cannot fetch its database (x509 OSStatus -26276). Its later stages were run one by one: `task check` passes with STATICCHECK_CACHE set to a writable directory. `task race` passes except TestClearSparesALaterCopy (internal/clipboard, not touched by this branch), where the pasteboard did not take the value. `task smoke` does not get past cli:build, where the signing certificate cannot be imported (Operation not permitted). `go test -tags browser -run TUI ./internal/e2e` fails because Chrome does not start (Operation not permitted). These look like limits of this session's sandbox; none was confirmed outside it. Unblock: run `task ci` and the browser test on this commit in an unrestricted shell, then check DoD 1.
Also looked at live in tmux at 100, 80, 60, 40 and 24 columns, with NO_COLOR and an SSH session, with an empty file store and a browser that does not answer. Accounts with open tabs were covered by the Go tests only.
Review: one self-review of the diff; no open finding.
Decisions: (1) The rule of refusals moved to activity.Refusals in internal/activity, and refusedOn calls it, so the popup and the tab share one. (2) The record is also read when Activity is opened, as before, besides the start, R and a fill. (3) Count and filter follow the chosen tab, [Accounts] 1/9 /git, and go to the status line where the title has no room. (4) An open account, a form, a file and a backup draw no tabs, and so no marks. (5) Activity stays on its newest entry until the person moves, then on the chosen entry.
Existing tests changed for the moved keys and the title text: l and s became 2 and 3, "accounts" became "Accounts", "status" became "[Status] ✗"; in TestSecretsDoNotStay the way out of an account by s became esc, 3, 1, enter, since s no longer leaves one.
Merge with ACRED-146: the title is in the new internal/tui/title.go; listBody and listLayout lost only their title row and the blank below it.
