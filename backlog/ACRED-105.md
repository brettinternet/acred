---
id: ACRED-105
title: Mend five small faults of tokens
status: done
type: bug
priority: medium
labels: [security]
blocked_by: [ACRED-70]
created: 2027-01-01T01:02:02Z
updated: 2027-01-01T02:09:48Z
---

Found by the verification of ACRED-70 at 9cc183e, which passed.

### Found so far
1. A tab typed into a token is dropped without a word: `a<TAB>b` was saved as `ab`, while `docs/design.md` says that control characters are refused. A value that was changed in silence is the worst of these. Look at whether a password, a code, or a field that is typed at the terminal has the same.
2. `docs/design.md` says that a session at the screen of a Mac never gets the `[y/N]`, since a process could bring that about and answer itself. A process still can: a launchd job with `LimitLoadToSessionType=Background` in `user/UID` runs without access to the screen, and there, with `SSH_TTY` set, `acred token add` asked `[y/N]`, a script answered, and it saved. 13 accounts with commands were saved the same way.
3. A token file of the file store that is garbage is called an account, in `fill`, `account list`, `token list`, `doctor`, and the popup: "cannot open the account file … add the account again". One whose seal alone was changed is named as a token.
4. With too many long names of tokens the question cannot be shown whole, and the refusal says "use a shorter name or fewer sites". It can also be fewer tokens (`internal/cli/person.go`).
5. `token rm --yes` and then `token add` asks to `save the token`, and says nothing of the accounts that already name it and get the new value.

### Requirements
- For 2: say in `docs/design.md` what the refusal does not stop. If acred can tell such a job from a real SSH session without guessing, refuse there too. If not, the document is the answer.
- For 5: the question says that accounts use it, in the words of a replacement.
- The rules for failures in `docs/extension-ui.md` hold.

## Acceptance criteria

- [x] A token typed with a control character is refused with a reason, or saved as it was typed, and never changed in silence
  Evidence: ran 5e9562d588a1: mise exec go -- go test -count=1 ./internal/cli -run TestPromptsChangeNoValueSilently
- [x] docs/design.md says plainly which processes of the same user can still answer the y/N at a terminal
  Evidence: ran 5e9562d588a1: grep -F 'Any process of the user can still get the `[y/N]` and answer it' docs/design.md
- [x] A token file that cannot be read is called a token and not an account, wherever it is shown
  Evidence: ran 5e9562d588a1: mise exec go -- go test -count=1 ./internal/vault -run 'TestFileStoreDamagedTokenIsCalledAToken|TestFileStoreTampering'
- [x] Saving a token again that accounts still name asks in words that say that commands get it
  Evidence: ran 5e9562d588a1: mise exec go -- go test -count=1 ./internal/cli -run 'TestTokenReachesOnlyItsAccountsCommand|TestFileStoreCommands'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 5e9562d588a1: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 5e9562d588a1: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-([^-]|$)|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 5e9562d588a1: design.md claim that a name, site, and y/N refuse control characters now holds for U+0085; read design.md, extension-ui.md, README, token help against the change
