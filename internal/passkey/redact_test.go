package passkey_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/passkey"
	"github.com/brettinternet/acred/internal/vault"
)

// A passkey that reaches a log or an error message by mistake does not take its
// private key with it.
func TestNoVerbPrintsAPrivateKey(t *testing.T) {
	key := []byte("private-key")
	registration := passkey.Registration{PrivateKey: key}
	kept := vault.Passkey{RPID: "example.com", PrivateKey: key}
	for _, value := range []any{registration, &registration, kept, &kept, []any{registration, kept}} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
			text := fmt.Sprintf(verb, value)
			// The key as text, in hex of either case, and as decimal or hex bytes.
			for _, form := range []string{"private-key", "707269766174", "112 114 105", "0x70, 0x72"} {
				if strings.Contains(strings.ToLower(text), form) {
					t.Errorf("%s of %T prints the private key: %s", verb, value, text)
				}
			}
		}
	}
}
