---
id: ACRED-6
title: Implement fill transport seam, tab selection, field detection, and fill/submit engine
status: todo
type: feature
priority: high
labels: [cdp, security]
milestone: m1
blocked_by: [ACRED-1, ACRED-2, ACRED-3]
refs: [docs/design.md]
files: [internal/fill/]
created: 2026-12-30T19:32:55Z
updated: 2026-12-30T19:34:32Z
---

Implement `internal/fill`: the transport-agnostic `Browser`/`Realm` interfaces, tab selection, isolated-realm embedded JavaScript page script, field & submit-control detection, and strict secret-handling fill/submit orchestration.

### Design reference
See `docs/design.md` sections **Tab selection**, **Fill and submit**, **Field detection**, **TOTP queue**, **Trust boundaries**, and **Transport**.

### Requirements

#### 1. Transport interfaces (`internal/fill`)
Define the exact transport seam from `docs/design.md`:
```go
type Page struct {
    ID    string `json:"id"`
    URL   string `json:"url"`
    Title string `json:"title"`
}

type Browser interface {
    Pages(ctx context.Context) ([]Page, error)
    Open(ctx context.Context, pageID string) (Realm, error)
}

type Realm interface {
    Call(ctx context.Context, function string, args ...any) (json.RawMessage, error)
    Close() error
}
```
Define `var ErrGone = errors.New("realm gone")` returned by `Realm.Call` once the document has been replaced.

#### 2. Tab selection
- Never consult browser focus.
- When `TargetID == ""`: list pages via `Browser.Pages`, normalize each page's top-level origin via `internal/origin.Normalize`, and match against the account's allowed origins.
  - 0 matches → `no_matching_tab` with `Details["candidates"]` listing available pages (`id`, `url`, `title`).
  - >1 matches → `ambiguous_tab` with `Details["candidates"]` listing matching pages (`id`, `url`, `title`).
- When `TargetID != ""`: open that target directly via `Browser.Open(ctx, targetID)` (the `Browser` implementation handles both page targets and tab targets).

#### 3. Single embedded isolated-realm page script (`//go:embed`)
All DOM inspection, value setting, submission, and clearing runs inside the private realm, storing chosen DOM element references on the realm's global object so only JSON crosses the transport:
- **Scope**: main frame only, traversing open shadow roots (`el.shadowRoot`), considering only visible, enabled inputs (not `disabled`, not `readOnly`, not `hidden`, not `type=hidden`, rendered non-zero box / not `display:none` or `visibility:hidden`).
- **Login field detection**:
  - Find all visible enabled `input[type=password]` excluding `autocomplete="new-password"`.
  - >1 password inputs → `ambiguous_field` reporting what was found.
  - 1 password input → optionally find the visible enabled text/email/username input preceding it in the same form. Passwords are ONLY ever written to password inputs.
  - 0 password inputs → look for a single visible enabled username/email candidate (identifier-first flow). 0 → `no_field`, >1 → `ambiguous_field`.
- **TOTP field detection**:
  - First look for a single visible enabled input with `autocomplete="one-time-code"`.
  - Failing that, look for a single short numeric/tel/text input whose `name`, `id`, associated `<label>`, `aria-label`, or `placeholder` looks like a verification code (`totp`, `otp`, `code`, `2fa`, `mfa`, `passcode`, `token`).
  - Failing that, look for a row of single-character (`maxlength=1`) visible enabled inputs matching the expected code length (e.g. 6 or 8).
  - 0 → `no_field`, >1 ambiguous candidates → `ambiguous_field` reporting found candidates.
- **Submit control detection** (required when `Submit == true`):
  - Determine owning form (`input.form`).
  - If fields are outside any `<form>` and `Submit == true` → refuse with `no_submit_control` BEFORE reading any secret!
  - Default button = first enabled submit control belonging to that form (`button[type=submit]`, `button:not([type])`, `input[type=submit]`, `input[type=image]`, including controls linked via `form="<id>"`).
  - A form with no submit button submits directly (`form.requestSubmit()` / `form.submit()`).
- **Filling and submitting**:
  - Set each input via `Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set`, dispatching bubbling `input` and `change` events. Never use `Input.insertText`.
  - If `Submit == true` and the page did not already self-submit/navigate on input, click the default submit button (or submit the buttonless form directly).
  - Wait until the secret has left the page: realm returns `ErrGone` (document replaced), OR all secret fields are disconnected from DOM or emptied. After a short timeout (e.g. 3–5s, configurable for tests), clear any secret field that still retains a value before returning.

#### 4. Strict execution order
1. Select tab & open realm (`defer realm.Close()`).
2. Read `self.origin` inside the realm and verify it matches the account's allowed origins (`origin_not_allowed` if not).
3. Detect fields and submit control inside the realm.
4. For TOTP fill: verify account has TOTP (`no_totp` if absent), THEN reserve a step in `internal/totp` queue and wait for the step. (Refusals in steps 1–3 MUST NOT consume a TOTP step.)
5. Only now read/resolve secret values and invoke fill + submit.
6. `ErrGone` before step 5's submit → return `navigated`. `ErrGone` during/after submit → expected success.
7. Return structured `Result` (`TargetID`, `Origin`, `Filled` fields list e.g. `["username","password"]` or `["totp"]`, `Submitted bool`) — NEVER include any secret value.

### Verification
- Extensive unit tests with fake `Browser`/`Realm` proving:
  - Every refusal code (`no_matching_tab`, `ambiguous_tab`, `origin_not_allowed`, `no_field`, `ambiguous_field`, `no_submit_control`, `navigated`, `no_totp`, `totp_busy`).
  - Secrets are never read and TOTP queue steps are never reserved when origin/field/submit checks fail.
  - Mid-fill navigation before submit fails with `navigated`; navigation during/after submit succeeds.
  - `Submit=false` (`--no-submit`) permits form-less fields and leaves values without clearing.
- Run `task race` and `task ci`.

## Acceptance criteria

- [ ] internal/fill defines Browser, Page, Realm, and ErrGone matching docs/design.md with zero CDP dependency
- [ ] Tab selection matches top-level origins without consulting focus and returns no_matching_tab or ambiguous_tab with candidate ID/URL/title details
- [ ] Embedded isolated-realm JS script enforces self.origin, traverses main frame and open shadow roots, detects login/identifier-first/TOTP fields and default submit control, uses native value setter + input/change events, and clears lingering secrets after submit timeout
- [ ] Strict execution order verifies origin, fields, and submit control before reserving a TOTP step or reading secrets
- [ ] ErrGone before submit returns navigated; ErrGone during or after submit completes as success; Result never contains secrets
- [ ] Unit tests pass under task race and task ci

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
