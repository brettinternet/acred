---
id: ACRED-119
title: Ask the browser for its version once in a test run
status: done
type: bug
priority: medium
created: 2027-01-01T04:03:51Z
updated: 2027-01-02T04:11:27Z
---

A browser test sometimes fails before it begins, with `signal: killed` and no more. `SkipWithoutExtensions` in `internal/chrometest/extension.go` runs the browser with `--version` for every test, and something kills that process.

### Found so far
- Twice on 2026-12-31, on a Mac with many browsers running: `TestStoppedHostClears/hangup` (`stop_test.go:97`) and `TestFillRefusesWhereAcredCannotAsk` (`approve_test.go:184`), both after 0.00s, and both in a process whose test before had just ended. Run again, they pass.
- What kills it is not known. The command alone ran 300 times without a failure, no crash report was written, and no agent was seen to kill browsers.

### Requirements
- Ask for the version once in a test process, since it does not change.
- An error says which command failed, so that the next one can be told from a failure of acred.
- Do not try again on a failure of the browser itself or of a test.

## Acceptance criteria

- [x] The browser tests run the browser with --version at most once in a process, and a failure of that command names it
  Evidence: ran c7723d2804b9: sh -c 'set -eu; d=$(mktemp -d /tmp/acred-audit/a.XXXXXX); c=$d/c; printf "%s\n" "#!/bin/sh" "[ \"\$1\" != --version ] || { echo x >>\$L; case \$M in exit) exit 7;; kill) kill -9 \$\$;; esac; }" "exec /Applications/Chromium.app/Contents/MacOS/Chromium \"\$@\"" >>$c; chmod +x $c; t() { : >>$d/$1$2.n; s=0; M=$1 L=$d/$1$2.n CHROME_PATH=$3 mise exec go bun -- go test -tags browser -count=1 -run "$4" ./internal/$2 >>$d/$1$2.o 2>&1 || s=1; n=$(grep -c x $d/$1$2.n || :); k=$(grep -c "$3 --version: $5" $d/$1$2.o || :); echo "$1 $2: fail=$s calls=$n named=$k"; [ "$s $n $k" = "$6" ]; }; h=DiesWithTestProgram; f="ConnectionLost|RequestIsSignedOnce"; e="CannotFillOrList|ScriptAsksNothing|PopupTextSize"; for p in "chrometest $h 1" "fill $f 3" "e2e $e 3"; do set -- $p; p=$1; r=$2; w=$3; t pass $p $c "$r" x "0 1 0"; t exit $p $c "$r" "exit status 7" "1 1 $w"; t kill $p $c "$r" "signal: killed" "1 1 $w"; [ $p = chrometest ] || t missing $p $d/no "$r" fork/exec "1 0 $w"; done'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: sh -c 'set -eu; [ -z "$(git diff --name-only aca25df^1 aca25df -- "*_test.go")" ]; [ "$(git diff aca25df^1 aca25df | grep -c "^[-+].*t\.Skip")" = 0 ]'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 0f7a3e8eab1b: Read by the supervisor: only internal/chrometest/extension.go changed, which is support for tests; no document speaks of it.
