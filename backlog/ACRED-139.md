---
id: ACRED-139
title: Have the payment cases of the passkey options test pass on the CI runners
status: todo
created: 2027-01-01T21:23:50Z
updated: 2027-01-01T23:36:00Z
---

The last CI run on GitHub, 53162479424 on 6582bc6, failed on ubuntu-latest and macos-latest in `task test:browser`, each only in `TestPasskeyOptionsAsTheBrowserReadsThem/cdp` (internal/fill/passkey_browser_test.go). That commit has ACRED-132. In each failed case the browser's own call, without acred in the page, was still waiting after 10 seconds where the test wants an error:

- Ubuntu: get() with `extensions: {payment: {}}` and with `{payment: {isPayment: true}}`, want NotAllowedError; create() with `{payment: {isPayment: true}}`, want NotSupportedError.
- macOS: create() with the platform authenticator and `{payment: {isPayment: true}}`, want NotAllowedError, which the test expects where isUserVerifyingPlatformAuthenticatorAvailable() is true. On a Mac with Touch ID it passes.

Main is red for this alone. The suite was seen to pass with Google Chrome 159.0.8154.112 in a Debian container, so first find what differs: the version on the runner, a feature of Chrome that is on or off there, headless, no Touch ID enrolled, or time.

### To settle

- Whether the browser on a runner really leaves these calls waiting, or needs longer than 10 seconds.
- What tells the two apart in the page or the browser, so that each case is still checked with the one right answer. Not a list of accepted answers, and no skip.
- Whether what acred refuses for payment is still right where the browser does not refuse it.

## Acceptance criteria

- [x] The cause is shown for Ubuntu and for macOS, from the log of a CI run or from a browser set up alike
  Evidence: claimed 3a9956491346: Ubuntu shown in a container and the CI log; the macOS part is inferred from Chromium source and the CI log, accepted by the owner
- [x] TestPasskeyOptionsAsTheBrowserReadsThem passes in a browser set up as on the Ubuntu runner, and still on this Mac in Google Chrome and Chromium
  Evidence: ran 69b4e0454dc4: mise exec go -- bash -c 'set -euo pipefail; T=TestPasskeyOptionsAsTheBrowserReadsThem; GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -tags browser -o /tmp/acred139-verify/bin/rec.test ./internal/fill/; docker run --rm -i --platform linux/arm64 --init --shm-size=1g ubuntu:26.04 sh -ec "cd /tmp; cat >t; chmod +x t; (apt-get update; apt-get install -y ca-certificates curl procps; curl -fsSLo c.deb https://dl.google.com/linux/chrome/deb/pool/main/g/google-chrome-stable/google-chrome-stable_159.0.8154.112-1_arm64.deb; apt-get install -y ./c.deb) >l 2>&1; google-chrome --version; ./t -test.v -test.run $T >o || { grep -e FAIL -e want o; exit 1; }; grep -e \"PASS: $T/cdp \" o" </tmp/acred139-verify/bin/rec.test; CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -tags browser -count=1 -v -run $T ./internal/fill/ | grep -E "^ +--- PASS: $T/(cdp|extension) "' # Ubuntu 26.04 arm64 (runner is x64) with Google Chrome 159.0.8154.112, then Chromium on this Mac; Google Chrome on this Mac is in the handoff
- [x] docs/design.md says how browsers differ on payment passkeys, where what it says now is not the whole of it
  Evidence: ran 69b4e0454dc4: bash -c 'grep -q extension:payment docs/design.md && grep -q "While the screen is locked macOS refuses at once" docs/design.md && grep -q "Checked for .payment. in" docs/design.md' # Read docs/design.md, Registering and the checks; runs are in the handoff

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 69b4e0454dc4: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 69b4e0454dc4: mise exec go -- bash -c 'set -euo pipefail; export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; T=TestPasskeyOptionsAsTheBrowserReadsThem; mkdir -p /tmp/acred139-verify/base; git archive "$(git merge-base main HEAD)" | tar x -C /tmp/acred139-verify/base; go -C /tmp/acred139-verify/base test -tags browser -count=1 -v -run $T ./internal/fill/ | grep -e "--- PASS" | sed "s/ ([0-9.]*s)$//" | sort > /tmp/acred139-verify/names.base; go test -tags browser -count=1 -v -run $T ./internal/fill/ | grep -e "--- PASS" | sed "s/ ([0-9.]*s)$//" | sort > /tmp/acred139-verify/names.head; diff /tmp/acred139-verify/names.base /tmp/acred139-verify/names.head; wc -l < /tmp/acred139-verify/names.head; ! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^[+].*[.]Skip|^-func Test"' # Same subtest names pass in Chromium at the merge base and at HEAD; no Skip added, no test func removed; mutations of passkey.js and of the expectations still fail the test
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 69b4e0454dc4: mise exec task -- bash -c '! grep -qi payment README.md && task check:format' # Formatting and no payment claim in README; the sentences of docs/design.md and docs/development.md were read against runs and Chromium source, see the handoff
- [x] Human: decide how the macOS half of criterion 1 is settled; write (a) or (b) as this entry's evidence. (a) Recommended: accept the macOS cause as inferred. Shown: on the runner Chrome reported a platform authenticator and its payment call was still waiting after 10 seconds; on this Mac with the screen locked, macOS cancels Touch ID at once. Not shown: why the call waits on the runner, by Chromium's source either because macOS asks and no one answers, or because only iCloud Keychain is there and Touch ID is never asked. The fix works whichever it is, since the test now uses a virtual authenticator. (b) Have the macOS runner show it, which needs you to allow a push: a throwaway branch and a draft pull request (ci.yaml runs only for main and pull requests), with the test as before c0eee43 (`git checkout c0eee43^ -- internal/fill/passkey_browser_test.go internal/chrometest/chrome.go`) and, right after the browser tests and also when they fail, a macOS step whose output is the log: `log show --last 15m --style compact --predicate 'subsystem == "com.apple.LocalAuthentication" AND eventMessage CONTAINS "evaluateAccessControl"'`. A Google Chrome line `evaluateAccessControl:<SecAccessControlRef` whose `returned` line comes only about 10 seconds later, or never, shows that macOS asked and Chrome waited; no such line from Google Chrome, in a log that has others of that subsystem, points to Touch ID never being asked.
  Evidence: claimed 3a9956491346: (a) accepted by the owner: the macOS cause stays inferred
