@AGENTS.local.md

# Agents

## Product

- `docs/design.md` is the design of record. Keep passwords, TOTP seeds, and codes out of arguments,
  logs, and tool responses.
- Distinguish implemented behavior from proposed behavior in docs and help text. Do not add stub
  commands that pretend to succeed.
- acred has no users yet, so backward compatibility is not required. Change commands, flags,
  configuration, MCP tools, messages, and stored formats to what is best now, without migrations,
  aliases, deprecations, or support for what an earlier build wrote or sent. Still refuse what does
  not match with an error that names the fix, and never misread or silently drop a stored account.
  This holds until the user says otherwise.

## Tooling & Fast Feedback

- Install pinned tools, Go modules, and Git hooks with `task init`.
- Use project `task` targets instead of reconstructing commands. Invoke managed tools via
  `mise exec <tool> -- <cmd>` (or `mise exec -- <cmd>`).
- Use the smallest verification loop that covers your change:

| Change                                         | Run                     |
| ---------------------------------------------- | ----------------------- |
| Before every commit (staged files only)        | `task check:staged`     |
| Go formatting, modules, vet, Staticcheck       | `task cli:check`        |
| Shell scripts                                  | `task check:scripts`    |
| YAML or Markdown docs                          | `task check:format`     |
| Go unit tests (focused via `PKG=./internal/…`) | `task test`             |
| Race detector                                  | `task race`             |
| Release packaging (local, credential-free)     | `task release:snapshot` |
| Cross-cutting changes, release, or final gate  | `task ci`               |

- Format with `task fix`. Never run Prettier from a subdirectory (it resolves `.prettierignore`
  relative to cwd).
- Use Go, `urfave/cli/v3`, and `CGO_ENABLED=0`-clean builds where possible.
- Use Conventional Commits (`type(scope): summary`); enforced by the `commit-msg` hook.

## Backlog

- `backlog/` is this repository's native `bl` task queue (`backlog.yaml`). Read and change tasks
  only through `mise exec -- bl` (CLI or MCP), never direct Markdown edits.
- Read `mise exec -- bl instructions` and `mise exec -- bl instructions workflow` before acting on
  backlog tasks.
- Pick and claim work in one step with one stable session for the whole loop:
  `mise exec -- bl next --claim --start --session SESSION --json`. Renew with
  `mise exec -- bl heartbeat --session SESSION`. `backlog.yaml` sets `evidence.mode: require`, so
  record current evidence on every checked criterion and DoD entry (`bl ac ID check N -- COMMAND` or
  `--evidence TEXT`) and check `bl proof ID` before `bl done ID --session SESSION` (or `bl release`
  if stopping incomplete).
- Commit backlog-only changes with `docs(backlog): …` (omitted from the changelog by `cliff.toml`).
- Do not start tasks labelled `human` without explicit instruction.

## Git & Worktrees

- Agent-created branches MUST be Worktrunk worktrees under `.worktrees/`; do not create branches in
  the primary checkout.
- Create one with `mise exec worktrunk -- wt switch --create <branch> --base main --no-cd --format=json`,
  then work from the returned path. Review `.config/wt.toml` before unattended use.
- Blocking `[[pre-start]]` hooks install tools and run `task init` without starting services.
- Remove finished worktrees via Worktrunk (`mise exec worktrunk -- wt remove <branch> --foreground --format=json`).
- Use `gh` for GitHub operations. Do not push or open a pull request without explicit instruction.

## Scope

- Do not edit files outside the current task scope.
