---
id: ACRED-53
title: Choose which accounts agents can use
status: done
type: feature
priority: high
labels: [security, mcp, cli, extension]
parent: ACRED-51
blocked_by: [ACRED-52, ACRED-68]
files:
  - internal/vault/
  - internal/cli/
  - internal/fill/
  - internal/confirm/
  - docs/
created: 2026-12-31T18:05:39Z
updated: 2026-12-31T23:44:06Z
---

Give each account a setting for agents: `allow`, `confirm`, or `deny`. These are the words of `extension.save`, so that acred has one set (ACRED-62).

### Intent
The MCP server can list and fill every saved account. That was fine while acred held only accounts made for agents. As it becomes a password manager, people will save a bank login too, and nothing keeps an agent from using it, by mistake or because a page told it to.

### Decided
- **`allow`** is the default and what happens today. acred exists so that agents can sign in, and an unattended run must not start asking. The owner confirmed this on 2026-12-31: personal logins are likely to be kept elsewhere.
- **`confirm`** takes an approval for each sign-in, with Touch ID or the login password. The line names the account and the page: `let an agent sign in to https://github.com with the account "work"`.
- **`deny`** leaves the account out of everything an agent is given.
- It is an agent's fill that is governed: the MCP server and `acred fill`. The popup and the terminal UI are not affected.
- `acred account list` and the other `account` commands manage accounts, so they show every account and its setting.

### Found so far
- `grant` in `internal/cli/operations.go` says what a client may do. `mcpGrant` and `terminalGrant` are the two that fill for an agent. ACRED-68 marked on the grant whether its client is a person, so use that. The terminal UI has a grant of its own from ACRED-43, if that is done.
- `Filler.pairs` in `internal/fill/fill.go` matches tabs with every account when no alias is given. An account set to `deny` must be left out there, or it makes the account that the agent may use ambiguous.
- The question belongs inside `Filler.Fill`: after the origin and the fields were checked, and before a TOTP step is reserved or the secret is read. A hook in `fill.Options` keeps `internal/fill` free of `internal/confirm`.
- `Dependencies.approve` in `internal/cli/person.go` asks one question at a time and waits two minutes. MCP clients built on the TypeScript SDK give up after 60 seconds, and the question is then withdrawn. For an agent, wait 45 seconds at most. The wait counts against the one deadline of an agent's call, 55 seconds from its start, which ACRED-55 gives the pages of a sign-in too. The owner chose this on 2026-12-31.
- `Service.SaveIf` writes a whole account. Changing the setting alone must read the item, change its metadata, and write it back under one lock.

### Requirements
- `acred account add --agents confirm`, and `acred account edit <name> --agents deny`. The second asks for no secret. This item creates `acred account edit`, and later items add flags to it.
- `list_accounts` gives `"agents": "confirm"` for such an account, so that an agent can say that it is waiting. An account set to `deny` is not listed and is in no candidates.
- A fill that names a `deny` account is refused with `not_permitted`, and the message says that the person has turned it off for agents. A declined or unanswered question is `not_permitted` too, and says which.
- Without a way to ask, as on Linux and over SSH, `confirm` is refused, and the message says that the person can sign in from the popup or the terminal UI.
- Going from `deny` to `confirm` or `allow`, or from `confirm` to `allow`, takes the approval that the parent item describes. The other direction takes none.
- `save_account` cannot set it, and cannot replace an account that is not `allow`, whatever `--allow-overwrite` says. Replacing an account with `account add` keeps the setting unless `--agents` is given.
- An unknown stored value counts as `deny`.
- One approval covers one sign-in, including the further pages of it once a fill follows them (ACRED-55).

### Tests
- For `deny`: it is not listed, it is in no candidates, naming it is refused, and it does not make another account ambiguous.
- For `confirm`: when declined, unanswered, or impossible, no secret is read, no command runs, and no TOTP step is reserved.
- A fill by a person is not asked about under either.
- Loosening the setting without an approval changes nothing, and an MCP save cannot loosen it.

### Out of scope
The choice in the two forms, which ACRED-46 and ACRED-49 include; a default in the configuration file; a setting per agent or per site; approvals that last.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] An account can be set to allow, confirm, or deny for agents, when it is added and later, without entering a secret again
  Evidence: ran 7cf7012d9630: mise exec -- go test -count=1 -run 'TestLettingAgentsDoMore|TestAgentsConfirm|TestAgentsSetting' ./internal/cli ./internal/vault # round 3 verifier run
- [x] An agent is not told about an account that is set to deny, and is refused if it names it, over MCP and with acred fill
  Evidence: ran 7cf7012d9630: mise exec -- go test -count=1 -run TestAgentsDeny ./internal/cli # round 3 verifier run
- [x] Under confirm, each agent sign-in is approved outside the browser, naming the account and the page, and without the approval no secret is read, no command runs, and no code is reserved
  Evidence: ran 7cf7012d9630: mise exec -- go test -count=1 -run 'TestAgentsConfirm|TestAfterTheApproval|TestRegisterPasskey' ./internal/cli ./internal/fill # round 3 verifier run
- [x] The popup and the shortcut fill all three without asking
  Evidence: ran 7cf7012d9630: mise exec -- go test -count=1 -run TestAgentsConfirm ./internal/cli # round 3 verifier run
- [x] Letting agents do more takes an approval, and save_account can neither set nor weaken the setting
  Evidence: ran 7cf7012d9630: mise exec -- go test -count=1 -run 'TestLettingAgentsDoMore|TestOperationsOutsideTheGrant|TestAfterTheApproval' ./internal/cli # round 3 verifier run
- [x] docs/design.md says what the setting does not stop: an agent with a shell, or one that debugs the browser
  Evidence: ran 7cf7012d9630: sh -c 'grep -q "An agent with a shell can work the terminal UI" docs/design.md && grep -q "An agent that debugs a browser can" docs/design.md' # round 3 verifier run

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7cf7012d9630: mise exec -- task ci # round 3 verifier run
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7cf7012d9630: sh -c 'b=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only "$b" HEAD)" && ! git diff "$b" HEAD -- "*_test.go" | grep -E "^\+.*(t\.Skip|^\+//go:build)|^-func Test"' # round 3 verifier run
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 7cf7012d9630: Checked README, docs/ and help against 7cf7012: the only doc change since the last review is the passkey sentence in docs/design.md (a request is left waiting once the 55 seconds have passed).

## Notes

From ACRED-75 (finding 1, tried on 2026-12-31): an agent with a shell can start a browser of its own, serve a made-up page as the account's site, and have acred fill it there, since the agent chooses the browser that acred is pointed at. So a limit here guards against mistakes and a misled agent, and does not contain an agent with a shell. Word the docs and any question to a person accordingly.
