---
id: ACRED-25
title: Replace fill login and fill totp with one fill command
status: done
type: feature
priority: high
labels: [cli, mcp, security]
milestone: m2
blocked_by: [ACRED-12, ACRED-16, ACRED-23]
refs: [docs/design.md]
files:
  - internal/fill/
  - internal/vault/
  - internal/cli/
  - internal/acrederr/
  - internal/e2e/
  - scripts/smoke.sh
  - README.md
  - docs/design.md
created: 2026-12-30T22:47:56Z
updated: 2026-12-31T02:28:01Z
---

Replace `acred fill login` and `acred fill totp`, and the MCP tools `fill_login` and `fill_totp`, with one `fill` in which the username, password, and code are fields.

### Intent
acred is mainly for credentials, but the forms that need them are not only sign-in forms: confirming a password, pasting an API key into settings, registering a development user. "Login" is too narrow a name and would need a new command per scenario. Nothing has been released, so replace the old commands outright, with no aliases, before the first release.

The boundary: acred fills values that belong to an account, on any form at that account's origins. The agent handles ordinary form data.

### Design reference
`docs/design.md`, **Planned: one fill command**. Fold that section into the sections it changes as part of this task, leaving only what ACRED-26 and ACRED-27 still have to do.

### Requirements

#### 1. Command and tool
- `acred fill [alias] [--only <field>[,<field>...]] [--target <id>] [--submit | --no-submit]`, with the browser binding flags. `--only` may be repeated. Both submit flags together is a usage error. A second positional argument is a usage error that points to `--only`, without quoting the argument.
- MCP `fill`: every input is optional: `alias`, `only`, `target`, and `submit`. An empty `only` list means the same as none. The tool description states both submit defaults and what happens without an alias.
- Remove the old commands and tools.
- The CLI and MCP return the same object: `alias`, `target`, `origin`, `filled`, `submitted`. The CLI's `target_id` becomes `target`.
- Help uses plain wording ("the browser", not "the bound browser") and shows examples.

#### 1a. Without an alias
- Consider the open tabs, or only the tab of `--target`, and every saved account whose origins allow each tab. Continue only if that gives exactly one pair of tab and account.
- No pair is `no_matching_account`, with the open tabs in `details.candidates`. More than one pair is `ambiguous_account`, with the aliases and tabs that match. Both are new stable codes. Tabs are redacted as in `ambiguous_tab`.
- Use metadata only. The later checks are unchanged, including the origin check inside the page.
- `--only` does not narrow the choice of account.

#### 1b. With an alias
- Look the account up before connecting to the browser, so a wrong alias is `unknown_account` even when no browser is running.
- Field names here are `username`, `password`, and `totp`. ACRED-20 adds named fields and ACRED-26 adds `new-password`.

#### 2. Without `--only`: sign in, and submit by default
- Password and username detection stay as they are.
- A form may ask for a password and a code together: fill both in one call, after waiting for the code's turn.
- Beside a password or a username candidate in the same form, only an unmistakable code field counts: `autocomplete="one-time-code"`, a name or label containing `otp`, `2fa`, or `mfa`, or a row of single-character boxes. The broader match on `code` and `token` applies only when the page has neither, so an invite or company code never receives a TOTP code or uses up a step.
- A code field and a username candidate in different forms, with no password field, is `ambiguous_field`. The caller names the field it wants.
- **Bug in the current page script:** `findLogin` ignores `new-password` inputs, so a sign-up page with an email field looks like an identifier-first sign-in, and acred fills the username and submits it. If the page has new-password inputs and no current password input, refuse with `no_field` and say that the page asks for a new password.

#### 3. With `--only`: fill exactly those fields, and do not submit by default
- Locate every listed field before anything is filled. If one is missing, refuse with `no_field` naming it, and fill nothing.
- Detection of each field is unchanged. A listed `totp` may use the broader match.
- The fields need to share one form only when submitting.
- A repeated name counts once.

#### 4. Accounts with only some values
- The username and password become optional in `account add` (empty input skips) and `save_account`. An account needs at least one value or command.
- Store the names of the fields an account can fill in its metadata, because the page is checked before the secret is read. No migration: nothing has been released, so an account saved by an earlier build is refused and must be added again.
- Listings, `account add`, and `save_account` return `fields`, such as `["username","password","totp"]`, in place of `has_totp`.
- Replace the error code `no_totp` with `no_value`, for a field the account has no value for, with `details.field`. When signing in, a password field without a value is `no_value`. A username or code field without one is skipped if anything else can be filled, and is `no_value` otherwise.

