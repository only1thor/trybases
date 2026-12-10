package authstore

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrCredentialNotFound is returned when no credential matches the given query.
var ErrCredentialNotFound = errors.New("authstore: credential not found")

// ErrLastCredential is returned when deleting a credential would leave the
// user with no passkeys.
var ErrLastCredential = errors.New("authstore: cannot remove last passkey")

// Credential represents a stored WebAuthn credential.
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

// CredentialStore provides CRUD operations for the webauthn_credentials table.
type CredentialStore struct {
	db *sql.DB
}

// NewCredentialStore returns a CredentialStore backed by the given database.
func NewCredentialStore(db *sql.DB) *CredentialStore {
	return &CredentialStore{db: db}
}

// Insert stores a new WebAuthn credential.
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

// GetByUserID returns all credentials for the given user ID.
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

// GetByID retrieves a credential by its ID. Returns ErrCredentialNotFound if absent.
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

// UpdateSignCount updates the sign_count and last_used_at for the credential with the given ID.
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

// Delete removes the credential with the given ID.
func (s *CredentialStore) Delete(ctx context.Context, id []byte) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM webauthn_credentials WHERE id = ?`,
		base64.RawURLEncoding.EncodeToString(id),
	)
	if err != nil {
		return fmt.Errorf("authstore: deleting credential: %w", err)
	}
	return nil
}

type credScanner interface {
	Scan(dest ...any) error
}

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
