---
id: ACRED-76
title: Import accounts from other password managers
status: in-progress
type: feature
priority: medium
labels: [cli, security]
parent: ACRED-51
blocked_by: [ACRED-53, ACRED-46]
related: [ACRED-63]
files: [internal/importer/, internal/cli/, internal/vault/, docs/, README.md]
created: 2026-12-31T18:42:34Z
updated: 2027-01-01T06:37:43Z
---

Read the file that another password manager exports, show what is in it, and add its logins to acred.

### Intent
A person who starts with acred has their accounts somewhere else, and today types each one again, with its TOTP secret. ACRED-63 makes accounts that take their values from 1Password or Bitwarden at each fill. This item copies the values, for someone who moves to acred or whose manager has no command.

### Decided
- `acred import <file>`, at a terminal only. ACRED-78 and ACRED-79 offer the same operation in the terminal UI and the extension, so reading a file and comparing it with the store are not in the command.
- **Imported accounts are `deny` for agents.** An account that a person adds is `allow` (ACRED-53), but an import can bring hundreds of personal logins at once, a bank's among them, and the MCP server would list them all. `--agents allow` or `--agents confirm` says otherwise for the whole file.
- **Logins only.** Notes, cards, identities, passkeys, and attachments have no place in acred. They are counted and named, never dropped without a word.
- **The format is found from the contents**, not from the name of the file and not from a flag.

| Format | From |
| --- | --- |
| CSV, read by the names of its columns | Chrome, Edge, Brave, Firefox, Apple Passwords, LastPass, KeePassXC |
| Bitwarden JSON, not encrypted | Bitwarden, Vaultwarden, `acred export` (ACRED-77) |
| 1PUX, a ZIP file with `export.data` in JSON | 1Password |

- One reader for every CSV. A column is known by its name, without regard to case. No list of products, and no guess from the order of the columns.

### To check first
From memory, and not tried. Check each against the manager's own documentation or source, and write down here what was found and for which version.
- Chrome: `name,url,username,password,note`. Firefox: `url,username,password,httpRealm,formActionOrigin,…`, with no name. Apple Passwords: `Title,URL,Username,Password,Notes,OTPAuth`. LastPass: `url,username,password,totp,extra,name,grouping,fav`. KeePassXC: `Group,Title,Username,Password,URL,Notes,TOTP,…`.
- Bitwarden: `items[]` with `type` 1 for a login, `login.uris[].uri` and `match`, `login.totp`, and `fields[]` with `type` 0 for text and 1 for hidden. An encrypted export has `encrypted: true`.
- 1PUX: `accounts[].vaults[].items[]`, with the username and password in `details.loginFields` by `designation`, the TOTP secret in a field of `details.sections`, and the sites in `overview.urls`.

### Found so far
- `siteOrigin` and `suggestedAlias` in `internal/cli/site.go` make an origin from a page's URL and a name from an origin. The numbering of a name that is taken was in `askAlias` in `internal/cli/account.go`, and ACRED-46 split it out.
- `totp.Parse` reads a bare secret, and the URI parser beside it reads an `otpauth://` one.
- `Account.Validate` has every rule for an account. Use it, and repeat none of its rules.
- `Service.SaveIf` writes a whole account, and gives its check a summary only. Taking the file's password into an account that exists must read, merge, and write under one lock. ACRED-46 built that as the edit that keeps values, so use it.
- ACRED-52 puts the username where a listing has it, so that finding the account that a login matches needs no secret.

### Requirements
- **Before anything is written**, show for each login its name, username, and sites, and which it is:
  - *new*: added after one question for all of them, `Add 42 accounts? y/n`.
  - *already here*: an account with the same username on one of its sites has the same password and TOTP secret. Left alone.
  - *different*: there is such an account and a value is not the same. Say which value, never the value. Ask for each, and keep the one that is here by default.
  - *skipped*: with the reason.
