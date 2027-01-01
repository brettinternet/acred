// Package vault keeps accounts in the secret store, one item per account, and the
// tokens that their commands get.
//
// An item has two JSON documents written together: metadata, which acred may
// read before a fill passes its checks, and the secret, which a listing never
// reads.
package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/totp"
)

// Where an account was created. MCP may replace one that was not saved over MCP
// only with --allow-overwrite.
const (
	CreatedViaCLI = "cli"
	CreatedViaMCP = "mcp"
	// CreatedViaExtension is one saved in the form of the browser extension, or
	// imported in its settings.
	CreatedViaExtension = "extension"
)

// The names of the values an account can fill, in the order they are filled.
const (
	FieldUsername = "username"
	FieldPassword = "password" // gitleaks:allow (a field name)
	FieldTOTP     = "totp"
	// FieldPasskey is the passkey acred made for the account. Only
	// Service.SetPasskey adds one.
	FieldPasskey = "passkey"
)

// FieldNames lists the names of the values an account can fill.
func FieldNames() []string { return []string{FieldUsername, FieldPassword, FieldTOTP} }

// The settings of an account for agents: whether an agent's fill of it goes
// ahead, takes the person's approval, or is refused.
const (
	AgentsAllow   = "allow"
	AgentsConfirm = "confirm"
	AgentsDeny    = "deny"
)

// ValidAgents reports whether value is a setting for agents.
func ValidAgents(value string) bool {
	return value == AgentsAllow || value == AgentsConfirm || value == AgentsDeny
}

// LetsAgentsDoMore reports whether changing the setting from one value to
// another lets agents do more.
func LetsAgentsDoMore(from, to string) bool {
	rank := map[string]int{AgentsAllow: 0, AgentsConfirm: 1, AgentsDeny: 2}
	return rank[to] < rank[from]
}

// Account is a whole account, with at least one value. It never prints its password, TOTP seed, commands,
// secret fields, or passkey.
//
// Each of the username, password, and TOTP may instead be a shell command that
// prints it at fill time (see RunCommand). A field has a value or a command.
type Account struct {
	Alias    string
	Origins  []string
	Username string
	Password string
	TOTP     *totp.Config // nil when the account has no TOTP seed
	Passkey  *Passkey     // nil when the account has none
	// Previous are the passwords the account had, newest first. Only a save over
	// the account adds one: what is given on a save is not read.
	Previous []PreviousPassword
	// Agents is the setting for agents. Empty on a save keeps that of the
	// account replaced, and is allow for a new one.
	Agents string
	// Match holds the choice for a site, by its origin. A site with none on a
	// save keeps that of the account replaced, and is MatchWebsite for a new one.
	Match map[string]string
	// Page is the page to open to sign in, as PageURL returns it, or "". On a save
	// without one, that of the account replaced stays. It is not a secret.
	Page string

	// Named fields, by name: see ValidFieldName.
	Values       map[string]string // not secret; kept in the metadata
	SecretValues map[string]string

	// Commands are accepted only on accounts created at the terminal.
	UsernameCommand string
	PasswordCommand string
	TOTPCommand     string // prints a current code of DefaultDigits and DefaultPeriod
	// Tokens names the tokens the commands get, by environment variable.
	Tokens map[string]string

	CreatedVia string
	SavedAt    time.Time // set by Service.Save; ignored on input
}

func (a Account) String() string {
	return fmt.Sprintf("vault.Account{Alias: %q, Origins: %q, Username: %q, Password: [redacted], TOTP: %v, CreatedVia: %q, SavedAt: %s}",
		a.Alias, a.Origins, a.Username, a.TOTP, a.CreatedVia, a.SavedAt.Format(time.RFC3339Nano))
}

// HasCommand reports whether a command prints any of the account's values.
func (a Account) HasCommand() bool {
	return a.UsernameCommand != "" || a.PasswordCommand != "" || a.TOTPCommand != ""
}

