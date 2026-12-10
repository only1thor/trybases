package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrSessionNotFound is returned by GetSession when no session with the given ID exists.
var ErrSessionNotFound = errors.New("db: session not found")

// Session holds the data stored for an authenticated bases session.
type Session struct {
	ID           string
	UserID       string
	Username     string
	Groups       []string
	CredentialID string
	CSRFToken    string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// CreateSession inserts a new session row. Returns an error if the ID already exists.
func CreateSession(ctx context.Context, db *sql.DB, s Session) error {
	groups, err := json.Marshal(s.Groups)
	if err != nil {
		return fmt.Errorf("db: marshalling groups: %w", err)
	}
	_, err = db.ExecContext(ctx,
		`INSERT INTO sessions (id, user_id, username, groups, credential_id, csrf_token, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.UserID, s.Username, string(groups), s.CredentialID, s.CSRFToken,
		s.CreatedAt.UTC().Unix(), s.ExpiresAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("db: creating session: %w", err)
	}
	return nil
}

// GetSession retrieves a session by ID. Returns ErrSessionNotFound if no row exists.
func GetSession(ctx context.Context, db *sql.DB, id string) (Session, error) {
	var s Session
	var groupsJSON string
	var createdUnix, expiresUnix int64

	err := db.QueryRowContext(ctx,
		`SELECT id, user_id, username, groups, credential_id, csrf_token, created_at, expires_at
		 FROM sessions WHERE id = ?`, id,
	).Scan(&s.ID, &s.UserID, &s.Username, &groupsJSON, &s.CredentialID, &s.CSRFToken, &createdUnix, &expiresUnix)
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

// DeleteSession removes a session by ID. If no session exists with that ID, returns nil.
func DeleteSession(ctx context.Context, db *sql.DB, id string) error {
	_, err := db.ExecContext(ctx,
		`DELETE FROM sessions WHERE id = ?`, id,
	)
	if err != nil {
		return fmt.Errorf("db: deleting session: %w", err)
	}
	return nil
}

// DeleteSessionsByUserID removes all sessions for the given user ID.
func DeleteSessionsByUserID(ctx context.Context, db *sql.DB, userID string) error {
	_, err := db.ExecContext(ctx,
		`DELETE FROM sessions WHERE user_id = ?`, userID,
	)
	if err != nil {
		return fmt.Errorf("db: deleting sessions by user ID: %w", err)
	}
	return nil
}

// PruneExpiredSessions deletes all sessions whose expires_at is in the past.
func PruneExpiredSessions(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx,
		`DELETE FROM sessions WHERE expires_at < ?`, time.Now().UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("db: pruning expired sessions: %w", err)
	}
	return nil
}
