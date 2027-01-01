package vault

import (
	"context"
	"fmt"
)

// Passkey is a passkey that acred made. It never prints its private key.
type Passkey struct {
	RPID         string // the relying party it is for
	CredentialID []byte
	Algorithm    int // the COSE algorithm
	// BackupEligible is what the site was told at registration (BE).
	BackupEligible bool
	UserHandle     []byte // the site's ID of the user
	PrivateKey     []byte // PKCS #8, kept in the item's secret
}

func (k Passkey) String() string {
	return "vault.Passkey{RPID: " + k.RPID + ", PrivateKey: [redacted]}"
}

// GoString redacts the private key under %#v.
func (k Passkey) GoString() string { return k.String() }

// Format redacts the private key under every verb, including %x and %d.
func (k Passkey) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(k.String())) }

// PasskeyInfo is what may be known about a passkey without the secret.
type PasskeyInfo struct {
	RPID         string `json:"rp_id"`
	CredentialID []byte `json:"credential_id"`
	Algorithm    int    `json:"algorithm"`
	// A stored passkey without it was registered as not eligible.
	BackupEligible bool `json:"backup_eligible,omitempty"`
}

type passkeySecret struct {
	UserHandle []byte `json:"user_handle"`
	PrivateKey []byte `json:"private_key"`
}

// SetPasskey gives the account that summary describes the passkey, or none if it
// is nil, and keeps the rest of it. It fails if the account was replaced since
// summary was read. It returns the new summary and the passkey that was there.
func (s *Service) SetPasskey(ctx context.Context, summary AccountSummary, passkey *Passkey) (AccountSummary, *Passkey, error) {
	var old *Passkey
	saved, err := s.change(ctx, summary, func(a *Account) { old, a.Passkey = a.Passkey, passkey })
	return saved, old, err
}
