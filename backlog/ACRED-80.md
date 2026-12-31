---
id: ACRED-80
title: Add runnable examples in examples/
status: todo
type: feature
priority: medium
labels: [docs, mcp, tooling]
blocked_by: [ACRED-62]
files:
  - examples/
  - README.md
  - docs/
  - internal/e2e/
  - Taskfile.dist.yaml
  - .github/
  - internal/cli/
created: 2026-12-31T18:43:30Z
updated: 2026-12-31T18:57:09Z
---

Add `examples/`, with one small directory for each thing acred does, that a person can copy and run to see it work.

### Intent
The README shows fragments: a configuration here, a result there. To see a sign-in, a person has to put them together, start a browser, and find a site that they have a test account for. Nothing can be run as it is. The differences that set acred apart, such as an agent that signs in without being given the password, a refusal on a look-alike site, and values that stay in another manager, are clearest when seen.

### Decided
The owner decided these on 2026-12-31.
- **acred serves the site that the examples sign in to.** One subcommand serves the test application of `internal/e2e` on loopback and prints its fake account. Then an example needs nothing but a released acred and a browser, and the examples sign in to what the end-to-end tests and the README's GIF already use. A server inside each example would be a second copy, with a TOTP check of its own, and a separate program would be one more archive, formula entry, and macOS signature. The name of the subcommand is chosen when it is built.
- It serves the sign-in, code, and sign-up pages and the look-alike origin. The `/trap/` pages stay with the tests.
- **The person types the fake account.** Each example's README lists the values, and the person runs `acred account add`, as in the real first step. No way to save from a script is added, since an agent could use it too. `agent-save` is the exception, because the agent saving with `save_account` is what it shows, and `register` uses `--generate-password`, so nothing secret is typed.
- **In CI the test saves the account with `save_account`** and then runs the rest of the example, because CI has no terminal and the repository has no way to drive one. The typed step is then covered only by the tests of the prompt that exist.
- **`examples/` is in the repository only**, not in the release archives or the Homebrew formula. The README links to it. If `main` and the installed release come to differ enough to mislead, a later item can put the examples into the binary; not now.

### Proposed
The owner has not confirmed the set, and it may be cut down or added to while building.
- Each example is one directory with a short `README.md`, the configuration files as a person would check them in, and at most one script. It says what to run and what to expect, and shows the output.
- **Nothing of the person's is touched.** An example uses the file store, with its directory and key inside the example, a browser profile in its own `.acred/profile`, and fake accounts only. Deleting the directory removes everything.

| Directory           | Shows                                                                                  |
| ------------------- | -------------------------------------------------------------------------------------- |
| `sign-in`           | `acred fill` with a password and then a code, and the refusal on a look-alike site     |
| `agent-devtools`    | `.mcp.json` for Chrome DevTools MCP and acred, and a prompt to give the agent          |
| `agent-playwright`  | the same for Playwright MCP, with `playwright-mcp.json`                                |
| `register`          | a test user with a generated password that nobody sees                                 |
| `agent-save`        | `--allow-save 'http://localhost:*'`, and the refusal of any other site                 |
| `password-manager`  | fields that are commands, with a stand-in script in place of `op`                      |
| `ci`                | the file store with a key from a CI secret, as a workflow                              |

### Found so far
- `App` in `internal/e2e/app.go` is the application: 354 lines on the standard library and `internal/totp`. `internal/e2e/testapp` serves it on `127.0.0.1:8765`, with `8766` for the origin that is not approved, and prints the fake username, password, and TOTP seed. `task extension:dev` runs it.
- `internal/e2e/demo` records the README's GIF against the same application, with a store in memory. It is not something a person runs.
- `account add` needs a terminal even when nothing is prompted for, and the tests replace the prompter instead of driving a terminal.
- The file store is selected with `ACRED_STORE=file`, `ACRED_STORE_PATH`, and `ACRED_STORE_KEY_FILE`. A key file that its group or others can read is refused, and Git does not keep such a mode, so an example makes its key when it is set up.
- The repository's own `.mcp.json` and the README hold the same configurations. With `examples/` there are three copies.
- ACRED-62 renames `--origin` to `--site`, so this comes after it. Later items change what `acred fill` and the MCP tools answer, such as ACRED-53, ACRED-55, and ACRED-68. Each changes the examples that it breaks, which the check in CI finds.
- Prettier checks every YAML and Markdown file, and gitleaks every staged one. The fake seed and password in the test application carry `gitleaks:allow`.

### Requirements
- The subcommand listens on loopback only, opens no store, and reads no configuration. Its account is fake and the same each time, and its help says that it is for the examples. `docs/design.md` lists it under Interface.
- Every example runs on macOS and Linux with acred installed from a release, and a Chrome or Chromium, and nothing else that its README does not name.
- No example reads or writes the person's store, configuration file, or everyday browser, and each says how to remove what it made.
- Examples describe only implemented behavior. An example for something proposed waits for it.
- CI runs each example that needs no agent, so that one that stops working fails the build. The configurations in the README are the ones in `examples/`, checked by a test or included from them.
- The README links to `examples/` from Quickstart and Agents, and loses nothing that a reader needs without them.
- The generated key, store, and profile of an example are ignored by Git.

### Tests
- For each example that needs no agent: save the account with `save_account`, run the rest, and compare with the output its README shows.
- After a run, the person's default store directory and configuration file are as they were.
- A configuration in an example starts `acred mcp` and both tools answer.
- The subcommand serves on loopback only, and does not serve the pages under `/trap/`.

### Out of scope
The extension in an everyday browser, examples for a particular agent harness beyond its MCP configuration, real sites, a hosted demo, and putting the examples into the binary or the release archives.

### Check by hand
When everything else is done, add this as an acceptance criterion and park the item, as `bl instructions workflow` says. It is not one from the start, because an unchecked `Human:` entry keeps an item from being started.

> Human: from a fresh clone on a Mac, with acred from Homebrew, follow sign-in and one agent example as written, in a real agent

## Acceptance criteria

- [ ] examples/ has a directory for each example the owner chose, each with a README that says what to run and shows what to expect
- [ ] Each example runs on macOS and Linux with a released acred and a Chrome or Chromium, and needs nothing that its README does not name
- [ ] No example touches the person's store, configuration file, or everyday browser, and removing its directory removes all it made
- [ ] CI runs every example that needs no agent and fails when one stops working
- [ ] The configurations in the README and in examples/ cannot differ without a failing check
- [ ] The README links to the examples from Quickstart and Agents
- [ ] A subcommand of acred serves the example site on loopback and prints its fake account, without opening a store or reading the configuration, and docs/design.md lists it

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