- Taking a *different* one changes the password and the TOTP secret, and only those that the file has. The name, the sites, the named fields, and the setting for agents stay. An account whose password comes from a command counts as already here.
- The name comes from the title in the file, made to fit the rules, or else from the site. One that is taken gets a number.
- Several sites of one login go to one account. A site that acred refuses, such as one of a mobile application or a pattern, is left out and listed. A login with none left is skipped. `http` sites need `--allow-http`, as in `account add`.
- A TOTP secret that acred cannot use, such as Steam's, is left out and listed, and the rest of the login is added.
- Bitwarden's text and hidden fields become named fields where the name is allowed. All of them are secret, since agents can list the others. The rest are listed.
- The same login twice in the file is added once.
- An encrypted export, and a file in no known format, are refused with what to export instead. A backup of acred names `acred restore`.
- The file is only read, and `acred import <(bw export --format json --raw)` works, so that nothing need be on disk. 1PUX may ask for a file. From a ZIP file only `export.data` is read. There is a limit on what is decoded, checked while it is decoded.
- Stopping halfway leaves whole accounts, and importing the same file again adds only the rest.
- At the end: how many were added, changed, already here, and skipped, and that the file holds every password in the clear and should be deleted. acred does not delete it: that is the person's file, and deleting does not erase.
- Text from the file is escaped before it is printed. No value from it is in an error, not even in one about a line that could not be read, which gives the line's number.
- `created_via` is `cli`. The file cannot set a command, whatever it holds.
- It is refused without a terminal, and so is `--json`. The MCP server cannot import.
- If ACRED-58 is done, an import is one entry in the activity, with the number of accounts and no names, and not a save for each. If it is not, ACRED-58 adds that.
- README has the steps for each manager in a line each.

### Tests
- One made-up file per format: the accounts that result, with several sites, a TOTP secret, a field, quotes and line breaks in a password, and what was skipped.
- After an import, `list_accounts` gives none of the accounts, and an agent that names one is refused.
- An account that differs is as it was when the answer is no. When it is yes, its named fields, sites, command for the username, and setting for agents are as they were.
- A second import of the same file adds nothing.
- A broken file with a password in the broken line: the password is in no output. A small ZIP file that unpacks to more than the limit is refused.

### Out of scope
Encrypted exports, KDBX files, reading another manager's or a browser's own database, notes, choosing logins one by one (ACRED-78), and keeping the two in step.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] acred import adds the logins of a CSV export of Chrome, Firefox, Apple Passwords, LastPass, and KeePassXC, a Bitwarden JSON export, and a 1Password 1PUX export, without being told which it is
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 ./internal/cli -run '^TestImportOfEachFormat$'
- [x] What will be added, is already here, differs, or is skipped is shown before anything is written, and everything of the file that is left out is listed with the reason
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 ./internal/cli ./internal/importer -run '^(TestImportOfEachFormat|TestImportListsWhatIsNotTaken|TestImportRefusals|TestSpoiledFilesAreRefusedWithoutTheirValues|TestLineOfAnotherLengthIsSkippedByNumber)$'
- [x] No account that is here is changed without a yes for that account, and one that is changed keeps its name, sites, named fields, and setting for agents
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 ./internal/cli -run '^(TestImportChangesAnAccountOnlyOnItsYes|TestImportResumes)$'
- [x] Imported accounts are set to deny for agents unless --agents says otherwise, and the MCP server neither lists nor fills them
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 ./internal/cli -run '^TestImportedAccountsAreDeniedToAgents$'
- [x] Importing the same file again adds nothing
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 ./internal/cli -run '^(TestImportOfEachFormat|TestImportResumes|TestImportChangesAnAccountOnlyOnItsYes)$'
- [x] No password, TOTP secret, or other value of the file is in any output or error, and the end says that the file still holds them
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -count=1 ./internal/cli ./internal/importer -run 'TestImport|TestSpoiled|TestLineOfAnotherLength'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 43283bc20373: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 43283bc20373: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-[^-]|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 6edca2867879: task check:format # Read the diff of docs/design.md against the code after the check fixes: CR, unread column names, duplicate columns, merged sites, 1Password values, unknown field type, recycle bin, unreadable account; README and help unchanged
