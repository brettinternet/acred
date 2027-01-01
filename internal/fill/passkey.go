package fill

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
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
// vault.FieldPasskey, also alone, signs in with it.
const FieldNewPasskey = "new-passkey"

// passkeyTTL is how long the browser's create() or get() is replaced for a page
// that does not call it, or does not get an answer.
const passkeyTTL = 5 * time.Minute

// passkeyClaim is how long the page keeps a request for the call that took it
// to sign, should that call die. A call signs only in the first half, so that
// its answer is in the page before another can take the request.
const passkeyClaim = 30 * time.Second

// ErrNotReplaced is what Options.Replace returns when the person says no.
var ErrNotReplaced = errors.New("the passkey was not replaced")

// What a passkey fill did.
const (
	PasskeyWaiting  = "waiting" // nothing was filled; the page has not asked yet
	PasskeyAdded    = "added"
	PasskeyReplaced = "replaced"
	PasskeySigned   = "signed" // the page's request to sign in was answered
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
	RP           *string  `json:"rp"` // nil if the page named none
	Challenge    string   `json:"challenge"`
	User         string   `json:"user"`
	Algorithms   []int    `json:"algorithms"`
	Excluded     []string `json:"excluded"`
	Verification string   `json:"verification"`
	Attachment   string   `json:"attachment"`
	Allowed      []string `json:"allowed"` // of a sign-in; empty allows any
}

type passkeyReply struct {
	Unsupported bool            `json:"unsupported"`
	Gone        *bool           `json:"gone"`    // of a request; absent from a reply that does not say
	Taken       bool            `json:"taken"`   // another call has the request
	Request     *passkeyRequest `json:"request"` // the one that waits
	Several     bool            `json:"several"` // more than one waits, and none is said
}

