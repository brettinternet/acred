package totp

import (
	"encoding/base32"
	"fmt"
	"strings"
	"testing"
	"time"
)

func b32(s string) string { return base32.StdEncoding.EncodeToString([]byte(s)) }

func TestRFC6238Vectors(t *testing.T) {
	t.Parallel()

	seeds := map[string]string{
		"SHA1":   "12345678901234567890",
		"SHA256": "12345678901234567890123456789012",
		"SHA512": "1234567890123456789012345678901234567890123456789012345678901234",
	}
	vectors := []struct {
		unix int64
		want map[string]string
	}{
		{59, map[string]string{"SHA1": "94287082", "SHA256": "46119246", "SHA512": "90693936"}},
		{1111111109, map[string]string{"SHA1": "07081804", "SHA256": "68084774", "SHA512": "25091201"}},
		{1111111111, map[string]string{"SHA1": "14050471", "SHA256": "67062674", "SHA512": "99943326"}},
		{1234567890, map[string]string{"SHA1": "89005924", "SHA256": "91819424", "SHA512": "93441116"}},
		{2000000000, map[string]string{"SHA1": "69279037", "SHA256": "90698825", "SHA512": "38618901"}},
		{20000000000, map[string]string{"SHA1": "65353130", "SHA256": "77737706", "SHA512": "47863826"}},
	}
	for alg, seed := range seeds {
		c, err := Parse("otpauth://totp/Example:a?secret=" + b32(seed) + "&algorithm=" + alg + "&digits=8&period=30")
		if err != nil {
			t.Fatalf("%s: %v", alg, err)
		}
		if c.Algorithm().String() != alg {
			t.Fatalf("%s: algorithm = %s", alg, c.Algorithm())
		}
		for _, v := range vectors {
			if got := c.Code(time.Unix(v.unix, 0)); got != v.want[alg] {
				t.Errorf("%s at %d: got %s, want %s", alg, v.unix, got, v.want[alg])
			}
		}
	}

	// 6 digits and a 60-second period: RFC 4226 HOTP vectors for counters 0 and 1.
	c, err := Parse("otpauth://totp/a?secret=" + b32(seeds["SHA1"]) + "&period=60")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Code(time.Unix(59, 0)); got != "755224" {
		t.Errorf("step 0 = %s, want 755224", got)
	}
	if s := c.Step(time.Unix(119, 0)); s != 1 {
		t.Errorf("Step(119) = %d, want 1", s)
	}
	if got := c.CodeAt(1); got != "287082" {
		t.Errorf("step 1 = %s, want 287082", got)
	}
}

const secret = "JBSWY3DPEHPK3PXP"

func TestParse(t *testing.T) {
	t.Parallel()

	ref, err := Parse(secret)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Algorithm() != SHA1 || ref.Digits() != 6 || ref.Period() != 30*time.Second {
		t.Fatalf("bare defaults = %v", ref)
	}
	at := time.Unix(1700000000, 0)
	want := ref.Code(at)

	valid := []struct {
		in     string
		alg    Algorithm
		digits int
		period time.Duration
	}{
		{"jbsw y3dp-ehpk 3pxp", SHA1, 6, 30 * time.Second},
		{"  JBSWY3DPEHPK3PXP\n", SHA1, 6, 30 * time.Second},
		{"GEZDGNBV", SHA1, 6, 30 * time.Second}, // padding already omitted
		{"GEZDGNA=", SHA1, 6, 30 * time.Second},
		{"GEZDGNA", SHA1, 6, 30 * time.Second},
		{"otpauth://totp/Example:alice@example.com?secret=" + secret + "&issuer=Example", SHA1, 6, 30 * time.Second},
		{"OTPAUTH://TOTP/x?secret=jbswy3dpehpk3pxp&algorithm=sha256&digits=7&period=60", SHA256, 7, 60 * time.Second},
		{"otpauth://totp/x?secret=" + secret + "&algorithm=SHA512&digits=8", SHA512, 8, 30 * time.Second},
	}
	for _, tc := range valid {
		c, err := Parse(tc.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.in, err)
			continue
		}
		if c.Algorithm() != tc.alg || c.Digits() != tc.digits || c.Period() != tc.period {
			t.Errorf("Parse(%q) = %v", tc.in, c)
		}
		if len(c.Code(at)) != tc.digits {
			t.Errorf("Parse(%q): code length %d", tc.in, len(c.Code(at)))
		}
	}
	for _, in := range []string{"jbsw y3dp-ehpk 3pxp", "otpauth://totp/x?secret=JBSWY3DPEHPK3PXP"} {
		if c, _ := Parse(in); c.Code(at) != want {
			t.Errorf("Parse(%q) decoded a different secret", in)
		}
	}

	invalid := []string{
		"",
		"   ",
		"JBSWY3DPEHPK3PX1",  // 1 is not base32
		"JBSWY3DPEHPK3PXPJ", // impossible length
		"JBSWY3DP!HPK3PXP",  // punctuation
		"otpauth://hotp/x?secret=" + secret + "&counter=1",
		"otpauth://totp/x?secret=" + secret + "&encoder=steam",
		"otpauth://totp/x",
		"otpauth://totp/x?secret=",
		"otpauth://totp/x?secret=" + secret + "&secret=" + secret,
		"otpauth://totp/x?secret=" + secret[:15] + "1",
		"otpauth://totp/x?secret=" + secret + "&algorithm=MD5",
		"otpauth://totp/x?secret=" + secret + "&digits=5",
		"otpauth://totp/x?secret=" + secret + "&digits=9",
		"otpauth://totp/x?secret=" + secret + "&digits=six",
		"otpauth://totp/x?secret=" + secret + "&period=0",
		"otpauth://totp/x?secret=" + secret + "&period=-30",
		"otpauth://totp/x?secret=" + secret + "&period=1.5",
		"otpauth://other/x?secret=" + secret,
		"otpauth://totp/x?secret=" + secret + "&%zz",
		"otpauth://%zz/x?secret=" + secret,
	}
	for _, in := range invalid {
		_, err := Parse(in)
		if err == nil {
			t.Errorf("Parse(%q) succeeded", in)
			continue
		}
		msg := strings.ToUpper(err.Error())
		if strings.Contains(msg, "JBSWY3DP") || strings.Contains(msg, "HPK3PX") {
			t.Errorf("Parse(%q) error leaks the secret: %v", in, err)
		}
	}
}

func TestConfigRedactsSecret(t *testing.T) {
	t.Parallel()

	c, err := Parse(secret)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base32.StdEncoding.DecodeString(secret)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		for _, out := range []string{fmt.Sprintf(verb, c), fmt.Sprintf(verb, &c), fmt.Sprintf(verb, []Config{c})} {
			if strings.Contains(out, string(raw)) || strings.Contains(strings.ToLower(out), fmt.Sprintf("%x", raw)) ||
				strings.Contains(out, fmt.Sprint(raw)) || strings.Contains(out, secret) {
				t.Errorf("%s leaks the secret: %s", verb, out)
			}
			if !strings.Contains(out, "redacted") {
				t.Errorf("%s output not redacted form: %s", verb, out)
			}
		}
	}
}
