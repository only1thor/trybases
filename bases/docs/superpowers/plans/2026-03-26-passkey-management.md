# Passkey Management — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a user-facing passkey management section to `/settings` where users can view, add, rename, and delete their passkeys, with a "current" badge on the passkey used to log in.

**Architecture:** Two DB migrations add `name`/`last_used_at` to credentials and `credential_id` to sessions. The session's `credential_id` is set heuristically in `handleAuthCallback` by finding the user's most recently used credential (within a 2-minute window). New handlers on the server call the existing `authui.Ceremony` for WebAuthn add-passkey, and new `RenameCredential`/`DeleteForUser` methods on `CredentialStore`. The settings template gains a passkeys section matching the design-system mockup exactly.

**Tech Stack:** Go, SQLite, html/template, HTMX, vanilla JS (matching mockup), WebAuthn (go-webauthn)

---

## File Map

| File | Action | What changes |
|------|--------|-------------|
| `internal/db/db.go` | Modify | Migrations 11 and 12 |
| `internal/db/session.go` | Modify | `Session.CredentialID`, update Create/Get/scan |
| `internal/db/session_test.go` | Modify | Add CredentialID to test fixture, add round-trip test |
| `internal/authstore/aaguid.go` | Create | Static AAGUID → name map + lookup function |
| `internal/authstore/aaguid_test.go` | Create | Table-driven tests for lookup |
| `internal/authstore/webauthn.go` | Modify | Add `Name`/`LastUsedAt` to `Credential`, new methods, updated scans |
| `internal/authstore/webauthn_test.go` | Modify | Tests for `RenameCredential`, `DeleteForUser`, `UpdateSignCount` |
| `internal/server/auth.go` | Modify | `handleAuthCallback` sets `CredentialID` on session |
| `internal/server/server.go` | Modify | `ceremony` field, new handlers, updated `settingsData`/`handleSettings`, new routes |
| `internal/server/static/style.css` | Modify | Append passkey CSS from mockup |
| `internal/server/templates/settings.html` | Modify | Add passkeys section with no-JS forms and JS |

---

## Task 1: DB migrations

**Files:**
- Modify: `internal/db/db.go`

- [ ] **Add migrations 11 and 12**

  Open `internal/db/db.go`. After the migration 10 entry (`ALTER TABLE services ADD COLUMN started_at DATETIME`), add:

  ```go
  // Migration 11: passkey name and last-used tracking.
  `ALTER TABLE webauthn_credentials ADD COLUMN name TEXT NOT NULL DEFAULT '';
  ALTER TABLE webauthn_credentials ADD COLUMN last_used_at INTEGER NOT NULL DEFAULT 0`,
  // Migration 12: track which credential was used to authenticate a session.
  `ALTER TABLE sessions ADD COLUMN credential_id TEXT NOT NULL DEFAULT ''`,
  ```

- [ ] **Run the build to verify migrations compile**

  Run inside the VM (`ssh bases-dev`):
  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./...
  ```
  Expected: no output, exit 0.

- [ ] **Commit**

  ```bash
  git add internal/db/db.go
  git commit -m "feat: add passkey name, last_used_at, and session credential_id migrations"
  ```

---

## Task 2: AAGUID lookup

**Files:**
- Create: `internal/authstore/aaguid.go`
- Create: `internal/authstore/aaguid_test.go`

- [ ] **Write the failing test first**

  Create `internal/authstore/aaguid_test.go`:

  ```go
  package authstore_test

  import (
  	"encoding/hex"
  	"testing"

  	"bases/internal/authstore"
  )

  func TestNameFromAAGUID(t *testing.T) {
  	t.Parallel()
  	tests := []struct {
  		name  string
  		input []byte
  		want  string
  	}{
  		{
  			name:  "Apple iCloud Keychain",
  			input: mustDecodeHex(t, "fbfc3007154e4ecc8c0b6e020557d7bd"),
  			want:  "iCloud Keychain",
  		},
  		{
  			name:  "YubiKey 5 NFC",
  			input: mustDecodeHex(t, "fa2b99dc9e3942578f924a30d23c4118"),
  			want:  "YubiKey 5 NFC",
  		},
  		{
  			name:  "unknown AAGUID returns empty string",
  			input: []byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f},
  			want:  "",
  		},
  		{
  			name:  "nil AAGUID returns empty string",
  			input: nil,
  			want:  "",
  		},
  		{
  			name:  "empty AAGUID returns empty string",
  			input: []byte{},
  			want:  "",
  		},
  	}
  	for _, tt := range tests {
  		t.Run(tt.name, func(t *testing.T) {
  			t.Parallel()
  			got := authstore.NameFromAAGUID(tt.input)
  			if got != tt.want {
  				t.Errorf("NameFromAAGUID(%x) = %q, want %q", tt.input, got, tt.want)
  			}
  		})
  	}
  }

  func mustDecodeHex(t *testing.T, s string) []byte {
  	t.Helper()
  	b, err := hex.DecodeString(s)
  	if err != nil {
  		t.Fatalf("mustDecodeHex(%q): %v", s, err)
  	}
  	return b
  }
  ```

- [ ] **Run test to confirm it fails**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/ -run TestNameFromAAGUID -v
  ```
  Expected: compile error — `authstore.NameFromAAGUID` undefined.

- [ ] **Implement the AAGUID lookup**

  Create `internal/authstore/aaguid.go`:

  ```go
  package authstore

  import "fmt"

  // aaguidNames maps lowercase 32-hex-char AAGUID strings to human-readable
  // authenticator names. Covers the most common passkey authenticators.
  // The format is the raw 16 bytes encoded as 32 lowercase hex digits (no dashes).
  var aaguidNames = map[string]string{
  	// Apple
  	"fbfc3007154e4ecc8c0b6e020557d7bd": "iCloud Keychain",
  	"ada5f7d7c9344a4ca9b69a6d06c2bd38": "Apple Touch ID",
  	// Google
  	"ea9b8d664d011d213ce4b6b48cb575d4": "Google Password Manager",
  	"b93fd96112b444b5a67f4ed6d2fd56e8": "Chromium Browser",
  	// Microsoft / Windows Hello
  	"08987058cadc4b81b6e130de50dcbe96": "Windows Hello",
  	"9ddd1817af5a4672a2b93e3dd95000a9": "Windows Hello PIN",
  	"6028b017b1d44c02b4b3afcdafc96f80": "Windows Hello",
  	// YubiKey
  	"fa2b99dc9e3942578f924a30d23c4118": "YubiKey 5 NFC",
  	"2fc0579f811347eab116bb5a8db9202a": "YubiKey 5C NFC",
  	"c5ef55ffad9a4b9fb580adebafe026d0": "YubiKey 5Ci",
  	"c1f9a0bc14305d441107ed3efa3890be": "YubiKey 5C",
  	"cb69481e8ff74226143e0e8fe1a1f5ab": "YubiKey 5 NFC (FIDO2)",
  	// Android / Samsung
  	"b93fd96112b444b5a67f4ed6d2fd56e9": "Android Authenticator",
  	"53414d53554e47b93fd96112b444b5a6": "Samsung Pass",
  	// 1Password
  	"bada5566a7aa401fd98232424851737b": "1Password",
  	// Dashlane
  	"d548826e79b4db40a3d8d95ec1fe6662": "Dashlane",
  	// iCloud Keychain (legacy)
  	"dd4ec289e01d41319f3a164f265cbfe0": "iCloud Keychain",
  	// Proton Pass
  	"530b3acbeefb4a3cbabe8b8e2b9f0b7f": "Proton Pass",
  }

  // NameFromAAGUID returns a human-readable authenticator name for the given
  // AAGUID bytes, or an empty string if the AAGUID is unknown.
  func NameFromAAGUID(aaguid []byte) string {
  	if len(aaguid) != 16 {
  		return ""
  	}
  	return aaguidNames[fmt.Sprintf("%x", aaguid)]
  }
  ```

