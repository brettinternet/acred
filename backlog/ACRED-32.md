---
id: ACRED-32
title: Add an encrypted file store for machines without a keyring and make the store selectable
status: in-progress
type: feature
priority: medium
labels: [keychain, security, config]
milestone: m3
blocked_by: [ACRED-30, ACRED-31]
refs: [docs/design.md]
files:
  - internal/vault/
  - internal/cli/
  - scripts/
  - docs/design.md
  - docs/development.md
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T03:33:20Z
---

Add an encrypted file store, selected explicitly, for machines that have no keychain or keyring: CI runners, containers, and servers reached only over SSH.

### Intent
On Linux acred needs a running Secret Service, which headless machines usually lack, so an agent there cannot use acred at all. A store that needs only a directory and a key closes that gap. It is also the second store that is not tied to an operating system, so it is the occasion to make store selection and the store contract explicit: a store has a name, is chosen by the user, declares what it protects against, and passes one shared test suite.

### Design reference
See `docs/design.md` sections **Planned: stores, transports, and clients** and **Planned: file store**, and **Accounts and secrets**, **Platforms**, and **Cryptography**.

### Requirements
- Stores are named: `keychain`, `secret-service`, and `file`. Select one with `--store`, `ACRED_STORE`, or `store.type` in the configuration file; the default stays the operating system's store. A store that is not available on the platform is a usage error.
- The file store is never chosen for the user. With no keyring, acred still fails with `store_unavailable`, and `acred doctor` names the file store as a fix.
- `store.path` (`ACRED_STORE_PATH`) is the directory, by default `$XDG_DATA_HOME/acred/vault`. acred creates it with mode 0700 and writes files with mode 0600.
- `store.key-file` (`ACRED_STORE_KEY_FILE`) is required and has no default. The file holds 32 random bytes in base64, with an optional trailing newline. A key file readable by group or others is refused. There is no passphrase mode and so no key derivation.
- One file per account. The metadata is stored in the clear so that listing needs no key. The secret is sealed with AES-256-GCM under the key, with a random nonce, and with the format version, the alias, and the exact metadata bytes as associated data. A file whose metadata, secret, or alias was changed, or a wrong key, fails the read with a stable code and never fills.
- A save writes a temporary file in the same directory and renames it, so a replacement is atomic. `Lock` is the existing file lock.
- The store is pure Go with `CGO_ENABLED=0` and builds on every platform.
- Extract the store tests that hold for any store into one suite, and run it against `MemoryStore`, the file store, and, in `scripts/test-linux-keyring.sh`, Secret Service.
- `acred doctor` reports the store's name, that its protection is that of the key file, and fails on a missing key, a key of the wrong length, or a key file with wider permissions.

### Out of scope
Key rotation, a passphrase, hardware-bound keys, and out-of-process store plugins.

### Verification
- The shared suite, and tests of tampering with each part of a file, a wrong key, key file permissions, and an interrupted save.
- In a Linux container with no D-Bus session bus, the compiled program adds an account through a pseudo-terminal, lists it, and signs in to the test application with it.
- `task ci`.

## Acceptance criteria

- [x] A store is selected by --store, ACRED_STORE, or store.type, the file store is never chosen for the user, and doctor names it as the fix when no keyring answers
  Evidence: ran b1f179a90114: mise exec -- sh -c 'go test -count=1 -run "TestStoreSelection|TestFileStoreCommands|TestDoctor" ./internal/cli && task test:compiled'
- [x] With the file store the compiled program adds, lists, fills, replaces, and removes an account in a Linux container with no D-Bus session bus
  Evidence: ran b1f179a90114: mise exec -- task test:compiled
- [x] Secrets are sealed with AES-256-GCM with the alias and metadata as associated data, listing needs no key, and a changed file or a wrong key fails the read and never fills
  Evidence: ran b1f179a90114: mise exec -- go test -count=1 -run 'TestFileStore|TestRevealRefusesChangedOrigins|TestDoctorUnreadableAccount' ./internal/vault ./internal/cli
- [x] A replacement is atomic, files are private to the user, and a key file readable by others is refused
  Evidence: ran b1f179a90114: mise exec -- go test -count=1 -run 'TestFileStorePrivate|TestFileStoreKeyFile|TestFileStoreDirectory|TestFileStoreInterruptedSave|TestFileStore$' ./internal/vault
- [x] One store suite passes against the memory store, the file store, and Secret Service
  Evidence: ran b1f179a90114: sh scripts/test-linux-keyring.sh

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran b1f179a90114: sh -c 'd=$(mktemp -d "${TMPDIR:-/tmp}/acred-32-ci.XXXXXX") && git clone -q --single-branch --branch acred-32-file-store . "$d/repo" && cd "$d/repo" && git rev-parse --short HEAD && MISE_TRUSTED_CONFIG_PATHS="$d/repo" mise exec -- task ci' # task ci run in a single-branch clone of b1f179a in the OS temp dir: the shared repository's betterleaks git scan fails on another branch (18299d2, ACRED-34), which is not in this branch's history.
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed b1f179a90114: git diff 6ea1eef..b1f179a: no test removed or skipped. exerciseStore moved to internal/vault/store_test.go and extended; TestConfigRefused's unknown-key case 'store: {}' became 'extension: {}' because store is now a key; TestDoctorUnreadableAccount's expected fix follows the new wording.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed b1f179a90114: README, docs/design.md, docs/development.md, schema and help describe the implemented behavior; design.md updated at b1f179a for key refusal, damaged-file repair, and when doctor names the file store.
