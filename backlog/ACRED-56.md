---
id: ACRED-56
title: Use one account across a whole website
status: in-progress
type: feature
priority: high
labels: [security, extension, cli, mcp]
parent: ACRED-51
blocked_by: [ACRED-52, ACRED-53, ACRED-41]
files:
  - internal/origin/
  - internal/vault/
  - internal/fill/
  - internal/cli/
  - internal/confirm/
  - extension/
  - docs/
  - internal/tui/
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T02:32:27Z
---

An account saved on `github.com` is offered to a person on `gist.github.com` too, as in other password managers. Agents stay on the exact sites of the account unless the person lets them go further, for one host or for the whole website.

### Intent
On `gist.github.com` the popup says "No accounts", though `github` signs in there. So a person saves the account a second time. When they later change the password on `github.com`, the copy keeps the old one. With one account for the whole website there is nothing to drift.

### What others do
- 1Password's default is "Fill anywhere on this website", which compares the registrable domain by the public suffix list. The other choice is "Only fill on this exact host". See https://support.1password.com/autofill-behavior/
- Bitwarden's default is "Base domain", the same rule. See https://bitwarden.com/help/uri-match-detection/

- For agents, 1Password's documents describe no narrower match. It fills "a page that matches the websites saved on that item", and relies on a person who approves the agent's request: in each session of Claude (https://support.1password.com/1password-claude-security/), or for up to 30 days with other agents (https://support.1password.com/1password-for-agents/). acred lets agents sign in without asking by default (ACRED-53), so the exact site does the work that the prompt does there.

### Decided
- **A person gets the whole website.** The popup, the shortcut, and the terminal UI match by registrable domain.
- **An agent gets the exact sites** by default, and the `*.` patterns a person has written, as today. The public suffix list does not separate the customers of many services: by the version acred uses, `acme.okta.com`, `acme.zendesk.com`, `acme.atlassian.net`, `acme.slack.com`, and `acme.auth0.com` each share a registrable domain with every other customer. A page that leads an agent to `evil.zendesk.com` would get the password. A person sees where they are; an agent believes what it reads.
- **An agent can ask.** On another host of the website, the person is asked once: `let agents also use the account "github" on https://gist.github.com`. A yes adds that site to the account.
- **It is a choice for each site**, one with three values, as other password managers have it with two:

| Choice | A person | An agent |
| --- | --- | --- |
| Only this host | this host | this host |
| Whole website, the default | the whole website | this host, and asks for another |
| Whole website, agents too | the whole website | the whole website |


### Found so far
- `sameRegistrableDomain` in `internal/origin/origin.go` is the comparison, already used for `*.` patterns. It is false for a public suffix, an IP address, and a name with no dot.
- `AccountSummary.Matches` is what decides everywhere. Leave it as the exact rule, and add the wider one beside it, so that a caller has to ask for it.
- `Filler.pairs` and the check in `Filler.Fill` both use `Matches`. Pass which rule to use in `fill.Options`, set from the grant.
- `Service.List` filters by the page's URL for the popup and for `list_accounts`.
- The popup's row does not show an origin, because the heading has said which site it is (`docs/extension-ui.md`). That no longer holds when the two differ.
- ACRED-41 has moved the extension to TypeScript. The change there is one label.
- If ACRED-43 is done, the terminal UI's TAB column counts the tabs that an account fits. Make it count by the rule for a person.

### The rule for a whole website
An account fits a page if its sites match exactly, or if all of these hold:
- the page is `https` on the default port;
- one of the account's sites is `https` on the default port, has the same registrable domain, and is not set to only this host. For an agent it must be set to the whole website for agents too.

So `http`, other ports, loopback hosts, and IP addresses stay exact.

### Requirements
- Accounts that match exactly come first. The shortcut fills when exactly one matches exactly, or when none does and exactly one fits the website. Otherwise it opens the popup.
- A row whose account was saved for another host says which, such as `github.com`, where a person will see it before clicking.
- A fill on another host of the website does not change the account, and does not let agents fill there.
- The choice is kept in the metadata for each site. At the terminal it is `--match host`, `website`, or `website-agents`: for every site given to `acred account add`, and for one with `acred account edit <name> --site <site> --match <choice>`, where `--site` names a site that the account has. It adds none: at the command line a new site still means entering the secrets again with `acred account add`, as `docs/tui.md` has it under Changes to the contract. ACRED-46 and ACRED-49 put it beside each site in their forms.
- "Whole website, agents too" applies the rule below to agents as well, with nothing more: `https`, the default port, the same registrable domain. To an agent it is the sites `https://github.com` and `https://*.github.com`, and `list_accounts` shows it as these, so that agents have nothing new to learn.
- Choosing it lets more happen, so it takes the approval that the parent item describes: `let agents use the account "github" anywhere on github.com`. Going back takes none. `save_account` cannot choose it.
- It is offered only for a site that the wider rule can apply to, and so not for `http`, another port, a loopback host, an IP address, or a `*.` pattern.
- For an agent on another host of a site that is set to the whole website: if acred can ask, ask, and on a yes add the exact origin and go on. This holds for accounts that are `allow` or `confirm`. For `confirm`, one question covers both. A no is `not_permitted`, and the same host is not asked about again while that MCP server runs. If acred cannot ask, or the site is set to only this host, refuse with `origin_not_allowed` as today, and say that the account is for the same website and how to add the site.
- A `deny` account is not mentioned to an agent, here as anywhere.
- **No second copy.** Saving a new account with the username of an account of the same website says so, and offers that account instead: in the popup's form, and at the prompt of `acred account add`. The person can still save it.
- `docs/design.md` gives both rules and why they differ. It also says what this opens: an agent that debugs the browser can start a person's fill, and so can now fill on any host of the website.

### Tests
- A table for the rule: the apex, a subdomain either way, a deeper one, another domain with the same suffix, `github.io` hosts, `http`, another port, loopback, and an IP address.
- An agent on another host of the website gets nothing without an approval, over MCP and with `acred fill`, with and without an alias. This is the boundary.
- After an approval the account has one more site, its secrets are as they were, and no other host is let in.
- With one exact match and one of the website, the shortcut fills the exact one.
- With "Whole website, agents too" an agent fills on another host of the website without a question, and not on another domain, `http`, or another port. An unknown stored choice counts as only this host.

### Out of scope
Different domains of one company, such as `apple.com` and `icloud.com`. An account can already have both sites, and Apple's public list of them says not to release a credential from it without the person's consent. Also regular expressions and matching by path.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [ ] An account saved on github.com is listed and fills in the popup on gist.github.com, and the other way round, with no change to the account
- [ ] The popup shows which host an account was saved for when it is not the page's
- [ ] By default an agent on another host of the website is refused, or the person is asked and the site is added to the account, and no secret is read before that
- [ ] Two names under a shared domain such as github.io never match each other, and an http page, another port, and an IP address match exactly or not at all
- [ ] Each site can be set to only this host, the whole website, or the whole website for agents too, when it is added and later, and the last takes an approval that names the domain
- [ ] Saving a second account with the same username on the same website offers the first one instead
- [ ] docs/design.md gives the rule for a person and the rule for an agent, and why they differ

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
