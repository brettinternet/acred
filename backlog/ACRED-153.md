---
id: ACRED-153
title: Check acred by hand in Chrome, at the screen, and over SSH
status: todo
type: chore
priority: medium
labels: [human]
created: 2027-01-02T04:12:12Z
updated: 2027-01-02T08:00:53Z
---

What only a person can check: Touch ID, real sites, a real agent, another computer. The work itself is done and its tickets are closed. Each entry names the ticket it came from.

File what is wrong as a bug of its own, `mise exec -- bl new 'What happened' --status todo --body 'Steps, what you saw, what you expected'`, and an agent picks it up. This ticket does not wait for the fix: check the entry again once it lands.

### Setup
Run `mise exec -- task extension:dev` and leave it running: it builds acred and the extension and prints the fake account of http://127.0.0.1:8765. In a second terminal run `bin/acred extension install`. In chrome://extensions turn on Developer mode, press Load unpacked, and choose `bin/extension`.

### Already checked without a person
The real `bw` against a local Vaultwarden: picking items, commands locked and unlocked, a sign-in with a code, a token, import, and export (`docs/design.md`, Verified).

## Acceptance criteria

- [ ] Human: with the signed bundle and bin/extension loaded unpacked in Chrome on macOS, open an account from the popup. (1) Change only its password and approve with Touch ID; it still has its TOTP and fields. (2) Add a site and read the question, which must name that site. (3) Show the password, which must appear after Touch ID. (4) Copy it, paste it elsewhere, and see that it is gone from the clipboard after 45 seconds
- [ ] Human: ACRED-67. With the signed bundle in Chrome on macOS and extension.fill: confirm, sign in from the popup, approving once and declining once
- [ ] Human: ACRED-59. In Chrome on macOS, sign up on a test site and then change the password there, both from the popup
- [ ] Human: ACRED-66. In Chrome on macOS, sign in to the test application from the menu on a site that agents were not allowed on, and once on a site with two accounts
- [ ] Human: ACRED-68. In Chrome on macOS, run task extension:dev, save an account for it, and choose it in the popup on /register and on /login/account. Without clicking in the page, type: the text must go into the next empty input, or into the last one filled if none is empty
- [ ] Human: ACRED-57. On a Mac with the signed bundle and the keychain, change the password of a test account six times in the popup or the terminal UI, show an old one and use it again, each approved with Touch ID. Then give an account 16 secret fields of 4000 characters and change its password (4000 characters) six times: each save works, or is refused with the account unchanged and a message that says what to do
- [ ] Human: ACRED-53. On a Mac with the signed bundle (task cli:build), not over SSH, with acred mcp configured in an agent and a test account: run acred account edit <name> --agents confirm and have the agent sign in. The dialog must name the account and the page. Decline one fill (the agent is told the person declined) and approve the next; a two-page sign-in asks once for each page. Then run acred account edit <name> --agents allow: a dialog must ask to let agents use the account without asking you; approve it
- [ ] Human: ACRED-56. In Chrome on macOS, with an account saved on one host of a website, open the popup on another host and sign in
- [ ] Human: ACRED-60. In Chrome on macOS, turn on two-factor sign-in on a real test account with Scan, and finish with the code that acred fills. Scan once more with the popup opened by Alt+Shift+F, and once from Open in window, without saving
- [ ] Human: ACRED-64. On a Mac with the signed bundle, back up the keychain, restore into the file store, and sign in from there
- [ ] Human: ACRED-79. On a Mac with the signed bundle, export the passwords of a real browser, import them in the settings, approve with Touch ID, and sign in with one from the popup
- [ ] Human: ACRED-76. Export the passwords of a real browser, import them with acred import, sign in with one account, and, from the Bitwarden app's JSON export, with one that has a TOTP secret, then delete the files
- [ ] Human: ACRED-77. Import the file of acred export into a manager other than Bitwarden, sign in with an account that has a TOTP secret, then delete the file
- [ ] Human: ACRED-70. On a Mac with the signed bundle and the keychain, save a token with acred token add, save an account whose command gets it, and have an agent sign in. The token is not in the agent's environment, and the security command finds no item that gives it. An agent with a shell can still make acred run a command with the token, as docs/design.md says under Trust boundaries
- [ ] Human: on a Mac at its own screen, with and without tmux, run acred tui, show a password and copy one, and approve each with Touch ID. Press esc during a question and see the dialog go away. In a checkout of main, run: task cli:build; d=$(mktemp -d); head -c 32 /dev/urandom | base64 > "$d/key"; chmod 600 "$d/key"; export ACRED_STORE=file ACRED_STORE_PATH="$d/vault" ACRED_STORE_KEY_FILE="$d/key"; bin/acred account add check --site https://example.com (a made-up username and password, no TOTP secret); then bin/acred tui. enter, j, y copies: the dialog names the password of the account "check", and the pasted password is gone 45 seconds later. v shows it. v, then y, then esc while the dialog is open says Cancelled. For tmux, from the same shell: tmux -L acred-check new-session bin/acred tui, and afterwards tmux -L acred-check kill-server. If the dialog does not open inside tmux, confirm has to refuse there as over SSH: file that as a bug
- [ ] Human: over SSH from Ghostty, with and without tmux, run acred tui --reveal allow, copy a password and paste it locally, then see that it is gone after 45 seconds
- [ ] Human: ACRED-81. In Chrome on macOS, make the browser fullscreen (ctrl+cmd+F), open the popup, and press "Open in window" on the list and then on an account. Each opens as a fullscreen window of its own, as docs/extension-ui.md says

## Definition of done

