---
id: ACRED-80
title: Add runnable examples in examples/
status: draft
type: feature
priority: medium
labels: [docs, mcp, tooling]
files:
  - examples/
  - README.md
  - docs/
  - internal/e2e/
  - Taskfile.dist.yaml
  - .github/
created: 2026-12-31T18:43:30Z
updated: 2026-12-31T18:43:44Z
---

Add `examples/`, with one small directory for each thing acred does, that a person can copy and run to see it work.

### Intent
The README shows fragments: a configuration here, a result there. To see a sign-in, a person has to put them together, start a browser, and find a site that they have a test account for. Nothing can be run as it is. The differences that set acred apart, such as an agent that signs in without being given the password, a refusal on a look-alike site, and values that stay in another manager, are clearest when seen.

### Proposed
Nothing here is decided. The owner confirms or changes it before work starts.
- Each example is one directory with a short `README.md`, the configuration files as a person would check them in, and at most one script. It says what to run and what to expect, and shows the output.
- **Nothing of the person's is touched.** An example uses the file store, with its directory and key inside the example, a browser profile in its own `.acred/profile`, and fake accounts only. Deleting the directory removes everything.
- A first set, to be cut down or added to:

| Directory           | Shows                                                                                  |
| ------------------- | -------------------------------------------------------------------------------------- |
| `sign-in`           | `acred fill` with a password and then a code, and the refusal on a look-alike site     |
| `agent-devtools`    | `.mcp.json` for Chrome DevTools MCP and acred, and a prompt to give the agent          |
| `agent-playwright`  | the same for Playwright MCP, with `playwright-mcp.json`                                |
| `register`          | a test user with a generated password that nobody sees                                 |
| `agent-save`        | `--allow-save 'http://localhost:*'`, and the refusal of any other site                 |
| `password-manager`  | fields that are commands, with a stand-in script in place of `op`                      |
| `ci`                | the file store with a key from a CI secret, as a workflow                              |

### To decide first
- **What the examples sign in to.** `internal/e2e/testapp` is the application, with a password page, a code page, a sign-up form, and a second origin that is not approved. It needs a checkout and Go, which someone who installed with Homebrew does not have. Choose between a command in acred that serves it, a small program built and released beside acred, and a server inside each example in a language that people have. Its username, password, and TOTP seed are fake and printed.
- **How an example saves its account.** `account add` needs a terminal even when nothing is prompted for, so a script cannot save one. Either the person types the fake values as the example's README lists them, which is also the real first step, or the example saves through `save_account`.
- Whether `examples/` is in the release archives and the Homebrew formula, or only in the repository.

### Found so far
- `task extension:dev` already builds acred and serves the test application on `127.0.0.1:8765`, with `8766` for the origin that is not approved.
- `internal/e2e/demo` records the README's GIF against the same application, with a store in memory. It is not something a person runs.
- The file store is selected with `ACRED_STORE=file`, `ACRED_STORE_PATH`, and `ACRED_STORE_KEY_FILE`. A key file that its group or others can read is refused, and Git does not keep such a mode, so an example makes its key when it is set up.
- The repository's own `.mcp.json` and the README hold the same configurations. With `examples/` there are three copies.
- Prettier checks every YAML and Markdown file, and gitleaks every staged one. The fake seed and password in the test application carry `gitleaks:allow`.

### Requirements
- Every example runs on macOS and Linux with acred installed from a release, and a Chrome or Chromium, and nothing else that its README does not name.
- No example reads or writes the person's store, configuration file, or everyday browser, and each says how to remove what it made.
- Examples describe only implemented behavior. An example for something proposed waits for it.
- CI runs each example that needs no agent, so that one that stops working fails the build. The configurations in the README are the ones in `examples/`, checked by a test or included from them.
- The README links to `examples/` from Quickstart and Agents, and loses nothing that a reader needs without them.
- The generated key, store, and profile of an example are ignored by Git.

### Tests
- For each example that needs no agent: set up, run, and compare with the output its README shows.
- After a run, the person's default store directory and configuration file are as they were.
- A configuration in an example starts `acred mcp` and both tools answer.

### Out of scope
The extension in an everyday browser, examples for a particular agent harness beyond its MCP configuration, real sites, and a hosted demo.

## Acceptance criteria

- [ ] examples/ has a directory for each example the owner chose, each with a README that says what to run and shows what to expect
- [ ] Each example runs on macOS and Linux with a released acred and a Chrome or Chromium, and needs nothing that its README does not name
- [ ] No example touches the person's store, configuration file, or everyday browser, and removing its directory removes all it made
- [ ] CI runs every example that needs no agent and fails when one stops working
- [ ] The configurations in the README and in examples/ cannot differ without a failing check
- [ ] The README links to the examples from Quickstart and Agents
- [ ] Human: from a fresh clone on a Mac, with acred from Homebrew, follow sign-in and one agent example as written, in a real agent

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
