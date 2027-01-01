// Package totp parses TOTP configurations, generates RFC 6238 codes, and
// queues concurrent sign-ins to one account so each gets its own period.
package totp

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Algorithm is the HMAC hash a TOTP configuration uses.
type Algorithm int

// Supported algorithms.
const (
	SHA1 Algorithm = iota
	SHA256
	SHA512
)

func (a Algorithm) String() string {
	switch a {
	case SHA256:
		return "SHA256"
	case SHA512:
		return "SHA512"
	default:
		return "SHA1"
	}
}

// MarshalText encodes a as its name, such as SHA1.
func (a Algorithm) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

// UnmarshalText accepts the names MarshalText produces.
func (a *Algorithm) UnmarshalText(b []byte) error {
	switch string(b) {
	case "SHA1":
		*a = SHA1
	case "SHA256":
		*a = SHA256
	case "SHA512":
		*a = SHA512
	default:
		return errors.New("the TOTP algorithm must be SHA1, SHA256, or SHA512")
	}
	return nil
}

func (a Algorithm) hash() func() hash.Hash {
	switch a {
	case SHA256:
		return sha256.New
	case SHA512:
		return sha512.New
	default:
		return sha1.New
	}
}

// Defaults for a bare secret and for parameters an otpauth URI omits.
const (
	DefaultDigits = 6
	DefaultPeriod = 30 * time.Second
)

// Config is a TOTP configuration from Parse. It never prints its secret.
type Config struct {
	secret    []byte
	algorithm Algorithm
	digits    int
	period    time.Duration
}

// Algorithm returns the HMAC hash.
func (c Config) Algorithm() Algorithm { return c.algorithm }

// Digits returns the code length.
func (c Config) Digits() int { return c.digits }

// Period returns the length of one time step.
func (c Config) Period() time.Duration { return c.period }

// Secret returns a copy of the decoded seed, for the secret store only.
// Never print, log, or return it to a caller.
func (c Config) Secret() []byte { return bytes.Clone(c.secret) }

// New rebuilds a Config from the parts a store kept. Errors never contain the secret.
func New(secret []byte, algorithm Algorithm, digits int, period time.Duration) (Config, error) {
	switch {
	case len(secret) == 0:
		return Config{}, errors.New("the TOTP secret is empty")
	case algorithm < SHA1 || algorithm > SHA512:
		return Config{}, errors.New("the TOTP algorithm must be SHA1, SHA256, or SHA512")
	case digits < 6 || digits > 8:
		return Config{}, errors.New("a TOTP code has 6, 7, or 8 digits")
	case period < time.Second || period%time.Second != 0 || period/time.Second > math.MaxInt32:
		return Config{}, errors.New("the TOTP period must be a positive number of seconds")
	}
	return Config{secret: bytes.Clone(secret), algorithm: algorithm, digits: digits, period: period}, nil
}

func (c Config) String() string {
	return fmt.Sprintf("totp.Config{algorithm: %s, digits: %d, period: %s, secret: [redacted]}", c.algorithm, c.digits, c.period)
}

// GoString redacts the secret under %#v.
func (c Config) GoString() string { return c.String() }

// Format redacts the secret under every verb, including %x and %+v.
func (c Config) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(c.String())) }

var errSecret = errors.New("the TOTP secret is not valid base32")

// Parse accepts an otpauth://totp/ URI or a bare base32 secret.
// Errors never contain the input.
func Parse(raw string) (Config, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= len("otpauth:") && strings.EqualFold(raw[:len("otpauth:")], "otpauth:") {
		return parseURI(raw)
	}
	secret, err := decodeSecret(raw)
	if err != nil {
		return Config{}, err
	}
	return Config{secret: secret, algorithm: SHA1, digits: DefaultDigits, period: DefaultPeriod}, nil
}

