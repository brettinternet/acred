---
id: ACRED-42
title: Add a terminal UI
status: todo
type: feature
priority: medium
labels: [cli]
refs: [docs/tui.md]
files: [internal/tui/, internal/cli/, docs/, README.md]
created: 2026-12-31T16:47:19Z
updated: 2026-12-31T23:03:19Z
---

Give acred the terminal UI designed in `docs/tui.md`, for use in a local terminal and over SSH. Read that document first: it settles the layout, the keys, showing and copying values, editing, and what changes in the contract.

This item holds what its children share. Work on the children, in the order their blockers give.

### Shared decisions
- `internal/tui` holds the interface and imports nothing of `internal/cli`. It defines the interface it needs, and `internal/cli/tui.go` implements that over `operations` with a grant of its own, which ACRED-43 creates. The terminal UI is a person, as ACRED-51 has it, and `acred fill` is not, so it does not use `terminalGrant`. This is one more adapter, as `docs/design.md` describes under Clients.
- Bubble Tea v2 with `x/ansi` and `colorprofile`, at the versions of noon's `go.mod`. No Lip Gloss, Bubbles, or Huh: noon renders without them, and acred handles secrets, so it takes few dependencies.
- No passphrase, lock, or SSH server. No mouse. One configuration key, `tui.reveal`, which comes with showing and copying.
- Looking at an account and editing it work as in the extension, designed in `docs/extension-accounts.md`. The operations under both, `view`, `reveal`, and a save that keeps values, have one implementation, with nothing in it of one client. ACRED-45 builds `view`, `reveal`, and the clipboard, and ACRED-46 the save that keeps values. ACRED-49 and ACRED-50 are the extension's side, come after them, and use them.
- Rendering is copied from the sibling projects, not imported. They are applications with everything under `internal/`, and no shared module exists.

### Sibling projects
Checkouts beside the primary checkout of this repository, all by the same owner. Line numbers are at these commits.

| Project | Path | Commit | Uses |
| --- | --- | --- | --- |
| noon | `~/dev/me/noon` | `3db4891` | Bubble Tea v2, no Lip Gloss. The base |
| backlog | `~/dev/me/backlog` | `2fb8d48` | Bubble Tea v2 and Lip Gloss v2 |
| worklease | `~/dev/me/worklease` | `3254275` | Bubble Tea v1. Ideas only, no code |

If a path is missing, use `gh api repos/brettinternet/noon/contents/internal/tui/view.go?ref=3db4891 -H 'Accept: application/vnd.github.raw'`.

### Tests
Implement first. Add only the tests a child names, through the model's `Update` and `View` or the adapter, with `vault.MemoryStore` and the fakes in `internal/cli`. No test may touch the real clipboard, keychain, or tmux server.

## Acceptance criteria

- [ ] Every child is done, and docs/tui.md reads as a description of what exists, without its Proposed notice
- [ ] README shows how to open the TUI and names what it does over SSH and in tmux
- [ ] Human: over SSH from Ghostty, with and without tmux, run acred tui --reveal allow, copy a password and paste it locally, then see that it is gone after 45 seconds
- [ ] Human: on a Mac at its own screen, with and without tmux, run acred tui, show a password and copy one, and approve each with Touch ID. Press esc during a question and see the dialog go away. In a checkout of main, run: task cli:build; d=$(mktemp -d); head -c 32 /dev/urandom | base64 > "$d/key"; chmod 600 "$d/key"; export ACRED_STORE=file ACRED_STORE_PATH="$d/vault" ACRED_STORE_KEY_FILE="$d/key"; bin/acred account add check --site https://example.com (a made-up username and password, no TOTP secret); then bin/acred tui. o, j, y copies: the dialog names the password of the account "check", and the pasted password is gone 45 seconds later. v shows it. v, then y, then esc while the dialog is open says Cancelled. For tmux, from the same shell: tmux -L acred-check new-session bin/acred tui, and afterwards tmux -L acred-check kill-server. If the dialog does not open inside tmux, confirm has to refuse there as over SSH: file that as a bug

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
