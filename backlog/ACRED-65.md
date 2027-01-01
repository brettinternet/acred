---
id: ACRED-65
title: List every account in the popup, with this site first
status: in-progress
type: feature
priority: medium
labels: [extension, security]
parent: ACRED-47
blocked_by: [ACRED-49]
refs: [docs/extension-accounts.md]
files:
  - extension/
  - internal/cli/person.go
  - internal/extension/
  - internal/e2e/
  - docs/
created: 2026-12-31T18:15:20Z
updated: 2027-01-01T09:15:27Z
---

List the accounts of other sites in the popup, below those of the site in the tab, with a search once there are many.

### Intent
The popup knows only the site in the tab. People expect a password manager to hold all their accounts in one place, and here the others are reached only by opening their site or a terminal. It hurts most when a site's address changes, such as another localhost port: the popup says "No accounts", and the person saves the account a second time.

Design: `docs/extension-accounts.md`, section All accounts, with a picture. The owner asked for this on 2026-12-31. It takes back "One site, one list" in `docs/extension-ui.md`.

### What others do
- 1Password opens on suggestions for the site, and people ask how to get to the rest: https://www.1password.community/1password-at-home-31/accessing-all-items-stored-on-site-in-database-21367
- Bitwarden has suggestions above all items, and people with long lists ask why they are all there: https://community.bitwarden.com/t/the-new-ui-displays-lists-all-items-1000-on-the-first-screen-why/79854
- Bitwarden once kept suggestions unfiltered above the results of a search, which hid them: https://community.bitwarden.com/t/search-results-should-be-above-autofill-suggestions/78087

### Decided
- This site's accounts come first and have the keyboard, so opening the popup and pressing Enter signs in as before.
- A row of another site opens the account and never fills. Bitwarden fills after a warning; acred does not, because the origin rule is what protects a person from a lookalike site.
- Rows that do different things look different: `TOTP`, `↵`, and `⋯` on this site's, the site and `›` on the others.
- The popup is given names and sites of the others, and no username. `view` gives one when the account is opened.

### Found so far
Code as of `8f62c3c`, before ACRED-41.
- `answer` in `internal/cli/person.go` refuses a `list` that names no page: "No page means no accounts, never all of them". `Service.List(ctx, "")` returns all, and one read of the store is enough for both parts.
- `list()` in `extension/worker.js` answers with nothing when the tab shows no website. The popup then has a view of its own, `#nowhere`.
- What fits is the rule for a person in ACRED-56, the wider one. An account that fits by its website is not among the others.
- ACRED-52 puts the username in `listedAccount`. Leave it out of the others.
- ACRED-49 builds the account's view, and the approval for adding a site while keeping the secrets, which asks even under `extension.save: allow`.
- The header and the footer are sticky, and messages have a place kept above the footer. A search belongs under the header and stays in sight too.
- The picture was drawn with this, on top of `style.css`:

```css
search { position: sticky; z-index: 1; top: 48px; padding: 0 16px 8px; background: var(--paper); }
#list h2 { padding: 12px 16px 4px; }
#others { padding: 0 8px; }
#others button { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; min-height: 40px; padding-right: 4px; white-space: normal; text-align: start; }
#others b { flex: 0 1 auto; }
#others small { flex: 1; text-align: end; }
#others button::after { width: 32px; color: var(--quiet); content: "›" / ""; text-align: center; }
```

### Requirements
- As the document says. The arrow keys go through both parts of the list as one.
- The search has a label for screen readers, and says how many accounts it found. While it has the focus, the result that Enter uses has the gray background.
- "Add this site" is there only where the site could be saved: not without a website in the tab, and not for an `http` site that the extension refuses.
- The popup keeps its size while the person types. Nothing else that `docs/extension-ui.md` says under Keeping still changes.
- The socket for local processes and MCP get nothing more than today.
- An account that is `deny` for agents (ACRED-53) is listed, since the popup is a person's.
- `docs/design.md` says that the popup is given the name and sites of every account, and that an agent that debugs the browser can read them.

### Tests
- The answer to the popup has the others without a username, and the socket still has no way to ask for them.
- Another site's row, by click and by Enter: the account opens, the inputs of the page stay empty, and nothing is submitted. This is the boundary.
- "Add this site", declined: the account is as it was. Approved: it has one more site and the same secrets, is among this site's accounts, and fills.

