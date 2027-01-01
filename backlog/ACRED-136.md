---
id: ACRED-136
title: Start the browsers of the agent tools and the demo without a code signature copy
status: in-progress
priority: low
created: 2027-01-01T17:41:22Z
updated: 2027-01-01T17:41:32Z
---

On macOS, Chromium hard-links its program into a temporary copy of its app at each start (the feature MacAppCodeSignClone). A browser that starts meanwhile can be killed as it starts: 8 in 3,026 starts, three at once, and none in 3,760 with the feature off. ACRED-134 turned it off for the browsers of internal/chrometest and of the examples shim.

Still on it: the browsers that DevTools MCP and Playwright MCP start in internal/e2e/harness_test.go and examples_test.go, and the one of internal/e2e/demo. They can die at start, and can kill another that is starting. Playwright passes a --disable-features list of its own, which a second flag would replace; its list has to stay.

## Acceptance criteria

- [ ] On macOS, no browser that the browser tests or task docs:demo start makes a code signature copy, shown by the process arguments or by no new directory under the code_sign_clone directory during a run
- [ ] The features that Playwright turns off itself stay off

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
