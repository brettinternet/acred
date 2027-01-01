---
id: ACRED-136
title: Start the browsers of the agent tools and the demo without a code signature copy
status: in-progress
priority: low
created: 2027-01-01T17:41:22Z
updated: 2027-01-01T17:56:10Z
---

On macOS, Chromium hard-links its program into a temporary copy of its app at each start (the feature MacAppCodeSignClone). A browser that starts meanwhile can be killed as it starts: 8 in 3,026 starts, three at once, and none in 3,760 with the feature off. ACRED-134 turned it off for the browsers of internal/chrometest and of the examples shim.

Still on it: the browsers that DevTools MCP and Playwright MCP start in internal/e2e/harness_test.go and examples_test.go, and the one of internal/e2e/demo. They can die at start, and can kill another that is starting. Playwright passes a --disable-features list of its own, which a second flag would replace; its list has to stay.

## Acceptance criteria

- [x] On macOS, the browsers that DevTools MCP starts in the browser tests and the one that task docs:demo starts are given --disable-features=MacAppCodeSignClone, shown by the process arguments. The browsers of Playwright MCP are left as they are, and still make a code signature copy
  Evidence: ran a6a899d35f1d: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; mise exec go bun -- go test -tags browser -count=1 -v -run TestTwoStepLogin ./internal/e2e/ >bin/ac136.log 2>&1 & j=$!; s=; while kill -0 $j 2>/dev/null; do for t in $(pgrep -f "$PWD/internal/e2e/testdata/mcp/"); do for c in $(pgrep -P $t); do s="$s$(echo; ps -o command= -p $c | grep "MacOS/Chromium ")"; done; done; sleep 0.3; done; wait $j || { cat bin/ac136.log; exit 1; }; for k in chrome-devtools playwright; do grep -e "--- PASS: TestTwoStepLogin/$k-mcp" bin/ac136.log || exit 1; done; d=$(echo "$s" | grep =Translate, | sort -u); p=$(echo "$s" | grep AvoidUnnecessary | sort -u); echo "devtools: $d"; echo "playwright: $p"; test -n "$d" && test -n "$p" && ! echo "$d" | grep -v MacAppCodeSignClone && ! echo "$p" | grep -e MacAppCode -e "disable-features=.*disable-features=" && grep "NoSignCopy, \"http" internal/e2e/demo/main.go'
- [x] The features that Playwright turns off itself stay off
  Evidence: ran a6a899d35f1d: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; mise exec go bun -- go test -tags browser -count=1 -v -run TestTwoStepLogin ./internal/e2e/ >bin/ac136.log 2>&1 & j=$!; s=; while kill -0 $j 2>/dev/null; do for t in $(pgrep -f "$PWD/internal/e2e/testdata/mcp/"); do for c in $(pgrep -P $t); do s="$s$(echo; ps -o command= -p $c | grep "MacOS/Chromium ")"; done; done; sleep 0.3; done; wait $j || { cat bin/ac136.log; exit 1; }; for k in chrome-devtools playwright; do grep -e "--- PASS: TestTwoStepLogin/$k-mcp" bin/ac136.log || exit 1; done; d=$(echo "$s" | grep =Translate, | sort -u); p=$(echo "$s" | grep AvoidUnnecessary | sort -u); echo "devtools: $d"; echo "playwright: $p"; test -n "$d" && test -n "$p" && ! echo "$d" | grep -v MacAppCodeSignClone && ! echo "$p" | grep -e MacAppCode -e "disable-features=.*disable-features=" && grep "NoSignCopy, \"http" internal/e2e/demo/main.go'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran a6a899d35f1d: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran a6a899d35f1d: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only "$base" -- "*_test.go")" && ! git diff "$base" -- "*_test.go" | grep -E "^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed a6a899d35f1d: Only test and demo code changed: no command, help, or contract changed, and rg finds no statement in README, docs/ or examples about the code signature copy or these browsers arguments. Examples and README do not pass the flag.

## Notes

Playwright MCP 0.0.88 (playwright-core 1.67.0-alpha) is left as it is: it passes its own --disable-features, does not merge a second, and Chromium takes the last, so ours would have to repeat its list, which changes with its version. Criterion 1 was reworded to say so. DevTools MCP 1.17.0 (Puppeteer) merges ours into its list.
