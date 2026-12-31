# Extension interface

Proposed, and not implemented. [design.md](design.md#browser-extension) describes how the extension behaves today and stays the design of record for its security. Where this document changes that behavior, it says so under [Changes to the contract](#changes-to-the-contract).

![The proposed popup, form, and settings in light and dark](extension-ui.png)

## Principles

1. **Fill first.** Opening the popup and pressing Enter signs in. Everything else is quieter than that.
2. **One site, one list.** The popup is about the page in front of the person. It has no vault to browse, so it has no search, folders, or tabs.
3. **Success is quiet, failure speaks.** Success closes the popup. A failure stays until it is read.
4. **Look like the browser.** System font, system light and dark, native controls. No brand color, shadow, gradient, or animation, so nothing goes out of date.
5. **Words before icons, layout before words.** A control is labeled with a verb. Helper text appears only where a person could lose something.

## What other password managers teach

| Seen in                                                                                                                                                                                                                                                                                                   | Here                                                                                                           |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Bitwarden's 2024 redesign made a row open its details and moved filling to a small button. People [found it hard to hit](https://github.com/bitwarden/clients/issues/12565), and a [setting](https://github.com/bitwarden/clients/pull/12557) brought back filling by row, with the details under a menu. | The whole row fills. `⋯` at its end changes the account.                                                       |
| Bitwarden's popup [lost a half-typed login](https://community.bitwarden.com/t/persist-unsaved-data-for-all-fields-after-navigating-away-prevent-data-loss/5470) when the person left to copy something. It offers a pop-out window.                                                                       | The form opens in the popup, and "Open in window" keeps it open. Drafts are not kept, since they hold secrets. |
| 1Password's suggestions are chosen with the arrow keys and Enter.                                                                                                                                                                                                                                         | The same, with the first account focused on opening.                                                           |
| KeePassXC-Browser also depends on a program on the computer, and its popup shows the connection and a way to retry.                                                                                                                                                                                       | A missing acred replaces the list with how to set it up. A working connection is not mentioned.                |

Left out on purpose: icons injected into pages, prompts to save a login, a password generator, site icons (a request that tells someone which site it is), and showing or copying a stored secret.

## Views

### Accounts

The heading is the tab's host, with `http://` in front when the page is not HTTPS. Each row is the alias, and `TOTP` if it has one. Origins are not repeated in the rows, because the heading has already said which site this is; the form shows them.

- `↑` and `↓` move between accounts, `Enter` fills, `Tab` reaches the rest.
- While a fill runs, its row says "Filling…" and the others are disabled.
- On success the popup closes, which gives the keyboard back to the page.
- On failure the message is above the list, followed by its code in the quiet color.
- With no accounts, "Add account" is the main button and has the focus. On a page that is not a website, the popup says "No site to fill" and offers only Settings.
- "Allow agents on this site" is the browser's site access for the tab's site, as a checkbox: checking asks the browser, and clearing revokes.

### Setup

When the browser finds no native host, the popup shows only how to install acred, the command `acred extension install`, which one click selects, and a link to acred. Any other failure to connect shows its reason and "Retry".

### Add, replace, and remove

"Add" and `⋯` open the form **in the popup**, in place of the list. No tab is opened.

- **Add** offers the tab's origin as the site and its host as the name, unless a listed account has that name. The focus starts on Username, so the usual case is two pastes and Enter.
- **Replace** is what `⋯` opens. acred reads no secret back and changes an account only as a whole, so the form does not claim to edit: its title and button say "Replace", the sites are filled in, and the rest is empty. It carries the one piece of helper text in the design, "Enter everything again. What is left empty is removed.", since an account would otherwise lose its TOTP secret silently.
- **Remove account** is on the same form. The first press changes it to "Remove _name_?", and the second removes. Moving the focus away resets it.
- **Open in window** opens the same form in a small window, about as wide as the popup, which stays open while the person copies from elsewhere. Only the site and the name go with it, never what was typed, so it sits at the top, to be used before typing.
- There is no button to reveal a typed password. A page snapshot taken by an agent shows a password input as bullets, and a revealed one in plaintext.

A popup closes when it loses the focus, as it may to the system's confirmation. The worker therefore owns a save or a removal, as it already owns a fill:

| The change | Popup or window still open                         | Popup closed                                            |
| ---------- | -------------------------------------------------- | ------------------------------------------------------- |
| waits      | "Waiting for approval…", with the form disabled    | the same when the popup is opened again                 |
| succeeds   | the popup returns to the list, and a window closes | `✓` on the toolbar button for a few seconds             |
| fails      | the message is above the form                      | `!` on the toolbar button, and the message at next open |

A form that failed has lost its username, password, and TOTP secret, because they are emptied when they are sent. That stays.

### Settings

The extension's options page, which the browser also opens from its own menu: the browser name that `--extension` takes, and the sites agents may use, each with "Remove". Both are rare, and leave the popup.

## Visual language

One stylesheet, shared by the three pages. No framework, web font, or image but the extension's icon.

| Token   | Light     | Dark      | Use                                              |
| ------- | --------- | --------- | ------------------------------------------------ |
| `paper` | `#fff`    | `#1e1e1e` | background, and text on the main button          |
| `ink`   | `#1a1a1a` | `#ececec` | text, and the main button                        |
| `quiet` | `#666`    | `#a3a3a3` | labels, `TOTP`, codes, secondary buttons         |
| `line`  | `#dcdcdc` | `#3d3d3d` | the one divider, above the footer                |
| `edge`  | `#8a8a8a` | `#7a7a7a` | borders of inputs                                |
| `wash`  | `#f2f2f2` | `#2c2c2c` | hover, and the command                           |
| `bad`   | `#b3261e` | `#f2a29b` | failures, and removing                           |
| `focus` | `#1a73e8` | `#8ab4f8` | the 2px focus ring, the only hue in ordinary use |

- **Type:** `system-ui` at 13px on a 20px line, in two weights: 400, and 600 for the heading, aliases, and the main button. Color, not size, sets the hierarchy. The command alone is `ui-monospace`.
- **Space:** multiples of 4px, with 16px at the sides. The popup is 320px wide and as tall as its content; a long list scrolls between the heading and the footer.
- **Shape:** 6px corners, 1px borders.
- **Targets:** rows 40px high, the main button 36px, everything else 32px.
- **Buttons:** at most one filled button in a view. The others are plain text with a wash on hover.
- **Accessibility:** text at 4.5:1 or better, input borders and the focus ring at 3:1 or better, a visible label on every input, results announced by `role="status"`, and nothing said by color alone. It works in forced colors and at 200% zoom, and long aliases and hosts wrap.

### Icon

A white keyhole in an ink tile with a white edge. Without the edge the tile disappears into a dark toolbar. The manifest takes PNG only, at 16, 32, 48, and 128 pixels; the 128 has 16 pixels of transparent padding on each side, as the [store asks](https://developer.chrome.com/docs/webstore/images).

```svg
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">
  <rect x="1" y="1" width="30" height="30" rx="8" fill="#fff" />
  <rect x="3" y="3" width="26" height="26" rx="6" fill="#1a1a1a" />
  <path d="M14 15h4l1.5 9h-7z" fill="#fff" />
  <circle cx="16" cy="13" r="4.5" fill="#fff" />
</svg>
```

## Changes to the contract

These change what [design.md](design.md#changing-accounts) says today, which is to be updated with the implementation:

- The form opens in the popup, or in a window from there, and no longer in a tab.
- Saving no longer asks for site access. The person's own fill never needed it, the prompt would close the popup, and granting a site to agents is a decision of its own, made with the checkbox.
- An account is removed from its row. One that fits no page the person can open is removed at the terminal.
- A fill that succeeds is not reported in words. A failure is, as today.
- The worker keeps how a change ended, in memory and with no secret, until it is shown.

Unchanged: what the host lists and accepts, `extension.save` and the confirmation, that only the extension's own pages can ask for anything, that inputs are emptied when sent and kept nowhere, that no form can be submitted by the browser itself, and that text goes in as text.

## Checked

In ungoogled Chromium 159 on macOS, headless, with a throwaway test: the toolbar popup can go from the list to `account.html` and still read the tab's address, a save completes after the popup that sent it has closed, and `chrome.windows.create` opens the form as a popup window of the size asked for.

Not checked: whether the popup stays open behind the Touch ID dialog, and how the window opens beside a fullscreen browser. The design works either way for the first. The second needs a look by hand.
