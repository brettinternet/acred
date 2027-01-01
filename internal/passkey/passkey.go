// Package passkey is a WebAuthn passkey outside a browser: it makes the key and
// signs with it, and builds what a registration and a sign-in send to the site.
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
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
)

// The COSE algorithms acred can make a key for. ML-DSA (RFC 9964) is post-quantum;
// the others are classical, and breakable by a large quantum computer.
const (
	MLDSA44 = -48
	MLDSA65 = -49
	MLDSA87 = -50
	EdDSA   = -8
	ES256   = -7
	RS256   = -257
)

var names = map[int]string{
	MLDSA44: "ML-DSA-44", MLDSA65: "ML-DSA-65", MLDSA87: "ML-DSA-87",
	EdDSA: "EdDSA", ES256: "ES256", RS256: "RS256",
}

// Name is the algorithm's name.
func Name(algorithm int) string { return names[algorithm] }

// Classical reports whether the algorithm is not post-quantum.
func Classical(algorithm int) bool {
	return algorithm == EdDSA || algorithm == ES256 || algorithm == RS256
}

// Choose picks from the algorithms a site offers, in its order of preference:
// its first ML-DSA if it offers any, else its first that acred knows. An empty
// list means ES256 and RS256, as it does to a browser.
func Choose(offered []int) (int, bool) {
	if len(offered) == 0 {
		return ES256, true
	}
	for _, classical := range []bool{false, true} {
		i := slices.IndexFunc(offered, func(a int) bool { return names[a] != "" && Classical(a) == classical })
		if i >= 0 {
			return offered[i], true
		}
	}
	return 0, false
}

// Registration is a new passkey and what answers the site's request for it.
type Registration struct {
	CredentialID []byte
	PrivateKey   []byte // PKCS #8; it goes to the store and nowhere else

	// BackupEligible is what the site was told of backup (BE), which every
	// sign-in has to say again.
	BackupEligible bool
	// These go to the page, and hold no secret.
	PublicKey         []byte // SubjectPublicKeyInfo
	AuthenticatorData []byte
	AttestationObject []byte // with no attestation
}

func (r Registration) String() string { return "passkey.Registration{PrivateKey: [redacted]}" }

// GoString redacts the private key under %#v.
func (r Registration) GoString() string { return r.String() }

// Format redacts the private key under every verb, including %x and %+v.
func (r Registration) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(r.String())) }

// The flags of authenticator data.
const (
	userPresent    = 0x01
	userVerified   = 0x04
	backupEligible = 0x08 // BE
	attestedData   = 0x40
)

// Register makes a key for the relying party. The site is told that a user was
// present, and verified if it requires that, on the consent given beforehand.
// The signature counter is 0, which means there is none. The passkey is eligible
// for backup, since a backup of acred's can copy its key. It does not say that
// it is backed up (BS), which acred cannot know.
func Register(rpID string, algorithm int, verified bool) (Registration, error) {
	private, public, cose, err := generate(algorithm)
	if err != nil {
		return Registration{}, err
	}
	r := Registration{CredentialID: make([]byte, 32), BackupEligible: true}
	_, _ = rand.Read(r.CredentialID) // never fails
	if r.PrivateKey, err = x509.MarshalPKCS8PrivateKey(private); err != nil {
		return Registration{}, errors.New("encode the private key")
	}
	if r.PublicKey, err = x509.MarshalPKIXPublicKey(public); err != nil {
		return Registration{}, err
	}
	flags := byte(userPresent | backupEligible | attestedData)
	if verified {
		flags |= userVerified
	}
	hash := sha256.Sum256([]byte(rpID))
	data := append(hash[:], flags, 0, 0, 0, 0) // the counter
	data = append(data, make([]byte, 16)...)   // no authenticator model
	data = binary.BigEndian.AppendUint16(data, uint16(len(r.CredentialID)))
	data = append(data, r.CredentialID...)
	r.AuthenticatorData = append(data, cose...)

	// {"fmt": "none", "attStmt": {}, "authData": …}
	object := cborHead(nil, cborMap, 3)
	object = cborText(cborText(object, "fmt"), "none")
	object = cborHead(cborText(object, "attStmt"), cborMap, 0)
	r.AttestationObject = cborBytes(cborText(object, "authData"), r.AuthenticatorData)
	return r, nil
}

// The key types of a COSE_Key.
const (
	keyOKP = 1
	keyEC2 = 2
	keyRSA = 3
	keyAKP = 7 // ML-DSA
)

// generate returns a new key and its public part as a COSE_Key, whose labels
// are in CTAP2's canonical order.
func generate(algorithm int) (crypto.PrivateKey, crypto.PublicKey, []byte, error) {
	head := func(entries, kind int) []byte {
		b := cborHead(nil, cborMap, uint64(entries))
		b = cborInt(cborInt(b, 1), kind)
		return cborInt(cborInt(b, 3), algorithm)
	}
	switch algorithm {
	case MLDSA44, MLDSA65, MLDSA87:
		parameters := map[int]mldsa.Parameters{MLDSA44: mldsa.MLDSA44(), MLDSA65: mldsa.MLDSA65(), MLDSA87: mldsa.MLDSA87()}
		private, err := mldsa.GenerateKey(parameters[algorithm])
		if err != nil {
			return nil, nil, nil, err
		}
		public := private.PublicKey()
		return private, public, cborBytes(cborInt(head(3, keyAKP), -1), public.Bytes()), nil
	case EdDSA:
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			return nil, nil, nil, err
		}
		const curve25519 = 6
		cose := cborInt(cborInt(head(4, keyOKP), -1), curve25519)
		return private, public, cborBytes(cborInt(cose, -2), public), nil
	case ES256:
		private, err := ecdsa.GenerateKey(elliptic.P256(), nil)
		if err != nil {
			return nil, nil, nil, err
		}
		point, err := private.PublicKey.Bytes() // 4, x, y
		if err != nil {
			return nil, nil, nil, err
		}
		const p256 = 1
		cose := cborInt(cborInt(head(5, keyEC2), -1), p256)
		cose = cborBytes(cborInt(cose, -2), point[1:33])
		return private, &private.PublicKey, cborBytes(cborInt(cose, -3), point[33:]), nil
	case RS256:
		private, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, nil, nil, err
		}
		cose := cborBytes(cborInt(head(4, keyRSA), -1), private.N.Bytes())
		return private, &private.PublicKey, cborBytes(cborInt(cose, -2), big.NewInt(int64(private.E)).Bytes()), nil
	}
	return nil, nil, nil, errors.New("unknown passkey algorithm")
}

// The types of client data.
const (
	Create = "webauthn.create" // a registration
	Get    = "webauthn.get"    // a sign-in
)

// ClientData is the clientDataJSON of a request of one of those types. origin is
// the one acred checked, never one the page reports, and challenge is in
// base64url.
func ClientData(kind, challenge, origin string) []byte {
	// The members and their order are WebAuthn's serialization.
	data, _ := json.Marshal(struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}{kind, challenge, origin, false})
	return data
}