// passkeyArgs is the passkey script's second argument. It holds no secret.
type passkeyArgs struct {
	Method string `json:"method"` // "create" or "get", of navigator.credentials

	TTL   int64  `json:"ttl,omitempty"`   // milliseconds
	Claim string `json:"claim,omitempty"` // names the call, as the one a request is taken for
	ID    int    `json:"id,omitempty"`
	Name  string `json:"name,omitempty"` // of a DOMException

	CredentialID      string `json:"credentialId,omitempty"`
	ClientDataJSON    string `json:"clientDataJSON,omitempty"`
	AttestationObject string `json:"attestationObject,omitempty"`
	AuthenticatorData string `json:"authenticatorData,omitempty"`
	PublicKey         string `json:"publicKey,omitempty"`
	Algorithm         int    `json:"algorithm,omitempty"`
	Signature         string `json:"signature,omitempty"`
	UserHandle        string `json:"userHandle,omitempty"`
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
// unless the page stopped waiting before it was answered. A cause that is
// vault.ErrUnsettled is a save of which it is not known whether it takes: the
// page is not given that key, and stopped is true.
func (f *Filler) unconfirmed(
	ctx context.Context, s *session, saved vault.AccountSummary, previous *vault.Passkey, stopped bool, cause error,
	opts Options,
) error {
	// A cancelled call puts it back too.
	ctx = context.WithoutCancel(ctx)
	// What to do when the store does not take that write, or the account is gone.
	const advice = "if acred account list no longer shows %q, add it again with acred account add; " +
		"then run %s at the terminal and press the site's button"
	todo := func(name string) string {
		return fmt.Sprintf(advice, name, vault.AccountCommand("acred fill", name, opts.Reach+" --only new-passkey"))
	}
	unsettled := errors.Is(cause, vault.ErrUnsettled)
	now, found, gone := f.holder(ctx, saved)
	if unsettled && !found {
		// The store does not show the new key, which says nothing of the account.
		// It is there under its name as it was, or under another with the older
		// passkey, and gone only if neither is so.
		named, err := f.Accounts.Current(ctx, saved.Alias)
		switch {
		case err == nil && named != nil && samePasskey(named.Passkey, previous):
			now, found = *named, true
		case previous != nil:
			before := saved
			before.Passkey = &vault.PasskeyInfo{CredentialID: previous.CredentialID}
			now, found, _ = f.holder(ctx, before)
		}
		gone = gone && !found && err == nil && named == nil
	}
	if gone {
		return s.gone(saved.Alias, todo(saved.Alias), previous != nil, stopped, cause)
	}
	if previous == nil && !stopped {
		return passkeyKept(cause, "the passkey was saved in account %q, but the page may not have received it, "+
			"so check on the site that it was added", saved.Alias)
	}
	// A rename or a setting for agents changed since the key was saved must not
	// cost the old one. A new name the client does not reach is not told to it.
	name := saved.Alias
	if found {
		saved = now
		if opts.reaches(now.Alias) {
			name = now.Alias
		}
	}
	_, _, err := f.Accounts.SetPasskey(ctx, saved, previous)
	// A store can fail after it has saved, and then the write has taken.
	if err != nil && !errors.Is(err, vault.ErrSaved) {
		lost, why, out := "is lost", "could not be put back", "could not be"
		if errors.Is(err, vault.ErrUnsettled) {
			lost, why, out = "may be lost", "may not have been put back", "may not have been"
		}
		unconfirmed := "the page did not confirm the new one"
		waited := "the page stopped waiting, and the passkey saved in account %q, which the site does not have, " +
			"%s taken out"
		if unsettled {
			// The save that may yet take would replace the old one.
			lost = "may be lost"
			unconfirmed = "the store did not say whether the new one was saved"
			waited = "the store did not say whether a new passkey was saved in account %q, so the page was not " +
				"given it, and it %s taken out"
		}
		// Its error may name the account as it is now.
		if !opts.reaches(saved.Alias) {
			err = errors.New("it could not be written")
		}
		if previous == nil {
			was := "was saved"
			if unsettled {
				was = "may have been saved"
			}
			s.passkey = "a passkey that the site does not have " + was + " and " + out + " taken out"
			return passkeyKept(err, waited+"; %s", name, out, todo(name))
		}
		s.passkey = "the old passkey " + lost + ", since it " + why + "; sign in to the site by other means, " +
			"add a passkey again, and remove the others there"
		var check string
		if lost == "may be lost" {
			check = "to find out whether it still works, restart the keyring service and run " +
				vault.AccountCommand("acred fill", name, opts.Reach+" --only passkey") + "; if the site refuses it, "
		}
		return passkeyKept(err, "the old passkey of account %q %s: %s, and the old one %s; %ssign in to the site by "+
			"other means; %s; then remove the other passkeys there", name, lost, unconfirmed, why, check, todo(name))
	}
	// What the store could not do comes after what became of the passkey.
	if unsettled {
		kept := "the old passkey of account %q was kept"
		s.passkey = "the old passkey was kept"
		if previous == nil {
			kept = "account %q was saved again without a new passkey"
			s.passkey = "the account was saved again without a new passkey"
		}
		s.passkey += "; the page was not given a new one, since the store did not say that it was saved"
		kept = fmt.Sprintf(kept, name) + "; the store did not say that the new one was saved, so the page was not " +
			"given it; run the command again and press the site's button"
		if err != nil {
			return passkeyKept(err, "%s", kept)
		}
		// What the store said of the first save no longer holds after this one.
		return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: kept, Err: cause}
	}
	if previous == nil {
		const again = "run the command again and press the site's button"
		if err != nil {
			s.passkey = "the page stopped waiting, so the passkey saved was taken out, though the store failed " +
				"after that"
			return passkeyKept(err, "the page stopped waiting, and the passkey saved in account %q was taken out; "+
				again, name)
		}
		s.passkey = "the page stopped waiting, so no passkey was saved"
		return passkeyRefused("the page stopped waiting for the passkey, so none was saved; " + again)
	}
	kept := "the old passkey was kept"
	if err != nil {
		kept += ", though the store failed after saving it"
	}
	s.passkey = kept + "; the site may now list a second passkey, which can be removed there"
	return passkeyKept(cmp.Or(err, cause), "the old passkey of account %q was kept, since the new one was not "+
		"confirmed; the site may now list a second passkey, which can be removed there", name)
}

