---
id: ACRED-20
title: Support named account fields on any form
status: todo
type: feature
priority: medium
labels: [cli, mcp, security]
milestone: m2
blocked_by: [ACRED-25]
refs: [docs/design.md]
files: [internal/vault/, internal/fill/, internal/cli/, docs/design.md]
created: 2026-12-30T19:58:59Z
updated: 2026-12-30T22:52:47Z
---

Let an account hold any number of named fields beyond username, password, and TOTP, the way a password manager does, and fill them with `acred fill` (ACRED-25).

### Intent
Accounts should be flexible enough for whatever a site's forms ask for, not fixed at username and password. That includes a sign-in form with a third input, such as the account ID on the AWS IAM form, and forms that are not for signing in, such as an API key on a settings page, a PIN, or the company on a registration form. Values that are not secret are first-class: they are stored with the account and visible to the user and the agent.

### Design reference
See `docs/design.md` sections **Accounts and secrets → Named fields**, **Field detection**, and **Interface**.

### Requirements
- `acred account add` gains two repeatable flags. Names are unique within an account, ignoring case, and may not be `username`, `password`, `new-password`, or `totp`, or contain a comma, which separates names in `--only`.
  - `--field <name>=<value>` for a value that is not secret, stored in the metadata.
  - `--secret-field <name>` for a secret one. Prompt for it without echo. Store the value in the item's secret and the **name in the metadata**, because fields are located before the secret may be read.
- `fields` in account listings includes the names of named fields. A new `values` object holds the values of those that are not secret.
- A field matches an input whose `name`, `id`, `aria-label`, `placeholder`, or label text equals the field name, ignoring case and surrounding space. Matching is exact and never by similarity.
- `acred fill --only <name>` fills the named fields listed, on any form, under the rules ACRED-25 sets for listed fields: all or nothing, and no submit by default.
- Without `--only`, signing in also fills the named fields that match inputs in the same form as the username and password. Named matches are claimed first, so an account ID input that precedes the password is not mistaken for the username.
- A page showing only named fields, as in a multi-step sign-in, can be signed in to.
- When signing in, a named field with no matching input is skipped, and `filled` lists the names that were filled. One that matches several inputs is `ambiguous_field`.
- Secret fields follow every rule for passwords: read last, never returned, and cleared if they stay in the page after submit.
- `save_account` accepts optional `fields` and `secret_fields` objects of names to values, under the existing `--allow-save` policy. It replaces whole accounts, so without them it could not save an account that needs them.

### Out of scope
Selects, checkboxes, commands as the source of a named field, and changing one field in place.

### Verification
- Unit tests for storage, listing, and MCP output that assert secret field values never appear.
- `task test:browser` cases: a three-field login with the extra input before the username, a page with only a named field, a settings form filled by field name without submitting, a field matching two inputs, and a secret field left in the page after submit.
- Run `task race` and `task ci`.

## Acceptance criteria

- [ ] acred account add stores --field name=value and the names of --secret-field in metadata and secret field values in the secret; listings show plain values and only the names of secret fields
- [ ] Signing in fills inputs that exactly match a field name before choosing the username field, acred fill --only <name> fills them on any form, and both report which fields were filled
- [ ] When signing in, unmatched fields are skipped and a page with only named fields can be filled; several matches return ambiguous_field
- [ ] Secret fields are read last, never returned or logged, and cleared like passwords after submit
- [ ] task test:browser covers a three-field login form
- [ ] save_account accepts fields and secret_fields under the --allow-save policy and never echoes secret values
- [ ] task race and task ci pass

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