- [ ] **Run test to confirm it passes**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/ -run TestNameFromAAGUID -v
  ```
  Expected: all subtests PASS.

- [ ] **Commit**

  ```bash
  git add internal/authstore/aaguid.go internal/authstore/aaguid_test.go
  git commit -m "feat: add AAGUID to authenticator name lookup"
  ```

---

## Task 3: Extend Credential struct and update authstore

**Files:**
- Modify: `internal/authstore/webauthn.go`
- Modify: `internal/authstore/webauthn_test.go`

The `Credential` struct gains `Name string` and `LastUsedAt time.Time`. The `Insert` method sets the initial name from the AAGUID lookup. `UpdateSignCount` additionally updates `last_used_at`. All SELECT queries and scan functions include the two new columns.

- [ ] **Add tests for the new behaviour (write first)**

  Add to `internal/authstore/webauthn_test.go`:

  ```go
  func TestCredentialStore_Insert_SetsNameFromAAGUID(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	us := authstore.NewUserStore(database)
  	cs := authstore.NewCredentialStore(database)
  	ctx := context.Background()

  	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
  		t.Fatalf("Insert user: %v", err)
  	}

  	// YubiKey 5 NFC AAGUID: fa2b99dc-9e39-4257-8f92-4a30d23c4118
  	yubiAAGUID := []byte{0xfa, 0x2b, 0x99, 0xdc, 0x9e, 0x39, 0x42, 0x57, 0x8f, 0x92, 0x4a, 0x30, 0xd2, 0x3c, 0x41, 0x18}
  	cred := authstore.Credential{
  		ID: []byte("c-yubikey"), UserID: "u1",
  		PublicKey: []byte{0x01}, AAGUID: yubiAAGUID,
  		Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
  	}
  	if err := cs.Insert(ctx, cred); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	got, err := cs.GetByID(ctx, []byte("c-yubikey"))
  	if err != nil {
  		t.Fatalf("GetByID: %v", err)
  	}
  	if got.Name != "YubiKey 5 NFC" {
  		t.Errorf("Name = %q, want %q", got.Name, "YubiKey 5 NFC")
  	}
  }

  func TestCredentialStore_UpdateSignCount_SetsLastUsedAt(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	us := authstore.NewUserStore(database)
  	cs := authstore.NewCredentialStore(database)
  	ctx := context.Background()

  	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
  		t.Fatalf("Insert user: %v", err)
  	}
  	cred := authstore.Credential{
  		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
  	}
  	if err := cs.Insert(ctx, cred); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	before := time.Now()
  	if err := cs.UpdateSignCount(ctx, []byte("c1"), 5); err != nil {
  		t.Fatalf("UpdateSignCount: %v", err)
  	}
  	after := time.Now()

  	got, err := cs.GetByID(ctx, []byte("c1"))
  	if err != nil {
  		t.Fatalf("GetByID: %v", err)
  	}
  	if got.LastUsedAt.IsZero() {
  		t.Fatal("LastUsedAt is zero after UpdateSignCount")
  	}
  	if got.LastUsedAt.Before(before.Truncate(time.Second)) || got.LastUsedAt.After(after.Add(time.Second)) {
  		t.Errorf("LastUsedAt %v not in expected range [%v, %v]", got.LastUsedAt, before, after)
  	}
  }
  ```

- [ ] **Run tests to confirm they fail**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/ -run "TestCredentialStore_Insert_SetsNameFromAAGUID|TestCredentialStore_UpdateSignCount_SetsLastUsedAt" -v
  ```
  Expected: compile error or FAIL.

- [ ] **Update the Credential struct**

  In `internal/authstore/webauthn.go`, update the `Credential` struct:

  ```go
  type Credential struct {
  	ID             []byte
  	UserID         string
  	PublicKey      []byte
  	SignCount      uint32
  	AAGUID         []byte
  	Transports     []string
  	BackupEligible bool
  	BackupState    bool
  	Name           string
  	LastUsedAt     time.Time
  	CreatedAt      time.Time
  }
  ```

- [ ] **Update Insert to include name and last_used_at**

  Replace the `Insert` method body with:

  ```go
  func (s *CredentialStore) Insert(ctx context.Context, c Credential) error {
  	transports, err := json.Marshal(c.Transports)
  	if err != nil {
  		return fmt.Errorf("authstore: marshalling transports: %w", err)
  	}
  	name := c.Name
  	if name == "" {
  		name = NameFromAAGUID(c.AAGUID)
  	}
  	_, err = s.db.ExecContext(ctx,
  		`INSERT INTO webauthn_credentials
  		 (id, user_id, public_key, sign_count, aaguid, transports, backup_eligible, backup_state, name, last_used_at, created_at)
  		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
  		base64.RawURLEncoding.EncodeToString(c.ID),
  		c.UserID,
  		c.PublicKey,
  		c.SignCount,
  		c.AAGUID,
  		string(transports),
  		c.BackupEligible,
  		c.BackupState,
  		name,
  		int64(0), // last_used_at starts at zero
  		c.CreatedAt.UTC().Unix(),
  	)
  	if err != nil {
  		return fmt.Errorf("authstore: inserting credential: %w", err)
  	}
  	return nil
  }
  ```

- [ ] **Update GetByUserID query and scan**

  Replace `GetByUserID`:

  ```go
  func (s *CredentialStore) GetByUserID(ctx context.Context, userID string) ([]Credential, error) {
  	rows, err := s.db.QueryContext(ctx,
  		`SELECT id, user_id, public_key, sign_count, aaguid, transports, backup_eligible, backup_state, name, last_used_at, created_at
  		 FROM webauthn_credentials WHERE user_id = ? ORDER BY created_at ASC`, userID)
  	if err != nil {
  		return nil, fmt.Errorf("authstore: querying credentials by user: %w", err)
  	}
  	defer func() { _ = rows.Close() }()

  	var creds []Credential
  	for rows.Next() {
  		c, err := scanCredential(rows)
  		if err != nil {
  			return nil, err
  		}
  		creds = append(creds, c)
  	}
  	if err := rows.Err(); err != nil {
  		return nil, fmt.Errorf("authstore: iterating credentials: %w", err)
  	}
  	return creds, nil
  }
  ```

- [ ] **Update GetByID query**

  Replace the query string inside `GetByID`:

  ```go
  func (s *CredentialStore) GetByID(ctx context.Context, id []byte) (Credential, error) {
  	row := s.db.QueryRowContext(ctx,
  		`SELECT id, user_id, public_key, sign_count, aaguid, transports, backup_eligible, backup_state, name, last_used_at, created_at
  		 FROM webauthn_credentials WHERE id = ?`,
  		base64.RawURLEncoding.EncodeToString(id),
  	)
  	c, err := scanCredentialRow(row)
  	if errors.Is(err, sql.ErrNoRows) {
  		return Credential{}, ErrCredentialNotFound
  	}
  	return c, err
  }
  ```

- [ ] **Update UpdateSignCount to also set last_used_at**

  ```go
  func (s *CredentialStore) UpdateSignCount(ctx context.Context, id []byte, count uint32) error {
  	_, err := s.db.ExecContext(ctx,
  		`UPDATE webauthn_credentials SET sign_count = ?, last_used_at = ? WHERE id = ?`,
  		count, time.Now().UTC().Unix(), base64.RawURLEncoding.EncodeToString(id),
  	)
  	if err != nil {
  		return fmt.Errorf("authstore: updating sign count: %w", err)
  	}
  	return nil
  }
  ```

- [ ] **Update scanCredential to scan name and last_used_at**

  ```go
  func scanCredential(row credScanner) (Credential, error) {
  	var c Credential
  	var idStr string
  	var signCount int64
  	var transportsJSON string
  	var backupEligible, backupState int64
  	var lastUsedUnix int64
  	var createdUnix int64

  	if err := row.Scan(&idStr, &c.UserID, &c.PublicKey, &signCount, &c.AAGUID, &transportsJSON, &backupEligible, &backupState, &c.Name, &lastUsedUnix, &createdUnix); err != nil {
  		return Credential{}, fmt.Errorf("authstore: scanning credential: %w", err)
  	}

  	rawID, err := base64.RawURLEncoding.DecodeString(idStr)
  	if err != nil {
  		return Credential{}, fmt.Errorf("authstore: decoding credential ID: %w", err)
  	}
  	c.ID = rawID
  	c.SignCount = uint32(signCount) //nolint:gosec // sign count is always non-negative
  	c.BackupEligible = backupEligible != 0
  	c.BackupState = backupState != 0
  	if lastUsedUnix != 0 {
  		c.LastUsedAt = time.Unix(lastUsedUnix, 0).UTC()
  	}
  	c.CreatedAt = time.Unix(createdUnix, 0).UTC()

  	if err := json.Unmarshal([]byte(transportsJSON), &c.Transports); err != nil {
  		return Credential{}, fmt.Errorf("authstore: unmarshalling transports: %w", err)
  	}
  	return c, nil
  }
  ```

- [ ] **Update scanCredentialRow identically**

  Replace `scanCredentialRow` with the same logic (uses `*sql.Row` not `credScanner`):

  ```go
  func scanCredentialRow(row *sql.Row) (Credential, error) {
  	var c Credential
  	var idStr string
  	var signCount int64
  	var transportsJSON string
  	var backupEligible, backupState int64
  	var lastUsedUnix int64
  	var createdUnix int64

  	if err := row.Scan(&idStr, &c.UserID, &c.PublicKey, &signCount, &c.AAGUID, &transportsJSON, &backupEligible, &backupState, &c.Name, &lastUsedUnix, &createdUnix); err != nil {
  		return Credential{}, err
  	}

  	rawID, err := base64.RawURLEncoding.DecodeString(idStr)
  	if err != nil {
  		return Credential{}, fmt.Errorf("authstore: decoding credential ID: %w", err)
  	}
  	c.ID = rawID
  	c.SignCount = uint32(signCount) //nolint:gosec // sign count is always non-negative
  	c.BackupEligible = backupEligible != 0
  	c.BackupState = backupState != 0
  	if lastUsedUnix != 0 {
  		c.LastUsedAt = time.Unix(lastUsedUnix, 0).UTC()
  	}
  	c.CreatedAt = time.Unix(createdUnix, 0).UTC()

  	if err := json.Unmarshal([]byte(transportsJSON), &c.Transports); err != nil {
  		return Credential{}, fmt.Errorf("authstore: unmarshalling transports: %w", err)
  	}
  	return c, nil
  }
  ```

- [ ] **Run all authstore tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/ -v
  ```
  Expected: all PASS, including the two new tests.

