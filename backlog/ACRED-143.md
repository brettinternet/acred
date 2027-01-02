---
id: ACRED-143
title: Find and run the terminal UI's actions with ?
status: in-progress
type: feature
priority: medium
labels: [cli]
parent: ACRED-141
blocked_by: [ACRED-142]
refs: [docs/tui.md]
files: [internal/tui/, docs/tui.md, docs/design.md]
created: 2027-01-02T03:55:06Z
updated: 2027-01-02T04:58:59Z
---

Replace the help screen with a list of actions that is searched by typing and runs the chosen one.

```text
╭ github ─────────────────────────────────────────────╮
│ › 2fa▏                                              │
│                                                     │
│ ▎ Copy TOTP code                                  t │
│   Show TOTP code                                  v │
╰─────────────────────────────────────────────────────╯
```

### Intent
The keys are written twice, in the `switch` of each screen and in `helpColumns` in `internal/tui/view.go`, and nothing keeps the two the same. A person who forgets a key reads the whole table.

### Requirements
- One catalog has each action's name, keys, other words, and the screens it works on. Dispatch, this list, and the keys in the status line are read from it, and `helpColumns` goes. bl's is in `~/dev/me/backlog/internal/tui/keymap.go`, and its list in `launcher.go`. Copy the idea and not the size: no remapping, no configured actions.
- `?` and `:` open it over the screen, titled with the selected account. Typing filters by name, key, and other words, each typed word on its own and in any order, such as `2fa` and `otp` for TOTP, `login` for sign in, and `delete` for remove. `↓` `↑` `ctrl+n` `ctrl+p` move, `enter` runs the action, and `esc` closes it.
- The actions of the selected account come first, then the rest. One that cannot run says why in place of its key, such as `no TOTP`, and `enter` then does nothing.
- The keys of the form, the import, and the passphrase of a backup can still be looked up: where `?` is typed text, by the status line, and from the lists, by this list, where they do not run.
- On the screen of a made passphrase nothing that leaves it can be run, as now.
- A catalog binding can be a sequence. `g g` replaces `g`, `ctrl+g` does what `esc` does, and `R` replaces `r`, as in bl.
- It fits a 24x8 window, and is legible under `NO_COLOR`.

## Acceptance criteria

- [x] Typing 2fa after ? leaves the actions of the TOTP code, and enter runs the chosen one
  Evidence: ran 85d9eff0b10f: mise exec go -- go test ./internal/tui -count=1 -run TestActionsAreFoundAndRun
- [x] An action that cannot run on the selected account says why and does not run
  Evidence: ran 85d9eff0b10f: mise exec go -- go test ./internal/tui -count=1 -run 'TestActionsAreFoundAndRun|TestActionsDoNotRunOnAnotherAccount|TestActionsKeepAMadePassphrase|TestHideShowsNoSecret'
- [x] Each key is defined once: dispatch, the list, and the status line read one catalog, and helpColumns is gone
  Evidence: ran 85d9eff0b10f: sh -c '! grep -rnE "helpColumns|helpScreen|listMove|case \"(enter|esc|ctrl|[a-zA-Z/?])" internal/tui --include=*.go --exclude=*_test.go --exclude=line.go && mise exec go -- go test ./internal/tui -count=1 -run "TestKeysOfAPlaceAreApart|TestEscIsNamedOnceForWhatItDoes"'
- [x] gg, ctrl+g, and R work as in bl, and docs/tui.md lists them
  Evidence: ran 85d9eff0b10f: sh -c 'grep -qF "ctrl+g" docs/tui.md && grep -qE "^\| .R. +\| Read the store" docs/tui.md && grep -qE "\| .j. .k. .* .gg. .G. " docs/tui.md && mise exec go -- go test ./internal/tui -count=1 -run "TestSequencesAndTheKeysOfBl|TestStoreIsReadOnlyAtTheStartAndOnR"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 85d9eff0b10f: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 85d9eff0b10f: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && ! echo "$d" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 85d9eff0b10f: sh -c 'mise exec -- task check:format && grep -q "Finding an action" docs/tui.md && grep -q "tui.md#finding-an-action" docs/design.md && grep -q "site, and AGENTS" docs/tui.md && mise exec -- go run ./cmd/acred tui --help | grep "to find a key"'

## Notes

Ready at 3a6ba66. The catalog is internal/tui/keymap.go and the list internal/tui/actions.go. task ci and the TUI browser tests (-tags browser -run TUI ./internal/e2e) pass. Self-reviewed, no open finding.
Decisions: (1) From the accounts, copying a username, password, or code and showing a password or code run from the list by opening the account; u p t themselves still wait for ACRED-145, so their key is listed there as "account t". (2) While the list is open, an ambiguous_tab refusal is shown as the error and no tab menu opens, since what is typed would choose a tab. Two cases of TestLateTabMenuIsNotAnsweredFromAnotherAccount changed for it: "help of the same open" now expects no menu and no fill. (3) If the account or screen under the list changes, every action says "changed" and none runs. (4) The first action of each screen sends no password.
Next: supervisor verifies and merges.

Rebased onto main at 3dc6820; ready at 6a869c4, which replaces 3a6ba66. Conflicts: docs/design.md, docs/tui.md, internal/tui/tui.go. Kept from main: the AGENTS column, its narrowing order, the filter by the whole words allow, confirm and deny, and their text. Kept from this branch: the catalog, the ? list, gg, ctrl+g and R. listMove, which main only carried along, stays removed for the catalog. ACRED-147 added no key; its filter text is in the key table of docs/tui.md. All criteria and DoD entries recorded again at the new head; task ci and the TUI browser tests pass. The decisions of the earlier note stand. Next: supervisor verifies and merges.

Fixed the verifier's two gaps at 85d9eff, on top of 6a869c4. A: Show value is no longer found by hide. The list hides a shown value as it opens, so nothing in it that hide finds can show one; the only match left is the form's ctrl+o, which does not run there (TestHideShowsNoSecret). B: a line offers esc to cancel a fill, a reveal or a read only where esc does that now, by one rule (escCancels), and the right side does not name it a second time. That also covers a read in an open account and in activity, a read under the options of a fill, and a fill beside a backup (TestEscIsNamedOnceForWhatItDoes). Both tests fail without the fix. All criteria and DoD entries recorded again; task ci and the TUI browser tests pass. Next: supervisor verifies and merges.
