package healthcheck

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"bases/internal/basefile"
)

// Deps holds the dependencies for the health check poller.
type Deps struct {
	DB       *sql.DB
	Incus    IncusClient
	Caddy    CaddyClient
	HostPort string
}

// IncusClient is the subset of the Incus client used by the poller.
type IncusClient interface {
	GetIP(ctx context.Context, name string) (string, error)
}

// CaddyClient is the subset of the Caddy client used by the poller.
type CaddyClient interface {
	AddRoute(ctx context.Context, name, subdomain, target string) error
	AddStoppedRoute(ctx context.Context, subdomain, name, hostPort string) error
}

const (
	failThreshold = 2
	gracePeriod   = 2 * time.Minute
)

// Run starts the health check poller. It blocks until ctx is cancelled.
func Run(ctx context.Context, deps Deps, interval time.Duration) {
	failCounts := make(map[string]int)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll(ctx, deps, failCounts)
		}
	}
}

type serviceRow struct {
	name       string
	subdomain  string
	status     string
	sourcePath string
	startedAt  *string
}

func poll(ctx context.Context, deps Deps, failCounts map[string]int) {
	// Collect all rows first so the query cursor is closed before we
	// execute any updates (important when MaxOpenConns == 1).
	services, err := queryServices(ctx, deps.DB)
	if err != nil {
		log.Printf("healthcheck: query services: %v", err)
		return
	}

	now := time.Now().UTC()

	seen := make(map[string]bool, len(services))
	for _, svc := range services {
		seen[svc.name] = true

		// Grace period: skip recently-started services.
		if svc.startedAt != nil {
			if t, parseErr := time.Parse(time.RFC3339, *svc.startedAt); parseErr == nil {
				if now.Sub(t) < gracePeriod {
					continue
				}
			}
		}

		// Read Basefile for port and health path. Local-path installs keep
		// their source outside SourcesDir, so the recorded source_path is
		// the only correct location.
		bf, bfErr := basefile.Parse(svc.sourcePath)
		if bfErr != nil || bf == nil {
			handleProbeResult(ctx, deps, failCounts, svc.name, svc.subdomain, svc.status, 0, false)
			continue
		}

		// Get container IP.
		ip, ipErr := deps.Incus.GetIP(ctx, svc.name)
		if ipErr != nil {
			handleProbeResult(ctx, deps, failCounts, svc.name, svc.subdomain, svc.status, bf.Port, false)
			continue
		}

		healthy := Probe(ctx, ip, bf.Port, bf.Health)
		handleProbeResult(ctx, deps, failCounts, svc.name, svc.subdomain, svc.status, bf.Port, healthy)
	}

	// Prune failCounts for removed/stopped services.
	for name := range failCounts {
		if !seen[name] {
			delete(failCounts, name)
		}
	}
}

func queryServices(ctx context.Context, database *sql.DB) ([]serviceRow, error) {
	rows, err := database.QueryContext(ctx,
		"SELECT name, subdomain, status, source_path, started_at FROM services WHERE status IN ('running', 'error')")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var services []serviceRow
	for rows.Next() {
		var svc serviceRow
		if err := rows.Scan(&svc.name, &svc.subdomain, &svc.status, &svc.sourcePath, &svc.startedAt); err != nil {
			log.Printf("healthcheck: scan row: %v", err)
			continue
		}
		services = append(services, svc)
	}
	return services, rows.Err()
}

func handleProbeResult(ctx context.Context, deps Deps, failCounts map[string]int, name, subdomain, status string, port int, healthy bool) {
	if healthy {
		failCounts[name] = 0
		if status == "error" {
			recoverService(ctx, deps, name, subdomain, port)
		}
		return
	}

	// Unhealthy.
	failCounts[name]++
	if status == "running" && failCounts[name] >= failThreshold {
		markError(ctx, deps, failCounts, name, subdomain)
	}
}

func recoverService(ctx context.Context, deps Deps, name, subdomain string, port int) {
	res, err := deps.DB.ExecContext(ctx,
		"UPDATE services SET status='running', started_at=datetime('now') WHERE name=? AND status='error'", name)
	if err != nil {
		log.Printf("healthcheck: update %s to running: %v", name, err)
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		log.Printf("healthcheck: rows affected for %s recovery: %v", name, err)
		return
	}
	if affected == 0 {
		return
	}
	log.Printf("healthcheck: %s recovered — restoring route", name)
	ip, ipErr := deps.Incus.GetIP(ctx, name)
	if ipErr != nil {
		log.Printf("healthcheck: %s recovered but GetIP failed: %v", name, ipErr)
		return
	}
	target := fmt.Sprintf("%s:%d", ip, port)
	if err := deps.Caddy.AddRoute(ctx, name, subdomain, target); err != nil {
		log.Printf("healthcheck: %s AddRoute failed: %v", name, err)
	}
}

func markError(ctx context.Context, deps Deps, failCounts map[string]int, name, subdomain string) {
	res, err := deps.DB.ExecContext(ctx,
		"UPDATE services SET status='error' WHERE name=? AND status='running'", name)
	if err != nil {
		log.Printf("healthcheck: update %s to error: %v", name, err)
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		log.Printf("healthcheck: rows affected for %s error mark: %v", name, err)
		return
	}
	if affected == 0 {
		return
	}
	log.Printf("healthcheck: %s unhealthy (%d failures) — switching to stopped route", name, failCounts[name])
	if err := deps.Caddy.AddStoppedRoute(ctx, subdomain, name, deps.HostPort); err != nil {
		log.Printf("healthcheck: %s AddStoppedRoute failed: %v", name, err)
	}
}