- [ ] **Run linter**

  ```
  cd /home/bases/src && golangci-lint run ./internal/authstore/...
  ```
  Expected: no issues.

- [ ] **Commit**

  ```bash
  git add internal/authstore/webauthn.go internal/authstore/webauthn_test.go
  git commit -m "feat: add Name, LastUsedAt to Credential; set name from AAGUID on insert; update last_used_at on sign count update"
  ```

---

## Task 4: Add RenameCredential and DeleteForUser

**Files:**
- Modify: `internal/authstore/webauthn.go`
- Modify: `internal/authstore/webauthn_test.go`

- [ ] **Write failing tests**

  Add to `internal/authstore/webauthn_test.go`:

  ```go
  func TestCredentialStore_RenameCredential(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	us := authstore.NewUserStore(database)
  	cs := authstore.NewCredentialStore(database)
  	ctx := context.Background()

  	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
  		t.Fatalf("Insert user: %v", err)
  	}
  	if err := us.Insert(ctx, authstore.User{ID: "u2", Username: "bob", Email: "b@b.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
  		t.Fatalf("Insert user: %v", err)
  	}
  	cred := authstore.Credential{
  		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
  	}
  	if err := cs.Insert(ctx, cred); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	// Rename own credential.
  	if err := cs.RenameCredential(ctx, []byte("c1"), "u1", "My Key"); err != nil {
  		t.Fatalf("RenameCredential: %v", err)
  	}
  	got, err := cs.GetByID(ctx, []byte("c1"))
  	if err != nil {
  		t.Fatalf("GetByID: %v", err)
  	}
  	if got.Name != "My Key" {
  		t.Errorf("Name = %q, want %q", got.Name, "My Key")
  	}

  	// Rename with wrong userID should be a no-op (no error, name unchanged).
  	if err := cs.RenameCredential(ctx, []byte("c1"), "u2", "Stolen Name"); err != nil {
  		t.Fatalf("RenameCredential wrong user: %v", err)
  	}
  	got2, err := cs.GetByID(ctx, []byte("c1"))
  	if err != nil {
  		t.Fatalf("GetByID after wrong-user rename: %v", err)
  	}
  	if got2.Name != "My Key" {
  		t.Errorf("Name after wrong-user rename = %q, want %q", got2.Name, "My Key")
  	}
  }

  func TestCredentialStore_DeleteForUser_Success(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	us := authstore.NewUserStore(database)
  	cs := authstore.NewCredentialStore(database)
  	ctx := context.Background()

  	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
  		t.Fatalf("Insert user: %v", err)
  	}
  	for _, id := range [][]byte{[]byte("c1"), []byte("c2")} {
  		if err := cs.Insert(ctx, authstore.Credential{
  			ID: id, UserID: "u1", PublicKey: []byte{0x01},
  			AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
  		}); err != nil {
  			t.Fatalf("Insert %s: %v", id, err)
  		}
  	}

  	if err := cs.DeleteForUser(ctx, []byte("c1"), "u1"); err != nil {
  		t.Fatalf("DeleteForUser: %v", err)
  	}
  	_, err := cs.GetByID(ctx, []byte("c1"))
  	if !errors.Is(err, authstore.ErrCredentialNotFound) {
  		t.Errorf("expected ErrCredentialNotFound after delete, got %v", err)
  	}
  }

  func TestCredentialStore_DeleteForUser_LastCredential(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	us := authstore.NewUserStore(database)
  	cs := authstore.NewCredentialStore(database)
  	ctx := context.Background()

  	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
  		t.Fatalf("Insert user: %v", err)
  	}
  	if err := cs.Insert(ctx, authstore.Credential{
  		ID: []byte("only"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
  	}); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	err := cs.DeleteForUser(ctx, []byte("only"), "u1")
  	if !errors.Is(err, authstore.ErrLastCredential) {
  		t.Errorf("expected ErrLastCredential, got %v", err)
  	}

  	// Credential must still exist.
  	if _, getErr := cs.GetByID(ctx, []byte("only")); getErr != nil {
  		t.Errorf("credential should still exist after failed delete, GetByID: %v", getErr)
  	}
  }
  ```

- [ ] **Run tests to confirm they fail**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/ -run "TestCredentialStore_RenameCredential|TestCredentialStore_DeleteForUser" -v
  ```
  Expected: compile error — `RenameCredential`, `DeleteForUser`, `ErrLastCredential` undefined.

- [ ] **Add sentinel error and new methods to webauthn.go**

  Add after the existing `ErrCredentialNotFound` declaration:

  ```go
  // ErrLastCredential is returned when deleting a credential would leave the
  // user with no passkeys.
  var ErrLastCredential = errors.New("authstore: cannot remove last passkey")
  ```

  Add after the existing `Delete` method:

  ```go
  // RenameCredential updates the name of the credential with the given ID,
  // scoped to the given userID. If the credential does not belong to the user
  // the update is a no-op (no error).
  func (s *CredentialStore) RenameCredential(ctx context.Context, id []byte, userID, name string) error {
  	_, err := s.db.ExecContext(ctx,
  		`UPDATE webauthn_credentials SET name = ? WHERE id = ? AND user_id = ?`,
  		name, base64.RawURLEncoding.EncodeToString(id), userID,
  	)
  	if err != nil {
  		return fmt.Errorf("authstore: renaming credential: %w", err)
  	}
  	return nil
  }

  // DeleteForUser removes the credential with the given ID, scoped to userID.
  // Returns ErrLastCredential if the user has only one credential remaining.
  // Returns nil without deleting if the credential does not belong to the user.
  func (s *CredentialStore) DeleteForUser(ctx context.Context, id []byte, userID string) error {
  	tx, err := s.db.BeginTx(ctx, nil)
  	if err != nil {
  		return fmt.Errorf("authstore: beginning transaction: %w", err)
  	}
  	defer func() { _ = tx.Rollback() }()

  	var count int
  	if err := tx.QueryRowContext(ctx,
  		`SELECT COUNT(*) FROM webauthn_credentials WHERE user_id = ?`, userID,
  	).Scan(&count); err != nil {
  		return fmt.Errorf("authstore: counting credentials: %w", err)
  	}
  	if count <= 1 {
  		return ErrLastCredential
  	}

  	if _, err := tx.ExecContext(ctx,
  		`DELETE FROM webauthn_credentials WHERE id = ? AND user_id = ?`,
  		base64.RawURLEncoding.EncodeToString(id), userID,
  	); err != nil {
  		return fmt.Errorf("authstore: deleting credential: %w", err)
  	}

  	return tx.Commit()
  }
  ```

- [ ] **Run tests to confirm they pass**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/ -v
  ```
  Expected: all PASS.

- [ ] **Run linter**

  ```
  cd /home/bases/src && golangci-lint run ./internal/authstore/...
  ```
  Expected: no issues.

- [ ] **Commit**

  ```bash
  git add internal/authstore/webauthn.go internal/authstore/webauthn_test.go
  git commit -m "feat: add ErrLastCredential, RenameCredential, DeleteForUser to CredentialStore"
  ```

---

## Task 5: Add CredentialID to Session

**Files:**
- Modify: `internal/db/session.go`
- Modify: `internal/db/session_test.go`