// fields returns the names of the values the account has.
func (a Account) fields() []string {
	var fields []string
	if a.Username != "" || a.UsernameCommand != "" {
		fields = append(fields, FieldUsername)
	}
	if a.Password != "" || a.PasswordCommand != "" {
		fields = append(fields, FieldPassword)
	}
	if a.TOTP != nil || a.TOTPCommand != "" {
		fields = append(fields, FieldTOTP)
	}
	if a.Passkey != nil {
		fields = append(fields, FieldPasskey)
	}
	return append(fields, namedFields(a.Values, slices.Collect(maps.Keys(a.SecretValues)))...)
}

// GoString redacts the password under %#v.
func (a Account) GoString() string { return a.String() }

// Format redacts the password under every verb, including %x and %+v.
func (a Account) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(a.String())) }

// AccountSummary is what may be known about an account without its secret.
// It never holds a password or TOTP seed. The username is for people: no client
// gives it to an agent.
type AccountSummary struct {
	Alias   string
	Origins []string
	// Username is empty without one, with a command that prints it, and for an
	// account saved when the secret still held it.
	Username            string
	UsernameFromCommand bool
	Fields              []string // names of the values it has, named fields included; see CheckFillable
	// Values are the named fields that are not secret. SecretFields are the
	// names of the others.
	Values       map[string]string
	SecretFields []string
	TOTPDigits   int           // 0 without TOTP
	TOTPPeriod   time.Duration // 0 without TOTP
	Passkey      *PasskeyInfo  // nil without a passkey
	CreatedVia   string
	SavedAt      time.Time
	Agents       string // AgentsAllow, AgentsConfirm, or AgentsDeny
	// Match holds the choices that are not MatchWebsite, by origin.
	Match map[string]string
	Page  string // as saved: see OpenURL

	rules []origin.Rule
}

// Matches reports whether any of the account's origins allows the serialized page origin.
func (s AccountSummary) Matches(serializedOrigin string) bool {
	for _, r := range s.rules {
		if r.Matches(serializedOrigin) {
			return true
		}
	}
	return false
}

// CheckFillable refuses an account saved before metadata named its fields,
// which the page is checked against before the secret is read.
func (s AccountSummary) CheckFillable() error {
	if len(s.Fields) == 0 {
		return errors.New("this account was saved by an earlier version of acred; add it again")
	}
	return nil
}

// metadata is the document kept in the item's attributes.
type metadata struct {
	Origins []string `json:"origins"`
	Fields  []string `json:"fields,omitempty"` // username, password, and totp
	// The username is kept here alone, so that a listing can show it. The command
	// that prints one is in the secret.
	Username            string `json:"username,omitempty"`
	UsernameFromCommand bool   `json:"username_from_command,omitempty"`
	// Fields are located before the secret is read, so the names of the secret
	// ones are here too.
	Values       map[string]string `json:"values,omitempty"`
	SecretFields []string          `json:"secret_fields,omitempty"`
	TOTP         *totpMetadata     `json:"totp,omitempty"`
	Passkey      *PasskeyInfo      `json:"passkey,omitempty"`
	CreatedVia   string            `json:"created_via"`
	SavedAt      string            `json:"saved_at"`
	// Agents is absent for allow.
	Agents string `json:"agents,omitempty"`
	// Match holds the choice of each site that is not MatchWebsite, by origin.
	Match map[string]string `json:"match,omitempty"`
	Page  string            `json:"page,omitempty"`
}

type totpMetadata struct {
	Digits        int   `json:"digits"`
	PeriodSeconds int64 `json:"period_seconds"`
}

// secret is the document kept in the item's secret.
type secret struct {
	// Username is never written: it is read from an account saved when the
	// secret held it.
	Username        string      `json:"username,omitempty"`
	Password        string      `json:"password"`
	TOTP            *totpSecret `json:"totp,omitempty"`
	UsernameCommand string      `json:"username_command,omitempty"`
	PasswordCommand string      `json:"password_command,omitempty"`
	TOTPCommand     string      `json:"totp_command,omitempty"`

	Tokens map[string]string `json:"tokens,omitempty"`

	Passkey *passkeySecret `json:"passkey,omitempty"`

	SecretValues map[string]string `json:"secret_values,omitempty"`

	Previous []PreviousPassword `json:"previous,omitempty"`
}

