---
id: ACRED-141
title: Fit the terminal UI's layout and keys to accounts
status: todo
type: feature
priority: medium
labels: [cli]
refs: [docs/tui.md]
files: [internal/tui/, docs/tui.md, docs/design.md, README.md]
created: 2027-01-02T03:54:59Z
updated: 2027-01-02T03:55:05Z
---

Change the layout and the keys of the terminal UI so that they suit a list of accounts.

### Intent
The terminal UI was copied from noon, a job runner, and has its layout. In a wide window most of it is empty, an account covers the list when it is opened, and about 30 keys are listed in a table that cannot be searched. The owner also expected `enter` to open an account and not to sign in. `bl` (`~/dev/me/backlog`) solves the same problems, and the owner uses both, so where a key does the same thing it is the same key.

### What it becomes

```text
 acred  [Accounts]  Activity ▲ 1  Status                                                keychain  Chrome 159
 Open in Chrome                                             AGENTS  │  github
▎● github           ann                github.com           allow   │
 ● github-bot       acme-bot           github.com           allow   │  Username    ann                     u
 ● localhost-3000   admin              http://localhost:*   allow   │  Password    ••••••••                p
                                                                    │  TOTP code   492 817            18s  t
 Other accounts                                                     │  Previous    ▸
   aws              ann                signin.aws.amazon…   deny    │
   bank             ann.lee            online.bank.exam…    deny    │  Site        https://github.com
   linear           ann@acme.example   linear.app           confirm │  Agents      allow
   mail             ann                mail.example         confirm │  Open tab    github.com/login
                                                                    │
                                                                    │  Recent
                                                                    │  20:47  claude-code  fill  ok
                                                                    │  Jan 1  codex        fill  not_permitted
                                                                    │
                                                                    │  saved at the terminal · Jan 1 20:47
 ✓ Copied the password · clears in 41s                                                       f sign in  ? keys
```

Below 110 columns there is no pane, and an opened account takes the whole window, as it does now.

### Shared decisions
- Those of ACRED-42 stay: no mouse, no Lip Gloss, and rendering is copied from the sibling projects, not imported.
- acred has no users, so a key that moves leaves no alias behind.
- The sidebar is the detail of the selected account. There is no sidebar for navigation: it would take 20 columns for three destinations.
- The accent and the grays are the slate of the app icon, in `internal/tui/style.go`. Color is never the only signal.
- No helper text beyond the keys. A key that acts on a value is drawn beside that value.

### Keys
| Key | Does | In bl |
| --- | --- | --- |
| `enter` `l` `→` | Open the account, or go to the pane | the same |
| `h` `←` `esc` `ctrl+g` | Back | the same |
| `f` / `F` | Sign in / fill with options | |
| `u` `p` `t` | Copy the username, password, TOTP code, from the list too | |
| `v` `y` | In an account: show, copy the selected value | `y` copies |
| `J` `K` | In an account: the next, the previous one | the same |
| `gg` `G` `[` `]` | First, last, previous and next group | the same |
| `gt` `gT` `1` `2` `3` | Accounts, Activity, Status | the same |
| `/` | Filter | the same |
| `?` `:` | Find a key or an action, and run it | the same |
| `R` | Read again | the same |
| `a` `e` `d` `i` `b` | Add, edit, remove, import, back up: as now | |

### Left out of what bl has
Boards, trees, saved views, sorting, marks, counts, undo, repeat, go-to, and split resizing. acred has one short list, `/` finds an account in it, and removing asks first.

## Acceptance criteria

- [ ] Every child is done, and docs/tui.md describes the layout and the keys as they are

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
