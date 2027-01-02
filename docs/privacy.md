# Privacy policy of the acred extension

The acred extension fills sign-in forms in your browser with accounts that [acred](../README.md), a
program on your computer, keeps. This policy is about the extension and what it exchanges with that
program.

**Nothing is sent to the developer.** There is no acred server or user account, and no analytics,
advertising, or error reporting. The extension makes no request over the network and talks to
two things: the page you sign in to, and acred on your computer, through the browser's native messaging.

## What it handles, and why

| Data                                                                                                                                                            | When                                                                                                                                                                              | Where it goes                                                             |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| The address of the tab, without its query and fragment                                                                                                          | You open acred there, to find the accounts for the site and offer the page for a new one                                                                                          | acred                                                                     |
| The addresses of the open tabs on sites you allowed                                                                                                             | acred looks for the tab to fill, for you or an agent                                                                                                                              | acred, which drops the query and fragment before it shows or compares one |
| The sign-in form of the page: its inputs, and the labels, headings, and other text that say what they are for                                                   | A fill, and a password you make or change for the site                                                                                                                            | Read in the page; acred gets what describes the form                      |
| The usernames of the accounts for the site, and the names and sites of all your accounts                                                                        | You open acred                                                                                                                                                                    | From acred to the popup                                                   |
| The username of an account you open, its sites, sign-in page, and settings, the further fields that you did not mark secret, and when its password was replaced | You open the account                                                                                                                                                              | From acred to the popup                                                   |
| A password, a current or previous one, a secret field, or a TOTP code                                                                                           | You press "Show", after you confirm by default. It is hidden again after 45 seconds at most. "Copy" puts it on the clipboard from acred, without it passing through the extension | From acred to the popup                                                   |
| What a fill writes: usernames, passwords, TOTP codes, and further fields                                                                                        | You choose an account, make or change a password, or let an agent sign in on a site you allowed                                                                                   | From acred to the page                                                    |
| A site's request for a passkey, and the answer to it. The private key stays in acred                                                                            | You or an agent ask acred to add or use a passkey on a site you allowed                                                                                                           | Between the page and acred                                                |
| What you type in the form for an account: name, sites and sign-in page, username, password, TOTP secret, and further fields                                     | You save the account                                                                                                                                                              | acred                                                                     |
| A file of passwords that you choose in the settings                                                                                                             | You import it                                                                                                                                                                     | acred                                                                     |
| A picture of the visible part of the tab                                                                                                                        | You press "Scan", to read the QR code of a TOTP secret                                                                                                                            | Stays in the popup, which drops it once it is read                        |
| The browser's name and version, the extension's release, and a name for this browser                                                                            | The extension connects to acred                                                                                                                                                   | acred                                                                     |

It does not read your browsing history, cookies, or messages, and does not watch what you do on a page.

## What is kept

The extension stores one thing, the name you give the browser in its settings. The browser keeps the list
of sites you allowed. The address of a window that "Open in window" makes has the account's name, sites, and
sign-in page in it, and no value, and the browser may remember it as it does any address. Nothing else of the above
outlives the extension's memory.

acred keeps your accounts on your computer: in the macOS keychain, the keyring of a Linux desktop, or an
encrypted file, as you set it. It also keeps a record of the last 1000 sign-ins, refusals, and
changes, with the site, the account's name, and which fields were involved, and never a value.

## Who else gets it

- **The site you sign in to** gets what is filled into its page.
- **A coding agent**, or another program you run that asks acred to sign in, gets which account,
  site, and fields were filled, the start of the tab's address, and, where a fill is refused, what
  describes the form. It is not sent the password or code. It works on a site in this browser only once you check
  "Allow agents on this site". An agent that can read the page, or control the browser or your computer, can
  get more; see [trust boundaries](design.md#trust-boundaries). What an agent does with
  what it gets goes by the terms of the agent you chose.
- **Another password manager**, if you set an account to take its values from a command of that
  manager, which acred then runs.

Nothing is sold, used for advertising, or used to judge creditworthiness, and no person at acred can read
any of it.

The use of information received from Chrome's APIs adheres to the
[Chrome Web Store User Data Policy](https://developer.chrome.com/docs/webstore/program-policies/policies),
including the Limited Use requirements.

## Your choices

- Take back a site with "Remove" in the extension's settings, or in the browser's own.
- Change or remove an account in the popup, or with `acred account edit` and `acred account rm`.
- Delete the record of activity, which is the file `~/.local/state/acred/activity.jsonl`.
- Remove the extension, which removes what it stores. Your accounts stay in acred until you remove them there.

## Changes and questions

A change to this policy is made in this file, whose
[history](https://github.com/brettinternet/acred/commits/main/docs/privacy.md) is public. Ask
questions in an [issue](https://github.com/brettinternet/acred/issues).
