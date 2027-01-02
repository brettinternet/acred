# Chrome Web Store listing

What to enter in the [developer dashboard](https://chrome.google.com/webstore/devconsole) for the
acred extension. **It is not published yet**, and is [loaded unpacked](../development.md#extension) until it is.
[Development](../development.md#chrome-web-store) says how to build the zip. Change this page, the
[privacy policy](../privacy.md), and the extension together: the store compares them.

## Store listing

| Field       | Value                                                                                                           |
| ----------- | --------------------------------------------------------------------------------------------------------------- |
| Name        | acred, from the manifest                                                                                        |
| Summary     | Lets acred on this computer fill saved sign-ins in this browser. (from the manifest)                            |
| Category    | Tools                                                                                                           |
| Language    | English                                                                                                         |
| Store icon  | [`extension/icon128.png`](../../extension/icon128.png)                                                          |
| Homepage    | `https://github.com/brettinternet/acred`                                                                        |
| Support     | `https://github.com/brettinternet/acred/issues`                                                                 |
| Mature      | No                                                                                                              |
| Screenshots | The five below, in order, at 1280x800. `task docs:popup` records them from the extension, with made-up accounts |

### Description

```text
acred fills your saved sign-ins in this browser: username, password, and TOTP code, page by page, on the sites each account is for.

THIS EXTENSION NEEDS ACRED. acred is a free, open-source program for macOS and Linux that keeps your accounts on your computer. Without it the extension does nothing. Install it from https://github.com/brettinternet/acred, then run: acred extension install

Sign in
• Click the acred button and choose an account, or press Enter for the first one.
• Or open the sign-in page of any account from the popup. On a site you allowed, acred signs in there too.
• Or press Alt+Shift+F, or choose "Sign in with acred" in the right-click menu of an input.
• acred checks the site before it reads a password, so a look-alike site gets nothing.

Keep your accounts
• Add, change, and remove accounts, and search them by name and site.
• Make a new password and fill it into a sign-up or change-password form.
• Read the QR code of a TOTP secret from the page, where your browser can.
• Show or copy a password or code.
• Import the accounts of your browser or another password manager.
By default acred asks you to confirm a change, and showing or copying a secret, outside the browser, with Touch ID or your password. It can ask on macOS only. On Linux, allow changes and showing secrets in its configuration file, or make them in the terminal.

Let a coding agent sign in, where you say so
• Check "Allow agents on this site", and an agent that uses acred can sign in there. It is told that it is signed in, and is not sent your password.
• Sites are allowed one at a time, and none is to begin with.

Private
• Your accounts stay on your computer, in the macOS keychain, your Linux keyring, or an encrypted file.
• No acred server, no user account, no analytics, no ads.

The extension and acred have to match. If they do not, acred fills nothing and says which releases they are and how to update each.
```

### Screenshots

1. ![The accounts of the site first, in light and dark](1-sign-in.png)
2. ![An account opened, and with its password and TOTP code shown](2-account.png)
3. ![Adding an account, and changing one](3-save.png)
4. ![Every account, and a search of them](4-search.png)
5. ![What the popup says without acred, and the settings](5-settings.png)

## Privacy practices

### Single purpose

```text
Sign in to websites with the accounts that acred, a program on the same computer, keeps: fill them into sign-in, sign-up, and change-password forms, and manage them.
```

### Permission justifications

`activeTab`

```text
When the person clicks the acred button, presses its shortcut, or chooses its menu item, the extension reads the address of that tab to list the accounts for the site, and fills the one they choose into its sign-in form. When they press "Scan", it takes one picture of the visible part of that tab to read the QR code of a TOTP secret. activeTab limits this to the tab they acted on, so signing in needs no standing access to any site.
```

`contextMenus`

```text
Adds one item, "Sign in with acred", to the right-click menu of text inputs on web pages. It does what the keyboard shortcut does: fills the account that fits the site, or opens the popup to choose one.
```

`nativeMessaging`

```text
The accounts are kept by acred, a program the person installs on their computer, and not by the extension. Native messaging is how the extension asks it for the accounts of a site, receives what to fill, and sends it an account or a file of passwords to save. The extension has no server and no other source of accounts, so it does nothing without this.
```

`scripting`

```text
Runs the extension's own packaged scripts in the page being signed in to: one that finds, fills, and submits the sign-in form, and one that answers the site's request for a passkey kept in acred. They are injected only when a fill is asked for, in the tab the person acted on or on a site they allowed, rather than declared for all pages.
```

`storage`

```text
Stores one setting, the name the person gives this browser, by which acred tells several browsers apart. No account, password, or browsing data is stored.
```

Host permissions, `http://*/*` and `https://*/*`, all optional

```text
None is granted at installation. When the person checks "Allow agents on this site", the extension asks the browser for that one site, so that acred can find and fill a tab there when a program of theirs, such as a coding agent, asks for it without a click, or when the person opens an account's sign-in page from the popup, in a new tab that activeTab does not cover. The patterns cover all sites because the person chooses which, and http because development servers on their own computer use it. Access is taken back with the same checkbox or in the settings.
```

### Remote code

No, the extension uses no remote code. Every script is in the package. What comes from acred is data: an operation's
name and its arguments, never a script.

### Data usage

The store counts data that is only handled on the person's computer, so check what the extension handles:

| Category                            | Answer | Why                                                                                                                                                                                  |
| ----------------------------------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Personally identifiable information | Yes    | Usernames, which are often e-mail addresses, and the further fields of an account, such as an account number                                                                         |
| Health information                  | No     |                                                                                                                                                                                      |
| Financial and payment information   | No     | It fills no payment form. What a person puts in a further field is theirs to choose                                                                                                  |
| Authentication information          | Yes    | Passwords, TOTP secrets and codes, secret fields, and passkey requests and answers: filled, shown when asked for, typed into the form, and in a file that is imported                |
| Personal communications             | No     |                                                                                                                                                                                      |
| Location                            | No     |                                                                                                                                                                                      |
| Web history                         | Yes    | The address of the tab acred is opened on, the addresses of the open tabs on sites the person allowed, and the names, sites, and sign-in pages of their accounts. No history is read |
| User activity                       | No     | It logs no clicks, keys, or scrolling                                                                                                                                                |
| Website content                     | Yes    | The inputs of a sign-in form and the text that labels them, and one picture of the visible tab for "Scan"                                                                            |

What passes through it, each between the page or popup and acred on the same computer:

- to acred: the address of a tab, what describes a form, an account as it is typed, and a file of passwords to import;
- from acred, without a question: the usernames of the accounts for the site, the names and sites of all accounts, and the
  values of an opened account that are not secret;
- from acred, once the person asks for it and by default confirms: a password, a secret field, or a TOTP code to show;
- from acred to the page: what a fill writes.

Certify all three statements. They hold: no data is sold or given to third parties outside the approved uses, none is
used for anything but the single purpose, and none is used for creditworthiness or lending.

### Privacy policy

`https://github.com/brettinternet/acred/blob/main/docs/privacy.md`

## Notes for the reviewer

```text
The extension needs its native messaging host, acred, which is open source and runs on macOS and Linux.
1. Install it: brew install brettinternet/tap/acred
2. Run: acred extension install
3. Run: acred example-site
   It serves a sign-in page on this computer, and prints its address and a made-up account.
4. Open the address, click the acred button, and choose "Add account". Type the username, password, and TOTP secret it printed, and save. On macOS, confirm with Touch ID or your password.
5. Click the acred button again and press Enter. acred fills the password page and then the code page, and signs in.
Without acred, the popup shows how to install it.
```
