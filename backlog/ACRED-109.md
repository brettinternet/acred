---
id: ACRED-109
title: Say in the help of account edit who gets around --agents
status: in-progress
type: docs
priority: low
labels: [security]
blocked_by: [ACRED-71]
created: 2027-01-01T01:33:05Z
updated: 2027-01-01T03:24:21Z
---

The help of `acred account edit` says of `--agents` that none of it stops an agent with a shell. It leaves out an agent that debugs a browser with the acred extension, which can work the popup as a person, as `docs/design.md` says and as the verification of ACRED-71 reproduced for `acred mcp --account`.

### Requirements
- One sentence, in the words of `docs/design.md`. Look at the help of `account add --agents` and the README for the same.

## Acceptance criteria

- [x] The help of every command that takes --agents names both kinds of agent that get around it
  Evidence: ran 2a6d349b4b32: bash -c 'set -o pipefail; test "$(rg -c "agentsFlag\(\)," internal/cli/account.go)" = 2 || exit 1; for c in add edit; do mise exec -- go run ./cmd/acred account $c --help | tr "\n" " " | tr -s " " | grep -q "An agent with a shell, or one that debugs the browser, can get around" || exit 1; echo "ok account $c"; done'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 2a6d349b4b32: mise exec -- bl heartbeat --session sup-01a2cd58-acred-109 -- mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 2a6d349b4b32: bash -c 'b="$(git merge-base main HEAD)"; test -z "$(git diff --name-only "$b" HEAD -- "*_test.go")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 2a6d349b4b32: bash -c 'set -o pipefail; for f in README.md docs/design.md internal/cli/account.go; do tr "\n" " " < $f | tr -s " " | grep -qE "debugs (a|the) browser" || exit 1; done; ! grep -n "None of this stops an agent with a shell" internal/cli/account.go'
