---
id: ACRED-20
title: Support named extra fields in login fills
status: draft
type: feature
priority: medium
labels: [cli, mcp, security]
milestone: m2
blocked_by: [ACRED-9]
refs: [docs/design.md]
files: [internal/vault/, internal/fill/, internal/cli/, docs/design.md]
created: 2026-12-30T19:58:59Z
updated: 2026-12-30T19:58:59Z
---

Let an account hold named fields beyond username, password, and TOTP, and fill them during `fill login`. The motivating case is a login form with a third input, such as the AWS IAM form with its account ID, or a company or tenant ID.

Draft: promote to `todo` once the contract below is agreed, and update `docs/design.md` with it first.

### Proposed contract
- `acred account add` gains two repeatable flags:
  - `--field <name>=<value>` for a value that is not secret. It is stored in the item's metadata, and `account list` and `list_accounts` show it.
  - `--secret-field <name>` for a secret one, such as a PIN. It is prompted for without echo and stored in the item's secret. Only its name is ever shown.
- A field matches an input whose `name`, `id`, `aria-label`, `placeholder`, or label text equals the field name, ignoring case and surrounding space. Matching is exact and never by similarity.
- `fill login` fills the matching inputs in the same form as the username and password. Named matches are claimed first, so an account ID input that precedes the password is not mistaken for the username.
- A page showing only named fields, as in a multi-step login, is a valid login fill.
- A named field with no matching input is skipped, and the result lists what was filled. One that matches several inputs is `ambiguous_field`.
- Secret fields follow every rule for passwords: read last, never returned, and cleared if they stay in the page after submit.

### Out of scope
General form filling such as addresses or cards, selects, checkboxes, a separate fill command, and changing one field in place.

### Notes
- No storage migration: both kinds are new optional keys in the two parts defined by ACRED-3.
- Until this exists, the agent can type a non-secret value itself and then call `fill login`.
- Decide with ACRED-16 whether `save_account` accepts fields.

## Acceptance criteria

- [ ] acred account add stores repeatable --field name=value in metadata and prompted --secret-field name in the secret, and lists only the names of secret fields
- [ ] fill login fills inputs that exactly match a field name, before choosing the username field, and reports which fields were filled
- [ ] Unmatched fields are skipped, several matches return ambiguous_field, and a page with only named fields can be filled
- [ ] Secret fields are read last, never returned or logged, and cleared like passwords after submit
- [ ] task test:browser covers a three-field login form

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