type totpSecret struct {
	Seed      []byte         `json:"seed"`
	Algorithm totp.Algorithm `json:"algorithm"`
}

// maxUsername keeps the metadata small enough for an item's attributes.
const maxUsername = 512 // bytes

// CheckUsername checks a username being saved. Its error never quotes it.
func CheckUsername(username string) error {
	if len(username) > maxUsername || !utf8.ValidString(username) || strings.ContainsFunc(username, unicode.IsControl) {
		return fmt.Errorf("a username is at most %d bytes of UTF-8, with no control characters", maxUsername)
	}
	return nil
}

// Limits on what is saved, so that acred import reads back what acred export
// writes. Reading is not held to them.
const (
	MaxSites = 100
	MaxSite  = 512 // bytes, above what a host name can be
)

// CheckTOTP checks a TOTP secret being saved, as long as another manager is given
// it under the longest name. Its error never quotes it.
func CheckTOTP(c *totp.Config) error {
	if c != nil && len(c.Text(strings.Repeat("a", maxName))) > MaxSecretLength {
		return fmt.Errorf("a TOTP secret is at most %d characters, in base32 or as an otpauth URI", MaxSecretLength)
	}
	return nil
}

// CheckPassword checks a password being saved. Its error never quotes it. One
// stored with a control character, or longer than this, is still read, filled,
// and backed up.
func CheckPassword(password string) error {
	if len(password) > MaxSecretLength {
		return fmt.Errorf("a password is at most %d bytes", MaxSecretLength)
	}
	if strings.ContainsFunc(password, unicode.IsControl) {
		return errors.New("a password has no control characters, such as a tab or a line break")
	}
	return nil
}

func createdVia(via string) bool {
	return via == CreatedViaCLI || via == CreatedViaMCP || via == CreatedViaExtension
}

// parseOrigins parses, canonicalizes, and deduplicates origins in order.
func parseOrigins(raw []string, allowHTTP bool) ([]string, []origin.Rule, error) {
	if len(raw) == 0 {
		return nil, nil, errors.New("an account needs at least one site")
	}
	var origins []string
	var rules []origin.Rule
	for _, o := range raw {
		r, err := origin.ParseAccountOrigin(o, allowHTTP)
		if err != nil {
			return nil, nil, err
		}
		if s := r.String(); !slices.Contains(origins, s) {
			origins = append(origins, s)
			rules = append(rules, r)
		}
	}
	return origins, rules, nil
}

var errSites = fmt.Errorf("an account has at most %d sites", MaxSites)

// checkValues is what a save requires of the values and commands of an account.
// None of it changes with the date, so a backup and a restore require it too.
func (a Account) checkValues() error {
	for _, f := range []struct{ name, value, command string }{
		{"username", a.Username, a.UsernameCommand},
		{"password", a.Password, a.PasswordCommand},
	} {
		if f.value != "" && f.command != "" {
			return fmt.Errorf("%s has both a value and a command", f.name)
		}
	}
	if err := CheckUsername(a.Username); err != nil {
		return err
	}
	if len(a.fields()) == 0 {
		return errors.New("an account needs a username, password, TOTP secret, or further field, or a command for one")
	}
	if err := CheckFields(a.Values, a.SecretValues); err != nil {
		return err
	}
	if a.TOTP != nil && a.TOTPCommand != "" {
		return errors.New("TOTP has both a secret and a command")
	}
	if a.CreatedVia != CreatedViaCLI && a.HasCommand() {
		return errors.New("commands are registered only at the terminal")
	}
	if len(a.Tokens) > 0 && !a.HasCommand() {
		return errors.New("a token is for a command, and the account has none")
	}
	for variable, name := range a.Tokens {
		if !ValidVariable(variable) || !ReachableTokenName(name) {
			return errors.New("a token is given as a variable and a token name")
		}
	}
	return nil
}