- [ ] **Write failing test**

  Add to `internal/db/session_test.go`:

  ```go
  func TestSession_CredentialID_RoundTrip(t *testing.T) {
  	t.Parallel()
  	db := openTestDB(t)

  	s := Session{
  		ID:           "sess-cred",
  		UserID:       "user-cred",
  		Username:     "alice",
  		Groups:       []string{},
  		CredentialID: "abc123",
  		CreatedAt:    time.Now().UTC().Truncate(time.Second),
  		ExpiresAt:    time.Now().UTC().Add(8 * time.Hour).Truncate(time.Second),
  	}
  	if err := CreateSession(db, s); err != nil {
  		t.Fatalf("CreateSession: %v", err)
  	}
  	got, err := GetSession(db, "sess-cred")
  	if err != nil {
  		t.Fatalf("GetSession: %v", err)
  	}
  	if got.CredentialID != "abc123" {
  		t.Errorf("CredentialID = %q, want %q", got.CredentialID, "abc123")
  	}
  }
  ```

- [ ] **Run test to confirm it fails**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/db/ -run TestSession_CredentialID_RoundTrip -v
  ```
  Expected: compile error — `Session.CredentialID` undefined.

- [ ] **Update Session struct in session.go**

  Add `CredentialID string` to the `Session` struct after `Groups`:

  ```go
  type Session struct {
  	ID           string
  	UserID       string
  	Username     string
  	Groups       []string
  	CredentialID string
  	CreatedAt    time.Time
  	ExpiresAt    time.Time
  }
  ```

- [ ] **Update CreateSession**

  ```go
  func CreateSession(db *sql.DB, s Session) error {
  	groups, err := json.Marshal(s.Groups)
  	if err != nil {
  		return fmt.Errorf("db: marshalling groups: %w", err)
  	}
  	_, err = db.ExecContext(context.Background(),
  		`INSERT INTO sessions (id, user_id, username, groups, credential_id, created_at, expires_at)
  		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
  		s.ID, s.UserID, s.Username, string(groups), s.CredentialID,
  		s.CreatedAt.UTC().Unix(), s.ExpiresAt.UTC().Unix(),
  	)
  	if err != nil {
  		return fmt.Errorf("db: creating session: %w", err)
  	}
  	return nil
  }
  ```

- [ ] **Update GetSession**

  ```go
  func GetSession(db *sql.DB, id string) (Session, error) {
  	var s Session
  	var groupsJSON string
  	var createdUnix, expiresUnix int64

  	err := db.QueryRowContext(context.Background(),
  		`SELECT id, user_id, username, groups, credential_id, created_at, expires_at
  		 FROM sessions WHERE id = ?`, id,
  	).Scan(&s.ID, &s.UserID, &s.Username, &groupsJSON, &s.CredentialID, &createdUnix, &expiresUnix)
  	if errors.Is(err, sql.ErrNoRows) {
  		return Session{}, ErrSessionNotFound
  	}
  	if err != nil {
  		return Session{}, fmt.Errorf("db: getting session: %w", err)
  	}

  	if err := json.Unmarshal([]byte(groupsJSON), &s.Groups); err != nil {
  		return Session{}, fmt.Errorf("db: unmarshalling groups: %w", err)
  	}
  	s.CreatedAt = time.Unix(createdUnix, 0).UTC()
  	s.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
  	return s, nil
  }
  ```

- [ ] **Run all db tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/db/ -v
  ```
  Expected: all PASS.

- [ ] **Run full build to catch any compile errors from Session struct changes**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./...
  ```
  Expected: no errors.

- [ ] **Commit**

  ```bash
  git add internal/db/session.go internal/db/session_test.go
  git commit -m "feat: add CredentialID to Session struct"
  ```

---

## Task 6: Set CredentialID in handleAuthCallback

**Files:**
- Modify: `internal/server/auth.go`

When the OIDC callback creates a session, it looks up the user's credential most recently updated (within the last 2 minutes) and stores its ID in the session. This works because `UpdateSignCount` was just called during `postLogin`, seconds before the callback fires.

- [ ] **Write failing test**

  Add to `internal/server/auth_test.go` (check existing imports first to avoid duplicates):

  ```go
  // T-AUTH-CB-CRED: handleAuthCallback sets credential_id on session when a
  // credential was used within the last 2 minutes.
  // Note: oidcStub always returns sub="u1" from /userinfo, so we must use that user ID.
  func TestHandleAuthCallback_SetsCredentialID(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	// User ID must be "u1" — that is what oidcStub returns as the sub claim.
  	insertUser(t, database, authstore.User{
  		ID: "u1", Username: "alice", Email: "alice@example.com",
  		IsAdmin: true, CreatedAt: time.Now(),
  	})

  	// Insert a credential and mark it as recently used.
  	cs := authstore.NewCredentialStore(database)
  	cred := authstore.Credential{
  		ID: []byte("c-recent"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	}
  	if err := cs.Insert(context.Background(), cred); err != nil {
  		t.Fatalf("Insert cred: %v", err)
  	}
  	// Simulate UpdateSignCount being called during login (sets last_used_at = now).
  	if err := cs.UpdateSignCount(context.Background(), []byte("c-recent"), 1); err != nil {
  		t.Fatalf("UpdateSignCount: %v", err)
  	}

  	h := newTestUsersServer(t, stub, database)

  	// Simulate a valid OIDC callback: state cookie + code param.
  	// The oidcStub returns sub="u1" for any code.
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
  		"/auth/callback?code=testcode&state=teststate", nil)
  	req.AddCookie(&http.Cookie{Name: auth.StateCookieName, Value: "teststate"})
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	// Should redirect (302 or 303) rather than error.
  	if rr.Code != http.StatusFound {
  		t.Fatalf("status: got %d, want 302; body: %s", rr.Code, rr.Body.String())
  	}

  	// Find the session that was created.
  	rows, err := database.QueryContext(context.Background(),
  		`SELECT credential_id FROM sessions WHERE user_id = 'u1'`)
  	if err != nil {
  		t.Fatalf("query sessions: %v", err)
  	}
  	defer rows.Close()
  	var credID string
  	if rows.Next() {
  		if err := rows.Scan(&credID); err != nil {
  			t.Fatalf("scan: %v", err)
  		}
  	}
  	if credID == "" {
  		t.Error("expected credential_id to be set on session, got empty string")
  	}
  }
  ```

  Note: this test requires the `oidcStub` to return `sub="u1"` for the code `testcode`. Check `internal/server/auth_test.go` for how the existing OIDC stub works — you may need to add a user fixture that matches the stub's returned sub. If the existing stub returns a fixed sub, use that user ID instead.

- [ ] **Run test to confirm it fails**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -run TestHandleAuthCallback_SetsCredentialID -v
  ```
  Expected: FAIL — credential_id is empty.

- [ ] **Update handleAuthCallback in auth.go**

  Add the credential lookup after `auth.FetchUserinfo` succeeds and before building `sess`. Import `encoding/base64` if not already present.

  Find the block:
  ```go
  now := time.Now().UTC()
  sess := dbpkg.Session{
  	ID:        sessionID,
  	UserID:    info.Sub,
  	Username:  info.Username,
  	Groups:    info.Groups,
  	CreatedAt: now,
  	ExpiresAt: now.Add(8 * time.Hour),
  }
  ```

  Replace with:
  ```go
  now := time.Now().UTC()
  credentialID := ""
  if s.credStore != nil {
  	if creds, lookupErr := s.credStore.GetByUserID(r.Context(), info.Sub); lookupErr == nil {
  		const recentWindow = 2 * time.Minute
  		for _, c := range creds {
  			if !c.LastUsedAt.IsZero() && time.Since(c.LastUsedAt) < recentWindow {
  				credentialID = base64.RawURLEncoding.EncodeToString(c.ID)
  				break
  			}
  		}
  	}
  }
  sess := dbpkg.Session{
  	ID:           sessionID,
  	UserID:       info.Sub,
  	Username:     info.Username,
  	Groups:       info.Groups,
  	CredentialID: credentialID,
  	CreatedAt:    now,
  	ExpiresAt:    now.Add(8 * time.Hour),
  }
  ```

  Also add `"encoding/base64"` to the import block in `auth.go` if it is not already imported.

- [ ] **Run tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -run TestHandleAuthCallback -v
  ```
  Expected: PASS (or SKIP if the oidcStub doesn't support the code flow — see note in test step above).

- [ ] **Run full build and linter**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./... && golangci-lint run ./internal/server/...
  ```
  Expected: no errors.

- [ ] **Commit**

  ```bash
  git add internal/server/auth.go internal/server/auth_test.go
  git commit -m "feat: set credential_id on session from most recently used passkey"
  ```

---

## Task 7: Wire ceremony into Server

**Files:**
- Modify: `internal/server/server.go`

The `handleBeginAddPasskey` and `handleFinishAddPasskey` handlers need to call `ceremony.BeginRegistration` and `ceremony.FinishRegistration`. The `Server` struct must hold the ceremony.

- [ ] **Add ceremony field to Server struct**

  In `server.go`, add `ceremony authui.Ceremony` to the `Server` struct:

  ```go
  type Server struct {
  	db             *sql.DB
  	cfg            *config.Config
  	mux            *http.ServeMux
  	pages          map[string]*template.Template
  	partials       *template.Template
  	incus          install.IncusClient
  	caddy          install.CaddyClient
  	installCfg     install.Config
  	lc             lifecycle.Deps
  	userStore      *authstore.UserStore
  	inviteStore    *authstore.InviteStore
  	credStore      *authstore.CredentialStore
  	oidcClients    *authstore.OIDCClientStore
  	ceremony       authui.Ceremony
  	authMux        http.Handler
  	noFlashScript  template.JS
  	progresses     map[string]*installProgress
  	progressesMu   sync.RWMutex
  	sweepDone      chan struct{}
  }
  ```

- [ ] **Store ceremony in New()**

  In `New()`, after `s.progresses = make(...)`, add:

  ```go
  s.ceremony = ceremony
  ```

- [ ] **Build to verify**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./...
  ```
  Expected: no errors.

- [ ] **Commit**

  ```bash
  git add internal/server/server.go
  git commit -m "feat: store ceremony in Server for add-passkey handlers"
  ```

---

## Task 8: handleBeginAddPasskey and handleFinishAddPasskey

**Files:**
- Modify: `internal/server/server.go`
- Create: `internal/server/passkeys_test.go`

These handlers let a logged-in user add a new passkey without an invite token. `handleBeginAddPasskey` calls `ceremony.BeginRegistration` with the logged-in user's identity and returns JSON options. `handleFinishAddPasskey` receives the new credential JSON, completes the ceremony, and inserts the credential.

- [ ] **Write failing tests**

  Create `internal/server/passkeys_test.go`:

  ```go
  package server_test

  import (
  	"bytes"
  	"context"
  	"database/sql"
  	"encoding/base64"
  	"encoding/json"
  	"errors"
  	"io"
  	"net/http"
  	"net/http/httptest"
  	"net/url"
  	"strings"
  	"testing"
  	"time"

  	"bases/internal/auth"
  	"bases/internal/authstore"
  	"bases/internal/authui"
  	"bases/internal/config"
  	"bases/internal/db"
  	"bases/internal/install"
  	"bases/internal/lifecycle"
  	"bases/internal/server"
  )

  // stubCeremony is a minimal authui.Ceremony that records calls and returns
  // canned responses. Signatures must match authui.Ceremony exactly.
  type stubCeremony struct {
  	beginRegOptions []byte
  	beginRegKey     string
  	beginRegErr     error
  	finishRegCred   authstore.Credential
  	finishRegErr    error
  }

  func (s *stubCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
  	return nil, "", nil
  }
  func (s *stubCeremony) FinishLogin(_ context.Context, _ string, _ io.Reader) ([]byte, uint32, error) {
  	return nil, 0, nil
  }
  func (s *stubCeremony) BeginRegistration(_ context.Context, _, _ string) ([]byte, string, error) {
  	return s.beginRegOptions, s.beginRegKey, s.beginRegErr
  }
  func (s *stubCeremony) FinishRegistration(_ context.Context, _, _, _ string, _ io.Reader) (authstore.Credential, error) {
  	return s.finishRegCred, s.finishRegErr
  }

  func newTestPasskeysServer(t *testing.T, oidcSrv *httptest.Server, database *sql.DB, ceremony authui.Ceremony) http.Handler {
  	t.Helper()
  	userStore := authstore.NewUserStore(database)
  	inviteStore := authstore.NewInviteStore(database)
  	credStore := authstore.NewCredentialStore(database)
  	cfg := &config.Config{
  		Listen: ":8080", Domain: "bases.test",
  		OIDC: auth.OIDCConfig{
  			Issuer: oidcSrv.URL, ClientID: "bases-client",
  			ClientSecret: "secret", RedirectURI: "http://bases.test/auth/callback",
  		},
  	}
  	installCfg := install.Config{DataBase: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test"}
  	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
  	srv := server.New(database, cfg, &mockIncus{}, &mockCaddy{}, installCfg, lcDeps, userStore, inviteStore, credStore, nil, nil, ceremony)
  	t.Cleanup(func() { srv.Close() })
  	return srv
  }

  // T-PK-BEGIN-01: GET /settings/passkeys/begin-add unauthenticated → 302.
  func TestHandleBeginAddPasskey_Unauthenticated(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	h := newTestPasskeysServer(t, stub, newUsersTestDB(t), &stubCeremony{})
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings/passkeys/begin-add", nil)
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)
  	if rr.Code != http.StatusFound {
  		t.Errorf("status: got %d, want 302", rr.Code)
  	}
  }

  // T-PK-BEGIN-02: GET /settings/passkeys/begin-add authenticated → 200 JSON.
  func TestHandleBeginAddPasskey_Authenticated(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
  	ceremony := &stubCeremony{
  		beginRegOptions: []byte(`{"challenge":"dGVzdA"}`),
  		beginRegKey:     "session-key-1",
  	}
  	h := newTestPasskeysServer(t, stub, database, ceremony)
  	sess := db.Session{
  		ID: "s1", UserID: "u1", Username: "alice",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings/passkeys/begin-add", nil)
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusOK {
  		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
  	}
  	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
  		t.Errorf("Content-Type: got %q, want application/json", ct)
  	}
  	var resp struct {
  		Options    json.RawMessage `json:"options"`
  		SessionKey string          `json:"sessionKey"`
  	}
  	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
  		t.Fatalf("decode response: %v", err)
  	}
  	if resp.SessionKey != "session-key-1" {
  		t.Errorf("sessionKey = %q, want %q", resp.SessionKey, "session-key-1")
  	}
  }
  ```

  Note: The `stubCeremony` implements `authui.Ceremony`. The `FinishLogin` signature uses `io.Reader`; check the exact interface signature in `internal/authui/authui.go` line 30–35 and match it exactly.

- [ ] **Run test to confirm it fails**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -run "TestHandleBeginAddPasskey" -v
  ```
  Expected: compile error or FAIL — handlers not yet registered.

- [ ] **Implement handleBeginAddPasskey**

  Add to `server.go` (after `handleUpdateSettings`):

  ```go
  func (s *Server) handleBeginAddPasskey(w http.ResponseWriter, r *http.Request) {
  	if s.ceremony == nil {
  		http.Error(w, "passkey registration not available", http.StatusServiceUnavailable)
  		return
  	}
  	sess, _ := auth.SessionFromContext(r.Context())
  	optionsJSON, sessionKey, err := s.ceremony.BeginRegistration(r.Context(), sess.UserID, sess.Username)
  	if err != nil {
  		log.Printf("begin-add-passkey: %v", err)
  		http.Error(w, "internal error", http.StatusInternalServerError)
  		return
  	}
  	w.Header().Set("Content-Type", "application/json")
  	if encErr := json.NewEncoder(w).Encode(struct {
  		Options    json.RawMessage `json:"options"`
  		SessionKey string          `json:"sessionKey"`
  	}{
  		Options:    json.RawMessage(optionsJSON),
  		SessionKey: sessionKey,
  	}); encErr != nil {
  		log.Printf("begin-add-passkey: encoding response: %v", encErr)
  	}
  }
  ```

- [ ] **Implement handleFinishAddPasskey**

  Add after `handleBeginAddPasskey`:

  ```go
  func (s *Server) handleFinishAddPasskey(w http.ResponseWriter, r *http.Request) {
  	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
  	if s.ceremony == nil {
  		http.Error(w, "passkey registration not available", http.StatusServiceUnavailable)
  		return
  	}
  	sess, _ := auth.SessionFromContext(r.Context())

  	var req struct {
  		SessionKey string          `json:"sessionKey"`
  		Credential json.RawMessage `json:"credential"`
  	}
  	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
  		http.Error(w, "invalid request body", http.StatusBadRequest)
  		return
  	}

  	cred, err := s.ceremony.FinishRegistration(r.Context(), req.SessionKey, sess.Username, "", bytes.NewReader(req.Credential))
  	if err != nil {
  		log.Printf("finish-add-passkey: FinishRegistration: %v", err)
  		http.Error(w, "registration failed", http.StatusBadRequest)
  		return
  	}
  	cred.UserID = sess.UserID

  	if err := s.credStore.Insert(r.Context(), cred); err != nil {
  		log.Printf("finish-add-passkey: Insert: %v", err)
  		http.Error(w, "internal error", http.StatusInternalServerError)
  		return
  	}

  	credIDStr := base64.RawURLEncoding.EncodeToString(cred.ID)
  	w.Header().Set("Content-Type", "application/json")
  	if encErr := json.NewEncoder(w).Encode(struct {
  		ID        string `json:"id"`
  		Name      string `json:"name"`
  		CreatedAt string `json:"createdAt"`
  	}{
  		ID:        credIDStr,
  		Name:      cred.Name,
  		CreatedAt: cred.CreatedAt.Format("2 Jan 2006"),
  	}); encErr != nil {
  		log.Printf("finish-add-passkey: encoding response: %v", encErr)
  	}
  }
  ```

  Add `"bytes"` to the import block if not already present.

- [ ] **Run tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -run "TestHandleBeginAddPasskey" -v
  ```
  Expected: PASS (routes must be registered first — move to next step if needed).

- [ ] **Commit**

  ```bash
  git add internal/server/server.go internal/server/passkeys_test.go
  git commit -m "feat: add handleBeginAddPasskey and handleFinishAddPasskey"
  ```

---

## Task 9: handleRenamePasskey and handleDeletePasskey

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/passkeys_test.go`

- [ ] **Write failing tests**

  Add to `internal/server/passkeys_test.go`:

  ```go
  // insertCred is a test helper that inserts a credential into the credstore.
  func insertCred(t *testing.T, database *sql.DB, c authstore.Credential) {
  	t.Helper()
  	if err := authstore.NewCredentialStore(database).Insert(context.Background(), c); err != nil {
  		t.Fatalf("insertCred: %v", err)
  	}
  }

  // T-PK-RENAME-01: POST /settings/passkeys/{id}/rename with valid name → 303 redirect.
  func TestHandleRenamePasskey_Valid(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})

  	h := newTestPasskeysServer(t, stub, database, &stubCeremony{})
  	sess := db.Session{
  		ID: "s1", UserID: "u1", Username: "alice",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
  	form := url.Values{"name": {"My MacBook"}}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
  		"/settings/passkeys/"+credIDStr+"/rename", strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusSeeOther {
  		t.Fatalf("status: got %d, want 303; body: %s", rr.Code, rr.Body.String())
  	}

  	cs := authstore.NewCredentialStore(database)
  	got, err := cs.GetByID(context.Background(), []byte("c1"))
  	if err != nil {
  		t.Fatalf("GetByID: %v", err)
  	}
  	if got.Name != "My MacBook" {
  		t.Errorf("Name = %q, want %q", got.Name, "My MacBook")
  	}
  }

  // T-PK-RENAME-02: POST rename with empty name → 400.
  func TestHandleRenamePasskey_EmptyName(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})
  	h := newTestPasskeysServer(t, stub, database, &stubCeremony{})
  	sess := db.Session{
  		ID: "s1", UserID: "u1", Username: "alice",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
  	form := url.Values{"name": {""}}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
  		"/settings/passkeys/"+credIDStr+"/rename", strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusBadRequest {
  		t.Errorf("status: got %d, want 400", rr.Code)
  	}
  }

  // T-PK-DELETE-01: POST delete with 2 credentials → 303.
  func TestHandleDeletePasskey_Valid(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("c2"), UserID: "u1", PublicKey: []byte{0x02},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})
  	h := newTestPasskeysServer(t, stub, database, &stubCeremony{})
  	sess := db.Session{
  		ID: "s1", UserID: "u1", Username: "alice", CredentialID: "other-cred",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
  	form := url.Values{}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
  		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusSeeOther {
  		t.Fatalf("status: got %d, want 303; body: %s", rr.Code, rr.Body.String())
  	}
  	cs := authstore.NewCredentialStore(database)
  	if _, err := cs.GetByID(context.Background(), []byte("c1")); !errors.Is(err, authstore.ErrCredentialNotFound) {
  		t.Errorf("expected credential to be deleted, got: %v", err)
  	}
  }

  // T-PK-DELETE-02: POST delete last credential → 400.
  func TestHandleDeletePasskey_Last(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("only"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})
  	h := newTestPasskeysServer(t, stub, database, &stubCeremony{})
  	sess := db.Session{
  		ID: "s1", UserID: "u1", Username: "alice",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("only"))
  	form := url.Values{}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
  		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusBadRequest {
  		t.Errorf("status: got %d, want 400", rr.Code)
  	}
  }

  // T-PK-DELETE-03: POST delete the current session's credential → 400.
  func TestHandleDeletePasskey_CurrentSession(t *testing.T) {
  	t.Parallel()
  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newUsersTestDB(t)
  	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
  	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})
  	insertCred(t, database, authstore.Credential{
  		ID: []byte("c2"), UserID: "u1", PublicKey: []byte{0x02},
  		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
  	})
  	h := newTestPasskeysServer(t, stub, database, &stubCeremony{})
  	// Session credentialID matches c1 — trying to delete c1 should be rejected.
  	sess := db.Session{
  		ID: "s1", UserID: "u1", Username: "alice", CredentialID: credIDStr,
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	form := url.Values{}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
  		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusBadRequest {
  		t.Errorf("status: got %d, want 400", rr.Code)
  	}
  }
  ```

  Note: `"encoding/base64"` and `"errors"` are already included in the file-level import block at the top of `passkeys_test.go` (added in Task 8).

- [ ] **Run tests to confirm they fail**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -run "TestHandleRenamePasskey|TestHandleDeletePasskey" -v
  ```
  Expected: compile or FAIL — handlers not registered yet.

