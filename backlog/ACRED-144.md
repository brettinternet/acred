---
id: ACRED-144
title: Show Accounts, Activity, and Status as tabs in the terminal UI
status: todo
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
updated: 2027-01-02T03:55:13Z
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

- [ ] 1 2 3 and gt gT change between Accounts, Activity, and Status, and each keeps its selection and filter
- [ ] An agent's refusal in the last 10 minutes marks Activity, and a check that fails or warns marks Status, without color too
- [ ] The store, the browser, their failures, and the SSH host stay in the title row at every width where they are now

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
