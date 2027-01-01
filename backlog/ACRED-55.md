---
id: ACRED-55
title: Follow a sign-in through all its pages
status: in-progress
type: feature
priority: medium
labels: [cli, mcp, extension, totp, security]
parent: ACRED-51
blocked_by: [ACRED-68, ACRED-41, ACRED-53, ACRED-56, ACRED-67]
files:
  - internal/fill/
  - internal/cli/
  - internal/extension/
  - extension/
  - internal/e2e/
  - docs/
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T11:10:37Z
---

One click, key press, or call signs in all the way, when a site asks for the username, the password, and the code on pages of their own.

### Intent
Such a sign-in takes three fills now. A person clicks, waits, and opens the popup again. An agent makes three calls and takes a snapshot between each. acred already knows what each page asks for, so it can go on by itself.

### Decided
- A sign-in follows by default, in every client. A fill with `--only` or `--no-submit` is one step, as today, so there is no new option.
- **A password or a code is given at most once.** If a page asks for one again, it was probably refused, and trying again can lock the account. acred stops there and says so.
- A submitted step is never turned into a failure by what comes after it. The result says how far it got and why it ended.

### Found so far
- `Filler.Fill` in `internal/fill/fill.go` does one step: it opens a realm, checks the origin, detects, reserves a code, reads the secret, fills, submits, and waits for the secret to leave. The further steps are the same again on the same target with the alias fixed.
- A new document closes the realm (`ErrGone`), which is how a step ends well. A page that swaps its fields by script stays in the same document, so look again there too.
- `docs/design.md`, under what was verified, says that the tab target survives a navigation to another origin.
- The popup's access comes from `activeTab`, which Chrome takes back when the tab goes to another origin. A sign-in that moves from `github.com` to `login.example.com` cannot go on without another click, unless the site was granted.
- The worker lets one person's fill use the tab "while that fill runs", so the whole sign-in has to be one fill to it.
- MCP clients built on the TypeScript SDK give up after 60 seconds, and a code can take 40 to come.
- ACRED-53, ACRED-56, and ACRED-67 are done before this, and each put a question into `Filler.Fill`. Carry each answer through the whole sign-in, so that no later page asks again.

### How it goes on
1. After a submit, stop at once if the account has nothing left to give: username, password, and code were all given or are not there.
2. Otherwise wait for the page to load, and look for a next step for up to 5 seconds after that.
3. A next step asks for something that was not given yet. A username may be filled again beside a password. A page that asks again for a password or a code ends it, whatever else it asks for.
4. Check the origin again, against the same account. Nothing is remembered from the last page.
5. Stop 55 seconds after the call began. A code whose turn comes later than that is not reserved. For an agent the 55 seconds include the wait for an approval (ACRED-53), so a slow answer can end a sign-in with `out_of_time` after a step was submitted, and the next call asks again. The owner chose this on 2026-12-31. For a person the time starts after an approval of the fill (ACRED-67).

### Requirements
- The result names every field that was filled, how many steps there were, and `ended`: `done`, `asked_again`, `other_site`, `unclear` when acred would have to choose between fields, `no_access`, or `out_of_time`. `submitted` keeps its meaning.
- The description of the MCP tool says that one call signs in through all pages, what each `ended` means, and when to call again. Keep it short, since every agent reads it.
- In the popup, `asked_again` is shown as a failure: "The site asked for the password again." `no_access` says "Continue on login.example.com", and the next click goes on. `done` is `✓`.
- The CLI prints the same in a line.
- `esc`, closing the connection, and a cancelled call clear a secret that is in the page at any step.
- A step that is left to the person to submit (ACRED-68) ends the sign-in, whether it is the first or a later one. Add a value of `ended` for it. The popup then closes without `✓`, and the next click goes on.
- An approval for an agent (ACRED-53) covers the whole sign-in.
- No later step starts while a page that was submitted is still showing the same fields.

### Tests
With the application of the end-to-end tests, over CDP and the extension:
- Username, password, and code on three pages, by navigation and by script in one document, take one call.
- A wrong password is submitted once.
- A redirect to a site that is not the account's gets nothing, and the result says so.
- A page after the sign-in with a search box and a newsletter form is left alone.

### Out of scope
Pressing anything else, such as "Stay signed in?" or a choice of second factor, and captchas.

## Acceptance criteria

- [x] A sign-in that asks for the username, password, and code on separate pages takes one click in the popup, one acred fill, and one call over MCP
  Evidence: ran: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser ./internal/fill ./internal/e2e -run 'TestFollowSignIn|TestTwoStepLogin|TestPersonFillsFromThePopup'
- [x] A password or a code is submitted at most once, and a site that asks again ends the sign-in with asked_again
  Evidence: ran a4bc28e21792: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser ./internal/fill ./internal/e2e -run 'TestFollowsASignIn|TestFollowSignIn|TestLaterPages'
- [x] Each step checks the page's origin again before the secret is read, and a page of another site gets nothing
  Evidence: ran a4bc28e21792: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser ./internal/fill ./internal/e2e -run 'TestFollowsASignIn|TestFollowSignIn|TestCodeAfterThePassword'
- [x] The result says which fields were filled and why the sign-in ended, and a page that comes after a submitted step never makes it a failure
  Evidence: ran a4bc28e21792: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -count=1 -tags browser ./internal/fill ./internal/e2e -run 'TestFollowsASignIn|TestLaterPages|TestNoCodeAfterTheDeadline|TestFollowSignIn'
- [x] An account without TOTP takes no longer to sign in than before once its password was submitted
  Evidence: ran a4bc28e21792: mise exec go -- go test -count=1 ./internal/fill -run TestStopsWithNothingLeft
- [x] A call over MCP ends within 60 seconds
  Evidence: ran a4bc28e21792: mise exec go -- go test -count=1 ./internal/fill -run TestNoCodeAfterTheDeadline # proves only that no later code is written past the deadline; the 60 s was measured by the verifier over MCP with pages of its own, at most 55.6 s at b352bde

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran a4bc28e21792: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran a4bc28e21792: bash -c 'b=$(git merge-base main HEAD); fail=0; for f in $(git ls-tree -r --name-only "$b" | grep '\''_test[.]go$'\''); do test -f "$f" || { echo "deleted $f"; fail=1; continue; }; for re in '\''^func (Test|Fuzz|Benchmark)[A-Za-z0-9_]*'\'' '\''t[.]Run[(]"[^"]*"'\'' '\''[{](page|name): "[^"]*"'\'' '\''^[[:blank:]]+[{]"[^"]*",'\''; do gone=$(comm -23 <(git show "$b:$f" | grep -oE "$re" | sort) <(grep -oE "$re" "$f" | sort)); test -z "$gone" || { echo "$f: $gone"; fail=1; }; done; done; if git diff "$b" HEAD -- '\''*_test.go'\'' | grep -E '\''^[+].*(Skip(f|Now)?[(]|testing[.]Short)'\''; then fail=1; fi; exit $fail' # no test file, test function, or named case removed and no skip added since the merge base; changed assertions read: one fill per sign-in, a sign-in goes on past the code page, and the popup says that a site asked for the password again
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed a4bc28e21792: read design.md (following, a code after a secret, activity, popup, CLI), extension-ui.md, tui.md, README, and the MCP description against a-e at this commit
