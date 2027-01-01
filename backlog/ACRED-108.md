---
id: ACRED-108
title: Let token rm remove a damaged token
status: done
type: bug
priority: low
blocked_by: [ACRED-105]
created: 2027-01-01T01:26:36Z
updated: 2027-01-01T02:16:24Z
---

`acred token rm <name>` fails on a token file of the file store that is damaged, and its error says to delete the file. `acred account rm` removes a damaged account.

### Found so far
- By the worker of ACRED-105: `removeToken` in `internal/cli/token.go` reads the metadata first, to say that there is no such token. `Delete` of the file store needs no key and takes a damaged file.

## Acceptance criteria

- [x] acred token rm removes a damaged token by its name, and still says when there is none
  Evidence: ran dad715f7006a: mise exec -- go test ./internal/cli -run '^TestFileStoreCommands$' -count=1 # verifier re-run

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran dad715f7006a: mise exec -- task ci # verifier re-run
- [x] No test was deleted, skipped, or weakened
  Evidence: ran dad715f7006a: sh -c 'd=$(git diff main HEAD -- "*_test.go") && ! printf "%s\n" "$d" | grep -E "^-func Test|^\+.*\.Skip(Now|f)?\(" && ! git diff --name-status main HEAD | grep "^D"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed dad715f7006a: independent verifier, PASS @ 34fef1e (same code, rebased over a backlog-only commit): read the docs/design.md diff, README, and token rm --help against observed behavior
