package e2e

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// The page adds a passkey, and signs in with one, as a site does. Its query is
// passed to the server, which puts it in the options: alg, rp, uv, and timeout,
// and for a sign-in allow, which is "none" for an empty list and "other" for a
// list without the passkey.
const passkeyPage = `<h1>Passkeys</h1><button id="add">Add a passkey</button>
<button id="signin">Sign in with a passkey</button><p id="status"></p><script>
const status = document.getElementById("status");
let earlier;
document.getElementById("add").addEventListener("click", async () => {
  status.textContent = "Asking";
  // As sites do, the earlier call is aborted just before the next.
  const controller = new AbortController();
  let superseded;
  try {
    const options = await (await fetch("/passkey/options" + location.search)).json();
    superseded = earlier;
    superseded?.abort();
    earlier = controller;
    const credential = await navigator.credentials.create({
      signal: controller.signal,
      publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options),
    });
    const { response } = credential;
    if (!(credential instanceof PublicKeyCredential && response instanceof AuthenticatorAttestationResponse)) {
      throw new Error("not a credential");
    }
    const res = await fetch("/passkey/register", {
      method: "POST",
      body: JSON.stringify({
        ...credential.toJSON(),
        extensions: credential.getClientExtensionResults(),
        algorithm: response.getPublicKeyAlgorithm(),
        transports: response.getTransports(),
        authenticatorData: btoa(String.fromCharCode(...new Uint8Array(response.getAuthenticatorData()))),
        key: btoa(String.fromCharCode(...new Uint8Array(response.getPublicKey()))),
      }),
    });
    status.textContent = res.ok ? "Passkey added" : await res.text();
  } catch (error) {
    // A superseded press says nothing.
    if (!controller.signal.aborted) status.textContent = "Failed: " + error.name;
  }
});
document.getElementById("signin").addEventListener("click", async () => {
  status.textContent = "Asking";
  try {
    const options = await (await fetch("/passkey/request" + location.search)).json();
    const credential = await navigator.credentials.get({
      publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options),
    });
    const { response } = credential;
    if (!(credential instanceof PublicKeyCredential && response instanceof AuthenticatorAssertionResponse)) {
      throw new Error("not a credential");
    }
    // The getters and toJSON() have to say the same.
    const json = credential.toJSON();
    const b64 = (buffer) => btoa(String.fromCharCode(...new Uint8Array(buffer)))
      .replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    for (const name of ["clientDataJSON", "authenticatorData", "signature", "userHandle"]) {
      if (b64(response[name]) !== json.response[name]) throw new Error("they differ in " + name);
    }
    if (b64(credential.rawId) !== credential.id) throw new Error("they differ in id");
    const res = await fetch("/passkey/login", {
      method: "POST",
      body: JSON.stringify({ ...json, extensions: credential.getClientExtensionResults() }),
    });
    status.textContent = res.ok ? "Signed in" : await res.text();
  } catch (error) {
    status.textContent = "Failed: " + error.name;
  }
});
</script>`

// Passkey is a passkey the application accepted.
type Passkey struct {
	ID         []byte
	RPID       string
	Algorithm  int
	Public     crypto.PublicKey
	UserHandle []byte
	Verified   bool // the registration claimed a verified user
}

type passkeyOptions struct {
	rpID       string
	algorithms []int
}

// PasskeySignIn is a sign-in with a passkey that the application accepted.
type PasskeySignIn struct {
	ID       []byte
	Verified bool // it claimed a verified user
}

// PasskeySignIns returns the accepted sign-ins, oldest first.
func (a *App) PasskeySignIns() []PasskeySignIn {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.signIns)
}

// Passkeys returns the accepted passkeys, oldest first.
func (a *App) Passkeys() []Passkey {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.passkeys)
}

var passkeyUser = []byte("user-1")

