---
id: ACRED-73
title: Find out how an agent can sign in with a passkey
status: todo
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-62]
files: [internal/cdp/, docs/]
created: 2026-12-31T18:37:50Z
updated: 2026-12-31T19:06:31Z
---

Find out whether acred can sign an agent in with a passkey, and write down how, or why not.

### Intent
More sites offer passkeys, and some accounts have nothing else. An agent cannot use one: the passkey is in a device or a password manager that asks a person. `docs/design.md` lists passkeys as deferred. If acred can answer a site's request for a passkey as it fills a password, on the account's sites only and without the agent holding the key, unattended sign-in keeps working as sites drop passwords.

### To check first
From memory, and not tried. Try each against the Chrome that acred supports and write down what was found.
- CDP has a `WebAuthn` domain: `enable`, `addVirtualAuthenticator`, `addCredential` with a private key, `getCredentials`, `removeVirtualAuthenticator`, and events when a credential is added or used.
- **Can another CDP client read the key?** The agent's browser tool is connected to the same browser. If `getCredentials` from its session returns the private key of a credential that acred added, the key is exposed for as long as the authenticator is there. That is worse than a password, which leaves the page.
- Whether a virtual authenticator belongs to a tab, a session, or the browser, and whether it replaces the real ones while it is there.
- Whether a credential that the site creates at registration can be taken into the account, with its private key.
- How the signature counter is kept in step, when two agents sign in at once.
- The extension has no debugger. Find out whether it can do any of this, or say that it cannot.

### Constraints
- The site chooses the algorithm, and WebAuthn offers only classical ones, such as ES256. The owner's rule is that classical-only cryptography is named and not used silently, so the design must say so.
- The origin is checked by acred against the account, as for every fill, and not left to the browser's check of the relying party alone.
- No operation returns the key.

### Out of scope
Building it. This item ends with a design and the items that follow from it.

## Acceptance criteria

- [ ] Each question under To check first was tried against a supported Chrome, and what was found is written in the item's notes
- [ ] docs/design.md says how a passkey sign-in would go and what another CDP client can read of the key, or why acred does not offer it
- [ ] The design names the classical algorithms that WebAuthn requires
- [ ] If acred is to offer it, the items that build it exist

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
