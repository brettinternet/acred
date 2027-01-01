# Examples

Each directory is one thing acred does, to copy and run.

| Directory                              | Shows                                                                        |
| -------------------------------------- | ---------------------------------------------------------------------------- |
| [`sign-in`](sign-in)                   | a password and then a code in one fill, and the refusal on a look-alike site |
| [`register`](register)                 | a test user with a generated password that nobody sees                       |
| [`password-manager`](password-manager) | values that stay in another manager                                          |
| [`ci`](ci)                             | the file store with a key from a CI secret                                   |
| [`agent-devtools`](agent-devtools)     | an agent that signs in with Chrome DevTools MCP, without the secret          |
| [`agent-playwright`](agent-playwright) | the same with Playwright MCP                                                 |
| [`agent-save`](agent-save)             | an agent that saves the accounts it creates, and no others                   |

All of them need:

- macOS or Linux
- an [acred](../README.md#install) newer than 0.1.1, which has `acred example-site`
- Google Chrome or Chromium
- `openssl`, to make a key

They sign in to `acred example-site`, which serves a small site and its look-alike on your machine,
with a fake account. Each keeps its accounts, key, cache, activity, and browser profile in its own directory,
so your accounts, configuration, and everyday browser are left alone. To remove what one made, quit
its browser, delete the directory, and close the shell you set up in it. On Linux, a Chromium that
has never run for you also creates `~/.local/share/pki` and `~/.config/chromium/Crash Reports`, which
stay.
