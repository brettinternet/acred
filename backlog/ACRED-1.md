---
id: ACRED-1
title: Implement shared error codes and origin validation/matching
status: done
type: feature
priority: high
labels: [security, config]
milestone: m1
refs: [docs/design.md]
files:
  - internal/acrederr/
  - internal/origin/
  - internal/cli/root.go
  - internal/cli/root_test.go
  - docs/design.md
created: 2026-12-30T19:30:03Z
updated: 2026-12-30T20:14:41Z
---

Establish the shared error contract and origin policy engine used across `internal/vault`, `internal/fill`, `internal/cdp`, `internal/totp`, and `internal/cli`.

### Design reference
See `docs/design.md` sections **Accounts and secrets**, **Interface** (error codes), and **Trust boundaries**.

### Requirements

#### 1. Stable error codes (`internal/acrederr`)
Define exported constants for all 16 failure codes from `docs/design.md`:
- `browser_unavailable`, `no_matching_tab`, `ambiguous_tab`, `origin_not_allowed`
- `no_field`, `ambiguous_field`, `no_submit_control`, `navigated`, `page_unresponsive`
- `unknown_account`, `no_totp`, `totp_busy`
- `store_unavailable`, `store_denied`, `source_failed`, `not_permitted`

Provide a typed `*acrederr.Error` with:
- `Code string`
- `Message string`
- `Details map[string]any` (optional structured recovery facts, e.g. candidate tabs, retry_after, page origin)
- `Err error` (unwrapped via `Unwrap()`, never serialized into JSON if it could contain internal noise; never include secrets)
- Helpers `CodeOf(error) string` and `IsCode(error, string) bool`.

Update `internal/cli/root.go` so `*acrederr.Error` renders `{"error":{"code":...,"message":...,"details":...}}` (omitting `details` when empty) in `--json` mode and an actionable message on stderr in human mode, returning `ExitError` (`1`).

#### 2. Origin parsing, validation, and matching (`internal/origin`)
- **Exact serialized origin**: `scheme://host` or `scheme://host:port` (lowercase scheme/host, strip default ports `:443` for `https` and `:80` for `http`). Reject paths (other than empty), queries, fragments, userinfo, and schemes other than `http`/`https`.
- **Browser-pinned loopback hosts**: `localhost`, any subdomain under `.localhost`, `127.0.0.0/8`, and `[::1]`.
  - Allowed to use `http` without `allowHTTP`.
  - Allowed to use `*` as port (e.g. `http://localhost:*`).
  - Allowed to begin with a `*.` label on `.localhost` names (e.g. `http://*.myapp.localhost:*`, `http://*.localhost:*`), matching one or more DNS labels under the suffix while rejecting the bare suffix and non-loopback hosts.
- **Non-loopback `http` origins**: must be exact (no host or port wildcards) and require `allowHTTP=true`.
- **Non-loopback `https` origins**: exact serialized origin (no wildcards), no extra flag needed.
- A `*` port also matches an origin serialized without a port (the scheme's default).
- Reject non-ASCII hosts with a message asking for the punycode form, because browsers serialize origins in punycode.
- Provide `ParseAccountOrigin(raw string, allowHTTP bool) (Rule, error)`, `Normalize(raw string) (string, error)` (for exact page origins like `self.origin` or tab URLs), and `Rule.Matches(serializedOrigin string) bool`. The `--allow-save` patterns belong to ACRED-16, their only consumer.
- Note: Keep `docs/design.md` implementation package list aligned with any new internal packages.

### Verification
- Table-driven unit tests for `internal/acrederr`, `internal/origin`, and `internal/cli` error rendering.
- Run `task ci`.

## Acceptance criteria

- [x] All 16 stable error codes from docs/design.md are defined in internal/acrederr and render structured code, message, and optional details in internal/cli JSON error output
  Evidence: ran ab21269cc4d3: sh -c 'n=0; for c in $(grep "^Failures carry" docs/design.md | sed "s/\. With .*//" | grep -oE "\`[a-z_]+\`" | tr -d "\`"); do n=$((n+1)); grep -q "= \"$c\"$" internal/acrederr/acrederr.go || exit 1; done; test $n -eq 16 && go test -count=1 -run "TestCodeOf|TestReportAcredError" ./internal/acrederr ./internal/cli'
- [x] internal/origin validates and normalizes exact https origins, rejects paths/queries/fragments/userinfo, and strips default ports (:80, :443)
  Evidence: ran ab21269cc4d3: go test -count=1 -run 'TestParseAccountOrigin|TestNormalize' ./internal/origin
- [x] Loopback hosts (localhost, *.localhost, 127.0.0.0/8, [::1]) permit http without allowHTTP, wildcard port (*), and leading *. label on .localhost names
  Evidence: ran ab21269cc4d3: go test -count=1 -run 'TestParseAccountOrigin|TestRuleMatches' ./internal/origin
- [x] Non-loopback http account origins are rejected unless allowHTTP is true and never allow host or port wildcards
  Evidence: ran ab21269cc4d3: go test -count=1 -run 'TestParseAccountOrigin|TestRuleMatches' ./internal/origin
- [x] Focused unit tests pass with task race and task ci
  Evidence: ran ab21269cc4d3: sh -c 'task race && task ci'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran ab21269cc4d3: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran ab21269cc4d3: sh -c '! git diff --diff-filter=DM main...HEAD -- "*_test.go" | grep -E "^-[^-]|t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran ab21269cc4d3: sh -c 'grep -q "^internal/acrederr" docs/design.md && grep -q "^internal/origin" docs/design.md && grep -q punycode docs/design.md && grep -q "omitting .details." docs/design.md' # design.md: package list, origin contract (default ports, * port, *. labels, punycode), JSON error envelope; no README/help changes needed
