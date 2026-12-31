---
id: ACRED-75
title: Decide whether to stand between agents and the browser
status: done
type: feature
priority: low
labels: [cdp, security]
blocked_by: [ACRED-62]
files: [docs/]
created: 2026-12-31T18:37:50Z
updated: 2026-12-31T20:28:34Z
---

Decide whether acred should stand between an agent and the browser, so that the agent cannot read what acred fills.

### Intent
An agent never gets a secret from acred, but it can take one from the browser. `docs/design.md`, under Trust boundaries, says what remains: the request that signs in can be read through network inspection, values stay in the page when submit is off, and an agent with the debugging port can read a field as it is filled. So every limit in acred guards against mistakes and a misled agent, and none contains an agent that means to get the password. Dedicated test accounts are the answer today.

The only way to contain such an agent is to control its connection to the browser. That is a different product from the one the design describes, which "does not launch, wrap, or depend on any particular browser tool".

### To weigh
- **A filtering endpoint.** The browser tool connects to acred, which passes CDP on and holds back what it filled. CDP is large: a page's script, a snapshot, a screenshot, and the network domain all reach the value while it is in the page. Stopping the agent's commands during a fill and hiding the body of the request that carries the secret may be all that can be made sound.
- **The real port stays open.** An agent with a shell connects to it directly. To close it, acred would have to start the browser and keep its debugging pipe, which ends the rule that acred starts no browser.
- **What it buys.** Real accounts could be given to agents. Today's advice against that would no longer be needed.
- **What it costs.** One more process in every agent's path, which breaks when CDP or a browser tool changes.

### Out of scope
Building it. This item ends with a decision in `docs/design.md`.

### The decision
The decision is the owner's. Write what was weighed, what was tried, and a recommendation into the item's notes. Then add `Human: decide whether acred stands between agents and the browser, from the notes of this item` as an acceptance criterion and park the item, as `bl instructions workflow` says. Whoever takes it up after the answer writes the decision into `docs/design.md`.

## Acceptance criteria

- [x] docs/design.md records the decision and the reasons for it, under Trust boundaries
  Evidence: ran 4a5caa6ef3ad: sh -c 's=$(sed -n "/^## Trust boundaries/,/^## Clients/p" docs/design.md); for p in "^### Between the agent and the browser" "acred does not stand between an agent and the browser" "A shell is enough to get a password" "a listener added to the page beforehand" "A filter cannot refuse script" "A debugging pipe would close the port" "Containment would take"; do printf "%s\n" "$s" | grep -q "$p" || { echo "missing: $p"; exit 1; }; done'
- [x] If acred is to do it, the items that build it exist
  Evidence: claimed 4a5caa6ef3ad: Does not apply: the owner chose No, so there is nothing to build. Independent verifier PASS @ c23ef90, rebased unchanged
- [x] Human: decide whether acred stands between agents and the browser, from the notes of this item
  Evidence: claimed 2a6055663ce4: Owner's decision, 2026-12-31, asked in the supervising session: No, acred does not stand between agents and the browser (option A). docs/design.md says so and keeps the advice to use dedicated test accounts.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 4a5caa6ef3ad: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 4a5caa6ef3ad: sh -c 'f=$(git diff --name-only "$(git merge-base main HEAD)" HEAD) && test -n "$f" && ! printf "%s\n" "$f" | grep -v "\.md$"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 4a5caa6ef3ad: sh -c 'mise exec -- task check:format && ! git diff --name-only "$(git merge-base main HEAD)" HEAD | grep -v "\.md$"' # Documents only; no command help changed. Verifier read the diff against the item notes.

## Notes

## Findings (ACRED-75)

Tried on headless Google Chrome 159.0.8154.113, macOS 27.2.1, with acred built at 044431b (plain build, file store, made-up accounts), Chrome DevTools MCP 1.17.0 and Playwright MCP 0.0.88. Probes were throwaway, in the OS temp directory, and are not committed.

