package vault

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// The lengths of a generated password: GeneratedLength, or fewer for a site that
// takes no more, and no fewer than MinGeneratedLength.
const (
	GeneratedLength    = 24
	MinGeneratedLength = 12
)

// A generated password has at least one character of each class.
var passwordClasses = []string{
	"abcdefghijklmnopqrstuvwxyz",
	"ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	"0123456789",
	"-_.!@#%*",
}

// GeneratePassword returns a random password of that many characters, from
// MinGeneratedLength to GeneratedLength.
func GeneratePassword(length int) (string, error) {
	if length < MinGeneratedLength || length > GeneratedLength {
		return "", fmt.Errorf("generate password: a length is %d to %d", MinGeneratedLength, GeneratedLength)
	}
	alphabet := strings.Join(passwordClasses, "")
	size := big.NewInt(int64(len(alphabet)))
	password := make([]byte, length)
	// Drawing again until every class appears keeps each such password as likely
	// as any other.
	for {
		for i := range password {
			n, err := rand.Int(rand.Reader, size) // uniform, without modulo bias
			if err != nil {
				return "", fmt.Errorf("generate password: %w", err)
			}
			password[i] = alphabet[n.Int64()]
		}
		if !slices.ContainsFunc(passwordClasses, func(class string) bool {
			return !strings.ContainsAny(string(password), class)
		}) {
			return string(password), nil
		}
	}
}
