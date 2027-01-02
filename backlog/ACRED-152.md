---
id: ACRED-152
title: Do not send a person to account add for a site it refuses
status: draft
created: 2027-01-02T04:10:21Z
updated: 2027-01-02T04:10:21Z
---

Found by the verifier of ACRED-104 at c7723d2, by running it. For an http site that no command saves (a trailing dot, a quote in the host, user info, a wildcard label, a wildcard port) the popup says to run acred account add --allow-http in a terminal, which refuses the site too. checkSites in internal/cli/person.go.

## Acceptance criteria

- [ ] The popup names account add --allow-http only for a site that it then saves, and otherwise says what is wrong with the site

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
