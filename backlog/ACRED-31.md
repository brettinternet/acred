---
id: ACRED-31
title: Add a YAML user configuration file with a published schema
status: done
type: feature
priority: medium
labels: [config, cli, security]
milestone: m3
blocked_by: [ACRED-14, ACRED-30]
refs: [docs/design.md]
files:
  - internal/cli/
  - internal/cdp/
  - go.mod
  - README.md
  - docs/design.md
  - schema/
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T02:59:24Z
---

Add one optional user configuration file, in YAML, for preferences: which store, which browser, and what each client may do. Publish its definition in the repository as a JSON Schema.

### Intent
Every choice acred offers today is a flag or a variable, which suits a checked-in MCP configuration but not a personal preference such as "my browser is the one with the extension" or "this machine uses the file store". Those need a place that persists, that an agent confined to a browser cannot reach, and that reads the same on every platform. Accounts stay out of it: an account's origins and secret remain one item in the store.

A user writing the file should not have to read the design to learn its keys. A schema in the public repository gives editors completion and validation, and gives everyone one place that lists each key, its values, and its default.

### Design reference
See `docs/design.md` section **Planned: configuration**, and **Browser binding** for the precedence it extends.

### Requirements
- The file is `$XDG_CONFIG_HOME/acred/config.yaml`, by default `~/.config/acred/config.yaml` on macOS and Linux. `ACRED_CONFIG` names another file. A missing file is not an error.
- Decoding is strict. An unknown key, a key given twice, a value of the wrong type or outside its set, or a file that cannot be read is a usage error (status 2) naming the file and the key, in every command, and in `acred mcp` at startup. A value of the wrong type is never converted, so `save: yes` is refused. A setting that fails to parse must never fall back to its default.
- One precedence for every setting: flag, then variable, then file, then default.
- This task adds the `browser` mapping with `user-data-dir` and `cdp-endpoint`, at most one of them, with the conflict rules of ACRED-14 unchanged: two flags, two variables, or two keys is a usage error, and a higher level replaces the lower one whole. A relative `user-data-dir` in the file resolves against the working directory, as the flag does.
- `schema/config.schema.json` is a JSON Schema of the file: every key with a description, its type, its allowed values, and its default, and no key that acred does not read. It is reachable at `https://raw.githubusercontent.com/brettinternet/acred/main/schema/config.schema.json` once the repository is public, and the README shows the `# yaml-language-server: $schema=…` line that points an editor at it.
- A test fails when the schema and the settings acred reads differ in a key, a type, a set of values, or a default, so that later tasks cannot add a key without it. `github.com/google/jsonschema-go` is already a dependency.
- There is no per-workspace file. A repository selects a browser through the MCP server's arguments or the environment, so a checkout cannot change a user's store or grants.
- `acred doctor` reports the file it read and, for each setting, the value in effect and where it came from.
- Later tasks add their keys, to the file and the schema together: `store` (ACRED-32), `browser.extension` (ACRED-34), and `extension` (ACRED-36).

### Out of scope
A command that edits the file, any account data in it, and submitting the schema to a public catalog.

### Verification
- Unit tests for precedence across all four levels, both conflicts at each level, strict decoding including a duplicate key and a boolean where a word is expected, and `ACRED_CONFIG`.
- The schema test above, and a sample file with every key validated against the schema.
- `task ci`.

## Acceptance criteria

- [x] acred reads config.yaml from the XDG configuration directory or ACRED_CONFIG, and a missing file is not an error
  Evidence: ran 90f9a39ef8a0: env ACRED_CONFIG=/var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred31-verify/absent.yaml mise exec -- go test -count=1 ./internal/cli -run '^TestConfigLocation$'
- [x] The browser binding resolves flag, then variable, then file, then default, and two options at one level is a usage error
  Evidence: ran 90f9a39ef8a0: env ACRED_CONFIG=/var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred31-verify/absent.yaml mise exec -- go test -count=1 ./internal/cli -run '^TestBindingPrecedence$'
- [x] An unknown or repeated key, a value of the wrong type or outside its set, or an unreadable file is a usage error naming the file and key in every command, and never falls back to a default
  Evidence: ran 90f9a39ef8a0: env ACRED_CONFIG=/var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred31-verify/absent.yaml mise exec -- go test -count=1 ./internal/cli -run '^(TestConfigRefused|TestConfigUnreadable|TestConfigBrokenStillHelps|TestDoctorConfig)$'
- [x] acred doctor reports the file it read and the source of each setting in effect
  Evidence: ran 90f9a39ef8a0: env ACRED_CONFIG=/var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred31-verify/absent.yaml mise exec -- go test -count=1 ./internal/cli -run '^(TestDoctorConfig|TestDoctorReport)$'
- [x] schema/config.schema.json describes every key acred reads with its type, values, and default, and a test fails when the schema and the settings differ
  Evidence: ran 90f9a39ef8a0: env ACRED_CONFIG=/var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred31-verify/absent.yaml mise exec -- go test -count=1 ./internal/cli -run '^(TestConfigSchema|TestConfigSamples)$'
- [x] The README shows the schema line for editors and its public URL
  Evidence: ran 90f9a39ef8a0: grep -qF 'yaml-language-server: $schema=https://raw.githubusercontent.com/brettinternet/acred/main/schema/config.schema.json' README.md

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 90f9a39ef8a0: env ACRED_CONFIG=/var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred31-verify/absent.yaml mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 8595c206ad05: git diff 9d74254..d6293c8: no test removed or skipped. doctor_test.go helper now expects three checks (config first, ok) instead of two and returns the same store and browser checks; TestBindingPrecedence gained file cases. [Confirmed by the independent verifier at 90f9a39; landed as 90f9a39ef8a019d4bc5b2009b0dae31b6dd26672, the verified commit itself.]
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 8595c206ad05: README, docs/design.md (new Configuration section; Planned: configuration keeps only the ACRED-32/34/36 keys; Doctor) and the doctor usage line describe only what config.go reads. [Confirmed by the independent verifier at 90f9a39; landed as 90f9a39ef8a019d4bc5b2009b0dae31b6dd26672, the verified commit itself.]