func (a *App) getPasskeyOptions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	want := passkeyOptions{rpID: host}
	// ML-DSA comes last, though acred prefers it.
	for alg := range strings.SplitSeq(cmpOr(query.Get("alg"), "-7,-257,-48"), ",") {
		n, _ := strconv.Atoi(alg)
		want.algorithms = append(want.algorithms, n)
	}
	rp := map[string]string{"name": "acred test app"}
	if id := query.Get("rp"); id != "" {
		rp["id"], want.rpID = id, id
	}
	params := make([]map[string]any, len(want.algorithms))
	for i, alg := range want.algorithms {
		params[i] = map[string]any{"type": "public-key", "alg": alg}
	}
	challenge := make([]byte, 32)
	_, _ = rand.Read(challenge)
	encode := base64.RawURLEncoding.EncodeToString

	a.mu.Lock()
	if a.challenges == nil {
		a.challenges = map[string]passkeyOptions{}
	}
	a.challenges[encode(challenge)] = want
	excluded := []map[string]string{}
	// ?again=1 is a site that forgot the passkeys it has.
	for _, k := range a.passkeys {
		if query.Get("again") == "" {
			excluded = append(excluded, map[string]string{"type": "public-key", "id": encode(k.ID)})
		}
	}
	a.mu.Unlock()

	options := map[string]any{
		"challenge":              encode(challenge),
		"rp":                     rp,
		"user":                   map[string]string{"id": encode(passkeyUser), "name": a.Username, "displayName": a.Username},
		"pubKeyCredParams":       params,
		"excludeCredentials":     excluded,
		"authenticatorSelection": map[string]string{"residentKey": "required", "userVerification": cmpOr(query.Get("uv"), "preferred")},
		"extensions":             map[string]bool{"credProps": true},
	}
	if ms, err := strconv.Atoi(query.Get("timeout")); err == nil {
		options["timeout"] = ms
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(options)
}

func (a *App) getPasskeyRequest(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	want := passkeyOptions{rpID: cmpOr(query.Get("rp"), host)}
	challenge := make([]byte, 32)
	_, _ = rand.Read(challenge)
	encode := base64.RawURLEncoding.EncodeToString

	allowed := []map[string]string{}
	a.mu.Lock()
	if a.requests == nil {
		a.requests = map[string]passkeyOptions{}
	}
	a.requests[encode(challenge)] = want
	switch query.Get("allow") {
	case "none":
	case "other":
		allowed = append(allowed, map[string]string{"type": "public-key", "id": encode([]byte("another credential"))})
	default:
		for _, k := range a.passkeys {
			allowed = append(allowed, map[string]string{"type": "public-key", "id": encode(k.ID)})
		}
	}
	a.mu.Unlock()

	options := map[string]any{
		"challenge":        encode(challenge),
		"allowCredentials": allowed,
		"userVerification": cmpOr(query.Get("uv"), "preferred"),
	}
	// Left out, it is the page's host.
	if id := query.Get("rp"); id != "" {
		options["rpId"] = id
	}
	if ms, err := strconv.Atoi(query.Get("timeout")); err == nil {
		options["timeout"] = ms
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(options)
}

func (a *App) postPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	signIn, err := a.verifySignIn(r)
	if err != nil {
		write(w, http.StatusUnauthorized, "Refused: "+err.Error())
		return
	}
	a.mu.Lock()
	a.signIns = append(a.signIns, signIn)
	a.mu.Unlock()
	write(w, http.StatusOK, "Signed in")
}

