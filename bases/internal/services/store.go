package services

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrServiceNotFound is returned when a service does not exist.
var ErrServiceNotFound = errors.New("services: not found")

// ServiceStore provides data access for the services table.
type ServiceStore struct {
	db *sql.DB
}

// NewServiceStore creates a new ServiceStore.
func NewServiceStore(db *sql.DB) *ServiceStore {
	return &ServiceStore{db: db}
}

// ServiceSummary is a lightweight view used by the index page.
type ServiceSummary struct {
	Name, Subdomain, Image, Status string
}

// ListSummary returns all services ordered by name with basic fields.
func (s *ServiceStore) ListSummary(ctx context.Context) ([]ServiceSummary, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name, subdomain, image, status FROM services ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []ServiceSummary
	for rows.Next() {
		var svc ServiceSummary
		if err := rows.Scan(&svc.Name, &svc.Subdomain, &svc.Image, &svc.Status); err != nil {
			return nil, err
		}
		out = append(out, svc)
	}
	return out, rows.Err()
}

// ServiceWithUptime extends ServiceSummary with a parsed started_at timestamp.
type ServiceWithUptime struct {
	ServiceSummary
	StartedAt *time.Time
}

// ListWithUptime returns all services ordered by name, including the parsed
// started_at timestamp.
func (s *ServiceStore) ListWithUptime(ctx context.Context) ([]ServiceWithUptime, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name, subdomain, image, status, started_at FROM services ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []ServiceWithUptime
	for rows.Next() {
		var svc ServiceWithUptime
		var startedAtStr *string
		if err := rows.Scan(&svc.Name, &svc.Subdomain, &svc.Image, &svc.Status, &startedAtStr); err != nil {
			return nil, err
		}
		if startedAtStr != nil {
			if t, parseErr := time.Parse(time.RFC3339, *startedAtStr); parseErr == nil {
				svc.StartedAt = &t
			}
		}
		out = append(out, svc)
	}
	return out, rows.Err()
}

// GetStatus returns the current status for a named service.
func (s *ServiceStore) GetStatus(ctx context.Context, name string) (string, error) {
	var status string
	err := s.db.QueryRowContext(ctx,
		"SELECT status FROM services WHERE name=?", name,
	).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrServiceNotFound
	}
	return status, err
}

// ServiceDetail is the full detail view for a single service.
type ServiceDetail struct {
	Subdomain string
	Image     string
	Status    string
	StartedAt *time.Time
}

// GetDetail returns the detail view for a named service.
func (s *ServiceStore) GetDetail(ctx context.Context, name string) (*ServiceDetail, error) {
	var d ServiceDetail
	var startedAtStr *string
	err := s.db.QueryRowContext(ctx,
		"SELECT subdomain, image, status, started_at FROM services WHERE name=?", name,
	).Scan(&d.Subdomain, &d.Image, &d.Status, &startedAtStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrServiceNotFound
	}
	if err != nil {
		return nil, err
	}
	if startedAtStr != nil {
		if t, parseErr := time.Parse(time.RFC3339, *startedAtStr); parseErr == nil {
			d.StartedAt = &t
		}
	}
	return &d, nil
}

// Exists reports whether a service with the given name exists.
func (s *ServiceStore) Exists(ctx context.Context, name string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM services WHERE name=?", name,
	).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
