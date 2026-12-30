---
id: ACRED-20
title: Support named extra fields in login fills
status: todo
type: feature
priority: medium
labels: [cli, mcp, security]
milestone: m2
blocked_by: [ACRED-9, ACRED-16]
refs: [docs/design.md]
files: [internal/vault/, internal/fill/, internal/cli/, docs/design.md]
created: 2026-12-30T19:58:59Z
updated: 2026-12-30T20:00:30Z
---

Let an account hold any number of named fields beyond username, password, and TOTP, the way a password manager does, and fill them during a login fill.

### Intent
Accounts should be flexible enough for whatever a sign-in form asks for, not fixed at username and password. The motivating case is a form with a third input, such as the account ID on the AWS IAM form, a company or tenant ID, or a PIN. Values that are not secret are first-class: they are stored with the account and visible to the user and the agent.

### Design reference
See `docs/design.md` sections **Accounts and secrets → Named fields**, **Field detection**, and **Interface**.

### Requirements
- `acred account add` gains two repeatable flags. Names are unique within an account, ignoring case.
  - `--field <name>=<value>` for a value that is not secret, stored in the metadata.
  - `--secret-field <name>` for a secret one. Prompt for it without echo. Store the value in the item's secret and the **name in the metadata**, because fields are located before the secret may be read.
- `account list` and `list_accounts` return `fields` (names and values) and `secret_fields` (names only).
- A field matches an input whose `name`, `id`, `aria-label`, `placeholder`, or label text equals the field name, ignoring case and surrounding space. Matching is exact and never by similarity.
- A login fill fills the matching inputs in the same form as the username and password. Named matches are claimed first, so an account ID input that precedes the password is not mistaken for the username.
- A page showing only named fields, as in a multi-step login, is a valid login fill.
- A named field with no matching input is skipped, and `filled` lists the names that were filled. One that matches several inputs is `ambiguous_field`.
- Secret fields follow every rule for passwords: read last, never returned, and cleared if they stay in the page after submit.
- `save_account` accepts optional `fields` and `secret_fields` objects of names to values, under the existing `--allow-save` policy. It replaces whole accounts, so without them it could not save an account that needs them.

### Out of scope
General form filling such as addresses or cards, selects, checkboxes, a separate fill command, commands as the source of a named field, and changing one field in place.

### Verification
- Unit tests for storage, listing, and MCP output that assert secret field values never appear.
- `task test:browser` cases: a three-field login with the extra input before the username, a page with only a named field, a field matching two inputs, and a secret field left in the page after submit.
- Run `task race` and `task ci`.

## Acceptance criteria

- [ ] acred account add stores --field name=value and the names of --secret-field in metadata and secret field values in the secret; listings show plain values and only the names of secret fields
- [ ] fill login fills inputs that exactly match a field name, before choosing the username field, and reports which fields were filled
- [ ] Unmatched fields are skipped, several matches return ambiguous_field, and a page with only named fields can be filled
- [ ] Secret fields are read last, never returned or logged, and cleared like passwords after submit
- [ ] task test:browser covers a three-field login form
- [ ] save_account accepts fields and secret_fields under the --allow-save policy and never echoes secret values
- [ ] task race and task ci pass

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
