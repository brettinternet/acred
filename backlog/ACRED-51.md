---
id: ACRED-51
title: Make acred work like the password managers people know
status: todo
type: feature
priority: medium
labels: [security, cli, extension]
files: [internal/, extension/, docs/]
created: 2026-12-31T18:05:35Z
updated: 2026-12-31T18:15:27Z
---

Close the gaps between acred and the password manager a person already has, without giving agents more than they have today. ACRED-42 (the terminal UI) and ACRED-47 (accounts in the extension) are the base; these items fill in what both leave out.

This item holds what its children share. Work on the children, in the order their blockers give.

### Shared decisions
- **A person sees which site they are on. An agent can be led to one.** So a fill that a person starts may be generous, and a fill that an agent starts stays exact and gets only what the person allows.
- **Who is who.** The popup, the shortcut, and the terminal UI are a person. The MCP server and `acred fill` are an agent, always: many agents run commands in a pseudo-terminal, so a terminal says nothing. The grant in `internal/cli/operations.go` carries which it is, and nothing else decides it.
- **None of this holds against an agent with a shell or one that debugs the browser.** It guards against mistakes and against an agent that a page has misled. Say so in `docs/design.md` beside each part.
- **Usernames may be kept outside the encrypted part of an account.** The owner accepted on 2026-12-31 that they are then readable on disk with a Linux keyring or the file store. They stay out of what agents are given.
- **Changes that touch no secret** have one command, `acred account edit <name>`, with a flag for each. Whichever child is first creates it. It never asks for a secret and never drops one.
- **A change that lets more happen** takes an approval outside the browser, as `internal/confirm` does it. Where acred cannot ask, it takes a yes at a terminal, and is refused without one.
- Backward compatibility is not required (`AGENTS.md`). An account saved by an earlier build may lack what an item adds, and must still list, fill, and be removed.
- Write each part into `docs/design.md` as it is built. Where `docs/tui.md` or `docs/extension-accounts.md` says otherwise, change it in the same commit.

### Left out on purpose
Icons inside web pages, "save this login?" prompts, and the number of matching accounts on the toolbar button. Each needs access to every site or tab. ACRED-65 lists and searches the accounts of every site, which was left out here at first.

## Acceptance criteria

- [ ] Every child is done, and docs/design.md says for each what an agent can and cannot do with it
- [ ] README says in a few lines what a person can do in the popup and the terminal UI, and what an agent can do

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
