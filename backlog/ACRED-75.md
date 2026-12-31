---
id: ACRED-75
title: Decide whether to stand between agents and the browser
status: todo
type: feature
priority: low
labels: [cdp, security]
blocked_by: [ACRED-62]
files: [docs/]
created: 2026-12-31T18:37:50Z
updated: 2026-12-31T19:06:31Z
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

- [ ] docs/design.md records the decision and the reasons for it, under Trust boundaries
- [ ] If acred is to do it, the items that build it exist

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