// Validate checks a whole account and returns it with canonical origins.
func (a Account) Validate(allowHTTP bool) (Account, error) {
	if err := ValidateNewAlias(a.Alias); err != nil {
		return Account{}, err
	}
	origins, rules, err := parseOrigins(a.Origins, allowHTTP)
	if err != nil {
		return Account{}, err
	}
	if len(origins) > MaxSites {
		return Account{}, errSites
	}
	for _, r := range rules {
		if len(r.String()) > MaxSite {
			return Account{}, fmt.Errorf("a site is at most %d bytes", MaxSite)
		}
		if err := r.ValidateNew(); err != nil {
			return Account{}, err
		}
	}
	a.Origins = origins
	match, err := canonicalMatch(a.Match, origins)
	if err != nil {
		return Account{}, err
	}
	for _, site := range origins {
		if choice, given := match[site]; given {
			if err := CheckSiteMatch(site, choice); err != nil {
				return Account{}, err
			}
		}
	}
	a.Match = match
	if a.Page != "" {
		if a.Page, err = PageURL(a.Page); err != nil {
			return Account{}, err
		}
	}
	if err := a.checkValues(); err != nil {
		return Account{}, err
	}
	// Not in checkValues, which also says what a backup takes.
	if err := CheckPassword(a.Password); err != nil {
		return Account{}, err
	}
	if a.TOTP != nil {
		// Rebuilding through New rejects a zero or hand-made Config.
		c, err := totp.New(a.TOTP.Secret(), a.TOTP.Algorithm(), a.TOTP.Digits(), a.TOTP.Period())
		if err != nil {
			return Account{}, err
		}
		a.TOTP = &c
		if err := CheckTOTP(a.TOTP); err != nil {
			return Account{}, err
		}
	}
	if a.Agents != "" && !ValidAgents(a.Agents) {
		return Account{}, fmt.Errorf("the setting for agents must be %s, %s, or %s", AgentsAllow, AgentsConfirm, AgentsDeny)
	}
	if !createdVia(a.CreatedVia) {
		return Account{}, fmt.Errorf("created_via must be %q, %q, or %q", CreatedViaCLI, CreatedViaMCP, CreatedViaExtension)
	}
	return a, nil
}

// encode serializes a validated account.
func (a Account) encode() (meta, sec []byte, err error) {
	fields := a.fields()
	m := metadata{
		Origins: a.Origins, Fields: fields[:len(fields)-len(a.Values)-len(a.SecretValues)],
		Username: a.Username, UsernameFromCommand: a.UsernameCommand != "",
		Values: a.Values, SecretFields: slices.Sorted(maps.Keys(a.SecretValues)),
		CreatedVia: a.CreatedVia, SavedAt: a.SavedAt.UTC().Format(time.RFC3339Nano), Page: a.Page,
	}
	if a.Agents != AgentsAllow {
		m.Agents = a.Agents
	}
	for _, o := range a.Origins {
		if choice := a.Match[o]; choice != "" && choice != MatchWebsite {
			if m.Match == nil {
				m.Match = map[string]string{}
			}
			m.Match[o] = choice
		}
	}
	s := secret{
		Password:        a.Password,
		UsernameCommand: a.UsernameCommand, PasswordCommand: a.PasswordCommand, TOTPCommand: a.TOTPCommand,
		Tokens: a.Tokens, SecretValues: a.SecretValues, Previous: a.Previous,
	}
	if a.TOTP != nil {
		m.TOTP = &totpMetadata{Digits: a.TOTP.Digits(), PeriodSeconds: int64(a.TOTP.Period() / time.Second)}
		s.TOTP = &totpSecret{Seed: a.TOTP.Secret(), Algorithm: a.TOTP.Algorithm()}
	}
	if a.TOTPCommand != "" {
		m.TOTP = &totpMetadata{Digits: totp.DefaultDigits, PeriodSeconds: int64(totp.DefaultPeriod / time.Second)}
	}
	if k := a.Passkey; k != nil {
		m.Passkey = &PasskeyInfo{
			RPID: k.RPID, CredentialID: k.CredentialID, Algorithm: k.Algorithm, BackupEligible: k.BackupEligible,
		}
		s.Passkey = &passkeySecret{UserHandle: k.UserHandle, PrivateKey: k.PrivateKey}
	}
	if meta, err = json.Marshal(m); err != nil {
		return nil, nil, fmt.Errorf("encode metadata of %q: %w", a.Alias, err)
	}
	if sec, err = json.Marshal(s); err != nil {
		// json errors on a string or []byte never quote the value, but stay safe.
		return nil, nil, fmt.Errorf("encode secret of %q", a.Alias)
	}
	return meta, sec, nil
}

