package passkey

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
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
// verified if it requires that. eligible is what the registration said of backup
// (BE). It fails for a key that is not of the algorithm. No error quotes the key.
func Sign(
	rpID string, algorithm int, privateKey, clientData []byte, verified, eligible bool,
) (Assertion, error) {
	key, err := x509.ParsePKCS8PrivateKey(privateKey)
	signer, ok := key.(crypto.Signer)
	if err != nil || !ok || !of(algorithm, signer) {
		return Assertion{}, errors.New("the stored passkey cannot be used; add it again")
	}
	flags := byte(userPresent)
	if verified {
		flags |= userVerified
	}
	if eligible {
		flags |= backupEligible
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

// of reports whether key is a key of the algorithm.
func of(algorithm int, key crypto.Signer) bool {
	switch k := key.(type) {
	case *mldsa.PrivateKey:
		parameters := map[int]mldsa.Parameters{MLDSA44: mldsa.MLDSA44(), MLDSA65: mldsa.MLDSA65(), MLDSA87: mldsa.MLDSA87()}
		want, known := parameters[algorithm]
		return known && k.PublicKey().Parameters() == want
	case ed25519.PrivateKey:
		return algorithm == EdDSA
	case *ecdsa.PrivateKey:
		return algorithm == ES256 && k.Curve == elliptic.P256()
	case *rsa.PrivateKey:
		return algorithm == RS256
	}
	return false
}
