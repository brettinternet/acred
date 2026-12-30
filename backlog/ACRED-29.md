---
id: ACRED-29
title: Allow wildcard subdomains in https account origins
status: done
type: feature
priority: medium
labels: [security, config, cli]
milestone: m2
blocked_by: [ACRED-16]
refs: [docs/design.md]
files:
  - internal/origin/
  - internal/vault/
  - internal/cli/
  - go.mod
  - go.sum
  - docs/design.md
created: 2026-12-30T22:57:59Z
updated: 2026-12-30T23:23:08Z
---

Allow a leading `*.` label on any `https` account origin, so an account can cover subdomains that cannot be listed ahead of time, such as preview deployments or one subdomain per customer.

```
acred account add staging --origin 'https://*.preview.example.com'
```

### Intent
An account already takes several origins through a repeated `--origin`, and each matches exactly. That stays the default. acred fills for an agent and submits by default, so a loose match sends a password to the wrong site with nobody looking. The wildcard is therefore explicit and narrow, and there are no match modes: a path is not a security boundary between pages of one origin, and a small mistake in a regular expression can match an attacker's domain.

### Design reference
`docs/design.md`, **Accounts and secrets**. Replace the note about this task there with the implemented behavior.

### Requirements
- `internal/origin.ParseAccountOrigin` accepts `https://*.<host>[:port]` on hosts that are not loopback. It matches one or more labels under the host and never the host itself, as `.localhost` patterns do.
- Unchanged: a non-loopback `http` origin is exact, a `*` port is for loopback only, `*` is allowed only as the whole first label, and IP addresses take no wildcard.
- Shared domains, using `golang.org/x/net/publicsuffix` with its private section:
  - On save, refuse a wildcard whose host is itself a public suffix, such as `*.com`, `*.co.uk`, `*.github.io`, or `*.vercel.app`, and say why.
  - On match, also require the page's host to have the same registrable domain as the wildcard's host. The check on save is not enough: `amazonaws.com` is not a public suffix but `s3.amazonaws.com` is, so `*.amazonaws.com` would otherwise match a stranger's bucket.
  - Do not repeat the save check when reading a stored account. The list changes between releases, and a new entry must not make an account unreadable; the match check already stops it from being filled there.
- `save_account` accepts these origins under the existing policy: an `--allow-save` pattern must cover everything the wildcard can match. Patterns themselves are the user's policy and may still name a shared domain.
- `account add --help` shows one example and recommends the narrowest wildcard that works, because any subdomain it covers, including an abandoned one, can receive the password.

### Out of scope
Match modes, path or regular expression matching, wildcards inside a label such as `myapp-*.vercel.app`, and adding an origin to a saved account without entering it again.

### Verification
- Table tests in `internal/origin`: deep and single-label subdomains, the bare host, a lookalike such as `evilexample.com`, another port, `http`, IP addresses, the shared domains above, and `evil.s3.amazonaws.com` against `*.amazonaws.com`.
- A stored wildcard on a host that is now a public suffix still lists, and matches nothing.
- `save_account` with a wildcard inside and outside the allowed pattern.
- Run `task ci`.

## Acceptance criteria

- [x] An https account origin with a leading *. label matches subdomains at any depth, and never the bare host, another scheme, or another port
  Evidence: ran c3d17db5f529: mise exec go -- go test -count=1 ./internal/origin -run 'TestRuleMatches|TestParseAccountOrigin' # verifier rerun at aafe896
- [x] A wildcard on a public suffix such as *.com, *.github.io, or *.vercel.app is refused on save with the reason
  Evidence: ran c3d17db5f529: mise exec go -- go test -count=1 ./internal/origin ./internal/cli -run 'TestValidateNew|TestMCPSaveAccountWildcard'
- [x] A wildcard never matches a page with a different registrable domain, such as evil.s3.amazonaws.com for *.amazonaws.com
  Evidence: ran c3d17db5f529: mise exec go -- go test -count=1 ./internal/origin -run 'TestRuleMatches|TestParseAccountOrigin' # verifier rerun at aafe896
- [x] A stored account whose wildcard host later becomes a public suffix can still be listed and is not filled there
  Evidence: ran c3d17db5f529: mise exec go -- go test -count=1 ./internal/vault -run TestStoredPublicSuffixWildcard # verifier rerun at aafe896
- [x] save_account accepts a wildcard only when an --allow-save pattern covers all of it
  Evidence: ran c3d17db5f529: mise exec go -- go test -count=1 ./internal/cli -run TestMCPSaveAccount # verifier rerun at aafe896
- [x] Help and docs/design.md describe the implemented behavior and recommend the narrowest wildcard
  Evidence: ran c3d17db5f529: sh -c 'mise exec go -- go run ./cmd/acred account add --help | grep "narrowest wildcard" && grep -c "narrowest wildcard" docs/design.md && ! grep -q ACRED-29 docs/design.md' # verifier rerun at aafe896

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c3d17db5f529: mise exec -- task ci # verifier rerun at aafe896
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c3d17db5f529: sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-[^-]|t\.Skip|SkipNow" | grep -vF "https://*.github.com"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 2e215aaae642: docs/design.md ACRED-29 note replaced with implemented behavior; account add --help describes it; README makes no claim about origins [Confirmed by the independent verifier at aafe896; landed as c3d17db5f529c10fc63ca12335c468b3e740394b, unchanged apart from a rebase.]
