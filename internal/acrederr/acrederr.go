// Package acrederr defines the stable failure codes that acred reports to callers.
package acrederr

import "errors"

// Stable failure codes. Callers match on these, so never rename one.
const (
	BrowserUnavailable = "browser_unavailable"
	NoMatchingTab      = "no_matching_tab"
	AmbiguousTab       = "ambiguous_tab"
	OriginNotAllowed   = "origin_not_allowed"
	NoField            = "no_field"
	AmbiguousField     = "ambiguous_field"
	NoSubmitControl    = "no_submit_control"
	SubmitBlocked      = "submit_blocked"
	Navigated          = "navigated"
	PageUnresponsive   = "page_unresponsive"
	UnknownAccount     = "unknown_account"
	NoValue            = "no_value"
	NoMatchingAccount  = "no_matching_account"
	AmbiguousAccount   = "ambiguous_account"
	TOTPBusy           = "totp_busy"
	StoreUnavailable   = "store_unavailable"
	StoreDenied        = "store_denied"
	SourceFailed       = "source_failed"
	NotPermitted       = "not_permitted"
	PasskeyRefused     = "passkey_refused"
	OutOfTime          = "out_of_time"
	DuplicateAccount   = "duplicate_account"
)

// Error is a failure with a stable code and the facts needed to recover.
//
// Code, Message, and Details reach callers. Err is for diagnosis inside acred
// and is never serialized. None of them may contain a secret.
type Error struct {
	Code    string
	Message string
	Details map[string]any
	Err     error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

// CodeOf returns the code of the first *Error in err's chain, or "" if there is none.
func CodeOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}

// IsCode reports whether err's chain carries an *Error with the given code.
func IsCode(err error, code string) bool {
	return code != "" && CodeOf(err) == code
}