### Verification
- Unit tests for a fill without an alias (one pair, none, two accounts on one tab, two tabs for one account, and with `--target`), a wrong alias with no browser, both submit defaults and their overrides in the CLI and MCP, the usage error, a missing listed field that fills nothing, `no_value`, and accounts with only some values.
- `task test:browser`: password and code on one form, a sign-up page that is refused, an invite code beside a username, a code form beside an email form, and a password confirmation filled by name without submitting.
- Move the existing CLI, MCP, smoke, and end-to-end tests to the new command without dropping a case, and sign in once without an alias in each end-to-end interface.
- Update `README.md` and all help text.

## Acceptance criteria

- [x] acred fill [alias] [--only <field>,...] and one MCP fill tool replace fill login, fill totp, fill_login, and fill_totp, with no aliases left
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/cli -run '\''TestMCPTools|TestFill$|TestRefusedCommandLines'\'' && ! rg -n '\''fill_login|fill_totp|fill login|fill totp'\'' README.md docs internal scripts -g '\''!commands_test.go'\'''
- [x] Without --only a fill signs in and submits; with it, it fills exactly those fields and does not submit; --submit, --no-submit, and MCP submit override both
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/cli -run '\''TestFill$|TestMCPTools|TestMCPErrors'\'''
- [x] A form asking for a password and a code is filled in one call
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -tags browser -count=1 ./internal/fill -run '\''TestPageScript/combined'\'''
- [x] Signing in refuses a sign-up page without filling or submitting anything, and a test in Chrome covers it
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -tags browser -count=1 ./internal/fill -run '\''TestPageScript/(signup|new-password|signin-and-signup|hidden-signup-view)'\'''
- [x] An invite or company code field beside a username or password never receives a TOTP code or uses up a step
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -tags browser -count=1 ./internal/fill -run '\''TestPageScript/(invite|company|handle|plain-boxes)'\'''
- [x] A listed field that is missing from the page is refused before anything is filled
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -tags browser -count=1 ./internal/fill -run '\''TestPageScript/(login_listed_field_missing|confirm_listed_username_missing)'\'''
- [x] Username and password are optional, an account needs at least one value, and listings return the names of its fields in place of has_totp
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/vault ./internal/cli -run '\''TestPartialAccounts|TestSaveValidation|TestAccountCommands|TestMCPSaveAccount'\'' && ! rg -n '\''has_totp|HasTOTP'\'' README.md docs internal scripts'
- [x] no_value replaces no_totp and names the field
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/fill ./internal/cli -run '\''TestNoValue|TestFillRefusals|TestMCPErrors'\'' && mise exec go -- go test -tags browser -count=1 ./internal/fill -run '\''TestPageScript/login_no_password_value'\'' && ! rg -n '\''no_totp|NoTOTP'\'' README.md docs internal scripts'
- [x] docs/design.md describes the new command in its main sections, and README.md and help text match it
  Evidence: ran 7f04e1c86aa1: sh -c 'rg -q '\''acred fill \[<alias>\]'\'' docs/design.md && rg -q '\''acred fill'\'' README.md && ! rg -n '\''planned-one-fill|Planned: one fill'\'' README.md docs && mise exec go -- go run ./cmd/acred fill --help | rg -e '\''--only'\'''
- [x] Without an alias a fill proceeds only for exactly one pair of tab and account, and otherwise returns no_matching_account or ambiguous_account with the choices
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/fill -run TestFillWithoutAlias'
- [x] A wrong alias is unknown_account even when no browser is running
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/cli -run '\''TestFillRefusals|TestMCPStartsWithoutStoreOrBrowser'\'''
- [x] The CLI and MCP return the same result object, which names the account used
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec go -- go test -count=1 ./internal/cli -run '\''TestFill$|TestMCPTools'\'''

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7f04e1c86aa1: sh -c 'mise exec -- task ci && mise exec -- task test:browser'
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 281001c96ebb: git diff 9322472: no test function deleted or skipped; old-command cases moved to fill. Cases whose expectation changed, each because the item or a supervisor decision changed the behavior: vault "no username"/"no password" -> "no values" plus TestPartialAccounts; MCP "empty password" -> "no values"; MCP nil-arguments "no alias" error -> wrong-type errors; CLI "fill without name" -> "old fill command"; page "new-password" (change-password form) submitted -> refused, with an --only password case beside it. [Confirmed by the independent verifier at 76ea44b; landed as 7f04e1c86aa1fa046ca2a4f7a5e3c4473bf198dd, rebased, plus two corrected sentences in docs/design.md.]
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 281001c96ebb: Read README.md, the docs/design.md diff, and fill --help: implemented behavior only; field detection states the new-password, masked code, invite/company and separate-form rules; ACRED-20/26/27 remain marked not implemented. [Confirmed by the independent verifier at 76ea44b; landed as 7f04e1c86aa1fa046ca2a4f7a5e3c4473bf198dd, rebased, plus two corrected sentences in docs/design.md.]
