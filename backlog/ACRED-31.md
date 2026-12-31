---
id: ACRED-31
title: Add a user configuration file for store, browser, and client settings
status: todo
type: feature
priority: medium
labels: [config, cli, security]
milestone: m3
blocked_by: [ACRED-14, ACRED-30]
refs: [docs/design.md]
files: [internal/cli/, internal/cdp/, go.mod, README.md, docs/design.md]
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T00:04:18Z
---

Add one optional user configuration file for preferences: which store, which browser, and what each client may do.

### Intent
Every choice acred offers today is a flag or a variable, which suits a checked-in MCP configuration but not a personal preference such as "my browser is the one with the extension" or "this machine uses the file store". Those need a place that persists, that an agent confined to a browser cannot reach, and that reads the same on every platform. Accounts stay out of it: an account's origins and secret remain one item in the store.

### Design reference
See `docs/design.md` section **Planned: configuration**, and **Browser binding** for the precedence it extends.

### Requirements
- The file is `$XDG_CONFIG_HOME/acred/config.toml`, by default `~/.config/acred/config.toml` on macOS and Linux. `ACRED_CONFIG` names another file. A missing file is not an error.
- Decoding is strict. An unknown key, a value of the wrong type or outside its set, or a file that cannot be read is a usage error (status 2) naming the file and the key, in every command, and in `acred mcp` at startup. A setting that fails to parse must never fall back to its default.
- One precedence for every setting: flag, then variable, then file, then default.
- This task adds the `[browser]` table with `user-data-dir` and `cdp-endpoint`, at most one of them, with the conflict rules of ACRED-14 unchanged: two flags, two variables, or two keys is a usage error, and a higher level replaces the lower one whole. A relative `user-data-dir` in the file resolves against the working directory, as the flag does.
- There is no per-workspace file. A repository selects a browser through the MCP server's arguments or the environment, so a checkout cannot change a user's store or grants.
- `acred doctor` reports the file it read and, for each setting, the value in effect and where it came from.
- Later tasks add their keys: `[store]` (ACRED-32), `browser.extension` (ACRED-34), and `[extension]` (ACRED-36).

### Out of scope
A command that edits the file, and any account data in it.

### Verification
- Unit tests for precedence across all four levels, both conflicts at each level, strict decoding, and `ACRED_CONFIG`.
- `task ci`.

## Acceptance criteria

- [ ] acred reads config.toml from the XDG configuration directory or ACRED_CONFIG, and a missing file is not an error
- [ ] The browser binding resolves flag, then variable, then file, then default, and two options at one level is a usage error
- [ ] An unknown key, an invalid value, or an unreadable file is a usage error naming the file and key in every command, and never falls back to a default
- [ ] acred doctor reports the file it read and the source of each setting in effect

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