- [ ] **Implement handleRenamePasskey**

  Add to `server.go`:

  ```go
  func (s *Server) handleRenamePasskey(w http.ResponseWriter, r *http.Request) {
  	r.Body = http.MaxBytesReader(w, r.Body, 512)
  	credIDStr := r.PathValue("credid")
  	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
  	if err != nil {
  		http.Error(w, "invalid credential ID", http.StatusBadRequest)
  		return
  	}
  	name := strings.TrimSpace(r.FormValue("name"))
  	if name == "" {
  		http.Error(w, "name cannot be empty", http.StatusBadRequest)
  		return
  	}
  	sess, _ := auth.SessionFromContext(r.Context())
  	if err := s.credStore.RenameCredential(r.Context(), credID, sess.UserID, name); err != nil {
  		log.Printf("rename-passkey: %v", err)
  		http.Error(w, "internal error", http.StatusInternalServerError)
  		return
  	}
  	http.Redirect(w, r, "/settings", http.StatusSeeOther)
  }
  ```

- [ ] **Implement handleDeletePasskey**

  Add to `server.go`:

  ```go
  func (s *Server) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
  	r.Body = http.MaxBytesReader(w, r.Body, 128)
  	credIDStr := r.PathValue("credid")
  	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
  	if err != nil {
  		http.Error(w, "invalid credential ID", http.StatusBadRequest)
  		return
  	}
  	sess, _ := auth.SessionFromContext(r.Context())
  	if sess.CredentialID != "" && sess.CredentialID == credIDStr {
  		http.Error(w, "cannot remove the passkey used to log in", http.StatusBadRequest)
  		return
  	}
  	if err := s.credStore.DeleteForUser(r.Context(), credID, sess.UserID); err != nil {
  		if errors.Is(err, authstore.ErrLastCredential) {
  			http.Error(w, "cannot remove your last passkey", http.StatusBadRequest)
  			return
  		}
  		log.Printf("delete-passkey: %v", err)
  		http.Error(w, "internal error", http.StatusInternalServerError)
  		return
  	}
  	http.Redirect(w, r, "/settings", http.StatusSeeOther)
  }
  ```