// gone is the failure of an unconfirmed registration whose key no account holds
// any more, so there is nothing to keep or to take out. Where cause is
// vault.ErrUnsettled, the key may never have been saved, and the page was not
// given it; without an older passkey, a renamed account looks the same as a
// removed one.
func (s *session) gone(alias, todo string, replaced, stopped bool, cause error) error {
	unsettled := errors.Is(cause, vault.ErrUnsettled)
	s.passkey = "the passkey that was saved went with the account"
	switch {
	case unsettled:
		s.passkey = "the account is gone; the page was not given the new passkey, since the store did not say " +
			"that it was saved"
	case stopped:
		s.passkey += ", and the site does not have it"
	default:
		s.passkey += "; check on the site whether it lists it, and remove it there"
	}
	if replaced {
		s.passkey += "; the old passkey is gone too, so sign in to the site by other means and add a passkey again"
	}
	message := fmt.Sprintf("account %q was removed or replaced while a passkey was added; %s; %s",
		alias, s.passkey, todo)
	if unsettled && !replaced {
		s.passkey = "no account has the name any more, renamed or removed; the page was not given the new " +
			"passkey, since the store did not say that it was saved"
		message = fmt.Sprintf("no account has the name %q any more, since it was renamed or removed while a "+
			"passkey was added; the page was not given the new passkey, since the store did not say that it was "+
			"saved; look for the account in acred account list, and add it with acred account add only if it is "+
			"not there; then run the command again and press the site's button", alias)
	}
	// What the store said of the save that may yet take is kept.
	if stopped && !unsettled {
		return passkeyRefused("%s", message)
	}
	return passkeyKept(cause, "%s", message)
}

// samePasskey reports whether a is the passkey k, or both are none.
func samePasskey(a *vault.PasskeyInfo, k *vault.Passkey) bool {
	if a == nil || k == nil {
		return a == nil && k == nil
	}
	return bytes.Equal(a.CredentialID, k.CredentialID)
}

// holder is the account that has the passkey of saved now, under its name or,
// once renamed, another. gone says that no account has it, and is false where
// that cannot be told.
func (f *Filler) holder(
	ctx context.Context, saved vault.AccountSummary,
) (now vault.AccountSummary, found, gone bool) {
	if saved.Passkey == nil {
		return saved, false, false
	}
	has := func(a vault.AccountSummary) bool {
		return a.Passkey != nil && bytes.Equal(a.Passkey.CredentialID, saved.Passkey.CredentialID)
	}
	if now, err := f.Accounts.Lookup(ctx, saved.Alias); err == nil && has(now) {
		return now, true, false
	}
	listing, err := f.Accounts.List(ctx, "")
	if i := slices.IndexFunc(listing.Accounts, has); err == nil && i >= 0 {
		return listing.Accounts[i], true, false
	}
	// One that cannot be read may be the one that has it.
	_, unread := listing.Whole()
	return saved, false, err == nil && unread == nil
}

// changed refuses a registration for the account, which is no longer as this
// call read it, and says what is known of its passkey, whoever changed it.
func changed(was, now vault.AccountSummary) error {
	then := "it has no passkey; run the command again"
	switch {
	case now.Passkey == nil:
	case was.Passkey != nil && bytes.Equal(was.Passkey.CredentialID, now.Passkey.CredentialID):
		then = "it still has the passkey it had; run the command again"
	default:
		then = "its passkey is another one than when this call began; check on the site whether it lists " +
			"one saved just now, and run the command again if not"
	}
	return passkeyRefused("account %q changed while this call was under way, so no passkey was saved by it; %s",
		now.Alias, then)
}

// relyingParty is the relying party ID of a request on a page at pageOrigin.
// The browser takes a request that names none as one of the page's host, and
// refuses an empty name.
func relyingParty(pageOrigin string, request passkeyRequest) (string, error) {
	if request.RP == nil {
		return origin.RelyingPartyID(pageOrigin, "")
	}
	if *request.RP == "" {
		return "", errors.New("the relying party ID is empty")
	}
	return origin.RelyingPartyID(pageOrigin, *request.RP)
}

// held is acred in one document's navigator.credentials.create() or get().
type held struct {
	// request is the one waiting request of the page, or nil if it has not asked.
	request *passkeyRequest
	// run runs one operation of the passkey script in that document.
	run func(op string, args passkeyArgs) (passkeyReply, error)
	// release gives a request that was taken back to the page, also for a call
	// that was cancelled or ran out of time.
	release func(id int)
	// refuse fails the page's call and returns err.
	refuse func(name string, err error) (Result, error)
}

