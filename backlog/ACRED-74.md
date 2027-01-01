---
id: ACRED-74
title: Fill a sign-in form inside a frame of another site
status: done
type: feature
priority: low
labels: [cdp, extension, security]
blocked_by: [ACRED-41, ACRED-55]
files: [internal/cdp/, internal/fill/, extension/, internal/e2e/, docs/]
created: 2026-12-31T18:37:50Z
updated: 2027-01-01T15:28:00Z
---

Fill a sign-in form that the page shows in a frame served by another site.

### Intent
acred fills only the main frame. A page that shows its sign-in form in a frame from another origin, such as an identity provider inside an application's page, gets `no_field`. The agent's only other way is to type the password, which it does not have. `docs/design.md` lists such frames as deferred.

### Decided
The owner confirmed these on 2026-12-31.
- A frame is filled only if **both** its own origin and the origin of the page around it are origins of the account. A real sign-in page that another site puts in a frame then gets nothing.
- Only frames directly in the main frame, and only ones that are shown.
- Fields in more than one frame are `ambiguous_field`, and the answer lists the frames by origin.
- The main frame is looked at first, and what it has is filled as today.
- A frame's origins match exactly, for a person too. The wider rule of ACRED-56 is for the page whose address a person sees.

### To check first
From memory, and not tried.
- A frame of another site runs in a process of its own and is a CDP target of its own, reached by attaching to it. `Page.createIsolatedWorld` takes a frame.
- Whether a frame of the same origin as the page is filled today, and if not, whether it should be.
- In the extension, whether the access from a click (`activeTab`) reaches a frame of another origin, or only a site that was granted.
- Whether acred can tell that a frame is shown and not covered. If it cannot, the documentation says what a page could do with a hidden frame.

### Found so far
- `Open` in `internal/cdp/client.go` opens the private realm in the main frame, which it finds with `Page.getFrameTree`.
- Tab selection matches the top-level origin, and the origin is checked again as `self.origin` inside the realm. In a frame these are two origins.
- ACRED-41 moves the extension to TypeScript, and ACRED-55 makes a fill follow a sign-in through its pages. This comes after both.

### Requirements
- Every check that a fill makes in the main frame holds in the frame: the origin in the realm, the fields before the secret is read, and the wait for the secret to leave.
- The result names the frame's origin as well as the page's.
- `docs/design.md` no longer lists these frames as deferred.

### Tests
With the application of the end-to-end tests:
- A form in a frame of another origin is filled when the account has both origins, and refused when it has only one of them.
- A page with forms in two frames is refused.
- A frame that goes to another site while a code is waited for gets nothing.

### Out of scope
Closed shadow roots, frames inside frames, and registration in a frame.

## Acceptance criteria

- [x] A sign-in form in a frame of another origin is filled and submitted over CDP when the account has the origins of both the frame and the page
  Evidence: ran fa4237c162eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run 'TestFrames/cdp/^(same_site|another_site|a_page_that_leaves_after_the_submit)$' ./internal/e2e/
- [x] A frame whose page is not one of the account's origins gets nothing, and fields in several frames are refused with ambiguous_field
  Evidence: ran fa4237c162eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run 'TestFrames/.*/^(refused|sandboxed|no_address_of_its_own.*|hidden_while_a_command_runs|the_password_in.*)$' ./internal/e2e/
- [x] The extension fills such a frame too, or docs/design.md says why it cannot
  Evidence: ran fa4237c162eb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run 'TestFrames/extension|TestPersonFillsAFrame|TestExtensionFrameLosesThePagesGrant' ./internal/e2e/ # the extension fills both kinds of frame once the frame site is allowed; docs/design.md#frames says what it cannot
- [x] docs/design.md says what was found about hidden and covered frames
  Evidence: ran fa4237c162eb: grep -n 'acred cannot tell that a frame is not covered' docs/design.md

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran fa4237c162eb: mise exec -- task ci # with CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium, task test:browser also exited 0 on this commit, on the second run; the first failed once in TestFollowSignIn with Chrome did not start
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed fa4237c162eb: Read by the supervisor on the landed commit: no test deleted, skipped, or weakened, and docs/design.md (Frames, Asking, Activity) says what the code does and what it cannot see.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed fa4237c162eb: Read by the supervisor on the landed commit: no test deleted, skipped, or weakened, and docs/design.md (Frames, Asking, Activity) says what the code does and what it cannot see.
