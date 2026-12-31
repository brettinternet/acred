package vault

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

const generatedLength = 24

// A generated password has at least one character of each class.
var passwordClasses = []string{
	"abcdefghijklmnopqrstuvwxyz",
	"ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	"0123456789",
	"-_.!@#%*",
}

// GeneratePassword returns a random password of 24 characters.
func GeneratePassword() (string, error) {
	alphabet := strings.Join(passwordClasses, "")
	size := big.NewInt(int64(len(alphabet)))
	password := make([]byte, generatedLength)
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
