---
id: ACRED-26
title: Fill registration forms and generate passwords
status: in-progress
type: feature
priority: medium
labels: [cli, mcp, security]
milestone: m2
blocked_by: [ACRED-25]
refs: [docs/design.md]
files:
  - internal/fill/
  - internal/vault/
  - internal/cli/
  - internal/e2e/
  - README.md
  - docs/design.md
created: 2026-12-30T22:47:56Z
updated: 2026-12-31T04:08:48Z
---

Let acred fill a registration form, and generate the password so that it never passes through the model.

### Intent
Automating the setup of a local development environment includes creating the user, not only signing in. Today an agent has to invent a password, type it, and then call `save_account`, so the password is in its context and logs. With this it saves an account with a generated password first and then asks acred to fill the form:

```
save_account {"alias": "dev-user", "origins": ["http://localhost:*"], "username": "dev@example.com", "generate_password": true}
fill         {"alias": "dev-user", "only": ["username", "new-password"], "submit": true}
fill         {"alias": "dev-user"}
```

### Design reference
`docs/design.md`, **Planned: one fill command**. Fold in what remains of it.

### Requirements

#### 1. The `new-password` field
- It writes the account's password, and only when named in `--only`. Signing in never fills it.
- It matches one or two inputs with `autocomplete="new-password"` in one form, the second being the confirmation. If none is marked, it matches one or two password inputs in one form that are not marked `current-password`. Anything else is `ambiguous_field` or `no_field`.
- A `username` listed with it is located relative to it, as it is to `password` when signing in.
- Listing `password` and `new-password` together is a usage error: both are the same stored value.
- Every rule for passwords applies: read last, never returned, and cleared if they stay in the page after a submit.
- It is not a possible name for a named field (ACRED-20).

#### 2. Generated passwords
- `acred account add --generate-password` replaces the password prompt. Together with `--password-command` it is a usage error.
- `save_account` accepts `generate_password: true` in place of `password`; both is an error. The existing `--allow-save` policy applies unchanged.
- 24 characters from `crypto/rand`, without modulo bias, with at least one lowercase letter, uppercase letter, digit, and symbol from `-_.!@#%*`. No options for length or alphabet.
- Never print or return it. The response is the usual account summary.
- The account is saved before the form is filled, so a failed registration leaves an account to retry with, replace, or remove. Say so in the docs.

### Out of scope
Capturing a TOTP seed while enrolling, changing the password of an existing account, email confirmation, and a `register` command.

### Verification
- Unit tests for the generator's character classes and length, both usage errors, and the absence of the generated password from CLI and MCP output, including errors.
- `task test:browser`: a form with a marked new password and confirmation, one with two unmarked password inputs, one with a single password input, and a change-password form with three inputs that is refused.
- An end-to-end case in the test application: save with a generated password, register, then sign in, over MCP.

## Acceptance criteria

- [x] new-password fills the account's password into the new password input and its confirmation, only when named in --only
  Evidence: ran edfaa9222c27: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec go -- go test -tags browser -count=1 -run 'TestPageScript|TestRepeatedPasswordWords' ./internal/fill/
- [x] account add --generate-password and save_account generate_password store a random password that is never printed, returned, or logged
  Evidence: ran edfaa9222c27: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec go -- go test -count=1 -run 'TestGeneratedPassword|TestGeneratePassword|TestRefusedCommandLines|TestMCPSaveAccountEchoesNothing' ./internal/cli/ ./internal/vault/
- [x] An unclear form, such as a change-password form with three unmarked password inputs, is refused before the secret is read
  Evidence: ran edfaa9222c27: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec go -- go test -tags browser -count=1 -run 'TestPageScript/change|TestRefusalsSpendNothing' ./internal/fill/
- [x] An end-to-end test registers a user with a generated password and then signs in with it over MCP
  Evidence: ran edfaa9222c27: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec go bun -- go test -tags browser -count=1 -run TestRegistration ./internal/e2e/
- [x] docs/design.md has no planned section left for this work, and README.md and help text cover registration
  Evidence: ran edfaa9222c27: sh -c 'grep -q ACRED-26 docs/design.md && exit 1; grep -q "new-password" README.md && /Users/brett/.zinit/plugins/mise/mise/bin/mise exec go -- go run ./cmd/acred help account add | grep -q generate-password && /Users/brett/.zinit/plugins/mise/mise/bin/mise exec go -- go run ./cmd/acred help fill | grep -q new-password'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran edfaa9222c27: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 44a58173eafe: git diff main..HEAD on *_test.go: cases and tests only added; none removed or skipped (harness mcp() gained optional flags)
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 44a58173eafe: design.md Registration and Not caught updated for the self-submit, clearing and repeat-word rules; README and help describe implemented behavior
