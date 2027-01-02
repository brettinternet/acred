# acred design

acred is a local Go CLI that fills and submits saved credentials and TOTP codes in Chrome. A thin Model Context Protocol (MCP) server exposes the same actions to coding agents. Once an account is configured and the OS permits access, sign-in requires no keyboard shortcut or separate vault unlock, and no browser extension unless the browser to fill has [no debugging port](#browser-extension).

Everything stays on the machine: secrets live in the operating system's secret store, or in [encrypted files](#file-store) if the user chooses, and leave the machine only in a [backup](#backup) or an [export](#export) that the user makes. The browser is reached over loopback, and acred talks to no network service.

## How it works

The agent drives navigation through its own browser tool, such as Chrome DevTools MCP or Playwright MCP, headed or headless. acred connects independently to the same browser over the Chrome DevTools Protocol (CDP). acred does not launch, wrap, or depend on any particular browser tool.

1. A developer registers an account name, its allowed login origins, and credentials through the local CLI.
2. The agent opens the sign-in page and asks acred to fill, naming an account or leaving acred to find the one that fits.
3. acred finds the tab, checks the page origin, and identifies the fields and the submit control before retrieving the credentials. It enters them, submits the form, and returns once the secrets have left the page.
4. acred [follows the sign-in](#following-a-sign-in) to a page that asks for the password or a code, checks the destination again, and fills it the same way, generating a code locally.
5. The agent verifies the result.

Checking each page as a fill of its own handles redirects and multi-page sign-ins without site-specific login scripts in acred.

## Browser binding

acred fills in exactly one browser. By default that is the one using the profile directory `.acred/profile` under the working directory. One of these, or the same key in the [configuration file](#configuration), selects another:

- `--cdp-endpoint` or `ACRED_CDP_ENDPOINT`: a loopback endpoint such as `http://127.0.0.1:9222`.
- `--user-data-dir` or `ACRED_USER_DATA_DIR`: a browser profile directory.
- `--extension` or `ACRED_EXTENSION`: the name of the [acred extension](#browser-extension) in a running browser, reached without a debugging port.

A flag overrides every variable, so a checked-in `--user-data-dir` still holds in a shell that exports an endpoint, and any variable overrides the keys of the file. Two flags, two variables with no flag, or two keys in the file is a usage error. An empty variable counts as unset; an empty flag is a usage error. acred never scans ports and never falls back to another browser.

An endpoint is an `http` URL, or a `ws` WebSocket debugger URL, without user info. Its host must be `localhost`, an address in `127.0.0.0/8`, or `[::1]` (or one of these mapped into IPv6), in the standard spelling; anything else is refused before a connection is made. `localhost` is not resolved but dialled as `127.0.0.1`, then `::1`. For an `http` endpoint acred reads `webSocketDebuggerUrl` from `<endpoint>/json/version`, following no redirect and using no proxy, and holds that URL to the same rules. `acred mcp` checks the endpoint's form and host at startup and connects on each call.

A profile directory works as a rendezvous. Whoever starts the browser passes `--user-data-dir=<dir>` and `--remote-debugging-port=0`, and the browser writes the chosen port and a per-launch GUID to `<dir>/DevToolsActivePort`. acred reads that file and connects to exactly that endpoint. A browser can leave the file behind when it exits. Because the browser rejects a WebSocket path with the wrong GUID, a stale file fails to connect instead of reaching another browser that later reused the port.

A later browser refuses a `ws` endpoint in the same way if the endpoint includes the GUID. An `http` endpoint has no such protection: it reaches whatever listens there, including another browser that later took the port. acred writes no `.acred/` for either.

A relative directory resolves against the working directory, which is how the browser tools resolve theirs. With the default, acred needs no flags and one checked-in configuration works unchanged in every checkout:

```json
{
    "mcpServers": {
        "chrome-devtools": {
            "command": "bunx",
            "args": [
                "chrome-devtools-mcp@latest",
                "--userDataDir=.acred/profile",
                "--chromeArg=--remote-debugging-port=0"
            ]
        },
        "acred": { "command": "acred", "args": ["mcp"] }
    }
}
```

Playwright MCP has no flag for browser arguments, so the port goes in its configuration file:

```json
{
    "mcpServers": {
        "playwright": {
            "command": "bunx",
            "args": [
                "@playwright/mcp@latest",
                "--headless",
                "--user-data-dir=.acred/profile",
                "--config=playwright-mcp.json"
            ]
        }
    }
}
```

```json
{ "browser": { "launchOptions": { "args": ["--remote-debugging-port=0"] } } }
```

The default depends on the harness starting both servers in the workspace directory. Any tool that can start a Chromium browser with those two flags, or attach to one started by hand, fits the same contract.

When acred uses the default it writes `.acred/.gitignore`, containing `*`, so the profile cannot be committed. `acred mcp` does this at startup, before the first fill. The profile holds live session cookies, so keep it out of build contexts and archives as well.

## Workspaces and shared sessions

How browsers map to agents is the user's choice. The default gives every directory its own browser; the variables aim any number of agents at one.

One browser per workspace, the default:

- Each Git worktree has its own `.acred/profile`, and therefore its own browser process, cookie jar, and debugging port. Nothing is allocated or registered, and removing the worktree removes the profile. A new worktree starts signed out, and signing it in is what acred is for.
- Development servers that use a different port or hostname per worktree are matched by loopback origin patterns, described under accounts.
- Two agents started in the same directory share one profile, and the second browser fails to start on the profile lock. Give one of them its own directory.

One shared browser:

- Set `ACRED_USER_DATA_DIR` or `ACRED_CDP_ENDPOINT` once in the environment, and every acred process targets that browser, for example a long-lived session that stays signed in.
- Agents then share tabs and cookies. When two of them have a tab on the same origin, tab selection refuses until the caller names a target.

In both arrangements accounts belong to the user, so one registration serves every workspace, and the TOTP queue below keeps concurrent sign-ins to one account from colliding.

## Tab and account selection

The account already says where it may be filled, so acred usually needs no tab identifier: it fills the one tab in the bound browser whose top-level origin [fits the account](#one-account-across-a-website). Focus is never consulted.

If no tab matches, or more than one does, acred refuses and lists the candidates by CDP target ID and redacted URL. A person is shown an `http` or `https` URL as its origin and path, without its query, fragment, or user info, where a form submitted by GET leaves a password or code, and any other URL, such as `view-source:`, `data:`, or `file:`, by its scheme alone. A URL whose path has a bad escape is shown by its origin. A page chooses its own path with `history.pushState`, and could put a sentence there for an agent to read. So an agent, which is `acred fill` and `acred mcp`, is given the path only as far as it is words of ASCII letters and digits, each followed by at most one of `/`, `-`, `_`, and `.`: at most three words of at most 16 characters each, and then `…` if any of the path was left out. `/login` and `/signup` stay apart, and a few words can still be read. Tabs whose addresses then look the same to an agent differ by target ID. The [terminal UI](tui.md#filling) and the [extension](#filling-as-a-person) serve a person, who chooses a tab by its whole address. The host name is given whole: it belongs to the site, and a page cannot change it to another site's. Titles are left out, because Chrome makes one from the URL of a page that sets none and keeps it after the URL changes, so no rule can tell that it holds no secret. The caller then retries with an explicit target ID. CDP target IDs are the only identifier two CDP clients share. acred accepts either a page target or a tab target; the tab target stays stable across navigations.

A tab on one of the account's sites comes before one on [another host of its website](#one-account-across-a-website), where that may be filled, and with no tab on a site, an agent's fill can take one that it has to ask about.

The account is optional too. Without a name acred matches every open tab, or only the target, against the sites of every saved account, using metadata alone, and continues only if there is exactly one pair of tab and account among those that fit best: on a site of the account, else on [another host of its website](#one-account-across-a-website), and for an agent else where it may ask. None is `no_matching_account`, listing the open tabs, and several are `ambiguous_account`, listing the name and tab of each pair, redacted as above. Leaving the name out never widens where an account may be filled: the origin is checked inside the page as with a name, and the result names the account used, unless an agent [may no longer use it](#an-account-that-changes-during-a-fill) by then. The fields asked for do not narrow the choice.

Browser tools expose target IDs only indirectly, which is why the ID is the fallback and not the default. Chrome DevTools MCP reports the tab target through `get_tab_id` when started with `--experimentalInteropTools`, a hidden flag that may change. Playwright MCP can return the current page's target through a CDP session in `browser_run_code_unsafe`.

## Fill and submit

One fill runs entirely inside a single private script realm bound to the page's current document. Over CDP that is an isolated world, the mechanism extension content scripts use.

1. Open a realm in the target's main frame, or, where it has nothing to fill, go on in one of its [frames](#frames).
2. Read `self.origin` in the realm and require it to [fit the account](#one-account-across-a-website).
3. Locate the fields and the submit control. The elements stay in the realm.
4. If a code is to be filled, reserve one.
5. Check that the same fields are still in place, since the page may have changed while waiting for a code. Only then set each field with the native value setter, dispatching `input` and `change`. The secret is read after this check, or before step 4 when a username or password is filled along with the code, so that a command that fails spends no code, and then the fields are checked before a code is reserved as well. Either way nothing is put in the page until the wait is over.
6. Submit, unless the page already submitted itself when the last field was filled.
7. Wait until the secret has left the page: the document was replaced, or the page removed or emptied the secret fields. After a few seconds, clear the secret fields that still hold it.

The browser destroys the realm when the frame loads a new document. Before step 6 that is a failure, so a navigation at any earlier point stops the fill, and the secret can only reach the document whose origin was checked and the element that was chosen. From step 6 on it is the expected outcome, including when the page submitted itself. acred addresses the realm by an object handle and never by its numeric context ID. Chrome reuses those numbers across processes, so a call by number can run in the next document, on another origin. Typing through `Input.insertText` was rejected because it targets whatever holds focus, which the page can move.

A page that signs in by script as the password is written, without a `submit` event, shows it by removing or emptying the field. Before acred submits, a password input that is gone does not show it if another input now holds the password, or a new password input stands in its place: the page only replaced its input. acred then clears every input that holds the password and refuses, with `no_field`, or with `no_submit_control` if the page did it while acred waited for the submit button. An input that acred did not write and that already held the same text, as when a weak password is also the username or the person typed it, does not count and is not cleared. Not caught: an input replaced after the values were written, in a fill that does not submit; one replaced after the submit; and a code input that is replaced.

A fill that signs in submits by default, because that lets acred return with no secret left on the page for the agent's next snapshot to pick up. A fill of listed fields (`--only`) does not, because the caller may be filling part of a larger form. `--submit` and `--no-submit`, or `submit` over MCP, override either default. A fill that succeeds without submitting leaves its values in the page for the caller to submit; for a fill that fails, see [Cleanup](#cleanup). Clearing can race a single-page application that reads the field late in a slow submission; such a site is filled with submit off.

An open JavaScript dialog stops the page from answering, including one the page raises in response to the submit, such as an alert about a wrong password. Every call therefore has a deadline of 5 seconds. Past it acred fails with `page_unresponsive`. [Cleanup](#cleanup) says what it clears then.

A failed fill says what became of the form and of its values. `page_unresponsive` and a [lost connection](#transport) state in `details.submitted` whether the form was submitted, and their messages say what is left in the page: that the secret fields were cleared, if the page confirmed it, that the values may still be in it, or that nothing secret was put there. Once the form is known to have been submitted, the message says that it was. From the press of the button until the page answers or has gone, acred does not know, since the browser or a dialog may hold the form: `details.submitted` is left out, and the message says that the form may have been submitted. Any other failure from the press on, such as a script that threw, says the same of the form, with `details.submitted` where it has a code and that is known. The exceptions are `submit_blocked`, which says that the browser blocked it, and an [unconfirmed passkey sign-in](#signing-in-with-one), which says nothing else of the page.

Page scripts cannot see or tamper with the realm, but they do see the resulting field values. The `input`, `change`, and `click` events acred dispatches are untrusted (`isTrusted` is false), while the `submit` event the browser fires in response is trusted. The rare site that requires trusted input is out of scope.

## Field detection

acred fills the main frame, including open shadow roots, or else [a frame](#frames) directly in it, and considers only visible, enabled inputs. The fields are `username`, `password`, and `totp`, the code, an account's [further fields](#further-fields), which are claimed before the others are looked for, and, only when listed, [`new-password`](#registration). `passkey` and `new-passkey`, which are in no input, [sign in with a passkey](#signing-in-with-one) and [register one](#registering) instead.

### Frames

Some pages show their sign-in form in a frame that another site serves, such as an identity provider's inside an application's page. acred looks at the main frame first, and what it has is filled as above, whatever the frames hold. Only where it has none of the fields wanted does acred look at the frames.

A frame is filled only if all of these hold. It is directly in the main frame. The main frame shows it. Both its own origin and the page's are [origins of the account](#one-account-across-a-website), exactly, for a person too: the wider rule of a website is for the page whose address a person sees. So a real sign-in page that another site puts in a frame gets nothing, and nor does another site's frame on the account's page. The page's origin alone selects the tab and the account. A frame of the page's own origin is filled by the same rule, which it meets whenever the page does. Only a frame whose own address is `http` or `https` is filled: not `about:srcdoc`, `about:blank`, `data:`, or `blob:`, whatever origin it took from the document that made it.

Where a fill asks the person, by [an account's setting](#what-agents-may-do-with-an-account) or by [`extension.fill`](#asking-before-a-fill), and the frame's origin is not the page's, the question names both, since the password goes to the frame's site: `let an agent sign in to https://app.example with the account "work", in a frame of https://id.example`. One approval covers that pair. After the yes, acred looks at the frame again, its fields and that the page still shows it, before it reads the secret.

Every check of a fill holds in the frame: the origin is read inside the frame's realm, the fields are checked before the secret is read, and the submit waits for the secret to leave. The frame is also required to be shown when it is picked for a page of the sign-in and again before each write. A sign-in is [followed](#following-a-sign-in) in the frame as in a page, and a frame that leaves for another origin gets nothing. A later page in a frame is not filled before it has loaded, or 5 seconds have passed. Where the frame that was filled then shows another site, the sign-in ends `other_site`, and an error page, as after a lost connection, ends it `failed`; the extension cannot tell an error page in a frame from a frame it has no access to, and ends `no_access`. The result has the page's origin in `origin` and, in `frame`, that of the frame that got the password, or with none given the one written to last, where that is another origin than its page's.

Fields in more than one such frame are `ambiguous_field`, and `details.frames` lists their origins. Where no frame is filled, the refusal is the main frame's `no_field`, with the origins of shown frames that are not the account's in `details.frames`, or, with the extension, advice to allow the site of a shown frame whose address is on a site that was not.

Not filled: a frame within a frame; a frame in a shadow root, which a browser does not number among the page's frames; a sandboxed frame without `allow-same-origin`, which has no origin; a frame with no address of its own; `object`, `embed`, and `frameset` frames; and [registration](#registration) and [passkeys](#passkeys) in any frame.

Each frame gets 1 second to answer, so that one that hangs, as an advertisement may, is passed over. Over CDP the others are filled all the same, unless the one that hangs is of the page's own site: it shares the page's process, and the fill is `page_unresponsive`. The extension lists the frames in one call, which a hung frame holds up, so there no frame of such a page is filled.

Shown means that a person could see and reach the frame element, as far as acred looks: it is more than a pixel each way, on the screen too, with transforms counted, and is on the page; neither it nor anything around it is `visibility: hidden`, `display: none`, of opacity 0, `aria-hidden`, or `inert`, or clipped to nothing by `overflow`, `clip`, or a `clip-path` inset, circle, or polygon of no size. `filter` and `mask` are not looked at. **That list is not all there is: a page can hide a frame in other ways, and acred cannot tell that a frame is not covered, or all but transparent.** It looks again after every wait, as the last thing before it writes; the moment between that look and the write cannot be closed from outside the page. Both origins are the account's, and a frame of another origin keeps its fields from the page around it, so what a page that hides a frame gains is a sign-in to the frame's site that the person does not see, and could then get their clicks into, and not the password.

The two transports reach frames differently. Over CDP a frame of another site runs in a process of its own and is a target of its own, and the page's frame tree leaves it out, so acred finds it by attaching to it. The extension can run its script only in a frame whose site the person allowed, besides the page's: the access that a click on the toolbar button gives does not reach a frame of another origin. To allow a frame's site, open a page of that site and allow it there. For an agent, a frame is reached only while both its site and the page's are allowed.

The password field is the one `input[type=password]` that is not `autocomplete="new-password"` and is not a code. A password input is a code, and never receives the password, if it is marked `autocomplete="one-time-code"`, or if it is not marked `current-password` and its name, ID, label, or placeholder says `otp`, `totp`, `2fa`, or `mfa` as a word of its own, camel case, `_`, and `-` separating words, so a `rootpassword` input is still a password. The username field is the text or email field that precedes the password in the same form, if one is visible. But it is the input marked `autocomplete="username"`, for every client, when the password is in a `form` element, exactly one input of that form that a person [can see](#filling-as-a-person), of any type, is so marked, and that one is a text, email, or tel input, neither a code nor a further field's, before the password with no password input between them. With no password field the username field is a single username candidate: an email field, or a text field whose autocomplete, name, or label marks it as a username; a lone search box is not one. Passwords are only ever written to password inputs; secret further fields follow [their own rule](#what-a-further-field-may-take).

The code field is an `autocomplete="one-time-code"` field, or failing that a masked code or a single short text or numeric field whose name or label looks like a code, or a row of single-character boxes matching the code length. A single-character box is never filled on its own, and a field named for a postal, promotion, card, or similar code, or for a captcha, is not a candidate, nor by its name or label is one marked `autocomplete="username"` or `email`. Beside a password field or a username candidate only an unmistakable code field counts: `autocomplete="one-time-code"`, a name or label containing `otp`, `2fa`, or `mfa`, or a row of boxes. The broader match on `code` and `token` applies only to a page with neither. When signing in, a field or row whose own name or label, or the label of its fieldset or group, says invite, company, postal, promotion, or similar is not a code either, unless it is marked `one-time-code` or also says `otp`, `2fa`, or `mfa`.

Without a list of fields a fill signs in. It fills whichever of the three the page shows, with the matching further fields, including a password and a code on one form, and the username alone on the first step of an identifier-first flow. It never fills a new password, and refuses with `no_field`, saying the page asks for a new password, in two cases: the page has a password or text input marked `autocomplete="new-password"` and no current password field; or the form of a field it would fill holds such an input, even one that is disabled, read-only, or not shown. Fields outside any form count as one group, in which only a shown new-password input counts, since a single-page application may keep a hidden sign-up view around. This also refuses change-password and reset forms, where `--only password` fills the current password. For a [person's fill](#filling-as-a-person), one or two password inputs without a mark also count as setting a new password, if they follow, in its form, a password input marked `current-password`, and the first of them does not say it repeats a password, as a [confirmation does](#registration). So does a single one that asks for something else, such as a PIN. With them the form is refused and retried like one whose new inputs are marked, which fills the marked input alone. A person's fill of a list with `password` fills that input too. An agent's fill, and a list without `password`, count none of them as new. The refusal says what to fill instead, without submitting, in its message and in `details.retry`, such as `{"only": ["username", "new-password"], "submit": false}`. For a page with no current password field that is `new-password`; otherwise it is the fields that signing in would have filled. Either way `username` is listed only if the account has one and a [person's fill](#registration) has a marked input to take it, and for an agent only if the recommended call also puts it into a marked input; if that leaves nothing to list, there is no `retry`. Where one input is marked `new-password` and a password input not marked `current-password` follows it, that one is not taken for the current password, and there is no `retry`; if the second of the two says it repeats a password, they are a new password and its confirmation, which a person's fill takes as such. A sign-in that [a person starts](#filling-as-a-person) follows `retry` by itself; a fill of listed fields is refused. A separate sign-in form that shows its password field still signs in beside a sign-up form. A sign-up page that marks no input `new-password` cannot be told from a sign-in page, and is filled as one.

A code field in another form than the password field is left alone. With no password field, a code field, even one that only says `code` or `token`, in another form than the only username candidate is `ambiguous_field`, and so, for an account with TOTP, is a lone field that reads as either, such as one labelled "Login code". The caller names the field it wants. A password field for an account without a password is `no_value`. A username or code field for an account without that value is left alone if anything else can be filled, and is `no_value` otherwise.

With `--only`, or `only` over MCP, acred fills exactly the fields listed, or nothing: a field the account has no value for is `no_value`, and one missing from the page is `no_field`. A listed code may use the broader match on any page.

### Registration

`new-password` writes the account's password into the inputs that set one. It is filled only when listed, as in `--only username,new-password`; signing in never fills it. Listing it with `password` is a usage error, since both are the same stored value, and an account without a password is `no_value`. The result and the errors name it as the caller did.

It matches one or two inputs marked `autocomplete="new-password"` in one form, the second being the confirmation. If none is marked, it matches one or two password inputs in one form that are not marked `current-password`, so a form with a single password input matches. Two unmarked inputs are a pair only with no text or email input between them, which would suggest a sign-in and a registration that share no form element. A code, by the rules above, is never one of them. A `username` listed with it is located relative to the first of them, as it is to the password when signing in, the [marked input](#detection) included. Without that one, a field marked, typed, or named as a username is preferred to another text field, such as a full name, between them. So a change-password form that marks its current password and both new ones fills the two new ones.

A [person's fill](#filling-as-a-person) differs in two ways. It takes two inputs as a pair also when one is marked and the other is not, if the second says it repeats a password, in the words below or as `password2` does. And it writes the username only into an input that the site marks `autocomplete="username"`, and only if exactly one input of the password's form that a person [can see](#filling-as-a-person) is so marked. Otherwise the username goes nowhere and the person types it: names, IDs, labels, input types, and `autocomplete="email"` say too little to tell the person's own address from another's, such as one to invite a friend. Signing in finds the username [as before](#detection).

Zero candidates is `no_field`. More than two, or candidates in several forms, is `ambiguous_field`, as for a change-password form with three unmarked inputs. So is a form that marks one input and holds another that is neither marked nor `current-password`, which may be the confirmation or the current password. So is a single match beside another text or password input anywhere on the page, not marked `current-password`, whose name, ID, label, or placeholder says it repeats a password, in English, German, French, or Spanish: by using confirm, repeat, retype, re-enter, again, or verify, or a word for one of these in the other languages, such as "bestätigen", "wiederholen", "erneut", "confirmer", "à nouveau", "confirmar", "repetir", or "de nuevo", as a whole word, either beside a word for a password, as in "Confirm password" or "Mot de passe (confirmation)", or by itself. The two may be written together, as in "Passwortwiederholung", `confirmarcontrasena`, `confirmarclave`, `repassword`, or `passconf`. "Clave" counts as a password, and word order tells it from a code: "confirmación de clave" repeats a password, and "clave de confirmación" or "clave de verificación", with or without the "de", does not. Nor does a "clave" in a text that also says "código", "producto", or "licencia". "Verificación", "repetición", and "reingreso", and beside "mot de passe", "contraseña", or "clave" also "vérification" and "répétition", count beside a word for a password as the first word of the text, as in "Verificación de contraseña"; "verificación" and "vérification" also elsewhere, where every other word is known, as in `passwordVerificacion`. "Pass" beside a word that is not English may be a passport, and counts only where every other word is known. Wording that acred does not know, such as `txtrepetircontrasena` or `repeticioncontrasena`, is not recognized: the new password is then filled, and a confirmation shown as text stays empty. acred also refuses with `no_field`:

- when the form holds a marked input, or a password input that is neither `current-password` nor a code, that cannot be filled, such as a disabled or hidden confirmation, rather than fill half a pair or take another input for it;
- when a marked input shows what is typed, being a text input;
- before filling anything or reserving a code, when an input's `maxlength` is shorter than the password, so that the site does not register another password than the one stored. The message states the limit; save the account with a shorter password.

Pages also change as they are filled. acred checks each input's type and marking again before writing to it. Once the values are written it waits two frames, or 50 ms where none is drawn, and checks again, and once more just before a submit. Until acred submits, a page that submitted by itself is one that fired a `submit` event, or one left with no new password input and no input holding the password; emptied or replaced fields alone do not show it. Otherwise it clears the secret fields, and every input that holds the password, and refuses if a fresh detection no longer finds the same fields, as when a confirmation is added or revealed or an input starts to show what is typed, or if an input no longer holds the password, as when a page drops symbols. The message offers a retry when a second call would fill the fields now there, and says so if the page puts the password back once cleared.

Not caught: a change that comes later than these checks, which without a submit means after the two frames; what a page does once it has submitted, by itself or by acred's click, such as moving the password to another input; and a site that alters or rejects the password after it is submitted.

The submit control is the form's default button, meaning the first submit button of the form that owns the fields, enabled or not. acred clicks it, as the browser does when Enter is pressed in a field. Many forms keep that button disabled until the fields have values, so acred waits briefly after filling for it to be enabled. If it stays disabled, acred clears the secret fields and refuses with `no_submit_control`, except in a [person's fill](#filling-as-a-person), which leaves them. It never moves on to a later button, which is often a different way to sign in. A form with no submit button is submitted directly. Fields outside any form have no submit control that can be chosen without guessing, so acred refuses with `no_submit_control` before reading a secret, and the caller may retry with submit off.

Browser validation can stop the submit, for example on an unchecked required checkbox. acred does not judge this at the click: a replaced document, or secret fields that are removed or emptied, is a successful submit whatever validation did. Only if the secret is still in the page when the wait ends does acred refuse with `submit_blocked`, and only if it saw no `submit` event, neither the form (`novalidate`) nor its default button (`formnovalidate`) turns validation off, and the form is invalid both just before the click and then, so a page that reveals its next required field in the same form is not refused. It clears the secret fields; the username stays. An identifier-only step has no secret, so acred waits only while those conditions hold and the username is still in its field, and counts a page that does not answer this check, as with a dialog open, as submitted, but not a [lost connection](#transport). On that step a page that prevented the click is also taken to submit by script.

`submit_blocked` reports what acred observed, not that nothing was sent. A page script may send the values itself, which acred cannot see: a sign-in by script that leaves the password in its field past the wait, in a form that was already invalid at the click (for example by a required field hidden in it from the start), is also reported as `submit_blocked`. On an identifier-only step the reverse case goes unnoticed: a page that prevents the click and then calls `requestSubmit()` on an invalid form is reported as submitted.

The fields must still be the same ones when the secret is about to be filled, or acred refuses with `no_field`. Zero or several candidates is a refusal that reports what was found, never a guess. The fields need to share one form only when submitting. The result names the account ([with one exception](#an-account-that-changes-during-a-fill)) and states which fields were filled and whether the form was submitted, so the agent knows which step it is on.

#### Cleanup

A fill that does not end without an error, because it is refused, a script fails, or a call is cancelled or times out, clears the secrets it wrote before returning, whether or not it was to submit, except as the next paragraph says. It empties the inputs it wrote a password, secret further field, or code to, and other inputs that hold a copy. Once a box of a split code that it wrote is gone, it also empties the new, visible one-character inputs that hold one of the code's digits; a page that keeps a code's digits some other way keeps them. A field acred had not reached keeps what the person typed in it, unless the page replaces that field and the new one holds the password, the secret, or the code, or is a one-character input with one of its digits, which cannot be told from a copy. A fill that does not submit and ends without an error leaves its values.

The exception is a page that stops answering (`page_unresponsive`). In a fill that was to submit, acred then clears nothing, at whatever step, since the page may still be signing in, so it may keep the values. A fill that was not to submit clears, unless the page has fired a `submit` event of its own, since it may be sending them. A page that sends them by script without that event, once it answers again, may find them cleared.

A caller that cancels clears even after a submit, and a click that acred has still to make is then not made. A page that has navigated no longer has the values. One that acred cannot reach, because it does not answer the clearing either (as with a dialog open), the browser connection is lost, or its site was revoked, may keep them.

Over the [extension](#browser-extension), the native host clears too, without asking the client, which may be dead or stopped. It does so for every realm that a fill was sent to and that its client has not closed: when the client's connection closes, and, for all of them, when SIGINT, SIGTERM, or SIGHUP stops the host. It has the page clear the realm, waits up to 5 seconds for the answer, and closes the realm. This counts as a cancel, so a fill that had submitted is cleared too, and so is one to submit whose page is not answering, and a fill that reaches the page after its clearing writes nothing. Over CDP there is no host, and an acred that is killed clears nothing.

A client closes its realm as the last step of a fill, and the host leaves a realm closed that way as it is. A fill has reported nothing before that close, so a client that goes after the fill's last call and before the close has the realm cleared, whether or not the fill would have ended well; after a submit there is normally nothing left to clear, and a fill without submit loses its values. The same holds for a host that a signal stops in that moment, although the fill may still report success. A client that is stopped but not gone, with its host running, keeps its realm and its values until it goes on or goes.

A stopped host gives up its socket at once, so that another can take the name, fails every call in flight, and passes on nothing further from any client. It ends once it has cleared, and after 10 seconds at the latest, whatever it is still waiting for; a further signal changes nothing. A host whose browser has closed the connection, which is how the browser stops it, waits for no page and clears nothing, as does one that is killed.

### Following a sign-in

A fill without `--only` that submits signs in through all the pages of a sign-in, such as a username page, then a password page, then a code page. A fill with `--only` or `--no-submit` is one step, and so is a passkey.

After a submit acred stops at once if the account has nothing left to give. Otherwise it waits for the next page to load, and looks on the same tab for a next step for up to 5 seconds, in a new document or in the same one where the page swaps its fields by script. A next step asks for something that was not given yet; once a password or code was given, it has to be such a secret, so that a newsletter form is left alone, and a code has to be [asked for as a sign-in's](#a-code-after-a-secret). A username may be filled again beside a password. A page that shows only the fields just submitted is not one, and neither is a form that asks for a new password. Each step is a fill of its own: the origin is checked again against the same account, and nothing is remembered from the last page. A person does not see a later page before it is filled, so one on an origin not yet filled has to be a site [an agent may have](#one-account-across-a-website), or the sign-in ends with `other_site` and the next click goes on.

#### A code after a secret

Once a password or code was given, a code goes only into a page that looks, by these rules, like one that asks for the code of a sign-in:

- by itself: `autocomplete="one-time-code"`, or a masked code as [detection](#detection) has it;
- by its own text: verification, authenticator or authentication, one-time, two-factor or two-step, 2fa, mfa, or otp;
- digit boxes, and an input that is only called a code or a security code: only if the form or the headings of the page use one of those words as well. Length and `inputmode` decide nothing alone;
- never: an input whose `autocomplete` names something else (`cc-*`, `postal-code`, and any other token than `on`, `off`, and `one-time-code`), a form that has another visible text input that acred does not fill, such as a card number, and an input whose name or label, or, where it is not marked `one-time-code`, a heading of the page, says card, CVV, CVC, CSC, captcha, or human, or another word by which [detection](#detection) knows some other code, such as postal or gift.

The rules read words and markup, so a page that asks for another code in the same words gets one too, such as a phone verification on a sign-up, or a field called "Code" under a heading that has one of the words by chance. That costs one code, used once, typed into the account's own site.

A page that fails the rule ends the sign-in as `done`, and the next click fills it by the rules of a first step. The first code of a TOTP enrolment that follows a sign-in passes the rule: acred cannot tell it from a sign-in's.

A page that opens in another tab, such as that of a form with `target="_blank"`, is not followed, and one that the browser blocked as a popup was sent nothing although the result has `submitted`.

**A password, code, or secret further field is submitted at most once.** A page that asks for one again may have refused it, and another try can lock the account, so the sign-in ends there. A page that shows the form for a moment before it goes on is waited for first, but a slow one can still be taken for a refusal. A later page whose server is slow to answer is waited for, within the time the sign-in has.

No step after the first begins to write later than 55 seconds after the call began, and a TOTP turn that comes later is not reserved, which keeps a call within the 60 seconds that MCP clients wait. For a person whose fill was [asked about](#asking-before-a-fill), the time starts at the approval.

A refusal of the first step is a failure, as of any fill. Once a step was submitted, what follows does not make the fill one: the result has `filled`, every field given on any page, `submitted`, of the last step, `steps`, how many pages were filled and sent, may have been sent, or were left to the person, `advice`, how it ended and what to do where that needs saying, and `ended`:

| `ended`         | Why the sign-in stopped                                                 |
| --------------- | ----------------------------------------------------------------------- |
| `done`          | the account has nothing left to give, or no further step showed         |
| `asked_again`   | a page asks again for `asked_for`, which was submitted already          |
| `other_site`    | the next page is not on the account's sites, and got nothing            |
| `unclear`       | acred would have to choose between fields of the next page              |
| `no_access`     | the [extension](#browser-extension) has no access to what is shown now  |
| `out_of_time`   | the 55 seconds passed                                                   |
| `not_submitted` | a step was left to the person to submit                                 |
| `failed`        | any other refusal of a later step, whose code and message are `refusal` |

`done` does not say that the site accepted the sign-in. After it, as after `asked_again`, and after `out_of_time` once a password or code was filled, look at the page before another try, which could lock the account. A lost connection, or the browser's own error page, is `failed`: what was submitted may have arrived. The page that follows the last code is waited for to see this. Two cases differ. The extension cannot tell an error page from a page of another site where it has no access, so that is `no_access`, with the same advice. An account with no code is not looked at again once its password is submitted, so as not to take longer, and a connection lost then is not seen: it is `done`.

A later page whose submit [was blocked](#detection) was sent nothing: it is not counted in `filled`, `submitted`, or `steps`, and the sign-in is `failed` with a `refusal` that says it was not submitted. Where a person's values stay in such a page, as a username does, it is `not_submitted`.

A cancelled call is a failure at any step, and [clears](#cleanup) what the step in the page wrote.

A `refusal` says of its page what the failure of a first step says: its message whether the form was or may have been submitted, and `details.submitted`, left out where that cannot be told. **A submit of a later page that got no answer is neither submitted nor not.** The sign-in ends `failed`, whatever else was wrong, `filled`, `submitted`, and `steps` count the pages before it alone, and `refusal.filled` names the fields written to that page, which may have been sent: do not take such a password or code as unused. The CLI names them in its line. A lost connection to the browser ends the sign-in at once, with the steps that were submitted.

What holds for a fill holds for each step. A sign-in is of one account: one saved again, or another under its name, since the page before gets nothing. [An agent that named no account](#an-account-that-changes-during-a-fill) is not told the name of one it may no longer use, wherever the sign-in had come: not in the result, which has `alias_withheld`, and not in a `refusal`.

## TOTP queue

A code is accepted once, and there is one code per period, so concurrent sign-ins to one account have to take turns. acred queues them without a daemon. A caller reserves the earliest unreserved time step, starting from the current one, by exclusively creating a marker file for that account and step in the [cache directory](#cache-directory). It then waits for the step to begin, generates the code, and fills. Callers are served one per period in the order they arrived. A step with too little time left is skipped, and a caller that dies wastes only its own step.

A code that the [terminal UI](#terminal-ui) or the [popup](#showing-and-copying-in-the-popup) shows or copies takes a step in the same way, so that no fill sends it too. It skips a step with less than 10 seconds left, the secret is read once the step has begun, and the same code is handed out again while it is valid.

The reservation is made after the origin and the fields have been checked, so a refusal does not consume a step. A caller whose turn is more than 40 seconds away gets `totp_busy` and the time to retry. That is long enough to serve a second caller at the usual 30-second period, and keeps a fill within the 60-second request timeout that MCP clients built on the TypeScript SDK have by default.

### Cache directory

The queue, the save lock, and the [registration lock](#registering) live in `acred` under the user cache directory: `~/Library/Caches` on macOS, whatever `XDG_CACHE_HOME` says, and `$XDG_CACHE_HOME`, by default `~/.cache`, on Linux. The [configuration file](#configuration)'s `cache-dir` moves both, as the [examples](../examples/README.md) do to stay in their own directory. It has no flag or variable.

**Processes that do not share this directory share neither the queue nor the locks:** two sign-ins can then send the same TOTP code, and two saves, or two passkey registrations, are not ordered. Set `cache-dir` only where every acred that uses those accounts reads it.

## Accounts and secrets

Each account is one item in the secret store, so policy and secret cannot drift apart, and the [configuration file](#configuration) holds no account data. The item has two parts:

- Its metadata holds what acred needs before it may fill, and what a list shows: the origins, the names of the fields it can fill, the username or that a command prints it, the TOTP digits and period, where the account was created, when it was saved, its [setting for agents](#what-agents-may-do-with-an-account) unless that is `allow`, the [choice of each site](#one-account-across-a-website) that is not `website` (`match`, an object of origins to `host` or `website-agents`), and any further fields that are not secret. It is kept in the item's attributes.
- Its secret holds the password, the TOTP secret, the values of secret further fields, the [commands](#other-credential-managers), that of the username included, and the names of the [tokens](#tokens) they get.

An account can also hold a [passkey](#passkeys), whose private key and user ID are in the secret, and whose relying party ID, credential ID, and algorithm are metadata; a list shows it as the field `passkey`.

An account needs at least one of a username, a password, a TOTP secret, and a [further field](#further-fields), so it can hold, say, only a password. An account saved before metadata named its fields is listed with none, and is refused by a fill until it is added again.

A password being saved, by the terminal, [`save_account`](#account-changes-over-mcp), or the [extension](#changing-accounts), has no control characters, such as a tab or a line break, and a refusal does not repeat it. One stored with a control character is still read, filled, and backed up. A password input of a page drops a line break, so signing in then submits another password than the stored one, and a fill of [`new-password`](#registration) is refused.

A fill looks the item up directly by name and reads only the metadata until the page has passed every check. Listing accounts never reads a secret. When acred does read the secret, it reads the metadata again with it and stops if the account was replaced in the meantime, so a new secret is never filled under old origins.

The username is in the metadata, and only there, so that a list can tell two accounts of one site apart without reading a secret. One being saved is at most 512 bytes of UTF-8 with no control characters, and a refusal does not repeat it. An account saved while the secret still held the username lists without one, and still fills it; saving it again moves the username.

A password being saved is at most 4096 bytes, a TOTP secret at most 4096 characters in base32 or as an `otpauth://` URI, and an account has at most 100 sites of at most 512 bytes each, whichever client saves it, so that [`import`](#import) reads back what [`export`](#export) writes. An account stored with more is still read, filled, backed up, and restored, and an [edit](#editing-an-account) that leaves such a value alone is not refused for it.

People are shown it, in the [popup](#filling-as-a-person), in the [terminal UI](#terminal-ui), and by `account list` when its output is a terminal, as `from a command` where a command prints it; no command runs to list. Agents are not given it: `list_accounts`, the answer of `save_account`, `--json` output, and a list to a pipe leave it out. That keeps it out of a transcript, and is no [boundary](#trust-boundaries) against an agent with a shell.

Metadata is not confidential. The file store keeps it readable, and a Linux keyring may store attributes unencrypted, so usernames and the list of origins can be readable on disk there.

An origin is an exact serialized origin such as `https://github.com`: a scheme, a host, and a port only if it is not the scheme's default. A path, query, fragment, or user info is refused, and a host outside ASCII must be given in its punycode form, as browsers serialize it. Two relaxations exist for local development:

- Hosts the browser itself pins to loopback, which are `localhost`, any name under `.localhost`, `127.0.0.0/8`, and `[::1]`, may use `http`, may use `*` as the port, and may begin with a `*.` label: `http://localhost:*`, `http://*.myapp.localhost:*`. A `*` port also matches the default port, and a `*.` label matches one or more labels but not the name after it. Everything such a pattern matches is served from this machine. A loopback port can still be a tunnel, so name the port where that matters.
- Any other `http` origin, such as a custom development domain mapped in the hosts file, must be exact and registered with `--allow-http`, because nothing in the name says it stays on the machine. Custom domains served over `https` need nothing special.

An `https` origin on any other host may also begin with a `*.` label, such as `https://*.preview.example.com`, for subdomains that cannot be listed ahead of time. It matches one or more labels under the host, never the host itself or another port, and IP addresses take none. Use the narrowest wildcard that works, because any subdomain it covers, including an abandoned one, can receive the password. Shared domains are excluded using the public suffix list, private section included:

- Saving refuses a wildcard whose host is itself a public suffix, such as `*.com`, `*.co.uk`, `*.github.io`, or `*.vercel.app`, and one whose every name below is a public suffix, such as `*.compute.amazonaws.com`, which could never match.
- Matching also requires the page's host to have the same registrable domain as the wildcard's host, so `*.amazonaws.com` never matches `evil.s3.amazonaws.com`. Reading a stored account does not repeat the save check: an account whose host has since joined the list still lists, and matches nothing.

Origins are otherwise matched exactly, apart from [the rule for a website](#one-account-across-a-website). Matching by path is not offered because a path is no boundary between pages of one origin, nor by regular expression because a small mistake can match an attacker's domain.

An account may have several origins, but apart from [adding a passkey](#registering), its [setting for agents](#what-agents-may-do-with-an-account), [its name](#renaming-an-account), the choice for a site, a site that the person [lets agents add](#one-account-across-a-website), and an [edit](#editing-an-account), it changes only as a whole. That added site, another host of a website the account already has, and an edit, which asks first and names the new site, are the ways a stored secret reaches another origin without being supplied again.

### An account that cannot be read

One stored item that cannot be read does not stop a listing of the others: an account or token whose [file](#file-store) is damaged or may not be opened, or whose metadata this acred does not take. No key, no keyring or one that does not answer, and a store directory that is refused are not one item, and fail the whole. A listing reads no key and opens no seal, so a key that is missing or wrong does not stop one, and shows when an account is opened. [`doctor`](#doctor) finds a missing key once no item is unreadable.

What reads the accounts does as follows:

| What reads them                                                                | An item that cannot be read                                                                                                          |
| ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------ |
| `account list`, `account check`, `token list`                                  | gives the others, then each item with why and what to do, and exits with status 1 (`token list`: tokens only)                        |
| [`account check`](#other-credential-managers), of a secret or token            | goes on in the same way past an account whose secret or token does not open                                                          |
| `list_accounts`                                                                | gives the others, and beside them that [one cannot be read](#what-agents-may-do-with-an-account), unnamed                            |
| a fill without a name                                                          | is refused for an account, which might have fitted, since its sites cannot be read; a token is not one                               |
| the popup and the terminal UI                                                  | give the others, and a line naming it; in the terminal UI, Status says why                                                           |
| [`backup`](#backup)                                                            | is refused for an account                                                                                                            |
| [`import`](#import)                                                            | is refused for an account, which could be a login of the file                                                                        |
| [`export`](#export)                                                            | is refused for an account                                                                                                            |
| [`restore`](#restoring)                                                        | reads accounts by name, and is refused where one it would replace cannot be read                                                     |
| `account add`, a rename, and the forms of the popup and the terminal UI        | are refused where the file or metadata is that of the name to be taken; a name that is only suggested may instead be the next number |
| the form's offer of an open tab's site                                         | is made from the accounts that can be read                                                                                           |
| the lookup of the account that holds a [passkey](#registering)                 | searches the others, and where none has it, the failure does not say that the account is gone, but what could not be undone          |
| the offer of a [second copy](#one-account-across-a-website)                    | is made among the accounts that can be read                                                                                          |
| the [record of activity](#activity): the popup's line and `enter` on a refusal | offer nothing to open; the line or the list names it                                                                                 |
| `token add`                                                                    | asks as if an account named the token                                                                                                |
| [`doctor`](#doctor)                                                            | has a failed `store` check for each                                                                                                  |

With `--json`, `account list`, `account check`, and `token list` give what they read as usual and, beside it, `unreadable`, which is there only if something is left out, and exit with status 1 without an error document:

```json
{
    "accounts": [],
    "unreadable": [
        {
            "kind": "account",
            "name": "github",
            "file": "/home/ann/.local/share/acred/0f...e1.acred",
            "code": "store_denied",
            "message": "cannot open the account file ..."
        }
    ]
}
```

`kind` is `account` or `token`. `name` is left out where the item does not show it, and `file` unless it is the [file store](#file-store)'s file that cannot be read; `message` names the file either way where it is at fault. `code` is that of the failure, or `error`.

### Names

A name is 1 to 64 ASCII letters, digits, `.`, `_`, `-`, `@`, or `+`, and starts with a letter or digit. It is the one rule for every way to give a name, to an account or a [token](#tokens): `account add` and its prompt, `token add`, a [rename](#renaming-an-account), the [popup](#changing-accounts), [`save_account`](#account-changes-over-mcp), a [backup](#backup), a restore, an [import](#import), which makes one of a title, and the [terminal UI](#terminal-ui)'s form. A refusal of a name being given says the rule without repeating the name. A message about an account that is stored or in a backup does name it, as the refusal of a backup or a restore does, and the command to rename it; and `account add -work` repeats `-work`, as an option that is not defined.

The rule holds for every account, not only one that a question names today, since any account can come to be asked about: the popup asks before it saves or removes, `confirm` before each fill, and a command or a whole website before a save and a restore. [A question](#the-confirmation) is printable ASCII, so any other character takes six or more of its 64, and `café` reads as `caf\u00e9`: a name taken by `account add` would later be refused by a fill, a rename, or a backup, or not be known by the person asked. A name is also a command argument, where a leading `-` is read as an option and spaces and quotes need quoting, and it is matched by [`--account`](#which-accounts-a-server-uses) globs, where `*`, `?`, and `[` are not themselves. A question can still be too long for an account's sites and tokens; that is refused where it arises.

An account stored under another name, as an earlier build could save one, is listed, filled, changed, renamed, and removed, so long as the name holds no whitespace, control characters, or path separators and is not `.` or `..`. No save under its name replaces it, except an [edit](#editing-an-account) that keeps the name, and no backup, restore, or export takes it: a backup or an export stops, names it, and prints the rename. A command that acred prints for a name that starts with a hyphen has it after `--`, as in `acred account edit --name <new name> -- -work`. Without `--` it is read as an option: a command on a stored account or token that has no such option says so, and adds that a name that starts with a hyphen goes after `--`. Where no command reaches the name, acred prints none and says to remove the item with the store's own tools.

### One account across a website

An account saved on `github.com` signs in on `gist.github.com` too, so nobody saves it a second time and has the copy keep an old password. A website is the registrable domain of a host by the public suffix list, private section included, so `a.github.io` and `b.github.io` are two.

A page fits an account if it is on one of its sites exactly, or if all of these hold:

- the page is `https` on the default port;
- one of the account's sites is `https` on the default port with the same registrable domain, and is not set to `host`. For an agent it has to be set to `website-agents`.

So `http`, other ports, loopback hosts, IP addresses, and hosts that are public suffixes match exactly or not at all, and a `*.` pattern matches only what it says.

**The two rules differ because a person and an agent tell sites apart differently.** The public suffix list does not separate the customers of many services: `acme.okta.com`, `acme.zendesk.com`, `acme.atlassian.net`, `acme.slack.com`, and `acme.auth0.com` each share a registrable domain with every other customer. A person sees where they are, and gets the whole website, as password managers do by default. An agent believes what it reads, and a page that leads it to `evil.zendesk.com` would get the password, so it stays on the account's sites unless the person lets it go further. A person is the popup, the shortcut, the right-click menu, and the [terminal UI](#terminal-ui); an agent is `acred mcp` and `acred fill`.

Each site has one of three choices:

| Choice                 | A person          | An agent                   |
| ---------------------- | ----------------- | -------------------------- |
| `host`                 | this host         | this host                  |
| `website`, the default | the whole website | this host, asks for others |
| `website-agents`       | the whole website | the whole website          |

A save or edit that gives one site two choices, as by two spellings of it, is refused. `--match` sets it: with `account add` for every site given, and with `account edit <name> --site <site> --match <choice>` for one site that the account has. `website-agents` is only for a site that the rule can apply to. Choosing it lets more happen, so it takes the [same approval](#what-agents-may-do-with-an-account) as letting agents do more, `let agents use the account "github" anywhere on github.com`; going back takes none. `account edit --match` refuses, before it asks, a choice after which a restore [could no longer ask](#editing-an-account). `save_account` cannot choose it, and the [extension](#changing-accounts) can, with the same approval. A save that keeps a site keeps its choice. A [restore](#restoring) is not such a save: it takes the choices of the file. A choice that acred does not know counts as `host`. To an agent a site set to `website-agents` is also the sites `https://github.com` and `https://*.github.com`, and `list_accounts` and refusals show it as these.

**An agent can ask.** On another host of a site set to `website`, for an account set to `allow` or `confirm`, acred asks the person once, where it [can ask](#what-agents-may-do-with-an-account): `let agents also use the account "github" on https://gist.github.com`, ending in `, and add a passkey there` for a fill of `new-passkey`. The question comes where that of `confirm` does, after the page and the fields are checked and before a secret is read, and stands for it too. A yes adds that one origin to the account, set to `host`, so that the choice for the site saved first still decides the rest of the website. The account is then as it was, its secrets included, and the fill goes on if the page is still the one asked about. An account that changed during the question is not added to. A no is `not_permitted`, and the same origin is not asked about again while that MCP server runs. Where acred cannot ask, or the site is set to `host`, the refusal is `origin_not_allowed`, saying that the account is for the same website, with how to add the site in `details.advice`. An account set to `deny` is not mentioned.

Where several accounts fit, those on the very site come first: the popup lists them first, and the shortcut, the menu, and a fill without a name take the one that matches exactly, or else the one that fits the website. A popup row of an account saved for another host says which.

A fill on another host by a person changes nothing about the account and does not let agents fill there. The popup, the shortcut, and the menu are the person's, so an agent that [debugs the browser](#trust-boundaries) can start such a fill, and so fill on any host of the website of a site not set to `host`, and then read the page. Under [`extension.fill: confirm`](#asking-before-a-fill) the person is asked first.

A [passkey](#passkeys) is bound to its relying party, and the wider rule changes nothing of that: it only chooses the account, and a sign-in still requires the page's relying party ID to be the one the passkey was registered for.

**No second copy.** A save of a new account whose username, ignoring case, an account of the same website has already says so, and offers that one instead: in the popup's form, whose button then saves a second one anyway, and at the prompt of `account add`, right after the username. Replacing that account at the prompt keeps its sites and adds the new ones, and [asks first, saying what is removed](#adding-an-account). Where its name is one that [a save no longer takes](#names), the prompt does not replace it and says how to rename it, and the popup's form edits it under that name.

The [terminal UI](#terminal-ui)'s form asks whether to edit that account instead: `y` opens its [edit](#editing-an-account), `n` saves a second one, and `esc` goes back. One whose name acred cannot reach, such as one with a space, is not offered. The edit keeps that account's name, even one a save no longer takes, and all it holds, and has what was typed: a new site beside its sites, and a value in place of its own. Each row says what a save does with it, so nothing is removed unsaid. A further field typed as secret where the account's is not, or the other way round, takes its place, and the old row says `removed when saved`.

### Adding an account

`account add` asks for what the command line leaves out: the site, the name, and the values that have no command. The first `--site`, or the answer, that names a path below the root is also kept as the account's [page to open](#opening-the-page), without its query and fragment. The name it suggests, which Enter accepts, is the site's host without a leading `www.`, followed by `-` and the port if there is one, such as `localhost-3000`, with `[::1]` written `localhost` and anything else a [name](#names) cannot hold left out; if an account already has that name, a number is added. A long name is cut so that it, with its number, is one the rule takes. An answer that cannot be accepted, including a mistyped TOTP secret or no value at all, is explained and asked for again, and earlier answers are kept. No prompt, this one or `token add`'s, leaves a character out of an answer. A control character that the line editor does not edit with, such as a tab, and anything pasted that holds one, such as an editing key or a line break before its end, is kept in the answer, which is then refused: a username, password, TOTP secret, field value, token, name, or site holds none, and a `[y/N]` takes it for no. Telling what was pasted takes a terminal with bracketed paste, which the prompts turn on; without it a pasted editing key or line break acts as if typed. Secret further fields are asked for after the TOTP secret, and a value given with `--field` counts as one. Ctrl-C saves nothing.

A site, typed at the prompt or given with `--site`, need not be an exact origin. A page URL is reduced to its origin. A host without a scheme gets `https`, or `http` on the loopback hosts above, whatever `--allow-http` says. Other than a loopback host, it needs a dot or a port, so that a stray word, perhaps a password, is not saved as a host. The result then passes the same check as any origin, and `account add` prints the origins it saved. No refusal of a typed site or name repeats it. All this applies only to the command line and the terminal: `save_account` and `--allow-save` take exact origins and patterns, since the policy is checked against them.

`account rm` asks before it removes. `--yes` skips the question and is required without a terminal or with `--json`, where leaving it out is a usage error. An unknown name is reported first.

`account add` with an existing name replaces the account, after confirmation, which it asks for once it has the sites and before any secret. The question, like that of [a second copy](#one-account-across-a-website), says that everything not given again is removed, which covers the username, the password, commands, and their tokens, and then names what the metadata alone shows: TOTP, each further field, each site that is left out, a few of many by name and the rest counted, and a passkey, which cannot be given again. Of these it leaves out what the command line gives: a TOTP command, a field given with `--field` or named with `--secret-field`, and a site. The prompt for a secret field that the account has says that an empty answer removes it. The secret is not read for it, since it may not be readable. A second copy keeps every site, and says so. The replaced account keeps its [setting for agents](#what-agents-may-do-with-an-account) unless `--agents` is given. Declining a replacement by name exits with status 1 and changes nothing; declining the offer of a second copy goes on to save the second one, under the name given. It needs a terminal, where secrets are entered at a prompt without echo, and is a usage error (status 2) without one, even when every field is a command and nothing is left to prompt for. TOTP accepts an `otpauth://` URI or a bare base32 secret.

`account add --generate-password` replaces the password prompt with a random password; with `--password-command` it is a usage error. [`save_account`](#account-changes-over-mcp) takes `generate_password` for the same. The password is 24 characters from the system's random source, without modulo bias, with at least one lowercase letter, uppercase letter, digit, and symbol from `-_.!@#%*`. Neither its length nor its alphabet can be set; only [the popup](#signing-up-and-changing-a-password), for a site that takes no more, makes a shorter one, of 12 characters or more. No command prints it and no agent is given it; a person can show or copy it in the [terminal UI](#terminal-ui) or the [popup](#showing-and-copying-in-the-popup).

To register a user, save an account with a generated password and then [fill the registration form](#registration); the [popup](#signing-up-and-changing-a-password) does both for a person. The account is saved first, so a failed registration leaves an account to retry with, replace, or remove. Replacing it generates another password.

The name follows [the rule for names](#names). Where text, not `--json`, prints a stored name that holds a control, format, or other non-graphic character, it is quoted with that character as an escape, and a command that acred writes to be run with it has it as `$'…'`.

### Renaming an account

`acred account edit <name> --name <new>` gives an account another name without asking for a secret. Everything else stays: the values and commands, the sites, `http` ones included, `created_via`, the setting for agents, and the passkey. The new name follows [the rule for names](#names), and a change of only upper and lower case is a rename like any other. A name that another account has, one acred cannot read included, is refused, and nothing changes. So, where a shorter name would do, is a name under which the question to approve the account's [command](#other-credential-managers) could not be [shown whole](#the-confirmation): `account add` refuses the same, and says to take a shorter name. Both measure the question to replace the account, the longest that a [restore](#restoring) may ask. A rename is refused in the same way where it would make the question to let agents use the account's [whole websites](#one-account-across-a-website) too long, so no rename makes an account that a backup stops at.

A store knows an account by its name, so a rename saves the account under the new name and then removes the old one, both under the save lock. It never removes first, so a failure in between leaves two complete accounts and loses none. The error then says that both names exist and to remove the old one from the same store; where that account has a passkey, the one under the new name has it too. acred stopped between the two steps says nothing, and `account list` shows both. After a save that the store did not answer, and did not show when asked again, the error says that the account still has its old name and that the new one may appear beside it; after a removal that it did not answer, and about which it says nothing when asked again, that the account may still be under the old name too. While both are there, each has a TOTP queue of its own, so the two can give out one code. `account add` likewise refuses to save where an account appeared or changed while it was asking, so it cannot overwrite one renamed to that name meanwhile.

The [TOTP queue](#totp-queue) is kept by name, so a rename takes each step given out under the old name under the new one too, and a code used before is not given out again. While it does, it holds the other steps of the old name, so that no fill running then gets one that the new name would give out again. A fill running under the old name that has yet to read the account when it is gone is refused, with `unknown_account`, or with `not_permitted` if it waited for an approval. An agent's fill that has read it is [refused up to the write to the page](#an-account-that-changes-during-a-fill), and finishes after it. A person's fill that has read it finishes and reports the old name, since it is the same account, except that one which then waits for a TOTP turn reads it again after, and is refused. A [sign-in with a passkey](#signing-in-with-one) reads the account when it reads the key: before that it is refused and nothing is signed, and after it, it finishes, with the old name for a person and for an agent that gave it. A request of the page that it left waiting can be answered by a call with the new name.

Agents have to use the new name: a call with the old one is `unknown_account`. `--allow-save` patterns name sites and are not affected. [`--account`](#which-accounts-a-server-uses) and `--allow-save-alias` globs are matched against the name, so a rename can take an account into or out of what a server uses, and into or out of what `save_account` may replace and `new-passkey` may add to, under the other [conditions](#account-changes-over-mcp) as before, and an agent allowed to save under the old name can save a new account there. The MCP server cannot rename.

The operation takes the time the account was saved as its client was shown it, and refuses if the account changed since. From the extension it takes [the approval](#changing-accounts) of a save. The extension and the terminal UI rename as part of an [edit](#editing-an-account).

### Editing an account

An edit is a save of the whole account that a client was shown. It names when that account was saved, and the values that stay as stored: the username, password, and TOTP secret, each a value or a command, and the further fields, which are values. What it neither gives nor keeps is removed. The client is never given a stored secret to do this. acred reads the account and writes it under one save lock, and refuses, changing nothing, if the account was saved again since it was shown, before the edit was sent or while a question was open. Adding is refused where the name is taken.

- What is given is checked as a new account is. What is kept is not: it may be what [reading](#items) permits and saving does not, such as an older [name](#names), a wildcard whose host has since joined the public suffix list, or a value with a control character, and the account goes on working.
- A [passkey](#passkeys) stays, whatever is kept. An account's tokens stay while it has a command, and the terminal UI's form names them where a save would remove them. The popup cannot change or remove a command.
- A changed name is a [rename](#renaming-an-account) in the same write.
- A site is new unless the account has exactly that one, so a wider or narrower pattern is new too. A new site while a secret is kept, which is a password, TOTP secret, secret field, command, or passkey, takes the person's answer to a question that names the site, such as `Also fill github on https://gist.github.com?`. A client that has no way to ask is refused. Removing a site asks nothing.
- A command that is new or changed takes the [approval of saving one](#other-credential-managers); one that is kept does not. Letting agents do more, and `website-agents`, are approved as [elsewhere](#what-agents-may-do-with-an-account).
- An edit never takes an account that a [restore](#restoring) could ask to approve to one that it could not: its command, or agents' use of it on its websites, would take a question that [cannot be shown whole](#the-confirmation), and a [backup](#backup) refuses such an account. An account past the limit already is still saved, unless the edit renames it, adds a site, or gives a new command. Where the command is new and the name changes too, the question names both: `replace the account "bank" with one named "bank-work" for https://bank.example, which runs a command on this computer`.
- A kept `http` site stays. A new one that is not this machine needs the client to allow it.
- The account is recorded with the client that edited it, which in the terminal UI is `cli`.

The terminal UI and the [extension](#changing-accounts) edit accounts.

### Previous passwords

A new password is saved before the site has accepted it, so the account keeps the last five it had, newest first, each with the time it was replaced and the sites the account had then. Every save that replaces a password adds to the list: an edit, `account add`, `save_account`, and `import`. Saving the same password adds nothing. A password that a command prints is never kept, and one that a command replaces is. They are in the [secret](#items) of the item. They go when the account is removed; there is no other way to clear them and no setting. **Replacing a password therefore does not erase the old one from the store.** A backup holds them, an export does not, and a [restore](#restoring) does not count them as a difference; an account that a restore replaces has the list of the file.

Only a person gets at them. A sign-in never fills one, and no list, MCP answer, or `--json` output says that there are any. The terminal UI and the popup list when each was replaced, with the year in place of the time of day where it is not this year's, under the password, closed until opened. "Show" and "Copy" take what they take for the password, with a question such as `copy a previous password of the account "github"`.

A save over an account whose secret cannot be read would lose the list, so `account add`, `save_account`, and an `import` that replaces refuse it, naming the account, as the forms do. Where a newer acred saved it, update acred. Otherwise remove it with `acred account rm <name>`, which reads no secret, and add it again. A store that fails says what to do itself.

"Use again" is an [edit](#editing-an-account) that makes one the password, keeps everything else, and puts the current one on the list. A site that the account has now and did not have when that password was replaced is a new site for it, so it takes the approval that names the site. It is not offered, and is refused, where a command prints the password now, since it would drop the command for good; "Show" and "Copy" stay, and `acred account add <name>` replaces the command.

### Further fields

Some forms ask for more than a username and password, such as an account ID, a company, or a PIN. An account can hold further fields for them, as a password manager does:

- `--field account=123456789012` stores a value that is not secret. It is metadata, so account listings show it, to agents as well.
- `--secret-field pin` prompts for the value without echo and treats it like a password: it is kept in the secret, read after the page has passed its checks, returned only to a person in the [terminal UI](#terminal-ui), and cleared if it stays in the page after a submit, except as in [Cleanup](#cleanup). Only its name is metadata, because fields are located before the secret is read. An empty answer leaves the field out.

A name is 1 to 64 bytes, trimmed, and may not be `username`, `password`, `new-password`, `totp`, `passkey`, or `new-passkey`, or hold a comma (which separates names in `--only`), `=` (which ends a name in `--field`), or a control or invisible format character. No two fields of an account have the same name, ignoring case. An account holds at most 16. A value has no control characters and is at most 512 bytes, or 4096 for a secret one, which keeps the metadata small enough for an item's attributes. No refusal repeats a name or value, either of which may be a secret typed in the wrong place.

A further field matches an input whose `name`, `id`, `aria-label`, placeholder, or label text, including `aria-labelledby`, equals the field's name, trimmed, with runs of space as one, and ignoring case. It never matches by similarity, and an input that matches by two of these is one match. A field that matches several inputs, and an input that matches several fields, is `ambiguous_field`.

#### What a further field may take

A further field takes a text, email, telephone, number, URL, search, or password input, subject to these rules, so that a name which collides with what acred looks for cannot take it:

| Input                                                     | Further field                                                                                                                                                                                                                                                       |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| An unmistakable TOTP code field                           | never takes it, so a `pin` marked `autocomplete="one-time-code"` cannot be filled by name                                                                                                                                                                           |
| One marked `current-password` or `new-password`           | never takes it                                                                                                                                                                                                                                                      |
| A code only by its wording, such as `code` or `token`     | when signing in to an account with TOTP, on a page with no password input or username candidate, the code takes it, as it does under `--only totp` without the field listed; otherwise the further field does                                                       |
| A password input                                          | only a secret one; a field that is not secret does not match it, so a `pw` field leaves the password input to the password                                                                                                                                          |
| Any other input, for a secret field                       | only with submit on, else `no_field`, since what it shows would be in every snapshot of the page. Many PIN inputs are text or telephone inputs, and a submit takes the value away again. Where the page keeps it, acred clears it, except as in [Cleanup](#cleanup) |
| One that reads as the username, such as one named `email` | takes it, and the username goes to another input or none: an exact name the user chose outranks a guess                                                                                                                                                             |

A secret field takes an unmarked password input even beside no other, as on a PIN step, so a secret field whose name is that of a login form's password input takes it in place of the password. An input that cannot hold a value, as a number input cannot hold a word, is `no_field` before anything is filled, and for a value that is not secret before the secret is read. A page may also replace a further field's input, or change its value (dashes, spaces, or case added to a value that is not secret is no change), as the other fields are written: before any submit acred then clears the secret fields, and every input that holds a secret further field's value it wrote, and refuses with `no_field`, saying so if the page puts one back, unless the page has already taken the values. A secret field's input must also keep its type, and without a `submit` event a page where any input still holds that value has not submitted by itself. What a page does with the value once it has submitted, such as moving it to another input, is not caught, as for a new password.

#### Signing in

A fill that signs in also fills the further fields. Their matches are claimed first, and the username, password, and code are found among the other inputs, so an account ID that precedes the password is not taken for the username. A further field with no matching input is skipped. One is filled only in the form of the password, or else of the code or username; matches in other forms are ignored. With no username, password, or code, the page may show only further fields, as one step of a longer sign-in. Because a settings page may have an input that happens to match, and submitting would save it, such a form is filled only if it shows no other input, text area, or select; read-only and disabled ones included; hidden inputs, checkboxes, radio buttons, buttons, and inputs marked as a search aside. Otherwise it is `no_field`. A search box, or an input in a search landmark, is never taken when signing in. `ambiguous_field` refuses further fields that alone lie in different forms, and a username in a form apart from every match. A form that asks for a new password is refused as before. A form with checkboxes, an editable element, or inputs in a web component of its own is not told from a sign-in step when only further fields show. A form that shows only further fields and has nothing else is submitted, even if it is in fact a one-field settings form; `--no-submit` or `--only` avoids that.

With `--only`, further fields follow the rules for any listed field: all or nothing, on any form, not submitted by default. A further field that is not listed still keeps its input from the username and password. `filled` gives each name as the account spells it. A name the account does not have is `no_value`, listing the names it does have and not repeating the one given; a name no field can have is a usage error. Without a name the account is chosen as for any fill, then checked for the names listed.

acred fills values that belong to an account, on any form at that account's origins. Ordinary form data, dropdowns, and checkboxes are left to the agent.

### Other credential managers

Any of the username, password, and TOTP fields can be a command instead of a stored value. acred runs it through the shell at fill time, with its own environment and any [tokens](#tokens) the account names, and uses what it prints. This reaches any manager that has a CLI without acred knowing about it:

```
acred account add github --site https://github.com \
  --username-command 'bw get username 5f2c' \
  --password-command 'bw get password 5f2c' \
  --totp-command 'bw get totp 5f2c'
```

`account add` prompts only for the fields that have no command, so literal values and commands can be mixed, and an empty answer leaves a field out. The command strings are kept in the item's secret.

A fill runs a command through `sh -c` only after the page has passed every check, and only for a field being filled: the username step of an identifier-first sign-in does not run the password command. Showing or copying a value in the [terminal UI](#terminal-ui) or the [popup](#showing-and-copying-in-the-popup) runs its command the same way, after any [approval](#showing-and-copying), and opening the account runs none. Its stdin is empty and its stderr is discarded, but it keeps the terminal, since `op` remembers an approval by terminal session: one that opens `/dev/tty` itself can show something there, and a read from it gets nothing and stops the command until its time is over. It has 10 seconds and 64 KiB of output, past either of which acred kills it and its child processes. It is killed the same way when acred is stopped by SIGINT, SIGTERM, or SIGHUP, as when the terminal closes; an acred started with SIGHUP ignored, as under `nohup`, keeps ignoring it. The value is what it prints, less one trailing newline, so a command whose output has further lines must select the right one, for example `pass show site | head -n 1`.

A TOTP command prints a current code, which is what these tools offer, so the TOTP secret stays in the manager. The account is taken to use 6-digit codes and a 30-second period, and the value must be exactly 6 digits, with no other spaces or lines. The queue still applies, and the command runs once the reserved period begins. The origins always stay in acred; it does not adopt a manager's own URL matching.

Two consequences follow. The manager's unlock model applies, so the "no separate unlock" property holds only for the built-in store: Bitwarden, for instance, needs `BW_SESSION`, from acred's environment or a [token](#tokens). And whoever has what opens the other manager has all that it opens, so point acred at a vault or service account that holds only what agents may use. A command that fails, cannot start, times out, prints nothing or too much, or, for TOTP, prints anything but a code is `source_failed`, reported without its output.

`acred account check [<name>]` tries commands without a browser, so that a mistyped reference, a locked manager, or a missing session shows before a fill. It runs each command of the named account, or of every account, as a fill would, and prints for each `ok` or the `status` that the fill's `source_failed` would report. It never prints a value or anything from a command's stdout or stderr, and so not the command's own error. A TOTP command passes only with a code of 6 digits; no step of the queue is reserved. The command strings are kept only in the secret, so the check reads the secret of each account it looks at, and the tokens it names. Without a name, an account whose secret or token does not open does not stop the check of the others: it is reported after them as one that [cannot be read](#an-account-that-cannot-be-read), as is one that cannot be listed. A missing or unusable key file ends the check before any account is read. So does a key of the file store that opens none of two or more accounts, which is then said once. A failure of the store as a whole, such as a locked keyring, ends it too. It exits with status 1 if a command failed. It needs a terminal, and is a usage error without one. It is not an MCP tool, and `doctor` still reads no secret.

Commands are registered only at the terminal, by `account add`, by the [terminal UI](#terminal-ui)'s form, and by a [restore](#restoring); an account saved any other way cannot hold one. Nothing received over MCP is ever executed.

Saving an account that has a command, new or over another, takes the person's approval (an [edit](#editing-an-account) only for a command that is new or changed), as [letting agents do more](#what-agents-may-do-with-an-account) does, since a command can be written to hand over whatever it can reach. Where acred can ask outside the terminal it does, in a line such as `replace the account "bank" with one for https://bank.example, which runs a command on this computer with the token "op-work"`. The line cannot show the command, so approve only what you are saving yourself. Elsewhere it asks `[y/N]` at the terminal, and refuses without a terminal or with `--json`. An account whose line [cannot be shown whole](#the-confirmation), for its name, sites, and tokens, is not saved with a command: use a shorter name, fewer sites, or fewer tokens.

#### Choosing an item

The [terminal UI](#terminal-ui)'s form for a new account writes such commands from a login of 1Password, through `op`, or of Bitwarden, through `bw`, whichever is installed. The result is an ordinary account with commands: nothing else is stored, and nothing keeps the two in step. Only these two managers are offered, and only the username, password, and TOTP code are taken.

- **Listing** runs `op item list --categories Login --format json`, which gives no value, or `bw list items --nointeraction`, which gives whole items, passwords and TOTP secrets included. `bw`'s output is decoded as it comes and held nowhere else: of each login, acred keeps the ID, name, username, sites, and whether it has a username, password, and TOTP secret. No error holds any of the output.
- **Choosing** a 1Password item runs `op item get` on that one item, whose output holds its values, and keeps only the IDs of the fields that are there. No other value is read until a fill.
- **The commands** are `op read "op://<vault>/<item>/<field>"` for the username and password, `op item get <item> --vault <vault> --otp` for the code, and `bw get username|password|totp <item> --nointeraction` for Bitwarden. A shell runs them, so an ID goes in only if it is at most 64 ASCII letters, digits, `-`, and `_`, and does not start with `-`; an item with another is refused.
- **Sites** are held to the rule for a typed one without "allow http", and one it refuses, such as an `androidapp://` address, is left out and counted, as is a Bitwarden URI whose match detection is Never. What the item does not have stays as typed in the form.
- **A manager that does not answer** is never reported with its own text. A failure of `op`, which is most often that it is locked, names the command that unlocks it. For `bw`, `bw status` tells a locked vault and one that is not signed in, each reported with its command; any other failure gives the exit status alone.

The account names no [token](#tokens), so its commands get what opens the manager from acred's environment. `acred mcp`, which an agent's harness starts, may not have `BW_SESSION`, and a fill then fails with `source_failed`; `account add --token` saves an account that gets it from the store. `bw get totp` needs a Bitwarden premium account or an organization that gives codes.

#### Tokens

A command such as `op read` needs what opens the other manager, such as `OP_SERVICE_ACCOUNT_TOKEN` or `BW_SESSION`. In the environment of `acred mcp`, which an agent's harness starts, an agent reads it. A token is that value kept in the [store](#stores) instead:

```
acred token add op-work
acred account add github --site github.com \
  --token OP_SERVICE_ACCOUNT_TOKEN=op-work \
  --password-command 'op read op://dev/github/password'
```

- `acred token add <name>` asks for the value without echo, and needs a terminal. It creates the token or replaces it, refusing if one of that name was saved or removed while the person was asked, and either takes the approval described above: `save the token "op-work" for account commands`, or, for a token that is saved or that accounts still name, `replace the token "op-work" that account commands get`. Only an account's secret holds the names, so `add` reads the secrets of the accounts before it asks for the value. Where it cannot tell, as beside an account that cannot be read, it asks as if one named the token. Without that, an agent could swap one of two tokens that a command uses, such as the address of a server, and be sent the other.
- `acred token list` shows the names, and nothing shows a value. `acred token rm <name>` asks first, or takes `--yes`, and needs no approval. It also removes a token whose [file](#file-store) is damaged.
- A name follows [the rule for accounts](#names). One stored under another name is used by the accounts that name it and removed by `token rm`, under the rule that reaches a stored account, and also if it is `.` or `..`, which are no path in `token/<name>`. Nothing saves over it and there is no rename: where its value is needed again, acred says to save a token under another name and then the account with `--token`, and `token add` of the stored name prints the `rm` command. A value is at most 4096 bytes with no control characters.
- `--token <VARIABLE>=<name>`, repeatable, gives an account's commands the token in that variable, in place of any variable of the same name in acred's environment. It needs a command and a token that is saved. It is set by `account add`, which asks for the approval above, and replacing the account without it drops it; a [restore](#restoring) brings it back with the account, on the same approval. Two accounts of one manager name two tokens for the same variable. A command gets no token its account does not name.
- A token is read only when a command of the account is about to run, after the page has passed every check, and goes into that command's environment alone: not into acred's own, and into no argument, message, or listing. It is what the command then does with it that counts: its output is filled.
- A replaced token is what the next run gets. Removing one that an account names is allowed, and the account keeps the name: its commands are then not run, and fail with `source_failed` saying which token to save, as `account check` shows, until it is saved again.
- A token is an item in the store under `token/<name>`. No account name holds a `/`, so no account collides with it, and no operation on accounts lists, reads, or removes it. A [backup](#backup) holds no token, since one can be made again in the other manager.
- The MCP server, the extension, and the terminal UI cannot save, list, or remove a token. Their fills, and `account check`, run commands with it as above.

**What this keeps from an agent.** With the macOS keychain no other process can read the stored item, so the token is not in an agent's environment or in any file, and an agent that has only the MCP server gets nothing of it. With Secret Service and the [file store](#file-store) any process of the user can read it (with the file store, one that can read the key file), so the only limit is what the token opens. On no store does it contain an agent with a shell. While a command runs, the token is in its environment, which other processes of the user can read, on macOS too (`ps -E`). And acred runs the command through `sh -c` with the rest of its own environment, so such an agent can run `acred account check` or a fill with a `PATH` of its own, or replace the program that the command runs, and be handed the token without any question. Scope the token in the other manager all the same. An agent that debugs the browser still reads what is filled.

### What agents may do with an account

Each account has a setting for agents, with the words of [`extension.save`](#changing-accounts):

| Setting   | An agent's fill                                                         |
| --------- | ----------------------------------------------------------------------- |
| `allow`   | goes ahead without asking. The default, except for an [import](#import) |
| `confirm` | waits until the person approves it, outside the browser and agent       |
| `deny`    | is refused, and `list_accounts` leaves the account out                  |

`acred account add --agents confirm` sets it, and `acred account edit <name> --agents deny` changes it later without asking for a secret or dropping one. `account list` shows every account with its setting, since it manages accounts. It is an agent's fill that is governed, meaning the MCP server and `acred fill`; the popup, the shortcut, the right-click menu, and the [terminal UI](#terminal-ui) are a person, and are never asked or refused by it: an account set to `confirm` or `deny` is opened, shown, and copied in the terminal UI as [`tui.reveal`](#showing-and-copying) says.

- Under `deny`, a fill that names the account is `not_permitted`, saying that the person has turned it off for agents. A fill without a name leaves it out, so it is in no candidates and makes no other account ambiguous.
- [Another host of a website](#one-account-across-a-website) has a question of its own, whatever the setting.
- Under `confirm`, the question comes once the origin and the fields have passed their checks and before a TOTP step is reserved, a command runs, or the secret is read. It is one line, `let an agent sign in to https://github.com with the account "work"`, which [names a frame's site too](#frames), shown as [the extension's confirmation](#the-confirmation) is, and one at a time among all of a user's acreds. One approval covers the pages of a [sign-in](#following-a-sign-in) on the same origin; a page on another origin of the account is asked about by name. A [sign-in with a passkey](#signing-in-with-one) asks the same line, once the page has asked and nothing else refuses it, before the key is read and anything is signed. After the answer acred requires the account and the fields to be as before. A declined or unanswered question is `not_permitted`, and the message says which.
- The person has 45 seconds. A fill that asked writes nothing to the page once 55 seconds have passed since the call began: the commands, the wait for a TOTP code, and the last look at the page all end by then, a running command is killed, and the fill is `out_of_time`, saying that nothing was filled and to try again. A TOTP period reserved by then stays used. A fill that began to write in time finishes, submit included, so the call can end somewhat later. A fill that asks nothing, as of an account set to `allow`, has no such limit on its first page; [later pages](#following-a-sign-in) do.
- Where acred cannot ask, `confirm` refuses, and the message says that the person can sign in from the popup or the terminal UI (the terminal UI alone where [`extension.fill`](#asking-before-a-fill) is `confirm` and there is no dialog), or, of a passkey, that no agent can use it here. That is so on Linux, in a session with no authentication dialog, and over SSH, which acred tells by `SSH_CONNECTION` or `SSH_TTY`.
- A value that acred does not know counts as `deny`.

An account that cannot be read, as with a [damaged file](#file-store) or metadata that this acred does not know, cannot say its setting, so it may be one set to `deny`. An agent that named no account is therefore told neither its name nor its file. `list_accounts` then gives the other accounts with `"unreadable": {"code", "message"}` beside them, and a fill without a name fails where it is an account. Both carry the code of the failure (`error` where it has none) and `an account or token cannot be read; the person can see which one with acred account list --store file, run with the same store settings`, which names the store in use; the file store's directory may be set in the server's environment alone. An agent that gave the name gets the whole message, and so does a person. It names the account, or its file, and for a damaged file of the file store says how to remove it. An account whose metadata reads but whose secret does not open, as under another key, is not one of these: it is listed, and a fill that picks it names it.

Letting agents do more, from `deny` to `confirm` or `allow`, or from `confirm` to `allow`, takes the person's approval, with `account edit`, with an `account add` that replaces the account, and with a [restore](#restoring) that does: `let agents use the account "work" of https://github.com without asking you`, or `, asking you each time`. Where acred cannot ask outside the terminal, it asks `[y/N]` at the terminal, and refuses without a terminal or with `--json`. On a Mac, a session that is logged in at the screen never gets that question: where the dialog cannot be shown to it, as with `SSH_CONNECTION` or `SSH_TTY` set, acred refuses, since a process can bring that about and then answer itself. A terminal multiplexer started at the desktop and reached over SSH is refused the same way; use a session of the SSH connection itself. This goes for every approval that falls back to the terminal, those of [commands](#other-credential-managers) and tokens too.

The refusal stops only a process that runs acred in a session at the screen. Any process of the user can still get the `[y/N]` and answer it, by running acred in a session that has no access to the screen, with `SSH_TTY` set: over SSH, to the same Mac included where Remote Login is on, or as a launchd job that it loads into the user's background session (`LimitLoadToSessionType=Background` in `user/UID`). acred cannot tell such a job from a person's SSH session without guessing, so it asks both. On Linux, where acred has no dialog, any process of the user that can give acred a terminal gets the question.

An account whose question [cannot be shown whole](#the-confirmation) is neither filled under `confirm` nor let do more; remove it and add it again with a shorter name or fewer sites. The other direction takes none. The form of the [extension](#changing-accounts) sets it too, on the same approval. No other save changes the setting: [`save_account`](#account-changes-over-mcp) has no way to set it, and `save_account` replaces no account that is not `allow`, whatever `--allow-overwrite` says. Removing an account removes its setting with its secrets.

**The setting guards against mistakes and against an agent that a page has misled. It contains nothing.** The [choice for a site](#one-account-across-a-website) is kept and asked about the same way. An agent with a shell can work the terminal UI, which is a person's, answer the `[y/N]` where that is how acred asks, change the store where the store lets it, or point acred at [a browser of its own](#between-the-agent-and-the-browser). An agent that debugs a browser can use what a `confirm` fill the person approved leaves signed in, and with the extension can operate the popup, which fills as a person, and is [asked about](#asking-before-a-fill) only under `extension.fill: confirm`.

#### An account that changes during a fill

An agent may no longer use an account that is set to `deny`, removed, renamed, or can no longer be read. **The line is the first write to the page.** Up to it an agent's fill is refused, also of an account it named, and also when this happens while a command of the account runs. It is refused the same way for any other change to the account, such as `confirm` being set or a site taken away. Nothing is filled, though a command may have run and a TOTP period may stay used. Nor is a passkey signed with or saved: the read of the key and the save refuse a changed account too. What changes after that cannot be taken back, so the fill goes on and its result says what was filled or submitted. Where the agent named no account, that result has no `alias` but `alias_withheld`, which says why, and a failure says no more than [a list would](#interface). A person's fill is not refused at the write, and its result names the account.

## Interface

```
acred
acred tui [--store <name>] [--reveal confirm|allow|deny]
acred doctor
acred activity [--json]
acred account add [<name>] [--site <site>]... [--allow-http] [--generate-password]
        [--agents allow|confirm|deny] [--match host|website|website-agents]
        [--field <name>=<value>]... [--secret-field <name>]...
        [--username-command <cmd>] [--password-command <cmd>] [--totp-command <cmd>]
        [--token <variable>=<name>]...
        [--agents allow|confirm|deny]
acred account edit <name> --name <new>
acred account edit <name> --agents allow|confirm|deny
acred account edit <name> --page <url>
acred account list|ls [--url <url>]
acred account check [<name>]
acred account rm|remove <name> [--yes]
acred token add <name>
acred token list|ls
acred token rm|remove <name> [--yes]
acred backup <file>
acred restore <file>
acred import <file> [--agents allow|confirm|deny] [--allow-http]
acred export <file>
acred example-site [--port <n>] [--lookalike-port <n>]
acred extension install|uninstall [--browser <name>]
acred fill [<name>] [--only <field>[,<field>...]] [--target <id>] [--submit | --no-submit] [--yes]
acred mcp [--account <glob>]... [--allow-save <pattern>]... [--allow-save-alias <glob>]... [--allow-overwrite]
```

`fill`, `mcp`, `doctor`, and `tui` accept `--cdp-endpoint`, `--user-data-dir`, and `--extension`. These, the `account` and `token` commands, [`backup` and `restore`](#backup), [`import`](#import), and [`export`](#export) accept `--store <name>`, which selects the [store](#stores).

| Scenario                       | Command                                        |
| ------------------------------ | ---------------------------------------------- |
| Sign in                        | `acred fill`                                   |
| The same, choosing the account | `acred fill github`                            |
| Confirm the password           | `acred fill github --only password --submit`   |
| Fill part of a larger form     | `acred fill dev-user --only username,password` |
| Register a user                | `acred fill dev-user --only new-password`      |

`--only` may be repeated, and a name given twice counts once.

`example-site` is for the [examples](../examples/README.md), and serves what they sign in to: the sign-in, code, and sign-up pages of the [end-to-end test](#end-to-end-tests) application, and its look-alike origin, without the pages that try to misdirect a fill. It listens on `127.0.0.1` only, prints the site as `http://localhost:8765`, which `http://localhost:*` matches, and the look-alike as `http://127.0.0.1:8766`, which it does not, and prints the fake account, the same each time. It opens no store and reads no configuration. With `--json` it prints `{"url", "lookalike_url", "username", "password", "totp_secret"}`; port 0 takes a free port. SIGINT or SIGTERM stops it.

The MCP server exposes `fill` and `list_accounts` (`alias`, `origins`, the names of the fields the account can fill, with `passkey` for one that holds a [passkey](#passkeys), the values of further fields that are not secret, where the account was created, and `"agents": "confirm"` for one whose [fills wait for the person](#what-agents-may-do-with-an-account)). An account set to `deny`, or [outside `--account`](#which-accounts-a-server-uses), is not listed. `origins` are the sites [as an agent has them](#one-account-across-a-website). `list_accounts` takes an optional `url` and then returns only the accounts that an agent may fill on that page without asking, so the agent does not have to interpret origin patterns. Every input of `fill` is optional: `alias`, `only`, a list of field names, `target` ID, and `submit`. An empty `only` is the same as none. `fill` returns the same object as the CLI; `list_accounts` returns `{"accounts":[…]}`, with `unreadable` where [something cannot be read](#an-account-that-cannot-be-read). A failed call is a tool error whose text is the same `{"error":…}` document that the CLI prints with `--json`, described below. The store is opened and the browser connected on each call, so the server starts without either and follows a browser that restarts.

No failure repeats what a script in a page threw or rejected with, since in the page's own world, where the passkey script runs, the page chooses its text, class, and name. acred says which script failed and at what step, as in `the passkey script failed at wait`, and the extension names its two scripts as CDP does. The thrown value is not kept. For a bug report, a person can see it: open DevTools on the tab, turn on "Pause on uncaught exceptions" and "Pause on caught exceptions" in Sources, and run the command again. For a script that the extension injects, which DevTools ignores by default, also turn off "Content scripts injected by extensions" under its Settings, Ignore list. The browser does not pause on a script that ran out of stack.

Failures carry a stable code and the facts needed to recover: `browser_unavailable`, `no_matching_tab`, `ambiguous_tab`, `origin_not_allowed`, `no_field`, `ambiguous_field`, `no_submit_control`, `submit_blocked`, `navigated`, `page_unresponsive`, `unknown_account`, `no_matching_account`, `ambiguous_account`, `no_value` (with `details.field`), `totp_busy`, `store_unavailable`, `store_denied`, `source_failed`, `not_permitted`, `passkey_refused`, `out_of_time`, and `duplicate_account`, which only the [extension](#changing-accounts) is answered. A refusal that found inputs describes them in `details.found`, and the refusal of a new password may hold [`details.retry`](#detection), the `only` and `submit` of a fill that would work. A message says what is wrong in words for a person too, since the popup shows it [without the code](extension-ui.md#failures); advice that needs an option of the CLI or of the MCP tool is in `details.advice`, which the CLI, without `--json`, and the terminal UI print after the message. Once a fill that named no account has chosen one, a refusal with a code says which in `details.alias`. Where an agent's fill named none, and the account has since been [set to `deny`](#what-agents-may-do-with-an-account), removed, or renamed, as while the person was asked, the failure keeps its code and nothing else of its message: it says so, and what acred knows of the page, such as whether the form was submitted, whether values may still be in it, or what became of a passkey. That the form may have been submitted is said only where acred may have pressed the button and does not know the outcome. Where the store cannot be read at that point, acred cannot tell whether the account changed and leaves out its name the same way: the message says that the store could not be read, with its code where it has one and nothing of its message, which may name an account, and `details.advice` says to run `acred doctor`. Of the details it has only `submitted`, `found`, and that `advice`. With `--json`, the CLI prints a failure as `{"error":{"code":…,"message":…,"details":{…}}}`, omitting `details` when there are none, and exits with status 1. A usage error has code `usage` and status 2. Any other failure that is not a usage error, such as a declined confirmation, has the generic code `error` and status 1. Without `--json`, the failure goes to stderr as its message followed by its code and details; a usage error or generic failure has no code to print. `mcp` keeps stdout for the protocol, so its own failures go to stderr in this form even with `--json`.

A wrong name is `unknown_account` even when no browser is running.

On success, `--json` prints `{"alias", "origins", "fields", "values", "created_via"}` for `account add`, where `values`, the further fields that are not secret, is left out when there are none, and `agents`, the [setting for agents](#what-agents-may-do-with-an-account), when it is `allow`, and `match`, the choice of each site that is not `website`, the same object for `account edit`, `{"accounts":[…]}` of the same objects for `account list`, `{"checks":[{"alias", "field", "status"}]}` for `account check` (with no error document after it when a command failed), `{"removed":<alias>}` for `account rm`, `{"token":<name>}` for `token add`, `{"tokens":[<name>,…]}` for `token list`, `{"removed":<name>}` for `token rm`, `{"installed":[…]}` for `extension install`, `{"removed":[…], "kept":[…]}` for `extension uninstall`, and `{"alias", "target", "origin", "filled", "submitted"}` for a fill (`alias_withheld` [in place of `alias`](#an-account-that-changes-during-a-fill) where the name is left out), with `steps`, `ended`, `asked_for`, and `refusal` of a [sign-in](#following-a-sign-in), and with `passkey` for [`passkey`](#signing-in-with-one) and [`new-passkey`](#registering). The lists also have `unreadable` where [something cannot be read](#an-account-that-cannot-be-read).

### Terminal UI

`acred` with no arguments, when stdin and stdout are both terminals, shows the terminal UI, and prints help otherwise. `acred tui` shows it too and takes `--store`, `--reveal`, and the browser binding flags; without a terminal, or with `--json`, it is a usage error. It lists each account with its username, sites, [setting for agents](#what-agents-may-do-with-an-account), and the number of open tabs of the bound browser it may be filled on, [those with one first](tui.md#accounts), names the fields of the selected one, and has the [record of activity](#activity) and the checks of [`doctor`](#doctor) as tabs beside it, each marked where an agent was refused or a check warns or fails. The store and the bound browser are named above every screen. `enter` opens the selected account, which a window of 110 columns or more [shows beside the list](tui.md#beside-the-list), from the metadata alone until it is opened. `f` signs in with it, [opening its page](#opening-the-page) where no tab fits or the one that does has no sign-in form, and `F` chooses the fields, whether to submit, and the tab; both work on the list and in an open account. Each is the [`fill`](#interface) of the CLI [started by a person](#filling-as-a-person), with the same result and failure codes, and where several tabs fit, one is chosen from a menu. acred does not exit before a fill that it cancels, on `esc`, quitting, or a signal, has ended, its [cleanup](#cleanup) included. An account's [setting for agents](#what-agents-may-do-with-an-account) does not apply to it. `?` lists the actions with their keys, [finds one by typing, and runs it](tui.md#finding-an-action). [tui.md](tui.md) describes its screens and keys.

`i` [imports or restores](tui.md#import-and-restore) a file, whose accounts are listed and chosen before one question, and `b` [makes a backup](tui.md#backup). Both are the operations of [`import`](#import) and [`backup` and `restore`](#backup).

`a` adds an account, `e` [edits](#editing-an-account) one, and `d` removes one, in one form that holds what [`account add`](#adding-an-account) and `account edit` set. It reads sites, names, TOTP secrets, and further fields by the same rules, and an account saved there is the same as one of `account add`. A refusal is shown at its field and keeps what was typed. A typed secret is drawn as eight bullets until `ctrl+o` shows it, and a saved one is not in the form. The question about a new site is asked in the status line and answered with `y` or `n`, and so is an approval that [falls back to the terminal](#what-agents-may-do-with-an-account). Removing asks first, naming the account, its sites, and a passkey, and removes only the account that was shown.

#### Opening the page

A site says where an account may be filled, and its page where to go to sign in. Filling goes by the site alone, whatever the path of the tab.

- **`f`** in the terminal UI opens a new tab of the bound browser on the account's page, and signs in there, where no open tab fits the account. It does so too where the one tab that fits has no sign-in form, if the account has a page kept other than the root and the tab is not on it. That tab is left as it is.
- **The popup** has "Open and sign in" on an opened account, which does the same in a new tab of the browser it is in. Where the extension was not allowed the page's site, it is "Open site" and opens the tab alone: a click gives access to the tab it is on, and not to one that it opens. The person then clicks the acred button there.

`F`, the shortcut, the menu, `acred fill`, and MCP open nothing.

The page is the one kept with the account, without query, fragment, or user info, any of which may hold a secret. Where there is none, or it is no longer on a site of the account, it is the root of the first site that is not a pattern, and an account with no such site opens nothing.

The page is metadata: other programs read it from the keychain without a question, and a backup has it. So which address is kept depends on who chose it:

- **What a person types** is kept as typed, path included: a URL given to `account add`, to `account edit <name> --page <url>`, which asks nothing and refuses a page that is on none of the account's sites, or for a site in the form of the terminal UI or the popup. A form has the page in the row of its site, in place of the site. Another path there changes the page, and without one the root is opened. An account has one page, so the terminal UI refuses a second and the popup drops its path. The form does not show a page that is the root or on a pattern's host, and keeps it. An address of more than 2048 bytes, or with a `%` in its path that two hex digits do not follow, is refused by all, and nothing changes. In the popup the change of a page is part of the edit and is approved as one.
- **An address that nobody typed as a page**, that of the popup's tab or of an [imported](#import) login, is kept, and offered in the popup's form of a new account, only where a part of its path says that it is for signing in, and no part of 20 characters or more has both letters and digits, as a UUID and the token of a reset, invitation, or sign-in link do. Each part is taken apart into words at what is no letter and at camel case, and it says so where one of them ends in `login` or `signin`, or is `sign` or `log` followed by `in`: `login.php`, `wp-login.php`, `sign-in`, `ServiceLogin`, and `userlogin` do, and `loginov`, `signing-up`, `signing-out`, and `design-inspiration` do not. Otherwise the account has no page and the root is opened, as for a site that names its sign-in page in other words, which `--page` sets. What stands below such a part is kept with it, such as `/login/signup` or `/login/reset-password`, and so is a token shorter than 20 characters there. The one exception to the rule is a Bitwarden login's first address where it is set never to be filled for, which is kept as it is, whoever exported it ([import](#import)).

A page typed for signing up or resetting is opened like any other: a form that asks for a new password is not signed in to, so acred says that there is no sign-in form, and `--page` or signing in once on the right page is the way.

The page says only where to go. A person sees it, where it is not the root, in the view of the account, in the terminal UI only [while no open tab fits](tui.md#an-account), in the form of the terminal UI and the popup, and in the `OPENS` column of `account list` at a terminal. No agent is given it: a path can say which tenant or workspace an account is of, so it is in no `--json` output, neither that of `account list` nor of `account edit`, and a list to a pipe has no such column. It is what a username is to those.

acred gives the page 30 seconds to load, and then looks for a sign-in form on it for 10 seconds. A form in a [frame](#frames) that a fill may fill counts, found as a fill finds it, on a page of the account's very site; one in a frame whose site the extension was not allowed does not. On the root of a site, which the person neither saw nor saved, a form that asks for a username alone counts only where the input is marked `autocomplete="username"`, since it may as well take an address for a newsletter; `f` again fills the tab as any other. On a page that was kept, such a form is taken for the first step of a sign-in, as on an open tab, though it may be a newsletter's. Where there is none, the tab stays, and acred says `Opened github.com · no sign-in form there`. What may be filled is decided by the sites, as ever. Since the person has not seen the page, [another host of the website](#one-account-across-a-website) than the one opened is filled only where an agent could be, and otherwise nothing is, as on any site that is not the account's. `f` again then fills the tab as any other.

The status line says what is waited for and for how long, with `esc` to cancel: `Starting the browser`, `Opening github.com` while the tab loads, `Looking for a form`, and then `Filling github`. How it ended is read whole, over more lines where the window is narrow:

| What happened                               | What it says                                                                                       |
| ------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| signed in                                   | `Filled username, password · submitted`                                                            |
| no sign-in form                             | `Opened github.com · no sign-in form there`                                                        |
| the site is down, or not loaded in 30 s     | `page_unresponsive`, `the page did not load`                                                       |
| the page led to another site                | `origin_not_allowed`, naming the host, and that nothing was filled                                 |
| … to another host of the website            | `origin_not_allowed`, naming the host, and to sign in again to fill it there                       |
| the site was not granted to the extension   | `not_permitted`, and to open the site, click the acred button, and allow it                        |
| nothing answers over CDP                    | `browser_unavailable`, with what `doctor` says and its fix                                         |
| `xdg-open` is missing, or the command fails | `browser_unavailable`, `xdg-open was not found, …` or `the browser could not be started`, at once  |
| the extension does not connect from it      | `browser_unavailable`, `it did not connect from the default browser, which was opened`, after 20 s |
| `esc` before a tab is opened                | `Cancelled`                                                                                        |
| `esc` while the browser starts              | `Cancelled · browser still opening`: it was told the page                                          |
| `esc` once the tab is opened                | `Cancelled · the tab stays open`                                                                   |

The popup closes as the tab opens, so it says how a sign-in on an opened page ended when it is next opened, as for [any fill](#filling-as-a-person).

The extension does not connect where the default browser lacks it, and where several browsers have it and the default one has another [instance name](#browser-extension) than the bound one. `f` while this runs does nothing, and quitting leaves the tab.

- Over CDP, acred creates the tab with `Target.createTarget`. Where nothing answers, the failure says what [`doctor`](#doctor) does, and acred starts no browser with a debugging port.
- Over the [extension](#browser-extension), the worker opens the tab only on a granted site.
- Where the extension's browser is not running, acred opens the page with `/usr/bin/open` on macOS or `xdg-open` on Linux, waits up to 20 seconds for the extension to connect, and signs in there. The default browser is the one started, so this helps where the extension is in it. Over SSH acred does not. The command is never taken from the configuration file, which [a download can overwrite](#trust-boundaries).

#### Showing and copying

`enter` opens an account: its username, its further fields that are not secret, and its sites, and of each secret only that it is there or comes from a command, which is not run. The username, password, and TOTP code can be copied from the list too. A value can be copied, or shown, where it stays until 45 seconds have passed, its code ends, or the person leaves the account, which also cancels one that is waited for. The TOTP secret can be neither, only the current code, and a [passkey](#passkeys) is only marked `off`.

A password or secret further field takes what [`tui.reveal`](#configuration) says: `confirm`, the default, asks each time with the [system's dialog](#the-confirmation), `allow` does not ask, and `deny` refuses. It resolves as `--reveal`, else `ACRED_TUI_REVEAL` if not empty, else the file. Over SSH, known by `SSH_CONNECTION` or `SSH_TTY`, the dialog would open on the other computer's screen, so `confirm` refuses there before anything is asked, as it does off macOS and wherever the system says it cannot ask. These values are then marked `off`, and choosing one says why and names the setting. The refusal is `not_permitted` and is decided from the metadata: it comes before the value is read, a command runs, or anything is asked. A username and a TOTP code are never asked about. A [backup](#backup), from the command or the terminal UI, or an [export](#export) of every account takes the same setting, once. Whether the dialog opens for a program inside tmux has not been checked.

A copy takes the first route that applies:

| When                                | How                                                                                                 | Clearing                              |
| ----------------------------------- | --------------------------------------------------------------------------------------------------- | ------------------------------------- |
| `TMUX` is set                       | `tmux load-buffer -w -b acred -`, the value on stdin, then `delete-buffer`, so that tmux keeps none | Overwrites with a space               |
| Over SSH, not macOS, or tmux failed | OSC 52, which the terminal at the person's end puts on its clipboard                                | Overwrites with a space               |
| macOS                               | The system pasteboard, marked `org.nspasteboard.ConcealedType`                                      | Only if nothing else was copied since |

A copied password, secret further field, code, or passphrase of a backup is cleared after 45 seconds, and when the terminal UI ends by `q`, `ctrl+c`, or a signal. A username and a field that is not secret stay. A terminal does not answer an OSC 52, so the status line says that the value was sent to the terminal's clipboard, and `Copied` only for the pasteboard. A lost connection, or a killed process, can leave the value on the clipboard.

It reads the store when it starts, on `R`, and after a change, never on a timer, and each time runs doctor's checks after. A line above the list names what [cannot be read](#an-account-that-cannot-be-read). A read that failed is reported by the `store` check without asking the store again, so that a keyring prompt that was dismissed does not come back. It reads the tabs, with their URLs as [a person is shown them](#tab-and-account-selection), every 5 seconds, one request at a time, writing nothing. Text from accounts, pages, and errors is drawn with control, invisible format, and other non-graphic characters escaped. It removes `TEA_TRACE` from its environment, which would log everything typed.

### Which accounts a server uses

`acred mcp --account <glob>`, which may be repeated, limits a server to the accounts whose name matches one of the globs, with the syntax of Go's `path.Match`, so that the agent of one project has that project's accounts alone: `acred mcp --account 'shop-*'`. Without it the server reaches every account. An invalid glob is a usage error at startup, and a comma does not separate two.

An account outside the globs is treated as one [set to `deny`](#what-agents-may-do-with-an-account). It is not listed, is in no candidates, and makes no other account ambiguous, and its metadata is not decoded, so that no error about it reaches the agent. Nor does a damaged [file](#file-store) of it, as long as the file still shows its name; one that does not is reported, and refuses a fill without a name, as it does without the flag. The agent is told only that [an account or token cannot be read](#what-agents-may-do-with-an-account). A fill that names it is `not_permitted`, in the words of `deny`, whether or not there is such an account. `save_account` refuses a name outside the globs with `not_permitted`, so that an agent cannot make an account that it may not use, and `new-passkey` adds to no account outside them. The tools' descriptions do not change with the flag. The [other options](#account-changes-over-mcp) still apply inside the globs: `--account` permits no saving.

The limit is of that server alone, not of `acred fill` or a person. **It guards against mistakes and against an agent that a page has misled. It contains nothing:** an agent with a shell runs `acred fill`, which uses any account that is not `deny`, or edits the tool's MCP configuration. One that debugs a browser with the [acred extension](#browser-extension) gets around it too, by working the extension's popup as a person, whom the flag does not limit.

### Account changes over MCP

By default the MCP server cannot create or change accounts. The user grants that in the server's arguments, as narrowly or broadly as they choose:

- `--allow-save <pattern>` adds the `save_account` tool, which creates or replaces a whole account from its arguments, provided every origin of the account matches a pattern. Patterns use the origin syntax with the wildcards allowed on any host, and `*` alone matches everything. A pattern must cover everything an origin can match, so `http://localhost:3000` does not admit `http://localhost:*`; a pattern without a port covers only the default port. `--allow-save 'http://localhost:*'` confines the agent to accounts for local applications.
- `--allow-save-alias <glob>` further requires the name to match one of the globs, for example `dev-*`, with the syntax of Go's `path.Match`. A person can [rename](#renaming-an-account) an account into or out of them.
- `--allow-overwrite` lets `save_account` replace, and [`new-passkey`](#registering) change, accounts entered at the terminal or [in the extension](#changing-accounts). Without it, the tool can create new names and replace accounts that were themselves saved over MCP. Each account records where it was created.
- No flag lets `save_account` replace an account whose [setting for agents](#what-agents-may-do-with-an-account) is not `allow`, and the tool cannot set it.

An invalid pattern or glob is a usage error at startup. The tool takes `alias`, a [name](#names), `origins`, and at least one of `username`, `password`, `totp`, `fields`, and `secret_fields`, and optionally `allow_http`; it takes no commands. `fields` and `secret_fields` are objects of names to string values, under the [rules for further fields](#further-fields). An argument object with a key given twice is refused, as are two names that differ only in case or surrounding space. `generate_password: true` stores a [generated password](#accounts-and-secrets) in place of `password`; giving both is a usage error. It returns `{"alias", "origins", "fields", "values", "created_via"}` as `account add` does, and a refusal by policy is `not_permitted`. Its errors never repeat passwords, usernames, TOTP secrets, or field names and values; a policy refusal names the origin or name it refused. acred therefore validates the arguments of every tool itself instead of leaving that to the SDK, whose schema errors quote what they reject. For the same reason a JSON-RPC protocol error, and the error that stops the server on unreadable input, carry fixed text in place of the SDK's, which can quote the whole request. Each `--allow-save` and `--allow-save-alias` is one pattern or glob; a comma does not separate two. [`--account`](#which-accounts-a-server-uses) limits saves as well.

The check of the account being replaced and the write happen under a lock that every save and removal takes, `account add` and `account rm` included: a file lock in the [cache directory](#cache-directory), since no secret store offers a conditional write. It orders the acred processes of one user that share that directory. A save waits 10 seconds for the lock and then fails with `store_unavailable`, to be retried; the holder may be waiting at a keyring prompt. The lock does not cover a process given another `HOME`, `cache-dir`, or, on Linux, `XDG_CACHE_HOME`, or anything else that writes to the store.

A sandbox that should allow everything says so explicitly: `--allow-save '*' --allow-overwrite`.

`save_account` cannot make a passkey, and refuses to replace an account that has one. [`fill`](#registering) with `new-passkey` adds one under the same flags.

`save_account` is for credentials the agent already holds, such as a seeded development login, and for registering a user with a generated password, which never reaches the model. The secrets it is given pass through the model and the harness logs, which is the one exception to the rule under trust boundaries. The origin scope matters beyond tidiness: an agent steered by a malicious page could otherwise save an attacker's credentials for a real site, and a later sign-in would land in the attacker's account.

### Doctor

acred depends on a store and a browser that it does not start. `acred doctor` says which of them is missing, or what is wrong with the [configuration file](#configuration), and what to do about it. It takes the browser binding flags of a fill and `--store`.

```
$ acred doctor
ok    config   no file at /home/ann/.config/acred/config.yaml, so it sets nothing
ok    store    keychain (default): answers a metadata listing
fail  browser  /work/app/.acred/profile (default): there is no profile directory, so no browser was started with it  [browser_unavailable]
      fix: start the browser with --user-data-dir=/work/app/.acred/profile --remote-debugging-port=0
```

A passing `store` check also says whether the store keeps a stored [token](#tokens) from other processes of the user, as only the macOS keychain does.

Each check is `{"name", "status", "code", "message", "fix", "details"}`: a status of `ok`, `warn`, or `fail`, the stable failure code where one applies, and a fix the user can act on as written. `--json` prints `{"checks":[…]}`. The exit status is 1 if any check failed, with the report still on stdout and no error document after it. A bad command line is a usage error, as elsewhere. So is a broken configuration file, but `doctor` still reports it: the report holds the `config` check alone, failed with code `usage`, a message naming the file and key, and a fix, and the exit status is 2. The other checks do not run, since no setting can be trusted and none may fall back to its default.

| Check       | Passes when                                                                         | Failures it tells apart                                                                                                                                                                                                                                                                                                                                                                                                              |
| ----------- | ----------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `config`    | the file is read, or there is none                                                  | warns for a missing file that `ACRED_CONFIG` names; fails for any file that is refused                                                                                                                                                                                                                                                                                                                                               |
| `store`     | the selected store answers a metadata listing, and the file store's key can be used | an account or token that cannot be read, each in a check of its own; on macOS, an unsigned or unprofiled build, no keychain, a locked one, and denied access; on Linux, no session bus, no Secret Service provider, no default collection, and a dismissed prompt; for the file store, a key file that is not named, is missing, is not a key, or that others can read, a directory that others can reach or its owner cannot search |
| `browser`   | the bound browser takes a connection and lists tabs                                 | for a profile directory, no directory, a path that is not one or may not be read, no `DevToolsActivePort`, an unreadable one, one naming a port where nothing listens, and one naming a port that something else answers; for an endpoint, a host that is not loopback and a refused connection                                                                                                                                      |
| `extension` | every manifest and instance found is usable                                         | warns for a manifest acred did not write, one naming a missing program, and an instance that does not connect, and where the browser's host, reading the usual configuration file, would not do as `doctor` reports; fails for an instance whose page or passkey script differs from acred's                                                                                                                                         |

The details of `config` are the file it looked for (`path`, absent if there is nowhere to look) and whether there is one (`found`). Those of `store` are its name (`store`), how it was selected (`selected_by`, and `setting` as for the browser), whether other processes of the same user can read an item (`same_user_access`), whether a replacement is atomic (`atomic_replace`), and how what a listing reads is stored (`metadata_at_rest`). The file store adds its directory (`path`), the key file if one is named (`key_file`), and `protection`, which is that of the key file. A key that is the wrong one passes, as does metadata changed but still readable, since only opening an account would tell. When no keyring is available or answers, the fix also names the file store. Those of `browser` are how the binding was selected (`flag`, `variable`, `file`, or `default`, with the flag, variable, or key in `setting`), the profile directory or endpoint, the browser's product and version, and the number of open pages. No page URL or title appears. The product and version are text from whatever listens on the port, so only the shape browsers use is repeated: a short name of letters, digits, and spaces, a slash, and a version of digits and dots. A browser that lists its pages gets `warn` if it does not say what it is, or if its version request fails or times out.

The `extension` check appears only where a host manifest or an instance's socket exists. Its details are the manifests (`browser`, `path`, the program it names in `acred`, and `foreign`), the instances (`name`, `connected`, `product`, and, where its scripts are not acred's, `mismatch`, which names [both releases](#releases-that-do-not-match)), and the [`extension.save`](#changing-accounts), [`extension.fill`](#asking-before-a-fill), and [`extension.reveal`](#showing-and-copying-in-the-popup) in effect (`save`, `fill`, and `reveal`, with `save_selected_by`, `fill_selected_by`, and `reveal_selected_by` as `file` or `default`). The message says when `confirm` will refuse because the platform has no way to ask, and that `extension.fill: confirm` does not ask before a fill at a terminal. The browser starts the host with none of your shell's variables, so it may not read a file that `ACRED_CONFIG` or `XDG_CONFIG_HOME` selects. The check warns where `~/.config/acred/config.yaml` gives one of these keys another value than the file doctor read, the default counting where a file does not set it, and says what `~/.config/acred/config.yaml` gives. Where that file is refused, the host does nothing the extension's pages ask, and the check says so.

Apart from that check, `doctor` looks only at what is selected. It never reads a secret, starts a browser, scans ports, or tries another store, though a fix may name one. Unlike a fill, it writes nothing, not even `.acred/.gitignore`. Listing a locked Linux keyring asks for it to be unlocked, as every operation does. It also warns, in an `activity` check that appears only then, where the [record of activity](#activity) cannot be written or shortened. It is not an MCP tool, because tool errors already carry these facts.

## Activity

acred keeps a short record of what it signed in to, was refused, and changed, so that the person learns of an agent's sign-ins and can fix a refusal. It is `$XDG_STATE_HOME/acred/activity.jsonl`, by default `~/.local/state/acred/activity.jsonl`, with mode 0600, and keeps the last 1000 entries.

An entry has the time, the client (`cli`, `tui`, `extension`, or `mcp`), the name an MCP client gives itself, which is only its claim, the operation, the account's name, the site's origin, that of the [frame](#frames) that got the password (with none given, the one written to last) where that is another, the names of the fields, and the result: `ok`, `cancelled`, an error code, or how a sign-in ended. It never has a value, a username, a path or query of a URL, or a page's title. **It does show which sites a person uses, and under what account names, to whoever can read their files.**

- A [sign-in over several pages](#following-a-sign-in) is one entry, on the site of its first page, with every field given on any page, and its result is `ok` where it ended `done` or `not_submitted`, the code of the later page's refusal where it ended `failed`, and else how it ended, such as `asked_again`; one that is not `ok` is marked `submitted`.
- Fills, saves, edits, renames, removals, and showing and copying a value are recorded, by any client, once they end. Listing is not. An import, a backup, a restore, and an [export](#export) are one entry each, with the number of accounts and no names; an import, restore, or export that was declined or had nothing to do records none, since nothing happened. An entry is written when the operation ends, so a process that is killed, as the extension's host may be, records nothing of what it wrote.
- A rename made within an [edit](#editing-an-account), as the extension and the terminal UI make one, is recorded as `edit` with the name the account had, and `acred account edit --name` as `rename`. Reading the logins of [another password manager](#choosing-an-item) and choosing one is not recorded.
- A save that failed although the account was written and is in use is recorded as `ok`. One that may have been written keeps its code and the account's name. A restore counts the account it stopped at where that one is in use.
- After a failure, a name is recorded only if the operation itself read an account of it. The record reads no store of its own, so it causes no keyring prompt. A name that no account has is left out, since what was typed as a name may be a secret. A fill that named no tab has an origin only if one tab was open. Over the extension that is one granted tab, and a refusal for a site that was not granted has none.
- The browser starts the [extension's host](#browser-extension) with none of your shell's variables, so with `XDG_STATE_HOME` set, what is done from the browser is recorded in the default file, and the popup sees only that one. [`doctor`](#doctor) warns.
- A failure to record never fails the operation, and an operation waits no longer than a moment for another process to finish writing. [`doctor`](#doctor) warns where the file cannot be written, and where it cannot be kept to its limit: its lock cannot be opened, or it is well over 1000 entries, as under a lock that another process holds.
- It is a convenience, not an audit log: whoever can write the file, such as an agent with a shell, can change or remove entries.

[`acred activity`](#interface) lists it, newest first, and with `--json`. The [terminal UI](#terminal-ui) shows it in a tab, `2`, where `enter` on a failed entry opens the account as it is, which has its setting for agents; where the site was not one of the account's (`origin_not_allowed`), its form with the site added and marked new; and where an agent had no account for the site, or was not permitted to save one, and no listed account is for the site, the form of a new one. The [extension's popup](#filling-as-a-person) says when an agent was refused on the page's site in the last 10 minutes, until a sign-in there succeeds. An agent's refusal is a failed fill or save by `mcp` or `cli`, other than a cancelled or misused one, and other than a sign-in that was submitted. The terminal UI [counts them on the tab](tui.md#the-title-row) by the same rule, for all sites, until the tab is opened. The popup's line goes by the page's origin alone: a refusal of a fill in a frame is said on the page's site, without naming the frame's, and a sign-in on that site ends it, in a frame or not. There is no MCP tool for the record.

## Configuration

One optional file holds preferences: `$XDG_CONFIG_HOME/acred/config.yaml`, by default `~/.config/acred/config.yaml` on macOS and Linux, or the file named by `ACRED_CONFIG`.

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/brettinternet/acred/main/schema/config.schema.json
cache-dir: /var/lib/agent/cache # the locks and the TOTP queue
store:
    type: file # keychain, secret-service, or file
    path: /var/lib/agent/vault # file store only
    key-file: /run/secrets/acred # file store only
browser: # at most one key
    user-data-dir: /home/ann/.cache/acred/profile # or cdp-endpoint, or extension
extension: # what the extension may do
    save: confirm # confirm, allow, or deny
    fill: allow # allow or confirm
    reveal: confirm # confirm, allow, or deny
tui:
    reveal: confirm # confirm, allow, or deny
```

The repository publishes the file's definition as a JSON Schema, [`schema/config.schema.json`](../schema/config.schema.json), which names every key, its values, and its default. The first line of the example points an editor at it for completion and validation. A test fails when the schema and the settings acred reads differ, so a key cannot be added to one and not the other.

- `browser.extension` names an instance to fill. The top-level `extension` is another key: [`extension.save`](#changing-accounts) says what a save, removal, or import from the extension takes, [`extension.fill`](#asking-before-a-fill) what a fill from it takes, and [`extension.reveal`](#showing-and-copying-in-the-popup) what showing or copying a secret in it takes. None has a flag or variable.
- `tui.reveal` says what [showing or copying](#showing-and-copying) a password or secret further field takes, and what a [backup](#backup) and an [export](#export) take. Its flag is `acred tui --reveal` and its variable `ACRED_TUI_REVEAL`; bare `acred`, `acred backup`, and `acred export` take the variable and the file. Any other value is a usage error that does not repeat it.
- [`cache-dir`](#cache-directory) has no flag or variable either. Every other setting resolves the same way: a flag, then a variable, then the file, then the default. The browser keys carry the names of the flags, and a higher level replaces the browser binding whole. The three `store` keys are resolved one at a time, as described under [stores](#stores).
- A relative `user-data-dir`, `store.path`, or `store.key-file` resolves against the working directory, as the flag does. A relative [`cache-dir`](#cache-directory) resolves against the directory of the file, so that processes started in different directories still share it. `~` and variables are not expanded, since no shell reads the file. A `cdp-endpoint` follows the [rules of the flag](#browser-binding), and one that is not loopback is a usage error like any other bad value.
- The file is read strictly. An unknown key, a key given twice, a value of the wrong type, alias, merge key, or second document is refused, and so is a file that cannot be read, is not a regular file, is larger than 64 KiB, or that its group or others may write to, since whoever writes it chooses the browser that receives passwords. Each is a usage error naming the file and, where there is one, the key and line, but no value, which may be a secret put in the wrong place. A value is never converted: `user-data-dir: 9222` is refused. Words such as `yes` and `on` are strings, as in YAML 1.2.
- An empty file, or one with only comments, sets nothing. So does a missing file, including one that `ACRED_CONFIG` names, which `doctor` warns about. A link to a missing file is an error.
- An empty `ACRED_CONFIG` counts as unset. A relative `XDG_CONFIG_HOME` is ignored, as the XDG specification says, and so is a relative `HOME`, so the default never depends on the working directory.
- `account add`, `list`, `check`, and `rm`, `backup`, `restore`, `import`, `export`, `fill`, `mcp`, `doctor`, `tui`, `acred` when it opens the terminal UI, and `extension install` and `uninstall` load it first, `mcp` at startup only, and the extension's [native host](#browser-extension) reads it for each request of its pages. `--help`, `--version`, `version`, and shell completion do not read it, so they work while it is being repaired.
- Accounts are not in it. Nothing in the file adds an origin or names a secret, so the store remains the only place an account's policy lives.
- There is no file per workspace. A repository chooses its browser through the arguments of the MCP server it configures, or the environment, and so cannot change a user's file.

The file is as trusted as the user's shell. An agent with a shell can edit it, which the [trust boundaries](#trust-boundaries) already assume. A web page cannot, but an agent with a browser's debugging port can: it may direct downloads to any directory the user can write, this one included.

## Trust boundaries

- Fill only in the one resolved browser. Require the origin to [fit the account](#one-account-across-a-website) and refuse to fill if the target tab, the fields, or the submit control are ambiguous.
- Return status and actionable errors only. Keep passwords, TOTP secrets, and codes out of arguments, logs, and tool responses.
- Treat agents with a shell or browser debugging access as trusted. With debugging access they can inspect populated fields and use authenticated sessions, and where the acred extension is, operate its pages and ask its host, from its worker, to list, which gives the name and sites of every account, and to fill, which takes a confirmation they cannot give only under [`extension.fill: confirm`](#asking-before-a-fill), and to [save and remove](#changing-accounts) and [import](#importing-in-the-extension), which by default take one, and to [show and copy](#showing-and-copying-in-the-popup), which by default takes one they cannot give. A confirmation is only as firm as the [configuration file](#changing-accounts). The origin check guards against phishing, redirects, and mistakes; it does not contain an agent that has a shell. Neither does an account's [setting for agents](#what-agents-may-do-with-an-account), which an agent with a shell, or one that debugs the browser, can get around, nor [`--account`](#which-accounts-a-server-uses), which an agent with a shell can, as can one that debugs a browser with the extension, by working its popup as a person. Prefer dedicated, least-privileged test accounts.
- Keep secrets out of the model's view by default. A fill that submits and succeeds returns only after the password or code has left its field or acred has cleared it, so a snapshot taken afterward does not contain it; one that fails may [leave it there](#cleanup). What remains: the username stays visible, login request bodies are readable through network inspection, and a page, or a script an agent put there before the fill, can copy a value elsewhere or put a code back. A fill that succeeds with submit off leaves the values in the page, where Playwright MCP snapshots show a password in plaintext and Chrome DevTools MCP shows one bullet per character.
- Any local process can attach to a debugging port. The dedicated profile limits exposure to the sessions signed in there.
- acred never emits a TOTP secret, only codes, and never a passkey's private key, except sealed in a [backup](#backup), and the TOTP secret in an [export](#export).
- A [token](#tokens) keeps what opens another manager out of an agent's environment, and on the macOS keychain keeps the stored item out of reach. It does not contain an agent with a shell, which chooses the environment acred runs a command in, and an agent that debugs the browser still reads what the command's value fills.
- An [export](#export) is the one place where acred writes secrets in the clear. An agent with a shell can run `acred export` at a pseudo-terminal, answer its question, and, with `tui.reveal` set to `allow` by variable or file, read every password and TOTP secret from the file. `confirm` holds against it only where it cannot change the setting. The [MCP server](#account-changes-over-mcp), the extension, and the terminal UI have no export.
- A backup holds whole accounts, passkeys too, which nothing else hands out. An agent with a shell can run `acred backup`, or the terminal UI, at a pseudo-terminal, with `tui.reveal` set to `allow` by variable or file, choose the passphrase, and so have every password, TOTP secret, and private key at once. `confirm` holds against it only where it cannot change the setting, which is not a thing to rely on. The [MCP server](#account-changes-over-mcp) and the extension have no backup and no restore. A restore saves what is in a file, commands included, on the approvals that `account add` takes, and an agent with a pseudo-terminal can answer its questions, and approve where the terminal is how acred asks.
- The [terminal UI](#showing-and-copying) hands a stored secret back to whoever works it. A process that can run acred at a pseudo-terminal, such as an agent with a shell, can read usernames, codes, and, as `tui.reveal` allows, passwords and secret further fields, can change and remove accounts, and, by answering the question that names the site, can have a stored secret filled on another one. `confirm` does not hold against such an agent, since it can set `tui.reveal` for itself, by flag, variable, or file. It could already fill into a browser of its own making and read the page, so this makes an existing way shorter rather than opening the first. `confirm` guards against accidents, habit, and someone at an unlocked computer. An agent with the MCP server and no shell cannot work the terminal UI, but one that can run script in its browser can still read what is filled there.
- A shown value is on the screen for anything that reads the terminal, such as `tmux capture-pane`, a session recorder, or an agent in the same pane. A copied one is on the clipboard for every program that may read it, until it is cleared.
- What an agent that debugs a browser with the extension can reach goes by [`extension.reveal`](#showing-and-copying-in-the-popup), as it can ask the host from the worker or a page of the extension. Under `confirm` it can raise the question, and it reads the value only if the person approves it. Under `allow` it can have every password, secret further field, and current TOTP code, stored or printed by a command, which the host then runs, of any account whose name it knows, and never a TOTP secret or a passkey's private key. It could already fill an account and read the page, so `allow` makes an existing way shorter; keep the default where an agent is in the same browser. Under `deny` the host shows and copies none of them. Under no setting does it run a command to show or copy a username; what such a command prints reaches a page by a fill.
- A value shown in the popup is plaintext to an agent that takes a snapshot of the popup or its window at that moment. That is why it hides by itself, and why a copy does not go through the browser.
- A secret passes through the native host and the extension's worker on its way to the page, or to a popup that a person asked to show it, and from the extension's form to the host in a save. Neither logs it or keeps it outside the store, an error never repeats a username, password, TOTP secret, or field name or value, and the host sends a stored secret nowhere but into a realm whose origin acred checked, to the extension that asked to [show it](#showing-and-copying-in-the-popup), or to the clipboard.
- A debugger in the browser can also call `view`, and so read the username, unless a command prints it, and the further fields that are not secret of any account whose name it knows, whatever its sites.
- A debugger in the browser can also read what a person types into the extension's form. It can change what was typed before it is sent: the confirmation covers the operation, name, and origins, never the username, password, TOTP secret, or further fields. Where an agent is attached, save at the terminal.
- Any process of the same user can connect to the extension's socket and have the page script find, fill, and submit sign-in fields in tabs on granted sites, with values of its own, and the [passkey script](#passkeys) read and answer a passkey request of such a page, with a credential of its own. That is less than a debugging port gives, but an everyday profile had neither before.
- It can also open a new tab on a granted site, at a path of its choosing, without query or fragment.
- A process of the same user can also take an instance's name, with a socket of its own, and be handed what acred fills there, as it can with a CDP endpoint.
- An everyday profile holds a person's real sessions, and fills there land among them. Dedicated, least-privileged accounts matter more there, not less.

### Between the agent and the browser

acred does not stand between an agent and the browser, as a filtering CDP endpoint would. Give agents only accounts you would give them outright; an account set to `deny` or `confirm` is no exception against an agent with a shell.

- A shell is enough to get a password, without access to your browser. An agent can start a browser of its own, serve a made-up page as the account's site, and have acred fill it there, since the origin check believes the browser acred is pointed at. A browser tool that runs code on the machine, such as Playwright MCP's `browser_run_code_unsafe`, is a shell.
- Holding the agent's commands during a fill and hiding the request body would not contain it: a listener added to the page beforehand keeps what is typed.
- A filter cannot refuse script. Browser tools use it to navigate, snapshot, type, and click, and an agent's own script arrives by the same CDP methods.
- A debugging pipe would close the port, but only if acred started the browser, and none of the above changes.

Containment would take acred becoming the agent's only browser tool, with no script of the agent's in the page, over a browser it starts and verifies, with that rule and the accounts where the agent cannot reach them, which of the stores only the macOS keychain does. That is a different product. A filter would add a process to every agent's path, one that breaks as CDP and browser tools change, and still not make a real account safe to give.

## Clients

The terminal commands, the [terminal UI](#terminal-ui), the MCP server, and the [extension](#browser-extension) are the clients. Each calls the same operations, `list`, `fill`, `save`, `remove`, `rename`, `edit`, `view`, `reveal`, `backup`, `restore`, `import`, and `export`, which have one implementation and give the same result and error documents, except that only a person is given [usernames](#accounts-and-secrets). A client is an adapter with a grant: it decodes a request and encodes the answer, and an operation refuses with `not_permitted` what the grant leaves out. The prompts of the terminal stay in the terminal.

| Operation | Terminal                | Terminal UI             | MCP server                             | Extension                            |
| --------- | ----------------------- | ----------------------- | -------------------------------------- | ------------------------------------ |
| `list`    | yes                     | yes                     | yes                                    | yes                                  |
| `fill`    | yes                     | yes                     | yes                                    | in the tab, as `extension.fill` says |
| `save`    | yes, including commands | yes, including commands | as `--allow-save` permits, no commands | as `extension.save` says             |
| `remove`  | yes                     | yes                     | no                                     | as `extension.save` says             |
| `rename`  | yes                     | yes                     | no                                     | as `extension.save` says             |
| `edit`    | the setting for agents  | yes                     | no                                     | as `extension.save` says             |
| `view`    | no                      | yes                     | no                                     | yes                                  |
| `reveal`  | no                      | yes                     | no                                     | as `extension.reveal` says           |
| `backup`  | yes                     | yes                     | no                                     | no                                   |
| `restore` | yes                     | yes                     | no                                     | no                                   |
| `import`  | yes                     | yes                     | no                                     | adds only, as `extension.save` says  |
| `export`  | yes                     | no                      | no                                     | no                                   |

[`backup` and `restore`](#backup) are a person's at the terminal, in a command or the terminal UI, and [`export`](#export) is the command's alone. A backup writes every stored secret, sealed, and an export writes passwords and TOTP secrets in the clear.

`view` returns the username and what the metadata holds, and says which values come from a command. `reveal` returns one value of one account. Only a person's grants have them, those of the terminal UI and of the extension's own pages, so no command prints a stored secret; only an [export](#export) writes passwords to a file that can be read. A password or secret further field takes what `tui.reveal` or, in the extension, [`extension.reveal`](#showing-and-copying-in-the-popup) says, which covers a TOTP code there too, and is `not_permitted` without it. A username that a command prints is `not_permitted` to the extension under every setting. A further client, such as a desktop application, is one more adapter and one more column. It can also run the CLI with `--json`, which prints these documents already.

Each account records the client that saved it. Its `created_via` is `cli`, `mcp`, or `extension`, and `--allow-overwrite` is what lets the MCP server replace an account saved by another. An earlier build refuses to read an account saved by the extension.

## Transport

`internal/fill` does not speak CDP. It depends on two interfaces, which `internal/cdp` and `internal/extension` implement:

```go
type Browser interface {
	Pages(ctx context.Context) ([]Page, error)              // top-level pages: ID, URL
	Open(ctx context.Context, pageID string) (Realm, error) // realm running the page script in the page's current document
	CheckScripts() error                                    // refuses a browser that runs other scripts than acred's
}

type Realm interface {
	// Call runs one operation of the page script with one JSON argument. It returns ErrGone once the document has been replaced.
	Call(ctx context.Context, op string, arg any) (json.RawMessage, error)
	Close() error
}
```

All page logic of a fill is one script, [`internal/fill/page.js`](../internal/fill/page.js), which is part of the contract: CDP can be sent its source, but a content script may not evaluate a string, so the extension ships the same file. A fill refuses with `browser_unavailable` when the browser runs another build of this script or of [`passkey.js`](#passkeys) than acred was built with, as an extension [of another release](#releases-that-do-not-match) may. Element references stay on the object the script is called on, so only JSON crosses the transport, including the secret as an argument. A transport therefore needs three things: list pages, open a realm that page scripts cannot reach and that dies with its document, and run an operation in it. WebDriver BiDi's sandboxed realms have that shape. A [passkey](#registering) also needs the page's own world of the same document, which a transport's realm may offer besides, as both do.

| Name        | Reaches                                                  | Page IDs       | Bound by                            |
| ----------- | -------------------------------------------------------- | -------------- | ----------------------------------- |
| `cdp`       | a Chromium-family browser with a debugging port          | CDP target IDs | `--user-data-dir`, `--cdp-endpoint` |
| `extension` | a browser with the [acred extension](#browser-extension) | tab IDs        | `--extension`                       |

The browser binding selects the transport and the browser in one step, so there is no separate setting for the transport. `--target` takes whichever ID the bound browser lists. The page script tests and the sign-in, with a navigation that lands between the origin check and the fill, run against each.

A transport tells a document that went away from a connection that is lost. A page that navigated or a tab that closed is `ErrGone`: before the submit the fill is `navigated`, and from the submit on it is a sign-in that went through. A lost connection says nothing about the document, so it is never that, on an identifier-only step either: the fill is `browser_unavailable`, and its message [says whether the form was submitted and what is left in the page](#fill-and-submit). Over CDP a closed tab ends acred's session on it. Where the endpoint is the tab's own WebSocket URL, Chrome ends the connection with the tab and first says that its target closed (`Inspector.detached`, `target_closed`); a connection that ends without that is lost. A call that is cancelled or runs out of time keeps its own error, and the connection stays open.

acred cannot tell a browser that quits from tabs that closed, since Chrome closes the tabs first. A call in flight then is reported as for a closed tab, and the document is gone with the browser.

The seam removes acred's dependence on CDP, not the browser's requirements. Over CDP another browser must also let a second client attach beside the agent's tool, which has not been established for any browser outside the Chromium family.

## Browser extension

CDP needs a browser started with a debugging port, which a person's everyday profile does not have. The extension, for Chromium-family browsers, is a second way in. It changes nothing about the default: an agent's own browser is still reached over CDP, with nothing installed in it.

```
acred fill ── socket ──▶ acred native-host ◀── native messaging ──▶ worker ◀── port ──▶ page script
(store, origins, fill)   (started by the browser)                   (extension)        (content script)
```

- The extension is a worker, the page script as a content script, the [passkey script](#passkeys), a popup, and a settings page. [extension-ui.md](extension-ui.md) describes how they look and behave. It is both a transport and a [client](#clients). It stores nothing but its name. Its ID is fixed by a public key in its manifest. Its sources are TypeScript, and `task extension:build` bundles them into `bin/extension`, to be loaded unpacked, with the page and passkey scripts as they are; no release archive contains it, and it is not published to a store. `task extension:package` builds the [zip for one](development.md#chrome-web-store).
- The native host is acred itself, started by the browser when the extension connects and stopped when the browser closes the connection. The browser passes it the caller's origin as its first argument, which is how acred knows to run as `native-host`, and it refuses any extension but acred's.
- `acred extension install` writes the manifest that lets a browser start the host, naming the acred that ran, into the user data directory of each of Google Chrome, Chrome Beta, Chromium, Edge, and Brave that exists, or of the one `--browser` names. It writes nothing if a file of that name is not acred's. `acred extension uninstall` removes what `install` wrote. A browser started with another `--user-data-dir` reads manifests from that directory instead, which `install` does not write.

The open native messaging port keeps the worker running. After the host exits or refuses the extension, the worker reconnects with a growing delay of 30 seconds at the most, and a browser start starts it again, as does a change of tab while no retry is pending.

Messages in both directions are `{"id", "op", "args"}`, answered by `{"id", "result"}` or by `{"id", "error"}` with the error document of the CLI, each framed by a length in native byte order. The host asks the extension for `pages`, `frames`, `create`, `open`, `call`, and `close`, and the extension asks the host for `list`, `view`, `show`, `copy`, `fill`, `save`, `use`, `remove`, and `import`. Each side numbers its own requests: a message with an `op` is a request, and one without is an answer. The extension's first message carries a protocol version, the digest of its two scripts, its [release](#releases-that-do-not-match), whether it was loaded unpacked, the instance name, and the browser's product. The host greets each connection with that and its own release. The host reads no more than 8 MiB from the browser and 1 MiB from the socket, and sends the browser no more than 1 MiB, which is its limit. The worker answers a call whose reply would be too long with a failure, and reads both scripts again before each injection, refusing if either changed since it reported the digest.

A content script runs in an isolated world, the same kind of realm acred opens over CDP, so the fill is the same code. `Open` injects the script into the tab's main frame, or into one of the [frames](#frames) that `frames` listed by its document ID, where it opens a port to the worker, and `Call` is a message on that port. Each realm has its own object for the chosen elements. The browser closes the port when the document is replaced or the tab closes, which is `ErrGone`. A lost connection to the host is not: it is `browser_unavailable`, since the document may still hold what was filled. The origin is still read inside the realm and checked by acred, not by the extension.

A local acred process reaches the host through a Unix socket named for the extension instance, in `~/.acred/run`, which only the user may enter. The directory depends on `HOME` alone, which is all a browser can be counted on to pass the host. Both ends check that the other belongs to the same user. An instance is named for its browser, such as `chromium`, unless the person renames it in the extension's settings. A lock file held by the host keeps a second profile from taking a name in use, and lets the next host replace a socket that an earlier one left. A socket with no host fails to connect with `browser_unavailable`.

The socket carries six operations and nothing else: list pages, list the frames of one, create a tab, open a realm, call it, close it. A tab is [created](#opening-the-page) only on a granted site, or any process of the person's could open pages. A call runs an operation of the page script, or, marked so, of the [passkey script](#passkeys) in the page's own world of the realm's document. No account can be listed, viewed, saved, or removed through it, and no value shown or copied. Page URLs are given as [a person is shown them](#tab-and-account-selection), and acred shortens them where it answers an agent. A connection reaches only the realms it opened, which close when it ends, after the host has tried to [clear](#cleanup) those a fill was sent to.

The extension has access only to the sites a person granted, one at a time with "Allow agents on this site" in its popup, and never to all sites by default. Clearing it, or removing the site in the settings, takes the access back. `Pages` lists the tabs on granted sites alone. A fill on a tab of another site, or of an account none of whose origins was granted, is refused with `not_permitted`. The access a click on the toolbar button gives to a tab does not count for the socket, only for a fill the person [starts](#filling-as-a-person). The worker checks the grant again before each call, so revoking a site ends the realms open there with `not_permitted`.

### Releases that do not match

acred and the extension are updated apart, and nothing makes two releases work together. They go on working while the protocol version and the digest of the two scripts are the same in both, whatever the releases are called, and are refused with `browser_unavailable` otherwise:

- The host refuses an extension with another protocol version, and the popup shows why in place of the list. The host stays until the browser closes the connection, and answers each connection to its socket with the refusal and both releases, then closes it. It reads nothing from the socket and passes nothing on, so no page or account is reachable through it. The acred that connects writes the message from those releases and its own, so one that was updated meanwhile says that the browser still runs the old one. The worker replaces a host that refused it, so once the two match, it connects within 30 seconds, or when the popup is opened.
- An acred refuses a host with another protocol version, as the one the browser goes on running after an update of acred.
- A fill, also one from the popup, refuses an extension with other scripts. `details` has both digests, as `browser_script` and `acred_script`.

Each message names the release of both and how to update each, such as `acred 0.3.0 and its extension 0.2.0 do not match; update acred, such as with brew upgrade acred, update the extension with Update on the browser's extensions page, in Developer mode, then start the browser again`. For an extension that was loaded unpacked, as the browser says, it is to build that again from the source of that release and reload it. Starting the browser again is for both halves: it goes on running the old host, and holds back an update of an extension that keeps its worker running, as acred's does. A release is what the other end calls itself, so one without the shape of a release is `(unknown release)`.

An unpacked build takes its release from Git, such as `0.2.0-3-g1a2b3c4`, and a build of acred from a checkout is `dev`.

### Filling as a person

The toolbar button opens a popup that says, where an agent was [just refused](#activity) on the site, why, with "Open" for the account, or "Add account" where it lists none of the site. It lists the accounts that may be filled on the active tab's origin, which the browser gives, never the page: each name, its username, its origins, whether it has TOTP, and the host it was saved for where the page is [another](#one-account-across-a-website). Below them are all the other accounts, of which the popup is given the name and origins alone, no username, field, time, or setting for agents, in the same answer and from one read of the store. The browser takes no more than 1 MiB from a host, so of the others the answer holds, in the order of their names, as many as fit, and the number left out, which the popup says; the accounts of the site, those that cannot be read, and a refusal are whole. Where the tab shows no website, every account is one of the others. Choosing one of the others opens it and never fills it: whether an account may be filled on a page is decided by the host from the page's origin at the time of the fill, whatever the list said. The answer also says whether the page's origin could be saved, which it could not under `extension.save: deny`, or for an `http` site on another computer. An account that is `deny` for [agents](#what-agents-may-do-with-an-account) is listed, since the popup is a person's. The list holds nothing else of an account, beside the name of the one a [refusal](#activity) is of, even where that is for another site; [opening one](#changing-accounts) sends its further fields that are not secret. The list also sends the name alone of each account or token that [cannot be read](#an-account-that-cannot-be-read), on whatever site, if it shows one. Choosing one fills it in that tab. The shortcut, `Alt+Shift+F` unless changed in the browser's extension shortcuts, fills at once when exactly one account fits, and otherwise opens the popup. So does "Sign in with acred", which the right-click menu has wherever text can be typed on `http` and `https` pages; in a frame it too fills the tab's page, never the frame. Beside an account that cannot be read, which might fit too, neither fills. Each is the [`fill`](#interface) of the CLI with the tab as its target, so the origin check, field detection, TOTP queue, submit, wait for the secret to leave, [following](#following-a-sign-in), result, and failure codes are the same. Of a sign-in that did not end well the popup shows the `advice`, and of a `failed` one its refusal. Where the access the click gave ends, on a page of another origin or the browser's error page, it cannot tell which, says to look before another try, and the next click goes on. A sign-in that ends `done` closes the popup with `✓`, and one that leaves its first page `not_submitted` closes it without.

Beyond that, a fill that a person starts puts ease of use first. The person sees the page and can finish a form, so where acred cannot safely submit, it fills what is clear and leaves the rest to them. The client's grant says whether it is a person; the popup, the shortcut, the menu, and the [terminal UI](#terminal-ui) are, and `acred fill` and the MCP server are not, so an account's [setting for agents](#what-agents-may-do-with-an-account) applies to those two alone. The origin check is the same for all, and so are the refusals for fields acred cannot tell apart.

| The form                                           | A person's fill                                                                           |
| -------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| Sets a password, and asks for no current one       | fills [the new password](#registration), with no question of its own, and does not submit |
| Changes a password                                 | fills the current one, and does not submit                                                |
| Asks for more than the account has, such as a code | fills the rest, and does not submit                                                       |
| Takes no submit that acred can choose              | fills, and does not submit: the fields are in no form, or the button stays disabled       |

In the first two, the username is filled only into [the one input the site marks for it](#registration). A sign-in follows the `retry` of the [refusal of a new password](#detection), while a fill of listed fields, which only the [terminal UI](#terminal-ui) starts for a person, gets those fields or the refusal. In the last, what was written stays in the page and nothing is written twice, since a page may send a value as it is written; only where an input shows a secret, or the page has dropped what was written, are the secrets cleared and the fill refused. One further fill is tried at most, after the `retry`, and if it is refused, that refusal is shown.

A form asks for more when the form of a filled field holds an empty text input or code that acred has nothing for, even an optional one. An input that a person cannot see or reach does not count: one that is off the page, clipped away, transparent, a pixel wide or high, under `aria-hidden`, or left out of the tab order, as sites hide inputs to catch robots. Nor does a search box. This is decided before a secret is read or a code is reserved. As with any fill that does not submit, a secret further field whose input shows what is typed is refused; a code input that shows what is typed is filled.

After a fill that was not submitted, the popup closes, the first empty input of the form that counts above has the focus and is scrolled into view, or the last input filled if none is empty, and the toolbar button shows no `✓`, which means that the form was submitted. An unsent password stays in the page until the person submits or leaves. An agent's snapshot shows a password input as bullets, but a code as typed.

Not caught: an input that the page adds or reveals after the fields are detected, and one hidden in another way, such as under another element, which keeps the form from being submitted.

The fill runs in the native host over the browser's own stream and needs no socket, as a further connection of the relay with realms, limits, and request numbers of its own. The host is started by the browser, with none of acred's variables, so the store is the one the [configuration file](#configuration) selects, and a command of an account runs with the browser's environment.

The click, the shortcut, or the menu item gives the extension access to the tab, so the fill needs no grant of the site. The host marks the operations of its own fill with the tab, and the worker lets only those, for that tab and while that fill runs, use the access. Nothing from the socket carries the mark, so a socket client cannot use it. A site that was not granted stays unlisted and refused to the socket before, during, and after.

One such fill runs at a time, and another asked for meanwhile is ignored. It goes on if the popup closes, as it may while a fill waits a minute or less for a code. One that succeeds closes the popup, which gives the keyboard back to the page, and puts `✓` on the toolbar button for a few seconds. One that fails is shown by the popup [as a sentence without its code](extension-ui.md#failures), or if that was closed, marked `!` on the button and shown when the popup next opens. The worker keeps a failure in memory only, until it is shown, and it holds no secret. A shortcut or menu item that finds several accounts or none opens the popup instead of showing a failure.

#### Asking before a fill

By default a fill from the popup asks for nothing, so whoever sits down at an unlocked computer can sign in. `extension.fill` in the [configuration file](#configuration) is `allow`, the default, or `confirm`, under which the popup, the shortcut, and the menu ask [outside the browser](#the-confirmation) before each sign-in, in a line such as `fill the account "work" on https://github.com`, which [names a frame's site too](#frames). There is no `deny`: without filling there is no reason to install the extension. It is about a person's fills alone. An agent's goes by [the account's setting](#what-agents-may-do-with-an-account), and the two do not add up.

- The question comes where an agent's does: once the origin and the fields have passed their checks, and before a TOTP step is reserved, a command runs, or the secret is read. After the answer acred requires the account to be as before and checks the page again, so a page that left meanwhile gets nothing.
- The person has two minutes. Declined, unanswered, or impossible to ask, as on Linux, the fill is `not_permitted`, and no secret is read, no command runs, no code is reserved, and nothing is written to the page.
- One approval covers one [sign-in](#following-a-sign-in) on the origin it names, its later pages and [the further try](#filling-as-a-person) included; a page on another origin is asked about too. The next click or key press asks again.
- The approval of a save covers the fill that [follows it](#signing-up-and-changing-a-password). Where the save took none, as under `extension.save: allow`, the fill asks. "Fill again" under `extension.save: confirm` asks whatever this setting says.
- The popup may close behind the question. The fill goes on without it, and how it ended is marked as for any fill.
- The browser starts the host with none of your shell's variables, so the setting has to be in the file the host reads, by default `~/.config/acred/config.yaml`. `acred doctor` [warns](#doctor) where that file and the one doctor reads differ in it, whichever of the two says `confirm`.

It is not a lock. `acred fill` and the [terminal UI](#terminal-ui) do not read it, and whoever can open a terminal can also change the file. The extension's settings page does not have it, because an agent that debugs the browser could change it there. Such an agent can still overwrite the file, as for [`extension.save`](#changing-accounts).

Nothing a page does can list, fill, show, copy, or change an account. The content script takes messages only over the port it opens to the worker, the worker takes `list`, `view`, `show`, `copy`, `fill`, `open`, `save`, `use`, `remove`, `change`, and `refill` only from the extension's own pages, and [`import`](#importing-in-the-extension) only from its settings page, and answers every message of theirs, it tells what runs and how it failed only over a port that such a page opens, and the extension names no `externally_connectable` or `web_accessible_resources`. Names and messages go into the popup as text.

### Signing up and changing a password

The popup makes passwords, saves them, and fills them into the form that sets one. The account is **saved first, then filled**: where the site refuses, the account is there to try again with, and the [previous password](#previous-passwords) is kept. acred fills and the person submits, since such forms have terms, choices, and captchas.

- **New account:** "Generate", beside the password of a new account's form, has the input say "Generated when saved"; typing replaces that. Saving fills the username and the new password into the form of the tab that sets one, if the tab is a site of the account. The username goes only into [the input the site marks for it](#registration). With no such form the account is saved and nothing is filled, and where the popup has a site it says "Saved; nothing was filled", or the popup opened next does where this one closed behind the question. A form with a single unmarked password input is one of these, since it cannot be told from a sign-in. A tab that acred cannot read is another: an error page, a PDF, a web store, or a site the extension has no access to. On the browser's own pages the popup has no site, and so no new account to add.
- **Change:** an account's view has "Change password" where the account may be filled on the tab and has a stored password, which no command prints. It fills the old password into the input for the current one, if there is one, and the new one into the others. Everything else of the account stays, as in an [edit](#editing-an-account).

The page is read before anything is saved, so that a form acred cannot be sure of changes nothing:

- The new password's inputs are found by the rules of [registration](#registration), with an unmarked current one set aside. The one other password input of the form, if any, is the current one, on the conditions below; one that shows and cannot be filled refuses the form.
- A mark, `new-password` or `current-password`, says which an input is. Where the new password's inputs are marked, an unmarked current one is judged by what a person reads, each label, `aria-labelledby` and `aria-label` text, and placeholder with words in it being a phrase for it or "password" and one of these, its name, or its ID such a phrase, whatever else its name, ID, or title says.
- Without marks, every label, `aria-labelledby` and `aria-label` text, title, placeholder, name, and ID of an input that says anything, as a name of one or two letters does not, is word for word a phrase for the current password, the new one, or its confirmation, in English, German, French, or Spanish, and they agree, as "Enter your old password", "Nouveau mot de passe", or `password_confirmation` do. The words are "password", "Passwort", "Kennwort", "mot de passe" or "mdp", and "contraseña"; for the current one "current", "old", "existing", "previous", "aktuell", "bisherig", "alt", "actuel", "ancien", "actual", "anterior", and "antiguo"; for the new one "new", "neu", "nouveau", and "nuevo"; and for a confirmation "confirm", "repeat", "retype", "re-enter", "verify", "bestätigen", "wiederholen", "confirmer", "répéter", "confirmar", and "repetir", with their other endings, a few like them, and small words such as "your" or "Ihr". Words written together count, as `oldpassword`. A small word of another language, such as "su" or "del", and also "alt" and "actual", counts only beside that language's word for a password; "Verify", "Verification", "Check", "again", and "erneut" only beside a word for one. A name or ID may also hold words that say only how the form was built, such as `update`, `mat-input-1`, or `ctl00$MainContent$`. A text that says no more than "password", a required mark, or a least length refuses nothing, nor does a button or an icon in a label; any other word, or a text of more than 200 characters, refuses the form. A description (`aria-describedby`, `aria-description`) is not read, since it holds hints. Each kind is there at most once, in any order. A sign-up may call its new password no more than "Password"; a change may not.
- An input marked `new-password` that has a word such as "current" or "old" anywhere is refused, and so is one marked `current-password` that says "new". A title says so only as a whole phrase, and not as a hint such as "Must differ from your current password". Two with no current one are filled only if the first says "new", or is so marked and says "password", and the second that it confirms. Two so marked are also filled where the second starts by saying that it repeats, and differs from the first in nothing else, or the first says "new" and the second does not say "verify".
- Where an input's `maxlength` is from 12 to 23, the password has that length. Under 12 is refused, with the limit, and so is a `minlength` above the length. Limits that change so while the person is asked save nothing.
- A `pattern` or `passwordrules` is not read. A password that does not meet one is saved and filled, and the site refuses it at the submit: its previous password is still kept, and "Use again" in the account's view puts it back.

A password of 24 characters is about 147 bits, and one of 12 about 73.

Once the save is approved, acred checks the page once more before it saves, and where nothing is asked it checks right before the save. A page whose form left meanwhile gets nothing saved. A form that sets a password is never taken to have sent itself only because it is gone: where it leaves during the fill, the message says that the password is saved and not filled. Any failure once the new password was put into the page, or that leaves unknown whether it was, says that the site may have it and to look at the page first, before the offers below.

**The generated password does not go through the popup.** The host makes it, saves it, and sends it to the page as it sends any password: in the call that fills, which passes through the worker. No other message to the popup or the worker holds it.

A password is one fill: it is never [followed to a next page](#following-a-sign-in), so the result has no `ended` or `steps`, and its [record of activity](#record-of-activity) has no `submitted`.

In a [window](#the-popup-in-a-window) that the popup opened, "Generate" and "Change password" act, as its fills do, on the active tab of the browser window it was opened from, and are refused, saving nothing, where that tab is not at the page listed. A window that holds only the form turns into one of the list where something was saved and not filled, which has the offers.

One approval covers the save and the fill; where the save took none, [`extension.fill: confirm`](#asking-before-a-fill) asks before the fill. The click's access to the tab lasts while the tab stays on the site, so one fill runs at a time and the save shares it. After the fill the popup closes, the focus goes where it does after any [fill that is not submitted](#filling-as-a-person), and the toolbar button shows no `✓`. Choosing a saved account on such a form does what it did: it fills what is stored and changes nothing.

Where the fill fails after the save, the message says that the new password is saved, and the popup offers "Fill again" and, after a change, "Restore old password", which is ["Use again"](#previous-passwords). The offer is shown with the failure; the account's view has "Use again" after that. While the worker knows that an account's saved password was not filled, until it is filled, put back, or replaced, or signs in when the account is chosen and the page that follows asks for no password, or the account removed, "Change password" fills that one again and makes none, since another would in time drop the one the site has from those kept. The worker forgets when the browser stops it, so put the old password back with "Use again" before changing it then.

"Fill again" saves nothing, yet writes what was saved, after a change with the previous password, so it counts as a change: `extension.save: deny` refuses it, and `confirm` asks before it, in a line such as `fill the account "work" on https://example.com, with the password it had before too`. Under `allow` it asks as [`extension.fill`](#asking-before-a-fill) says. An account with no stored password is refused.

Agents cannot do this. No MCP tool or command makes a password and fills it together with the old one, and an agent's fill never gets a [previous password](#previous-passwords). A `save_account` that `--allow-overwrite` lets replace an account, followed by a fill of `new-password`, sets a new one without the old one in the form. As with the rest of the popup, this is no lock against an agent that debugs the browser, which can press these buttons and submit the form itself, and so replace the password of a site the person is signed in to:

- Under `extension.save: confirm`, the default, nothing is saved or filled, by `change` or by `refill`, without the person's yes to a question that says what changes or is filled, as `change the password of the account "work" for https://example.com`. A yes gives such an agent the old and the new password, which it can read in the filled inputs.
- `extension.save: allow` gives up that question: the agent can do all of it with nothing asked. `extension.fill: confirm` then still asks before the fill, which is after acred has stored the new password, with the old one kept.
- `extension.save: deny` refuses both, and `refill`, by which "Fill again" fills a saved password.

### Changing accounts

The popup opens, adds, edits, and removes accounts with a form of its own, never markup placed in a site, and the settings page [imports a file](#importing-in-the-extension) of them. An opened account offers to [open its page](#opening-the-page). On one of another site it also offers "Add this site", which opens the form with the tab's origin added and marked new, not yet saved: an [edit](#editing-an-account) like any other, approved as one, and no operation of its own. A new account is offered the origin of the tab the popup was opened on, and the form shows each site as the origin that will be saved, with the path of the [page to open](#opening-the-page) on one of them. A popup closes when it loses focus, as it may to a confirmation, so the worker carries a change on without it and marks how it ended as it does for a [fill](#filling-as-a-person). A person who has to leave to copy something can [open any view of the popup in a window](extension-ui.md#open-in-window) of its own, whose address holds the view, the account's name, with the site that "Add this site" added, or for a new one the name, the sites, one with the [page to open](#opening-the-page), the origin of the tab, the number of the browser window it was opened on, and no value or other input that was typed. From there a list or an account lists for and fills the active tab of that browser window, and fills nothing where that tab is no longer at the origin listed. The form is sent no stored secret; only ["Show"](#showing-and-copying-in-the-popup) is.

- `view` takes a name and returns `alias`, `origins`, `saved_at`, `agents`, `match` for each site that is not `website`, and `fields`: each value's name, whether it is secret or from a command, and the value itself only for the username and a further field that is not secret. `may` holds `show` and `copy` where they are possible for a secret, and `asks` says that the person is asked first. `previous` holds when each [previous password](#previous-passwords) was replaced. `opens` is the [page to open](#opening-the-page), and `page` is the same where the form shows it in the row of its site. It runs no command.
- A save takes a name, origins, and at least one of a username, a password, a TOTP secret or `otpauth://` URI, and a [further field](#further-fields), with `agents`, `match`, the [choice](#one-account-across-a-website) of each site, and `opens`, the [page to open](#opening-the-page), which is refused on no site of the account. Further fields are `fields` and `secret_fields`, objects of names to values, as `save_account` takes them. Without `replaces` it creates, and is refused if the name is taken. A new account whose username the website already has is [refused](#one-account-across-a-website) with `duplicate_account`, naming that account, unless the request says `anyway`. It takes no commands and no `--allow-http`: a request that names anything else, or has a key twice, is refused, not ignored. For an `http` site on another computer, the refusal [gives the `account add` command](extension-ui.md#failures) that saves it. The refusals repeat no username, password, TOTP secret, or field name or value.
- With `replaces`, the name and `saved_at` that `view` gave, a save is an [edit](#editing-an-account): `keep` names the values that stay as stored, and what is neither given nor kept is removed. `created_via` stays `cli` for an account made at the terminal, which alone may hold commands. Any other becomes `extension`, so that `save_account` can no longer replace what a person has edited.
- Saving asks for no site access. The person's own fill needs none, and giving it to agents is a decision of its own.
- `use` takes the name, the `saved_at` that `view` gave, and the `replaced_at` of a [previous password](#previous-passwords). It is a change as `extension.save` says.
- A removal takes the name, and a second press of its button. It is refused for an account with a [passkey](#passkeys).
- While a save is sent the form's inputs are disabled and keep what was typed, and they keep it if the save fails. The form is emptied when a change is made and when the person leaves it, and what was typed is kept nowhere else. No form of the extension's pages can be submitted by the browser itself, which would put what was typed in the URL: each has `method="dialog"`, which outside a dialog goes nowhere, since the content security policy's `form-action` does not stop a submit to the extension's own pages.

What a write path can do is remove an account, or save an attacker's credentials for a real site. An agent with a debugger in the same browser can operate the page and call the host from the worker. The person therefore chooses what a change takes, with `extension.save` in the [configuration file](#configuration). The host reads it for each request.

- `confirm`, the default: the host asks outside the browser before it changes anything. A refusal, or no answer within two minutes, is `not_permitted` and changes nothing, as is a platform with no way to ask.
- `allow`: changes apply without asking, for a browser that no agent debugs. One that [lets more happen](#editing-an-account), such as a new site while a secret is kept or letting agents do more, is still asked about.
- `deny`: the extension saves, removes, and imports nothing.

Any other value is a usage error.

What the confirmation does not hold against:

- An agent with a shell, which can edit the configuration.
- An agent with the browser's debugging port, if it goes after the configuration: CDP's `Browser.setDownloadBehavior` lets it download a `config.yaml` with `save: allow` over the user's. It cannot answer the question, but it can stop it being asked. acred has no place for the setting that such a download cannot reach.
- The values of a save. The person approves the operation, name, and origins, and a debugger can replace the username, password, or TOTP secret in the page or the worker before they reach the host.
- A hasty answer. An agent can withdraw the person's question, by ending the connection, and raise its own, so read the line before answering.

#### The confirmation

The host builds what is shown, from values it has validated: the operation, the name, every origin, and for an edit each thing it changes. It is one line, such as `change the password of the account "bank" for https://bank.example` or `let the account "bank" also be filled on https://id.bank.example, and change its password`, and it names values, which are quoted as a name is where they are further fields, and never shows one. A changed choice for a site is said as the setting, by its name in the form, such as `set https://bank.example to "Only this host" in the account "bank"`, and not as what it changes, which depends on the other sites; one that newly lets agents use a whole website says that instead. A field that is no longer secret is said to be, since agents can list it from then on. An edit that does several things, letting agents do more among them, says all of them in that one line and asks once, since dialogs in a row are approved without being read; one that is too long is refused with the advice to change less at once. That of a [rename](#renaming-an-account) on its own names both names and no site: `rename the account "github" to "work"`. The extension renames by an edit, whose line names the sites too. A name is quoted, with anything but printable ASCII written as `\uXXXX`, so that no invisible, lookalike, or right-to-left character can forge or hide part of it. A name over 64 characters so written, or a line over 400, is refused and not cut, since macOS cuts a long reason without saying so. Such an account is changed at the terminal, which [saves no command](#other-credential-managers) for it either.

- One question is open at a time among all the hosts, terminal UIs, and other acred processes of a user, those [about agents](#what-agents-may-do-with-an-account) included. Another change asked for meanwhile is refused, not queued.
- [Asking before a fill](#asking-before-a-fill) puts the same dialog, and is one of the questions that are open one at a time.
- The host writes what it asked about. It asks before it takes the save lock, which is never held while a person answers, and under the lock requires the account to be as it was when asked: absent, or saved at the same time. Otherwise the change is refused, to be asked for again. `extension.save` is read again after the answer, so a `deny` set meanwhile holds.
- The question is withdrawn, and nothing changes, when the browser closes the host's connection, as a browser that quits or a renamed instance does. An approval given before the host learns of it stands, for the change that was shown.

The [terminal UI](#showing-and-copying) asks the same way before it shows or copies a secret, in a line such as `copy the password of the account "github"`, and `esc` or quitting withdraws the question. So does the [popup](#showing-and-copying-in-the-popup), whose question is withdrawn when the browser closes the connection.

On macOS the question is the system's LocalAuthentication dialog, answered by Touch ID, an Apple Watch the person has set up to approve requests, or the login password, with a context of its own each time so that no earlier unlock answers it. It is reached without cgo.

On Linux, and elsewhere, `confirm` refuses. A desktop notification with Allow and Deny actions was considered. It would hold only where the notification service offers actions and nothing confined to the browser can answer them, and neither has been established on a desktop, so acred does not rely on it.

### Scanning a TOTP QR code

"Scan", beside the form's TOTP secret, reads the QR code that a site shows when a person turns on two-factor sign-in. It is there only where the browser's `BarcodeDetector` reads QR codes, which not every browser or system has.

- The press takes a picture of the visible part of one tab, the active one of the window the popup is on, with `captureVisibleTab`. The [click, shortcut, or menu item](#filling-as-a-person) that opened acred on that tab allows it, and the extension asks for no further permission. A tab that acred was not opened on, or that has since gone to another origin, is refused until acred is opened there. Nothing else takes a picture: no message from a page or a content script does.
- Of the codes in the picture, those that start with `otpauth://totp/` count, and the same text twice is one. Exactly one goes into the TOTP input as a paste would, masked, and no other input changes. With none, or several, the form says so and is not changed.
- The picture and what was read stay in the popup. Neither goes to the worker, storage, a log, an error, or an address, and the host gets the text only as the TOTP secret of a save.
- **A page decides what its QR code holds.** It can be any text: a URI that the host refuses, or the secret of another account or of an attacker's. acred does not compare its name or issuer with the site, and a person who saves it gets codes from what the page gave.
- No MCP tool or command scans. An agent that debugs the browser can already read the QR code in the page; what it cannot do is save it without what [`extension.save`](#changing-accounts) takes.

### Showing and copying in the popup

An account's view has "Show" and "Copy" beside a password, a secret further field, and the current TOTP code, whether stored or printed by a command. A [passkey](#passkeys) has neither, and the TOTP secret is in no answer.

What they take is `extension.reveal` in the [configuration file](#configuration), which the host reads for each request, and no flag or variable overrides: `confirm`, the default, asks with the [system's dialog](#the-confirmation) each time, in a line such as `show the password of the account "github"` or `copy a TOTP code of the account "github"`; `allow` does not ask; `deny` refuses. Under `deny`, and under `confirm` where acred cannot ask, as over SSH and on Linux, the view has neither button. A username and a field that is not secret are already in the view, which copies them itself, and need no approval. A username that a command prints is not in the view, and is neither shown nor copied.

- `show` and `copy` take the name, the field, and the `saved_at` that `view` gave, and refuse an account that changed since. With `replaced_at`, the field is `password` and the value is that [previous one](#previous-passwords).
- The host checks the setting and the account, then asks, then reads the setting again, and only then reads the secret, runs a command, or reserves a code. Declined or unanswered, it does none of the three.
- A code comes from the [TOTP queue](#totp-queue), so that no fill is given the same one, and has at least 10 seconds left when it is first given. Showing or copying again while it is valid gives the same code, and under `confirm` asks again.
- `show` answers `value`, and `expires_at` for a code. A shown value hides after 45 seconds or when its code ends, on "Hide", and when the view is left, and the page then no longer holds it. It draws the value's line breaks and tabs, and any other character that is not seen or reorders its neighbors as its code.
- While the person is asked, "Back" and the "Hide" of a value that is shown work. Leaving the view does not withdraw the question: the answer to a show is then dropped and nothing is shown, and an approved copy is still made.
- `copy` answers the field's name and no value: the host puts it on the macOS pasteboard, marked `org.nspasteboard.ConcealedType`, and clears it after 45 seconds and when the host ends, unless something else was copied since. A host that is killed with `SIGKILL` clears nothing. The host does not copy off macOS or with `SSH_CONNECTION` or `SSH_TTY` set, and the view then has no "Copy" for a secret.
- The popup may [close](extension-ui.md#view-add-edit-and-remove) while the person is asked. A copy is then made all the same. A value to show is dropped, the toolbar button shows `!`, and the popup is not opened again.

## Passkeys

An account can hold a passkey of its own. acred makes the private key, keeps it in the store, and never sends it to the browser; no operation returns it, and only a [backup](#backup) writes it out, sealed. An [export](#export) leaves it out. [Registering](#registering) one and [signing in](#signing-in-with-one) with it work over CDP and [through the extension](#browser-extension), for the CLI and the MCP server. The extension's popup, shortcut, and menu, and the [terminal UI](#terminal-ui), offer neither.

A passkey is for a secure context on a host name: an `https` page, or a `localhost` name over `http`. acred refuses any other page before it goes into it, such as an `--allow-http` site or an IP address, `127.0.0.1` included, with `passkey_refused`.

### Registering

acred does not take over a passkey that is already in a phone, a security key, or a password manager. A person signs in once by their own means and adds one for acred, in two calls, since the site asks for it by calling `navigator.credentials.create()` when a button is pressed and acred runs no daemon:

1. `acred fill <name> --only new-passkey`, or `only: ["new-passkey"]` over MCP. acred checks the tab as for any fill, replaces `create()` for passkey requests in the current document, and reports `passkey.status` `waiting`: nothing was filled. The name is optional, as for any fill. `new-passkey` is listed alone, without `--submit`.
2. The person or agent presses the site's button. The page's call stays pending.
3. The same command again. acred reads the request, checks it, makes the key, saves it in the account, and answers the page, with no attestation. The result has `filled: ["new-passkey"]` and `passkey`, with `status` `added` or `replaced`, `rp_id`, `algorithm`, and `classical`. With no request waiting it reports `waiting` again.

Before it saves or answers anything, acred requires all of:

- the document's origin, read in the isolated world as for every fill, to [fit the account](#one-account-across-a-website);
- the requested relying party ID, which is that origin's host when the request leaves it out and may not be empty, to be that host or a parent of it that one party registered, so never a parent that is a public suffix. A host that is itself one, such as `github.io`, may be its own, as in a browser. The browser no longer checks this, so acred must;
- one waiting request. The script says only that there are several, and one operation of it refuses them all;
- a user ID of 1 to 64 bytes, an algorithm acred has, and no demand for a security key (`authenticatorAttachment: "cross-platform"`);
- the site's list of excluded credentials not to hold the account's passkey.

A request whose options the browser's own `create()` cannot read, such as a `challenge` that is no buffer or a `null` list of credentials, fails in the page with the browser's error before acred holds it, so the next call reports `waiting`. acred has the browser read them by passing all of them to its `create()` with the signal replaced by one that is already aborted, which makes no passkey and shows nothing.

acred ignores the extensions it does not know, as WebAuthn allows, even where Chromium refuses a request over one. It refuses two, with Chromium's error, since the page asks for a failure or for another kind of signature: `enforceCredentialProtectionPolicy` and a `payment` that has `isPayment` in `create()`, and any `payment` in `get()`.

Browsers differ on `payment`. Chromium has the extension on macOS, Windows, and Android, and there refuses it as above. On Linux and ChromeOS it is off: Chromium ignores it as one it does not know, and the call waits for an ordinary passkey. `PublicKeyCredential.getClientCapabilities()` says which, as `extension:payment`. acred refuses it in either, since the site would otherwise take an ordinary passkey for one made for payments.

Where Chromium has the extension, it accepts a `create()` that asks for what a payment passkey needs: a platform authenticator, a discoverable credential, and user verification. It shows no dialog of its own for it and hands it to its platform authenticator. Google Chrome on a Mac has one, Touch ID, so macOS asks the person, and the call waits for the answer. While the screen is locked macOS refuses at once, and the call fails with `NotAllowedError`. Chromium 159 on the same Mac says it has no such authenticator, and its call waits. acred refuses the request with `NotSupportedError` in each, before any authenticator sees it.

A request that fails one of the checks above fails in the page too, as a browser's refusal does, and `create()` is put back. The browser takes an empty challenge or user ID, and acred refuses both. acred writes the origin it checked into the signed data, never one the page reports. It takes hold of the page's world between two readings of the origin, and reads the request and answers only through that hold, so a navigation in between stops it.

The site is told that a user was present, which every site requires, and, only if the site requires it, verified. Nobody is there at that moment, and WebAuthn allows neither claim without the act. The consent is given beforehand, by adding the passkey or by permitting the agent to save one, but the site is told more than a password tells it. The signature counter is always 0, which means there is none, as with synced passkeys, so agents that sign in at once have nothing to keep in step. The passkey is said to be [eligible for backup, and not to be backed up](#backup-flags). The page is told it is a discoverable credential of an authenticator on this device (`platform`, transport `internal`).

Saving is permitted as for any change to an account: the terminal may, and the MCP server needs `--allow-save` patterns that cover the account's sites and the page's, a matching `--allow-save-alias` if any is given, a name inside [`--account`](#which-accounts-a-server-uses) if any is given, and `--allow-overwrite` for an account not saved over MCP. It keeps the rest of an account, its [setting for agents](#what-agents-may-do-with-an-account) included, as a change of that setting keeps the passkey. An agent adds none to an account set to `deny`, and under `confirm` the person approves it first, once the page has asked and nothing else refuses it: `let an agent add a passkey on https://github.com to the account "work"`. The save of the key then begins within the [55 seconds](#what-agents-may-do-with-an-account) of the call or not at all, and once they have passed without it the page's request is left waiting. An account has one passkey, so a second registration replaces it. acred asks at the terminal before it does; `--yes` skips the question and is required without a terminal or with `--json`. The MCP server cannot ask, so it refuses with `not_permitted`, and the page's request waits for the terminal. A site that lists the passkey as excluded is refused before anything is asked.

An [edit](#editing-an-account) keeps it. No other save drops a passkey without saying so: `account add`, `account rm`, `restore`, and removal in the terminal UI name it in their question, and [`save_account`](#account-changes-over-mcp) and the extension refuse to replace an account that has one; the extension refuses to remove it too.

The replacement of `create()` runs in the page's own world, since the page has to call it. `page.js` cannot do this from the isolated world, so it is a second script, [`passkey.js`](../internal/fill/passkey.js), which [each transport](#the-script-in-the-pages-world) runs there. acred puts the browser's function back once it has answered, or when the page aborts the request or its `timeout` passes, and in any case 5 minutes after the first call, whether or not the page ever asked. A call still waiting then fails as a declined one does. After an abort it stays for the rest of the page's turn, so that a site which aborts its earlier request just before the next one, as a second press does, is still held. Until then the person cannot add a passkey of their own in that document. A request for conditional mediation, which registers without the person asking, is left to the browser, as is one that asks for a `password`, `federated`, or `digital` credential beside the passkey.

The page gets objects of the browser's `PublicKeyCredential` and `AuthenticatorAttestationResponse` types. Their inherited getters and methods throw `TypeError` on an object the browser did not make, so acred defines every one, `toJSON()` and `getClientExtensionResults()` included. The only extension it answers is `credProps`, and only here.

The key is saved before the page is answered. A save that failed although the key was written and is in use is a save: the page is answered, also when it ended after the time of the call. One of which the store cannot tell whether it takes is not: the page's request is refused, and the account is saved again with the passkey that was there, or without a first one, which also stays in use over the save that may yet take. The error says that the old one was kept, or, if that save fails, that it may be lost and how to find out. An answer that acred cannot confirm is treated one way, whatever the reason: the page stopped waiting, navigated, or closed, the call timed out or was cancelled, the connection was lost, or the reply made no sense. If the account had a passkey, acred puts it back. Registering another takes nothing away at the site, so the old one still works; the error says that it was kept, and that the site may now list a second one, which can be removed there. If putting it back fails, the error says that the old passkey is lost, or, when the store cannot tell whether the write takes, that it may be lost, and what to do. A store that saved it and then failed has put it back, and the error says that it was kept, followed by what the store could not do. If taking out a first key fails, it says what to do too. If the account had none, the new one is kept, since the site may have it, and the error says to check on the site. Only when the page says that it had stopped waiting, so that nothing was given to it, is that first one taken out. Where no account holds the new key any more, as when the account was removed meanwhile, nothing is put back or taken out, and the error says that the key went with the account. A store that does not yet show a save of which it cannot tell whether it takes says nothing of the account, which is gone only if no account has its name, the new key, or the older one; the error then does not say that the new key was saved. Without an older passkey a renamed account looks the same, so the error says that no account has the name any more, and to look for it before adding it again. One registration runs at a time, from the save of its key until the key is confirmed, put back, or taken out, under a lock of its own beside the save lock, so that no registration replaces a key while another is still to confirm or undo it. Another one, of any account, waits up to 10 seconds for the lock before it reads an account, and again before it saves, and is then refused with `store_unavailable`. The lock is free in between, so it may read a key that another then puts back or takes out. One whose account changed since it read it saves nothing, and says whether the account still has the passkey it read. All of this holds while acred runs: one that is killed between the save and the answer leaves the new key, which no site may have, in the account, and an older passkey is then lost. A site that rejects a registration after receiving it leaves acred holding a key the site does not know, and after a replacement the old one is gone: add it again.

Not covered: a page that asks as it loads, before acred is there; code that kept its own reference to `create()` beforehand; a site that shows its button only where the browser reports an authenticator of its own (`isUserVerifyingPlatformAuthenticatorAvailable()`); a relying party ID on another of the site's domains (related origins); and a site that requires attestation.

### Signing in with one

A site asks for a passkey by calling `navigator.credentials.get()`, and a sign-in takes two calls in the same way:

1. `acred fill <name> --only passkey`, or `only: ["passkey"]` over MCP. acred checks the tab as for any fill, replaces `get()` for passkey requests in the current document, and reports `passkey.status` `waiting`: nothing was filled. The name is optional, as for any fill. `passkey` is listed alone, without `--submit`. An account that has no passkey is `no_value`, and nothing in the page changes.
2. The person or agent presses the site's passkey button. The page's call stays pending.
3. The same command again. acred reads the request, checks it, signs, and answers the page's call. The result has `filled: ["passkey"]` and `passkey`, with `status` `signed`, `rp_id`, `algorithm`, and `classical`. `signed` says that the page took the answer, not that the site accepted it. With no request waiting it reports `waiting` again.

Before it signs, acred requires all of:

- the document's origin, read as for [registering](#registering), to fit the account, on a page that may have a passkey;
- the requested relying party ID, by the same rules, and the origin's host when the request leaves it out, to be the one the passkey was registered for;
- one waiting request. The script says only that there are several, and one operation of it refuses them all, but for one that another call is signing;
- no other call signing that request;
- a challenge of 1 to 1024 bytes;
- the request's list of allowed credentials, if it has one, to hold the passkey's;
- under [`confirm`](#what-agents-may-do-with-an-account), the person's approval of an agent's sign-in.

An account set to `deny` is refused to an agent as for any fill. Options that the browser's own `get()` cannot read are refused by it, [as for `create()`](#registering). A request that fails one of the checks, or whose question is declined, fails in the page too, and `get()` is put back. acred writes the origin it checked into the signed data, never one the page reports, and retries nothing.

One request is signed once unless the page itself interferes, which gains it nothing that asking again would not, and this holds also among several acred processes. Before it reads the key, a call takes the request from the script in the page, and another call that wants it meanwhile is `passkey_refused` and signs nothing; one that comes after the answer finds none and reports `waiting`. A call that ends without sending an answer gives the request back. One that is killed cannot, so the page keeps it for that call for 30 seconds, after which a later call can sign it; a call signs only within 15 seconds of taking it. A call killed after it signed, before its answer reached the page, may so be followed by a second signature once the 30 seconds are over, as may one whose answer was lost on the way. A call that runs out of time after it signed sends nothing and gives the request back at once. In each case only one signature reaches the page.

acred takes hold of the document between two readings of the origin, and confirms after the question, before it reads the key, that the same document still waits for the same request. One that was replaced meanwhile is `navigated`, and nothing is signed; a later call starts again in the new document. After an approval, nothing is sent to the page once the [55 seconds](#what-agents-may-do-with-an-account) of the call have passed; the fill is `out_of_time`, and the page's request is left waiting. When acred has signed and cannot confirm that the page took the answer, as when the page is too busy to reply in time, the error says so and to check whether it signed in, since the page may still receive it.

It claims a present and verified user [as registering does](#registering): present always, verified only if the request requires it, on the consent given beforehand. The signature counter is 0, the [backup flags](#backup-flags) are as registered, and the response carries the user ID given at registration, so a site that asks without naming the account can find it. acred answers no extension here. The private key is read from the store into acred and used there; the page is sent only the client data, the authenticator data, the signature, the credential ID, and the user ID.

The script and the rules for putting the browser's function back are those of registering, for `get()` apart from `create()`: acred puts `get()` back once it has answered, when the page aborts the request or its `timeout` passes, and in any case 5 minutes after the first call, whether or not the page ever asked. Until then the person cannot use a passkey of their own in that document. A call that fails without settling the page's request, such as one that was cancelled or ran out of time, leaves it to those limits. A request for conditional mediation, which the page makes to offer passkeys in a field's autofill menu, is left to the browser, as is a silent one, one that has `uiMode` or asks for another kind of credential beside the passkey (`password`, `federated`, `identity`, `otp`, or `digital`), and so is every later call of a function the page kept from acred.

Not covered either: a page that offers a passkey only in that menu; code that kept its own reference to `get()` before acred was there; a page that asks as it loads; and a site that needs an extension, such as `prf`.

### Backup flags

The authenticator data of a registration and of a sign-in has two flags for backup:

- **BE** (backup eligible) is 1: a [backup](#backup) of acred's can copy the private key to another machine. WebAuthn counts an export as a way of backing up, and fixes BE when the passkey is made, so acred stores it with the passkey, in the account, and each sign-in says what is stored. A rename, a change of the account, a backup, and a restore keep it. A passkey stored without it was registered with BE=0 and goes on saying so, since a site compares the two; replacing it with `new-passkey` registers one with BE=1.
- **BS** (backed up) is always 0. acred does not know that a copy exists: it may have made a backup, but not whether the file is still there, and WebAuthn says [not to set BS when that is uncertain](https://www.w3.org/TR/webauthn-3/#sctn-authenticator-data). A site that reads 1 may take it as leave to [drop other ways to sign in](https://www.w3.org/TR/webauthn-3/#sctn-credential-backup), such as the password.

So a site is told that the passkey can outlast this machine, and is not told that it will. It may still ask for another way to sign in. A site that accepts only passkeys that stay on a device may refuse acred's, by BE=1, as [NIST SP 800-63B lets a verifier do](https://pages.nist.gov/800-63-4/sp800-63b/syncable/). Among large sites, Microsoft Entra ID lets an organization [allow only device-bound passkeys](https://learn.microsoft.com/en-us/entra/identity/authentication/how-to-authentication-passkeys-fido2); its documents do not say that it decides by BE, and where it enforces attestation it accepts none of acred's, which have none.

### The script in the page's world

Both transports run the same `passkey.js` on the same [rules](#signing-in-with-one), which acred applies outside the browser to whatever the script returns. Each operation is one run of the script in the page's own world, with its argument, none of it secret, and its result, which is the page's to choose.

Over CDP acred sends the source with each call. The extension ships the file, its worker loads the function from it and injects that function with `scripting.executeScript` in the `MAIN` world, by document ID. It needs no permission beyond the site access a fill needs. The page is left no name of the function to replace, and gets no secret from the extension; the arguments and the result pass through the browser, not through messages in the page. A document ID alone does not hold the script to its document. Chrome 159 still resolves that of a document it keeps to go back to, and runs the script in the one the tab shows instead. So before each call the worker tells the realm's content script, which runs in that document and no other, a word made for the call, and the function does nothing unless the document it finds itself in has it say that word: it asks and is answered by DOM events, which run at once. Another document hears only the question. The checked page hears the answer, and a page that meddles with it can only have the call fail as `navigated`.

The [claim](#signing-in-with-one) of a call on a request is kept in the page, as over CDP, so a host or a client that dies holding one leaves it to run out.

Chromium drops from a result the value that makes it cyclic and keeps the rest, where CDP fails the call, which gives a page nothing it could not have said itself. A script that threw is `browser_unavailable`, naming the step alone.

### What another CDP client can read

Not the key: it is never in the browser. A client attached to the tab, or any script of the page, can read the site's challenge and acred's answer, which works once, for that challenge and origin. While a request is waiting it could also put a challenge of its own in its place, and so obtain one signature for each call that acred answers, to start one session elsewhere. While registering it can put its own public key in place of acred's, since nothing attests to it, and so keep a passkey of its own at the site; acred's then fails at the next sign-in. A client attached to the tab already uses the sessions of that browser ([trust boundaries](#trust-boundaries)), and a password it captured would work again and again.

### Algorithms

The site lists the algorithms it accepts, in its order of preference. WebAuthn Level 3 asks sites to offer `-8` (EdDSA), `-7` (ES256), and `-257` (RS256), and a browser assumes ES256 and RS256 when a site names none. All three are classical, and breakable by a large quantum computer. acred takes ML-DSA (`-48`, `-49`, `-50`; RFC 9964, FIPS 204, in Go's `crypto/mldsa`) whenever the site offers it, which Chrome 159's virtual authenticator already does, departing from the site's order only for that: the site's first ML-DSA, and otherwise its first of EdDSA, ES256, and RS256. A registration and a sign-in name the algorithm and say when it is classical.

### Not chosen

- **Chrome's virtual authenticator** (CDP's `WebAuthn` domain). acred would have to put the private key into the browser. Chrome 159 then returns it to any session on the tab that has the authenticator's ID. Only the session that added the authenticator is given the ID, so the key's safety would rest on a random number and on behavior Chrome does not promise. While it is there every script in the tab can sign in with it unless its automatic presence is turned off, the tab cannot use the person's own authenticators, and any client that detaches from the tab removes it.
- **`chrome.debugger`** in the extension reaches the same domain, with the same exposure and a much broader permission.
- **`chrome.webAuthenticationProxy`** lets an extension answer requests with a key outside the browser, and gives the origin. It takes over every passkey request of the whole profile, so the person's own passkeys stop working while it is attached.

## Stores

A store keeps two opaque values per name, the metadata and the secret, and never interprets them; the names are those of the accounts and, as `token/<name>`, of the [tokens](#tokens), so the origin rules stay acred's whatever holds the bytes. The contract is `vault.Store`: list and read metadata, read one whole item, create or replace one whole item, delete, and lock out other savers and other passkey registrations. One test suite runs against the in-memory store of the tests, the file store, and Secret Service; the keychain, which tests never touch, has tests of its own.

| Name             | Keeps accounts in                  | Default on |
| ---------------- | ---------------------------------- | ---------- |
| `keychain`       | the macOS Data Protection keychain | macOS      |
| `secret-service` | Secret Service on the session bus  | Linux      |
| `file`           | [encrypted files](#file-store)     | nowhere    |

A store is selected by `--store`, else `ACRED_STORE`, else `store.type` in the [configuration file](#configuration), else the operating system's. Selecting a store the platform lacks, or an unknown name, is a usage error. acred never moves from the selected store to another when it fails. [`doctor`](#doctor) reports what the selected one guarantees.

`store.path` (`ACRED_STORE_PATH`) and `store.key-file` (`ACRED_STORE_KEY_FILE`) are separate settings, each from its variable or else the file, so one may come from each. They have no flags. They are the file store's alone and are ignored, not refused, when another store is selected, so that a flag or variable can choose another store without editing the file. Setting them does not select the file store. An empty variable counts as unset. A key given in either, where its path belongs, is a usage error that does not repeat it, unless it starts like a path, in something other than `/` that exists.

### Items

Both values are JSON objects, in UTF-8. acred reads them strictly: a key that is not given here, or anything after the object, makes the account unreadable, since a newer acred may have written it. A writer gives each key once, spelled as here, and leaves out what an account does not have. Binary values are standard base64 with padding.

Metadata:

| Key                     | Value                                                                                                                                                                                                                                    | Left out                              |
| ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------- |
| `origins`               | array of at least one [site](#accounts-and-secrets), a string                                                                                                                                                                            | never                                 |
| `fields`                | which of `username`, `password`, `totp`, and `passkey` the account has, as a value or a command, in that order                                                                                                                           | when none                             |
| `username`              | string                                                                                                                                                                                                                                   | without one, or with a command for it |
| `username_from_command` | `true`, and then the secret has `username_command`                                                                                                                                                                                       | otherwise                             |
| `values`                | object of [further fields](#further-fields) that are not secret, name to string                                                                                                                                                          | when none                             |
| `secret_fields`         | array of the names of the secret further fields, sorted by their bytes                                                                                                                                                                   | when none                             |
| `totp`                  | `{"digits": 6 to 8, "period_seconds": 1 to 2147483647}`; `6` and `30` with `totp_command`                                                                                                                                                | without TOTP                          |
| `passkey`               | `{"rp_id": string, "credential_id": base64, "algorithm": COSE number, "backup_eligible": true}`: [algorithm](#algorithms) `-48`, `-49`, `-50`, `-8`, `-7`, or `-257`; [BE](#backup-flags) is 0 without `backup_eligible`                 | without a passkey                     |
| `created_via`           | `"cli"`, `"mcp"`, or `"extension"`                                                                                                                                                                                                       | never                                 |
| `saved_at`              | RFC 3339 time, such as `"2026-12-31T12:00:00.5Z"`; acred writes UTC, with a fraction as needed                                                                                                                                           | never                                 |
| `agents`                | `"confirm"` or `"deny"`; `"allow"` is accepted too. Another value reads as `deny`                                                                                                                                                        | for `allow`                           |
| `match`                 | object, a site of `origins` in its serialized form to `"host"` or `"website-agents"`, its [choice](#one-account-across-a-website); `"website"` is accepted too. Another value reads as `host`, and a site that is not given is `website` | when every site is `website`          |
| `page`                  | the [page to open](#opening-the-page): an `http` or `https` URL of at most 2048 bytes, without query, fragment, or user info                                                                                                             | without one                           |

Secret:

| Key                | Value                                                                                                                                                                                                  | Left out                               |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------- |
| `password`         | string; acred writes `""` without one                                                                                                                                                                  | may be, without one                    |
| `totp`             | `{"seed": base64 of the secret's bytes, not base32, "algorithm": "SHA1", "SHA256", or "SHA512"}`; no `algorithm` is `SHA1`                                                                             | without a TOTP secret                  |
| `username_command` | string                                                                                                                                                                                                 | without one                            |
| `password_command` | string                                                                                                                                                                                                 | without one                            |
| `totp_command`     | string                                                                                                                                                                                                 | without one                            |
| `passkey`          | `{"user_handle": base64, "private_key": base64 of PKCS #8 in the [form](#passkey-keys) of the algorithm}`                                                                                              | without a passkey                      |
| `tokens`           | object, environment variable to the name of a [token](#tokens), beside a command: a variable is ASCII letters, digits, and `_`, not starting with a digit; a name is that of a [stored token](#tokens) | when none                              |
| `previous`         | array of the [previous passwords](#previous-passwords), newest first, each `{"password": string, "replaced_at": RFC 3339 time, "origins": array of sites}`                                             | when none                              |
| `secret_values`    | object, name to string, with the names in `secret_fields`                                                                                                                                              | when none                              |
| `username`         | string, of an account saved when the secret held it                                                                                                                                                    | always, if the metadata has `username` |

The two have to agree: `fields`, `values`, and `secret_fields` with what is there, `username_from_command` with `username_command`, and `totp` and `passkey` in both or, for `totp_command`, in the metadata alone. A further field's value, a `seed`, an `rp_id`, and a `credential_id` are not empty.

#### Passkey keys

`private_key` is the DER of a PKCS #8 `PrivateKeyInfo` (RFC 5958), not encrypted, of the metadata's `algorithm`. A backup and a restore read it as a sign-in does and sign with it once, and refuse an account whose key fails that.

| `algorithm`         | Key                                                                                                                                                                                                                               |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `-48`, `-49`, `-50` | ML-DSA-44, -65, or -87 (RFC 9881) as the 32-byte seed alone, the `seed [0]` choice. The expanded key, alone or with the seed, is refused: `openssl genpkey` writes both unless given `-provparam ml-dsa.output_formats=seed-only` |
| `-8`                | Ed25519 (RFC 8410)                                                                                                                                                                                                                |
| `-7`                | ECDSA on P-256, with the curve named and not spelled out (RFC 5915, RFC 5480)                                                                                                                                                     |
| `-257`              | RSA (RFC 8017) of at least 1024 bits, as `rsaEncryption`; acred makes 2048                                                                                                                                                        |

With made-up values:

```json
{
    "origins": ["https://example.com"],
    "fields": ["username", "password", "totp"],
    "username": "ann",
    "totp": { "digits": 6, "period_seconds": 30 },
    "created_via": "cli",
    "saved_at": "2026-12-31T12:00:00Z"
}
```

```json
{ "password": "<password>", "totp": { "seed": "SGVsbG8h3q2+7w==", "algorithm": "SHA1" } }
```

A credential manager with its own data model does not become a store. It is reached per field through [commands](#other-credential-managers), which keeps the origins in acred, and what opens it can be a [token](#tokens) in the store.

### File store

For machines with no keychain or keyring, such as CI runners, containers, and servers reached only over SSH, on macOS and Linux. It is never chosen for the user: with no keyring acred fails with `store_unavailable`, as an unsigned macOS build does, so that secrets are not quietly kept under weaker protection.

```sh
(umask 077; openssl rand -base64 32 > ~/.acred-key)
export ACRED_STORE=file ACRED_STORE_KEY_FILE="$HOME/.acred-key"
```

**It protects an account exactly as well as the key file is protected.** It is meant for a key delivered apart from the data, such as a CI secret, a container secret, or a systemd credential. A key kept beside the data under the same user adds nothing to file permissions.

The key file holds 32 random bytes in standard base64, with an optional trailing newline, and anything else is refused. There is no default location and no passphrase: a headless machine has nobody to type one, so nothing is derived from a password. A key file that its group or others can read or write is refused. A symbolic link is followed, since mounted secrets are reached through links, and the mode of the file it names counts. A secret mounted with a wider mode, as Docker's and Kubernetes' are by default (0444 or 0644), needs a narrower one (`mode: 0400` or `defaultMode: 0400`, with an owner that acred runs as), or a private copy. So does a systemd credential given to a `User=` service, which can be root's file with an access list that shows as group read. A private copy: `(umask 077; cat /run/secrets/acred > ~/.acred-key)`. A CI secret held in a variable is written the same way: `(umask 077; printf '%s\n' "$KEY" > ~/.acred-key)`. Listing and removing accounts need no key; saving and filling read it each time.

The directory is `$XDG_DATA_HOME/acred/vault` by default, or `~/.local/share/acred/vault`; a relative `XDG_DATA_HOME` or `HOME` is ignored, and with neither there is no default. acred creates it with mode 0700 at the first save and writes files with mode 0600. It refuses, with `store_denied`, a directory that is a symbolic link, that another user owns, that its group or others can use, or that its owner cannot search.

Each account, and each [token](#tokens), is one file, named for the SHA-256 of its name, so that names differing only in case or Unicode normalization never share one, and ending in `.acred` for an account and `.acred-token` for a token, so that a file with nothing left to read is still called what it was. It holds a format version, the name, the metadata, and the secret sealed with AES-256-GCM under a random nonce. Everything before the nonce, each part preceded by its length, is the associated data. Opening it therefore fails, with `store_denied`, if the version, name, metadata, or secret was changed or the key is another, and nothing is filled. Metadata that was changed beyond reading fails the same way before that. A listing does not open the seal: it shows changed metadata as it stands, and reports a file it cannot parse, or one under another account's file name, [beside the others](#an-account-that-cannot-be-read) with `store_denied`, naming the file (but [not to an agent](#what-agents-may-do-with-an-account)), except that a [server limited by `--account`](#which-accounts-a-server-uses) passes over one that shows a name outside its globs, and a token file that shows none. The error names the file, says whether it is an account's or a token's, and gives the name if the file still shows it. Removing it and adding the account or token again repairs it: the error says to run `account rm` or `token rm` where it gives a name that can be typed as an argument, and to delete the file otherwise. Both commands also remove a damaged file whose name is known some other way.

A save writes a temporary file in the directory, syncs it, renames it over the account's, and syncs the directory, so a replacement is atomic. Where only that last sync fails, the save or removal has taken, and the error says that the item is saved, or removed. A listing ignores what an interrupted save leaves, and a later save or removal deletes it once it is an hour old.

Limits:

- Random 96-bit nonces allow about 2^32 saves under one key (NIST SP 800-38D). acred does not count them.
- Nothing detects a whole file replaced by an older copy of itself, or deleted.
- Names, usernames, origins, and the other metadata are readable by whoever can read the files.
- There is no key rotation. To change the key, make a [backup](#backup), remove the accounts and [tokens](#tokens), restore it with the new key, and save the tokens again.

## Backup

`acred backup <file>` writes every account of the selected store to one encrypted file, and `acred restore <file>` brings them back into the selected store, on this machine or another, whatever the store is. Accounts in the macOS keychain never leave the Mac they were saved on, so this is what survives a lost Mac, and the way to another machine or store.

A backup holds every account whole: values, commands and not what they print, [TOTP secrets](#totp-queue), [passkeys](#passkeys) with their private keys, sites with the [choice](#one-account-across-a-website) of each, further fields, and the [setting for agents](#what-agents-may-do-with-an-account). There is one file with every account, or none: no choice of accounts, and no unencrypted form: to leave acred, there is [`export`](#export). It holds no [token](#tokens): an account keeps the names of the tokens its commands get, and each is saved again on the other computer with `acred token add`.

**The file is as safe as its passphrase.** Whoever has both has every password and TOTP secret, and can try passphrases against a copy of the file for as long as they like. From the outside it says only that it is acred's, and which format.

### Making one

Both commands need a terminal and take no `--json`: a passphrase is only ever read from the terminal, without echo, and is never an argument, a variable, or in a log. Neither is an MCP tool, and the extension has neither. The [terminal UI](tui.md#backup) does both, by the same rules.

A backup hands out every secret at once, and private keys, which nothing else hands out. So it takes what [showing a password](#showing-and-copying) takes, `tui.reveal`, as `ACRED_TUI_REVEAL` or the [configuration file](#configuration) says, once for the whole file: under `confirm`, the default, the [system's dialog](#the-confirmation) asks `write all 12 accounts to a backup`; under `deny`, and under `confirm` where acred cannot ask, as off macOS and over SSH, it is `not_permitted` and names the setting.

In this order: acred refuses a file that exists or a directory it cannot make one in, refuses where the setting does, reads every account and stops at one it cannot take, asks for the approval, and asks for the passphrase. A passphrase has at least 12 characters and is typed twice. If none is typed, acred makes one of 6 words, drawn at random from the 7776 of the [EFF's large wordlist](https://www.eff.org/dice) (about 77 bits), separated by spaces, and shows it once. Then it reads the accounts again under the save lock, and stops if their names are not the ones the approval was for.

It writes nothing, and says so, if there is no account, or if any account cannot be [taken](#what-a-backup-takes), naming it and what to do: a file that left one out would look complete. The new file has mode 0600 and appears only when it is complete, and an existing file, or a link, is never replaced. acred writes the sealed bytes to a temporary file in the same directory and gives it the name with a hard link, which fails if something has it. A file system without hard links, as FAT drives have, is refused; write to a local disk and copy the file. A process that is killed can leave the temporary file, `.acred-backup-*`, which holds sealed bytes only.

A passphrase mistyped the same way twice cannot be noticed, and nothing opens the file after. Try the file with `acred restore`: in the store it came from, every account is the same, and nothing changes.

### Restoring

acred reads the file, refuses one that does not start as a backup of its format, and asks for the passphrase. A wrong passphrase and a damaged file give one error, `the passphrase is wrong, or the file is damaged`, which does not say which. Damage to the first 15 bytes is told as a file that is not a backup of acred's, or one of a newer format, since those bytes are read before any passphrase. A file of a newer format is refused with a hint to update. The export of another manager is not a backup of acred's, and is refused.

Every account in the file has to be one that a backup [takes](#what-a-backup-takes), except for its questions to approve a command and whole websites, and every account here with the name of one has to be readable; otherwise the restore stops before it writes anything, naming the account.

It then lists the accounts of the file: the name, the sites with their choices, and whether it is `new`, the `same`, or `different` here, where the same means that nothing but the time it was saved and its [previous passwords](#previous-passwords) differs. The list marks an account with commands, since they will run on this machine, names the tokens they get and which of those are not saved here, and marks one whose setting lets agents do more than the account here does, and one that newly lets agents use a whole website.

- The new accounts are added after one question.
- For each that differs, acred asks, and keeps the one that is here unless the answer is yes. The question says when a passkey here would be lost.
- A replacement that [lets agents do more](#what-agents-may-do-with-an-account) takes that approval too, as with `account add`.
- Each account with a command that is to be added or replaced takes the approval of saving it, as with `account add`: `save a new account "work" for https://github.com, which runs a command on this computer with the token "op-work"`.
- Each account that is to be added or replaced with a site newly set to `website-agents` takes the approval that `account edit --match website-agents` takes: `let agents use the account "work" anywhere on github.com`. That is so of a new account too. It is the approval it would take to save it so with `account add`: a new account that is `allow` takes none, since that is the default, while a whole website for agents, like a command, is more than what an account gets unasked, and a file may come from anyone.
- If an approval is not given, nothing is restored.
- An account is left out, and marked so, if it takes an approval whose question [cannot be shown whole](#the-confirmation): one that lets agents do more than a stricter account here, or that has too many websites for agents, or a command that a file made by other means holds under too long a name, or with too many sites or tokens. The others are restored, the last line names each one left out and what to do, and the exit status is 1, also when there was nothing else to do. An account you answer no to is not an error.
- An account that is here and not in the file is left alone.

All questions come before any write. Under the save lock, acred then requires every account it is about to write to be as it was when listed, and otherwise writes none. A restored account is the one that was backed up, byte for byte as the store takes it, so also the time it was saved; the file store seals its secret again with its own key. So its choice of each site is that of the file, and none is taken over from the account it replaces. A choice that this build does not know is written back as it is: it reads as `host` here, and as itself to the build that knows it, for which no approval was asked. A store can fail partway. The error then says which accounts were restored, and running the restore again asks only about the rest. Where the save that failed was written, or may have been, the error says that the restore stopped there and to run it again, which lists what is left; it does not say that nothing was restored.

### What a backup takes

One rule serves both commands, so acred writes no file that it then refuses to restore into an empty store. A store may still have a limit of its own, as the file store has of 1 MiB for an account. An account is held to what [reading it](#items) requires, not to what saving a new one does. A wildcard whose host has since joined the public suffix list, or a password with a control character, is backed up and restored as it is, behaves after as it did before, and does not stop the others.

A file may come from anyone, so what does not depend on the day is required too. Both documents are UTF-8, hold no key that is not in [Items](#items), and agree. A name follows [the rule for names](#names), so a file can write to nothing in a store but accounts. A username and further field names and values are as a save requires, in their sizes and in holding no control characters. No field has both a value and a command, and only `created_via` `cli` has commands, which are otherwise not checked. `tokens` is only beside a command, and each variable and name in it is of the [form](#tokens) `account add` takes. A token that is not saved here does not stop a restore. A setting for agents that this build does not know is refused. A passkey's [key](#passkey-keys) signs. A [choice](#one-account-across-a-website) that this build does not know is no reason to refuse: it reads as `host`.

The questions to [let agents use its whole websites](#restoring) and to approve a command can be shown whole. No save writes an account that breaks the rest, `account add` and a rename refuse a command whose question would not fit, and an [edit](#editing-an-account) and `account edit --match` what would make a question no longer fit. One that breaks them, whether changed by other means or, for the length of a question, by a site that the person let an agent add, stops the backup before anything is asked, with its name and what to do: rename it where the name is too long, set fewer sites to `website-agents`, and otherwise update acred if a newer one saved it, replace its passkey, or remove it and add it again. A name under [the rule](#names) that acred refuses is renamed, and one that no command of acred's reaches is removed with the store's own tools.

Tokens are not accounts, and a backup does not read them. The file store passes over a token file that it cannot read, however it is damaged, since its [suffix](#file-store) still says that it is a token's. A restore lists a token whose file it cannot read as not saved here; damage that shows only when the token is opened is found when a command needs it.

### Format

All integers are unsigned and big-endian.

| Offset | Bytes  | Content                                                 |
| ------ | ------ | ------------------------------------------------------- |
| 0      | 15     | `acred-backup-1\n`: that it is acred's, and the format  |
| 15     | 4      | Argon2id passes, `t`: 1 to 16, written as 3             |
| 19     | 4      | Argon2id memory in KiB, `m`: 65536 to 1048576, as 65536 |
| 23     | 1      | Argon2id lanes, `p`: 1 to 16, written as 4              |
| 24     | 32     | salt, random for each file                              |
| 56     | 12     | nonce, random for each file                             |
| 68     | n×64Ki | ciphertext, n from 1 on                                 |
| end−16 | 16     | tag                                                     |

The key is 32 bytes of Argon2id, version 1.3 (RFC 9106), over the passphrase's UTF-8 bytes after Unicode normalization form C, so that a passphrase typed with another input method is the same one, and the salt, with `t`, `m`, and `p`. Nothing else is done to the passphrase: spaces and case count. The parameters are RFC 9106's second recommendation, and are in the file so that they can be raised.

The ciphertext and tag are AES-256-GCM under that key and the nonce, with the 56 bytes from offset 0 to the nonce as associated data. So the format, the parameters, and the salt are authenticated with the contents, and one changed byte is refused. No asymmetric cryptography is used, so the 256-bit key and cipher are all that matters against a quantum computer.

The plaintext is:

| Bytes | Content                                                                |
| ----- | ---------------------------------------------------------------------- |
| 4     | number of accounts                                                     |
|       | then for each account, in the order of the names' bytes, no name twice |
| 4 + n | length, then the name in UTF-8                                         |
| 4 + n | length, then the account's [metadata](#items), a JSON document         |
| 4 + n | length, then the account's [secret](#items), a JSON document           |
|       | zeros up to the next multiple of 65536 bytes, fewer than 65536 of them |

The number of accounts is thus sealed and authenticated, and not visible. The file's length is 84 bytes and a multiple of 64 KiB. It tells the size of all names, metadata, and secrets together to within 64 KiB, and nothing more: a file of 65620 bytes, which most are, holds under 64 KiB of accounts, be that one or some hundred.

Before it takes any memory for the key, a restore requires a regular file of at most 64 MiB, which is also the largest a backup writes, whose length fits the format, and parameters inside the bounds above, so that a file cannot ask for more than 1 GiB or 16 passes. The parameters are not authenticated until the key is derived, so a file that someone else made or changed can cost that much before it is refused.

The two documents of an account are copied byte for byte. A build that does not know something one holds refuses to restore the account, or to back it up, except a choice for a site, which it [reads as `host` and writes back as it is](#restoring).

## Import

`acred import <file>` adds the logins that another password manager exported to the selected store. It is for someone who moves to acred, or whose manager has no command; a value that stays in the other manager is a [command](#other-credential-managers). The file is only read, and may be a pipe, as in `acred import <(bw export --format json --raw)`, so that nothing need be on disk; a 1PUX file with more than 32 MiB of attachments has to be a file. acred does not delete it: it is the person's, and deleting does not erase. The end says that it still holds every password in the clear.

It needs a terminal for stdin and stdout, since it lists usernames and asks, and refuses `--json`. The [terminal UI](tui.md#import-and-restore) imports too, with the same rules and a list to choose from, and the [extension](#importing-in-the-extension) adds the new logins of a file. The MCP server has no import.

### Formats

The format is found from what the file holds, not from its name or a flag.

| Format                                | From                                                               |
| ------------------------------------- | ------------------------------------------------------------------ |
| CSV, read by the names of its columns | Chrome, Edge, Brave, Firefox, Apple Passwords, LastPass, KeePassXC |
| Bitwarden JSON, not encrypted         | Bitwarden, Vaultwarden                                             |
| 1PUX, a ZIP file with `export.data`   | 1Password                                                          |

One reader takes every CSV file that names a `url` and a `password` column, in UTF-8 with commas. A column is known by its name, without regard to case: `name` or `title`, `url`, `username`, `password`, `totp` or `otpauth`, `note`, `notes`, or `extra`, and `group`, which only tells a recycle bin. There is no list of products and no guess from the order of the columns. Where two columns say one thing, as two of passwords, or `totp` and `otpauth`, the first of them in this order that holds a value is taken, and another value is listed as left out. The other columns that hold something are listed as not read: by name where a known export has the name, and otherwise only counted, since a first line may hold values. A CR outside quotes that anything but an LF follows refuses the file, and is read neither as the end of a line nor as part of a value. A line with another number of columns than the first is skipped by its number, and none of it is taken; a quote out of place refuses the file, since the lines after it are in doubt.

An encrypted export, a KeePass database, and a file in no known format are refused with what to export instead, and a [backup](#backup) of acred's with the hint to [restore](#restoring) it.

The file may come from anyone. At most 32 MiB is decoded, counted while a ZIP file is unpacked, from which only `export.data` is read; a 1PUX file is at most 256 MiB. A CSV or Bitwarden file holds at most 20000 entries, as a 1PUX file does, and a JSON document is at most 32 deep and of 2 million values, which is also the most commas a CSV file holds. A password or TOTP secret is at most 4096 bytes, and the first 100 sites of a login are taken, and those after them are listed as left out; a [page to open](#opening-the-page) that is set never to be filled for is none of them. A file in which no entry is found ends with that, and imports nothing. No error repeats anything of the file: one about a line that cannot be read gives the line.

### What is taken

Logins only. Every other entry, such as a note, card, or identity, and what a login has that an account does not, as notes, passkeys, attachments, previous passwords, a second TOTP secret or 1Password username or password, a username or TOTP secret of 1Password that is not text, and other fields, is listed by the login's name with the reason. A login that the other manager has in its trash, its recycle bin, or its archive is skipped, as is a 1Password login whose password is not text. The recycle bin of KeePassXC is known by its English name alone, since the export has no other mark of it: one that KeePassXC named in another language is imported.

- **Name.** From the title: accents are dropped and what else [a name](#names) cannot hold becomes `-`. A title that is an address, or of which nothing is left, gives way to the site. A name that is taken gets a number.
- **Sites.** As `account add` takes them: a page address gives its origin, and `http` on another host needs `--allow-http`. One that acred refuses, such as that of a mobile application, is left out and listed, with its scheme and host alone, or as `a site` where that is not a host with a numeric port if any, or where an `@` follows the host, which may then be part of a password; so is a pattern, and a Bitwarden site whose match is a regular expression or never. A login with no site left is skipped.
- **Page to open.** The first address of a site taken that an [address nobody typed](#opening-the-page) may give. The first address of a Bitwarden login, where it is set never to be filled for and is on a site taken, is instead the page as it is, which is how [`export`](#export) writes it. A [backup](#backup) keeps the page as any other part of an account.
- **TOTP secret.** A bare secret or an `otpauth://totp/` URI. One that acred cannot use, such as Steam's, is left out and listed, and the rest of the login is added.
- **Further fields.** Bitwarden's text and hidden fields, all of them secret, since agents can list the others; one of another type is listed. One whose name or value a [further field](#what-a-further-field-may-take) cannot take is listed. The custom fields of 1Password are listed, not taken.
- **Agents.** An imported account is `deny`, unlike one that a person adds, since an import can bring hundreds of personal logins at once. `--agents allow` or `--agents confirm` says otherwise for the whole file.
- **Commands.** None: a file cannot set one, whatever it holds. `created_via` is `cli`.

An account is held to what saving a new one requires, so [a backup takes](#what-a-backup-takes) it. A login that it refuses, as for a password with a line break, is skipped with that reason.

### Beside what is here

Before anything is written, every login is listed with its name, username, and sites, as one of:

| Listed as      | Meaning                                                                   | Then                                  |
| -------------- | ------------------------------------------------------------------------- | ------------------------------------- |
| `new`          | no account with its username has one of its sites                         | added after one question for them all |
| `already here` | such an account has the file's password and TOTP secret                   | left alone                            |
| `different`    | such an account does not; the list says which of the two, never the value | asked about, each; the default is no  |
| `skipped`      | with the reason                                                           |                                       |

The username is compared without regard to case, and a site is the account's if it is one of its sites or matches one of its patterns; [another host of its website](#one-account-across-a-website) is not, so that two logins of `dev.example.com` and `staging.example.com` stay two. Only a value that the file has is compared. A login is compared with an account that has its very sites before one that has only some of them. An account is `different` from one login of the file at most, and from none if another login of the file is `already here` in it; a further such login is `new`, as both would be in an empty store, so that an import that stopped adds the rest rather than offering to overwrite. What else the file has that the account does not, as another site or another value of a field, is listed as not given. An account whose password a [command](#other-credential-managers) prints is already here, and a TOTP command stands for the file's secret. An account whose username a command prints is not compared, since no command runs. A login that is twice in the file, with the same username, values, and a site, is added once, with the sites of both.

Taking a different one changes the password and the TOTP secret, and of those only what the file has, as an [edit](#editing-an-account) that keeps everything else: the name, sites, further fields, username command, passkey, and setting for agents stay. `created_via` becomes `cli`. It takes no approval, as replacing a password with `account add` takes none, and fails if the account was saved since it was compared.

Every question comes before the first write. Accounts are then written one at a time, each whole, so an import that is stopped, or fails, leaves complete accounts, says how many, and importing the same file again adds only the rest. The end gives how many were added, changed, already here, and skipped.

### Importing in the extension

"Import accounts…" on the extension's settings page, for someone who lives in the browser, and exported its passwords from it. The popup has none, since it closes when the system's file dialog opens. The page sends the file to the host, in base64, and keeps nothing of it; the extension has no parser. The host reads, compares, and writes it as `acred import` does, with these differences:

- **It only adds.** A login that has an account's username and one of its sites is `already here`, whatever its password, TOTP secret, and fields, though an account is that for one login of the file at most, and for one with the very same sites before another, so that importing again after a stop adds the rest. That holds while the accounts keep their usernames and sites: after an edit of either, a login may be added again, or take the account of another, which is then not added. That goes by usernames and sites alone: the host reads no secret, so that neither the answer nor its time says what an account holds. Otherwise a page of the extension, driven by an agent, could try passwords against the store. Changing accounts by the hundred takes a look at each, which the command and the terminal UI have.
- Added accounts are `deny` for agents, with no choice; the account's [form](#changing-accounts) changes it later. An `http` site that is not this machine is skipped, since the extension saves none. `created_via` is `extension`.
- It follows [`extension.save`](#changing-accounts). `confirm` asks once, outside the browser, in a line such as `add 42 accounts from a file`, `allow` does not ask, and `deny` refuses. Where acred cannot ask, as on Linux, `confirm` refuses and names `acred import`. Nothing is written before the answer, and with no new login nothing is asked.
- The setting and the store are read again after the answer. An account that came meanwhile with a login's username and site makes that login `already here`, and one that took its name stays as it is, while the login is added under a number. No more are added than the question said.

The answer has how many were added, were already here, and were skipped. Beside them it names what of the file was not imported, as the command words it: each skipped login with why, each added login that lacks something of its own, such as a Steam secret, notes, a passkey, or an attachment, with what, and each entry that is no login; and the columns that are not read. Nothing is listed of a login that is already here, which was not looked into. It names the skipped logins first, then the added ones, then what is no login, each name cut to 80 characters, until the answer is 512 KiB, half of what the browser takes of one message; an entry that does not fit whole is not cut but counted in the number of the rest. The page says that the file still holds every password in the clear, and to delete it once nothing more is needed from it.

One message holds at most 8 MiB, so the page refuses a file over 6 MiB less 1 KiB before it reads it, and names `acred import`, as for a large 1PUX file, which holds attachments.

**What the approval does not show: the sites and the values.** It says how many accounts, since hundreds of sites fit no [line](#the-confirmation). An agent that debugs the browser can put logins of its own into a person's file before it is sent, or send a file of its own and hope for a yes. What it gains is an account that agents cannot use, beside those that are there, which the person might then sign in with. Approve only an import that you started.

**There is no backup, restore, or export in the extension.** An agent that debugs the browser would see the passphrase or the secrets, for every account at once. The passwords of an import pass through the browser too, but those are the person's own file, and nothing that is in acred comes out.

Only the settings page can ask for it: the worker refuses it from the popup, no content script or web page reaches it, and neither the socket for local processes nor MCP carries it. An agent that debugs the browser can operate that page, or ask the host from the worker, which is what the approval is for.

### What was checked

The formats were read in each manager's source or documentation in January 2027. An export of `bw` 2026.11.2, made with [the vault described below](#verified), was imported with its sites, usernames, passwords, and TOTP secrets, one of them an `otpauth://` URI. No other real export was read; that check is by hand.

| From            | Version             | Found                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| --------------- | ------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Chrome          | Chromium main       | [`name,url,username,password,note`](https://github.com/chromium/chromium/blob/main/components/password_manager/core/browser/export/password_csv_writer.cc), a row for each affiliated site, `android://` addresses for applications. Edge and Brave are built on it                                                                                                                                                                                                                                                              |
| Firefox         | source, main at 162 | [`url,username,password,httpRealm,formActionOrigin,guid,timeCreated,timeLastUsed,timePasswordChanged`](https://github.com/mozilla-firefox/firefox/blob/main/toolkit/components/passwordmgr/LoginExport.sys.mjs), no name                                                                                                                                                                                                                                                                                                         |
| Apple Passwords | macOS 27 guide      | Apple [documents the export](https://support.apple.com/guide/passwords/export-passwords-mchl35b12625/mac), not its columns. `Title,URL,Username,Password,Notes,OTPAuth` is what [Bitwarden's importer](https://github.com/bitwarden/clients/blob/main/libs/importer/src/importers/safari-csv-importer.ts) reads                                                                                                                                                                                                                  |
| LastPass        | help of 2026        | [`url,username,password,extra,name,grouping,fav,totp`](https://community.lastpass.com/kb/articles/56-import-data-into-lastpass-using-a-generic-csv-file%EF%BB%BF); a secure note has the address [`http://sn`](https://github.com/bitwarden/clients/blob/main/libs/importer/src/importers/lastpass/lastpass-csv-importer.ts). Its [export page](https://community.lastpass.com/kb/articles/40-export-vault-data-from-lastpass-as-a-generic-csv-file%EF%BB%BF) says that TOTP codes made in the vault are not exported            |
| KeePassXC       | 2.8.0               | [`Group,Title,Username,Password,URL,Notes,TOTP,Icon,Last Modified,Created`](https://github.com/keepassxreboot/keepassxc/blob/2.8.0/src/format/CsvExporter.cpp), with the recycle bin; `TOTP` is always an [`otpauth://` URI](https://github.com/keepassxreboot/keepassxc/blob/2.8.0/src/core/Entry.cpp), with `encoder=steam` for Steam                                                                                                                                                                                          |
| Bitwarden       | web 2026.11.6       | [`encrypted`, `items[]`](https://github.com/bitwarden/clients/blob/main/libs/tools/export-vault-core/src/services/individual-vault-export.service.ts) with [`type` 1 for a login](https://github.com/bitwarden/clients/blob/main/libs/common/src/models/export/cipher.export.ts), `login.uris[].uri` and `match` (4 a regular expression, 5 never), `login.totp`, and [`fields[]`](https://github.com/bitwarden/clients/blob/main/libs/common/src/models/export/field.export.ts) of `type` 0 text, 1 hidden, 2 boolean, 3 linked |
| 1Password       | 1PUX version 3      | [`accounts[].vaults[].items[]`](https://support.1password.com/1pux-format/), `categoryUuid` `001` for a login, `details.loginFields` by `designation`, `overview.urls`; a section field's value is an object keyed by its kind, [`totp`](https://github.com/bitwarden/clients/blob/main/libs/importer/src/importers/onepassword/types/onepassword-1pux-importer-types.ts) among them                                                                                                                                             |

## Export

`acred export <file>` writes every account of the selected store to one file that other password managers import, so that a person can leave acred. **The file is not encrypted: anyone who can read it has every password and TOTP secret in it.** It is the one place where acred writes secrets in the clear. To keep a copy, use a [backup](#backup), which is sealed and loses nothing.

The file is the JSON of a Bitwarden export, which [`import`](#import) reads too. There is no other format and no choice of accounts. For an agent with a shell this is the shortest way to every password and TOTP secret, as [trust boundaries](#trust-boundaries) says; the MCP server, the extension, and the terminal UI have no export.

### Making one

In this order, and no secret is read before the last step:

1. It is refused without a terminal for stdin and stdout, with `--json`, for `-`, and where anything has the name, a link, a directory, or a device included, or no file can be made beside it.
2. Whatever the settings, acred says that the file is not encrypted and asks. The default is no.
3. It takes what [showing a password](#showing-and-copying) takes, `tui.reveal`, once for the whole file: under `confirm` the [system's dialog](#the-confirmation) asks `write all 12 accounts to a file that is not encrypted`; under `deny`, and under `confirm` where acred cannot ask, it is `not_permitted` and names the setting. An account whose metadata cannot be read stops it before the question. A token that cannot be read does not.
4. It reads the accounts under the save lock, and stops if their names are not those the approval was for, or if one of them cannot be [taken](#what-a-backup-takes), as a backup does. The questions a restore would ask do not matter here.

acred writes no file that `import` would refuse, as one of more than 20000 accounts or 32 MiB, and says so.

No command runs. The new file has mode 0600 and is made as a backup is: it appears only when it is complete, and replaces nothing. A failure leaves no file. A process that is killed while it writes can leave the temporary file, `.acred-export-*`, which holds the secrets in the clear. At the end acred gives the path, and says to delete the file once it was imported; it does not delete it.

### What the file holds

Each account is one login: its name, username, and password; its TOTP secret, as a bare base32 secret, or as an `otpauth://totp/` URI where the digits, period, or algorithm are not 6, 30 seconds, and SHA-1; its further fields, the secret ones as hidden and the others as text; its sites; and its [page to open](#opening-the-page), as the first address, which Bitwarden's "launch" takes, set never to be filled for, so that it widens nothing. `import` reads that first address back as the page, as typed. A page on a site that is left out, as a pattern is, is left out with it.

What the file cannot hold is listed by the names of the accounts: a value that a command prints, and the tokens those commands get; a passkey; a site that is a pattern; and the choice `host` or `website-agents` of a site. An account with no username, password, TOTP secret, or field left is left out and listed. The setting for agents is not in the file for any account, which is said once.

### Sites

Bitwarden decides [by a match type of each site](https://bitwarden.com/help/uri-match-detection/) whether it fills there. acred writes each site that is not a pattern as the site and a `/`, with `Starts with` (2), which in Bitwarden holds for the pages of that scheme, host, and port and no other:

| Match type               | Fills on                                                                                       | Against acred                                   |
| ------------------------ | ---------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| Base domain (0), default | every host of the registrable domain, and the person's equivalent domains; any scheme and port | more: `http` for an `https` site, any port      |
| Host (1)                 | the same host and port, with any scheme                                                        | more: `http` for an `https` site                |
| Starts with (2)          | an address that starts with the text                                                           | the site itself: **written**                    |
| Exact (3)                | the one address                                                                                | not a site                                      |
| Regular expression (4)   | an address that it matches, ignoring case                                                      | could miss the public suffix limit of a pattern |

So a site whose choice is `website`, which acred fills for a person on [its whole website](#one-account-across-a-website), fills in Bitwarden on its own host alone. `host` and `website-agents` are written the same way. A pattern is left out: a regular expression cannot follow where acred's pattern stops, and is not a site to another manager.

Another manager may fill wider than acred does. KeePassXC ignores the match type, and [gives a site](https://github.com/keepassxreboot/keepassxc/blob/e34978152a4acb1952a666ea03c28c6f1e996f96/src/browser/BrowserService.cpp) that is written without a port to every port, and any site to the subdomains of its host, also one whose choice is `host`.

Read back with `acred import`, a site is the same, and an `http` site that is not this machine needs `--allow-http`. Every field is then secret, every choice `website`, and the account `deny` for agents unless `--agents` says otherwise.

### What was checked

Read in the source in January 2027. `bw import bitwardenjson` 2026.11.2 took a file of `acred export`, in [the vault described below](#verified), with the usernames, passwords, TOTP secrets, and sites as they were. No other manager imported a file, which is a check by hand.

- Bitwarden's clients at `625c544`: [`launchUri`](https://github.com/bitwarden/clients/blob/625c544e50d43e92ac57b0a162b49cd07e67bed5/libs/common/src/vault/models/view/login.view.ts) is the first address that is not a regular expression, so one set never to be filled for is the one that is opened; the [export types](https://github.com/bitwarden/clients/tree/625c544e50d43e92ac57b0a162b49cd07e67bed5/libs/common/src/models/export), its [JSON importer](https://github.com/bitwarden/clients/blob/625c544e50d43e92ac57b0a162b49cd07e67bed5/libs/importer/src/importers/bitwarden/bitwarden-json-importer.ts), which Vaultwarden's web vault uses too, and [how a site matches](https://github.com/bitwarden/clients/blob/625c544e50d43e92ac57b0a162b49cd07e67bed5/libs/common/src/vault/models/view/login-uri.view.ts).
- KeePassXC at `e349781`: its [Bitwarden reader](https://github.com/keepassxreboot/keepassxc/blob/e34978152a4acb1952a666ea03c28c6f1e996f96/src/format/BitwardenReader.cpp). It takes nothing of a file without `folders`, which acred therefore writes, empty. It keeps the sites and ignores their match types; [how its browser integration fills them](#sites) was read too.

## Platforms

Any Chromium-based browser that honors the two flags fits, on any operating system. Tested: Google Chrome 159 on macOS and Linux, ungoogled Chromium 159 on macOS, and Debian's Chromium 156 on Linux; CI is set up to run the browser tests against Chrome on macOS and Linux, and on Linux against a Chromium 159 snapshot too. Firefox and Safari do not speak CDP, and the Firefox and WebKit builds Playwright drives use a private protocol that a second client cannot join, so they are out of scope.

The secret stores, the save lock, how a secret command is run and killed, and the extension's socket are the operating-system-specific code. These are the default stores:

| System | Store                                   | Access by other processes of the same user |
| ------ | --------------------------------------- | ------------------------------------------ |
| macOS  | Data Protection keychain                | Denied                                     |
| Linux  | Secret Service (GNOME Keyring, KWallet) | Allowed while the keyring is unlocked      |

macOS and Linux are release targets. Linux needs a running keyring, which headless machines usually lack; the [file store](#file-store) is for them. Windows is not supported: it needs a store, a release target, and a lock and permission checks for the file store.

### Linux

acred talks to `org.freedesktop.secrets` on the D-Bus session bus named by `DBUS_SESSION_BUS_ADDRESS`, and never starts a bus itself. Each account, and each [token](#tokens), is one item in the default collection, labelled `acred: <name>`, with the attributes `application` (`acred`), `alias`, and `metadata`, and the secret JSON as its `application/json` body. Items are searched by `application` and `alias` only. Every operation unlocks the collection first, which may show the keyring's prompt; a dismissed prompt, or one unanswered for two minutes, is `store_denied`, and a missing bus, provider, or default collection, or a call unanswered for 25 seconds, is `store_unavailable`. An item the keyring reports as missing but still lists is a failure, never a completed read or removal.

The Secret Service cannot change an item's attributes and secret in one step when the attributes differ, so a replacement creates the new item and then deletes the ones that were there before. Once the first write of a save or a removal has begun, cancelling the call does not stop it; each call and prompt keeps its own time limit. One cancelled before says that nothing changed. A save whose removal of an older item the keyring refuses says that what was saved is in use, or, after a [restore](#backup) of an earlier one, that the later one still is. When the keyring does not answer (within the limit, or because it died or the connection closed) while an item is created or an older one removed, acred looks at what it holds, and says that what was saved is in use or that a later item is, that it was not there yet and may still be saved, or, if the look is not answered either or finds the keyring locked, as one that was started anew is, that this is not known and how to find out. A removal that is not answered looks the same way, and says that the item is gone, that it is still there and may yet be removed, or that this is not known and how to find out. One cancelled while it waits for the save lock, or not answered before it began, says that nothing changed. An interruption in between, or two concurrent saves that do not share the lock described under account changes over MCP, can leave more than one complete item. Reads take the one with the newest `saved_at`, and the next save or removal of the account deletes the rest.

gnome-keyring registers a new D-Bus connection from an idle callback, which the connection's first calls can overtake: looking up the default alias then finds nothing, and opening a session aborts the daemon. acred therefore looks up the alias first, retrying briefly while it finds nothing, and opens a session only when a secret has to move.

Secrets cross the local, per-user bus socket in a `plain` session. The protocol's only encrypted transport is 1024-bit Diffie-Hellman with AES-128, which acred does not use.

### macOS

acred stores accounts in the Data Protection keychain, not the legacy file-based login keychain that a bare command-line tool is limited to. Items are generic passwords in acred's own access group. They are marked for this device only, so they never sync to iCloud or move to another Mac, except through a [backup](#backup) or an [export](#export), and readable any time after the first unlock following a restart, so a fill does not depend on the screen being unlocked. There is no access prompt to approve: code outside the access group cannot read the items at all. acred calls Security.framework in process and never shells out to `/usr/bin/security`.

macOS opens the Data Protection keychain only to code whose signature carries an application identifier and a keychain access group, and honors those entitlements only when a provisioning profile authorizes them. A profile needs a bundle to live in, so on macOS acred ships as a minimal app bundle with a symlink for the command line, the structure Apple documents for command-line tools that need restricted entitlements:

```
acred.app/Contents/
  Info.plist                   bundle identifier cloud.brett.acred
  MacOS/acred                  the Go binary
  Resources/AppIcon.icns
  Resources/NOTICE             credits that licences ask for
  embedded.provisionprofile    Developer ID profile for that identifier
  _CodeSignature/
  CodeResources                stapled notarization ticket
bin/acred -> ../acred.app/Contents/MacOS/acred
```

The release workflow assembles the bundle on a macOS runner, signs it with the project's Developer ID Application certificate and the hardened runtime, notarizes it, and staples the ticket. The certificate and the notarization key are release secrets. The profile is not secret, since it ships in every bundle, and is kept in the repository.

This has consequences:

- The executable must stay inside its bundle. Copied out, macOS refuses to run it, so installers link to it.
- A build without the project's signature and profile, such as a plain `go build`, has no store on macOS and reports `store_unavailable`. It does not fall back to the login keychain, which would quietly store secrets under weaker protection. `task cli:build` assembles and signs the bundle when the signing identity is present.
- The Developer ID profile is valid for 18 years but is tied to the signing certificate, which is valid for five, so renewing the certificate means issuing a new profile. A bundle whose profile has expired does not launch.
- The keychain belongs to a logged-in user. It is unavailable to launch daemons. A session opened over SSH can use it while the same user is logged in at the desktop, and may find it locked otherwise.
- Tests never touch the real keychain.

## Cryptography

acred's own asymmetric cryptography is the [passkeys](#passkeys) it makes: ML-DSA where the site offers it, and otherwise the classical algorithm the site requires, which acred names as such. On macOS, secrets at rest are in the Data Protection keychain, which Apple documents as AES-256-GCM with keys protected by the Secure Enclave. The login keychain was rejected because third-party analyses describe it as 3DES-CBC under a PBKDF2-SHA1 key.

The [file store](#file-store) seals secrets with AES-256-GCM under a 256-bit random key and uses no asymmetric operation. A [backup](#format) is sealed with AES-256-GCM under a 256-bit key that Argon2id derives from its passphrase, and uses none either.

These classical constraints are imposed from outside and accepted:

- Sites choose a passkey's [algorithm](#algorithms), and most offer only classical ones.
- TOTP is HMAC-SHA1 with most issuers (RFC 6238). acred honors SHA-256 and SHA-512 when the `otpauth://` URI asks for them.
- Access to the macOS keychain rests on Apple's code signing and notarization, which use classical public-key signatures.
- The extension's ID is derived from an RSA public key, which the browser requires. It identifies the extension and protects nothing here; no private key is kept.
- The Linux keyring chooses its own cipher, which has not been reviewed. On Linux, secrets also cross the session bus without encryption of their own.

## Implementation

Go, built with `CGO_ENABLED=0`, with the official `modelcontextprotocol/go-sdk` over stdio and TOTP from the standard library. Security.framework is reached without cgo so that every release archive still cross-compiles. The CDP client is a small hand-written one over a WebSocket library: acred needs about a dozen methods, and a general automation library would want to own the browser and could log protocol traffic that contains secrets.

```
cmd/acred          process entry point
internal/cli       commands, flags, output, and the mcp subcommand
internal/tui       the terminal UI, over an interface that internal/cli implements
internal/confirm   asking the person in a dialog of the system's
internal/clipboard the clipboard of the computer the person sits at
internal/backup    the encrypted file of every account, its passphrases, and making a new file
internal/importer  reading the exports of other password managers, and writing Bitwarden's
internal/acrederr  stable failure codes shared by every package
internal/origin    account origin parsing and matching
internal/vault     accounts and the stores that keep them; secret commands
internal/fill      tab selection, origin match, page and passkey scripts, fill and submit; defines Browser and Realm
internal/cdp       browser resolution and the CDP implementation of Browser
internal/passkey   passkeys: keys, algorithms, and what answers a registration or a sign-in
internal/extension the extension implementation of Browser: native host, socket, host manifests
extension/         the Chromium extension in TypeScript, to which the build adds the page and passkey scripts
internal/totp      code generation and the queue
```

## End-to-end tests

The [end-to-end tests](development.md#tests) sign in to a test application, a password page and then a TOTP page in one fill, through the CLI and `acred mcp`, driven once by Chrome DevTools MCP and once by headless Playwright MCP. The application serves an unapproved origin on a second loopback port. The tests check that:

- a redirect to the unapproved origin stops the fill, including a navigation that lands between the origin check and the fill;
- a snapshot taken by either tool after each fill contains neither the password nor the code;
- two directories with the default profile, as two worktrees have, each fill only their own browser, and a stale port file is refused;
- two concurrent TOTP fills for one account are served in different periods;
- two tabs on the same origin are refused without a target ID and filled correctly with one.

## Verified

Checked against Chrome 159, chrome-devtools-mcp 1.17.0, and Playwright MCP 0.0.88, each launching headless Chrome itself:

- Both tools resolve `.acred/profile` against their working directory and, given `--remote-debugging-port=0`, write `DevToolsActivePort` there. A second client connects alongside the tool. A wrong or missing GUID is rejected.
- A page at `http://app.localhost:<port>` loads without a hosts entry and reports that origin.
- A tab target ID from `get_tab_id`, and a page target ID from Playwright's `browser_run_code_unsafe`, each resolve to the right page from a second client. The tab target survives a cross-origin navigation.
- An isolated world fails with "Cannot find context" after both cross-origin and same-origin navigations. State kept in its global object is invisible to the page.
- Values set from the isolated world reach page listeners, and both tools keep working afterward. Without a submit, Chrome DevTools MCP shows the password as bullets and Playwright MCP shows it in plaintext.
- Clicking the default button from the isolated world submits a classic form with the button's value, and reaches both a `submit` handler and a button `click` handler in a single-page form. A form without a button submits directly. A page that submits itself on input is detected, and a field that keeps its value is cleared.

Checked with a plain CDP client against headless Chrome 159:

- After a navigation to another site, a call by the old numeric context ID ran in the new document on the other origin. The same call through an object handle failed with "Cannot find context".
- A call in flight during a navigation fails with "Inspected target navigated or closed". When the tab is closed instead, the call is never answered.
- A closed tab sends `Target.detachedFromTarget` on a connection to the browser, which stays open, also when it was the only tab. A connection to the tab's own WebSocket URL gets `Inspector.detached` with reason `target_closed`, and is closed. A browser that `Browser.close` stops sends the same before its connections end.
- An open `alert` leaves calls unanswered, including the call that clicked the button.
- In a form whose first submit button is disabled until the password has a value, the first enabled button before filling was a second, unrelated one. The first button became enabled shortly after the fill.
- `Target.getTargets` omits tab targets unless given a filter.

Checked with `scripts/test-linux-keyring.sh`, against gnome-keyring 48.0 under `dbus-run-session` with a throwaway keyring in a Debian 13 container (linux/arm64):

- Save, read, list, replace with the same and with changed metadata, and removal work through the backend, and a replacement leaves one item. A few concurrent saves and reads of one account all succeed; under many constant writers a call can fail with `store_unavailable`, and a retry fixes it. Without the alias-first ordering above, the same load crashed the daemon.

Checked once by hand in the same container:

- With no provider installed, and with a provider that has no default collection, reads report `store_unavailable`.
- With the collection locked and no display for the unlock prompt, gnome-keyring dismisses the prompt and reads report `store_denied`.

Checked with `task test:compiled` in a Debian 13 container (linux/arm64) with Debian's Chromium, against the compiled program:

- With gnome-keyring under `dbus-run-session`: `account add` at a pseudo-terminal, `account list`, a sign-in, and `account rm`; then `save_account`, `list_accounts`, and a sign-in through `acred mcp` on stdio, which exits when its stdin closes. Each sign-in is one `fill`, [followed](#following-a-sign-in) from the password page to the code page, and the test application accepts both. None of them shows the password, the TOTP secret, or a filled code.
- With no D-Bus session bus and the default store, `doctor` reports `store_unavailable` and names the file store. With `ACRED_STORE=file`, the program adds an account at a pseudo-terminal, replaces it, lists it, signs in to the test application with it in one `fill`, code included, and removes it.

Checked against the live Data Protection keychain on macOS 27.2.1 (arm64), with `task cli:build` signing `acred.app` with the Developer ID identity and the committed profile, and a temporary account with made-up credentials:

- `bin/acred`, a symlink into the bundle, passes `codesign --verify --deep --strict`. Through it, `account add`, `account list`, a password fill, a TOTP fill, a sign-in over `mcp`, and `account rm` saved, listed, read, and deleted the account against the test application in headless Chrome, with no macOS access prompt. Replacing the account with different origins left one entry with the new ones.
- While the account existed, the file-based keychains held no item under acred's service, `cloud.brett.acred`.
- A plain `go build`, which carries only the linker's ad-hoc signature, reports `store_unavailable` (OSStatus -34018) for `account add`, `account list`, `account rm`, a password fill, and a TOTP fill, and leaves no item in the file-based keychains.
- The executable copied out of the bundle is killed at launch with SIGKILL (`Killed: 9`, shell status 137) and prints nothing; `amfid` logs `AppleMobileFileIntegrityError` -420, "The signature on the file is invalid".

Checked over SSH to the same Mac, with its user logged in at the desktop and a temporary account with made-up credentials: `account list`, a password fill into headless Chrome 159, and `account rm` work against the keychain with no prompt.

Checked with ungoogled Chromium 159.0.8154.107 on macOS 27.2.1 (arm64):

- With `CHROME_PATH` naming it, `task test:browser` passes: the page script tests, and the end-to-end sign-ins through Chrome DevTools MCP 1.17.0 and Playwright MCP 0.0.88, both headless.
- Started headed by hand with a fixed debugging port and driven by Chrome DevTools MCP 1.17.0 through `--browserUrl`, it was signed in to by the CLI and `acred mcp` through `--cdp-endpoint`, against the test application with an in-memory store.

Checked with Google Chrome 159.0.8154.113 on macOS 27.2.1 (arm64): `task test:browser` passes with `CHROME_PATH` unset. The tests of the extension are skipped, since Chrome loads no unpacked one.

Checked in a Debian 13 container (linux/arm64) with Debian's Chromium 156.0.8078.159 and Google Chrome 159.0.8154.112: `task test:browser` passes with Chromium alone, with both installed (which uses Chrome), and with `CHROME_PATH` naming Chromium.

Checked for `payment` in [registering](#registering), headless:

- In an Ubuntu 26.04 container (linux/arm64), Google Chrome 159.0.8154.112 leaves `get()` with `payment`, and `create()` with `isPayment`, waiting. With `--enable-features=SecurePaymentConfirmationBrowser` it refuses both.
- On macOS 27.2.1 (arm64) with the screen locked, Google Chrome 159.0.8154.113 fails a payment passkey with `NotAllowedError`, and macOS logs that it cancelled the request because "System authentication is running". That an unlocked Mac asks and the call waits is from Chromium's source, not tried here, since it would ask on the person's screen. On a macOS runner of GitHub, Chrome says it has a platform authenticator, and the call was still waiting after 10 seconds.
- With a virtual authenticator that cannot verify the person, Chrome and Chromium fail the payment passkey with `NotAllowedError` on macOS, and Chrome does on Linux.

Checked in the Debian container with a throwaway unpacked extension, headless, before the [extension](#browser-extension) was built:

- `--load-extension` loads it. Chrome 159 ignores the flag.
- A script injected into the isolated world with `scripting.executeScript` reads the page's `self.origin`, and state kept in its global object is invisible to the page. Evaluating a string there is refused by the content security policy.
- A port the script opens to the extension's worker is reported closed to the worker after a same-origin navigation, after a cross-origin navigation, and when the tab closes.
- The extension's tab IDs are not CDP target IDs.
- A native messaging host named by a manifest in `<user-data-dir>/NativeMessagingHosts` is started when the worker connects, and receives the extension's origin as its first argument.
- The worker is a CDP target. A second client attached to it and ran code there, including the call that starts the native host.

Checked with the extension in ungoogled Chromium 159.0.8154.107 on macOS 27.2.1 (arm64), headless:

- The page script tests and the sign-in with its navigations pass through the extension, and a two-step sign-in completes in a browser started with no debugging port.
- The worker and its host outlive 75 seconds of idleness, and the worker starts a new host after its host is killed.

The tests of the transport grant their loopback sites in the manifest of the built extension, since the click that grants a site cannot be made headless. That click was checked by hand, as below.

Checked there with the [popup](#filling-as-a-person), headless, the extension granted no site:

- `Extensions.triggerAction`, over `--remote-debugging-pipe` with `--enable-unsafe-extension-debugging`, clicks the toolbar button: it opens the popup and gives access to the tab, and the access stays across a same-origin navigation. The popup lists, with the keyboard on the first account, and signs in to the test application in two steps with a code, including while closed. The socket lists and opens nothing meanwhile.
- A popup that navigates from one page of the extension to another loses the keyboard: its document no longer has the focus. The list and the form are therefore one page.
- With no host manifest, or one that names a missing program, the browser says "Specified native messaging host not found.", by which the popup knows to show how to set acred up. After any other failure to connect, "Retry" connects once the cause is gone.
- `chrome.action.openPopup` opens the popup without a user gesture, and gives no access.
- The shortcut is registered, but no key sent over CDP reaches it, so the test dispatches the command to the worker's listener. No headless browser opens the right-click menu either, so its click is dispatched the same way. A real key press, a real choice from the menu, and a fill in a headed everyday profile, are not verified.

Checked with [changing accounts](#changing-accounts) in the same browser, headless, with a confirmer that the test answers in place of the system's:

- The popup offers the tab's origin. By keyboard, a save, a replacement, and a removal apply under `confirm` once approved and not before, and at once under `allow`; `deny` refuses all three. No tab is opened, and a saved account signs in.
- A save whose popup closes while the question is open applies if approved, and if not, is shown as refused when the popup next opens.
- The form opens in a window with the name and the site, without what else was typed, and closes once it has saved.
- A save or removal driven through the worker over CDP is not applied without the approval, a second one is refused while the first is asked about, and ending the worker's connection withdraws the question.
- The site access is asked for by the checkbox, during the key press. The prompt itself cannot be answered headless. It and taking access back were checked by hand, as below.

Checked with [importing](#importing-in-the-extension) in the same browser, headless: a file set on the settings page's input, as the file dialog would, adds its new logins once approved, and the popup fills one, which `list_accounts` does not give. A file just under the limit is sent whole. A worker that is stopped during the question withdraws it. The system's file dialog, and an export of a real browser, are not verified.

Checked by hand on macOS 27.2 with the signed bundle, a throwaway store, and `go run -tags handcheck ./internal/confirm/handcheck bin/acred`, after `task cli:build`: a save approved with Touch ID and a replacement approved with the login password apply; a canceled removal and a canceled save do not; and a question left alone closes after two minutes and changes nothing. Each dialog names acred and shows the operation, the name, and every origin, a line near the limit whole.

Checked by hand on 2026-12-31 in Chrome on macOS, with the extension loaded unpacked and the test application of `task extension:dev`: a save from the popup raises the dialog of a host that the browser started and applies once approved with Touch ID, and the popup stays open behind the dialog. The checkbox asks for access to the site, and clearing it takes the site off the list in Settings. The form's window saves after a copy from another application. With the browser fullscreen, that window opens as a fullscreen window of its own and not as a small one, and still saves.

Checked by hand on 2026-12-31 in Chrome on macOS: the popup stays open behind the Touch ID dialog of a save.

Checked in Chromium, in the form of an account: focus, arrows, and select-all keep a saved secret; typing at its start, middle, or end, and inserting text at once, replace the whole of it; Backspace and Delete clear it. Undo does not bring it back, hence "Restore".

Not verified: an approval with an Apple Watch; by hand, that `Esc` empties the search of a popup without closing it; writing the pasteboard from a host that the browser started; and copying from the popup without the `clipboardWrite` permission.

Checked by hand on the published v0.1.0 for Apple silicon: the signature, the stapled ticket, and `spctl`, which accepts the bundle as notarized with the quarantine attribute set by hand.

Not verified: opening a release that a browser downloaded; the keychain with the screen locked, after a restart, or over SSH with nobody logged in at the desktop; KWallet or any Secret Service other than GNOME Keyring; browsers other than Chrome and Chromium, including Edge and Brave; Playwright's bundled Chromium; and the commands of 1Password against a real account.

Checked in January 2027 in a Debian 13 container (linux/arm64) with acred at 29a778c, the file store, and made-up logins:

- `bw` 2026.11.2, signed in to a Vaultwarden 1.38.0 on the same machine. The terminal UI listed its logins and saved an account from each, `account check` gave `ok` for every command, one with quotes, `$`, and a backslash in its password, and `acred fill` signed in to `acred example-site` with the password and then the code. With the vault locked, each command ended with `exit status 1`, the fill was `source_failed`, and the terminal UI named the command that unlocks it. Unlocked again, all gave `ok`. With the session as a [token](#tokens) and in no environment, the commands gave their values.
- `op` 2.44.0 has no server to run without an account. With a stand-in for a Connect server that answers as its public API does, `op item get --format json` printed the fields that acred reads, and the `op read` commands that acred writes gave their values, with `OP_CONNECT_TOKEN` as a token and not without it. `op` refuses `item list`, and `item get --otp` without JSON, with a Connect server, so listing 1Password's logins and its TOTP command were tried with a stand-in for `op` alone.

Checked with `task test:browser`, in ungoogled Chromium 159.0.8154.107 on macOS 27.2.1 (arm64), headless: acred [registers](#registering) a passkey with the test application at a `localhost` name in ML-DSA-44, -65, and -87, EdDSA, ES256, and RS256, and the application verifies each registration's client data, attestation object, and public key, over CDP and through the extension. No third party's site was tried.

Checked the same way: acred [signs in](#signing-in-with-one) with each of those six, over the CLI and `acred mcp`, through each transport, and again after a backup and a restore into an empty store, and the application verifies each signature, client data, and authenticator data, its [backup flags](#backup-flags) included. No third party's site was tried.

Checked before registering was built, for [passkeys](#passkeys), against headless Google Chrome 159.0.8154.113 on macOS 27.2.1 (arm64), with two CDP connections and a throwaway profile:

- A virtual authenticator belongs to the tab's frame tree. It serves that tab and its frames, also after a cross-site navigation, but not another tab or a popup. A tab takes one internal authenticator. It is gone when the session that added it detaches or its connection closes, when another session disables the domain, and when any other session on the tab detaches, even one that never used the domain.
- A second session on the tab, given the authenticator's ID, reads the private key with `getCredentials`. It was sent no `credentialAdded` or `credentialAsserted` event, and `getCredentials` with that ID fails from another tab. A trace recorded while a credential was added held neither key nor ID.
- A credential the page creates is returned with its private key, by `getCredentials` and in `credentialAdded`. The authenticator offers `packed` attestation with a test AAGUID, and creates ML-DSA (`-48`, `-49`, `-50`), `-8`, `-7`, and `-257` credentials.
- A counter set to -1 stays 0. Any other value goes up by one for each sign-in, two authenticators given the same value report the same one, and 4294967295 wraps to 0.
- With `get()` replaced in the page, an ES256 assertion made outside the browser reaches the page as `PublicKeyCredential` and `AuthenticatorAssertionResponse` instances, and its signature verifies. A reference to `get()` taken earlier still reaches the browser.

And in ungoogled Chromium 159.0.8154.107 with a throwaway extension: `chrome.debugger` adds a credential and reads its key; a `webAuthenticationProxy` receives a page's request with its origin; and a `MAIN` world script injected with `scripting.executeScript` replaces `get()`. From Chromium's source, not tried with a real authenticator: a tab with a virtual one discovers no other.

Checked for [trust boundaries](#between-the-agent-and-the-browser) against headless Google Chrome 159.0.8154.113 on macOS 27.2.1, with acred built at 044431b using the file store and made-up accounts, chrome-devtools-mcp 1.17.0, and Playwright MCP 0.0.88:

- A CDP client answered `https://bank.example` itself with a made-up form (`Fetch.fulfillRequest`, with no server, DNS, or certificate) in a browser of its own, ran `acred fill` with `--cdp-endpoint` and `--no-submit`, and read the password from the field.
- A listener added before a fill saved the password to `localStorage`, where it was read after the fill returned. `Network.requestWillBeSent` showed the whole body of a login request.
- Through a relay, both browser tools sent `Runtime.evaluate`, `Runtime.callFunctionOn`, and `Page.addScriptToEvaluateOnNewDocument` to navigate, snapshot, type, and click.
- Playwright MCP listed `browser_run_code_unsafe` by default, and from its `page` object it ran `id -un` as the user in the tool's Node process. Chrome DevTools MCP was not tried for the same.
- Chrome started with `--remote-debugging-pipe` answered on the pipe, wrote no `DevToolsActivePort`, and listened on no TCP socket.

## Deferred

Forms in frames within frames, in frames in shadow roots, or in closed shadow roots, registration and passkeys in a frame, Chrome's approval-based debugging of the everyday profile, finding an ephemeral browser by process ancestry, shorthand for popular credential managers, the extension for Firefox and Safari, its publication in browser stores, a confirmation on Linux, and stores that run as separate programs.
