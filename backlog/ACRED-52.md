---
id: ACRED-52
title: Show usernames in account lists
status: todo
type: feature
priority: high
labels: [cli, extension, security]
parent: ACRED-51
blocked_by: [ACRED-62]
files: [internal/vault/, internal/cli/, internal/fill/, extension/, docs/]
created: 2026-12-31T18:05:38Z
updated: 2026-12-31T18:42:41Z
---

Show the username of each account wherever a person picks one, without reading a secret.

### Intent
Two GitHub accounts can be told apart only by the names a person happened to give them. Every other password manager shows the username. ACRED-43 builds the terminal UI's list, so this comes first.

### Decided
- The username moves from the secret to the metadata. It is kept in one place, not copied. A username command stays in the secret.
- Agents are not given it. `list_accounts`, the answer of `save_account`, and `acred account list --json` leave it out.

### Found so far
- `metadata` and `secret` in `internal/vault/account.go` are the stored documents, and `AccountSummary` is what a listing gives. The comment on `AccountSummary` says that it never holds a username.
- `accountView` in `internal/cli/account.go` is shared by the CLI's list, the MCP server, and `operations.save`. Keep the username out of it, and give it to people separately.
- `FieldUsername` is in `AccountSummary.Fields` whether the value is stored or comes from a command. A summary that has the field and no username therefore has a command, or was saved by an earlier build.
- `listedAccount` in `internal/cli/person.go` is what the popup gets: alias, origins, and whether there is TOTP. `docs/design.md`, under Filling as a person, says that no username is sent to the browser.
- The file store authenticates the metadata with the secret, but a listing does not open the seal, so it shows changed metadata as it stands. A fill does open it. Keep reading the whole item before a username is filled.
- Metadata goes into keychain and Secret Service attributes. Named fields that are not secret are limited to 512 bytes for that reason.

### Requirements
- A username over 512 bytes, or one with control characters, is refused on saving with the reason, and without being repeated.
- The popup's row shows the username under or beside the name, in the quiet color. If it equals the name, it is shown once. The row keeps its height when there is none.
- `acred account list` has a USERNAME column when it writes to a terminal, and not otherwise.
- A username from a command is shown as `from a command`, and no command runs to list.
- Text is escaped before it is drawn, as aliases are.
- An account saved by an earlier build lists without a username, and still fills. Do not migrate it.
- `docs/design.md` says where the username is kept, who is shown it, and that it is readable on disk with some stores.

### Tests
- No answer of the MCP server, and no `--json` output, holds a username. This is the boundary that is easy to break later.
- A listing reads no secret.
- An account whose metadata has no username still fills the one in its secret.

### Out of scope
The terminal UI's own list (ACRED-43), and hiding usernames from an agent with a shell.

## Acceptance criteria

- [ ] The popup and acred account list at a terminal show each account's username without reading a secret or running a command
- [ ] list_accounts, save_account, and every --json output leave the username out
- [ ] An account saved before this change still lists, fills, and can be removed
- [ ] docs/design.md says that usernames are metadata, that some stores keep them readable on disk, and which clients are shown them

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
