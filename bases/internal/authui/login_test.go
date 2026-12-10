package authui_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"bases/internal/authstore"
)

// TestGetLogin_RendersPage verifies that GET /login?id=<authRequestID> returns
// 200 with HTML content but does NOT set a WebAuthn session cookie (the ceremony
// is now started by GET /login/begin, not by the page render).
func TestGetLogin_RendersPage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/login?id=test-auth-req")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type: got %q, want text/html", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte("navigator.credentials.get")) {
		t.Error("response body missing navigator.credentials.get call")
	}

	if sessionCookieFrom(resp) != nil {
		t.Error("GET /login must not set a WebAuthn session cookie")
	}
}

// TestGetLogin_MissingID_Returns400 verifies that GET /login without the ?id
// query parameter returns 400.
func TestGetLogin_MissingID_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/login")
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetLoginBegin_ReturnsOptionsJSON verifies that GET /login/begin returns
// 200 with the WebAuthn options JSON and sets the session cookie.
func TestGetLoginBegin_ReturnsOptionsJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/login/begin")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type: got %q, want application/json", ct)
	}

	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte("publicKey")) {
		t.Error("response body missing publicKey field")
	}

	if sessionCookieFrom(resp) == nil {
		t.Error("GET /login/begin must set the WebAuthn session cookie")
	}
}

// TestGetLoginBegin_CeremonyError_Returns500 verifies that a BeginLogin
// failure returns 500.
func TestGetLoginBegin_CeremonyError_Returns500(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)
	env.ceremony.beginLoginErr = errCeremonyFailed

	resp := doGet(t, ctx, env.server.URL+"/login/begin")
	resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status: got %d, want 500", resp.StatusCode)
	}
}

// TestPostLogin_ValidAssertion_CompletesLoginAndRedirects runs the full POST
// /login path: the ceremony succeeds, the credential is found in the store,
// CompleteLogin is called, and the response is a 303 redirect to
// /authorize/callback?id=<authRequestID>.
func TestPostLogin_ValidAssertion_CompletesLoginAndRedirects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	// Pre-insert user and credential.
	user := authstore.User{
		ID:        "u-login-1",
		Username:  "alice",
		Email:     "alice@example.com",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := env.users.Insert(ctx, user); err != nil {
		t.Fatalf("inserting user: %v", err)
	}
	credID := []byte("cred-alice-1")
	if err := env.creds.Insert(ctx, authstore.Credential{
		ID:        credID,
		UserID:    user.ID,
		PublicKey: []byte("fake-public-key"),
		AAGUID:    []byte{},
		Transports: []string{},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}); err != nil {
		t.Fatalf("inserting credential: %v", err)
	}

	env.ceremony.finishLoginCredID = credID
	env.ceremony.finishLoginCount = 2

	// GET /login/begin to obtain the session cookie.
	beginResp := doGet(t, ctx, env.server.URL+"/login/begin")
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)
	if sessionCookie == nil {
		t.Fatal("no session cookie from GET /login/begin")
	}

	// POST /login.
	body, _ := json.Marshal(map[string]any{
		"authRequestID": "req-login-1",
		"credential":    map[string]any{"id": "Y3JlZC1hbGljZS0x", "type": "public-key"},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/login", body, sessionCookie)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status: got %d, want 303", resp.StatusCode)
	}

	wantLoc := "/authorize/callback?id=req-login-1"
	if got := resp.Header.Get("Location"); got != wantLoc {
		t.Errorf("Location: got %q, want %q", got, wantLoc)
	}
	if env.completer.lastAuthRequestID != "req-login-1" {
		t.Errorf("CompleteLogin authRequestID: got %q, want %q", env.completer.lastAuthRequestID, "req-login-1")
	}
	if env.completer.lastUserID != user.ID {
		t.Errorf("CompleteLogin userID: got %q, want %q", env.completer.lastUserID, user.ID)
	}
}

// TestPostLogin_InvalidAssertion_Returns401 verifies that a FinishLogin
// failure returns 401.
func TestPostLogin_InvalidAssertion_Returns401(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)
	env.ceremony.finishLoginErr = errCeremonyFailed

	beginResp := doGet(t, ctx, env.server.URL+"/login/begin")
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)

	body, _ := json.Marshal(map[string]any{
		"authRequestID": "req-bad",
		"credential":    map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/login", body, sessionCookie)
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status: got %d, want 401", resp.StatusCode)
	}
}

// TestPostLogin_UnknownCredential_Returns401 verifies that a credential ID
// returned by the ceremony but absent from the store returns 401.
func TestPostLogin_UnknownCredential_Returns401(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)
	env.ceremony.finishLoginCredID = []byte("does-not-exist")

	beginResp := doGet(t, ctx, env.server.URL+"/login/begin")
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)

	body, _ := json.Marshal(map[string]any{
		"authRequestID": "req-unknown",
		"credential":    map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/login", body, sessionCookie)
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status: got %d, want 401", resp.StatusCode)
	}
}

// TestPostLogin_MissingSessionCookie_Returns401 verifies that POST /login
// without the session cookie returns 401.
func TestPostLogin_MissingSessionCookie_Returns401(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	body, _ := json.Marshal(map[string]any{
		"authRequestID": "req-nocookie",
		"credential":    map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/login", body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status: got %d, want 401", resp.StatusCode)
	}
}

// TestGetLogin_ServiceName verifies that the service name from GetServiceName
// appears in the rendered login page.
func TestGetLogin_ServiceName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/login?id=test-auth-req")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte("testservice")) {
		t.Errorf("response body missing service name %q", "testservice")
	}
}

// TestGetLogin_ServiceName_Fallback verifies that when GetServiceName returns
// an error, the login page shows the leftmost label of the domain instead.
func TestGetLogin_ServiceName_Fallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t) // domain is "bases.test"
	env.completer.getServiceNameErr = errCeremonyFailed

	resp := doGet(t, ctx, env.server.URL+"/login?id=test-auth-req")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	// Domain "bases.test" → leftmost label "bases"
	if !bytes.Contains(body, []byte("bases")) {
		t.Errorf("response body missing fallback service name %q", "bases")
	}
}
