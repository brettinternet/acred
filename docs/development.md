# Development

## Setup

Install [mise](https://mise.jdx.dev/). From the repository root:

```sh
mise trust && mise exec -- task init   # pinned tools, Go modules, Git hooks
task cli:build                         # writes bin/acred
task cli:run -- --help                 # run from source
```

`mise.toml` pins Go, Bun, Staticcheck, `govulncheck`, Task, Betterleaks, git-cliff, Prettier, and
ShellCheck, and takes the latest Lefthook, Worktrunk, and `bl`. `task init` is safe to rerun and
starts no services.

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
| `task docs:demo`                | Record `docs/demo.gif` (requires ttyd and Chrome or Chromium)                     |
| `task docs:popup`               | Record the popup's pictures in `docs/` and `docs/store/` (requires Chromium)      |
| `task docs:icon`                | Render the app and extension icons (requires Xcode 26+)                           |
| `task test:compiled`            | Run the compiled Linux program with a throwaway keyring (Docker on macOS)         |
| `task extension:build`          | Build the browser extension into `bin/extension`, to load unpacked                |
| `task extension:package`        | Build the extension's [Chrome Web Store](#chrome-web-store) zip, VERSION=0.2.0    |
| `task extension:check`          | Type-check the extension and the page scripts                                     |
| `task extension:dev`            | Build acred and the extension, then serve the sign-in test application            |
| `task smoke`                    | Exercise `bin/acred` in an isolated temp directory                                |
| `task security`                 | Betterleaks over Git history and `govulncheck ./...`                              |
| `task ci`                       | Full gate: security, check, race, smoke                                           |
| `task release:snapshot`         | Build and verify all four local release archives without publishing               |
| `task backlog` / `backlog:next` | List ready, unclaimed backlog tasks (`bl`)                                        |
| `task changelog`                | Regenerate `CHANGELOG.md` from Conventional Commits                               |
| `task setup:upgrade`            | Upgrade pinned tools in `mise.toml`                                               |

## Structure

- `cmd/acred`: process entry point, signal handling, and `-ldflags` build metadata.
- `internal/e2e`: the end-to-end tests and their test application (`testapp` serves it, and
  `acred example-site` the pages the examples use).
- `internal/chrometest`: headless Chrome or Chromium for tests, over each transport. A browser that
  does not open its debugging port is started once more, and none outlives its test program.
- `extension/`: the browser extension, whose interface [extension-ui.md](extension-ui.md) describes, in
  [TypeScript](#extension). Its content script is `internal/fill/page.js`, and it injects `internal/fill/passkey.js`, both copied at build.
- `internal/e2e/demo`: the shell that `docs/demo.tape` records.
- `internal/tui`: the terminal UI (Bubble Tea), over a `Client` interface that `internal/cli` implements.
- `internal/clipboard`: copies to the clipboard of the computer the person sits at, and clears it.
- `internal/cli`: `urfave/cli/v3` command tree, flags, human/JSON output, and exit codes (`0` ok,
  `1` runtime error, `2` usage error).

Keep all application packages under `internal/`.

## Extension

The sources are strict TypeScript. `scripts/build-extension.sh`, which `task extension:build` and the
browser tests run, bundles `worker.ts`, `popup.ts`, `options.ts`, and `content.ts` with `bun build`,
unminified, and copies the pages, style, icons, `internal/fill/page.js`, and `passkey.js` byte for byte.
It writes the release into the manifest, from `VERSION` or else `git describe`, which the extension
[names](design.md#releases-that-do-not-match) where it does not match acred. Nothing is added at run time.

| File          | Holds                                                                |
| ------------- | -------------------------------------------------------------------- |
| `messages.ts` | The messages between the pages and the worker, and those of the host |
| `worker.ts`   | The worker's events, and which request of a page does what           |
| `host.ts`     | The connection to the native host                                    |
| `realms.ts`   | The realms the host calls, for the page and passkey scripts          |
| `person.ts`   | What the person started, and the progress pushed to an open page     |
| `origins.ts`  | Web addresses, origins, and match patterns                           |

`task extension:check`, part of `task check`, installs the pinned `typescript` and `chrome-types` from
`extension/bun.lock` and type-checks the sources, and `page.js` and `passkey.js`, which stay JavaScript, with
`checkJs` and without strict mode. The build needs neither.

### Chrome Web Store

The extension is not published. What a listing needs is ready: the [text, answers, and
screenshots](store/listing.md), the [privacy policy](privacy.md), and the zip, built from the tag of a
release that is out:

```sh
mise exec -- task extension:package VERSION=0.2.0   # dist/extension/acred-extension-v0.2.0.zip
```

- The zip has the 14 files of the extension and no more, or the task fails.
- The version is `MAJOR.MINOR.PATCH`. The store takes only numbers and refuses an upload that is not newer, so there is no zip of a
  prerelease.
- The manifest has no `key`. The store [refuses one](https://groups.google.com/a/chromium.org/g/chromium-extensions/c/x_NBS6_-NKs)
  ("key field is not allowed in manifest") and gives the extension an ID of its own. acred answers only
  the ID that `key` in `extension/manifest.json` gives an unpacked build, so the zip connects to acred
  only once the two IDs are made one. Loaded unpacked as it is, it has an ID made from its path.
- The browser tests load the contents of such a zip, with that `key` and their sites added to the manifest.

A change to what the extension handles, or to its permissions, changes the listing and the privacy policy too.

## Words

Use these in everything a person reads. JSON, the MCP tools, the page script, and error codes keep
`alias` and `origins`, and [design.md](design.md) says origin where it means exactly that.

| Thing                             | Word        | Not                |
| --------------------------------- | ----------- | ------------------ |
| What an account is called         | name        | alias              |
| Where it signs in                 | site        | origin, URL        |
| All the hosts that go with a site | website     | domain             |
| Taking an account away            | remove      | delete             |
| The current code                  | TOTP code   | one-time code, OTP |
| What makes the codes              | TOTP secret | seed               |
| A further value                   | field       | named field        |

A setting that says whether a person is asked first takes `allow`, `confirm`, and `deny`.

## Tests

Implement first, then add focused tests for critical behavior (origin matching, credential/secret
handling, parsing, state transitions, CLI contracts, and regressions). Prefer public-interface
tests over heavy mocking, isolate tests from real user config/keychain/browser state, and never
weaken or skip a test to pass CI.

No test may raise an authentication dialog: the browser tests run `internal/chrometest/testhost`,
whose confirmer the test answers. A passkey request that Chrome would hand to Touch ID goes to a
virtual authenticator. The real dialog is checked by hand, on macOS, with
`task cli:build && go run -tags handcheck ./internal/confirm/handcheck bin/acred`.

The page script (`internal/fill/page.js`) only runs in a browser. Its tests and the end-to-end tests
in `internal/e2e` carry the `browser` build tag, so `task test` and `task ci` leave them out;
`task test:browser` runs them, locally and in `ci.yaml`, and fails when it finds no browser. It uses
Google Chrome, or else Chromium, on `PATH` or in `/Applications`. `CHROME_PATH` names another
Chromium-based browser:

```sh
CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task test:browser
```

On Linux, `ci.yaml` runs them a second time against a Chromium snapshot.

Google Chrome ignores `--load-extension`, so the tests of the extension transport skip in it and run
only in a Chromium: set `CHROME_PATH` to one, as `ci.yaml` does. They build acred and the extension's [zip](#chrome-web-store), give the browser and
its native host a temporary `HOME`, and grant the loopback test sites in the unpacked manifest, because a headless browser cannot make the click that grants a site.
The tests of "Scan" give the popup a stand-in for `BarcodeDetector`, which not every browser has, and one test
scans a real QR code, which skips in a browser without it.

The end-to-end tests run the CLI and `acred mcp` in process with an in-memory store, while Chrome
DevTools MCP and Playwright MCP drive the headless browser with temporary profiles. Both are pinned in
`internal/e2e/testdata/mcp`, which the task installs with Bun. The application they sign in to also
runs on its own, on two loopback ports, and prints its fake account. To try the extension on it by hand:

```sh
mise exec -- task extension:dev
```

Load `bin/extension` unpacked, or reload it after a rebuild, and run `bin/acred extension install` once.
That points your browsers at this build until another acred runs `extension install`. An account you
save goes to your configured store.

### Examples

`task test:browser` also follows every directory of [`examples/`](../examples/README.md) as its README
says, with acred compiled from the checkout: it runs the shell blocks and console commands, opens the
pages, starts the servers of each `.mcp.json` and the workflow of `ci`, and compares their output with
what the README shows. `account add` needs a terminal, so `save_account` stands in for it, or for an
account of commands, the store itself. `task test` checks that the configurations in the README are
those of the examples.

### The compiled program on Linux

`task test:compiled` builds `bin/acred` and runs it as a subprocess against the test application: the
CLI at a pseudo-terminal, then `acred mcp --allow-save` over stdio, each signing in with one `fill`,
code included, in the browser of Chrome DevTools MCP. No `fill` runs at a terminal in it. Its test
carries the `compiled` build tag besides `browser`, and `ci.yaml` runs it on Linux.

The test gives itself a temporary `HOME` and XDG directories and starts `dbus-run-session` with a new
gnome-keyring in them, so it never reaches your keyring, and it fails rather than skips when it
cannot. On Linux it needs `dbus-run-session`, `gnome-keyring-daemon`, and Chrome or Chromium. On
macOS the task needs Docker: `scripts/test-linux-keyring.sh compiled` runs it in a Debian container
with Debian's Chromium and the Go, Bun, and Task versions of `mise.toml`.

A second test runs the compiled program with the [file store](design.md#file-store) and no D-Bus
session bus, in a temporary `HOME` and XDG directories of its own.

## Demo

[`demo.tape`](demo.tape) records the README's GIF with VHS: `task docs:demo`. It types into
`internal/e2e/demo`, a shell that runs the real `account list` and `fill` against the test application
in a headless browser and draws the open page, as text, above the prompt. The account is fake and lives
in memory; the user's store, configuration, and browser are not touched. VHS and FFmpeg come through
mise; ttyd must be on `PATH`.

`task docs:popup` records [the popup's pictures](extension-ui.md): the real extension and host, with
made-up accounts in a file store under a temporary `HOME`, in a headless browser. Set `CHROME_PATH` to
a Chromium, since Google Chrome loads no unpacked extension. Port 5173 must be free.

## Build metadata

Builds inject `main.buildVersion`, `main.buildCommit`, and `main.buildTime` via `-ldflags -X`
(defaults: `dev`, `unknown`, `unknown`).

## Releases and Homebrew

`task release:snapshot` builds all four `CGO_ENABLED=0` archives into
`dist/release/v0.0.0-snapshot/` on macOS or Linux, without credentials or publication:

- `acred-v<VERSION>-macos-arm64.tar.gz`
- `acred-v<VERSION>-macos-x64.tar.gz`
- `acred-v<VERSION>-linux-arm64.tar.gz`
- `acred-v<VERSION>-linux-x64.tar.gz`
- `checksums.txt`

A Linux archive contains `bin/acred` and `bin/NOTICE`. A macOS archive contains:

```
acred.app/Contents/Info.plist
acred.app/Contents/MacOS/acred
acred.app/Contents/Resources/AppIcon.icns
acred.app/Contents/Resources/NOTICE
acred.app/Contents/embedded.provisionprofile
acred.app/Contents/_CodeSignature/CodeResources   signed releases only
acred.app/Contents/CodeResources                  notarization ticket, signed releases only
bin/acred -> ../acred.app/Contents/MacOS/acred
```

Snapshot bundles are unsigned, even on a machine that holds the signing identity, and are for
checking the archives: they have no store and macOS may refuse to launch them.

Pushing a `vMAJOR.MINOR.PATCH` tag triggers `.github/workflows/release.yaml`, which:

1. On a macOS runner, builds all four archives, signs both macOS bundles with the Developer ID
   certificate, hardened runtime, and entitlements, notarizes and staples them, then writes
   `checksums.txt`, `CHANGELOG.md`, and `release-notes.md`.
2. On each native runner (`linux-x64`, `linux-arm64`, `macos-x64`, `macos-arm64`), smoke-tests the
   archive and installs it with mise from a local HTTP server. On macOS it also checks the
   signature, the stapled ticket, and the link.
3. Verifies that `ci.yaml` passed on `main` for the exact tagged commit.
4. Publishes an immutable GitHub release (refusing to overwrite an existing tag).
5. For a stable version, verifies `mise exec github:brettinternet/acred@latest` and `@<VERSION>` on
   all four platforms.

`workflow_dispatch` runs steps 1–2 on an existing tag without publishing. It signs and notarizes too,
so it checks the secrets. Run it from `main` or a `v*` tag, the only refs the secrets are given to;
the workflow comes from that ref and the sources from the tag.

### Signing and notarization secrets

The GitHub environment `release` (branch `main` and tags `v*`) holds:

| Secret                      | Value                                                        |
| --------------------------- | ------------------------------------------------------------ |
| `DEVELOPER_ID_P12_BASE64`   | Developer ID Application certificate and key, `.p12`, base64 |
| `DEVELOPER_ID_P12_PASSWORD` | Password of the `.p12`                                       |
| `NOTARY_KEY_P8_BASE64`      | App Store Connect API key, `.p8`, base64                     |
| `NOTARY_KEY_ID`             | Its key ID                                                   |
| `NOTARY_ISSUER_ID`          | Its issuer ID                                                |

`scripts/release-sign.sh` imports the certificate into a temporary keychain that it deletes on exit,
and fails unless `packaging/macos/embedded.provisionprofile` lists that certificate.
`packaging/macos/DeveloperIDCA.cer` is Apple's public intermediate that issued it.

The certificate expires on 2027-02-01. A renewal needs a new provisioning profile listing the new
certificate, new `DEVELOPER_ID_P12_BASE64` and `DEVELOPER_ID_P12_PASSWORD` secrets, and the new
certificate's intermediate in place of `DeveloperIDCA.cer`, which expires the same day.

### Homebrew tap

The archive layout (`acred-v%{version}-%{platform}.tar.gz` with `platforms: macos-arm64, macos-x64,
linux-arm64, linux-x64` and `checksums.txt`) matches
[brettinternet/homebrew-tap](https://github.com/brettinternet/homebrew-tap), whose workflow points
`Formula/acred.rb` at each new stable release within six hours, or at once when run by hand. On
macOS the formula must install `acred.app` beside `bin` (`prefix.install "acred.app", "bin"`):
installing `bin/acred` alone breaks the link.

## Commit messages

Use [Conventional Commits](https://www.conventionalcommits.org/). `scripts/check-commit-message`
enforces `<type>(<optional-scope>): <description>` with no trailing period and a blank line before
any body.

- Types: `feat`, `fix`, `perf`, `refactor`, `docs`, `test`, `build`, `ci`, `chore`, `revert`,
  `style`.
- Mark breaking changes with `!`.