- [ ] **Run tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -run "TestHandleRenamePasskey|TestHandleDeletePasskey" -v
  ```
  Expected: all PASS (routes must be registered — proceed to Task 10 first if handlers aren't reachable).

- [ ] **Commit**

  ```bash
  git add internal/server/server.go internal/server/passkeys_test.go
  git commit -m "feat: add handleRenamePasskey and handleDeletePasskey"
  ```

---

## Task 10: Register new routes

**Files:**
- Modify: `internal/server/server.go`

- [ ] **Add routes to routes()**

  In `routes()`, after the existing settings routes:

  ```go
  s.mux.Handle("GET /settings/passkeys/begin-add", wrap(s.handleBeginAddPasskey))
  s.mux.Handle("POST /settings/passkeys/finish-add", wrap(s.handleFinishAddPasskey))
  s.mux.Handle("POST /settings/passkeys/{credid}/rename", wrap(s.handleRenamePasskey))
  s.mux.Handle("POST /settings/passkeys/{credid}/delete", wrap(s.handleDeletePasskey))
  ```

  These four lines go immediately after:
  ```go
  s.mux.Handle("POST /settings", wrap(s.handleUpdateSettings))
  ```

- [ ] **Build and run all server tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./... && /usr/local/go/bin/go test ./internal/server/ -v
  ```
  Expected: all tests PASS.

