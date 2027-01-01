package fill

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/passkey"
	"github.com/brettinternet/acred/internal/vault"
)

// PasskeyScript is the script that runs in the page's own world, a function of
// an operation's name and one argument.
//
//go:embed passkey.js
var PasskeyScript string

// MainWorld is a Realm that can also reach the page's own world.
type MainWorld interface {
	// Main returns a realm that runs PasskeyScript in the page's own world, in
	// the document that is current during the call.
	Main(ctx context.Context) (Realm, error)
}

// FieldNewPasskey registers a passkey for the account, when listed alone.
const FieldNewPasskey = "new-passkey"

// passkeyTTL is how long the browser's create() is replaced for a page that
// does not call it, or does not get an answer.
const passkeyTTL = 5 * time.Minute

// ErrNotReplaced is what Options.Replace returns when the person says no.
var ErrNotReplaced = errors.New("the passkey was not replaced")

// What a passkey fill did.
const (
	PasskeyWaiting  = "waiting" // nothing was filled; the page has not asked yet
	PasskeyAdded    = "added"
	PasskeyReplaced = "replaced"
)

// PasskeyResult is the passkey part of a Result.
type PasskeyResult struct {
	Status    string `json:"status"`
	RPID      string `json:"rp_id,omitempty"`
	Algorithm string `json:"algorithm,omitempty"`
	// Classical says that the algorithm is breakable by a large quantum
	// computer. It is absent while waiting.
	Classical *bool `json:"classical,omitempty"`
}

// passkeyRequest is what the page asked for. All of it is the page's to choose.
type passkeyRequest struct {
	ID           int      `json:"id"`
	RP           string   `json:"rp"`
	Challenge    string   `json:"challenge"`
	User         string   `json:"user"`
	Algorithms   []int    `json:"algorithms"`
	Excluded     []string `json:"excluded"`
	Verification string   `json:"verification"`
	Attachment   string   `json:"attachment"`
}

type passkeyReply struct {
	Unsupported bool             `json:"unsupported"`
	Gone        *bool            `json:"gone"` // of a request; absent from a reply that does not say
	Requests    []passkeyRequest `json:"requests"`
}

// passkeyArgs is the passkey script's second argument. It holds no secret.
type passkeyArgs struct {
	TTL  int64  `json:"ttl,omitempty"` // milliseconds
	ID   int    `json:"id,omitempty"`
	Name string `json:"name,omitempty"` // of a DOMException

	CredentialID      string `json:"credentialId,omitempty"`
	ClientDataJSON    string `json:"clientDataJSON,omitempty"`
	AttestationObject string `json:"attestationObject,omitempty"`
	AuthenticatorData string `json:"authenticatorData,omitempty"`
	PublicKey         string `json:"publicKey,omitempty"`
	Algorithm         int    `json:"algorithm,omitempty"`
}

func passkeyRefused(format string, args ...any) error {
	return &acrederr.Error{Code: acrederr.PasskeyRefused, Message: fmt.Sprintf(format, args...)}
}

// passkeyKept is the failure err of a registration that left its key in the
// store. A caller is told the message of a coded error alone, so what became of
// the key is part of it.
func passkeyKept(err error, format string, args ...any) error {
	message := fmt.Sprintf(format, args...)
	coded, ok := errors.AsType[*acrederr.Error](err)
	if !ok {
		return fmt.Errorf("%s: %w", message, err)
	}
	cause := coded.Error()
	// Not "try again", which could register a second passkey.
	if coded.Code == acrederr.Navigated {
		cause = "the page changed"
	}
	return &acrederr.Error{Code: coded.Code, Message: message + ": " + cause, Details: coded.Details, Err: err}
}

// unconfirmed is the failure of a registration whose key is in the account saved
// but whose answer, for the reason cause, was not confirmed. A passkey that was
// there is put back, whatever the cause: the site keeps it when another is
// registered. Without one the new key is kept, since the site may have it,
// unless the page stopped waiting before it was answered.
func (f *Filler) unconfirmed(
	ctx context.Context, saved vault.AccountSummary, previous *vault.Passkey, stopped bool, cause error,
) error {
	if previous == nil && !stopped {
		return passkeyKept(cause, "the passkey was saved in account %q, but the page may not have received it, "+
			"so check on the site that it was added", saved.Alias)
	}
	// A cancelled call puts it back too.
	ctx = context.WithoutCancel(ctx)
	// A rename or a setting for agents changed since the key was saved must not
	// cost the old one.
	if now, ok := f.holder(ctx, saved); ok {
		saved = now
	}
	if _, _, err := f.Accounts.SetPasskey(ctx, saved, previous); err != nil {
		if previous == nil {
			return passkeyKept(err, "the page stopped waiting, and the passkey saved in account %q, which the site "+
				"does not have, could not be taken out", saved.Alias)
		}
		return passkeyKept(err, "the old passkey of account %q is lost: the page did not confirm the new one, and the old "+
			"one could not be put back; sign in to the site by other means, run the command again to add a passkey, "+
			"and remove the others there", saved.Alias)
	}
	if previous == nil {
		return passkeyRefused("the page stopped waiting for the passkey, so none was saved; " +
			"run the command again and press the site's button")
	}
	return passkeyKept(cause, "the old passkey of account %q was kept, since the new one was not confirmed; "+
		"the site may now list a second passkey, which can be removed there", saved.Alias)
}

