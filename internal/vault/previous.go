package vault

import (
	"fmt"
	"slices"
	"time"
)

// maxPrevious is how many of its passwords an account keeps after they are
// replaced.
const maxPrevious = 5

// PreviousPassword is a password that an account had, kept so that a person can
// get back in where a site did not take the new one. It is part of the item's
// secret, is never filled, and never prints its value.
type PreviousPassword struct {
	Password string    `json:"password"`
	Replaced time.Time `json:"replaced_at"`
	Origins  []string  `json:"origins"` // the sites the account had then
}

// Format redacts the password under every verb.
func (p PreviousPassword) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte("vault.PreviousPassword{[redacted]}"))
}

// PreviousAt returns the previous password that was replaced at that time.
func (a Account) PreviousAt(replaced time.Time) (PreviousPassword, bool) {
	i := slices.IndexFunc(a.Previous, func(p PreviousPassword) bool { return p.Replaced.Equal(replaced) })
	if i < 0 {
		return PreviousPassword{}, false
	}
	return a.Previous[i], true
}

// keepPrevious gives a, which is about to be saved over old, the previous
// passwords of old, newest first, with old's own where a changes it. The one
// that a has again is not also a previous one. A password that a command prints
// is not known here, and so is never kept.
func (a *Account) keepPrevious(old Account) {
	kept := slices.DeleteFunc(slices.Clone(old.Previous), func(p PreviousPassword) bool { return p.Password == a.Password })
	if old.Password != "" && old.Password != a.Password {
		// The time names the entry, so it is no other's, although the clock may
		// stand still or be set back.
		replaced := a.SavedAt
		for slices.ContainsFunc(kept, func(p PreviousPassword) bool { return p.Replaced.Equal(replaced) }) {
			replaced = replaced.Add(time.Nanosecond)
		}
		kept = slices.Insert(kept, 0, PreviousPassword{Password: old.Password, Replaced: replaced, Origins: old.Origins})
	}
	a.Previous = kept[:min(len(kept), maxPrevious)]
}
