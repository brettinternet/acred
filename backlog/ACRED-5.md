---
id: ACRED-5
title: Implement Linux Secret Service keychain backend
status: done
type: feature
priority: medium
labels: [keychain, security]
milestone: m1
blocked_by: [ACRED-3]
refs: [docs/design.md]
files:
  - internal/vault/store_linux.go
  - internal/vault/store_linux_test.go
  - go.mod
  - go.sum
  - docs/design.md
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T22:07:27Z
---

Implement the Linux freedesktop.org Secret Service (`org.freedesktop.secrets`) backend in `internal/vault/store_linux.go` with `CGO_ENABLED=0`.

### Design reference
See `docs/design.md` sections **Platforms** and **Implementation**.

### Requirements
- Build-tagged `//go:build linux`, pure Go `CGO_ENABLED=0` using D-Bus (e.g. `github.com/godbus/dbus/v5`).
- Connect to the user's D-Bus session bus and open a Secret Service session with `org.freedesktop.secrets` (using `plain` session transport over the local per-user Unix domain socket, avoiding deprecated 1024-bit DH / AES-128 transport).
- Store each account as a single Secret Service item in the default collection (`/org/freedesktop/secrets/aliases/default`):
  - Attributes: `{"application": "acred", "alias": "<alias>", "metadata": "<metadata JSON>"}`. Search only by the first two.
  - Label: `"acred: <alias>"`
  - Secret content type: `"application/json"`, body: the secret JSON.
- Implement full `vault.Store` operations:
  - `Metadata(ctx, alias)`: `SearchItems` by `application=acred, alias=<alias>` and read the attributes.
  - `Get(ctx, alias)`: find the item the same way, unlock if needed, and read its attributes and secret from that one item path.
  - `Put(ctx, alias, metadata, secret)`: `replace=true` replaces only an item with identical attributes, which changed metadata never is. Create the new item first, then delete the other items for the alias. An interruption in between leaves two complete items, so reads take the one with the newest `saved_at`, and the next `Put` or `Delete` removes every older one.
  - `Delete(ctx, alias)`: find every item for the alias and call `Item.Delete` on each.
  - `List(ctx)`: `SearchItems` by `application=acred` and read the attributes without fetching secret payloads, one record per alias.
- Error mapping:
  - Missing `DBUS_SESSION_BUS_ADDRESS`, D-Bus connection failure, or no running `org.freedesktop.secrets` provider (common on headless Linux) → `store_unavailable` with actionable message.
  - Collection locked and unlock prompt dismissed/denied → `store_denied`.
  - Item not found → `unknown_account`.
- Always close the Secret Service session and D-Bus connection cleanly.

### Verification
- Unit tests via an internal Secret Service client interface covering CRUD, duplicate/replace, locked/denied handling, headless `store_unavailable`, and zero secret leakage without requiring a host keyring.
- Run the backend once against a real Secret Service: `gnome-keyring-daemon` with a throwaway keyring under `dbus-run-session`, in a container or CI runner, never the user's own keyring. Nothing else in the backlog exercises the live Linux store. Record the result under **Verified** in `docs/design.md`.
- Verify `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c ./internal/vault`, `task release:snapshot`, and `task ci`.

## Acceptance criteria

- [x] store_linux.go implements vault.Store over freedesktop.org Secret Service D-Bus with CGO_ENABLED=0
  Evidence: ran b742503ce7e9: env GOOS=linux GOARCH=amd64 CGO_ENABLED=0 mise exec -- go test -c -o /dev/null ./internal/vault # independent verifier run
- [x] Items live in the default collection and are found by application and alias; Put replaces changed metadata without leaving a duplicate, an interrupted Put still resolves to the newest item, and List and Metadata read only attributes
  Evidence: ran b742503ce7e9: sh scripts/test-linux-keyring.sh # independent verifier run
- [x] Missing D-Bus session or Secret Service provider returns acrederr store_unavailable; dismissed/failed unlock returns store_denied; missing alias returns unknown_account
  Evidence: ran b742503ce7e9: sh scripts/test-linux-keyring.sh # independent verifier run
- [x] Unit tests cover all operations and error paths without requiring a live host keyring, and all four CGO_ENABLED=0 release targets build cleanly
  Evidence: ran b742503ce7e9: mise exec -- task release:snapshot
- [x] Put, Get, List, replace, and Delete work against a real gnome-keyring in a disposable D-Bus session, and docs/design.md records the result
  Evidence: ran b742503ce7e9: sh scripts/test-linux-keyring.sh # independent verifier run

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran b742503ce7e9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran b742503ce7e9: git diff --exit-code --diff-filter=DMR main...HEAD -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 505b507ba47b: Rebased: README.md and docs/development.md no longer say Linux reports store_unavailable; docs/design.md Linux section and Verified entry match the code; signed app against the live keychain still listed as unverified; no command help change [Confirmed by the independent verifier at ec9df92; landed as b742503ce7e97abf0f6b98b38848c91aea74f9a1, rebased over ACRED-9 with README and go.mod conflicts resolved by the supervisor, plus a retry hint in one error message and one design.md sentence qualified.]