// verifySignIn checks an assertion as WebAuthn has a relying party do.
func (a *App) verifySignIn(r *http.Request) (PasskeySignIn, error) {
	var none PasskeySignIn
	var body struct {
		ID, Type string
		Response struct{ ClientDataJSON, AuthenticatorData, Signature, UserHandle string }
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return none, err
	}
	decode := base64.RawURLEncoding.DecodeString
	id, idErr := decode(body.ID)
	clientJSON, clientErr := decode(body.Response.ClientDataJSON)
	data, dataErr := decode(body.Response.AuthenticatorData)
	signature, signatureErr := decode(body.Response.Signature)
	user, userErr := decode(body.Response.UserHandle)
	if err := errors.Join(idErr, clientErr, dataErr, signatureErr, userErr); err != nil {
		return none, err
	}
	var client struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if err := json.Unmarshal(clientJSON, &client); err != nil {
		return none, err
	}
	a.mu.Lock()
	want, issued := a.requests[client.Challenge]
	delete(a.requests, client.Challenge)
	i := slices.IndexFunc(a.passkeys, func(k Passkey) bool { return bytes.Equal(k.ID, id) && k.RPID == want.rpID })
	var key Passkey
	if i >= 0 {
		key = a.passkeys[i]
	}
	a.mu.Unlock()
	if body.Type != "public-key" || !issued || client.Type != "webauthn.get" ||
		client.Origin != "http://"+r.Host || client.CrossOrigin {
		return none, errors.New("wrong client data")
	}
	if i < 0 || !bytes.Equal(user, key.UserHandle) {
		return none, errors.New("unknown passkey or user")
	}
	// Present, verified or not, eligible for backup as registered and not said
	// to be backed up, and no counter.
	hash := sha256.Sum256([]byte(want.rpID))
	const present, verified, eligible = 0x01, 0x04, 0x08
	if len(data) != 37 || !bytes.Equal(data[:32], hash[:]) || data[32]&^verified != present|eligible ||
		binary.BigEndian.Uint32(data[33:]) != 0 {
		return none, errors.New("wrong authenticator data")
	}
	clientHash := sha256.Sum256(clientJSON)
	message := append(slices.Clone(data), clientHash[:]...)
	digest := sha256.Sum256(message)
	var valid bool
	switch public := key.Public.(type) {
	case *mldsa.PublicKey:
		valid = mldsa.Verify(public, message, signature, nil) == nil
	case ed25519.PublicKey:
		valid = ed25519.Verify(public, message, signature)
	case *ecdsa.PublicKey:
		valid = ecdsa.VerifyASN1(public, digest[:], signature)
	case *rsa.PublicKey:
		valid = rsa.VerifyPKCS1v15(public, crypto.SHA256, digest[:], signature) == nil
	}
	if !valid {
		return none, errors.New("wrong signature")
	}
	return PasskeySignIn{ID: id, Verified: data[32]&verified != 0}, nil
}

func cmpOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func (a *App) postPasskey(w http.ResponseWriter, r *http.Request) {
	passkey, err := a.verifyPasskey(r)
	if err != nil {
		write(w, http.StatusBadRequest, "Refused: "+err.Error())
		return
	}
	a.mu.Lock()
	a.passkeys = append(a.passkeys, passkey)
	a.mu.Unlock()
	write(w, http.StatusOK, "Passkey added")
}

// verifyPasskey checks a registration as WebAuthn has a relying party do, for
// one with no attestation.
func (a *App) verifyPasskey(r *http.Request) (Passkey, error) {
	var none Passkey
	var body struct {
		ID, Type, AuthenticatorData, Key string
		Algorithm                        int
		Transports                       []string
		Extensions                       struct {
			CredProps struct{ RK bool }
		}
		Response struct{ ClientDataJSON, AttestationObject string }
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return none, err
	}
	if body.Type != "public-key" || !body.Extensions.CredProps.RK || len(body.Transports) == 0 {
		return none, errors.New("not the credential that was asked for")
	}
	decode := base64.RawURLEncoding.DecodeString
	id, idErr := decode(body.ID)
	clientJSON, clientErr := decode(body.Response.ClientDataJSON)
	object, objectErr := decode(body.Response.AttestationObject)
	given, givenErr := base64.StdEncoding.DecodeString(body.AuthenticatorData)
	spki, spkiErr := base64.StdEncoding.DecodeString(body.Key)
	if err := errors.Join(idErr, clientErr, objectErr, givenErr, spkiErr); err != nil {
		return none, err
	}
	var client struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if err := json.Unmarshal(clientJSON, &client); err != nil {
		return none, err
	}
	a.mu.Lock()
	want, issued := a.challenges[client.Challenge]
	delete(a.challenges, client.Challenge)
	a.mu.Unlock()
	if !issued || client.Type != "webauthn.create" || client.Origin != "http://"+r.Host || client.CrossOrigin {
		return none, errors.New("wrong client data")
	}

	decoded, rest, err := cborDecode(object)
	attestation, _ := decoded.(map[any]any)
	data, _ := attestation["authData"].([]byte)
	statement, _ := attestation["attStmt"].(map[any]any)
	if err != nil || len(rest) != 0 || attestation["fmt"] != "none" || len(statement) != 0 || !bytes.Equal(data, given) {
		return none, errors.New("wrong attestation object")
	}
	hash := sha256.Sum256([]byte(want.rpID))
	const present, verified, eligible, attested = 0x01, 0x04, 0x08, 0x40
	if len(data) < 55 || !bytes.Equal(data[:32], hash[:]) || data[32]&^verified != present|eligible|attested {
		return none, errors.New("wrong authenticator data")
	}
	n := int(binary.BigEndian.Uint16(data[53:55]))
	if len(data) < 55+n || !bytes.Equal(data[55:55+n], id) {
		return none, errors.New("wrong credential ID")
	}
	decoded, rest, err = cborDecode(data[55+n:])
	cose, _ := decoded.(map[any]any)
	if err != nil || len(rest) != 0 {
		return none, errors.New("wrong public key")
	}
	public, err := coseKey(cose)
	if err != nil {
		return none, err
	}
	algorithm, _ := cose[int64(3)].(int64)
	stated, err := x509.ParsePKIXPublicKey(spki)
	equal, ok := public.(interface{ Equal(crypto.PublicKey) bool })
	if err != nil || !ok || !equal.Equal(stated) || int(algorithm) != body.Algorithm ||
		!slices.Contains(want.algorithms, body.Algorithm) {
		return none, errors.New("the public keys or algorithms differ")
	}
	return Passkey{
		ID: id, RPID: want.rpID, Algorithm: body.Algorithm, Public: public, UserHandle: passkeyUser,
		Verified: data[32]&verified != 0,
	}, nil
}

