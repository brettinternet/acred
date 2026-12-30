---
id: ACRED-5
title: Implement Linux Secret Service keychain backend
status: todo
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
updated: 2026-12-30T19:41:08Z
---

Implement the Linux freedesktop.org Secret Service (`org.freedesktop.secrets`) backend in `internal/vault/store_linux.go` with `CGO_ENABLED=0`.

### Design reference
See `docs/design.md` sections **Platforms** and **Implementation**.

### Requirements
- Build-tagged `//go:build linux`, pure Go `CGO_ENABLED=0` using D-Bus (e.g. `github.com/godbus/dbus/v5`).
- Connect to the user's D-Bus session bus and open a Secret Service session with `org.freedesktop.secrets` (using `plain` session transport over the local per-user Unix domain socket, avoiding deprecated 1024-bit DH / AES-128 transport).
- Store each account as a single Secret Service item in the default collection (`/org/freedesktop/secrets/aliases/default`):
  - Attributes: `{"application": "acred", "alias": "<alias>"}`
  - Label: `"acred: <alias>"`
  - Secret content type: `"application/json"`, body: serialized account JSON.
- Implement full `vault.Store` operations:
  - `Get(ctx, alias)`: `SearchItems` by `application=acred, alias=<alias>`, unlock if needed, read secret.
  - `Put(ctx, alias, data)`: `CreateItem` with `replace=true` so whole-account replacement is atomic.
  - `Delete(ctx, alias)`: find item and call `Item.Delete`.
  - `List(ctx)`: `SearchItems` by `application=acred` and read `alias` attributes without fetching secret payloads.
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

- [ ] store_linux.go implements vault.Store over freedesktop.org Secret Service D-Bus with CGO_ENABLED=0
- [ ] Items are stored in the default collection with attributes application=acred and alias=<alias>, using replace=true on Put and reading only attributes on List
- [ ] Missing D-Bus session or Secret Service provider returns acrederr store_unavailable; dismissed/failed unlock returns store_denied; missing alias returns unknown_account
- [ ] Unit tests cover all operations and error paths without requiring a live host keyring, and all four CGO_ENABLED=0 release targets build cleanly
- [ ] Put, Get, List, replace, and Delete work against a real gnome-keyring in a disposable D-Bus session, and docs/design.md records the result

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
