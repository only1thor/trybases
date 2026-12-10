package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
)

// SessionCookieName is the name of the HTTP cookie that holds the session ID.
const SessionCookieName = "bases_session"

// StateCookieName is the name of the HTTP cookie that holds the OIDC state token.
const StateCookieName = "bases_oauth_state"

// ErrSessionIDGen is returned when crypto/rand fails during ID generation.
var ErrSessionIDGen = errors.New("auth: session ID generation failed")

// NewSessionID returns a cryptographically random 64-character lowercase hex string
// suitable for use as a session ID.
func NewSessionID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", ErrSessionIDGen
	}
	return hex.EncodeToString(b), nil
}

// NewStateToken returns a cryptographically random 32-character lowercase hex string
// suitable for use as an OIDC state parameter.
func NewStateToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", ErrSessionIDGen
	}
	return hex.EncodeToString(b), nil
}

// NewCSRFToken generates a 32-byte random hex string for CSRF protection.
func NewCSRFToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", ErrSessionIDGen
	}
	return hex.EncodeToString(b), nil
}
