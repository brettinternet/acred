---
id: ACRED-42
title: Add a terminal UI
status: done
type: feature
priority: medium
labels: [cli]
refs: [docs/tui.md]
files: [internal/tui/, internal/cli/, docs/, README.md]
created: 2026-12-31T16:47:19Z
updated: 2027-01-02T04:14:39Z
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

- [x] Every child is done, and docs/tui.md reads as a description of what exists, without its Proposed notice
  Evidence: ran cefde7a0736c: sh -c '! grep -L "^status: done" $(grep -lE "^parent: ACRED-42$" backlog/*.md) | grep . && ! grep -n Proposed docs/tui.md' # docs/tui.md read
- [x] README shows how to open the TUI and names what it does over SSH and in tmux
  Evidence: ran cefde7a0736c: sh -c 'grep -q "terminal UI: enter signs in" README.md && grep -q "Over SSH and in tmux, a copy goes to" README.md && grep -q "acred tui --reveal allow" README.md' # README read

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran cefde7a0736c: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran cefde7a0736c: sh -c 'git diff --exit-code 76a9bfd cefde7a -- '\''*_test.go'\'' extension internal' # what this ticket itself changed is docs; each child records its own
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran cefde7a0736c: sh -c 'mise exec -- task check:format && mise exec -- go test -count=1 -run '\''ReadmeConfigurations'\'' ./internal/e2e/' # docs/design.md, docs/extension-ui.md, docs/tui.md and README read against each other