- [ ] **Run linter**

  ```
  cd /home/bases/src && golangci-lint run ./internal/server/...
  ```
  Expected: no issues.

- [ ] **Commit**

  ```bash
  git add internal/server/server.go
  git commit -m "feat: register passkey management routes"
  ```

---

## Task 11: Update handleSettings and settingsData

**Files:**
- Modify: `internal/server/server.go`

The settings page needs to pass the user's passkey list and current credential ID to the template.

- [ ] **Add passkeyRow type and update settingsData**

  Replace the existing `settingsData` struct:

  ```go
  // passkeyRow is a view model for a single passkey in the settings template.
  type passkeyRow struct {
  	IDStr     string    // base64url-encoded credential ID, safe for use in URLs and forms
  	Name      string
  	CreatedAt time.Time
  	IsCurrent bool
  }

  type settingsData struct {
  	basePage
  	Passkeys  []passkeyRow
  	ErrorMsg  string
  }
  ```

- [ ] **Update handleSettings**

  Replace `handleSettings`:

  ```go
  func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
  	sess, _ := auth.SessionFromContext(r.Context())
  	errorMsg := r.URL.Query().Get("error")

  	var passkeys []passkeyRow
  	if s.credStore != nil && sess.UserID != "" {
  		creds, err := s.credStore.GetByUserID(r.Context(), sess.UserID)
  		if err != nil {
  			log.Printf("settings: listing passkeys for %s: %v", sess.UserID, err)
  		} else {
  			passkeys = make([]passkeyRow, len(creds))
  			for i, c := range creds {
  				idStr := base64.RawURLEncoding.EncodeToString(c.ID)
  				name := c.Name
  				if name == "" {
  					name = "Passkey"
  				}
  				passkeys[i] = passkeyRow{
  					IDStr:     idStr,
  					Name:      name,
  					CreatedAt: c.CreatedAt,
  					IsCurrent: sess.CredentialID != "" && sess.CredentialID == idStr,
  				}
  			}
  		}
  	}

  	w.Header().Set("Content-Type", "text/html; charset=utf-8")
  	if err := s.pages["settings"].ExecuteTemplate(w, "base.html", settingsData{
  		basePage: s.basePage(r),
  		Passkeys: passkeys,
  		ErrorMsg: errorMsg,
  	}); err != nil {
  		log.Printf("settings template error: %v", err)
  	}
  }
  ```

  Add `"encoding/base64"` to the server.go import block if not already present.

- [ ] **Build**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./...
  ```
  Expected: no errors.

- [ ] **Run server tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/ -v -run "TestSettings"
  ```
  Expected: all PASS (existing settings tests must still pass).

- [ ] **Commit**

  ```bash
  git add internal/server/server.go
  git commit -m "feat: pass passkey list and current credential to settings template"
  ```

---

## Task 12: Passkey CSS in style.css

**Files:**
- Modify: `internal/server/static/style.css`

- [ ] **Append passkey styles**

  At the end of `internal/server/static/style.css`, append exactly the passkey CSS from the design-system mockup:

  ```css
  /* ── Passkeys ── */
  .passkey-list {
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    overflow: hidden;
  }
  .passkey-item {
    display: flex;
    align-items: center;
    gap: var(--sp-4);
    padding: var(--sp-4) var(--sp-5);
    background: var(--surface-raised);
    border-top: 1px solid var(--border);
  }
  .passkey-item:first-child { border-top: none; }

  .passkey-icon {
    flex-shrink: 0;
    color: var(--text-faint);
  }

  .passkey-info { flex: 1; min-width: 0; }

  .passkey-name {
    font-size: var(--text-sm);
    font-weight: 500;
    color: var(--text);
    display: flex;
    align-items: center;
    gap: var(--sp-2);
  }
  .passkey-current {
    font-family: var(--font-mono);
    font-size: 0.6rem;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--accent);
    background: color-mix(in srgb, var(--accent) 10%, transparent);
    padding: 0.1rem 0.4rem;
    border-radius: var(--radius);
  }

  .passkey-meta {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-faint);
    letter-spacing: 0.02em;
    margin-top: 0.15rem;
  }

  .passkey-actions {
    display: flex;
    align-items: center;
    gap: var(--sp-2);
    flex-shrink: 0;
  }

  .passkey-action-btn {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-faint);
    background: none;
    border: none;
    cursor: pointer;
    padding: 0.2rem 0;
    transition: color 0.12s;
    letter-spacing: 0.04em;
  }
  .passkey-action-btn:hover { color: var(--text-muted); }
  .passkey-action-btn--danger:hover { color: var(--red); }

  .passkey-rename-input {
    border: 1px solid var(--border-strong);
    border-radius: var(--radius);
    background: var(--bg);
    padding: 0.2rem 0.5rem;
    font-size: var(--text-sm);
    font-weight: 500;
    color: var(--text);
    outline: none;
    transition: border-color 0.12s;
    width: 100%;
    max-width: 20ch;
  }
  .passkey-rename-input:focus {
    border-color: var(--accent);
  }

  .passkey-add {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: var(--sp-2);
    padding: var(--sp-3) var(--sp-5);
    background: var(--surface);
    border-top: 1px solid var(--border);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    letter-spacing: 0.06em;
    color: var(--text-muted);
    cursor: pointer;
    border: none;
    width: 100%;
    transition: color 0.12s, background 0.12s;
  }
  .passkey-add:hover {
    color: var(--text);
    background: color-mix(in srgb, var(--surface) 80%, var(--surface-raised));
  }

  /* No-JS rename form: hidden when JS enabled, shown otherwise */
  .passkey-rename-form { display: none; }
  html:not(.js-enabled) .passkey-rename-form { display: flex; gap: var(--sp-2); align-items: center; }
  html.js-enabled .passkey-rename-form { display: none; }

  /* Error banner on settings page */
  .settings-error {
    background: color-mix(in srgb, var(--red) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--red) 30%, transparent);
    border-radius: var(--radius);
    color: var(--red);
    font-size: var(--text-sm);
    padding: var(--sp-3) var(--sp-4);
    margin-bottom: var(--sp-6);
  }
  ```

- [ ] **Commit**

  ```bash
  git add internal/server/static/style.css
  git commit -m "feat: add passkey CSS to settings stylesheet"
  ```

---

## Task 13: Settings template — passkeys section

**Files:**
- Modify: `internal/server/templates/settings.html`

The passkeys section goes above the Appearance section. Markup and JS are copied exactly from the design-system mockup. No-JS rename form and delete form are wired to the new endpoints.

