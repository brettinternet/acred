---
id: ACRED-6
title: Implement fill transport seam, tab selection, field detection, and fill/submit engine
status: done
type: feature
priority: high
labels: [cdp, security]
milestone: m1
blocked_by: [ACRED-2, ACRED-3, ACRED-7]
refs: [docs/design.md]
files:
  - internal/fill/
  - .taskfiles/cli.yaml
  - Taskfile.dist.yaml
  - .github/workflows/ci.yaml
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T20:45:47Z
---

Implement `internal/fill` on top of the `Browser`/`Realm` seam from ACRED-7: tab selection, isolated-realm embedded JavaScript page script, field & submit-control detection, and strict secret-handling fill/submit orchestration.

### Design reference
See `docs/design.md` sections **Tab selection**, **Fill and submit**, **Field detection**, **TOTP queue**, **Trust boundaries**, and **Transport**.

### Requirements

#### 1. Transport
Use `Browser`, `Realm`, `Page`, and `ErrGone` as ACRED-7 defines them. `internal/fill` must not import `internal/cdp`. Its browser tests may, from an external `fill_test` package, since `internal/cdp` imports `internal/fill`.

Give every `Realm.Call` a deadline. An open JavaScript dialog, or an `alert` raised by the submit handler, leaves a call unanswered until the dialog is dismissed, and the agent cannot dismiss it while its fill call is pending. Past the deadline return `page_unresponsive` with `Details["submitted"]` and a message saying whether the values may still be in the page.

#### 2. Tab selection
- Never consult browser focus.
- When `TargetID == ""`: list pages via `Browser.Pages`, normalize each page's top-level origin via `internal/origin.Normalize`, and match against the account's allowed origins.
  - 0 matches → `no_matching_tab` with `Details["candidates"]` listing available pages (`id`, `url`, `title`).
  - >1 matches → `ambiguous_tab` with `Details["candidates"]` listing matching pages (`id`, `url`, `title`).
- When `TargetID != ""`: open that target directly via `Browser.Open(ctx, targetID)` (the `Browser` implementation handles both page targets and tab targets). An ID that names no open tab → `no_matching_tab` with the candidates. A tab on an origin the account does not allow → `origin_not_allowed`.

#### 3. Single embedded isolated-realm page script (`//go:embed`)
All DOM inspection, value setting, submission, and clearing runs inside the private realm, storing chosen DOM element references on the realm's global object so only JSON crosses the transport:
- **Scope**: main frame only, traversing open shadow roots (`el.shadowRoot`), considering only visible, enabled inputs (not `disabled`, not `readOnly`, not `hidden`, not `type=hidden`, rendered non-zero box / not `display:none` or `visibility:hidden`).
- **Login field detection**:
  - Find all visible enabled `input[type=password]` excluding `autocomplete="new-password"`.
  - >1 password inputs → `ambiguous_field` reporting what was found.
  - 1 password input → optionally find the visible enabled text/email/username input preceding it in the same form, or, when the password input has no form, preceding it among the inputs that have none. Passwords are ONLY ever written to password inputs.
  - 0 password inputs → look for a single visible enabled username/email candidate (identifier-first flow). A candidate is `type=email`, or a text input whose `autocomplete`, `name`, `id`, or label marks it as a username or email; a lone search box is not one. 0 → `no_field`, >1 → `ambiguous_field`.
- **TOTP field detection**:
  - First look for a single visible enabled input with `autocomplete="one-time-code"`.
  - Failing that, look for a single short numeric/tel/text input whose `name`, `id`, associated `<label>`, `aria-label`, or `placeholder` looks like a verification code (`totp`, `otp`, `code`, `2fa`, `mfa`, `passcode`, `token`).
  - Failing that, look for a row of single-character (`maxlength=1`) visible enabled inputs matching the expected code length (e.g. 6 or 8).
  - 0 → `no_field`, >1 ambiguous candidates → `ambiguous_field` reporting found candidates.
- **Submit control detection** (required when `Submit == true`):
  - Determine owning form (`input.form`).
  - If fields are outside any `<form>` and `Submit == true` → refuse with `no_submit_control` BEFORE reading any secret!
  - Default button = first submit control in tree order belonging to that form, **enabled or not** (`button[type=submit]`, `button:not([type])`, `input[type=submit]`, `input[type=image]`, including controls linked via `form="<id>"`). Forms often keep it disabled until the fields have values. Picking the first *enabled* one instead was tested and chose an unrelated "Google" button.
  - A form with no submit button submits directly (`form.requestSubmit()` / `form.submit()`).
- **Filling and submitting**:
  - Set each input via `Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set`, dispatching bubbling `input` and `change` events. Never use `Input.insertText`.
  - Filling and submitting are two separate calls. The fill call first checks that the detected elements are still connected and still match, because the page may have changed during the TOTP wait; if not, it refuses as detection would, before the secret is sent.
  - The fill call listens for the form's `submit` event. If the event fired, or the fields are gone or empty afterwards, the page submitted itself: skip the click.
  - Otherwise, if the default button is disabled, poll briefly (about 1s) for it to be enabled. If it stays disabled, clear the secret fields and return `no_submit_control`.
  - Click the default button (or submit the buttonless form directly) from a zero-delay timer, so the call returns even when the handler opens a dialog.
  - A username-only fill has no secret field, so it returns after submitting.
  - Wait until the secret has left the page, polling from Go: realm returns `ErrGone` (document replaced), OR all secret fields are disconnected from DOM or emptied. After a short timeout (e.g. 3–5s, configurable for tests), clear any secret field that still retains a value before returning.

