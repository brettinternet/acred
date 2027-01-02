# Extension interface

How the extension looks and behaves, and why. [design.md](design.md#browser-extension) is the design of record for what it may do.

![The popup, its form, and the settings, in light and dark](extension-ui.png)

## Principles

1. **Fill first.** Opening the popup and pressing Enter signs in. Everything else is quieter than that.
2. **This site first.** The popup is about the page in front of the person: its accounts come first and have the keyboard. The others are below them, to open and never to fill, with a search once there are many. There are no folders or tabs.
3. **Success is quiet, failure speaks.** Success closes the popup. A failure stays until it is read.
4. **Look like the browser, with one blue.** System font, system light and dark, native controls. [Color](#visual-language) always means something: blue is what a press does next, red a failure, and green that it is done. No shadow, gradient, or animation, so nothing goes out of date.
5. **Nothing moves by itself.** What a person is looking at or about to press stays where it is while something loads, waits, or fails.
6. **What can be pressed looks it.** A button has a border or is a square [icon](#icons), and a value or a label has neither. An action that everyone knows by its icon, and that many rows repeat, is the icon; any other is a verb. Helper text appears only where a person could lose something.

## What other password managers teach

| Seen in                                                                                                                                                                                                                                                                                                   | Here                                                                                                                   |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| Bitwarden's 2024 redesign made a row open its details and moved filling to a small button. People [found it hard to hit](https://github.com/bitwarden/clients/issues/12565), and a [setting](https://github.com/bitwarden/clients/pull/12557) brought back filling by row, with the details under a menu. | The whole row of an account of this site fills. `⋯` at its end changes the account.                                    |
| Bitwarden's popup [lost a half-typed login](https://community.bitwarden.com/t/persist-unsaved-data-for-all-fields-after-navigating-away-prevent-data-loss/5470) when the person left to copy something. It offers a pop-out window.                                                                       | Every view has ["Open in window"](#open-in-window), which keeps it open. Drafts are not kept, since they hold secrets. |
| 1Password's suggestions are chosen with the arrow keys and Enter.                                                                                                                                                                                                                                         | The same, with the first account focused on opening.                                                                   |
| KeePassXC-Browser also depends on a program on the computer, and its popup shows the connection and a way to retry.                                                                                                                                                                                       | A missing acred replaces the list with how to set it up. A working connection is not mentioned.                        |

Left out on purpose: icons injected into pages, prompts to save a login, settings for the [generated password](design.md#signing-up-and-changing-a-password), site icons (a request that tells someone which site it is), and showing a TOTP secret.

## Views

The popup is one page, whose list gives way to an account and to the form. It does not go from page to page, because a popup that navigates loses the keyboard. The settings are the extension's options page.

### Open in window

A popup closes when it loses the focus, as when the person leaves to copy something, and what was typed goes with it. The header of every view, the list, an account, and the form, ends in one icon button, named "Open in window", which opens the same view in a small window, about as wide as the popup, that stays open. A view added later has it too.

- The window is given the account's name, with the site that "Add this site" added, or for a new one its name and sites, one with the [page to open](design.md#opening-the-page), and the origin of the tab, and which browser window the popup was on. A new account's name and sites go as the form has them, and no value, search, or other input does. So press it before typing.
- The list and an account work as in the popup, on the active tab of that browser window: a row fills it, and "Back", "Add", and "Edit" go where they go in the popup. "Generate" and "Change password" act on that tab as a row does, and one that fails after the save leaves the window with the offers, also where it held only the form. Where the tab has since gone to another site, a row fills nothing and says so, and the list is headed by the new site once it is read again. Where that browser window has been closed, a row fills nothing and says to open acred on the page, and "Scan" that acred cannot see it. The window has no "Open in window" of its own, and an Enter held down as it opens presses nothing in it.
- A view is as wide and as tall as its window, with the footer at the bottom.
- A window opened on the form has no "Back", and closes once it has saved or removed.
- With the browser fullscreen on macOS, the window opens as a fullscreen window of its own and not as a small one.

### Accounts

The heading is the tab's host, with `http://` in front when the page is not HTTPS, and `acred` where the tab shows no website. Each row of this site is the account's name, `TOTP` beside it if it has one, and the username under it. Sites are not repeated in the rows, because the heading has already said which site this is; the form shows them. An account saved for [another host of the website](design.md#one-account-across-a-website) is the exception: its row says which, such as `github.com`, after the username, or under it where both do not fit, and those come after the accounts of the very site.

- The heading and that host together say where the account is from before anything is pressed. A long host wraps and is not cut.
- A username that is the same as the name is shown once, and one that a command prints is `from a command`. A long username is cut with an ellipsis, so it makes no row taller, and hovering it shows the whole. A long name wraps.
- `↑` and `↓` move between accounts, `Enter` fills, `Tab` reaches the rest. An Enter held down presses nothing, and a list that comes late does not take the focus from the heading or the footer.
- The row of the account that `Enter` fills is blue to its end, with `⋯` in it, and has `↵`. The one under the pointer is gray, so the two are never taken for each other. The focus ring waits for the first key: the browser would otherwise draw one as the popup opens, for a person who has only clicked. An input always has it, to show where typing goes.
- A character of a name or username that would not be seen, or would reorder its neighbors, such as `U+202E` or a zero width space, is drawn as its code, highlighted; in a title, and in the accessible name of the `⋯` button, it is `⟨U+202E⟩`. It is what `acred account list` counts as hidden. Right-to-left text is drawn as it reads.
- While a fill runs, its row says "Filling…" and the others are disabled. Under [`extension.fill: confirm`](design.md#asking-before-a-fill) that is also while the person is asked, and the popup may close behind the question.
- A fill [signs in through all the pages](design.md#following-a-sign-in), with one "Filling…" for all of them.
- On success the popup closes, which gives the keyboard back to the page. If the sign-in [ended `done`](design.md#following-a-sign-in), the toolbar button shows `✓` for a few seconds. One that stopped where there is something to say, such as `asked_again` or a later page left `not_submitted`, leaves its `advice` in the popup as a failure does.
- Where acred [cannot safely submit](design.md#filling-as-a-person), as on a sign-up page or a form that asks for more, it fills what it can, and the next empty input of the page has the focus, so the person types on and presses the button. That counts as success, without the `✓`. Where this happens on a later page of a sign-in, the popup says that the form was not submitted.
- On failure the message is [over the end of the list](#keeping-still), above the footer, [worded](#failures) without its code.
- If the accounts cannot be listed, the reason and "Retry" take their place.
- What [cannot be read](design.md#an-account-that-cannot-be-read) is named above the list, as in "Cannot read github. Run acred account list.", and "No accounts" is then not said.
- With no account for the site, "Add account" is the main button and has the focus. On a page that is not a website there are only the [others](#the-other-accounts), with no "Add"; with no account at all, the popup says "No site to fill" and offers only Settings.
- "Allow agents on this site" is the browser's site access for the tab's site, as a checkbox: checking asks the browser, and clearing revokes.

### A refused agent

Where an agent was [refused](design.md#activity) on this site in the last 10 minutes, one line above the list says why. "Open" opens the account as `⋯` does. Where the site was not one of the account's, it opens the account's form with the site added, marked "new" and not yet saved. Where an agent had no account to use and none is listed for the site, whatever others there are, "Add account" opens a new one with the site, in place of the main button. The line goes after a sign-in there succeeds.

### The other accounts

![The accounts of this site above the others, a search, none for this site, and the account of another site](extension-all-accounts.png)

- **This site comes first**: its first account has the keyboard, and `Enter` fills it. The rest are under "Other accounts", in the order of their names, each with its first site under its name, written as the heading writes one. An account that a person may fill here because it is of the same website is not one of them. Where there are more than one answer of acred holds, 1 MiB, the first of them are listed, with "_N_ other accounts not shown" under them, also during a search, which does not look in those. This site's are always listed whole.
- **A row of another site opens the account and never fills.** It ends in `›` and has no `⋯`, `TOTP`, or `↵`, since rows that do different things look different. A long name or site wraps and is not cut, so a lookalike is read whole.
- **Open and sign in** is the main button of such an account and has the focus, so `Enter` `Enter` on its row goes to its site. See [the account](#view-add-edit-and-remove).
- **Add this site** is on such an account, under "Not for _site_". It opens the account's form with the site added, marked "new" and not yet saved, as "Open" does [for a refused agent](#a-refused-agent). "Save" is an [edit](#view-add-edit-and-remove) with one site more, so every stored value stays, and the person [approves it outside the browser](design.md#changing-accounts) as any such edit, which for an account with a stored secret is whatever `extension.save` says. The popup then returns to the list, with the account among those of this site and the keyboard on it. It is not offered where the site could not be saved: on a page that is not a website, for an `http` site on another computer, or under `extension.save: deny`.
- **Search** is there with more than eight accounts. It looks in names and sites, not usernames, as the person types, and in both parts of the list; a part with nothing in it goes. A letter typed on a row goes to it, `↓` leaves it for the first result, `Enter` uses that one, which is blue meanwhile, and outlined in forced colors, and `Esc` empties it. A screen reader hears how many accounts it found, and where there are none "No accounts found" is shown. The popup keeps its size meanwhile.
- `↑` and `↓` move through "Add account" and both parts of the list as one, and `↑` from the first goes to the search.
- The popup is given the name and sites of the others and nothing else of them; opening one asks for the rest, as for any account. So an agent that [debugs the browser](design.md#trust-boundaries) can read the name and sites of every account.

### Without the popup

`Alt+Shift+F`, and "Sign in with acred" in the right-click menu of an input, fill at once when one account is of the very site, or none is and one fits the website, and open the popup otherwise. The menu has that one item, and only where text can be typed on a web page, so that it is not in the way elsewhere. It has no submenu of accounts, which would need the site before the click.

### Setup

When the browser finds no native host, the popup shows only how to install acred, the command `acred extension install`, which one click selects, and a link to acred. Any other failure to connect shows its reason and "Retry", and keeps "Settings", since the reason may be that another browser has this one's name.

### View, add, edit, and remove

`⋯` opens the account **in the popup**, in place of the list, and its "Edit" opens the form. "Add" opens the form. None of these opens a tab.

![An account opened, with its secrets shown and copied and while an approval is waited for; the edit form before and after changes and scrolled to its end; and adding an account with two fields; in light and dark](extension-accounts.png)

Where acred is stricter than other password managers, the person is asked for a fingerprint, not for more typing.

- **The account** shows its username, password, TOTP code, further fields, sites, and [page to open](design.md#opening-the-page), and leaves out what it does not have, and a page that is the root. A secret is eight bullets whatever its length, a code six, and a value from a command says "From a command" without running it. "Copy", on the username, the fields that are not secret, and the secrets, is a green check mark for two seconds, and a screen reader hears "Copied". "Show" and "Copy" beside a secret are [approved outside the browser](design.md#showing-and-copying-in-the-popup), and are left out where that cannot be. The focus starts on the first "Copy". Both are icons, and each is named for its field, such as "Copy password". A username, or a field that is not secret, stays on the clipboard. "Previous passwords", under the password, is closed until opened and is left out without any; each has "Show", "Copy", and ["Use again"](design.md#previous-passwords).
- **Open and sign in**, above the values, [opens the account's page](design.md#opening-the-page) in a new tab of the browser window and signs in there. It is "Open site", and opens the tab alone, until "Allow agents on this site" is checked there: the browser gives a click no access to a tab that it opens. An account with only patterns as sites has neither. The popup closes, and a sign-in that did not end well marks the toolbar button `!`. An opened page with no sign-in form is said when the popup is next opened.
- **A shown value** is in `ui-monospace`, with its line breaks and tabs, and a code has its seconds beside its label. "Hide" takes the place of "Show". It hides by itself after 45 seconds or when its code ends, and when the view is left. While the person is asked the view says "Waiting for approval…", and while a code is waited for without asking "Waiting for a TOTP code…", and of its buttons only "Back" and "Hide" work.
- **Add** offers the tab's origin as the site and its host as the name, unless an account has that name. The tab's address, without its query and fragment, is offered in place of the origin, as the [page to open](design.md#opening-the-page), only where its path says that it is for signing in and holds no token. The focus starts on Username, so the usual case is two pastes and Enter. A name that is taken is refused.
- **Edit** is the same form with the account filled in. A saved secret looks filled in, as eight bullets that are not its value: left alone it stays, the first key replaces the whole of it (a change that leaves a bullet beside anything else empties the input and says so, and a bullet is never saved over it), and an emptied one says "Removed when saved", with "Restore" beside its label. A value from a command is a disabled "From a command". `✕` beside it removes a further field. One that is saved keeps its name and whether it is secret: to change either, remove it and add another. The form of an account with a few fields is taller than a popup, which is at most 600px, so it scrolls, with "Save" always in sight in the footer.
- **Each site** has its own input, and one of them may have a path, which is the [page to open](design.md#opening-the-page) and not a limit on where the account is filled. Joined to it, since it is about that site alone, is "Only this host", "Whole website", or "Whole website, agents too" where the [choice applies](design.md#one-account-across-a-website). **Agents** is "Can use it", "Ask me", or "Never". A changed name renames the account. A save returns to the account.
- **A second copy** is offered back. Saving a new account whose username an account of the website already has says "This website already has an account with this username: _name_.", the main button becomes "Save anyway", and "Update _name_" beside it turns the form to editing that account, with what was typed over what it holds. A setting for agents or a choice for a site goes along if it was changed from what a new form offers; otherwise the account's stays.
- **Remove account** is a red trash can in the footer of the edit form, at the other end from "Save". The first press changes it to "Remove _name_?", and the second removes. The second click of a double click does nothing, and moving the focus away resets it.
- [**Open in window**](#open-in-window) is in the header, which stays in sight as the form scrolls.
- **Scan**, beside the label of the TOTP secret, [reads the QR code](design.md#scanning-a-totp-qr-code) in view in the tab, and is left out where the browser cannot read one. The one code goes into the input, masked, and the focus goes to "Save". With no code or several, the message says so and the focus stays on "Scan". While it reads, the form is disabled. In the window of "Open in window" it reads the tab the popup was on, while that is the active one of its window.
- **Add field** adds a row for a [further field](design.md#further-fields) with a name, a value, "Secret", and `✕`, and puts the focus on the name. "Secret" starts checked, since a field that is not secret is in what agents can list, and the value is masked while it is. An empty row is ignored, and one with only a name or only a value is refused with the reason.
- **Show**, an eye in the end of the input of a password or a secret field, shows what was typed, and "Hide" masks it. It is there only while something is typed, and a sent or closed form is masked again. A page snapshot taken by an agent shows a masked input as bullets, and a shown one in plaintext.
- **Generate**, beside the label of a new account's password, and **Change password**, under the values of an account that may be filled on the page, [make, save, and fill a password](design.md#signing-up-and-changing-a-password). A fill closes the popup. One that fails after the save leaves the list, with the message and, in its box, the buttons "Fill again" and "Restore old password".
- **A line break** in text pasted or dropped into the password or a secret value, other than at its very end, is refused: the input takes none of the text, and the message is the one acred gives. The browser would otherwise make the break a space and save another secret. A break at the very end is dropped.

A popup closes when it loses the focus, as it may to the system's confirmation. The worker therefore owns a save, a removal, or an import, as it already owns a fill:

| The change | Popup or window still open                                    | Popup closed                                            |
| ---------- | ------------------------------------------------------------- | ------------------------------------------------------- |
| waits      | "Waiting for approval…", with the form disabled               | the same over the list, when the popup is opened again  |
| succeeds   | the popup returns to the account or the list; a window closes | `✓` on the toolbar button for a few seconds             |
| fails      | the message is over the end of the form                       | `!` on the toolbar button, and the message at next open |

A value to show or copy is asked for from the account view. If the popup closed while the person was asked, a copy is made all the same, with `✓`, and a value to show is dropped, with `!` and "The popup closed before the value came; show it again." at the next open.

A save that fails leaves the form as it was, with the focus on the button that sent it, so a declined confirmation is saved again without typing. While the person is asked, the inputs are disabled and keep their values. They are emptied when the save succeeds and when the form is left.

### Settings

What the browser also opens from its own menu: the browser name that `--extension` takes, the sites agents may use, each with "Remove", and "Import accounts…". All are rarely used, so they are not in the popup.

"Import accounts…" opens the system's file dialog, which would close a popup, and [imports](design.md#importing-in-the-extension) the file that is chosen. The button reads "Importing…" until the import ends, which a screen reader is told, and it and the browser name are disabled, since a rename ends the connection. A settings page opened meanwhile waits in the same way. A worker carries the import on if the page closes, and marks how it ended as for a save. It keeps the result or the failure in its memory until a settings page shows it, which the next one opened does, once; a worker that the browser ended meanwhile has lost it.

The result is under the button, which is the last thing on the page, so nothing moves: how many were added, were already here, and were skipped, that the file still holds every password in the clear, and, under the heading "Not imported", in a list that scrolls: each skipped login with why, each added one that lacks something with what, and what is no login, followed by "and _n_ more" where not all are named, and by the columns that are not read. Only the counts and the sentence on the file are read out at once. A name and a reason are drawn as in the popup, with hidden characters as their codes. A file too large to send is refused in the page, before it is read, with `acred import`.

## Failures

The list, an account, the form, and the settings show a failure the same way, as a sentence in a red box.

- **No code.** Codes are for programs: the CLI, MCP, and the host's answers carry them, and the popup drops them.
- **What is wrong, then what to do**, if there is something a person can do here: "The form is not complete. Finish it, then fill again."
- **One message for everyone.** acred words it once, for the popup, the terminal UI, the CLI, and MCP. Advice that needs an option, such as which fields to list or to turn submit off, is not in the message but in `details.advice`, which the CLI and the terminal UI print after it. The one exception is an `http` site on another computer in the form: the popup cannot add it, and `acred account add` refuses it too without `--allow-http`, so the message names both. Where it is the only site and the message fits the two lines, the command has it, as in "Site 1 is http; run acred account add --allow-http --site 'http://intranet.example'"; else it has the option alone, followed by "in a terminal".
- **The name only where no row of this site has it**, as after a removal or for an account of another site: "work: this account has no TOTP secret." A message says "this account", not the name, and no message repeats a value of an account or text from the page, but for the origin in the command for an `http` site, above.
- **What may be left behind is said:** that a password may still be in the page, or that a change may not have been made.
- **Two lines**, unless it carries a path or a command that the person needs.
- The popup starts it with a capital, unless it starts with "acred", and ends it with a period, unless it ends in a path. A line break or tab reads as a space. A failure that acred has no words of its own for, such as one of the operating system, is shown as acred gave it.

A fill of an account whose command takes a [token](design.md#tokens) can also show, each starting with a capital:

- "The password command did not run, since its token is not saved; save it with acred token add op-work."
- "A token of this account cannot be read; save it again with acred token add op-work."
- For a token file of the [file store](design.md#file-store) that is damaged, the file, called a token's, and the token's name where it is still known, with what to do.

## Keeping still

A message has no place kept for it: an empty strip in every view would cost a tenth of a popup, and cut off what scrolls above it. It lies over the end of what scrolls, above the footer, and **the view keeps the size it has** until the message goes. So nothing moves, and what is under the message can be scrolled out from under it, which the focus does by itself.

- **Size:** the popup is always 380px wide. The list is at least 304px tall, and in step with a font size above "Medium" taller. That holds three accounts, whose name, username, and host fit two lines, and a message of one, so at any one font size loading, waiting, failing, and having no accounts are the same size. More accounts make it taller, and a search leaves it the size it had. The form is as tall as what is in it, so an added field makes it taller. Neither is taller than Chrome lets a popup be, 600px, which at a "Page zoom" above 100% is less of the page. Past that, what is between the heading and the footer scrolls.
- **Messages:** "Waiting for approval…" and the like are in a blue box, and failures in a red one, in the same place. In the settings a message is under "Import accounts…", with only its own details below it, and is held in sight where that is further down.
- **Buttons and rows:** "Filling…" lies over the end of its row. "Remove _name_?" and "Update _name_" take free room of the footer, and are cut short if the name is long. "Save" stays where it is.
- **After a change** the list keeps its size, unseen, until the new one replaces it.

One fixed size for the whole popup was considered. It would have to fit the form, and would leave the usual list of one or two accounts mostly empty.

## Visual language

One stylesheet, [`extension/style.css`](../extension/style.css), shared by both pages. No framework, web font, or image but the extension's icon.

| Token      | Light       | Dark        | Use                                                               |
| ---------- | ----------- | ----------- | ----------------------------------------------------------------- |
| `paper`    | `#fff`      | `#1b1d21`   | background, and text on the main button                           |
| `ink`      | `#1a1c20`   | `#ececec`   | text                                                              |
| `quiet`    | `#5c6370`   | `#a5abb6`   | labels, usernames, sites, icons                                   |
| `line`     | `#e3e5e9`   | `#33363d`   | the lines under the heading, above the footer, and between values |
| `rim`      | `#c9cdd5`   | `#4a4e58`   | borders of buttons and `TOTP`                                     |
| `edge`     | `#868c98`   | `#7a808c`   | borders of inputs                                                 |
| `wash`     | 6% of `ink` | 8% of white | hover, a refused agent, the command, what is disabled             |
| `accent`   | `#2456d6`   | `#8fb0ff`   | the main button, `↵`, a checked box, the 2px focus ring           |
| `tint`     | `#e9effd`   | `#26314d`   | the row that `Enter` uses, and a message that is no failure       |
| `bad`      | `#b3261e`   | `#f2a29b`   | failures, and removing an account                                 |
| `bad-tint` | `#fcebea`   | `#45211f`   | the box of a failure                                              |
| `good`     | `#1a7f4b`   | `#6fd39b`   | the check mark of what was copied                                 |

- **Type:** `system-ui` at 15px on a 20px line in the popup, the form in a window, and the settings, which Chrome would otherwise shrink to three quarters of that. The heading is 17px. What is under or above something, as a username or a label, is 13px, and the title of a part of a view 12px. Text follows the font size chosen in Chrome's settings, where these are the sizes at "Medium", while the popup stays 380px wide and grows taller. Chrome's "Page zoom" setting scales all of it. Three weights: 400, 500 for buttons, and 600 for the heading, account names, titles, and the main button. The command and a shown value are `ui-monospace`.
- **Space:** in steps of 4px, with 16px at the sides. A row's color reaches 8px further out than its text, and the icons at the ends of the heading, the rows, and the footer are under each other. A list or form too long for the browser scrolls between the heading and the footer.
- **Shape:** 6px corners, 8px for rows and boxes, 1px borders.
- **Targets:** rows 48px high, the main button 36px or 32px in a footer, a button beside a label 24px, and everything else 32px. A button with an icon is a square.
- **Buttons:** at most one filled button in a view. The others have a border, or are an icon, with a wash on hover.
- **Accessibility:** text at 4.5:1 or better, also on a wash or a tint, input borders and the focus ring at 3:1 or better, the ring an `outline`, which a high-contrast mode keeps, a visible label on every input, a name and a tooltip on every icon button, results announced by `role="status"`, and nothing said by color alone. Long names and hosts wrap, and at 200% zoom nothing scrolls sideways.

### Icons

Drawn in [`popup.html`](../extension/popup.html) as one set, at 16px with a line of 1.5px, and not characters of a font, which differ in size and weight.

| Icon                                         | For                                                                                            |
| -------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| plus, pencil, trash can, gear, arrow, window | "Add account", "Edit", "Remove account", "Settings", "Back", "Open in window"                  |
| eye, struck eye, two sheets, check mark      | "Show", "Hide", "Copy", "Copied"                                                               |
| `⋯`, `›`, `↵`, `✕`                           | open an account of this site, open one of another, what `Enter` uses, remove a field or a site |

"Generate", "Scan", "Restore", "Use again", "Add site", "Add field", and "Change password" stay words, since an icon for them would have to be learned.

### The extension's icon

A white keyhole on a round glass plate in an ink tile, the same as the app's. `task docs:icon` renders it at 48 and 128 pixels from [`packaging/macos/AppIcon.icon`](../packaging/macos/AppIcon.icon), an Icon Composer document. Scaled to toolbar size, the keyhole blurs and the tile disappears into a dark toolbar, so the 16 and 32 come from [`extension/icon.svg`](../extension/icon.svg), the same design with a larger keyhole and plate and a brighter rim. The 128 has 16 pixels of transparent padding on each side, as the [store asks](https://developer.chrome.com/docs/webstore/images).
