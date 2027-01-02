---
id: ACRED-146
title: List the accounts with an open tab first in the terminal UI
status: in-progress
type: feature
priority: medium
labels: [cli]
parent: ACRED-141
blocked_by: [ACRED-143]
refs: [docs/tui.md]
files: [internal/tui/, docs/tui.md]
created: 2027-01-02T03:55:07Z
updated: 2027-01-02T08:20:24Z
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

- [x] Accounts that an open tab fits are listed first, under a heading, and the cursor starts on the first of them
  Evidence: ran 97e8cc42afb7: mise exec go -- go test ./internal/tui -count=1 -run 'TestTabsMoveNoRowUntilAsked|TestFirstTabsLeaveAListThatWasMovedIn|TestListCountsTheTabsAnAccountFits'
- [x] A tab that opens or closes changes the marks and moves no row until R or a fill
  Evidence: ran 97e8cc42afb7: mise exec go -- go test ./internal/tui -count=1 -run 'TestTabsMoveNoRowUntilAsked|TestRWaitsForItsOwnReadOfTheTabs'
- [x] Scrolling, the filter, and [ ] work across both parts, and no row is wider or lower than the window
  Evidence: ran 97e8cc42afb7: mise exec go -- go test ./internal/tui -count=1 -run 'TestPartsAreMovedInAndFiltered|TestEveryRowFits'

## Definition of done

- [ ] task ci passes on the final commit
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 97e8cc42afb7: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && ! echo "$d" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"' # Assertions of the removed TAB column now expect the mark: "● 2 tabs" is "●2", "100 tabs" is "●100", and the e2e waits for "open" in tui_test.go and open_test.go wait for the heading
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 97e8cc42afb7: sh -c 'mise exec -- task check:format && grep -q "No row moves as tabs open and close" docs/tui.md && ! grep -q "TAB says" docs/tui.md && grep -q "those with one first" docs/design.md'

## Notes

Implemented on acred-146-open-tab-first; the parts are in internal/tui/parts.go. Self-reviewed, no open finding.
Not verified: DoD 1 is left unchecked. task ci cannot pass in this pane, whose sandbox blocks it: govulncheck cannot verify TLS, TestClearSparesALaterCopy gets no pasteboard, and smoke cannot decode the provisioning profile (security: Operation not permitted). task check passes (with STATICCHECK_CACHE in a writable directory), and every other package passes under task race. Chrome does not start here either, so the changed internal/e2e/tui_test.go was only vetted, not run. Next, outside the sandbox: task ci, then mise exec go -- go test -tags browser -run TUI -count=1 ./internal/e2e, which waits for the new "Open in Chrom" and "●2 " text.
Decisions: (1) The mark is before the name and the number right after it, as ●2; the table header stays above both parts. (2) Moving or filtering before a wanted read of the tabs ends drops that ordering, after R and a fill too. (3) If the browser stops answering later, the headings stay until R or a fill, since dropping them would move rows. (4) If it did not answer when asked, the list is put in order at its first answer, if the person has not moved. (5) [ goes to the start of the part and then to the previous one, as in bl. (6) After a store read, an account keeps its part, and a new one joins the part it fits if there are two.

Ready at 97e8cc4, which replaces 5360c25: internal/e2e/open_test.go:91 still waited for the removed TAB text and now waits for the heading. It was the only one left in the tagged tests, scripts, demo, and docs. Vetted with -tags browser,compiled,handcheck,pictures, also for Linux; not run here, where Chrome does not start. The supervisor reports task ci passing outside the sandbox at 5360c25, and runs it and the browser tests again; DoD 1 is left to them.
