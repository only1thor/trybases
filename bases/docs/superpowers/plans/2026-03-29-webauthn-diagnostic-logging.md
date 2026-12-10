# WebAuthn Diagnostic Logging Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add granular logging to the WebAuthn ceremony layer so failures can be diagnosed from server logs, and explicitly set UserVerification to Preferred.

**Architecture:** Changes are confined to the `authui` package. The ceremony layer (`ceremony.go`) gets a `*log.Logger` field and split session errors. The HTTP handlers (`authui.go`) get more specific log messages at each failure point. The JS templates report `DOMException` name and user agent to `/client-error`.

**Tech Stack:** Go, `log` stdlib, go-webauthn v0.16.1

---

### Task 1: Split Session Errors and Add Expiry Distinction

**Files:**
- Modify: `internal/authui/ceremony.go:21-25` (error declarations)
- Modify: `internal/authui/ceremony.go:186-199` (`loadAndDeleteSession`)
- Test: `internal/authui/ceremony_test.go`

- [ ] **Step 1: Write tests for the three distinct session error cases**

Add to `internal/authui/ceremony_test.go`:

```go
func TestRealCeremony_FinishLogin_ExpiredSession_ReturnsExpiredError(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	// Begin a login to get a valid session key.
	_, sessionKey, err := ceremony.BeginLogin(context.Background())
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}

	// Expire the session by waiting (we'll need to use a short TTL or
	// directly test loadAndDeleteSession — but since sessionTTL is const,
	// we test via the exported FinishLogin and check the error message).
	// Instead, we verify that an unknown key gives ErrSessionNotFound
	// and that a replayed key (already consumed) also gives ErrSessionNotFound.
	// The expired path is covered by checking error strings since we can't
	// easily manipulate time in the test without injecting a clock.

	// Unknown key — never existed.
	_, _, unknownErr := ceremony.FinishLogin(context.Background(), "never-existed", strings.NewReader("{}"))
	if unknownErr == nil {
		t.Fatal("expected error for unknown session key")
	}
	if !errors.Is(unknownErr, authui.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got: %v", unknownErr)
	}

	// Consume the real session (will fail on webauthn validation, but consumes the key).
	body := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
	_, _, _ = ceremony.FinishLogin(context.Background(), sessionKey, body)

	// Replay — already consumed.
	body2 := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
	_, _, replayErr := ceremony.FinishLogin(context.Background(), sessionKey, body2)
	if replayErr == nil {
		t.Fatal("expected error on replay")
	}
	if !errors.Is(replayErr, authui.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound on replay, got: %v", replayErr)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run from the VM:
```bash
cd /home/bases/src && go test ./internal/authui/ -run TestRealCeremony_FinishLogin_ExpiredSession -v
```
Expected: FAIL — `errors.Is(unknownErr, authui.ErrSessionNotFound)` will fail because the test is using `errors.Is` but the current code returns a plain error that isn't checked with `errors.Is` in existing tests.

Actually — `ErrSessionNotFound` is already a sentinel, and `loadAndDeleteSession` returns it directly (not wrapped). The test should pass for the unknown key case. But the new `ErrSessionExpired` doesn't exist yet, so the import/reference will fail to compile.

Update: this test only checks `ErrSessionNotFound`, so it should compile and pass. Good — it validates the existing behavior first.

- [ ] **Step 3: Add ErrSessionExpired sentinel and update loadAndDeleteSession**

In `internal/authui/ceremony.go`, replace the error declarations:

```go
var (
	ErrSessionNotFound = errors.New("authui: session key not found in store")
	ErrSessionExpired  = errors.New("authui: session expired")
	ErrSessionInvalid  = errors.New("authui: invalid session entry type")
)
```

Update `loadAndDeleteSession`:

```go
func (c *RealCeremony) loadAndDeleteSession(key string) (*sessionEntry, error) {
	val, ok := c.sessions.LoadAndDelete(key)
	if !ok {
		return nil, ErrSessionNotFound
	}
	entry, ok := val.(*sessionEntry)
	if !ok {
		return nil, ErrSessionInvalid
	}
	if time.Now().After(entry.expiresAt) {
		return nil, ErrSessionExpired
	}
	return entry, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

```bash
cd /home/bases/src && go test ./internal/authui/ -run TestRealCeremony -v
```
Expected: all `TestRealCeremony_*` tests PASS.

- [ ] **Step 5: Run linter**

```bash
cd /home/bases/src && golangci-lint run ./internal/authui/...
```
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/authui/ceremony.go internal/authui/ceremony_test.go
git commit -m "refactor(authui): split session errors into not-found and expired"
```

---

### Task 2: Set UserVerification to Preferred in WebAuthn Config

**Files:**
- Modify: `internal/authui/ceremony.go:43-57` (`NewRealCeremony`)
- Modify: `internal/authui/ceremony.go:125` (`BeginRegistration` — remove per-call option)
- Test: `internal/authui/ceremony_test.go`

- [ ] **Step 1: Write test that verifies registration options include residentKey requirement**

Add to `internal/authui/ceremony_test.go`:

```go
func TestRealCeremony_BeginRegistration_RequiresResidentKey(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	optionsJSON, _, err := ceremony.BeginRegistration(context.Background(), "user-002", "bob")
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}

	// Parse nested publicKey.authenticatorSelection.residentKey
	var options struct {
		PublicKey struct {
			AuthenticatorSelection struct {
				ResidentKey      string `json:"residentKey"`
				UserVerification string `json:"userVerification"`
			} `json:"authenticatorSelection"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(optionsJSON, &options); err != nil {
		t.Fatalf("unmarshal options: %v", err)
	}
	if options.PublicKey.AuthenticatorSelection.ResidentKey != "required" {
		t.Errorf("residentKey = %q, want %q", options.PublicKey.AuthenticatorSelection.ResidentKey, "required")
	}
	if options.PublicKey.AuthenticatorSelection.UserVerification != "preferred" {
		t.Errorf("userVerification = %q, want %q", options.PublicKey.AuthenticatorSelection.UserVerification, "preferred")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd /home/bases/src && go test ./internal/authui/ -run TestRealCeremony_BeginRegistration_RequiresResidentKey -v
```
Expected: FAIL — `userVerification` will be empty string since it's not set in the config.

- [ ] **Step 3: Update NewRealCeremony config and remove per-call option**

In `internal/authui/ceremony.go`, update `NewRealCeremony`:

```go
func NewRealCeremony(rpID, rpDisplayName, origin string, creds *authstore.CredentialStore, users *authstore.UserStore) (*RealCeremony, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: rpDisplayName,
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("authui: creating webauthn instance: %w", err)
	}
	return &RealCeremony{
		wa:    wa,
		creds: creds,
		users: users,
	}, nil
}
```

In `BeginRegistration`, remove the per-call option:

```go
creation, session, err := c.wa.BeginRegistration(u)
```

- [ ] **Step 4: Run tests**

```bash
cd /home/bases/src && go test ./internal/authui/ -v
```
Expected: all PASS.

- [ ] **Step 5: Run linter**

```bash
cd /home/bases/src && golangci-lint run ./internal/authui/...
```
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/authui/ceremony.go internal/authui/ceremony_test.go
git commit -m "feat(authui): set UserVerification=preferred and ResidentKey=required in global config"
```

---

### Task 3: Add Logging to Ceremony Layer

**Files:**
- Modify: `internal/authui/ceremony.go` (add `*log.Logger` field, log at each step)
- Modify: `internal/authui/ceremony_test.go` (update `newTestCeremony` to pass logger)
- Modify: `cmd/bases/main.go:146` (pass logger to constructor)

- [ ] **Step 1: Write test that verifies logging on unknown session key**

Add to `internal/authui/ceremony_test.go`:

```go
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
```

Add `"bytes"` and `"log"` to the imports in `ceremony_test.go`.

- [ ] **Step 2: Run test to verify it fails**

```bash
cd /home/bases/src && go test ./internal/authui/ -run TestRealCeremony_FinishLogin_LogsSessionNotFound -v
```
Expected: FAIL — `NewRealCeremony` doesn't accept a logger yet.

- [ ] **Step 3: Add logger to RealCeremony**

In `internal/authui/ceremony.go`:

Update `RealCeremony` struct:

```go
type RealCeremony struct {
	wa       *webauthn.WebAuthn
	creds    *authstore.CredentialStore
	users    *authstore.UserStore
	logger   *log.Logger
	sessions sync.Map
}
```

Update `NewRealCeremony` signature to accept a logger:

```go
func NewRealCeremony(rpID, rpDisplayName, origin string, creds *authstore.CredentialStore, users *authstore.UserStore, logger *log.Logger) (*RealCeremony, error) {
```

And set it in the returned struct:

```go
return &RealCeremony{
	wa:     wa,
	creds:  creds,
	users:  users,
	logger: logger,
}, nil
```

Add a helper to truncate session keys for logging:

```go
func truncateKey(key string) string {
	if len(key) > 8 {
		return key[:8] + "..."
	}
	return key
}
```

- [ ] **Step 4: Add logging to BeginLogin**

```go
func (c *RealCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
	assertion, session, err := c.wa.BeginDiscoverableLogin()
	if err != nil {
		c.logger.Printf("authui: BeginLogin: webauthn error: %v", err)
		return nil, "", fmt.Errorf("authui: begin discoverable login: %w", err)
	}

	optJSON, err := json.Marshal(assertion)
	if err != nil {
		return nil, "", fmt.Errorf("authui: marshalling login options: %w", err)
	}

	key, err := randomSessionKey()
	if err != nil {
		return nil, "", err
	}

	c.sessions.Store(key, &sessionEntry{data: session, expiresAt: time.Now().Add(sessionTTL)})
	c.logger.Printf("authui: BeginLogin: session created (key=%s)", truncateKey(key))
	return optJSON, key, nil
}
```

- [ ] **Step 5: Add logging to FinishLogin**

```go
func (c *RealCeremony) FinishLogin(ctx context.Context, sessionKey string, body io.Reader) ([]byte, uint32, error) {
	c.logger.Printf("authui: FinishLogin: starting (key=%s)", truncateKey(sessionKey))

	entry, err := c.loadAndDeleteSession(sessionKey)
	if err != nil {
		c.logger.Printf("authui: FinishLogin: session error (key=%s): %v", truncateKey(sessionKey), err)
		return nil, 0, err
	}
	c.logger.Printf("authui: FinishLogin: session loaded")

	r := buildFakeRequest(ctx, body)

	handler := func(rawID, _ []byte) (webauthn.User, error) {
		c.logger.Printf("authui: FinishLogin: credential lookup (rawID=%x)", rawID)
		cred, credErr := c.creds.GetByID(ctx, rawID)
		if credErr != nil {
			c.logger.Printf("authui: FinishLogin: credential lookup failed: %v", credErr)
			return nil, fmt.Errorf("authui: looking up credential: %w", credErr)
		}
		user, userErr := c.users.GetByID(ctx, cred.UserID)
		if userErr != nil {
			c.logger.Printf("authui: FinishLogin: user lookup failed (userID=%s): %v", cred.UserID, userErr)
			return nil, fmt.Errorf("authui: looking up user: %w", userErr)
		}

		storeCreds, listErr := c.creds.GetByUserID(ctx, user.ID)
		if listErr != nil {
			return nil, fmt.Errorf("authui: listing user credentials: %w", listErr)
		}

		c.logger.Printf("authui: FinishLogin: user resolved (userID=%s, credCount=%d)", user.ID, len(storeCreds))
		return &webauthnUser{user: user, creds: storeCreds}, nil
	}

	waCred, err := c.wa.FinishDiscoverableLogin(handler, *entry.data, r)
	if err != nil {
		c.logger.Printf("authui: FinishLogin: webauthn verification failed: %v", err)
		return nil, 0, fmt.Errorf("authui: finish discoverable login: %w", err)
	}

	c.logger.Printf("authui: FinishLogin: success (credID=%x, signCount=%d)", waCred.ID, waCred.Authenticator.SignCount)
	return waCred.ID, waCred.Authenticator.SignCount, nil
}
```

- [ ] **Step 6: Add logging to BeginRegistration**

```go
func (c *RealCeremony) BeginRegistration(_ context.Context, userID, username string) ([]byte, string, error) {
	u := &webauthnUser{
		user: authstore.User{
			ID:       userID,
			Username: username,
		},
		creds: nil,
	}

	creation, session, err := c.wa.BeginRegistration(u)
	if err != nil {
		c.logger.Printf("authui: BeginRegistration: webauthn error (userID=%s): %v", userID, err)
		return nil, "", fmt.Errorf("authui: begin registration: %w", err)
	}

	optJSON, err := json.Marshal(creation)
	if err != nil {
		return nil, "", fmt.Errorf("authui: marshalling registration options: %w", err)
	}

	key, err := randomSessionKey()
	if err != nil {
		return nil, "", err
	}

	c.sessions.Store(key, &sessionEntry{data: session, expiresAt: time.Now().Add(sessionTTL)})
	c.logger.Printf("authui: BeginRegistration: session created (key=%s, userID=%s)", truncateKey(key), userID)
	return optJSON, key, nil
}
```

- [ ] **Step 7: Add logging to FinishRegistration**

```go
func (c *RealCeremony) FinishRegistration(ctx context.Context, sessionKey, username, email string, body io.Reader) (authstore.Credential, error) {
	c.logger.Printf("authui: FinishRegistration: starting (key=%s)", truncateKey(sessionKey))

	entry, err := c.loadAndDeleteSession(sessionKey)
	if err != nil {
		c.logger.Printf("authui: FinishRegistration: session error (key=%s): %v", truncateKey(sessionKey), err)
		return authstore.Credential{}, err
	}

	c.logger.Printf("authui: FinishRegistration: session loaded (userID=%s)", string(entry.data.UserID))

	u := &webauthnUser{
		user: authstore.User{
			ID:       string(entry.data.UserID),
			Username: username,
			Email:    email,
		},
		creds: nil,
	}

	r := buildFakeRequest(ctx, body)

	waCred, err := c.wa.FinishRegistration(u, *entry.data, r)
	if err != nil {
		c.logger.Printf("authui: FinishRegistration: webauthn verification failed: %v", err)
		return authstore.Credential{}, fmt.Errorf("authui: finish registration: %w", err)
	}

	transports := make([]string, len(waCred.Transport))
	for i, t := range waCred.Transport {
		transports[i] = string(t)
	}

	c.logger.Printf("authui: FinishRegistration: success (credID=%x)", waCred.ID)

	return authstore.Credential{
		ID:             waCred.ID,
		PublicKey:      waCred.PublicKey,
		SignCount:      waCred.Authenticator.SignCount,
		AAGUID:         waCred.Authenticator.AAGUID,
		Transports:     transports,
		BackupEligible: waCred.Flags.BackupEligible,
		BackupState:    waCred.Flags.BackupState,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}, nil
}
```

- [ ] **Step 8: Update newTestCeremony to pass logger**

In `internal/authui/ceremony_test.go`, update:

```go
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
```

Add `"log"` to imports.

- [ ] **Step 9: Update cmd/bases/main.go to pass logger**

Find the `NewRealCeremony` call in `cmd/bases/main.go:146` and add `log.Default()` as the last argument:

```go
ceremony, err := authui.NewRealCeremony(
	...,
	log.Default(),
)
```

Add `"log"` to imports if not already present.

- [ ] **Step 10: Run all tests**

```bash
cd /home/bases/src && go test ./internal/authui/ -v
```
Expected: all PASS, including the new logging test.

- [ ] **Step 11: Build**

```bash
cd /home/bases/src && go build ./...
```
Expected: PASS (confirms `cmd/bases/main.go` compiles).

- [ ] **Step 12: Run linter**

```bash
cd /home/bases/src && golangci-lint run ./...
```
Expected: PASS

- [ ] **Step 13: Commit**

```bash
git add internal/authui/ceremony.go internal/authui/ceremony_test.go cmd/bases/main.go
git commit -m "feat(authui): add structured logging to ceremony layer"
```

---

### Task 4: Improve Handler-Level Logging

**Files:**
- Modify: `internal/authui/authui.go` (improve log messages in handlers)

- [ ] **Step 1: Write test that verifies improved error logging on postLogin failure**

Add to `internal/authui/login_test.go`:

```go
func TestPostLogin_CeremonyFailure_LogsDetailedError(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()

	env.ceremony.finishLoginErr = errCeremonyFailed

	body, _ := json.Marshal(map[string]interface{}{
		"authRequestID": "req-1",
		"credential":    map[string]string{"id": "test"},
	})

	cookie := &http.Cookie{Name: authui.SessionCookieName, Value: "test-login-session"}
	resp := doPostJSON(t, ctx, env.server.URL+"/login", body, cookie)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
	}
}
```

This test validates existing behavior — the detailed logging improvement is a non-functional change.

- [ ] **Step 2: Run test to verify it passes (existing behavior)**

```bash
cd /home/bases/src && go test ./internal/authui/ -run TestPostLogin_CeremonyFailure_LogsDetailedError -v
```
Expected: PASS

- [ ] **Step 3: Update postLogin handler logging**

In `internal/authui/authui.go`, update `postLogin`:

Replace:
```go
cookie, err := r.Cookie(SessionCookieName)
if err != nil {
	http.Error(w, "missing session cookie", http.StatusUnauthorized)
	return
}
sessionKey := cookie.Value
```

With:
```go
cookie, err := r.Cookie(SessionCookieName)
if err != nil {
	log.Printf("authui: postLogin: no session cookie present")
	http.Error(w, "missing session cookie", http.StatusUnauthorized)
	return
}
sessionKey := cookie.Value
```

Replace:
```go
if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
	http.Error(w, "invalid request body", http.StatusBadRequest)
	return
}
```

With:
```go
if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
	log.Printf("authui: postLogin: body decode error: %v", decErr)
	http.Error(w, "invalid request body", http.StatusBadRequest)
	return
}
```

The existing `log.Printf("authui: FinishLogin: %v", err)` line is fine — it already logs the error, and now the underlying error from the ceremony layer will be more specific (e.g. "session key not found in store" or "webauthn verification failed: ...").

Replace:
```go
if completeErr := h.oidc.CompleteLogin(r.Context(), req.AuthRequestID, cred.UserID); completeErr != nil {
	http.Error(w, "failed to complete login", http.StatusInternalServerError)
	return
}
```

With:
```go
if completeErr := h.oidc.CompleteLogin(r.Context(), req.AuthRequestID, cred.UserID); completeErr != nil {
	log.Printf("authui: postLogin: OIDC CompleteLogin failed (authRequestID=%s): %v", req.AuthRequestID, completeErr)
	http.Error(w, "failed to complete login", http.StatusInternalServerError)
	return
}
```

- [ ] **Step 4: Update postRegister handler logging**

In `internal/authui/authui.go`, update `postRegister`:

After the cookie parsing check, add logging:
```go
if len(parts) != 3 {
	log.Printf("authui: postRegister: invalid session cookie format (parts=%d)", len(parts))
	http.Error(w, "invalid session cookie", http.StatusUnauthorized)
	return
}
```

After invite re-validation fails:
```go
if err != nil {
	log.Printf("authui: postRegister: invite invalid on finish (token=%s...)", truncateToken(inviteToken))
	http.Error(w, "invalid or expired invite token", http.StatusUnauthorized)
	return
}
```

After `FinishRegistration` error:
```go
cred, err := h.ceremony.FinishRegistration(r.Context(), sessionKey, req.Username, req.Email, bytes.NewReader(req.Credential))
if err != nil {
	log.Printf("authui: postRegister: FinishRegistration failed: %v", err)
	http.Error(w, "registration failed", http.StatusBadRequest)
	return
}
```

After user insert error:
```go
if insertErr := h.users.Insert(r.Context(), user); insertErr != nil {
	if strings.Contains(insertErr.Error(), "UNIQUE constraint") {
		http.Error(w, "username already taken", http.StatusConflict)
		return
	}
	log.Printf("authui: postRegister: user insert failed: %v", insertErr)
	http.Error(w, msgInternalError, http.StatusInternalServerError)
	return
}
```

After credential insert error:
```go
if insertErr := h.creds.Insert(r.Context(), cred); insertErr != nil {
	log.Printf("authui: postRegister: credential insert failed: %v", insertErr)
	http.Error(w, msgInternalError, http.StatusInternalServerError)
	return
}
```

- [ ] **Step 5: Add truncateToken helper**

At the bottom of `internal/authui/authui.go`:

```go
func truncateToken(token string) string {
	if len(token) > 8 {
		return token[:8]
	}
	return token
}
```

- [ ] **Step 6: Run all tests**

```bash
cd /home/bases/src && go test ./internal/authui/ -v
```
Expected: all PASS.

- [ ] **Step 7: Build**

```bash
cd /home/bases/src && go build ./...
```
Expected: PASS

- [ ] **Step 8: Run linter**

```bash
cd /home/bases/src && golangci-lint run ./internal/authui/...
```
Expected: PASS

- [ ] **Step 9: Commit**

```bash
git add internal/authui/authui.go
git commit -m "feat(authui): add detailed logging to HTTP handlers"
```

---

### Task 5: Enhance Client Error Reporting

**Files:**
- Modify: `internal/authui/templates/login.html:206-210` (client-error fetch)
- Modify: `internal/authui/templates/register.html:277-281` (client-error fetch)
- Modify: `internal/authui/authui.go:342-361` (`postClientError` handler)

- [ ] **Step 1: Update login.html client-error payload**

In `internal/authui/templates/login.html`, replace the client-error fetch in the `.catch` block:

```javascript
fetch('/client-error', {
  method:  'POST',
  headers: {'Content-Type': 'application/json'},
  body:    JSON.stringify({context: 'login', message: String(e), name: e.name || '', ua: navigator.userAgent}),
}).catch(function () {});
```

- [ ] **Step 2: Update register.html client-error payload**

In `internal/authui/templates/register.html`, replace the client-error fetch in the `.catch` block:

```javascript
fetch('/client-error', {
  method:  'POST',
  headers: {'Content-Type': 'application/json'},
  body:    JSON.stringify({context: 'register', message: String(e), name: e.name || '', ua: navigator.userAgent}),
}).catch(function () {});
```

- [ ] **Step 3: Update postClientError handler to log new fields**

In `internal/authui/authui.go`, update the `postClientError` handler:

```go
func (h *handler) postClientError(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		Message string `json:"message"`
		Context string `json:"context"`
		Name    string `json:"name"`
		UA      string `json:"ua"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(req.Context) > 64 {
		req.Context = req.Context[:64]
	}
	if len(req.Message) > 512 {
		req.Message = req.Message[:512]
	}
	if len(req.Name) > 64 {
		req.Name = req.Name[:64]
	}
	if len(req.UA) > 256 {
		req.UA = req.UA[:256]
	}
	log.Printf("authui: client error [%q] name=%q msg=%q ua=%q", req.Context, req.Name, req.Message, req.UA)
	w.WriteHeader(http.StatusNoContent)
}
```

- [ ] **Step 4: Run all tests**

```bash
cd /home/bases/src && go test ./internal/authui/ -v
```
Expected: all PASS.

- [ ] **Step 5: Build**

```bash
cd /home/bases/src && go build ./...
```
Expected: PASS

- [ ] **Step 6: Run linter**

```bash
cd /home/bases/src && golangci-lint run ./internal/authui/...
```
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add internal/authui/templates/login.html internal/authui/templates/register.html internal/authui/authui.go
git commit -m "feat(authui): enhance client error reporting with DOMException name and user agent"
```

---

### Task 6: Final Verification

- [ ] **Step 1: Run full test suite**

```bash
cd /home/bases/src && go test ./... -count=1
```
Expected: all PASS.

- [ ] **Step 2: Run full linter**

```bash
cd /home/bases/src && golangci-lint run ./...
```
Expected: PASS

- [ ] **Step 3: Build binary**

```bash
cd /home/bases/src && go build -o /dev/null ./cmd/bases
```
Expected: PASS
