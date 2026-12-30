---
id: ACRED-2
title: Implement TOTP parsing, code generation, and lockless queue
status: done
type: feature
priority: high
labels: [totp, security]
milestone: m1
blocked_by: [ACRED-1]
refs: [docs/design.md]
files: [internal/totp/]
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T20:22:26Z
---

Implement RFC 6238 TOTP configuration parsing, code generation, and the lockless marker-file queue in `internal/totp`.

### Design reference
See `docs/design.md` sections **TOTP queue**, **Accounts and secrets**, **Trust boundaries**, **Cryptography**, and **Implementation**.

### Requirements

#### 1. Parsing and code generation (Go standard library only)
- Accept either an `otpauth://totp/...` URI or a bare base32 secret:
  - `otpauth://totp/...`: extract `secret` (required), `algorithm` (optional: `SHA1` default, `SHA256`, `SHA512`), `digits` (optional: default `6`, allow `6`–`8`), `period` (optional: default `30`, positive integer seconds). Reject `otpauth://hotp/...`, unsupported algorithms, invalid base32, or out-of-range parameters.
  - Bare base32 secret: case-insensitive, ignore spaces and hyphens, tolerate omitted `=` padding; default to SHA-1, 6 digits, 30s period.
- Implement RFC 6238 HOTP/TOTP generation using `crypto/hmac`, `crypto/sha1`, `crypto/sha256`, `crypto/sha512`, and `encoding/base32` (no external TOTP dependency).
- Generate zero-padded codes for a specific `time.Time` or time step `step = floor(unix / period)`.
- **Trust boundary**: never expose raw secrets/seeds in `String()`, `GoString()`, error messages, or logs.

#### 2. Lockless marker-file TOTP queue
A TOTP code is accepted once per period, so concurrent sign-ins to one account must take turns without a daemon:
- Queue directory defaults to `<os.UserCacheDir()>/acred/totp/<sha256(alias)>/` (hashing the alias prevents path traversal or OS case-sensitivity issues), with injectable cache dir and clock for tests.
- Reservation algorithm:
  1. Compute current step `s = floor(now / period)`. If the time remaining in step `s` is too short (e.g. `< 5s` safety margin, configurable for tests), start from `s + 1`.
  2. Scan forward from the starting step while `stepStart - now <= 40s` (keeps a fill within the 60-second default request timeout of TypeScript SDK MCP clients).
  3. Attempt to reserve step `k` by atomically creating marker file `<dir>/<k>` with `os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)`.
  4. On `os.ErrExist`, advance to `k + 1`.
  5. If no step within 40 seconds is free, return `*acrederr.Error` with code `totp_busy` and `Details` containing `retry_after_seconds` and `retry_at` (RFC 3339 UTC) without creating a marker.
- Return a `Reservation` holding the reserved step, its start time, and `Wait(ctx) error` which sleeps until the step begins (honoring `ctx.Done()`). A caller that dies or cancels wastes only its own reserved step.
- Opportunistically prune expired marker files (`step < currentStep - 1`) so the cache directory does not accumulate unbounded files.

### Verification
- RFC 6238 test vectors for SHA-1, SHA-256, and SHA-512; `otpauth://` and bare base32 parsing (valid & invalid cases); seed redaction checks.
- Deterministic queue tests with fake clock + temp dir: step-boundary skip, concurrent reservations claiming distinct consecutive steps, `totp_busy` when >40s out, cancellation, and expired marker cleanup.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] RFC 6238 TOTP generation matches standard test vectors for SHA-1, SHA-256, and SHA-512 with configurable digits and period using only Go stdlib
  Evidence: ran e6a39e9a51fa: go test -count=1 -run TestRFC6238Vectors ./internal/totp/ # independent verifier rerun
- [x] Parser accepts otpauth://totp URIs and bare base32 secrets (case-insensitive, unpadded, whitespace-tolerant) and rejects hotp or invalid inputs without leaking the secret in errors
  Evidence: ran e6a39e9a51fa: go test -count=1 -run 'TestParse|TestConfigRedactsSecret' ./internal/totp/ # independent verifier rerun
- [x] Lockless marker-file queue atomically reserves consecutive periods across concurrent callers using O_CREATE|O_EXCL in the user cache directory
  Evidence: ran e6a39e9a51fa: go test -race -count=1 -run 'TestReserveConcurrentThenBusy|TestReservePrunesExpiredMarkers|TestReservationWait' ./internal/totp/ # independent verifier rerun
- [x] Queue skips a current period with insufficient remaining time and returns acrederr totp_busy with retry timing when the earliest available turn is more than 40 seconds away
  Evidence: ran e6a39e9a51fa: go test -count=1 -run 'TestReserveSkipsShortStep|TestReserveConcurrentThenBusy' ./internal/totp/ # independent verifier rerun
- [x] Unit tests pass under task race and task ci
  Evidence: ran e6a39e9a51fa: task ci # independent verifier rerun

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e6a39e9a51fa: task ci # independent verifier rerun
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e6a39e9a51fa: git diff --exit-code --diff-filter=DMR main -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e6a39e9a51fa: internal-only package; no CLI/help/README change; implements docs/design.md TOTP queue (40s cap, totp_busy, marker files in user cache dir) and Cryptography (SHA1 default, SHA256/512 via otpauth) as written
