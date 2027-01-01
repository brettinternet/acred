---
id: ACRED-126
title: Offer the existing account in the add form of the terminal UI
status: in-progress
type: bug
priority: low
created: 2027-01-01T04:42:53Z
updated: 2027-01-01T06:12:07Z
---

Two gaps of the add and edit form in the terminal UI.

### Found so far
By the verifier of ACRED-46, by trying it in a pseudo-terminal at a7e00bc:
- Adding an account does not say that an account of the same website already has the username, and does not offer it, as `acred account add` and the popup do ("No second copy" in `docs/design.md`).
- In a small window, such as 24x8, a question that does not fit is cut. It shows no `y/n`, and `y` does nothing, with no word of why.

### Requirements
- Saving a second one anyway stays possible. Taking the existing one keeps its sites and adds the new ones, and says what is removed, as at the prompt of `account add`. Use what `account add` and the popup share.
- A question that cannot be shown whole still takes no yes.

## Acceptance criteria

- [x] Adding an account whose username an account of the same website has says so and offers that one, and a second one can still be saved
  Evidence: ran 1e6e34be3eb0: sh -c 'out=$(mise exec -- go test -count=1 -v -run "TestFormOffersTheExistingAccount|TestTUISavesAsAccountAddDoes" ./internal/tui ./internal/cli) && echo "$out" | grep -q -e "--- PASS: TestFormOffersTheExistingAccount" && echo "$out" | grep -q -e "--- PASS: TestTUISavesAsAccountAddDoes"'
- [x] A question that does not fit the window says so and how to go on
  Evidence: ran 1e6e34be3eb0: sh -c 'out=$(mise exec -- go test -count=1 -v -run TestQuestionThatDoesNotFit ./internal/tui) && echo "$out" | grep -q -e "--- PASS: TestQuestionThatDoesNotFit"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 1e6e34be3eb0: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 1e6e34be3eb0: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && test -n "$d" && ! echo "$d" | grep -E "^-([^-]|$)|^[+].*[.]Skip(f|Now)?[(]"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 1e6e34be3eb0: sh -c 'mise exec -- task check:format && grep -q "asks whether to edit that account instead" docs/design.md && grep -q "it is offered instead" docs/tui.md && grep -q "Window too small" docs/tui.md'
