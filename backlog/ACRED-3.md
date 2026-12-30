---
id: ACRED-3
title: Implement account model, validation, and secret store abstraction
status: done
type: feature
priority: high
labels: [keychain, security, config]
milestone: m1
blocked_by: [ACRED-1, ACRED-2]
refs: [docs/design.md]
files: [internal/vault/, .taskfiles/cli.yaml]
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T20:29:36Z
---

Implement the core account schema, validation, service layer, in-memory test store, and platform store build-tag seams in `internal/vault`.

### Design reference
See `docs/design.md` sections **Accounts and secrets**, **Interface**, **Trust boundaries**, and **Implementation**.

### Requirements

#### 1. Account model (single item per account, no config file)
Each account is one store item with two parts, each a JSON document, always written together:
- **Metadata**, stored as item attributes and readable without the secret: `Origins`, `TOTP` digits and period (absent when there is no TOTP), `CreatedVia`, `SavedAt` (RFC 3339 with nanoseconds, set on every save).
- **Secret**: `Username`, `Password`, TOTP seed and algorithm.

The TOTP digits and period are metadata because the queue and the split-box detection need them before the secret may be read.

Fields:
- `Alias string`: non-empty, validated safe identifier (no whitespace, control chars, or path separators).
- `Origins []string`: non-empty, deduplicated, normalized via `internal/origin.ParseAccountOrigin`. `--allow-http` is checked once, on save; origins read back from the store are parsed with `allowHTTP=true`, or a permitted `http` origin would stop working.
- `Username string` and `Password string`. ACRED-15 adds the credential manager commands as new optional keys, which needs no migration, so reserve nothing for them here. ACRED-20 adds named fields the same way. Unknown keys in either document must not be silently dropped into a partial account: fail to read an item with keys this version does not know.
- `TOTP *TOTPField`: optional; stores normalized TOTP config (secret, algorithm, digits, period).
- `CreatedVia string`: `"cli"` or `"mcp"` (tracks provenance for MCP `--allow-overwrite` policy).
- `AccountSummary`: `Alias`, `Origins`, `HasTOTP`, `CreatedVia` — guaranteed never to include username, password, or TOTP seed.

#### 2. Store interface and Service layer
- Define the `Store` interface. Lookup is always by exact alias, so it needs no search method:
```go
type Record struct {
    Alias    string
    Metadata []byte
}

type Store interface {
    List(ctx context.Context) ([]Record, error)                       // metadata only
    Metadata(ctx context.Context, alias string) ([]byte, error)       // metadata only
    Get(ctx context.Context, alias string) (metadata, secret []byte, err error) // one read of one item
    Put(ctx context.Context, alias string, metadata, secret []byte) error
    Delete(ctx context.Context, alias string) error
}
```
- Implement `Service` wrapping a `Store`:
  - `Save(ctx, Account)`: validates whole account (alias, origins, credentials, optional TOTP) and replaces the whole item atomically. Provide NO API to edit origins in place without supplying the full account.
  - `Lookup(ctx, alias) (AccountSummary, error)`: metadata only; returns `unknown_account` if absent. The summary also carries the TOTP digits and period and `SavedAt`.
  - `Reveal(ctx, summary) (Account, error)`: reads metadata and secret together and fails if `SavedAt` differs from the summary's, so a secret saved after the checks is never filled under the old origins. This is a plain error asking the caller to retry, not a new stable code.
  - `Delete(ctx, alias) error`: returns `unknown_account` if absent.
  - `List(ctx) ([]AccountSummary, error)`: returns sorted summaries from metadata alone. An optional URL keeps only the accounts whose origins match it, using `internal/origin`.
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

- [x] Each account is one store item whose metadata (origins, TOTP digits and period, created_via, saved_at) is readable without its secret (username, password, TOTP seed)
  Evidence: ran 4900016e2519: sh -c 'mise exec go -- go test -count=1 ./internal/vault -run TestSaveRevealRoundTrip -v'
- [x] Service enforces whole-account save/replace with no in-place origin mutation and maps missing accounts to acrederr unknown_account
  Evidence: ran 4900016e2519: sh -c 'mise exec go -- go test -count=1 ./internal/vault -run '\''TestSaveRevealRoundTrip|TestRevealFailsAfterReplace|TestUnknownAccount|TestSaveValidation'\'' -v'
- [x] AccountSummary and error paths never expose passwords or TOTP seeds
  Evidence: ran 4900016e2519: sh -c 'mise exec go -- go test -count=1 ./internal/vault -run '\''TestSecretsNeverPrinted|TestSaveValidation|TestUnknownKeysFailToRead'\'' -v'
- [x] Thread-safe MemoryStore and build-tagged platform store seams (store_darwin.go, store_linux.go, store_other.go) compile cleanly with CGO_ENABLED=0
  Evidence: ran 4900016e2519: sh -c 'for os in darwin linux windows freebsd; do GOOS=$os CGO_ENABLED=0 mise exec go -- go build ./... || exit 1; done && mise exec go -- go test -race -count=1 ./internal/vault -run TestMemoryStoreConcurrent'
- [x] Unit tests pass under task race and task ci
  Evidence: ran 4900016e2519: sh -c 'task race && task ci'
- [x] task cli:check vets and runs Staticcheck for both GOOS=darwin and GOOS=linux on any host
  Evidence: ran 4900016e2519: sh -c 'task cli:check'
- [x] Lookup and List never call the Store method that reads secrets, and Reveal fails when the account was replaced after Lookup
  Evidence: ran 4900016e2519: sh -c 'mise exec go -- go test -count=1 ./internal/vault -run '\''TestLookupAndListNeverReadSecrets|TestRevealFailsAfterReplace'\'' -v'
- [x] A stored http origin saved with --allow-http still matches after reload, and an item with unknown keys fails to read instead of loading partially
  Evidence: ran 4900016e2519: sh -c 'mise exec go -- go test -count=1 ./internal/vault -run '\''TestAllowHTTPOriginSurvivesReload|TestUnknownKeysFailToRead'\'' -v'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 4900016e2519: sh -c 'task ci'
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 4900016e2519: sh -c 'test -z "$(git diff --name-only --diff-filter=DM "$(git merge-base main HEAD)"..HEAD -- "*_test.go")" && ! git diff "$(git merge-base main HEAD)"..HEAD -- "*_test.go" | grep -E "^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 61347a6e0229: sh -c 'test -z "$(git diff --name-only 6f39b2a..HEAD -- README.md docs/ cmd/ internal/cli/)"' # No README/docs/help changes on landed commit; docs/design.md matches metadata/secret split and store_unavailable stubs.
