---
id: ACRED-71
title: Limit an MCP server to some accounts
status: in-progress
type: feature
priority: medium
labels: [security, mcp]
blocked_by: [ACRED-53]
files: [internal/cli/, internal/fill/, docs/]
created: 2026-12-31T18:37:50Z
updated: 2027-01-01T00:50:38Z
---

Let the arguments of `acred mcp` name the accounts that its agent may use.

### Intent
Every MCP server lists and fills every account that agents may use. A person who runs agents in several projects cannot give the agent of one project only that project's accounts. ACRED-53 chooses for each account whether agents may use it at all. This chooses for each server, which is where `--allow-save` and `--allow-save-alias` already are.

### Decided
The owner confirmed these on 2026-12-31.
- `acred mcp --account <glob>`, which may be repeated, with the syntax of `--allow-save-alias`. Without it the server reaches what it does today.
- An account outside the globs is treated as ACRED-53 treats one that is `deny`: it is not listed, it is in no candidates, it does not make another account ambiguous, and a fill that names it is `not_permitted`.
- `save_account` can save only an alias inside the globs, so that an agent cannot make an account that it may not use.

### Found so far
- `mcpGrant` in `internal/cli/operations.go` says what the server may do, and `newMCPServer` in `internal/cli/mcp.go` builds it from the save policy.
- `Filler.pairs` in `internal/fill/fill.go` matches tabs with every account when no alias is given. ACRED-53 leaves accounts out at the same place, so build on it.
- An invalid `--allow-save-alias` is a usage error at startup. Do the same here.

### Requirements
- The description of the MCP tools does not change with the flag, and no answer says that there are other accounts.
- `docs/design.md` says that this guards against mistakes and a misled agent: an agent with a shell runs `acred fill` or edits the configuration.

### Tests
- With `--account 'dev-*'`: another account is not listed, is in no candidates, does not make a `dev-` account ambiguous, and is refused by name.
- `save_account` refuses an alias outside the globs with `not_permitted`.
- A bad glob stops the server at startup.

### Out of scope
Telling agents apart, a limit by site, and the same for `acred fill`.

## Acceptance criteria

- [ ] acred mcp --account, given once or several times, limits what the server lists and fills to the accounts whose alias matches any of them, and without the flag nothing changes
- [ ] An account outside the globs is not listed, is in no candidates, makes no other account ambiguous, and is refused by name with not_permitted
- [ ] save_account refuses an alias outside the globs
- [ ] docs/design.md says what the flag does not stop: an agent with a shell

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
