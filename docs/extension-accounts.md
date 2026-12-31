# Accounts in the extension

**Proposed, and not implemented.** How a person looks at, edits, and uses a stored account in the popup. What exists today is in [extension-ui.md](extension-ui.md) and [design.md](design.md#changing-accounts), where each part of this moves as it is built.

![An account, its secrets shown and copied, the edit form, and adding fields, in light and dark](extension-accounts.png)

## Principle

**It works like the password manager people already have.** Open an account to see it, "Edit" to change it, and type only what changes. Where acred is stricter, the person is asked for a fingerprint, not for more typing.

| Today                                                          | Here                                                      |
| -------------------------------------------------------------- | --------------------------------------------------------- |
| `⋯` opens "Replace", with everything but the sites empty       | `⋯` opens the account, and "Edit" opens it filled in      |
| Changing the password means entering the TOTP secret again too | What is not touched stays                                 |
| A stored value cannot be seen or copied                        | "Show" and "Copy", approved outside the browser each time |
| Fields are added only at the terminal                          | "Add field", on a new account and an existing one         |
| Replacing drops fields and commands without naming them        | They are listed, and stay                                 |
| A save that is refused empties what was typed                  | What was typed stays, as long as the form is open         |
| Adding a name that is taken replaces that account              | It is refused, since "Edit" is how an account is changed  |
| Only the accounts of the site in the tab are listed            | The others are below them, and can be searched            |

## All accounts

![The accounts of this site above the others, a search, none for this site, and the account of another site](extension-all-accounts.png)

- **This site comes first**, as today: its first account has the keyboard, and `Enter` fills it. The rest are under "Other accounts", in the order of their names, each with its first site. An account that a person may fill here because it is of the same website, as ACRED-56 has it, is not one of them.
- **A row of another site opens the account and never fills.** It ends in `›` and has no `⋯`. Where an account may be filled does not change, since that is what protects a person from a lookalike site.
- **Add this site** is on such an account, under "Not for _site_". It is an edit like [any other](#another-site), so the person approves it outside the browser and every secret stays. The popup then returns to the list, with the account among those of this site.
- **Search** is there with more than eight accounts. It looks in names and sites as the person types, and in both parts of the list; a part with nothing in it goes. A letter typed on a row goes to it, `↓` leaves it for the first result, `Enter` uses that one, and `Esc` empties it. The popup keeps its size meanwhile.
- With no account for the site, "Add account" is above the others. With no website in the tab, there are only the others.
- The popup is given the name and the sites of the others, and no username.

## The account

`⋯` opens it in place of the list. A click on the row still fills, so the usual case is as short as before.

- The order is username, password, TOTP code, further fields, sites. What the account does not have is left out.
- The username and the further fields that are not secret are in view. A secret is eight bullets whatever its length, and a code six.
- **Copy** changes to "Copied" for two seconds.
- **Show** changes to "Hide". A shown value hides again after 45 seconds, when the person leaves the view, and when the popup closes. It is in `ui-monospace`, which tells `l` from `1`.
- **TOTP** shows and copies the current code, with the seconds it has left. The TOTP secret never leaves acred.
- A value that comes from a [command](design.md#other-credential-managers) says "From a command" in place of its value. "Show" and "Copy" run the command, and opening the account does not.
- The focus starts on the first "Copy", and `Tab` reaches the rest in order. Each button is named for its field, such as "Copy password".

While the person is asked, the view says "Waiting for approval…" and its buttons are disabled.

## Edit and add

One form for both, with a "Save" button.

- **A saved secret looks filled in**, as eight bullets that are not its value. Leaving it alone keeps it. The first key replaces the whole of it. Clearing it removes it, and the empty input then says "Removed when saved", with "Restore" beside its label. Without that, a mistyped password that was cleared again would be removed without a word.
- **Show**, beside the label of a password or a secret field, shows what was typed. It is there only once something was, because a saved value is shown in the account's view.
- **Add field** adds a row with a name, a value, and "Secret", and puts the focus on the name. "Secret" starts checked: a field that is not secret is in what [agents can list](design.md#further-fields), so that is a choice and not a default. An empty row is ignored.
- `✕` removes a field. An existing one keeps its name and whether it is secret; to change either, remove it and add another.
- **Name** can be changed, which renames the account. **Agents** is whether agents may use it: "Can use it", "Ask me", or "Never", which are stored as `allow`, `confirm`, and `deny`. Each site has a choice: "Only this host", "Whole website", or "Whole website, agents too". The picture was drawn before these.
- A value from a command is a disabled input that says "From a command". It stays, and is changed at the terminal.
- **Remove account** is at the end of the edit form, pressed twice as today.
- **Open in window** takes only the account's name, or for a new one its name and sites. The window asks acred for the rest.
- A save that fails leaves the form as it was. One that succeeds returns to the account, and a new one to the list.

### Another site

Adding a site keeps the stored secrets, as people expect. It is the one edit that decides where a password may go, so **the person approves it outside the browser, even where `extension.save` is `allow`**. The question names the new site. Where acred cannot ask, the save is refused, and entering every secret again is the way.

A site counts as new unless the account has exactly that one, so a wider or narrower pattern does too. Removing a site is an ordinary change.

## What the person approves

One line, as [today](design.md#the-confirmation), made by the host from what it has checked. It names each field that changes, and no value.

| Change         | acred is trying to …                                                                        |
| -------------- | ------------------------------------------------------------------------------------------- |
| A new password | `change the password of the account "work" for https://github.com`                          |
| Several        | `change the username and "account" and remove the TOTP secret of the account "work" for …`  |
| One more site  | `let the account "work" also be filled on https://gist.github.com, and change its password` |
| Show, or copy  | `show the password of the account "work"`, `copy a TOTP code of the account "work"`         |

Field names are quoted and escaped as the account's name is. A line too long to show is refused, as today, with the advice to change less at once.

## Settings

```yaml
extension:
    save: confirm # as today: confirm, allow, or deny
    reveal: confirm # new: the same three
    fill: allow # new: allow or confirm
```

- `reveal` covers showing and copying a password, a TOTP code, and a secret field. A username and a field that is not secret need no approval.
- `confirm`, the default, asks each time, as the fingerprint does in other password managers. `allow` does not ask. `deny` leaves out "Show" and "Copy" beside secrets.
- `fill` is about the fills that a person starts in the browser. `allow`, the default, does not ask, since filling is what acred is opened for. `confirm` asks once for each sign-in, before anything is read. A fill that follows a save which the person approved in the same action, as when a password is generated or changed, is not asked about again. It is for a computer that others can sit down at, and is no lock: `acred fill` in a terminal does not ask.
- Editing needs no setting of its own. It can do no more than `save` already allows, but for adding a site, which always asks.
- All are in the [configuration file](design.md#configuration) only. The extension's own settings are out of the question: an agent that debugs the browser could change them.
- On Linux there is [no way to ask](design.md#the-confirmation) yet, so `confirm` refuses, and showing needs `allow`.

## Copying

- **A secret** is copied by the native host, so it never enters the browser. On macOS it goes to the pasteboard marked `org.nspasteboard.ConcealedType`, which clipboard managers honor by not recording it. The host clears it after 45 seconds and when it ends, unless something else was copied since.
- **A username or a field that is not secret** is already in the popup, which copies it itself. It stays on the clipboard.
- Where the host cannot copy, which is anywhere but macOS for now, "Copy" is left out beside secrets, and a shown value can be selected.
- A code is taken from the [TOTP queue](design.md#totp-queue), so that an agent signing in at the same moment gets another, and has at least 10 seconds left.

## When the popup closes

A popup closes when it loses the focus. It stays open behind the system's dialog, but the person may click elsewhere while they are asked. The worker carries on, as for a [save](extension-ui.md#add-replace-and-remove):

- A copy ends with `✓` on the toolbar button.
- A value to show has nowhere to go. The worker drops it and marks `!`, and the person asks again. It does not open the popup again, since the approval itself does not close it.
- What was typed in the form is lost if the popup closed, unless the save succeeded. "Open in window" avoids that.

## Messages

The native host answers three more operations of the extension's own pages, and `save` takes more. The socket for local processes gets none of it.

| Operation | Takes                                                                      | Answers                                                                                              |
| --------- | -------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `list`    | as today                                                                   | as today, and `others`, the `alias` and `origins` of each account that does not fit the page         |
| `view`    | `alias`                                                                    | `alias`, `origins`, `saved_at`, `fields`, and `may`, the ones of `show` and `copy` that are possible |
| `show`    | `alias`, `field`, `saved_at`                                               | `value`, and `expires_at` for a code                                                                 |
| `copy`    | `alias`, `field`, `saved_at`                                               | `copied`, the name of the field                                                                      |
| `save`    | as today, and `fields`, `secret_fields`, `replaces` and `keep` for an edit | as today                                                                                             |

```json
{
    "alias": "work",
    "origins": ["https://github.com"],
    "saved_at": "2026-12-31T17:20:01.123Z",
    "may": ["show", "copy"],
    "fields": [
        { "name": "username", "value": "ann" },
        { "name": "password", "secret": true },
        { "name": "totp", "secret": true, "command": true },
        { "name": "account", "value": "123456789012" }
    ]
}
```

- An edit is still a save of the whole account, so nothing is changed that the form did not show. `replaces` is the `saved_at` that `view` gave, and `keep` lists the values that stay as stored. What is neither given nor kept is removed.
- `keep` may name anything the account has, and a value from a command can only be kept. The host fills these in from the store after the approval, under the save lock, and only if the account is still the one that was shown.
- A save without `replaces` creates, and is refused if the name is taken.
- `created_via` stays `cli` for an account made at the terminal, since only such an account may hold commands. Any other becomes `extension`, so that `save_account` can no longer replace what a person has edited.
- An `http` site that was allowed at the terminal can be kept, and none can be added.

## Changes to the contract

To be made in `design.md` as each part is built:

- **An account changes only as a whole**, apart from [adding a passkey](design.md#registering), and a stored secret cannot be pointed at a new origin without supplying it again. The second part becomes: without supplying it again, or approving that origin outside the browser. MCP and `account add` keep the rule as it is, and the [terminal UI](tui.md#changing-accounts) asks in the terminal.
- **`view` sends the username of the account that was asked for**, whatever its sites. `list` goes on sending usernames only for the site in the tab.
- **No grant reads a secret back.** The extension's does, as `extension.reveal` says. MCP's does not.
- **Trust boundaries.** An agent that debugs a browser with the extension can call all of this from the worker. It can read the username and plain fields of any account whose name it knows, and `list` gives the names and sites of all. Under `confirm` it can raise a question, and read the value if the person approves it. Under `allow` it can read every stored secret except TOTP secrets. It can already fill an account and read the page, so `allow` makes an existing way shorter; the default is what a person with an agent in the same browser should keep.
- **Snapshots.** A shown value is plaintext to an agent that takes a snapshot of the popup or its window at that moment. That is why it hides by itself, and why copying does not go through the browser.
- **Deferred** no longer lists changing the password of an existing account, or a client that shows stored secrets.

## Left out

Seeing or copying a TOTP secret; setting a command; and keeping drafts, which hold secrets. Generating passwords and scanning QR codes come later, as backlog items of their own.

## Checked

- The picture of all accounts is drawn with [`extension/style.css`](../extension/style.css) and a few rules more, in Chromium.
- The picture of an account is drawn with [`extension/style.css`](../extension/style.css) and a few rules more, in Chromium. The edit form with two named fields is 643px tall, so it scrolls a little in a popup, which is at most 600px. "Save" is in view without scrolling.
- By hand in Chrome on macOS, on 2026-12-31: the popup stays open behind the Touch ID dialog of a save.
- A saved secret as described, in Chromium: focus, arrows, and select-all keep it; typing at the start, middle, or end, and inserting text at once, replace the whole of it; Backspace and Delete clear it. Undo does not bring it back, hence "Restore".

Not checked: whether a page can keep `Esc` from closing the popup, so that it empties the search first; writing the pasteboard from a host that the browser started; and copying from the popup without the `clipboardWrite` permission.
