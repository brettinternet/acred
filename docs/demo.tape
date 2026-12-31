# From the repository root: task docs:demo
# Requires VHS 0.12.1, FFmpeg, ttyd, Go, and Chrome or Chromium.
Output docs/demo.gif

Set Shell "bash"
Set FontSize 18
Set Width 1200
Set Height 660
Set Padding 12
Set Theme "Catppuccin Mocha"
Set TypingSpeed 60ms
Set Framerate 15
Set WaitTimeout 60s

Hide
Type "mise exec go -- go run ./internal/e2e/demo"
Enter
Wait+Screen /Password/
Wait
Sleep 500ms
Show
Sleep 1500ms
Type "acred account ls"
Enter
Wait
Sleep 2s
# Password step, then the code.
Type "acred fill"
Enter
Wait+Screen /Verification/
Wait
Sleep 2s
Type "acred fill"
Enter
Wait+Screen /Welcome/
Wait
Sleep 2500ms
# The same page on another origin.
Type "open http://acme-login.localhost:8766/login"
Enter
Wait+Screen /Password/
Wait
Sleep 1500ms
Type "acred fill"
Enter
Wait+Screen /no_matching_account/
Wait
Sleep 5s
Hide
Type "exit"
Enter
Sleep 2s
