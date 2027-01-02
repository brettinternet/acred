---
id: ACRED-167
title: Decide how long a fill waits for a page on a busy computer
status: draft
labels: [security]
created: 2027-01-02T10:06:42Z
updated: 2027-01-02T10:06:42Z
---

Seen in CI on macOS at 073a824. Once the values are written, a fill waits two frames, or 50 ms where none is drawn, and looks again (`settle` in internal/fill/page.js; docs/design.md, on pages that change as they are filled). On a starved computer no frame came within 50 ms, so a confirmation input that the page adds with the next frame came after the look. The fill reported the new password as filled, with the confirmation empty and no offer to retry. The test page now adds it within 50 ms, so the tests no longer depend on this.

With a submit the page is looked at once more before the click, so this concerns a fill of new-password alone.

Options: keep 50 ms and say so, or wait longer where the page is visible and no frame has come, such as 250 ms, and keep 50 ms in a hidden tab, which never draws. The second changes the page script, so its digest.

## Acceptance criteria

- [ ] docs/design.md says what was decided, and a page that adds its confirmation late is tested for it

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