### Out of scope
Opening an account's site from the popup, folders, favorites, an order by last use, searching usernames of the others, and the terminal UI, which lists every account already.

## Acceptance criteria

- [x] The popup lists the accounts of the site first, with the first one filled by Enter as before, and the rest under "Other accounts" with the site of each
  Evidence: ran dabbbba6a9df: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run '\''^(TestPersonFillsFromThePopup|TestPopupSearch|TestPopupOtherSites)$'\'' 2>&1 | awk '\''/^--- PASS/{p++} /^--- (FAIL|SKIP)|^FAIL/{f=1} /^(---|ok|FAIL)/{print} END{exit !(p==3 && !f)}'\'''
- [x] A row of another site opens the account, by click and by Enter, and nothing is ever filled on a page of a site that the account may not be filled on
  Evidence: ran dabbbba6a9df: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run '\''^(TestPopupOtherSites|TestPopupSearch|TestPersonShortcutAndRefusal)$'\'' 2>&1 | awk '\''/^--- PASS/{p++} /^--- (FAIL|SKIP)|^FAIL/{f=1} /^(---|ok|FAIL)/{print} END{exit !(p==3 && !f)}'\'''
- [x] "Add this site" on such an account adds the site of the tab once approved outside the browser, keeps every secret, and the account then fills there
  Evidence: ran dabbbba6a9df: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run '\''^(TestPopupOtherSites)$'\'' 2>&1 | awk '\''/^--- PASS/{p++} /^--- (FAIL|SKIP)|^FAIL/{f=1} /^(---|ok|FAIL)/{print} END{exit !(p==1 && !f)}'\'''
- [x] With more than eight accounts a search filters both parts by name and site as the person types, can be used with the keyboard alone, and does not resize the popup
  Evidence: ran dabbbba6a9df: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run '\''^(TestPopupSearch)$'\'' 2>&1 | awk '\''/^--- PASS/{p++} /^--- (FAIL|SKIP)|^FAIL/{f=1} /^(---|ok|FAIL)/{print} END{exit !(p==1 && !f)}'\'''
- [x] With no account for the site, or no website in the tab, the others are listed all the same
  Evidence: ran dabbbba6a9df: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run '\''^(TestPopupSearch|TestPersonShortcutAndRefusal)$'\'' 2>&1 | awk '\''/^--- PASS/{p++} /^--- (FAIL|SKIP)|^FAIL/{f=1} /^(---|ok|FAIL)/{print} END{exit !(p==2 && !f)}'\'''
- [x] The popup is given only the names and sites of the others, and MCP and the socket for local processes are given nothing more than before
  Evidence: ran dabbbba6a9df: sh -c 'mise exec -- go test -count=1 ./internal/cli -run '\''^(TestExtensionListNamesTheOthers|TestExtensionListFitsTheLimit|TestMCPListAccounts|TestMCPTools)$'\'' && mise exec -- go test -count=1 ./internal/extension -run '\''^TestSocketCarriesOnlyTheTransport$'\'''
- [x] docs/design.md and docs/extension-ui.md describe it, and say that an agent that debugs the browser can read the name and sites of every account
  Evidence: ran dabbbba6a9df: sh -c 'grep -q '\''read the name and sites of every account'\'' docs/design.md && grep -q '\''read the name and sites of every account'\'' docs/extension-ui.md && grep -q '\''### The other accounts'\'' docs/extension-ui.md && grep -q '\''Add this site'\'' docs/design.md && grep -q '\''other accounts not shown'\'' docs/extension-ui.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran dabbbba6a9df: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran dabbbba6a9df: sh -c 'git diff "$(git merge-base main HEAD)" -- '\''*_test.go'\'' | awk '\''/^-func Test/||/^[+].*t[.]Skip[(]/{f=1} END{exit f}'\''' # No test removed or skipped. One assertion changed with the requirement: TestPersonFillsFromThePopup no longer requires the other site's account 'elsewhere' to be absent from the popup, which now lists it.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed dabbbba6a9df: README, docs/design.md, extension-ui.md, extension-accounts.md, and code comments read against the change; no command help describes the popup's list.
