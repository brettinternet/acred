# Development

## Setup

Install [mise](https://mise.jdx.dev/). From the repository root:

```sh
mise trust && mise exec -- task init   # pinned tools, Go modules, Git hooks
task cli:build                         # writes bin/acred
task cli:run -- --help                 # run from source
```

`mise.toml` pins Go, Bun, Staticcheck, `govulncheck`, Task, Lefthook, Betterleaks, git-cliff, Prettier,
ShellCheck, and Worktrunk. `task init` is safe to rerun and starts no services.

On macOS, `task cli:build` assembles and signs `acred.app` and links `bin/acred` into it when
`packaging/macos/embedded.provisionprofile` and a Developer ID
Application identity listed in that profile both exist. `ACRED_CODESIGN_IDENTITY` and
`ACRED_TEAM_ID` override the identity and Team ID. Otherwise `bin/acred` is a plain unsigned binary,
which on macOS reports `store_unavailable` when it opens the store.

## Commands

| Command                         | Purpose                                                                           |
| ------------------------------- | --------------------------------------------------------------------------------- |
| `task`                          | List tasks                                                                        |
| `task check:staged`             | Run pre-commit hooks on staged files (gofmt, Prettier, ShellCheck, Betterleaks)   |
| `task fix:staged`               | Format and re-stage staged Go files                                               |
| `task cli:build`                | Build `bin/acred` with build metadata                                             |
| `task cli:run -- <args>`        | Run `acred` from source                                                           |
| `task cli:check`                | `gofmt`, `go mod tidy -diff`, `go mod verify`, `go vet`, Staticcheck              |
| `task check:scripts`            | ShellCheck on `scripts/*.sh` and `scripts/check-commit-message`                   |
| `task check:format`             | Prettier check on YAML and Markdown                                               |
| `task check`                    | All static checks plus changelog generation check                                 |
| `task fix`                      | Format Go, YAML, and Markdown files                                               |
| `task test`                     | Run Go tests (`task cli:test PKG=./internal/cli -- -count=1 -v` for focused runs) |
| `task race`                     | Run Go tests with `-race`                                                         |
| `task test:browser`             | Run the page script and end-to-end tests in headless Chrome or Chromium           |
| `task smoke`                    | Exercise `bin/acred` in an isolated temp directory                                |
| `task security`                 | Betterleaks over Git history and `govulncheck ./...`                              |
| `task ci`                       | Full gate: security, check, race, smoke                                           |
| `task release:snapshot`         | Build and verify all four local release archives without publishing               |
| `task backlog` / `backlog:next` | List ready, unclaimed backlog tasks (`bl`)                                        |
| `task changelog`                | Regenerate `CHANGELOG.md` from Conventional Commits                               |
| `task setup:upgrade`            | Upgrade pinned tools in `mise.toml`                                               |

## Structure

- `cmd/acred`: process entry point, signal handling, and `-ldflags` build metadata.
- `internal/e2e`: the end-to-end tests and their test application (`testapp` serves it).
- `internal/chrometest`: headless Chrome or Chromium for tests.
- `internal/cli`: `urfave/cli/v3` command tree, flags, human/JSON output, and exit codes (`0` ok,
  `1` runtime error, `2` usage error).

Keep all application packages under `internal/`.

## Tests

Implement first, then add focused tests for critical behavior (origin matching, credential/secret
handling, parsing, state transitions, CLI contracts, and regressions). Prefer public-interface
tests over heavy mocking, isolate tests from real user config/keychain/browser state, and never
weaken or skip a test to pass CI.

The page script (`internal/fill/page.js`) only runs in a browser. Its tests and the end-to-end tests
in `internal/e2e` carry the `browser` build tag, so `task test` and `task ci` leave them out;
`task test:browser` runs them, locally and in `ci.yaml`, and fails when it finds no browser. It uses
Google Chrome, or else Chromium, on `PATH` or in `/Applications`. `CHROME_PATH` names another
Chromium-based browser:

```sh
CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task test:browser
```

On Linux, `ci.yaml` runs them a second time against a Chromium snapshot.

The end-to-end tests run the CLI and `acred mcp` in process with an in-memory store, while Chrome
DevTools MCP and Playwright MCP drive the headless browser with temporary profiles. Both are pinned in
`internal/e2e/testdata/mcp`, which the task installs with Bun. The application they sign in to also
runs on its own, on two loopback ports, and prints its fake account:

```sh
mise exec -- go run ./internal/e2e/testapp
```

## Build metadata

Builds inject `main.buildVersion`, `main.buildCommit`, and `main.buildTime` via `-ldflags -X`
(defaults: `dev`, `unknown`, `unknown`).

## Releases and Homebrew

`task release:snapshot` builds all four `CGO_ENABLED=0` archives into
`dist/release/v0.0.0-snapshot/` without credentials or publication:

- `acred-v<VERSION>-macos-arm64.tar.gz`
- `acred-v<VERSION>-macos-x64.tar.gz`
- `acred-v<VERSION>-linux-arm64.tar.gz`
- `acred-v<VERSION>-linux-x64.tar.gz`
- `checksums.txt`

Each archive contains `bin/acred`. Pushing a `vMAJOR.MINOR.PATCH` tag triggers
`.github/workflows/release.yaml`, which:

1. Builds and verifies all four archives and generates `CHANGELOG.md` and `release-notes.md` with
   `git-cliff`.
2. Smoke-tests each archive on its native runner (`linux-x64`, `linux-arm64`, `macos-x64`,
   `macos-arm64`).
3. Verifies that `ci.yaml` passed on `main` for the exact tagged commit.
4. Publishes an immutable GitHub release (refusing to overwrite an existing tag).
5. Verifies `mise exec github:brettinternet/acred@latest` and `@<VERSION>` on all four platforms.

`workflow_dispatch` on an existing tag runs steps 1–2 without publishing.

### Homebrew tap

The archive layout (`acred-v%{version}-%{platform}.tar.gz` with `platforms: macos-arm64, macos-x64,
linux-arm64, linux-x64` and `checksums.txt`) matches
[brettinternet/homebrew-tap](https://github.com/brettinternet/homebrew-tap). After cutting the
first stable release (`v0.1.0`), add `Formula/acred.rb` and an `acred` entry in
`.github/scripts/update-formulae.rb` in `homebrew-tap` so future releases update automatically.

## Commit messages

Use [Conventional Commits](https://www.conventionalcommits.org/). `scripts/check-commit-message`
enforces `<type>(<optional-scope>): <description>` with no trailing period and a blank line before
any body.

- Types: `feat`, `fix`, `perf`, `refactor`, `docs`, `test`, `build`, `ci`, `chore`, `revert`,
  `style`.
- Mark breaking changes with `!`.
