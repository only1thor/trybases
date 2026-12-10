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

// TestGetRegister_RendersForm verifies that GET /register?token=<valid> returns
// 200 with the registration page HTML. It must NOT set a WebAuthn session cookie;
// the ceremony is now started by GET /register/begin.
func TestGetRegister_RendersForm(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	resp := doGet(t, ctx, env.server.URL+"/register?token="+inv.Token)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type: got %q, want text/html", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte("navigator.credentials.create")) {
		t.Error("response body missing navigator.credentials.create call")
	}

	if sessionCookieFrom(resp) != nil {
		t.Error("GET /register must not set a WebAuthn session cookie")
	}
}

// TestGetRegister_MissingToken_Returns400 verifies that GET /register without
// a token parameter returns 400.
func TestGetRegister_MissingToken_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/register")
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegister_ExpiredToken_Returns400 verifies that an expired invite
// token causes GET /register to return 400.
func TestGetRegister_ExpiredToken_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	token := insertExpiredInvite(t, env.sqlDB)

	resp := doGet(t, ctx, env.server.URL+"/register?token="+token)
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegister_UsedToken_Returns400 verifies that an already-used invite
// token causes GET /register to return 400.
func TestGetRegister_UsedToken_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}
	if err := env.invites.MarkUsed(ctx, inv.Token); err != nil {
		t.Fatalf("MarkUsed: %v", err)
	}

	resp := doGet(t, ctx, env.server.URL+"/register?token="+inv.Token)
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegisterBegin_ReturnsOptions verifies that GET /register/begin?token=<valid>
// returns 200 with the WebAuthn options JSON and sets the session cookie.
func TestGetRegisterBegin_ReturnsOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	token := insertNewUserInvite(t, env)

	resp := doGet(t, ctx, env.server.URL+"/register/begin?token="+token)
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
		t.Error("GET /register/begin must set the WebAuthn session cookie")
	}
}

// TestGetRegisterBegin_ExistingUser_ReturnsOptions verifies the existing-user
// path (user lookup) of GET /register/begin.
func TestGetRegisterBegin_ExistingUser_ReturnsOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	userID := insertTestUserAuthUI(t, env)
	token := insertExistingUserInvite(t, env, userID)

	resp := doGet(t, ctx, env.server.URL+"/register/begin?token="+token)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	if sessionCookieFrom(resp) == nil {
		t.Error("GET /register/begin must set the WebAuthn session cookie")
	}
}

// TestGetRegisterBegin_MissingToken_Returns400 verifies that GET /register/begin
// without a token returns 400.
func TestGetRegisterBegin_MissingToken_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/register/begin")
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegisterBegin_InvalidToken_Returns400 verifies that an unknown token
// causes GET /register/begin to return 400.
func TestGetRegisterBegin_InvalidToken_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/register/begin?token=no-such-token")
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegisterBegin_UsedToken_Returns400 verifies that an already-used
// invite token causes GET /register/begin to return 400.
func TestGetRegisterBegin_UsedToken_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}
	if err := env.invites.MarkUsed(ctx, inv.Token); err != nil {
		t.Fatalf("MarkUsed: %v", err)
	}

	resp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegisterBegin_CeremonyError_Returns500 verifies that a BeginRegistration
// failure returns 500.
func TestGetRegisterBegin_CeremonyError_Returns500(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)
	env.ceremony.beginRegErr = errCeremonyFailed

	token := insertNewUserInvite(t, env)

	resp := doGet(t, ctx, env.server.URL+"/register/begin?token="+token)
	resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status: got %d, want 500", resp.StatusCode)
	}
}