// coseKey reads a COSE_Key of one of the algorithms a site offers.
func coseKey(key map[any]any) (crypto.PublicKey, error) {
	bytesAt := func(label int64) []byte { b, _ := key[label].([]byte); return b }
	switch kind, alg := key[int64(1)], key[int64(3)]; {
	case kind == int64(7) && alg == int64(-48):
		return mldsa.NewPublicKey(mldsa.MLDSA44(), bytesAt(-1))
	case kind == int64(7) && alg == int64(-49):
		return mldsa.NewPublicKey(mldsa.MLDSA65(), bytesAt(-1))
	case kind == int64(7) && alg == int64(-50):
		return mldsa.NewPublicKey(mldsa.MLDSA87(), bytesAt(-1))
	case kind == int64(1) && alg == int64(-8) && key[int64(-1)] == int64(6) && len(bytesAt(-2)) == ed25519.PublicKeySize:
		return ed25519.PublicKey(bytesAt(-2)), nil
	case kind == int64(2) && alg == int64(-7) && key[int64(-1)] == int64(1):
		point := append(append([]byte{4}, bytesAt(-2)...), bytesAt(-3)...)
		return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	case kind == int64(3) && alg == int64(-257):
		e := new(big.Int).SetBytes(bytesAt(-2))
		return &rsa.PublicKey{N: new(big.Int).SetBytes(bytesAt(-1)), E: int(e.Int64())}, nil
	}
	return nil, errors.New("unknown COSE key")
}

// cborDecode reads one item of the CBOR that a registration holds: integers,
// byte and text strings, and maps of them.
func cborDecode(b []byte) (any, []byte, error) {
	short := errors.New("short CBOR")
	if len(b) == 0 {
		return nil, nil, short
	}
	major, n := b[0]>>5, uint64(b[0]&0x1f)
	b = b[1:]
	if n >= 24 {
		size := 1 << (n - 24)
		if n > 26 || len(b) < size {
			return nil, nil, short
		}
		n = 0
		for _, c := range b[:size] {
			n = n<<8 | uint64(c)
		}
		b = b[size:]
	}
	switch major {
	case 0:
		return int64(n), b, nil
	case 1:
		return -1 - int64(n), b, nil
	case 2, 3:
		if uint64(len(b)) < n {
			return nil, nil, short
		}
		if major == 2 {
			return b[:n], b[n:], nil
		}
		return string(b[:n]), b[n:], nil
	case 5:
		m := map[any]any{}
		for range n {
			key, rest, err := cborDecode(b)
			if err != nil {
				return nil, nil, err
			}
			switch key.(type) {
			case int64, string:
			default:
				return nil, nil, short
			}
			value, rest, err := cborDecode(rest)
			if err != nil {
				return nil, nil, err
			}
			m[key], b = value, rest
		}
		return m, b, nil
	}
	return nil, nil, fmt.Errorf("CBOR major type %d", major)
}