// hold puts acred in place of the method in the page at pageOrigin, which the
// account allows, unless it is there already, and reads what the page has asked.
func (f *Filler) hold(ctx context.Context, s *session, pageOrigin, method string) (held, error) {
	var none held
	// Refuses a page that cannot have a passkey, before acred goes into it.
	if _, err := origin.RelyingPartyID(pageOrigin, ""); err != nil {
		return none, passkeyRefused("%s: %v", pageOrigin, err)
	}
	world, ok := s.realm.(MainWorld)
	if !ok {
		return none, passkeyRefused("this browser connection offers no passkeys")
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
	if reply.Origin != pageOrigin {
		return none, &acrederr.Error{Code: acrederr.Navigated, Message: "the page navigated before acred was in it"}
	}
	var h held
	claim := rand.Text()
	h.release = func(id int) {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
		defer cancel()
		_, _ = main.Call(callCtx, "release", passkeyArgs{Method: method, ID: id, Claim: claim})
	}
	h.run = func(op string, args passkeyArgs) (passkeyReply, error) {
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		var reply passkeyReply
		args.Method, args.Claim = method, claim
		raw, err := main.Call(callCtx, op, args)
		if err != nil {
			return reply, s.fail(ctx, err)
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			return reply, passkeyRefused("the page changed the request beyond reading")
		}
		return reply, nil
	}

	waiting, err := h.run("wait", passkeyArgs{TTL: passkeyTTL.Milliseconds()})
	if err != nil {
		return none, err
	}
	// Fails the page's calls, so that they do not hang and the next is new.
	refuse := func(op string, args passkeyArgs, err error) (Result, error) {
		// Once the time is up or the caller is gone, the page is sent nothing and
		// its request is left waiting.
		if ctx.Err() != nil || acrederr.IsCode(err, acrederr.OutOfTime) {
			return Result{}, err
		}
		_, _ = h.run(op, args)
		return Result{}, err
	}
	switch {
	case waiting.Unsupported:
		return none, passkeyRefused("the page offers no passkeys: it has no navigator.credentials.%s", method)
	case waiting.Several:
		// In one operation, however many they are.
		_, err := refuse("refuseAll", passkeyArgs{Name: "NotAllowedError"},
			passkeyRefused("the page made several passkey requests at once; press the site's button again"))
		return none, err
	case waiting.Request != nil:
		h.request = waiting.Request
		h.refuse = func(name string, err error) (Result, error) {
			return refuse("refuse", passkeyArgs{ID: waiting.Request.ID, Name: name}, err)
		}
	}
	return h, nil
}

// waitingFor is the result of a call that found no request: nothing was filled.
func waitingFor(result Result) Result {
	result.Filled = []string{}
	result.Passkey = &PasskeyResult{Status: PasskeyWaiting}
	return result
}

// answeredWith is the result of a call that answered the page.
func answeredWith(result Result, field, status, rpID string, algorithm int) Result {
	classical := passkey.Classical(algorithm)
	result.Filled = []string{field}
	result.Passkey = &PasskeyResult{Status: status, RPID: rpID, Algorithm: passkey.Name(algorithm), Classical: &classical}
	return result
}

// signIn answers the page's request to sign in with the passkey of the account,
// whose origins allow result.Origin. A first call puts acred in the page and
// reports that it is waiting; one made once the page has asked checks the
// request, signs, and answers. The private key stays in acred.
func (f *Filler) signIn(
	ctx context.Context, s *session, account vault.AccountSummary, result Result, opts Options,
) (_ Result, err error) {
	var none Result
	// A message says "this account"; the details say which.
	defer func() {
		if _, coded := errors.AsType[*acrederr.Error](err); coded {
			err = ofAccount(account.Alias, err)
		}
	}()
	if err := checkValues(account, []string{vault.FieldPasskey}); err != nil {
		return none, err
	}
	own := account.Passkey
	held, err := f.hold(ctx, s, result.Origin, "get")
	if err != nil {
		return none, err
	}
	if held.request == nil {
		return waitingFor(result), nil
	}
	request, run, refuse := *held.request, held.run, held.refuse

	rpID, err := relyingParty(result.Origin, request)
	if err != nil {
		return refuse("SecurityError", passkeyRefused("%s: %v", result.Origin, err))
	}
	if rpID != own.RPID {
		return refuse("NotAllowedError", passkeyRefused("the page asks for a passkey of another website than this account's"))
	}
	if challenge, err := base64.RawURLEncoding.DecodeString(request.Challenge); err != nil ||
		len(challenge) == 0 || len(challenge) > 1024 {
		return refuse("NotSupportedError", passkeyRefused("the page's request has no challenge that can be signed"))
	}
	encode := base64.RawURLEncoding.EncodeToString
	if len(request.Allowed) > 0 && !slices.Contains(request.Allowed, encode(own.CredentialID)) {
		return refuse("NotAllowedError", passkeyRefused("the site does not accept this account's passkey here"))
	}

	var asked bool
	if asked, account, err = consent(ctx, account, result.Origin, "", opts); err != nil {
		return refuse("NotAllowedError", err)
	}
	prep, cancelPrep := beforeWriting(ctx, asked, opts)
	defer cancelPrep()
	late := func() bool { return ctx.Err() == nil && errors.Is(prep.Err(), context.DeadlineExceeded) }
	// The request is taken, so that no other call signs it, and given back by
	// one that ends without sending an answer. The question above may have
	// outlasted the request or the document, so this comes before the key is
	// read and anything is signed. The page counts the claim by the clock, which
	// runs on while the computer sleeps.
	claimed := time.Now().Round(0)
	sent := false
	defer func() {
		if !sent {
			held.release(request.ID)
		}
	}()
	taken, err := run("take", passkeyArgs{ID: request.ID, TTL: passkeyClaim.Milliseconds()})
	if late() {
		return none, OutOfTime(account)
	}
	if err != nil {
		return none, err
	}
	if taken.Taken {
		return none, passkeyRefused("another call is signing this request of the page, so this one signed nothing; "+
			"if that call stopped, run this again in %.0f seconds", passkeyClaim.Seconds())
	}
	if taken.Gone == nil || *taken.Gone {
		return none, passkeyRefused("the page's request for the passkey is over, so this call signed nothing: " +
			"another call answered it, or the page stopped waiting; check whether it signed in before trying again")
	}
	secret, err := f.Accounts.Reveal(prep, account)
	if late() {
		return none, OutOfTime(account)
	}
	if err != nil {
		return none, ofAccount(account.Alias, err)
	}
	if time.Since(claimed) >= passkeyClaim/2 {
		return none, passkeyRefused("reading the passkey took too long, so nothing was signed; run this again")
	}
	clientData := passkey.ClientData(passkey.Get, request.Challenge, result.Origin)
	signed, err := passkey.Sign(rpID, own.Algorithm, secret.Passkey.PrivateKey, clientData,
		request.Verification == "required", own.BackupEligible)
	if err != nil {
		return refuse("NotAllowedError", &acrederr.Error{
			Code: acrederr.PasskeyRefused, Message: err.Error(),
			Details: map[string]any{"advice": "add it again at the terminal with --only new-passkey"},
		})
	}
	// Nothing is sent to the page once the time is up.
	if late() {
		return none, OutOfTime(account)
	}
	sent = true
	s.passkey = "acred answered the page's passkey request, so check whether it signed in"
	answered, err := run("answer", passkeyArgs{
		ID: request.ID, CredentialID: encode(own.CredentialID), UserHandle: encode(secret.Passkey.UserHandle),
		ClientDataJSON: encode(clientData), AuthenticatorData: encode(signed.AuthenticatorData),
		Signature: encode(signed.Signature),
	})
	if err != nil {
		s.said = true
		return none, unconfirmedSignIn(err)
	}
	if answered.Gone == nil || *answered.Gone {
		s.passkey = "the page did not take the passkey; check whether it signed in"
		return none, passkeyRefused("%s", s.passkey)
	}
	return answeredWith(result, vault.FieldPasskey, PasskeySigned, rpID, own.Algorithm), nil
}

// unconfirmedSignIn is the failure, for the reason cause, of a call that signed
// and sent the answer. The page may still take it, as a busy one does after the
// call timed out, so the error does not say what a failed fill says of the page.
func unconfirmedSignIn(cause error) error {
	const message = "acred signed the request and could not confirm that the page took the answer; " +
		"check whether it signed in before trying again"
	if coded, ok := errors.AsType[*acrederr.Error](cause); ok {
		return &acrederr.Error{Code: coded.Code, Message: message, Err: cause}
	}
	return fmt.Errorf("%s: %w", message, cause)
}

// register adds a passkey to the account, whose origins allow result.Origin. A
// first call puts acred in the page and reports that it is waiting; one made
// once the page has asked makes the key, saves it, and answers the page.
func (f *Filler) register(ctx context.Context, s *session, account vault.AccountSummary, result Result, opts Options) (Result, error) {
	var none Result
	if opts.Authorize == nil {
		return none, &acrederr.Error{Code: acrederr.NotPermitted, Message: "this client may not save accounts"}
	}
	// The passkey is added on this page, so the client has to be allowed its site
	// too, which may be another host than those of the account.
	there := account
	if !account.Matches(result.Origin) {
		there.Origins = append(slices.Clone(account.Origins), result.Origin)
	}
	if err := opts.Authorize(there); err != nil {
		return none, err
	}
	held, err := f.hold(ctx, s, result.Origin, "create")
	if err != nil {
		return none, err
	}
	if held.request == nil {
		return waitingFor(result), nil
	}
	request, run, refuse := *held.request, held.run, held.refuse

	rpID, err := relyingParty(result.Origin, request)
	if err != nil {
		return refuse("SecurityError", passkeyRefused("%s: %v", result.Origin, err))
	}
	challenge, challengeErr := base64.RawURLEncoding.DecodeString(request.Challenge)
	user, userErr := base64.RawURLEncoding.DecodeString(request.User)
	if userErr == nil && len(user) > 64 {
		// As the browser refuses it.
		return refuse("TypeError", passkeyRefused("the request's user ID is over 64 bytes"))
	}
	if challengeErr != nil || userErr != nil || len(challenge) == 0 || len(challenge) > 1024 || len(user) == 0 {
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
					"run %s there", account.Alias, old.RPID,
					vault.AccountCommand("acred fill", account.Alias, opts.Reach+" --only new-passkey")),
				Details: map[string]any{"alias": account.Alias, "rp_id": old.RPID},
			}
		}
		if opts.CannotReplace != nil {
			return none, opts.CannotReplace
		}
	}
	asked, account, err := consent(ctx, account, result.Origin, "", opts)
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
	// One registration at a time, from the save until the key is confirmed or
	// taken back, so that none replaces a key still waiting to be.
	unlock, err := f.Accounts.Store.LockRegistration(prep)
	if err == nil {
		defer unlock()
	}
	if late() {
		return none, OutOfTime(account)
	}
	if err != nil {
		return none, ofAccount(account.Alias, err)
	}
	now, err := f.Accounts.Lookup(prep, account.Alias)
	if late() {
		return none, OutOfTime(account)
	}
	if err != nil {
		return none, ofAccount(account.Alias, err)
	}
	if !now.SavedAt.Equal(account.SavedAt) {
		return refuse("NotAllowedError", changed(account, now))
	}
	// The question and the wait above may have outlasted the request.
	gone := passkeyRefused("the page stopped waiting for the passkey, so none was saved; " +
		"run the command again and press the site's button")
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
		RPID: rpID, CredentialID: made.CredentialID, Algorithm: algorithm, BackupEligible: made.BackupEligible,
		UserHandle: user, PrivateKey: made.PrivateKey,
	})
	switch {
	case err == nil, errors.Is(err, vault.ErrSaved):
		// The key is in use, whatever else the store could not do.
	case errors.Is(err, vault.ErrUnsettled):
		// The page is not answered with a key that may not be stored.
		return refuse("NotAllowedError", f.unconfirmed(ctx, s, saved, previous, true, err, opts))
	case late() && !vault.MayBeWritten(err):
		return refuse("NotAllowedError", OutOfTime(account))
	default:
		return none, ofAccount(account.Alias, err)
	}
	s.passkey = "a new passkey was saved, so check on the site that it was added"
	encode := base64.RawURLEncoding.EncodeToString
	answered, err := run("answer", passkeyArgs{
		ID: request.ID, CredentialID: encode(made.CredentialID), Algorithm: algorithm,
		ClientDataJSON:    encode(passkey.ClientData(passkey.Create, request.Challenge, result.Origin)),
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
		return none, f.unconfirmed(ctx, s, saved, previous, stopped, err, opts)
	}
	status := PasskeyAdded
	if old != nil {
		status = PasskeyReplaced
	}
	return answeredWith(result, FieldNewPasskey, status, rpID, algorithm), nil
}
