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
updated: 2027-01-02T04:35:07Z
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

- [ ] Typing 2fa after ? leaves the actions of the TOTP code, and enter runs the chosen one
- [ ] An action that cannot run on the selected account says why and does not run
- [ ] Each key is defined once: dispatch, the list, and the status line read one catalog, and helpColumns is gone
- [ ] gg, ctrl+g, and R work as in bl, and docs/tui.md lists them

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
