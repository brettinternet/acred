---
id: ACRED-51
title: Make acred work like the password managers people know
status: todo
type: feature
priority: medium
labels: [security, cli, extension]
files: [internal/, extension/, docs/]
created: 2026-12-31T18:05:35Z
updated: 2027-01-01T10:58:19Z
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

- [ ] Every child is done, and docs/design.md says for each what an agent can and cannot do with it
- [ ] README says in a few lines what a person can do in the popup and the terminal UI, and what an agent can do
- [ ] Human: ACRED-53. On a Mac with the signed bundle (task cli:build), not over SSH, with acred mcp configured in an agent and a test account: run acred account edit <name> --agents confirm and have the agent sign in. The dialog must name the account and the page. Decline one fill (the agent is told the person declined) and approve the next; a two-page sign-in asks once for each page. Then run acred account edit <name> --agents allow: a dialog must ask to let agents use the account without asking you; approve it
- [ ] Human: ACRED-56. In Chrome on macOS, with an account saved on one host of a website, open the popup on another host and sign in
- [ ] Human: ACRED-59. In Chrome on macOS, sign up on a test site and then change the password there, both from the popup
- [ ] Human: ACRED-60. In Chrome on macOS, turn on two-factor sign-in on a real test account with Scan, and finish with the code that acred fills. Scan once more with the popup opened by Alt+Shift+F, and once from Open in window, without saving
- [ ] Human: ACRED-63. With a real 1Password account, and a real Bitwarden one, pick an item with a TOTP secret and sign in with it
- [ ] Human: ACRED-64. On a Mac with the signed bundle, back up the keychain, restore into the file store, and sign in from there
- [ ] Human: ACRED-66. In Chrome on macOS, sign in to the test application from the menu on a site that agents were not allowed on, and once on a site with two accounts
- [ ] Human: ACRED-68. In Chrome on macOS, run task extension:dev, save an account for it, and choose it in the popup on /register and on /login/account. Without clicking in the page, type: the text must go into the next empty input, or into the last one filled if none is empty
- [ ] Human: ACRED-76. Export from a real browser, a real Bitwarden account, and a real 1Password account, import each with acred import, sign in with one account of each, one of them with a TOTP secret, then delete the files
- [ ] Human: ACRED-77. Import an export into a real Bitwarden account and one other manager, sign in with an account that has a TOTP secret, then delete the file
- [ ] Human: ACRED-79. On a Mac with the signed bundle, export the passwords of a real browser, import them in the settings, approve with Touch ID, and sign in with one from the popup
- [ ] Human: ACRED-57. On a Mac with the signed bundle and the keychain, change the password of a test account six times in the popup or the terminal UI, show an old one and use it again, each approved with Touch ID. Then give an account 16 secret fields of 4000 characters and change its password (4000 characters) six times: each save works, or is refused with the account unchanged and a message that says what to do

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