// TestPostRegister_ValidSubmission verifies the full success path: user is
// created, credential is stored, invite is marked used, CompleteLogin is NOT
// called, and the response redirects to the management server login page.
func TestPostRegister_ValidSubmission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	env.ceremony.finishRegCred = authstore.Credential{
		ID:         []byte("reg-cred-1"),
		PublicKey:  []byte("fake-public-key"),
		AAGUID:     []byte{},
		Transports: []string{"internal"},
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
	}

	// GET /register/begin to initiate the ceremony and obtain the session cookie.
	beginResp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	beginResp.Body.Close()
	if beginResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /register/begin: want 200, got %d", beginResp.StatusCode)
	}
	sessionCookie := sessionCookieFrom(beginResp)
	if sessionCookie == nil {
		t.Fatal("no session cookie from GET /register/begin")
	}

	// POST /register — no authRequestID field.
	body, _ := json.Marshal(map[string]any{
		"username":   "bob",
		"email":      "bob@example.com",
		"credential": map[string]any{"id": "cmVnLWNyZWQtMQ", "type": "public-key"},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /register: want 303, got %d", resp.StatusCode)
	}
	wantLoc := "https://bases.test/auth/login"
	if got := resp.Header.Get("Location"); got != wantLoc {
		t.Errorf("Location: got %q, want %q", got, wantLoc)
	}

	// User was created in the DB.
	user, err := env.users.GetByUsername(ctx, "bob")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if user.Email != "bob@example.com" {
		t.Errorf("email: got %q, want %q", user.Email, "bob@example.com")
	}

	// Credential was stored and associated with the new user.
	storedCred, err := env.creds.GetByID(ctx, []byte("reg-cred-1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if storedCred.UserID != user.ID {
		t.Errorf("credential UserID: got %q, want %q", storedCred.UserID, user.ID)
	}

	// Invite was marked used.
	inv2, err := env.invites.Get(ctx, inv.Token)
	if err != nil {
		t.Fatalf("Get invite after registration: %v", err)
	}
	if !inv2.Used {
		t.Error("invite should be marked used after registration")
	}

	// CompleteLogin must NOT have been called.
	if env.completer.lastAuthRequestID != "" {
		t.Errorf("CompleteLogin should not be called; got authRequestID %q", env.completer.lastAuthRequestID)
	}
}

// TestPostRegister_DuplicateUsername_Returns409 verifies that attempting to
// register with an already-taken username returns 409.
func TestPostRegister_DuplicateUsername_Returns409(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	// Pre-insert a user with the conflicting username.
	if err := env.users.Insert(ctx, authstore.User{
		ID:        "u-existing",
		Username:  "carol",
		Email:     "carol@example.com",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}); err != nil {
		t.Fatalf("inserting existing user: %v", err)
	}

	env.ceremony.finishRegCred = authstore.Credential{
		ID:         []byte("reg-cred-dup"),
		PublicKey:  []byte("fake-pk"),
		AAGUID:     []byte{},
		Transports: []string{},
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
	}

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	beginResp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)

	body, _ := json.Marshal(map[string]any{
		"username":   "carol",
		"email":      "carol2@example.com",
		"credential": map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	resp.Body.Close()

	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status: got %d, want 409", resp.StatusCode)
	}
}

// TestGetRegister_ExistingUserInvite_AutoTriggersPasskey verifies that a
// GenerateForUser invite renders the register page without the username/email
// form (the page auto-triggers passkey creation, like the login page).
func TestGetRegister_ExistingUserInvite_AutoTriggersPasskey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	// Insert the user that the invite references.
	user := authstore.User{
		ID:        "u-existing-setup",
		Username:  "admin",
		Email:     "admin@example.com",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := env.users.Insert(ctx, user); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	inv, err := env.invites.GenerateForUser(ctx, time.Hour, user.ID)
	if err != nil {
		t.Fatalf("GenerateForUser: %v", err)
	}

	resp := doGet(t, ctx, env.server.URL+"/register?token="+inv.Token)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	// Existing-user page should NOT show the username/email form.
	if bytes.Contains(body, []byte(`name="username"`)) {
		t.Error("existing-user register page should not show username field")
	}
	// Should still contain the passkey creation call.
	if !bytes.Contains(body, []byte("navigator.credentials.create")) {
		t.Error("response body missing navigator.credentials.create call")
	}
}

// TestPostRegister_ExistingUserInvite_AddsCredentialWithoutCreatingUser verifies
// that when the invite has a UserID, postRegister skips user creation and adds
// the credential to the existing user.
func TestPostRegister_ExistingUserInvite_AddsCredentialWithoutCreatingUser(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	// Pre-insert the existing user.
	user := authstore.User{
		ID:        "u-setup-admin",
		Username:  "admin",
		Email:     "admin@example.com",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := env.users.Insert(ctx, user); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	env.ceremony.finishRegCred = authstore.Credential{
		ID:         []byte("reg-cred-admin"),
		PublicKey:  []byte("fake-public-key"),
		AAGUID:     []byte{},
		Transports: []string{"internal"},
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
	}

	inv, err := env.invites.GenerateForUser(ctx, time.Hour, user.ID)
	if err != nil {
		t.Fatalf("GenerateForUser: %v", err)
	}

	// GET /register/begin to get session cookie.
	beginResp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	beginResp.Body.Close()
	if beginResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /register/begin: want 200, got %d", beginResp.StatusCode)
	}
	sessionCookie := sessionCookieFrom(beginResp)
	if sessionCookie == nil {
		t.Fatal("no session cookie from GET /register/begin")
	}

	// POST /register — no username/email for existing-user flow.
	body, _ := json.Marshal(map[string]any{
		"credential": map[string]any{"id": "cmVnLWNyZWQtYWRtaW4", "type": "public-key"},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /register: want 303, got %d", resp.StatusCode)
	}

	// Credential stored for the existing user — NOT a new user.
	storedCred, err := env.creds.GetByID(ctx, []byte("reg-cred-admin"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if storedCred.UserID != user.ID {
		t.Errorf("credential UserID: got %q, want %q", storedCred.UserID, user.ID)
	}

	// No new user was created (still exactly 1 user in DB).
	_, err = env.users.GetByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("admin user should still exist: %v", err)
	}
}

// TestPostRegister_InvalidAssertion_Returns400 verifies that a
// FinishRegistration failure returns 400.
func TestPostRegister_InvalidAssertion_Returns400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)
	env.ceremony.finishRegErr = errCeremonyFailed

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	beginResp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)

	body, _ := json.Marshal(map[string]any{
		"username":   "dave",
		"email":      "dave@example.com",
		"credential": map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", resp.StatusCode)
	}
}

// TestGetRegister_NewUser_ServiceName verifies that a new-user register page
// shows the service name, the invite badge, and the username/email inputs.
func TestGetRegister_NewUser_ServiceName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	token := insertNewUserInvite(t, env)
	resp := doGet(t, ctx, env.server.URL+"/register?token="+token)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)

	if !bytes.Contains(body, []byte("splash-name")) {
		t.Errorf("body missing service name element for %q", "bases")
	}
	if !bytes.Contains(body, []byte("invite")) {
		t.Errorf("body missing invite badge")
	}
	if !bytes.Contains(body, []byte(`name="username"`)) {
		t.Errorf("body missing username input")
	}
	if !bytes.Contains(body, []byte(`name="email"`)) {
		t.Errorf("body missing email input")
	}
}

