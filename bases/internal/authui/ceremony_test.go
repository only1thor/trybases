package authui_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/db"
)

func newTestCeremony(t *testing.T) *authui.RealCeremony {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	creds := authstore.NewCredentialStore(database)
	users := authstore.NewUserStore(database)

	ceremony, err := authui.NewRealCeremony("bases.test", "Bases Test", "http://bases.test", creds, users, log.Default())
	if err != nil {
		t.Fatalf("NewRealCeremony: %v", err)
	}
	return ceremony
}

func TestRealCeremony_BeginLogin_ReturnsChallengeJSON(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	optionsJSON, sessionKey, err := ceremony.BeginLogin(context.Background())
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}

	if len(sessionKey) == 0 {
		t.Error("expected non-empty session key")
	}

	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(optionsJSON, &parsed); err != nil {
		t.Fatalf("options JSON invalid: %v", err)
	}
	if _, ok := parsed["publicKey"]; !ok {
		t.Errorf("expected 'publicKey' key in options JSON, got keys: %v", jsonKeys(parsed))
	}
}

func TestRealCeremony_FinishLogin_UnknownSessionKey_ReturnsError(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	_, _, err := ceremony.FinishLogin(context.Background(), "unknown-key", strings.NewReader("{}"))
	if err == nil {
		t.Fatal("expected error for unknown session key, got nil")
	}
}

func TestRealCeremony_BeginRegistration_ReturnsChallengeJSON(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	optionsJSON, sessionKey, err := ceremony.BeginRegistration(context.Background(), "user-001", "alice")
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}

	if len(sessionKey) == 0 {
		t.Error("expected non-empty session key")
	}

	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(optionsJSON, &parsed); err != nil {
		t.Fatalf("options JSON invalid: %v", err)
	}
	if _, ok := parsed["publicKey"]; !ok {
		t.Errorf("expected 'publicKey' key in options JSON, got keys: %v", jsonKeys(parsed))
	}
}

func TestRealCeremony_FinishLogin_ReplayRejected(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	_, sessionKey, err := ceremony.BeginLogin(context.Background())
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}

	// First call consumes the session (will fail due to invalid assertion, but consumes the key).
	body := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
	_, _, firstErr := ceremony.FinishLogin(context.Background(), sessionKey, body)
	// First call may succeed or fail depending on assertion validity.
	// What matters is that the session key is consumed.
	_ = firstErr

	// Second call with the same key must always fail.
	body2 := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
	_, _, secondErr := ceremony.FinishLogin(context.Background(), sessionKey, body2)
	if secondErr == nil {
		t.Fatal("expected error on replay of session key, got nil")
	}
}

func TestRealCeremony_FinishLogin_SessionKeyErrors(t *testing.T) {
	t.Parallel()

	t.Run("unknown key returns ErrSessionNotFound", func(t *testing.T) {
		t.Parallel()
		ceremony := newTestCeremony(t)

		_, _, err := ceremony.FinishLogin(context.Background(), "no-such-key", strings.NewReader("{}"))
		if !errors.Is(err, authui.ErrSessionNotFound) {
			t.Fatalf("expected ErrSessionNotFound, got %v", err)
		}
	})

	t.Run("replayed key returns ErrSessionNotFound", func(t *testing.T) {
		t.Parallel()
		ceremony := newTestCeremony(t)

		_, sessionKey, err := ceremony.BeginLogin(context.Background())
		if err != nil {
			t.Fatalf("BeginLogin: %v", err)
		}

		// Consume the session key (will fail on assertion validation, but that's fine).
		body := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
		_, _, _ = ceremony.FinishLogin(context.Background(), sessionKey, body)

		// Second call with the same (now-consumed) key must return ErrSessionNotFound.
		body2 := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
		_, _, secondErr := ceremony.FinishLogin(context.Background(), sessionKey, body2)
		if !errors.Is(secondErr, authui.ErrSessionNotFound) {
			t.Fatalf("expected ErrSessionNotFound on replay, got %v", secondErr)
		}
	})
}

func TestRealCeremony_BeginRegistration_RequiresResidentKey(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	optionsJSON, _, err := ceremony.BeginRegistration(context.Background(), "user-001", "alice")
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}

	var parsed struct {
		PublicKey struct {
			AuthenticatorSelection struct {
				ResidentKey      string `json:"residentKey"`
				UserVerification string `json:"userVerification"`
			} `json:"authenticatorSelection"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(optionsJSON, &parsed); err != nil {
		t.Fatalf("options JSON invalid: %v", err)
	}

	sel := parsed.PublicKey.AuthenticatorSelection
	if sel.ResidentKey != "required" {
		t.Errorf("expected residentKey=%q, got %q", "required", sel.ResidentKey)
	}
	if sel.UserVerification != "preferred" {
		t.Errorf("expected userVerification=%q, got %q", "preferred", sel.UserVerification)
	}
}

func TestRealCeremony_FinishLogin_LogsSessionNotFound(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	creds := authstore.NewCredentialStore(database)
	users := authstore.NewUserStore(database)

	ceremony, err := authui.NewRealCeremony("bases.test", "Bases Test", "http://bases.test", creds, users, logger)
	if err != nil {
		t.Fatalf("NewRealCeremony: %v", err)
	}

	_, _, _ = ceremony.FinishLogin(context.Background(), "missing-key", strings.NewReader("{}"))

	logged := buf.String()
	if !strings.Contains(logged, "session key not found") {
		t.Errorf("expected log to contain 'session key not found', got: %s", logged)
	}
	if !strings.Contains(logged, "missing-") {
		t.Errorf("expected log to contain truncated session key, got: %s", logged)
	}
}

// jsonKeys returns the keys of a JSON object map for error messages.
func jsonKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
