//go:build !darwin

package confirm

// Platform is nil: acred has no way to ask on this system. A desktop
// notification's actions are not used, since it has not been established on any
// desktop that only the person can answer them.
func Platform() Confirmer { return nil }
