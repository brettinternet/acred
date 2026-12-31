---
id: ACRED-56
title: Use one account across a whole website
status: todo
type: feature
priority: medium
labels: [security, extension, cli, mcp]
parent: ACRED-51
blocked_by: [ACRED-52, ACRED-53]
files:
  - internal/origin/
  - internal/vault/
  - internal/fill/
  - internal/cli/
  - internal/confirm/
  - extension/
  - docs/
created: 2026-12-31T18:05:39Z
updated: 2026-12-31T18:05:54Z
---

An account saved on `github.com` is offered to a person on `gist.github.com` too, as in other password managers. Agents stay on the exact sites of the account until the person lets them use another.

### Intent
On `gist.github.com` the popup says "No accounts", though `github` signs in there. So a person saves the account a second time. When they later change the password on `github.com`, the copy keeps the old one. With one account for the whole website there is nothing to drift.

### What others do
- 1Password's default is "Fill anywhere on this website", which compares the registrable domain by the public suffix list. The other choice is "Only fill on this exact host". See https://support.1password.com/autofill-behavior/
- Bitwarden's default is "Base domain", the same rule. See https://bitwarden.com/help/uri-match-detection/

### Decided
- **A person gets the whole website.** The popup, the shortcut, and the terminal UI match by registrable domain.
- **An agent gets the exact sites**, and the `*.` patterns a person has written, as today. The public suffix list does not separate the customers of many services: by the version acred uses, `acme.okta.com`, `acme.zendesk.com`, `acme.atlassian.net`, `acme.slack.com`, and `acme.auth0.com` each share a registrable domain with every other customer. A page that leads an agent to `evil.zendesk.com` would get the password. A person sees where they are; an agent believes what it reads.
- **An agent can ask.** On another host of the website, the person is asked once: `let agents also use the account "github" on https://gist.github.com`. A yes adds that site to the account.
- `Only this host` can be chosen for a site, for hosts that share a domain and not their accounts.

### Found so far
- `sameRegistrableDomain` in `internal/origin/origin.go` is the comparison, already used for `*.` patterns. It is false for a public suffix, an IP address, and a name with no dot.
- `AccountSummary.Matches` is what decides everywhere. Leave it as the exact rule, and add the wider one beside it, so that a caller has to ask for it.
- `Filler.pairs` and the check in `Filler.Fill` both use `Matches`. Pass which rule to use in `fill.Options`, set from the grant.
- `Service.List` filters by the page's URL for the popup and for `list_accounts`.
- The popup's row does not show an origin, because the heading has said which site it is (`docs/extension-ui.md`). That no longer holds when the two differ.
- ACRED-41 moves the extension to TypeScript. The change here is one label; work on top of whichever version is there.

### The rule for a person
An account fits a page if its sites match exactly, or if all of these hold:
- the page is `https` on the default port;
- one of the account's sites is `https` on the default port, has the same registrable domain, and is not `Only this host`.

So `http`, other ports, loopback hosts, and IP addresses stay exact.

### Requirements
- Accounts that match exactly come first. The shortcut fills when exactly one matches exactly, or when none does and exactly one fits the website. Otherwise it opens the popup.
- A row whose account was saved for another host says which, such as `github.com`, where a person will see it before clicking.
- A fill on another host of the website does not change the account, and does not let agents fill there.
- `Only this host` is kept in the metadata for each site. At the terminal it is `acred account add --only-host` and `acred account edit <name> --only-host <site>`. ACRED-46 and ACRED-49 put it beside each site in their forms.
- For an agent on another host of the website: if acred can ask, ask, and on a yes add the exact origin and go on. This holds for accounts that are `allow` or `ask`. For `ask`, one question covers both. A no is `not_permitted`, and the same host is not asked about again while that MCP server runs. If acred cannot ask, refuse with `origin_not_allowed` as today, and say that the account is for the same website and how to add the site.
- A `never` account is not mentioned to an agent, here as anywhere.
- **No second copy.** Saving a new account with the username of an account of the same website says so, and offers that account instead: in the popup's form, and at the prompt of `acred account add`. The person can still save it.
- `docs/design.md` gives both rules and why they differ. It also says what this opens: an agent that debugs the browser can start a person's fill, and so can now fill on any host of the website.

### Tests
- A table for the person's rule: the apex, a subdomain either way, a deeper one, another domain with the same suffix, `github.io` hosts, `http`, another port, loopback, and an IP address.
- An agent on another host of the website gets nothing without an approval, over MCP and with `acred fill`, with and without an alias. This is the boundary.
- After an approval the account has one more site, its secrets are as they were, and no other host is let in.
- With one exact match and one of the website, the shortcut fills the exact one.

### Out of scope
Different domains of one company, such as `apple.com` and `icloud.com`. An account can already have both sites, and Apple's public list of them says not to release a credential from it without the person's consent. Also regular expressions and matching by path.

## Acceptance criteria

- [ ] An account saved on github.com is listed and fills in the popup on gist.github.com, and the other way round, with no change to the account
- [ ] The popup shows which host an account was saved for when it is not the page's
- [ ] An agent on another host of the website is refused, or the person is asked and the site is added to the account, and no secret is read before that
- [ ] Two names under a shared domain such as github.io never match each other, and an http page, another port, and an IP address match exactly or not at all
- [ ] Only this host turns the wider match off for a site
- [ ] Saving a second account with the same username on the same website offers the first one instead
- [ ] docs/design.md gives the rule for a person and the rule for an agent, and why they differ
- [ ] Human: in Chrome on macOS, with an account saved on one host of a website, open the popup on another host and sign in

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
