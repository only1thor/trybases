package auth_test

import (
	"regexp"
	"testing"

	"bases/internal/auth"
)

var reHex = regexp.MustCompile(`^[0-9a-f]+$`)

// T-002
func TestNewSessionID(t *testing.T) {
	t.Parallel()

	id1, err := auth.NewSessionID()
	if err != nil {
		t.Fatalf("NewSessionID: %v", err)
	}
	id2, err := auth.NewSessionID()
	if err != nil {
		t.Fatalf("NewSessionID second call: %v", err)
	}
	if len(id1) != 64 {
		t.Errorf("expected 64 chars, got %d: %q", len(id1), id1)
	}
	if !reHex.MatchString(id1) {
		t.Errorf("not lowercase hex: %q", id1)
	}
	if id1 == id2 {
		t.Error("two consecutive calls returned identical IDs")
	}
}

// T-002
func TestNewStateToken(t *testing.T) {
	t.Parallel()

	tok, err := auth.NewStateToken()
	if err != nil {
		t.Fatalf("NewStateToken: %v", err)
	}
	if len(tok) != 32 {
		t.Errorf("expected 32 chars, got %d: %q", len(tok), tok)
	}
	if !reHex.MatchString(tok) {
		t.Errorf("not lowercase hex: %q", tok)
	}
}

func TestNewCSRFToken(t *testing.T) {
	t.Parallel()

	token, err := auth.NewCSRFToken()
	if err != nil {
		t.Fatalf("NewCSRFToken() error: %v", err)
	}
	if len(token) != 64 {
		t.Errorf("token length = %d, want 64", len(token))
	}

	// Verify uniqueness (not deterministic).
	token2, err := auth.NewCSRFToken()
	if err != nil {
		t.Fatalf("NewCSRFToken() second call error: %v", err)
	}
	if token == token2 {
		t.Error("two calls returned identical tokens")
	}
}
