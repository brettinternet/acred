---
id: ACRED-8
title: Implement account and fill CLI subcommands
status: done
type: feature
priority: high
labels: [cli, security]
milestone: m1
blocked_by: [ACRED-1, ACRED-2, ACRED-3, ACRED-6, ACRED-7]
refs: [docs/design.md]
files: [internal/cli/, scripts/smoke.sh, go.mod, go.sum]
created: 2026-12-30T19:32:56Z
updated: 2026-12-30T21:10:04Z
---

Implement the `acred account` and `acred fill` command trees in `internal/cli` using `urfave/cli/v3`.

### Design reference
See `docs/design.md` sections **Interface**, **Accounts and secrets**, **Browser binding**, and **Trust boundaries**.

### Requirements

#### 1. Account commands
- `acred account add <alias> --origin <origin>... [--allow-http]`
  - Require `<alias>` and at least one `--origin` (repeatable flag). Usage errors return `ExitUsage` (`2`).
  - **Trust boundary**: NEVER provide `--password` or `--totp` flags so secrets never enter argv or shell history.
  - Prompt at the terminal:
    - Username (prompt on stderr so `--json` stdout stays clean).
    - Password without echo (via `golang.org/x/term.ReadPassword`, with an injectable prompt reader in tests). When stdin is not a terminal, refuse with a usage error.
    - Optional TOTP (`otpauth://` URI or bare base32, without echo; empty input skips TOTP).
  - If the alias exists, ask for confirmation before prompting for secrets, then replace the whole account. Declining changes nothing and exits `1`.
  - Validate origins via `internal/origin`, parse optional TOTP via `internal/totp`, and save whole account via `internal/vault` with `CreatedVia: "cli"`.
  - Output account summary (human or `--json`), never echoing secrets.
- `acred account list [--url <url>]`
  - `--url` keeps only the accounts that may be filled on that page. An invalid URL is a usage error.
  - Output sorted accounts with `alias`, `origins`, `has_totp`, and `created_via` (human table or `--json`). Zero secrets.
- `acred account rm <alias>`
  - Delete account from vault; return `unknown_account` if not found.

#### 2. Fill commands
- `acred fill login <alias> [--target <id>] [--no-submit] [--user-data-dir <dir>]`
- `acred fill totp <alias> [--target <id>] [--no-submit] [--user-data-dir <dir>]`
  - `--user-data-dir` also reads `ACRED_USER_DATA_DIR` env var.
  - Opens platform vault store, connects browser via `internal/cdp`, invokes `internal/fill`.
  - On success: print concise human status (filled fields, submitted boolean, origin, target) or structured `--json` result — NEVER any secret.
  - On failure: emit stable `acrederr` code, message, and recovery details (e.g., candidate tabs for `ambiguous_tab`/`no_matching_tab`, retry time for `totp_busy`) and return `ExitError` (`1`).

#### 3. Testability & smoke script
- Introduce a clean dependency-injection seam (e.g. `Dependencies` struct for vault store, browser opener, TOTP queue dir/clock, and secret prompter) used by `RunWithDeps` while keeping `cli.Run` simple for `cmd/acred/main.go`.
- Update `scripts/smoke.sh` to verify `acred account --help` and `acred fill --help` (without touching any real keychain or browser).

### Verification
- CLI tests using `vault.MemoryStore` and fake `fill.Browser` covering all subcommands, human & JSON output, exit codes (`0`/`1`/`2`), secret non-leakage in stdout/stderr, and refusal codes.
- Run `task ci`.

## Acceptance criteria

- [x] acred account add prompts without echo for password and optional TOTP (never accepting secrets via flags/args) and stores whole accounts with created_via=cli
  Evidence: ran 0520015e2009: mise exec go -- go test -count=1 ./internal/cli -run 'TestAccountCommands|TestRefusedCommandLines' # Manual pty runs of the real prompter by the worker and, separately, the verifier (memory store; internal/cli unchanged since): password and TOTP never echoed, including input typed ahead; Ctrl-C exits 1 and restores the terminal.
- [x] acred account list prints alias, origins, has_totp, and created_via in human and --json formats with zero secret output, and --url keeps only accounts whose origins match
  Evidence: ran 0520015e2009: mise exec go -- go test -count=1 ./internal/cli -run TestAccountCommands
- [x] acred account rm deletes an account or returns unknown_account
  Evidence: ran 0520015e2009: mise exec go -- go test -count=1 ./internal/cli -run TestAccountCommands
- [x] acred fill login and acred fill totp support --target, --no-submit, and --user-data-dir / ACRED_USER_DATA_DIR, outputting structured status or stable error codes with recovery details
  Evidence: ran 0520015e2009: mise exec go -- go test -count=1 ./internal/cli -run 'TestFill|TestFillRefusals|TestRefusedCommandLines'
- [x] CLI tests cover human/JSON output, exit codes 0/1/2, and secret non-leakage without touching real OS keychain or Chrome
  Evidence: ran 0520015e2009: mise exec go -- go test -count=1 ./internal/cli
- [x] scripts/smoke.sh and task ci pass
  Evidence: ran 0520015e2009: mise exec -- task ci
- [x] acred account add refuses when stdin is not a terminal, and replaces an existing alias only after confirmation
  Evidence: ran 0520015e2009: mise exec go -- go test -count=1 ./internal/cli -run 'TestAccountCommands|TestRefusedCommandLines'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 0520015e2009: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 9519166f6721: sh -c 'git diff --exit-code --diff-filter=DR 3c8ecba8cac092f50264937588a0b09469857c9a HEAD -- '\''*_test.go'\'' && ! git diff 3c8ecba8cac092f50264937588a0b09469857c9a HEAD -- '\''*_test.go'\'' | grep -E '\''^\+.*t\.Skip'\''' # No test file deleted or renamed and no t.Skip added. The one changed assertion (root_test.go TestReportAcredError) is stricter; the verifier read it.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 9519166f6721: Verifier read README and design.md against the code and --help at 239c9b7 (docs unchanged by the rebase): the only store on this commit is macOS Data Protection, untested against a live keychain; Linux reports store_unavailable. Known gap: design.md overstates what usage and generic errors print, tracked in ACRED-22.