// decodeStrict unmarshals exactly one JSON value and fails on unknown keys,
// so an item written by a newer acred is refused instead of read in part.
func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

// errPasskeyFieldName is an account with a further field whose name now belongs
// to passkeys.
var errPasskeyFieldName = errors.New("a further field is named passkey or new-passkey, which are now reserved")

// passkeyFieldRemedy adds to err, which is errPasskeyFieldName, what to do about
// the account. reach is as for Export.
func passkeyFieldRemedy(alias, reach string, err error) error {
	if ValidateAlias(alias) != nil {
		return fmt.Errorf("%w; %s", err, NoCommand)
	}
	return fmt.Errorf("%w: remove it with %s, then add it again with acred account add%s and another name for that field",
		err, AccountCommand("acred account rm", alias, reach), reach)
}

// decodeSummary reads an item's metadata. Stored origins were checked against
// --allow-http when saved, so they are read back with http allowed.
// Unsaved is the summary of an account that is yet to be saved, as far as which
// pages it is filled on and with which values goes by it.
func Unsaved(alias string, sites []string, match map[string]string, fields []string) (AccountSummary, error) {
	origins, rules, err := parseOrigins(sites, true)
	if err != nil {
		return AccountSummary{}, err
	}
	return AccountSummary{Alias: alias, Origins: origins, Match: match, Fields: fields, rules: rules}, nil
}

func decodeSummary(alias string, meta []byte) (AccountSummary, error) {
	var m metadata
	if err := decodeStrict(meta, &m); err != nil {
		return AccountSummary{}, fmt.Errorf("metadata of account %q is not readable by this version of acred: %w", alias, err)
	}
	fail := func(err error) (AccountSummary, error) {
		return AccountSummary{}, fmt.Errorf("metadata of account %q: %w", alias, err)
	}
	origins, rules, err := parseOrigins(m.Origins, true)
	if err != nil {
		return fail(err)
	}
	if !createdVia(m.CreatedVia) {
		return fail(fmt.Errorf("unknown created_via %q", m.CreatedVia))
	}
	savedAt, err := time.Parse(time.RFC3339Nano, m.SavedAt)
	if err != nil {
		return fail(errors.New("saved_at is not an RFC 3339 time"))
	}
	for _, f := range m.Fields {
		if !slices.Contains(FieldNames(), f) && f != FieldPasskey {
			return fail(errors.New("unknown field name"))
		}
	}
	named := namedFields(m.Values, m.SecretFields)
	for _, name := range named {
		if strings.EqualFold(name, FieldPasskey) || strings.EqualFold(name, "new-passkey") {
			return fail(errPasskeyFieldName)
		}
	}
	if err := CheckFieldNames(named); err != nil {
		return fail(err)
	}
	if m.Page != "" {
		if page, err := PageURL(m.Page); err != nil || page != m.Page {
			return fail(errors.New("the page to open is not one"))
		}
	}
	s := AccountSummary{
		Page: m.Page, Alias: alias, Origins: origins, Fields: append(m.Fields, named...), Values: m.Values, SecretFields: m.SecretFields,
		Username: m.Username, UsernameFromCommand: m.UsernameFromCommand, Passkey: m.Passkey,
		CreatedVia: m.CreatedVia, SavedAt: savedAt, rules: rules, Agents: m.Agents,
	}
	// An account that says nothing is allow, and a value acred does not know is
	// deny.
	switch {
	case s.Agents == "":
		s.Agents = AgentsAllow
	case !ValidAgents(s.Agents):
		s.Agents = AgentsDeny
	}
	for site, choice := range m.Match {
		if !slices.Contains(origins, site) {
			return fail(errors.New("a choice is for a site that the account does not have"))
		}
		// A choice acred does not know is the narrowest.
		if !ValidMatch(choice) {
			choice = MatchHost
		}
		if choice != MatchWebsite {
			if s.Match == nil {
				s.Match = map[string]string{}
			}
			s.Match[site] = choice
		}
	}
	if k := m.Passkey; k != nil && (k.RPID == "" || len(k.CredentialID) == 0 || k.Algorithm == 0) {
		return fail(errors.New("the passkey is incomplete"))
	}
	if (m.Passkey != nil) != slices.Contains(m.Fields, FieldPasskey) {
		return fail(errors.New("the passkey and the field names disagree"))
	}
	if m.TOTP != nil {
		if m.TOTP.Digits < 6 || m.TOTP.Digits > 8 || m.TOTP.PeriodSeconds < 1 || m.TOTP.PeriodSeconds > 1<<31-1 {
			return fail(errors.New("TOTP digits or period out of range"))
		}
		s.TOTPDigits, s.TOTPPeriod = m.TOTP.Digits, time.Duration(m.TOTP.PeriodSeconds)*time.Second
	}
	return s, nil
}

