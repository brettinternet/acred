package backup

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// wordList is the EFF's large wordlist, https://www.eff.org/dice, by the
// Electronic Frontier Foundation, under CC BY 3.0 US
// (https://creativecommons.org/licenses/by/3.0/us/), unchanged. Each line is a
// dice roll and a word.
//
//go:embed eff_large_wordlist.txt
var wordList string

const (
	// MinPassphrase is the least number of characters of a passphrase that the
	// person chooses.
	MinPassphrase   = 12
	passphraseWords = 6
)

// LongEnough reports whether a chosen passphrase has MinPassphrase characters,
// counted as the key takes them.
func LongEnough(passphrase string) bool {
	return utf8.RuneCountInString(norm.NFC.String(passphrase)) >= MinPassphrase
}

// NewPassphrase is six words drawn at random, about 77 bits.
func NewPassphrase() (string, error) {
	lines := strings.Split(strings.TrimSuffix(wordList, "\n"), "\n")
	words := make([]string, passphraseWords)
	for i := range words {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(lines)))) // uniform
		if err != nil {
			return "", fmt.Errorf("make a passphrase: %w", err)
		}
		_, words[i], _ = strings.Cut(lines[n.Int64()], "\t")
	}
	return strings.Join(words, " "), nil
}
