---
id: ACRED-51
title: Make acred work like the password managers people know
status: done
type: feature
priority: medium
labels: [security, cli, extension]
files: [internal/, extension/, docs/]
created: 2026-12-31T18:05:35Z
updated: 2027-01-02T04:14:40Z
---

Close the gaps between acred and the password manager a person already has, without giving agents more than they have today. ACRED-42 (the terminal UI) and ACRED-47 (accounts in the extension) are the base; these items fill in what both leave out.

This item holds what its children share. Work on the children, in the order their blockers give.

### Order
The blockers also keep items that rewrite the same files apart, since a claim is on an item and not on its files. ACRED-62 goes first and alone. ACRED-41 moves the extension to TypeScript after ACRED-52 and ACRED-68, and every other item that changes `extension/` comes after it. ACRED-55 comes after the items that put a question into a fill, which are ACRED-53, ACRED-56, and ACRED-67. Do not remove a blocker because the work looks independent.

### Checks by hand
The checks that need a person are `Human:` entries of this item, each named for its child, so that no child waits for one. A child whose work changes what its check should do rewords that entry.

### Shared decisions
- **A person sees which site they are on. An agent can be led to one.** So a fill that a person starts may be generous, and a fill that an agent starts stays exact and gets only what the person allows.
- **Who is who.** The popup, the shortcut, and the terminal UI are a person. The MCP server and `acred fill` are an agent, always: many agents run commands in a pseudo-terminal, so a terminal says nothing. The grant in `internal/cli/operations.go` carries which it is, and nothing else decides it. ACRED-68 puts it on the grant, and ACRED-43 gives the terminal UI a grant of its own.
- **None of this holds against an agent with a shell or one that debugs the browser.** It guards against mistakes and against an agent that a page has misled. Say so in `docs/design.md` beside each part.
- **Usernames may be kept outside the encrypted part of an account.** The owner accepted on 2026-12-31 that they are then readable on disk with a Linux keyring or the file store. They stay out of what agents are given.
- **Changes that touch no secret** have one command, `acred account edit <name>`, with a flag for each. ACRED-53 creates it. It never asks for a secret and never drops one.
- **A change that lets more happen** takes an approval outside the browser, as `internal/confirm` does it. Where acred cannot ask, it takes a yes at a terminal, and is refused without one.
- Backward compatibility is not required (`AGENTS.md`). An account saved by an earlier build may lack what an item adds, and must still list, fill, and be removed.
- Write each part into `docs/design.md` as it is built. Where `docs/tui.md` or `docs/extension-accounts.md` says otherwise, change it in the same commit.

### Left out on purpose
Icons inside web pages, "save this login?" prompts, and the number of matching accounts on the toolbar button. Each needs access to every site or tab. ACRED-65 lists and searches the accounts of every site, which was left out here at first. It and ACRED-67 are children of ACRED-47, whose document designs them.

## Acceptance criteria

- [x] Every child is done, and docs/design.md says for each what an agent can and cannot do with it
  Evidence: ran cefde7a0736c: sh -c '! grep -L "^status: done" $(grep -lE "^parent: ACRED-51$" backlog/*.md) | grep . && grep -q '\''No MCP tool or command scans'\'' docs/design.md' # the section of docs/design.md for each child read for what an agent can and cannot do; scanning lacked it and has it since 36889b2
- [x] README says in a few lines what a person can do in the popup and the terminal UI, and what an agent can do
  Evidence: ran cefde7a0736c: sh -c 'grep -q "Choose which accounts agents use" README.md && grep -q "By default an agent can only list and fill" README.md && grep -q "## Fill your everyday browser" README.md && grep -q "In the terminal UI" README.md' # README read

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran cefde7a0736c: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran cefde7a0736c: sh -c 'git diff --exit-code 76a9bfd cefde7a -- '\''*_test.go'\'' extension internal' # what this ticket itself changed is docs; each child records its own
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran cefde7a0736c: sh -c 'mise exec -- task check:format && mise exec -- go test -count=1 -run '\''ReadmeConfigurations'\'' ./internal/e2e/' # docs/design.md, docs/extension-ui.md, docs/tui.md and README read against each other