// decodeAccount reads a whole item. Errors never contain the secret.
func decodeAccount(alias string, meta, sec []byte) (Account, AccountSummary, error) {
	sum, err := decodeSummary(alias, meta)
	if err != nil {
		return Account{}, AccountSummary{}, err
	}
	if err := sum.CheckFillable(); err != nil {
		return Account{}, AccountSummary{}, err
	}
	var s secret
	if err := decodeStrict(sec, &s); err != nil {
		// A syntax error can quote a byte of the secret, so report only unknown keys.
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			return Account{}, AccountSummary{}, fmt.Errorf("this account's secret is not readable by this version of acred: %w", err)
		}
		return Account{}, AccountSummary{}, errors.New("this account's secret is malformed")
	}
	// The username is in one place: the metadata, or the secret of an account
	// saved before that.
	disagree := func() (Account, AccountSummary, error) {
		return Account{}, AccountSummary{}, errors.New("this account's metadata and secret disagree")
	}
	if sum.Username != "" {
		if s.Username != "" || s.UsernameCommand != "" {
			return disagree()
		}
		s.Username = sum.Username
	}
	if sum.UsernameFromCommand && s.UsernameCommand == "" {
		return disagree()
	}
	a := Account{
		Alias:           alias,
		Origins:         sum.Origins,
		Username:        s.Username,
		Password:        s.Password,
		UsernameCommand: s.UsernameCommand,
		PasswordCommand: s.PasswordCommand,
		TOTPCommand:     s.TOTPCommand,
		Tokens:          s.Tokens,
		Values:          sum.Values,
		SecretValues:    s.SecretValues,
		Previous:        s.Previous,
		CreatedVia:      sum.CreatedVia,
		SavedAt:         sum.SavedAt,
		Agents:          sum.Agents,
		Match:           sum.Match,
		Page:            sum.Page,
	}
	if s.TOTP != nil {
		if sum.TOTPDigits == 0 {
			return disagree()
		}
		c, err := totp.New(s.TOTP.Seed, s.TOTP.Algorithm, sum.TOTPDigits, sum.TOTPPeriod)
		if err != nil {
			return Account{}, AccountSummary{}, err
		}
		a.TOTP = &c
	}
	if (s.Passkey != nil) != (sum.Passkey != nil) {
		return disagree()
	}
	if k := s.Passkey; k != nil {
		a.Passkey = &Passkey{
			RPID: sum.Passkey.RPID, CredentialID: sum.Passkey.CredentialID, Algorithm: sum.Passkey.Algorithm,
			BackupEligible: sum.Passkey.BackupEligible, UserHandle: k.UserHandle, PrivateKey: k.PrivateKey,
		}
	}
	if !slices.Equal(a.fields(), sum.Fields) {
		return disagree()
	}
	return a, sum, nil
}