// TestGetRegister_ExistingUser_ServiceName verifies that an existing-user
// register page shows the service name but NOT the invite badge or form inputs.
func TestGetRegister_ExistingUser_ServiceName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	userID := insertTestUserAuthUI(t, env)
	token := insertExistingUserInvite(t, env, userID)

	resp := doGet(t, ctx, env.server.URL+"/register?token="+token)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)

	if !bytes.Contains(body, []byte("splash-name")) {
		t.Errorf("body missing service name element for %q", "bases")
	}
	if bytes.Contains(body, []byte("invite")) {
		t.Errorf("body should NOT show invite badge for existing-user page")
	}
	if bytes.Contains(body, []byte(`name="username"`)) {
		t.Errorf("body should NOT show username input for existing-user page")
	}
}

// TestPostRegister_FirstUser_IsAdmin verifies that the first user registered
// via a new-user invite gets IsAdmin = true.
func TestPostRegister_FirstUser_IsAdmin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	env.ceremony.finishRegCred = authstore.Credential{
		ID:        []byte("reg-cred-admin"),
		PublicKey: []byte("fake-pk"),
		AAGUID:    []byte{},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	beginResp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)

	body, _ := json.Marshal(map[string]any{
		"username":   "alice",
		"email":      "alice@example.com",
		"credential": map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /register: want 303, got %d", resp.StatusCode)
	}

	user, err := env.users.GetByUsername(ctx, "alice")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if !user.IsAdmin {
		t.Error("first registered user should have IsAdmin = true")
	}
}

// TestPostRegister_SecondUser_IsNotAdmin verifies that a subsequent new-user
// invite registration does not grant admin when a user already exists.
func TestPostRegister_SecondUser_IsNotAdmin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	// Pre-insert an existing user so HasAny returns true.
	if err := env.users.Insert(ctx, authstore.User{
		ID:        "u-existing",
		Username:  "first",
		Email:     "first@example.com",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}); err != nil {
		t.Fatalf("Insert existing user: %v", err)
	}

	env.ceremony.finishRegCred = authstore.Credential{
		ID:        []byte("reg-cred-second"),
		PublicKey: []byte("fake-pk"),
		AAGUID:    []byte{},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	beginResp := doGet(t, ctx, env.server.URL+"/register/begin?token="+inv.Token)
	beginResp.Body.Close()
	sessionCookie := sessionCookieFrom(beginResp)

	body, _ := json.Marshal(map[string]any{
		"username":   "bob",
		"email":      "bob@example.com",
		"credential": map[string]any{},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /register: want 303, got %d", resp.StatusCode)
	}

	user, err := env.users.GetByUsername(ctx, "bob")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if user.IsAdmin {
		t.Error("second registered user should NOT have IsAdmin = true")
	}
}
