---
id: ACRED-62
title: Use the same words in every client
status: todo
type: feature
priority: high
labels: [cli, docs]
parent: ACRED-51
files: [internal/cli/, docs/, README.md]
created: 2026-12-31T18:05:40Z
updated: 2026-12-31T18:57:06Z
---

Call the same thing by the same word in the popup, the terminal UI, and the command line.

### Intent
The extension says "Name" where the command line and `docs/tui.md` say "Alias", and "Remove" where the terminal UI says "Delete". Someone who uses both learns two sets of words. Doing it before the terminal UI's forms are built saves doing it twice. It goes first and alone, because it changes the messages, help, and documents that nearly every other item changes too.

### Decided

| Thing | Word for people | Not |
| --- | --- | --- |
| What an account is called | name | alias |
| Where it signs in | site | origin, URL |
| All the hosts that go with a site, as ACRED-56 matches them | website | domain |
| Taking an account away | remove | delete |
| The current code | TOTP code | one-time code, OTP |
| What makes the codes | TOTP secret | seed |
| A further value | field | named field |

- Words that programs and agents read stay: `alias` and `origins` in JSON, the MCP tools, the page script, and error codes. `docs/design.md` keeps `origin` where it means exactly that.
- The command line's flag becomes `--site`, since it has long taken more than an origin. `--origin` goes, without a warning or an alias for it.
- A setting that says whether a person is asked first has the values `allow`, `confirm`, and `deny`, as `extension.save` has them. `extension.reveal`, `tui.reveal`, `extension.fill`, and an account's setting for agents (ACRED-53) use the same, and not other words such as `ask` or `never`. A client may show them in words of its own, as the popup does.

### Found so far
- The prompt is `Alias [github]: `, and the arguments are `[alias]` and `<alias>`, in `internal/cli/account.go`. Messages about an alias are there, in `site.go`, and in `internal/vault/account.go`, whose errors reach people and agents both.
- `--allow-save` and `--allow-save-alias` of `acred mcp` are about patterns of origins and aliases that agents use. Leave them.
- The popup already uses these words.

### Requirements
- Change prompts, help, messages, tables, README, and `docs/`, and `docs/tui.md` with its pictures, so that ACRED-43 and ACRED-46 are built with them.
- Put the table into `docs/development.md`, in a few lines.

## Acceptance criteria

- [ ] The popup, the help and prompts of the command line, and docs/tui.md use the words of the table
- [ ] acred account add takes --site, and --origin is gone from the code, help, README, and docs
- [ ] JSON output, MCP tools, and error codes are unchanged

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
