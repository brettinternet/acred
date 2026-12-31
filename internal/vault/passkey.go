package vault

import (
	"context"
	"fmt"
	"time"
)

// Passkey is a passkey that acred made. It never prints its private key.
type Passkey struct {
	RPID         string // the relying party it is for
	CredentialID []byte
	Algorithm    int    // the COSE algorithm
	UserHandle   []byte // the site's ID of the user
	PrivateKey   []byte // PKCS #8, kept in the item's secret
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
}

type passkeySecret struct {
	UserHandle []byte `json:"user_handle"`
	PrivateKey []byte `json:"private_key"`
}

// SetPasskey gives the account that summary describes the passkey, or none if it
// is nil, and keeps the rest of it. It fails if the account was replaced since
// summary was read. It returns the new summary and the passkey that was there.
func (s *Service) SetPasskey(ctx context.Context, summary AccountSummary, passkey *Passkey) (AccountSummary, *Passkey, error) {
	var none AccountSummary
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return none, nil, err
	}
	defer unlock()
	account, err := s.Reveal(ctx, summary)
	if err != nil {
		return none, nil, err
	}
	old := account.Passkey
	account.Passkey = passkey
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	account.SavedAt = now().UTC()
	meta, sec, err := account.encode()
	if err != nil {
		return none, nil, err
	}
	if err := s.Store.Put(ctx, account.Alias, meta, sec); err != nil {
		return none, nil, err
	}
	saved, err := decodeSummary(account.Alias, meta)
	return saved, old, err
}
