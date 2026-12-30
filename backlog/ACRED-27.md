---
id: ACRED-27
title: Make account commands prompt, accept plain hosts, and confirm deletion
status: todo
type: feature
priority: high
labels: [cli, docs]
milestone: m2
blocked_by: [ACRED-25]
refs: [docs/design.md]
files: [internal/cli/, README.md, docs/design.md]
created: 2026-12-30T22:52:47Z
updated: 2026-12-30T22:52:47Z
---

Make the account commands ask for what is missing, accept what people naturally type, and never throw away input.

### Intent
Arguments and flags should be optional wherever a safe default or a prompt can supply them. Found by running the CLI: `account add` stops without an alias and `--origin`, rejects `github.com`, `localhost:3000`, and pasted page URLs, and loses every answer when the TOTP secret is mistyped. `account rm` deletes without asking, though replacing an account asks.

ACRED-25 makes the same kind of changes to `fill`.

### Requirements

#### 1. `acred account add [alias] [--origin <site>]...`
- Without `--origin`, prompt for the site. Without an alias, prompt for it with a suggestion from the site's host that Enter accepts: `github.com`, or `localhost-3000` when there is a port. Drop a leading `www.`.
- Terminal input for a site may be:
  - a bare host, with or without a port: `https`, or `http` for the loopback hosts that `internal/origin` recognizes. A bare host never becomes `http` otherwise, whatever `--allow-http` says.
  - a page URL: reduced to its origin.
  - an exact origin or loopback pattern, as today.
- `localhost:3000` parses as a URL with the scheme `localhost`, so handle a missing scheme before parsing.
- User info is still refused without quoting it.
- Always print the exact origins saved, since they may differ from what was typed.
- This applies only at the terminal. `internal/origin` and `save_account` stay strict, because the `--allow-save` policy is checked against exact origins.
- An invalid answer to a prompt explains the problem and asks again, without quoting a secret. Earlier answers are kept. Ctrl-C still cancels and saves nothing.

#### 2. `acred account rm <alias>`
- Report `unknown_account` first, then ask for confirmation at the terminal. `--yes` skips the question. Without a terminal, `--yes` is required, or it is a usage error.

#### 3. Small things
- Accept `account ls` for `list`, and `account remove` for `rm`.
- An empty `account list` says that there are no accounts and how to add one, on stderr. With `--url` it says that none match. JSON output is unchanged.
- Rewrite help for the root, `account`, and `mcp` commands in plain words, with an example each. The usage line of `account add` ("prompts for what no command prints") is hard to follow.

### Out of scope
A site guessed from the open tab, editing one field of an account, and starting a browser.

### Verification
- Table tests for turning terminal input into origins, including `localhost:3000`, `[::1]:3000`, `www.`, a page URL with a query, user info, and loopback patterns.
- Prompt tests: everything omitted, the suggested alias accepted and replaced, and a mistyped TOTP secret followed by a correct one.
- `account rm` with and without `--yes`, with and without a terminal.
- Update `README.md`, and fold the matching paragraph of **Planned: one fill command** in `docs/design.md` into its main sections.

## Acceptance criteria

- [ ] acred account add with no arguments asks for the site, the alias with a suggested default, and the values, and saves the account
- [ ] A bare host, a loopback host with a port, and a pasted page URL are accepted at the terminal, and the exact origin saved is printed
- [ ] save_account still accepts only exact origins and loopback patterns
- [ ] An invalid answer is asked for again without losing earlier answers or quoting a secret
- [ ] account rm confirms at a terminal and needs --yes without one
- [ ] account ls and account remove work, and an empty list says what to do next while its JSON is unchanged
- [ ] Help for the root, account, and mcp commands is in plain words with examples

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