func parseURI(raw string) (Config, error) {
	// url.Error repeats the input, so never wrap it.
	u, err := url.Parse(raw)
	if err != nil {
		return Config{}, errors.New("the otpauth URI is malformed")
	}
	switch strings.ToLower(u.Host) {
	case "totp":
	case "hotp":
		return Config{}, errors.New("an otpauth://hotp URI is not supported; use otpauth://totp")
	default:
		return Config{}, errors.New("the otpauth URI must be otpauth://totp/")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Config{}, errors.New("the otpauth URI has a malformed query")
	}
	param := func(name string) (string, error) {
		var vals []string
		for k, v := range q {
			if strings.EqualFold(k, name) {
				vals = append(vals, v...)
			}
		}
		if len(vals) > 1 {
			return "", fmt.Errorf("the otpauth URI repeats %s", name)
		}
		if len(vals) == 0 {
			return "", nil
		}
		return vals[0], nil
	}

	c := Config{algorithm: SHA1, digits: DefaultDigits, period: DefaultPeriod}

	// Codes of another alphabet, such as Steam's, would come out wrong.
	encoder, err := param("encoder")
	if err != nil {
		return Config{}, err
	}
	if encoder != "" {
		return Config{}, errors.New("an otpauth URI with an encoder, such as Steam's, is not supported")
	}

	s, err := param("secret")
	if err != nil {
		return Config{}, err
	}
	if s == "" {
		return Config{}, errors.New("the otpauth URI has no secret")
	}
	if c.secret, err = decodeSecret(s); err != nil {
		return Config{}, err
	}

	alg, err := param("algorithm")
	if err != nil {
		return Config{}, err
	}
	switch strings.ToUpper(alg) {
	case "", "SHA1":
	case "SHA256":
		c.algorithm = SHA256
	case "SHA512":
		c.algorithm = SHA512
	default:
		return Config{}, errors.New("the TOTP algorithm must be SHA1, SHA256, or SHA512")
	}

	d, err := param("digits")
	if err != nil {
		return Config{}, err
	}
	if d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 6 || n > 8 {
			return Config{}, errors.New("a TOTP code has 6, 7, or 8 digits")
		}
		c.digits = n
	}

	p, err := param("period")
	if err != nil {
		return Config{}, err
	}
	if p != "" {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil || n == 0 {
			return Config{}, errors.New("the TOTP period must be a positive number of seconds")
		}
		c.period = time.Duration(n) * time.Second
	}
	return c, nil
}

// decodeSecret decodes base32 case-insensitively, ignoring whitespace,
// hyphens, and padding.
func decodeSecret(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		if r == '-' || r == '=' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
	if s == "" {
		return nil, errors.New("the TOTP secret is empty")
	}
	// The decoder drops a trailing partial byte instead of rejecting a length
	// no encoder produces.
	switch len(s) % 8 {
	case 1, 3, 6:
		return nil, errSecret
	}
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, errSecret
	}
	return b, nil
}

// Text is the configuration as another manager takes it, for an export only: the
// base32 secret where the rest is the default, and else an otpauth URI under
// label. Never print or log it.
func (c Config) Text(label string) string {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(c.secret)
	if c.algorithm == SHA1 && c.digits == DefaultDigits && c.period == DefaultPeriod {
		return secret
	}
	query := url.Values{
		"secret": {secret}, "algorithm": {c.algorithm.String()},
		"digits": {strconv.Itoa(c.digits)}, "period": {strconv.Itoa(int(c.period / time.Second))},
	}
	return (&url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + label, RawQuery: query.Encode()}).String()
}

// Step returns the time step containing t: floor(unix time / period).
func (c Config) Step(t time.Time) int64 { return stepAt(t, c.period) }

// Code returns the code for the time step containing t.
func (c Config) Code(t time.Time) string { return c.CodeAt(c.Step(t)) }

// CodeAt returns the zero-padded code for a time step (RFC 4226 HOTP with the
// step as counter).
func (c Config) CodeAt(step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(c.algorithm.hash(), c.secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range c.digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", c.digits, bin%mod)
}

// stepAt works in whole seconds so that times past 2262 do not overflow.
// Periods are whole seconds.
func stepAt(t time.Time, period time.Duration) int64 {
	sec, p := t.Unix(), int64(period/time.Second)
	s := sec / p
	if sec%p < 0 {
		s--
	}
	return s
}
