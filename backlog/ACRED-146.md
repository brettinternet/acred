---
id: ACRED-146
title: List the accounts with an open tab first in the terminal UI
status: todo
type: feature
priority: medium
labels: [cli]
parent: ACRED-141
blocked_by: [ACRED-143]
refs: [docs/tui.md]
files: [internal/tui/, docs/tui.md]
created: 2027-01-02T03:55:07Z
updated: 2027-01-02T03:55:07Z
---

Split the list in two: the accounts that an open tab fits, then the others.

```text
 Open in Chrome
▎● github           ann        github.com
 ● localhost-3000   admin      http://localhost:*

 Other accounts
   aws              ann        signin.aws.amazon.com
```

### Intent
The account wanted is nearly always one whose page is open. The popup lists those of the site first for the same reason (`docs/extension-ui.md`, The other accounts).

### Requirements
- Each part is in the order of the names. The cursor starts on the first account with an open tab. `●` and the number of tabs stay, and replace the TAB column.
- **No row moves under the person's hands.** The tabs are read every 5 seconds, and `f` sends a password. The list is put in order when the first answer of the browser comes, if the person has not moved yet, on `R`, and after a fill. In between only the marks change.
- A read of the store keeps the selection on the same account, as now.
- The filter looks in both parts, and a part with nothing in it goes, with its heading. Where no tab fits, or the browser does not answer, there are no headings.
- `[` and `]` go to the previous and next part. The cursor does not stop on a heading or a blank row, and both count as rows where the list is scrolled.

## Acceptance criteria

- [ ] Accounts that an open tab fits are listed first, under a heading, and the cursor starts on the first of them
- [ ] A tab that opens or closes changes the marks and moves no row until R or a fill
- [ ] Scrolling, the filter, and [ ] work across both parts, and no row is wider or lower than the window

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