#### 4. Strict execution order
1. Select tab & open realm (`defer realm.Close()`).
2. Read `self.origin` inside the realm and verify it matches the account's allowed origins (`origin_not_allowed` if not).
3. Detect fields and submit control inside the realm.
4. For TOTP fill: verify account has TOTP (`no_totp` if absent), THEN reserve a step in `internal/totp` queue and wait for the step. (Refusals in steps 1–3 MUST NOT consume a TOTP step.)
5. Only now read the secret with `vault.Service.Reveal`; everything before this step uses the metadata from `Lookup`. Invoke fill, then submit.
6. `ErrGone` from any call up to and including the fill call → `navigated`. `ErrGone` from any later call → success with `Submitted: true`, because the document already held the values; this covers a page that submits itself on input.
7. Return structured `Result` (`TargetID`, `Origin`, `Filled` fields list e.g. `["username","password"]` or `["totp"]`, `Submitted bool`) — NEVER include any secret value.

### Verification
- Extensive unit tests with fake `Browser`/`Realm` proving:
  - Every refusal code (`no_matching_tab`, `ambiguous_tab`, `origin_not_allowed`, `no_field`, `ambiguous_field`, `no_submit_control`, `navigated`, `page_unresponsive`, `no_totp`, `totp_busy`).
  - Secrets are never read and TOTP queue steps are never reserved when origin/field/submit checks fail.
  - Mid-fill navigation before submit fails with `navigated`; navigation during/after submit succeeds.
  - `Submit=false` (`--no-submit`) permits form-less fields and leaves values without clearing.
- A fake `Realm` cannot run the page script, so test the script itself in headless Chrome through `internal/cdp` against small `httptest` pages: login, identifier-first, a page with only a search box, open shadow root, split TOTP boxes, buttonless form, fields outside a form, two password fields, `new-password`, submit button disabled until filled with a second enabled button after it, self-submitting form, failed login that raises `alert`, and a page that keeps its value.
- Add `task test:browser` for these tests and run it in `ci.yaml`. It fails when Chrome is missing, and plain `task test` does not include it.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] internal/fill implements selection, detection, and fill/submit against the Browser and Realm interfaces with zero CDP dependency outside tests
  Evidence: ran 1ab27f90ed93: sh -c 'deps=$(mise exec go -- go list -deps ./internal/fill) && ! echo "$deps" | grep -q internal/cdp && mise exec go -- go test -count=1 -v ./internal/fill'
- [x] Tab selection matches top-level origins without consulting focus and returns no_matching_tab or ambiguous_tab with candidate ID/URL/title details
  Evidence: ran 1ab27f90ed93: mise exec go -- go test -count=1 -v -run TestRefusalsSpendNothing ./internal/fill
- [x] Embedded isolated-realm JS script enforces self.origin, traverses main frame and open shadow roots, detects login/identifier-first/TOTP fields and the form's first submit button whether or not it is enabled, uses native value setter + input/change events, and clears lingering secrets after submit timeout
  Evidence: ran 1ab27f90ed93: mise exec -- task test:browser # independent verify
- [x] Strict execution order verifies origin, fields, and submit control before reserving a TOTP step or reading secrets
  Evidence: ran 1ab27f90ed93: mise exec go -- go test -count=1 -v -run 'TestRefusalsSpendNothing|TestTOTP' ./internal/fill
- [x] ErrGone up to and including the fill call returns navigated; ErrGone from any later call completes as success; Result never contains secrets
  Evidence: ran 1ab27f90ed93: mise exec go -- go test -count=1 -v -run 'TestRefusalsSpendNothing|TestAfterDetection|TestCancelClears' ./internal/fill
- [x] Unit tests pass under task race and task ci
  Evidence: ran 1ab27f90ed93: mise exec -- task race ci # independent verify
- [x] An open dialog, before or after submit, ends in page_unresponsive within the deadline instead of a hang
  Evidence: ran 1ab27f90ed93: mise exec go -- go test -count=1 -tags browser -v -run 'TestPageScript/alert|TestAfterDetection/dialog' ./internal/fill # independent verify
- [x] task test:browser runs the page script in headless Chrome over the listed page shapes, locally and in ci.yaml
  Evidence: ran 1ab27f90ed93: sh -c 'grep -q "run: task test:browser" .github/workflows/ci.yaml && mise exec -- task test:browser' # independent verify

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 1ab27f90ed93: mise exec -- task ci # independent verify
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 1ab27f90ed93: git diff --exit-code --diff-filter=DM main -- '*_test.go' # independent verify
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 1ab27f90ed93: No command added, so README and help are unchanged and still accurate; docs/design.md records the call deadline and field rules settled here; docs/development.md documents task test:browser.
