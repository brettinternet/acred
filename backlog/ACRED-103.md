---
id: ACRED-103
title: Do not name an account that was just denied to agents
status: in-progress
type: bug
priority: low
labels: [security]
blocked_by: [ACRED-83]
created: 2027-01-01T00:50:10Z
updated: 2027-01-01T03:34:13Z
---

An agent can be told the name of an account that the person denied to agents while the question was open.

### Found so far
- By reading, in the second verification of ACRED-69 at e0605e7, and not tried: an agent fills without a name, a `confirm` account matches, the person sets it to `deny` while the question is open and then approves. The fill fails with "the account changed while you were asked", and `details.alias` names the account, which an agent is otherwise not told about. See the deferred `ofAccount` in `internal/fill/fill.go`.

### Requirements
- Try it first. If it holds, such a failure does not name the account over MCP or the CLI, unless the caller named it. Check the sign-in with a passkey too, which names the account the same way.

## Acceptance criteria

- [x] A fill without a name, of an account set to deny during the question, fails without the name of the account in its message or details
  Evidence: ran 8078174f5073: sh -c 'mise exec -- go test -count=1 -v -run "TestAccountDeniedDuringTheQuestionIsNotNamed|TestPasskeyOfADeniedAccountIsNotNamed" ./internal/cli ./internal/fill'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 8078174f5073: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 8078174f5073: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only "$base" HEAD)" && ! git diff "$base" HEAD -- "*_test.go" | grep -E "^-([^-]|$)|^\+.*\.(Skip|Skipf|SkipNow)\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 8078174f5073: docs/design.md (failure codes paragraph) now says an agent's unnamed fill does not name an account set to deny, removed, or renamed since it was chosen; that is what fill.go does. README, command help, and tool descriptions say nothing about details.alias (rg checked), so they are unchanged.
