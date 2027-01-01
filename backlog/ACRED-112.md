---
id: ACRED-112
title: Limit what a tab address tells an agent
status: in-progress
type: bug
priority: low
labels: [security]
created: 2027-01-01T02:34:47Z
updated: 2027-01-01T03:47:58Z
---

When no tab matches, or more than one does, `details.candidates` and the message give the redacted URL of each tab. A page chooses its own path with `history.pushState`, so a hostile page can put words in front of an agent there.

### Found so far
- Reported by the worker of ACRED-100, from reading the code; not tried. That item keeps thrown text out, and leaves addresses as `docs/design.md` has them.
- An agent that drives a browser sees such addresses from its own tools too, so the gain is small. `details.found` also holds text of the page, by design.

### Requirements
- Decide first whether this is worth a change, and if not, say in `docs/design.md` that a path is chosen by the page, and close this.
- If it is: keep what an agent needs to choose a tab, such as the origin, the target ID, and a path that is short and of ordinary characters, and leave out the rest. The same for every place that gives an address to an agent.

## Acceptance criteria

- [x] A tab whose path the page made into a sentence cannot put that sentence before an agent, and two tabs of one origin can still be told apart
  Evidence: ran 3ba5030e4140: mise exec go -- go test -count=1 -v ./internal/fill ./internal/cli ./internal/tui -run '^(TestRedactURL|TestMCPErrors|TestTabRowsStayApart)$'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 3ba5030e4140: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 3ba5030e4140: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -e "^-func " -e "^+.*t\.Skip"' # Only removed test lines since main are two in TestMCPErrors, each replaced by itself plus a P8 long-path case; no test function removed, no skip added
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 3ba5030e4140: docs/design.md (Tab and account selection, TUI tab reading, extension socket) and docs/tui.md (Filling) state the person and agent forms as implemented; README and command help say nothing of the path
