package passkey

import (
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"errors"
)

// Assertion is what answers a site's request to sign in. It holds no secret.
type Assertion struct {
	AuthenticatorData []byte
	Signature         []byte
}

// Sign makes the assertion for the relying party with the PKCS #8 private key of
// a registration. As at Register, the site is told that a user was present, and
// verified if it requires that. No error quotes the key.
func Sign(rpID string, algorithm int, privateKey, clientData []byte, verified bool) (Assertion, error) {
	key, err := x509.ParsePKCS8PrivateKey(privateKey)
	signer, ok := key.(crypto.Signer)
	if err != nil || !ok || names[algorithm] == "" {
		return Assertion{}, errors.New("the stored passkey cannot be used; add it again")
	}
	flags := byte(userPresent)
	if verified {
		flags |= userVerified
	}
	rpHash := sha256.Sum256([]byte(rpID))
	data := append(rpHash[:], flags, 0, 0, 0, 0) // the counter

	clientHash := sha256.Sum256(clientData)
	message := append(data[:len(data):len(data)], clientHash[:]...)
	// ML-DSA and EdDSA sign the message itself, the others its SHA-256.
	options := crypto.Hash(0)
	if algorithm == ES256 || algorithm == RS256 {
		digest := sha256.Sum256(message)
		message, options = digest[:], crypto.SHA256
	}
	signature, err := signer.Sign(rand.Reader, message, options)
	if err != nil {
		return Assertion{}, errors.New("the stored passkey could not sign")
	}
	return Assertion{AuthenticatorData: data, Signature: signature}, nil
}