1. **A shell is enough; no filter on the agent's browser matters to it.** The agent starts a headless Chrome of its own, answers `https://bank.example` itself with a made-up form (`Fetch.fulfillRequest`: no server, DNS, or certificate), and runs `acred fill bank --cdp-endpoint … --no-submit`. acred read the origin as `https://bank.example`, filled, and the agent read the password from the field. The origin check trusts whatever browser acred is pointed at, and the agent chooses it. `docs/design.md` says an agent with "a shell and a debugger" is not contained; the debugger comes free with the shell.
2. **Hiding the fill and the request body is not sound.** One listener that the agent added before the fill saved the password to `localStorage`, and it was read after the fill returned. Holding the agent's commands during the fill and hiding the POST body would not have touched it. Unfiltered, `Network.requestWillBeSent` also showed the whole body.
3. **A filter cannot refuse script.** Through a relay, both browser tools sent `Runtime.evaluate`, `Runtime.callFunctionOn`, and `Page.addScriptToEvaluateOnNewDocument` for ordinary navigate, snapshot, type, and click. An agent's `evaluate_script` arrives by the same methods, so a proxy cannot tell them apart.
4. **A Playwright MCP agent with no shell has one.** `browser_run_code_unsafe` reached the tool's Node process from the `page` object and ran `id -un` as the user. It was listed by default. Chrome DevTools MCP was not tried for the same.
5. **A pipe does close the port.** With `--remote-debugging-pipe` Chrome answered on the pipe, wrote no `DevToolsActivePort`, and listened on no TCP socket. That does not help with 1 to 3.

## Weighed

What containment would take, all of it at once: acred starts the browser and holds its pipe; it fills into no browser it did not start (no `--cdp-endpoint`, `--user-data-dir`, or `--extension` for a contained account); that rule lives where the agent cannot write it (not the config file); the browser binary is verified, so a fake one cannot be named; no interception, host mapping, proxy, or certificate flag is let through; and the agent gets no script in the page, which by 3 means acred offers its own snapshot and click commands, so it is a browser tool and not a filter. It would hold on the macOS keychain alone: with Secret Service or the file store any process of the user reads the store.

| Option | Contains | Cost |
| --- | --- | --- |
| A. Do not stand between (recommended) | Nothing new. Guards mistakes and a misled agent, as now | None |
| B. Filtering endpoint beside the real port | Nothing (1, 2, 3) | A process in every agent's path |
| C. B plus acred owns the browser | Still nothing while tools need script (3) and other bindings work (1) | B, and ends "acred starts no browser" |
| D. acred becomes the only browser tool, keychain only | Possibly, with all of the above | A different product |

## Recommendation

**A: acred does not stand between agents and the browser.** Whoever can script a page can read what is typed into it, and the tools agents use are script. A filter would cost a process that breaks with CDP and still could not let anyone give an agent a real account. Keep "use dedicated, least-privileged test accounts". The way to keep a credential from an agent is one that never enters the browser, such as the passkeys of ACRED-73 (an agent can still use a session, but never holds the key).

For `docs/design.md`, under Trust boundaries, if A is chosen:

> acred does not stand between an agent and the browser. Whoever can script a page can read what is filled into it, and browser tools work by script, so a filtering CDP endpoint could not tell an agent's from its tool's. An agent with a shell needs no access to your browser: it can start one of its own, serve a page it says is the account's site, and have acred fill it there. A browser tool that runs code, such as Playwright MCP's `browser_run_code_unsafe`, is a shell. Give agents only accounts you would give them outright.

With it, the trust boundary "The origin check guards against phishing, redirects, and mistakes; it does not contain an agent that has a shell and a debugger" should read "an agent that has a shell". No items to build, so the second criterion holds as is.

## Bears on other items (not edited)

- ACRED-70 says its aim is that an agent uses saved accounts "only on their sites". By 1 that does not hold against an agent with a shell: a command account can be filled into a made-up page and read. Only "no items but the saved ones" holds.
- ACRED-53 `confirm`: the question names the account and the page, and by 1 the page can be made up, so the person cannot tell from the question.
- ACRED-71 already says an agent with a shell gets around it.