- [ ] **Replace settings.html with the updated template**

  The complete new `settings.html`:

  ```html
  {{ define "content" }}
  <script>document.documentElement.classList.add('js-enabled')</script>
  <div class="page-header">
    <div>
      <h1 class="page-title">Settings</h1>
      <p class="page-subtitle">Manage your bases installation</p>
    </div>
  </div>

  <div class="settings-wrap">

    <!-- ── Passkeys ── -->
    <section class="settings-section">
      <h2 class="settings-section-title">Passkeys</h2>
      <p class="settings-section-desc">Passkeys let you sign in securely without a password. You can register multiple passkeys for different devices.</p>

      {{ if .ErrorMsg }}
      <p class="settings-error">{{ .ErrorMsg }}</p>
      {{ end }}

      <div class="passkey-list">
        {{ range .Passkeys }}
        <div class="passkey-item" data-credid="{{ .IDStr }}">
          <svg class="passkey-icon" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 10v4M7.5 8a5.5 5.5 0 0 1 9 0"/><rect x="5" y="14" width="14" height="8" rx="2"/><circle cx="12" cy="18" r="1"/></svg>
          <div class="passkey-info">
            <p class="passkey-name">
              <span class="passkey-name-text">{{ .Name }}</span>
              {{ if .IsCurrent }}<span class="passkey-current">current</span>{{ end }}
            </p>
            <p class="passkey-meta">Added {{ .CreatedAt.Format "2 Jan 2006" }}</p>
          </div>
          <div class="passkey-actions">
            <button class="passkey-action-btn js-rename-btn" type="button">Rename</button>
            <form class="passkey-rename-form" action="/settings/passkeys/{{ .IDStr }}/rename" method="POST">
              <input type="text" class="passkey-rename-input" name="name" value="{{ .Name }}" required>
              <button class="passkey-action-btn" type="submit">Save</button>
              <button class="passkey-action-btn js-cancel-btn" type="button">Cancel</button>
            </form>
            <form action="/settings/passkeys/{{ .IDStr }}/delete" method="POST" style="display:contents">
              <button class="passkey-action-btn passkey-action-btn--danger js-remove-btn" type="submit">Remove</button>
            </form>
          </div>
        </div>
        {{ end }}

        <button class="passkey-add js-add-passkey" type="button">
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/></svg>
          Add passkey
        </button>
      </div>
    </section>

    <!-- ── Appearance ── -->
    <section class="settings-section">
      <h2 class="settings-section-title">Appearance</h2>
      <p class="settings-section-desc">Controls the colour scheme for all pages served by bases, including the admin UI and service login pages.</p>

      <div class="setting-row">
        <div>
          <p class="setting-label">Colour scheme</p>
          <p class="setting-hint">
            {{- if eq .ThemePref "light" -}}Always light, regardless of OS setting
            {{- else if eq .ThemePref "dark" -}}Always dark, regardless of OS setting
            {{- else -}}Following system preference
            {{- end -}}
          </p>
        </div>

        <form action="/settings" method="POST" role="group" aria-label="Colour scheme">
          <div class="theme-picker">
            <button type="submit" name="theme" value="auto"
              class="theme-option{{ if eq .ThemePref "auto" }} active{{ end }}"
              aria-pressed="{{ if eq .ThemePref "auto" }}true{{ else }}false{{ end }}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M12 2a10 10 0 1 0 0 20V2z" fill="currentColor" stroke="none" opacity="0.35"/>
                <circle cx="12" cy="12" r="10"/>
              </svg>
              Auto
            </button>
            <button type="submit" name="theme" value="light"
              class="theme-option{{ if eq .ThemePref "light" }} active{{ end }}"
              aria-pressed="{{ if eq .ThemePref "light" }}true{{ else }}false{{ end }}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <circle cx="12" cy="12" r="5"/>
                <line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/>
                <line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/>
                <line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/>
                <line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/>
              </svg>
              Light
            </button>
            <button type="submit" name="theme" value="dark"
              class="theme-option{{ if eq .ThemePref "dark" }} active{{ end }}"
              aria-pressed="{{ if eq .ThemePref "dark" }}true{{ else }}false{{ end }}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>
              </svg>
              Dark
            </button>
          </div>

          <p class="os-indicator" id="osIndicator">
            <span class="os-indicator-dot"></span>
            <span id="osIndicatorText">OS: —</span>
          </p>
        </form>
      </div>
    </section>

  </div>

  <script>
  // ── Passkey management ──────────────────────────────────────────────────────

  function renamePasskey(btn) {
    var item = btn.closest('.passkey-item');
    var nameEl = item.querySelector('.passkey-name-text');
    var actionsEl = item.querySelector('.passkey-actions');
    var currentName = nameEl.textContent;

    var input = document.createElement('input');
    input.type = 'text';
    input.className = 'passkey-rename-input';
    input.value = currentName;
    nameEl.style.display = 'none';
    nameEl.parentNode.insertBefore(input, nameEl);
    input.focus();
    input.select();

    var origActions = actionsEl.innerHTML;
    actionsEl.innerHTML =
      '<button class="passkey-action-btn" data-save>Save</button>' +
      '<button class="passkey-action-btn" data-cancel>Cancel</button>';

    function finish(save) {
      if (save && input.value.trim()) {
        var credid = item.dataset.credid;
        var form = document.createElement('form');
        form.method = 'POST';
        form.action = '/settings/passkeys/' + credid + '/rename';
        var nameInput = document.createElement('input');
        nameInput.type = 'hidden';
        nameInput.name = 'name';
        nameInput.value = input.value.trim();
        form.appendChild(nameInput);
        document.body.appendChild(form);
        form.submit();
        return;
      }
      input.remove();
      nameEl.style.display = '';
      actionsEl.innerHTML = origActions;
      // Re-attach JS listeners after restoring original actions HTML.
      var newRenameBtn = actionsEl.querySelector('.js-rename-btn');
      if (newRenameBtn) newRenameBtn.addEventListener('click', function() { renamePasskey(newRenameBtn); });
    }

    actionsEl.querySelector('[data-save]').addEventListener('click', function() { finish(true); });
    actionsEl.querySelector('[data-cancel]').addEventListener('click', function() { finish(false); });
    input.addEventListener('keydown', function(e) {
      if (e.key === 'Enter') finish(true);
      if (e.key === 'Escape') finish(false);
    });
  }

  function removePasskey(btn) {
    var item = btn.closest('.passkey-item');
    var credid = item.dataset.credid;
    fetch('/settings/passkeys/' + credid + '/delete', { method: 'POST' })
      .then(function(res) {
        if (res.ok) {
          item.style.opacity = '0';
          item.style.transition = 'opacity 0.2s ease';
          setTimeout(function() { item.remove(); }, 200);
        } else {
          return res.text().then(function(msg) {
            alert(msg || 'Failed to remove passkey.');
          });
        }
      });
  }

  function addPasskey() {
    fetch('/settings/passkeys/begin-add')
      .then(function(r) { return r.json(); })
      .then(function(data) {
        return navigator.credentials.create({ publicKey: data.options.publicKey })
          .then(function(credential) {
            return fetch('/settings/passkeys/finish-add', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                sessionKey: data.sessionKey,
                credential: {
                  id: credential.id,
                  rawId: btoa(String.fromCharCode.apply(null, new Uint8Array(credential.rawId))),
                  type: credential.type,
                  response: {
                    clientDataJSON: btoa(String.fromCharCode.apply(null, new Uint8Array(credential.response.clientDataJSON))),
                    attestationObject: btoa(String.fromCharCode.apply(null, new Uint8Array(credential.response.attestationObject)))
                  }
                }
              })
            });
          });
      })
      .then(function(res) {
        if (res.ok) {
          window.location.reload();
        } else {
          return res.text().then(function(msg) {
            alert(msg || 'Failed to add passkey.');
          });
        }
      })
      .catch(function(err) {
        if (err && err.name !== 'NotAllowedError') {
          console.error('add passkey error:', err);
        }
      });
  }

  // Attach event listeners
  document.querySelectorAll('.js-rename-btn').forEach(function(btn) {
    btn.addEventListener('click', function() { renamePasskey(btn); });
  });
  document.querySelectorAll('.js-remove-btn').forEach(function(btn) {
    btn.addEventListener('click', function(e) {
      e.preventDefault();
      removePasskey(btn);
    });
  });
  document.querySelectorAll('.js-add-passkey').forEach(function(btn) {
    btn.addEventListener('click', addPasskey);
  });
  </script>
  {{ end }}
  ```

- [ ] **Build and run all tests**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build ./... && /usr/local/go/bin/go test ./...
  ```
  Expected: all PASS, no build errors.

- [ ] **Run linter**

  ```
  cd /home/bases/src && golangci-lint run ./...
  ```
  Expected: no issues.

- [ ] **Commit**

  ```bash
  git add internal/server/templates/settings.html
  git commit -m "feat: add passkey management section to settings page"
  ```

---

## Task 14: Final verification and PR

- [ ] **Run full test suite**

  ```
  cd /home/bases/src && /usr/local/go/bin/go test ./... -count=1
  ```
  Expected: all PASS.

- [ ] **Run linter**

  ```
  cd /home/bases/src && golangci-lint run ./...
  ```
  Expected: no issues.

- [ ] **Build for production**

  ```
  cd /home/bases/src && /usr/local/go/bin/go build -o /tmp/bases-check ./cmd/bases
  ```
  Expected: binary produced, exit 0.

- [ ] **Create PR**

  ```bash
  git checkout -b feature/passkey-management
  git push -u origin feature/passkey-management
  gh pr create \
    --title "feat: passkey management on settings page" \
    --body "$(cat <<'EOF'
  ## Summary

  - Users can view all their passkeys on the /settings page with a "current" badge on the session's passkey
  - Users can rename passkeys via inline editing (JS) or no-JS form fallback
  - Users can delete passkeys; blocked if it would leave them with 0 keys or if it's the current session's key
  - Users can add new passkeys via the WebAuthn credential create flow (JS required)
  - Passkey names auto-populated from AAGUID on registration (static lookup of ~18 common authenticators)

  ## Migrations
  - 11: `webauthn_credentials.name`, `webauthn_credentials.last_used_at`
  - 12: `sessions.credential_id`

  ## Test plan
  - [ ] All unit tests pass (`go test ./...`)
  - [ ] Linter passes (`golangci-lint run ./...`)
  - [ ] Manual: log in, open /settings, verify passkey list shows with "current" badge
  - [ ] Manual: rename a passkey, verify name persists after page reload
  - [ ] Manual: add a second passkey, verify it appears in list
  - [ ] Manual: delete a passkey (with 2+), verify it disappears
  - [ ] Manual: attempt to delete last passkey, verify error message
  - [ ] Manual: disable JS, verify rename/delete forms still work

  🤖 Generated with [Claude Code](https://claude.com/claude-code)
  EOF
  )"
  ```