// holder is the account that has the passkey of saved now, under its name or,
// once renamed, another.
func (f *Filler) holder(ctx context.Context, saved vault.AccountSummary) (vault.AccountSummary, bool) {
	if saved.Passkey == nil {
		return saved, false
	}
	has := func(a vault.AccountSummary) bool {
		return a.Passkey != nil && bytes.Equal(a.Passkey.CredentialID, saved.Passkey.CredentialID)
	}
	if now, err := f.Accounts.Lookup(ctx, saved.Alias); err == nil && has(now) {
		return now, true
	}
	accounts, err := f.Accounts.List(ctx, "")
	if i := slices.IndexFunc(accounts, has); err == nil && i >= 0 {
		return accounts[i], true
	}
	return saved, false
}

// register adds a passkey to the account, whose origins allow result.Origin. A
// first call puts acred in the page and reports that it is waiting; one made
// once the page has asked makes the key, saves it, and answers the page.
func (f *Filler) register(ctx context.Context, s *session, account vault.AccountSummary, result Result, opts Options) (Result, error) {
	var none Result
	if opts.Authorize == nil {
		return none, &acrederr.Error{Code: acrederr.NotPermitted, Message: "this client may not save accounts"}
	}
	if err := opts.Authorize(account); err != nil {
		return none, err
	}
	// Refuses a page that cannot have a passkey, before acred goes into it.
	if _, err := origin.RelyingPartyID(result.Origin, ""); err != nil {
		return none, passkeyRefused("%s: %v", result.Origin, err)
	}
	world, ok := s.realm.(MainWorld)
	if !ok {
		return none, passkeyRefused("passkeys are not implemented through the extension; use a browser with a debugging port")
	}

	// The page's world is taken hold of between two readings of the origin, so
	// that both are of one document.
	openCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	main, err := world.Main(openCtx)
	if err != nil {
		return none, s.fail(ctx, err)
	}
	reply, err := s.call(ctx, "origin", scriptArgs{})
	if err != nil {
		return none, err
	}
	if reply.Origin != result.Origin {
		return none, &acrederr.Error{Code: acrederr.Navigated, Message: "the page navigated before acred was in it"}
	}
	run := func(op string, args passkeyArgs) (passkeyReply, error) {
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		var reply passkeyReply
		raw, err := main.Call(callCtx, op, args)
		if err != nil {
			return reply, s.fail(ctx, err)
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			return reply, passkeyRefused("the page changed the request beyond reading")
		}
		return reply, nil
	}

	waiting, err := run("wait", passkeyArgs{TTL: passkeyTTL.Milliseconds()})
	if err != nil {
		return none, err
	}
	// Fails the page's calls, so that they do not hang and the next is new.
	refuse := func(name string, err error) (Result, error) {
		// Once the time is up or the caller is gone, the page is sent nothing and
		// its request is left waiting.
		if ctx.Err() != nil || acrederr.IsCode(err, acrederr.OutOfTime) {
			return none, err
		}
		for _, r := range waiting.Requests {
			_, _ = run("refuse", passkeyArgs{ID: r.ID, Name: name})
		}
		return none, err
	}
	switch {
	case waiting.Unsupported:
		return none, passkeyRefused("the page offers no passkeys: it has no navigator.credentials.create")
	case len(waiting.Requests) == 0:
		result.Filled = []string{}
		result.Passkey = &PasskeyResult{Status: PasskeyWaiting}
		return result, nil
	case len(waiting.Requests) > 1:
		return refuse("NotAllowedError",
			passkeyRefused("the page made %d passkey requests at once; press the site's button again", len(waiting.Requests)))
	}
	request := waiting.Requests[0]

	rpID, err := origin.RelyingPartyID(result.Origin, request.RP)
	if err != nil {
		return refuse("SecurityError", passkeyRefused("%s: %v", result.Origin, err))
	}
	challenge, challengeErr := base64.RawURLEncoding.DecodeString(request.Challenge)
	user, userErr := base64.RawURLEncoding.DecodeString(request.User)
	if challengeErr != nil || userErr != nil || len(challenge) == 0 || len(challenge) > 1024 || len(user) == 0 || len(user) > 64 {
		return refuse("NotSupportedError",
			passkeyRefused("the request needs a challenge of at most 1024 bytes and a user ID of 1 to 64"))
	}
	if request.Attachment == "cross-platform" {
		return refuse("NotAllowedError",
			passkeyRefused("the site asks for a security key; use its button for a passkey on this device"))
	}
	algorithm, ok := passkey.Choose(request.Algorithms)
	if !ok {
		return refuse("NotSupportedError", passkeyRefused("the site accepts none of ML-DSA, EdDSA, ES256, and RS256"))
	}
	old := account.Passkey
	if old != nil && slices.Contains(request.Excluded, base64.RawURLEncoding.EncodeToString(old.CredentialID)) {
		return refuse("InvalidStateError", passkeyRefused("the site already has the passkey of account %q", account.Alias))
	}
	// What this client cannot do is refused before the person is asked.
	if old != nil {
		if opts.Replace == nil {
			return none, &acrederr.Error{
				Code: acrederr.NotPermitted,
				Message: fmt.Sprintf("account %q has a passkey for %s, and replacing it is asked about at the terminal: "+
					"run acred fill %s --only new-passkey there", account.Alias, old.RPID, account.Alias),
				Details: map[string]any{"alias": account.Alias, "rp_id": old.RPID},
			}
		}
		if opts.CannotReplace != nil {
			return none, opts.CannotReplace
		}
	}
	asked, err := approve(ctx, account, result.Origin, opts)
	if err != nil {
		return refuse("NotAllowedError", err)
	}
	// Up to the key being saved, which is the first write.
	prep, cancelPrep := beforeWriting(ctx, asked, opts)
	defer cancelPrep()
	late := func() bool { return ctx.Err() == nil && errors.Is(prep.Err(), context.DeadlineExceeded) }
	if old != nil {
		if err := opts.Replace(prep, account); err != nil {
			if late() {
				return refuse("NotAllowedError", OutOfTime(account))
			}
			if errors.Is(err, ErrNotReplaced) {
				return refuse("NotAllowedError", err)
			}
			return none, err
		}
	}

	made, err := passkey.Register(rpID, algorithm, request.Verification == "required")
	if err != nil {
		return none, err
	}
	// The question above may have outlasted the request.
	gone := passkeyRefused("the page stopped waiting for the passkey, so none was saved; " +
		"run the command again and press the site's button")
	if late() {
		return none, OutOfTime(account)
	}
	pending, err := run("pending", passkeyArgs{ID: request.ID})
	if err != nil {
		return none, err
	}
	if pending.Gone != nil && *pending.Gone {
		return none, gone
	}
	if late() {
		return refuse("NotAllowedError", OutOfTime(account))
	}
	saved, previous, err := f.Accounts.SetPasskey(prep, account, &vault.Passkey{
		RPID: rpID, CredentialID: made.CredentialID, Algorithm: algorithm, UserHandle: user, PrivateKey: made.PrivateKey,
	})
	if err != nil {
		if late() {
			return refuse("NotAllowedError", OutOfTime(account))
		}
		return none, ofAccount(account.Alias, err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	answered, err := run("answer", passkeyArgs{
		ID: request.ID, CredentialID: encode(made.CredentialID), Algorithm: algorithm,
		ClientDataJSON:    encode(passkey.ClientData(request.Challenge, result.Origin)),
		AttestationObject: encode(made.AttestationObject), AuthenticatorData: encode(made.AuthenticatorData),
		PublicKey: encode(made.PublicKey),
	})
	stopped := err == nil && answered.Gone != nil && *answered.Gone
	switch {
	case stopped:
		err = passkeyRefused("the page stopped waiting for the passkey")
	case err == nil && answered.Gone == nil:
		err = passkeyRefused("the page's reply does not say that it took the passkey")
	}
	if err != nil {
		return none, f.unconfirmed(ctx, saved, previous, stopped, err)
	}
	status := PasskeyAdded
	if old != nil {
		status = PasskeyReplaced
	}
	classical := passkey.Classical(algorithm)
	result.Filled = []string{FieldNewPasskey}
	result.Passkey = &PasskeyResult{Status: status, RPID: rpID, Algorithm: passkey.Name(algorithm), Classical: &classical}
	return result, nil
}
