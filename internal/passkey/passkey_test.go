package passkey

import (
	"crypto"
	"crypto/x509"
	"testing"
)

// A stored key that is not the one the site was given would fail every sign-in,
// long after the registration was accepted.
func TestRegisterKeepsTheKeyOfThePublicKey(t *testing.T) {
	for algorithm, name := range names {
		made, err := Register("example.com", algorithm, false)
		if err != nil {
			t.Fatal(name, err)
		}
		private, err := x509.ParsePKCS8PrivateKey(made.PrivateKey)
		if err != nil {
			t.Fatal(name, err)
		}
		public, err := x509.ParsePKIXPublicKey(made.PublicKey)
		if err != nil {
			t.Fatal(name, err)
		}
		signer, ok := private.(crypto.Signer)
		if !ok || !signer.Public().(interface{ Equal(crypto.PublicKey) bool }).Equal(public) {
			t.Errorf("%s: the private key does not match the public key", name)
		}
	}
}
