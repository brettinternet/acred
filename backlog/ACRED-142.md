---
id: ACRED-142
title: Open an account with enter and sign in with f
status: done
type: feature
priority: high
labels: [cli]
parent: ACRED-141
refs: [docs/tui.md]
files: [internal/tui/, docs/tui.md, docs/design.md, README.md]
created: 2027-01-02T03:55:05Z
updated: 2027-01-02T04:33:42Z
---

Make `enter` open the selected account, and `f` sign in with it.

### Intent
In a list, `enter` opens the row: bl, noon, lazygit, and k9s do so, and the owner expected it. Here it sends a password to a site, which is hard to take back, and the terminal UI does not know which page the person is looking at. The popup does, so there `Enter` keeps filling.

### Requirements
- `enter` on the list opens the account. `o` and `y` no longer do. Inside an account `enter` and `y` copy the selected value, as now.
- `f` signs in, as `enter` does now: through all its pages, opening the account's page where no tab fits. `F` stays the fill with options. They work on the list and in an open account.
- `f` in an open account offers the menu of tabs on `ambiguous_tab` too. `filled` in `internal/tui/fill.go` only reports the error there today.
- The status line of the list offers `f sign in` beside the help.
- Principle 1 of `docs/tui.md`, "Fill first", says what is now true: signing in takes one key from the list. `docs/design.md` (Terminal UI, Opening the page) and the README name the new keys.
- `enter` in the fill panel, on an activity entry, and in the form, file, and backup views stays.

## Acceptance criteria

- [x] enter on the list opens the account and starts no fill
  Evidence: ran 18529eb37160: mise exec go -- go test ./internal/tui -count=1 -run TestEnterOpensAndFSignsInThere
- [x] f signs in with the account from the list and from the open account, and both offer the tabs where several fit
  Evidence: ran 18529eb37160: mise exec go bun -- go test -tags browser -count=1 -run 'TestTUIFills|TestTUIOpensAndSignsIn|TestEnterOpensAndFSignsInThere|TestFillAsksForWhatWasChosen|TestLateTabMenuIsNotAnsweredFromAnotherAccount' ./internal/e2e ./internal/tui
- [x] docs/tui.md, docs/design.md, README.md, and the help in the terminal UI name the new keys and no longer say that enter signs in
  Evidence: ran 2113d857d685: sh -c 'mise exec -- go run ./cmd/acred tui --help | tr -s " \n" " " | grep -q "Enter opens the selected one to show or copy its values, f signs in with it" && mise exec -- go run ./cmd/acred account edit --help | grep -q "page that f in acred tui opens to sign in" && grep -q "f signs in, enter shows values" README.md && grep -q "Signing in takes one key from the list" docs/tui.md && ! grep -rnE "enter signs in" README.md docs internal --include=*.md --include=*.go' # supervisor read the help, README, docs/tui.md and docs/design.md on main; no text says that enter signs in from the list

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 18529eb37160: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 2113d857d685: sh -c 'd=$(git diff 2113d85^1 2113d85 -- "*_test.go"); test -n "$d" && ! echo "$d" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 2113d857d685: sh -c 'mise exec -- task check:format && mise exec -- go test -count=1 ./internal/tui ./internal/cli' # supervisor and verifier read the docs diff against the built behavior
