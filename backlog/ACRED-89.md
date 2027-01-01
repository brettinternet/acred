---
id: ACRED-89
title: Record the pictures of the README and the popup again
status: in-progress
priority: low
labels: [docs]
blocked_by: [ACRED-65]
created: 2026-12-31T20:45:31Z
updated: 2027-01-01T16:48:54Z
---

`docs/demo.gif` shows `acred account ls` without the USERNAME column, and `docs/extension-ui.png` shows rows without usernames, both since ACRED-52. Later items change the popup again, so this waits for the last of them that changes its list.

`task docs:demo` records the GIF. `docs/extension-ui.md` shows the picture.

## Acceptance criteria

- [ ] docs/demo.gif and docs/extension-ui.png show what the build shows

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
