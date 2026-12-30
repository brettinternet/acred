---
id: ACRED-3
title: Implement account model, validation, and secret store abstraction
status: todo
type: feature
priority: high
labels: [keychain, security, config]
milestone: m1
blocked_by: [ACRED-1, ACRED-2]
refs: [docs/design.md]
files: [internal/vault/, .taskfiles/cli.yaml]
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T19:41:07Z
---

Implement the core account schema, validation, service layer, in-memory test store, and platform store build-tag seams in `internal/vault`.

### Design reference
See `docs/design.md` sections **Accounts and secrets**, **Interface**, **Trust boundaries**, and **Implementation**.

### Requirements

#### 1. Account model (single item per account, no config file)
Each account is stored as one JSON payload in the secret store so policy and secret never drift apart:
- `Alias string`: non-empty, validated safe identifier (no whitespace, control chars, or path separators).
- `Origins []string`: non-empty, deduplicated, normalized via `internal/origin.ParseAccountOrigin`.
- `Username string` and `Password string`. ACRED-15 adds the credential manager commands as new optional keys, which needs no migration, so reserve nothing for them here.
- `TOTP *TOTPField`: optional; stores normalized TOTP config (secret, algorithm, digits, period).
- `CreatedVia string`: `"cli"` or `"mcp"` (tracks provenance for MCP `--allow-overwrite` policy).
- `AccountSummary`: `Alias`, `Origins`, `HasTOTP`, `CreatedVia` — guaranteed never to include username, password, or TOTP seed.

#### 2. Store interface and Service layer
- Define `Store` interface: `Get(ctx, alias) ([]byte, error)`, `Put(ctx, alias, data) error`, `Delete(ctx, alias) error`, `List(ctx) ([]string, error)` (or typed item records).
- Implement `Service` wrapping a `Store`:
  - `Save(ctx, Account)`: validates whole account (alias, origins, credentials, optional TOTP) and replaces the whole item atomically. Provide NO API to edit origins in place without supplying the full account.
  - `Get(ctx, alias) (Account, error)`: returns `unknown_account` if absent.
  - `Delete(ctx, alias) error`: returns `unknown_account` if absent.
  - `List(ctx) ([]AccountSummary, error)`: returns sorted summaries without exposing secrets.
- Implement thread-safe `MemoryStore` for unit and integration tests (tests must never touch the real OS keychain).

#### 3. Clean platform store build-tag seam (avoids merge conflicts across parallel tasks)
Provide `Open() (Store, error)` delegating to `newPlatformStore()` with three separate build-tagged files:
- `internal/vault/store_darwin.go` (`//go:build darwin`): initial stub returning `store_unavailable` (implemented in ACRED-4).
- `internal/vault/store_linux.go` (`//go:build linux`): initial stub returning `store_unavailable` (implemented in ACRED-5).
- `internal/vault/store_other.go` (`//go:build !darwin && !linux`): returns `store_unavailable`.

This guarantees ACRED-4 (macOS) and ACRED-5 (Linux) can be implemented in parallel, overlapping only in `go.mod` and `go.sum`.

Build tags hide each file from checks on the other system, and CI runs `task cli:check` only on Linux. Make `task cli:check` run `go vet` and Staticcheck for both `GOOS=darwin` and `GOOS=linux`.

### Verification
- Unit tests for serialization round-trip, alias/origin/TOTP validation, whole-account replacement, summary redaction, `unknown_account` handling, and `MemoryStore` concurrency under `-race`.
- Run `task ci`.

## Acceptance criteria

- [ ] Account model stores alias, validated origins, username, password, optional TOTP config, and created_via provenance in one JSON payload per account
- [ ] Service enforces whole-account save/replace with no in-place origin mutation and maps missing accounts to acrederr unknown_account
- [ ] AccountSummary and error paths never expose passwords or TOTP seeds
- [ ] Thread-safe MemoryStore and build-tagged platform store seams (store_darwin.go, store_linux.go, store_other.go) compile cleanly with CGO_ENABLED=0
- [ ] Unit tests pass under task race and task ci
- [ ] task cli:check vets and runs Staticcheck for both GOOS=darwin and GOOS=linux on any host

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
