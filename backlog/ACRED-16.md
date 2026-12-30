---
id: ACRED-16
title: Add MCP save_account tool with --allow-save, --allow-save-alias, and --allow-overwrite policy
status: done
type: feature
priority: medium
labels: [mcp, cli, security]
milestone: m2
blocked_by: [ACRED-9]
refs: [docs/design.md]
files: [internal/cli/mcp.go, internal/cli/mcp_test.go, internal/origin/]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T23:00:53Z
---

Add opt-in account creation/replacement over MCP via the `save_account` tool, gated by strict origin, alias, and overwrite policy flags on `acred mcp`.

### Design reference
See `docs/design.md` sections **Interface → Account changes over MCP** and **Trust boundaries**.

### Requirements
- Extend `acred mcp` flags:
  - `--allow-save <pattern>` (repeatable): enables and registers the `save_account` MCP tool. Every origin on the saved account must match at least one pattern (add `ParseSavePattern(raw string) (Pattern, error)` and `Pattern.MatchesRule(rule Rule) bool` to `internal/origin`: origin syntax with host `*.` and port `*` wildcards allowed on any host, plus `*` alone matching everything). Validate patterns at server startup (return `ExitUsage` on invalid pattern).
  - `--allow-save-alias <glob>` (repeatable): when provided, the account alias must match at least one glob (e.g. `dev-*`, using `path.Match` semantics; validate syntax at startup).
  - `--allow-overwrite` (bool): permits `save_account` to replace accounts whose `created_via == "cli"`. Without `--allow-overwrite`, `save_account` may create new aliases and replace accounts whose `created_via == "mcp"`, but MUST refuse with `not_permitted` when replacing a CLI-created account.
- When `--allow-save` is omitted, `save_account` MUST NOT be registered in MCP `tools/list`.
- `save_account` MCP tool contract:
  - Inputs: `alias` (string, required), `origins` ([]string, required, non-empty), `allow_http` (bool, optional), `username` (string, required), `password` (string, required), `totp` (string, optional: `otpauth://` URI or bare base32).
  - NEVER accepts shell command fields (`username_command`, etc.).
  - A pattern matches an account origin only if it covers everything that origin can match: `http://localhost:3000` does not cover `http://localhost:*`.
  - Validates account origins via `internal/origin.ParseAccountOrigin`, enforces every `--allow-save` / `--allow-save-alias` / `--allow-overwrite` rule BEFORE writing, and returns `not_permitted` with clear policy details on refusal.
  - Replaces the account as a whole and stores `CreatedVia: "mcp"`.
  - Errors for arguments that fail schema validation must not echo the arguments, which hold secrets. Check what the SDK's own validation errors contain.
  - Returns only `AccountSummary` (`alias`, `origins`, `has_totp`, `created_via`) — never echoes username, password, or TOTP seed back in the response or errors.

### Verification
- In-memory MCP tests covering: default absence of `save_account`, `--allow-save 'http://localhost:*'` allowing localhost and rejecting external origins, multi-origin account rejected if ANY origin violates policy, `--allow-save-alias 'dev-*'`, replacing MCP-created account without `--allow-overwrite`, refusing CLI-created account without `--allow-overwrite` (`not_permitted`), allowing CLI overwrite with `--allow-save '*' --allow-overwrite`, and zero secret echoing.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] save_account is absent from MCP tools/list unless at least one --allow-save pattern is passed to acred mcp
  Evidence: ran 078fc1181006: mise exec go -- go test -count=1 -run '^(TestMCPTools|TestMCPSaveAccount)$' ./internal/cli
- [x] Every origin of an account passed to save_account must match a configured --allow-save pattern (supporting * and host/port wildcards) or fail with not_permitted
  Evidence: ran 078fc1181006: mise exec go -- go test -count=1 -run '^(TestMCPSaveAccount|TestSavePattern)$' ./internal/cli ./internal/origin
- [x] When --allow-save-alias is set, aliases failing all globs return not_permitted
  Evidence: ran 078fc1181006: mise exec go -- go test -count=1 -run '^(TestMCPSaveAccount|TestMCPSavePolicyFlagsDoNotSplit)$' ./internal/cli
- [x] Without --allow-overwrite, save_account creates new aliases and replaces MCP-created accounts but refuses to overwrite CLI-created accounts with not_permitted; --allow-overwrite permits replacing CLI accounts
  Evidence: ran 078fc1181006: mise exec go -- go test -count=1 -run '^(TestMCPSaveAccount|TestMCPSaveAccountOverwrite|TestSaveIfExcludesOtherSaves|TestLockFileGivesUp)$' ./internal/cli ./internal/vault
- [x] save_account stores created_via=mcp as a whole account, rejects command fields, and never echoes secrets in responses or errors
  Evidence: ran 078fc1181006: mise exec go -- go test -count=1 -run '^(TestMCPSaveAccount|TestMCPSaveAccountEchoesNothing)$' ./internal/cli
- [x] In-memory MCP tests pass under task race and task ci
  Evidence: ran 078fc1181006: sh -c 'task race && task ci'
- [x] A save_account call with malformed arguments, such as a password of the wrong type, returns an error that does not contain the argument values
  Evidence: ran 078fc1181006: mise exec go -- go test -count=1 -run '^TestMCPSaveAccountEchoesNothing$' ./internal/cli

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 078fc1181006: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed c913a6e4ba2f: git diff main..HEAD: tests are additions; existing test code changed only by a variadic flags parameter on serveMCP, two cases added to TestSaveValidation, and envelope checks added to TestMCPSaveAccountEchoesNothing [Confirmed by the independent verifier at de3d87f; landed as 078fc118100625b138e60cacd8f5f321d3f604b9, unchanged apart from a rebase.]
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c913a6e4ba2f: README MCP section, docs/design.md and flag help describe the implemented behavior, including fixed protocol error text; task ci check:format passed [Confirmed by the independent verifier at de3d87f; landed as 078fc118100625b138e60cacd8f5f321d3f604b9, unchanged apart from a rebase.]
