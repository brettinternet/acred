---
id: ACRED-157
title: Keep a typed sign-in page and open it from the popup
status: done
created: 2027-01-02T05:01:46Z
updated: 2027-01-02T05:53:35Z
---

The address of a site does two jobs: its path says where to go to sign in, and its origin where the account may be filled. Editing a site dropped a typed path, the popup could not open a site, and `f` refused on a tab of the site that has no sign-in form.

Decided with the owner on 2027-01-02. Matching stays by origin. Agents neither see the page nor open one.

- Forms of the terminal UI and the extension show the kept page in the row of its site, and keep the path that is typed there.
- The popup opens the page of an account, and signs in there where the extension was allowed the site. A click gives no access to a tab that it opens, so elsewhere it opens the page alone.
- `f` opens the kept page where the one tab of the account has no sign-in form.

## Acceptance criteria

- [x] A path typed for a site in the form of the terminal UI or the extension, for a new or an existing account, is the page to open, and the form shows it
  Evidence: ran fb18df924941: mise exec go -- go test -count=1 ./internal/cli ./internal/tui -run 'TestTUIFormSetsThePage|TestExtensionEditSetsThePage|TestFormShowsThePage'
- [x] A path removed from a site in a form opens the root again, and a page that the form does not show stays
  Evidence: ran fb18df924941: mise exec go -- go test -count=1 ./internal/cli ./internal/tui -run 'TestTUIFormSetsThePage|TestExtensionEditSetsThePage|TestFormShowsThePage'
- [x] The popup opens the page of an account in a new tab and signs in on an allowed site, and opens it alone on any other
  Evidence: ran fb18df924941: mise exec go bun -- go test -tags browser -count=1 ./internal/e2e -run '^TestPopupOpensThePage$'
- [x] f opens the kept page in a new tab where the one tab of the account has no sign-in form, and leaves that tab alone
  Evidence: ran fb18df924941: mise exec go bun -- go test -tags browser -count=1 ./internal/e2e -run '^TestTUIOpensAndSignsIn$'
- [x] No agent is given the page, and a fill is still decided by origin
  Evidence: ran fb18df924941: mise exec go -- go test -count=1 ./internal/cli -run TestAgentsAreNotGivenThePage
- [x] task ci passes, and no test was weakened
  Evidence: ran fb18df924941: mise exec -- task ci # task test:browser also passed on 2b7c59a; only expectations of the site row and the protocol number changed in tests

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran fb18df924941: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran fb18df924941: git diff --quiet --diff-filter=D caa8fca HEAD -- '*_test.go' # no test function removed and no Skip added in the diff of *_test.go since caa8fca
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran fb18df924941: mise exec -- task check:format # README, design.md, tui.md, extension-ui.md, privacy.md, store listing, account edit help
