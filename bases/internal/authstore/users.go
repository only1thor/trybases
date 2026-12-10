package authstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrUserNotFound is returned when no user matches the given query.
var ErrUserNotFound = errors.New("authstore: user not found")

// ErrInvalidThemePref is returned when an unrecognised theme preference value is given.
var ErrInvalidThemePref = errors.New("authstore: invalid theme preference")

// User represents a bases user record.
type User struct {
	ID        string
	Username  string
	Email     string
	IsAdmin   bool
	CreatedAt time.Time
}

// UserStore provides CRUD operations for the users table.
type UserStore struct {
	db *sql.DB
}

// NewUserStore returns a UserStore backed by the given database.
func NewUserStore(db *sql.DB) *UserStore {
	return &UserStore{db: db}
}

// Insert inserts a new user row. Returns an error if the ID or username already exists.
func (s *UserStore) Insert(ctx context.Context, u User) error {
	isAdmin := 0
	if u.IsAdmin {
		isAdmin = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, username, email, is_admin, created_at) VALUES (?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.Email, isAdmin, u.CreatedAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("authstore: inserting user: %w", err)
	}
	return nil
}

// GetByID retrieves a user by ID. Returns ErrUserNotFound if no row exists.
func (s *UserStore) GetByID(ctx context.Context, id string) (User, error) {
	return s.scanUser(ctx, `SELECT id, username, email, is_admin, created_at FROM users WHERE id = ?`, id)
}

// GetByUsername retrieves a user by username. Returns ErrUserNotFound if no row exists.
func (s *UserStore) GetByUsername(ctx context.Context, username string) (User, error) {
	return s.scanUser(ctx, `SELECT id, username, email, is_admin, created_at FROM users WHERE username = ?`, username)
}

func (s *UserStore) scanUser(ctx context.Context, query string, arg any) (User, error) {
	var u User
	var isAdmin int64
	var createdUnix int64

	err := s.db.QueryRowContext(ctx, query, arg).Scan(&u.ID, &u.Username, &u.Email, &isAdmin, &createdUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("authstore: querying user: %w", err)
	}
	u.IsAdmin = isAdmin != 0
	u.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return u, nil
}

// List returns all users ordered by created_at ascending.
func (s *UserStore) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, username, email, is_admin, created_at FROM users ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("authstore: listing users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var users []User
	for rows.Next() {
		var u User
		var isAdmin, createdUnix int64
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &isAdmin, &createdUnix); err != nil {
			return nil, fmt.Errorf("authstore: scanning user: %w", err)
		}
		u.IsAdmin = isAdmin != 0
		u.CreatedAt = time.Unix(createdUnix, 0).UTC()
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("authstore: iterating users: %w", err)
	}
	return users, nil
}

// execExpectRow runs query and returns errNotFound if no rows were affected.
func execExpectRow(ctx context.Context, db *sql.DB, errNotFound error, label, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("authstore: %s: %w", label, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("authstore: %s: %w", label, err)
	}
	if n == 0 {
		return errNotFound
	}
	return nil
}

// SetAdmin sets the is_admin flag for the user with the given ID.
func (s *UserStore) SetAdmin(ctx context.Context, id string, isAdmin bool) error {
	val := 0
	if isAdmin {
		val = 1
	}
	return execExpectRow(ctx, s.db, ErrUserNotFound, "setting admin flag",
		`UPDATE users SET is_admin = ? WHERE id = ?`, val, id)
}

// Update sets the username and email for the user with the given ID.
// Returns ErrUserNotFound if no row exists.
func (s *UserStore) Update(ctx context.Context, id, username, email string) error {
	return execExpectRow(ctx, s.db, ErrUserNotFound, "updating user",
		`UPDATE users SET username = ?, email = ? WHERE id = ?`, username, email, id)
}

// GetThemePref returns the stored colour scheme preference for the given user.
// Returns ErrUserNotFound if no row exists.
// The caller is responsible for applying the "auto" fallback on error.
func (s *UserStore) GetThemePref(ctx context.Context, userID string) (string, error) {
	var pref string
	err := s.db.QueryRowContext(ctx, `SELECT theme_pref FROM users WHERE id = ?`, userID).Scan(&pref)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUserNotFound
	}
	if err != nil {
		return "", fmt.Errorf("authstore: getting theme pref: %w", err)
	}
	return pref, nil
}

// SetThemePref validates and stores the colour scheme preference for the given user.
// Returns ErrInvalidThemePref if pref is not "auto", "light", or "dark".
// Returns ErrUserNotFound if the userID does not match any row.
func (s *UserStore) SetThemePref(ctx context.Context, userID, pref string) error {
	switch pref {
	case "auto", "light", "dark":
	default:
		return ErrInvalidThemePref
	}
	return execExpectRow(ctx, s.db, ErrUserNotFound, "setting theme pref",
		`UPDATE users SET theme_pref = ? WHERE id = ?`, pref, userID)
}

// Delete removes the user with the given ID. Credentials cascade via FK.
func (s *UserStore) Delete(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("authstore: deleting user: %w", err)
	}
	return nil
}

// HasAny returns true if at least one user row exists in the database.
func (s *UserStore) HasAny(ctx context.Context) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users LIMIT 1`).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("authstore: checking user count: %w", err)
	}
	return count > 0, nil
}

// CountAdmins returns the number of users with is_admin = 1.
func (s *UserStore) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = 1`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("authstore: counting admins: %w", err)
	}
	return n, nil
}
