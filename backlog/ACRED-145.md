---
id: ACRED-145
title: Show the selected account beside the list in a wide terminal
status: todo
type: feature
priority: high
labels: [cli]
parent: ACRED-141
blocked_by: [ACRED-142, ACRED-144]
refs: [docs/tui.md]
files: [internal/tui/, internal/cli/tui.go, docs/tui.md, docs/design.md]
created: 2027-01-02T03:55:07Z
updated: 2027-01-02T03:55:07Z
---

At 110 columns and wider, show the selected account in a pane at the right of the list.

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

### Intent
An opened account covers the list, and a wide window is mostly empty. With the two side by side, copying a password is one key, and who used an account is in view where its setting for agents is.

### Requirements
- The pane follows the cursor. **Moving reads nothing from the store**: `view` opens the whole stored secret (`accounts.Reveal` in `internal/cli/reveal.go`), so until the account is opened the pane draws the `vault.AccountSummary` that the list has. That has the username, the fields, the sites, the setting for agents, and who saved it. What only `view` knows, which is previous passwords, `off`, and `from a command` of a password, comes when the account is opened.
- `enter`, `l`, and `→` go to the pane, `h`, `←`, and `esc` back to the list, and which one has the keys is plain without color. `J` and `K` open the next and the previous account from there.
- `u`, `p`, and `t` copy from the list and from the pane, at every width, by the rules that copying has now, `tui.reveal` included. Each is drawn beside its value, as `f` is beside the open tab.
- The pane also shows the setting for agents, the open tabs that fit, and the last three entries of the record of activity for the account.
- A shown value hides, and what is waited for is cancelled, when the cursor or the keys leave the account, as leaving the account does now. A value is never drawn beside another account's name.
- A value copied from the list is of the account that was selected when the key was pressed, also where the list changes meanwhile.
- Below 110 columns an opened account takes the whole window, with the same rows and keys. One function draws both.
- A window that is made wider or narrower keeps the account, the selected value, and a shown one.
- `docs/tui.md` has the layout, the keys, and when the store is read.

## Acceptance criteria

- [ ] At 110 columns the selected account is drawn beside the list, and moving the cursor makes no call to the store
- [ ] u, p, and t on the list copy the selected account's values, under tui.reveal as in an open account
- [ ] Moving to another account, or back to the list, hides a shown value and cancels one that is waited for
- [ ] Below 110 columns an opened account takes the whole window, and resizing across 110 loses neither it nor its selected value
- [ ] The pane names the last three uses of the account

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
