---
id: ACRED-62
title: Use the same words in every client
status: in-progress
type: feature
priority: high
labels: [cli, docs]
parent: ACRED-51
files: [internal/cli/, docs/, README.md]
created: 2026-12-31T18:05:40Z
updated: 2026-12-31T19:26:56Z
---

Call the same thing by the same word in the popup, the terminal UI, and the command line.

### Intent
The extension says "Name" where the command line and `docs/tui.md` say "Alias", and "Remove" where the terminal UI says "Delete". Someone who uses both learns two sets of words. Doing it before the terminal UI's forms are built saves doing it twice. It goes first and alone, because it changes the messages, help, and documents that nearly every other item changes too.

### Decided

| Thing | Word for people | Not |
| --- | --- | --- |
| What an account is called | name | alias |
| Where it signs in | site | origin, URL |
| All the hosts that go with a site, as ACRED-56 matches them | website | domain |
| Taking an account away | remove | delete |
| The current code | TOTP code | one-time code, OTP |
| What makes the codes | TOTP secret | seed |
| A further value | field | named field |

- Words that programs and agents read stay: `alias` and `origins` in JSON, the MCP tools, the page script, and error codes. `docs/design.md` keeps `origin` where it means exactly that.
- The command line's flag becomes `--site`, since it has long taken more than an origin. `--origin` goes, without a warning or an alias for it.
- A setting that says whether a person is asked first has the values `allow`, `confirm`, and `deny`, as `extension.save` has them. `extension.reveal`, `tui.reveal`, `extension.fill`, and an account's setting for agents (ACRED-53) use the same, and not other words such as `ask` or `never`. A client may show them in words of its own, as the popup does.

### Found so far
- The prompt is `Alias [github]: `, and the arguments are `[alias]` and `<alias>`, in `internal/cli/account.go`. Messages about an alias are there, in `site.go`, and in `internal/vault/account.go`, whose errors reach people and agents both.
- `--allow-save` and `--allow-save-alias` of `acred mcp` are about patterns of origins and aliases that agents use. Leave them.
- The popup already uses these words.

### Requirements
- Change prompts, help, messages, tables, README, and `docs/`, and `docs/tui.md` with its pictures, so that ACRED-43 and ACRED-46 are built with them.
- Put the table into `docs/development.md`, in a few lines.

## Acceptance criteria

- [x] The popup, the help and prompts of the command line, and docs/tui.md use the words of the table
  Evidence: ran 6106d12bd819: bash -c 'words="\balias|\borigin|delet|one-time|\botp\b|\bseed|named field|\bdomain"; for c in "" account "account add" "account list" "account rm" fill doctor extension "extension install" "extension uninstall" mcp; do out=$(mise exec -- go run ./cmd/acred $c --help) || exit 1; if grep -v -- --allow-save <<<"$out" | grep -iE "$words"; then exit 1; fi; done; if grep -v buffer docs/tui.md | grep -iE "$words"; then exit 1; fi; if grep -ihE ">[^<]*($words)[^<]*<" extension/popup.html extension/options.html; then exit 1; fi; mise exec -- go test -count=1 ./internal/cli'
- [x] acred account add takes --site, and --origin is gone from the code, help, README, and docs
  Evidence: ran 6106d12bd819: bash -c 'if git grep -n -e --origin -- README.md docs internal cmd extension scripts schema; then exit 1; fi; out=$(mise exec -- go run ./cmd/acred account add --help) && grep -q -e --site <<<"$out" && mise exec -- go test -count=1 -run "TestAccountCommands|TestRefusedCommandLines" ./internal/cli'
- [x] JSON output, MCP tools, and error codes are unchanged
  Evidence: ran 6106d12bd819: bash -c 'set -eo pipefail; old=$(mktemp -d); git archive e212d26 | tar -x -C "$old"; cp internal/cli/extension_save_test.go "$old/internal/cli/"; mise exec -- go build -o "$old/new-bin" ./cmd/acred; mise exec -- go -C "$old" build -o "$old/was-bin" ./cmd/acred; tools() { { printf "%s\n" "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"v\",\"version\":\"1\"}}}" "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}" "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/list\"}"; sleep 3; } | "$1" mcp --allow-save "*" | grep "\"id\":2"; }; new=$(tools "$old/new-bin"); was=$(tools "$old/was-bin"); grep -q save_account <<<"$new"; test "$new" = "$was"; git diff --exit-code e212d26 HEAD -- internal/acrederr; mise exec -- go test -count=1 ./internal/cli; mise exec -- go -C "$old" test -count=1 -run "Extension|MCP" ./internal/cli' # MCP tools/list with --allow-save is byte-identical to base e212d26; internal/acrederr unchanged; HEAD internal/cli tests (exact JSON output, error codes) pass, and HEAD extension_save_test.go with the MCP tests passes on base too, so the codes match.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 6106d12bd819: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 6106d12bd819: bash -c 'test -z "$(git diff --diff-filter=D --name-only e212d26 HEAD)" || exit 1; d=$(git diff e212d26 HEAD -- "*_test.go"); if grep -E "^-[^-]" <<<"$d" | grep -vE -e "--origin|Alias \["; then exit 1; fi; if grep -E "^\+.*Skip" <<<"$d"; then exit 1; fi' # Test diff renames --origin to --site and the Name prompt, and adds one popup refusal case; no test file deleted, no skip added.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 6106d12bd819: Reviewed the diff of README, docs, and help: wording and anchors only; proposed parts (tui.md, extension-accounts.md) stay marked proposed; design.md settles no new contract beyond --site; docs/demo.gif re-recorded with task docs:demo; the word table is in docs/development.md. 6106d12 changes no docs.
