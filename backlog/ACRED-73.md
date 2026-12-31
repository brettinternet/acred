---
id: ACRED-73
title: Find out how an agent can sign in with a passkey
status: done
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-62]
files: [internal/cdp/, docs/]
created: 2026-12-31T18:37:50Z
updated: 2026-12-31T19:53:20Z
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

- [x] Each question under To check first was tried against a supported Chrome, and what was found is written in the item's notes
  Evidence: ran 3abe2fa53a3d: sh /var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred73-verify.M9Lu7y/ac1.sh
- [x] docs/design.md says how a passkey sign-in would go and what another CDP client can read of the key, or why acred does not offer it
  Evidence: claimed 3abe2fa53a3d: Independent verifier PASS @ 8762e40 (rebased unchanged to 3abe2fa): read the Passkeys section; the two-call sign-in and what another client can read are there, marked proposed; no blocking hole in the origin or RP ID checks
- [x] The design names the classical algorithms that WebAuthn requires
  Evidence: ran 3abe2fa53a3d: sh /var/folders/jp/1mwx72h172955139pth4h8800000gn/T/acred73-verify.M9Lu7y/alg.sh
- [x] If acred is to offer it, the items that build it exist
  Evidence: ran 3abe2fa53a3d: sh -c 'for i in 82 83 84; do mise exec -- bl show ACRED-$i || exit 1; done' # verifier run

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 3abe2fa53a3d: task ci # verifier run
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3abe2fa53a3d: sh -c 'test "$(git diff --name-only "$(git merge-base main HEAD)" HEAD -- . ":(exclude)backlog")" = docs/design.md'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 3abe2fa53a3d: sh -c 'test "$(git diff --name-only "$(git merge-base main HEAD)" HEAD -- . ":(exclude)backlog")" = docs/design.md'

## Notes

Findings (ACRED-73), headless Google Chrome 159.0.8154.113 on macOS 27.2.1, two CDP connections A and B, throwaway profile; extension parts in ungoogled Chromium 159.0.8154.107. Probes were throwaway and are not committed.

1. Can another CDP client read the key? Yes, if it has the authenticator ID. B, attached to the same tab, read A's private key with WebAuthn.getCredentials (exact PKCS8 match). Only the adding session is given the ID: B got no credentialAdded/credentialAsserted event, getCredentials with the ID failed from another tab, and a Tracing capture during addCredential held neither key nor ID. So the protection is an unguessable ID, not a boundary.
2. Tab, session, or browser? The tab's frame tree (not the browser: WebAuthn is not on the browser target). Served the tab, a same-origin iframe, and the tab after a cross-site navigation and back; not a second tab or a popup. One internal authenticator per tab. Removed when the adding session detaches or its connection closes, when another session calls WebAuthn.disable, and when any other session on the tab detaches, even one that never used the domain. Replaces the real ones: from Chromium source (authenticator_common_impl.cc, MakeDiscoveryFactory), not tried with a real authenticator.
3. Take a created credential into the account? Yes technically: credentialAdded and getCredentials return the private key of a credential the page created (-7, -257, -8, -48, -49, -50 all work; packed attestation, test AAGUID). Not chosen: the key passes through the browser.
4. Signature counter: -1 stays 0; other values go up by one per sign-in; two authenticators given 7 both reported 8; 4294967295 wraps to 0. The design reports 0 (no counter), so there is nothing to keep in step.
5. Extension: it can. chrome.debugger added a credential and read its key (needs the debugger permission). chrome.webAuthenticationProxy got the page's request with extensions.remoteDesktopClientOverride.origin, but takes over the whole profile. A MAIN-world scripting.executeScript replaced get() with the permissions acred already has.
Also: with get() replaced in the page, an ES256 assertion signed outside the browser arrived as PublicKeyCredential instances and verified; a get reference taken earlier still reached the browser.

Algorithms: the task said WebAuthn offers only classical ones. That is out of date: ML-DSA is registered for COSE (-48..-50, RFC 9964) and Chrome 159 creates such credentials. WebAuthn L3 still asks sites for -8, -7, -257, all classical.

Open for the owner (in ACRED-82): acred would claim user presence and, where required, verification with nobody there.
